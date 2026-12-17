package sse

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func sidecar(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		SseShutdown()
		srv.Close()
	})
	return srv
}

func postJSON(t *testing.T, url, body string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.UnmarshalRead(resp.Body, &out)
	return resp.StatusCode, out
}

// upstream is a controllable SSE source: the test writes raw lines to it.
type upstream struct {
	srv     *httptest.Server
	lines   chan string
	headers chan http.Header
}

func newUpstream(t *testing.T) *upstream {
	t.Helper()
	u := &upstream{lines: make(chan string, 32), headers: make(chan http.Header, 1)}
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.headers <- r.Header.Clone()
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		for {
			select {
			case <-r.Context().Done():
				return
			case line, ok := <-u.lines:
				if !ok {
					return
				}
				fmt.Fprint(w, line)
				w.(http.Flusher).Flush()
			}
		}
	}))
	t.Cleanup(u.srv.Close)
	return u
}

// openStream starts GET /sse/stream in the background: the handler sends its
// headers only with the first event, so the request blocks until then.
func openStream(t *testing.T, base, id string) <-chan *http.Response {
	t.Helper()
	ch := make(chan *http.Response, 1)
	go func() {
		resp, err := http.Get(base + "/sse/stream?sessionId=" + id)
		if err != nil {
			close(ch)
			return
		}
		ch <- resp
	}()
	return ch
}

func awaitStream(t *testing.T, ch <-chan *http.Response) *http.Response {
	t.Helper()
	select {
	case resp, ok := <-ch:
		if !ok {
			t.Fatal("stream request failed")
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	case <-time.After(5 * time.Second):
		t.Fatal("stream response not received")
	}
	return nil
}

func observe(t *testing.T, id string) chan SSEEvent {
	t.Helper()
	v, ok := sseSessions.Load(id)
	if !ok {
		t.Fatalf("session %s not found", id)
	}
	ch := make(chan SSEEvent, 16)
	v.(*SSESession).addClient(ch)
	return ch
}

func nextEvent(t *testing.T, ch chan SSEEvent) SSEEvent {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("no event received")
	}
	return SSEEvent{}
}

func readEvents(t *testing.T, body *bufio.Reader, n int) []SSEEvent {
	t.Helper()
	events := make([]SSEEvent, 0, n)
	for len(events) < n {
		line, err := body.ReadString('\n')
		if err != nil {
			t.Fatalf("read stream after %d events: %v", len(events), err)
		}
		payload, ok := strings.CutPrefix(strings.TrimSpace(line), "data: ")
		if !ok {
			continue
		}
		var ev SSEEvent
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			t.Fatal(err)
		}
		events = append(events, ev)
	}
	return events
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func clientCount(id string) int {
	v, ok := sseSessions.Load(id)
	if !ok {
		return -1
	}
	s := v.(*SSESession)
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	return len(s.clients)
}

func TestConnectStreamAndDisconnect(t *testing.T) {
	side := sidecar(t)
	up := newUpstream(t)

	code, out := postJSON(t, side.URL+"/sse/connect", fmt.Sprintf(
		`{"url":%q,"headers":{"X-Test":"1"," ":"skip"},"auth":{"type":"bearer","token":"tok"}}`, up.srv.URL))
	if code != http.StatusOK {
		t.Fatalf("connect = %d %v", code, out)
	}
	id := out["sessionId"].(string)
	h := <-up.headers
	if h.Get("Authorization") != "Bearer tok" || h.Get("X-Test") != "1" || h.Get("Accept") != "text/event-stream" {
		t.Fatalf("upstream headers = %v", h)
	}

	pending := openStream(t, side.URL, id)
	waitFor(t, func() bool { return clientCount(id) == 1 })

	// list shows the session with one client
	lr, err := http.Get(side.URL + "/sse/list")
	if err != nil {
		t.Fatal(err)
	}
	var list []sseSessionInfo
	_ = json.UnmarshalRead(lr.Body, &list)
	lr.Body.Close()
	if len(list) != 1 || list[0].SessionID != id || list[0].Clients != 1 {
		t.Fatalf("list = %+v", list)
	}

	up.lines <- "\n" // blank line with nothing pending: no event is dispatched
	up.lines <- ": comment\n"
	up.lines <- "event: greet\nid: 7\nretry: 1500\ndata: hello\ndata:world\n\n"
	up.lines <- "retry: nope\ndata: plain\r\n\r\n"

	reader := bufio.NewReader(awaitStream(t, pending).Body)
	events := readEvents(t, reader, 2)
	if e := events[0]; e.Type != "greet" || e.ID != "7" || e.Retry != 1500 || e.Payload != "hello\nworld" {
		t.Fatalf("event 0 = %+v", e)
	}
	// id and retry are sticky per the SSE spec, the type resets to "message".
	if e := events[1]; e.Type != "message" || e.Payload != "plain" || e.ID != "7" {
		t.Fatalf("event 1 = %+v", e)
	}

	// The HTTP stream may end before relaying the final event (done and the
	// event race in its select), so observe the session broadcast directly.
	obs := observe(t, id)
	code, out = postJSON(t, side.URL+"/sse/disconnect", fmt.Sprintf(`{"sessionId":%q}`, id))
	if code != http.StatusOK || out["ok"] != true {
		t.Fatalf("disconnect = %d %v", code, out)
	}
	if ev := nextEvent(t, obs); ev.Type != "close" || !ev.System {
		t.Fatalf("close event = %+v", ev)
	}
	waitFor(t, func() bool { return clientCount(id) == -1 })
}

func TestUpstreamEOFBroadcastsErrorThenClose(t *testing.T) {
	side := sidecar(t)
	up := newUpstream(t)
	_, out := postJSON(t, side.URL+"/sse/connect", fmt.Sprintf(`{"url":%q,"auth":{"type":"basic","username":"u","password":"p"}}`, up.srv.URL))
	id := out["sessionId"].(string)
	if h := <-up.headers; h.Get("Authorization") != sseBasicAuth("u", "p") || h.Get("Authorization") != "Basic dTpw" {
		t.Fatalf("basic auth = %q", h.Get("Authorization"))
	}

	obs := observe(t, id)
	close(up.lines) // upstream ends the stream
	if ev := nextEvent(t, obs); ev.Type != "error" || !ev.System {
		t.Fatalf("event 0 = %+v", ev)
	}
	if ev := nextEvent(t, obs); ev.Type != "close" || ev.Payload != "stream closed" {
		t.Fatalf("event 1 = %+v", ev)
	}
	waitFor(t, func() bool { return clientCount(id) == -1 })
}

func TestConnectValidation(t *testing.T) {
	side := sidecar(t)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer bad.Close()
	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()

	tests := []struct {
		name, body string
		want       int
	}{
		{"invalid json", "{", http.StatusBadRequest},
		{"missing url", `{"url":"  "}`, http.StatusBadRequest},
		{"bad url", `{"url":"http://[::1"}`, http.StatusBadRequest},
		{"upstream non-2xx", fmt.Sprintf(`{"url":%q}`, bad.URL), http.StatusBadGateway},
		{"upstream down", fmt.Sprintf(`{"url":%q}`, closedURL), http.StatusBadGateway},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if code, out := postJSON(t, side.URL+"/sse/connect", tc.body); code != tc.want {
				t.Fatalf("status = %d %v, want %d", code, out, tc.want)
			}
		})
	}

	resp, err := http.Get(side.URL + "/sse/connect")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET connect = %d", resp.StatusCode)
	}
}

func TestConnectRejectsBeyondMaxSessions(t *testing.T) {
	side := sidecar(t)
	for i := range maxSSESessions {
		id := fmt.Sprintf("fake-%d", i)
		ctx, cancel := context.WithCancel(context.Background())
		sseSessions.Store(id, &SSESession{id: id, ctx: ctx, cancel: cancel, done: make(chan struct{})})
	}
	t.Cleanup(func() {
		for i := range maxSSESessions {
			sseSessions.Delete(fmt.Sprintf("fake-%d", i))
		}
	})
	if code, _ := postJSON(t, side.URL+"/sse/connect", `{"url":"http://127.0.0.1:1"}`); code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", code)
	}

	// close-all closes (cancels) every session and reports the count.
	code, out := postJSON(t, side.URL+"/sse/close-all", "")
	if code != http.StatusOK || out["closed"] != float64(maxSSESessions) {
		t.Fatalf("close-all = %d %v", code, out)
	}
	v, _ := sseSessions.Load("fake-0")
	if v.(*SSESession).ctx.Err() == nil {
		t.Fatal("session not cancelled")
	}
}

func TestHandlerGuards(t *testing.T) {
	side := sidecar(t)
	resp, err := http.Get(side.URL + "/sse/stream?sessionId=missing")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("stream missing = %d", resp.StatusCode)
	}
	for _, p := range []string{"/sse/disconnect", "/sse/close-all"} {
		resp, err := http.Get(side.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s = %d", p, resp.StatusCode)
		}
	}
	if code, _ := postJSON(t, side.URL+"/sse/disconnect", "{"); code != http.StatusBadRequest {
		t.Fatalf("disconnect invalid = %d", code)
	}
	// Disconnecting an unknown session is a no-op success.
	if code, _ := postJSON(t, side.URL+"/sse/disconnect", `{"sessionId":"nope"}`); code != http.StatusOK {
		t.Fatalf("disconnect unknown = %d", code)
	}
}

type noFlushWriter struct{ h http.Header }

func (w *noFlushWriter) Header() http.Header         { return w.h }
func (w *noFlushWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w *noFlushWriter) WriteHeader(int)             {}

func TestStreamRequiresFlusher(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sseSessions.Store("nf", &SSESession{id: "nf", ctx: ctx, cancel: cancel, done: make(chan struct{})})
	defer sseSessions.Delete("nf")
	w := &noFlushWriter{h: http.Header{}}
	sseStreamHandler(w, httptest.NewRequest(http.MethodGet, "/sse/stream?sessionId=nf", nil))
	if clientCount("nf") != 0 {
		t.Fatal("client registered without flusher")
	}
}

func TestSessionHelpers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := &SSESession{ctx: ctx, cancel: cancel}
	a, b := make(chan SSEEvent, 1), make(chan SSEEvent) // b is unbuffered: broadcast must not block
	s.addClient(a)
	s.addClient(b)
	s.broadcast(SSEEvent{Type: "x"})
	if ev := <-a; ev.Type != "x" {
		t.Fatalf("ev = %+v", ev)
	}
	s.removeClient(a)
	if len(s.clients) != 1 || s.clients[0] != b {
		t.Fatalf("clients = %v", s.clients)
	}
	before := s.lastActive.Load()
	time.Sleep(time.Millisecond)
	s.touch()
	if s.lastActive.Load() <= before {
		t.Fatal("touch did not advance lastActive")
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(s.close)
	}
	wg.Wait()
	if ctx.Err() == nil {
		t.Fatal("close did not cancel")
	}
	if id1, id2 := sseNewSessionID(), sseNewSessionID(); id1 == id2 || len(id1) != 16 {
		t.Fatalf("ids %q %q", id1, id2)
	}
}
