package socketio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// testServer mounts a Server on a real loopback HTTP server, the way the sidecar does.
type testServer struct {
	server *Server
	url    string
}

func newTestServer(t *testing.T, config Config) *testServer {
	t.Helper()
	server := NewServer(config)
	mux := http.NewServeMux()
	server.RegisterHandlers(mux)
	httpServer := httptest.NewServer(mux)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), testWait)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			t.Errorf("shutting down Socket.IO server: %v", err)
		}
		httpServer.Close()
	})
	return &testServer{server: server, url: httpServer.URL}
}

// post sends one JSON body and returns the status and raw response body.
func (ts *testServer) post(t *testing.T, path string, body any) (int, []byte) {
	t.Helper()
	raw, err := jsonv1.Marshal(body)
	if err != nil {
		t.Fatalf("encoding request body: %v", err)
	}
	return ts.postRaw(t, path, raw)
}

// postRaw sends a raw body, for malformed-request tests.
func (ts *testServer) postRaw(t *testing.T, path string, raw []byte) (int, []byte) {
	t.Helper()
	response, err := http.Post(ts.url+path, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("reading POST %s response: %v", path, err)
	}
	return response.StatusCode, body
}

func (ts *testServer) connect(t *testing.T, request ConnectRequest) string {
	t.Helper()
	status, raw := ts.post(t, "/socketio/connect", request)
	if status != http.StatusOK {
		t.Fatalf("connect status = %d, body %s", status, raw)
	}
	var response connectResponse
	if err := jsonv1.Unmarshal(raw, &response); err != nil {
		t.Fatalf("decoding connect response %s: %v", raw, err)
	}
	if response.SessionID == "" {
		t.Fatalf("connect returned an empty session id: %s", raw)
	}
	return response.SessionID
}

// getStatus issues a GET and returns only the status code. It is only for endpoints that
// answer immediately; a successful stream would never end.
func (ts *testServer) getStatus(t *testing.T, path string) int {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.url+path, nil)
	if err != nil {
		t.Fatalf("building GET %s: %v", path, err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = response.Body.Close() }()
	_, _ = io.Copy(io.Discard, response.Body)
	return response.StatusCode
}

// rawStreamEvent mirrors StreamEvent with a raw Data payload for assertions.
type rawStreamEvent struct {
	Type      string            `json:"type"`
	SessionID string            `json:"sessionId"`
	Data      jsonv1.RawMessage `json:"data"`
	Dropped   uint64            `json:"dropped"`
}

// streamReader reads SSE data lines from an open stream response.
type streamReader struct {
	response *http.Response
	scanner  *bufio.Scanner
}

func (ts *testServer) openStream(t *testing.T, sessionID string) *streamReader {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.url+"/socketio/stream?sessionId="+sessionID, nil)
	if err != nil {
		t.Fatalf("building stream request: %v", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("opening stream: %v", err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	return &streamReader{response: response, scanner: bufio.NewScanner(response.Body)}
}

// next returns the next SSE data message, failing the test after testWait.
func (r *streamReader) next(t *testing.T) rawStreamEvent {
	t.Helper()
	type result struct {
		event rawStreamEvent
		err   error
	}
	delivered := make(chan result, 1)
	go func() {
		for r.scanner.Scan() {
			data, found := strings.CutPrefix(r.scanner.Text(), "data: ")
			if !found {
				continue
			}
			var event rawStreamEvent
			if err := jsonv1.Unmarshal([]byte(data), &event); err != nil {
				delivered <- result{err: fmt.Errorf("decoding SSE data %q: %w", data, err)}
				return
			}
			delivered <- result{event: event}
			return
		}
		if err := r.scanner.Err(); err != nil {
			delivered <- result{err: fmt.Errorf("reading stream: %w", err)}
			return
		}
		delivered <- result{err: errors.New("stream closed before the expected event")}
	}()
	select {
	case res := <-delivered:
		if res.err != nil {
			t.Fatalf("reading stream: %v", res.err)
		}
		return res.event
	case <-time.After(testWait):
		t.Fatal("timed out waiting for a stream event")
		return rawStreamEvent{}
	}
}

// expectClosed asserts the stream ends without further data messages.
func (r *streamReader) expectClosed(t *testing.T) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		for r.scanner.Scan() {
			if strings.HasPrefix(r.scanner.Text(), "data: ") {
				done <- fmt.Errorf("unexpected extra SSE data %q", r.scanner.Text())
				return
			}
		}
		done <- r.scanner.Err()
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("stream did not close cleanly: %v", err)
		}
	case <-time.After(testWait):
		t.Fatal("timed out waiting for the stream to close")
	}
}

// holdBackend accepts Socket.IO sessions and holds each connection open, reading and
// discarding whatever the client sends.
func holdBackend(t *testing.T) *httptest.Server {
	t.Helper()
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	t.Cleanup(backend.Close)
	return backend
}

func TestServerConnectStreamDisconnectFlow(t *testing.T) {
	sendEvent := make(chan struct{})
	var sendOnce sync.Once
	release := func() { sendOnce.Do(func() { close(sendEvent) }) }
	t.Cleanup(release)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		<-sendEvent
		if err := conn.WriteMessage(websocket.TextMessage, []byte(`42["message","hello"]`)); err != nil {
			t.Errorf("writing event: %v", err)
			return
		}
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(backend.Close)

	ts := newTestServer(t, Config{})
	sessionID := ts.connect(t, ConnectRequest{URL: backend.URL})
	if len(sessionID) != 64 {
		t.Fatalf("session id = %q, want 64 hex chars", sessionID)
	}
	if _, err := hex.DecodeString(sessionID); err != nil {
		t.Fatalf("session id is not hex: %v", err)
	}

	stream := ts.openStream(t, sessionID)
	if contentType := stream.response.Header.Get("Content-Type"); contentType != "text/event-stream" {
		t.Fatalf("stream content type = %q", contentType)
	}

	open := stream.next(t)
	if open.Type != StreamTypeOpen || open.SessionID != sessionID {
		t.Fatalf("first stream event = %+v, want open for %s", open, sessionID)
	}
	var openEvent OpenEvent
	if err := jsonv1.Unmarshal(open.Data, &openEvent); err != nil {
		t.Fatalf("decoding open data: %v", err)
	}
	if openEvent.SessionID != sessionID || openEvent.Namespace != "/" {
		t.Fatalf("unexpected open event: %+v", openEvent)
	}

	// The connect POST has fully returned by now, so its request context is canceled. The
	// event below is released only now: a session bound to the request context would already
	// be dead and could not deliver it. The session runs on the server lifetime context.
	release()
	event := stream.next(t)
	if event.Type != StreamTypeEvent {
		t.Fatalf("second stream event type = %q, want %q", event.Type, StreamTypeEvent)
	}
	var message Message
	if err := jsonv1.Unmarshal(event.Data, &message); err != nil {
		t.Fatalf("decoding message data: %v", err)
	}
	if message.EventName != "message" || message.Direction != "incoming" || len(message.Args) != 1 || message.Args[0] != `"hello"` {
		t.Fatalf("unexpected message: %+v", message)
	}
	if count := ts.server.manager.SessionCount(); count != 1 {
		t.Fatalf("session count after the connect request ended = %d, want 1", count)
	}

	status, raw := ts.post(t, "/socketio/disconnect", disconnectRequest{SessionID: sessionID})
	if status != http.StatusOK || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("disconnect = %d %s", status, raw)
	}

	// Terminal draining: the close event queued before the terminal signal still arrives,
	// then the done message ends the stream.
	if closeEvent := stream.next(t); closeEvent.Type != StreamTypeClose {
		t.Fatalf("third stream event type = %q, want %q", closeEvent.Type, StreamTypeClose)
	}
	done := stream.next(t)
	if done.Type != StreamTypeDone || done.SessionID != sessionID {
		t.Fatalf("terminal stream event = %+v, want done for %s", done, sessionID)
	}
	stream.expectClosed(t)

	// The drained client is no longer tracked, and disconnect stays idempotent.
	if status := ts.getStatus(t, "/socketio/stream?sessionId="+sessionID); status != http.StatusNotFound {
		t.Fatalf("stream after drain status = %d, want 404", status)
	}
	if status, _ := ts.post(t, "/socketio/disconnect", disconnectRequest{SessionID: sessionID}); status != http.StatusOK {
		t.Fatalf("idempotent disconnect status = %d", status)
	}
}

func TestServerConnectValidation(t *testing.T) {
	ts := newTestServer(t, Config{})
	tests := []struct {
		name       string
		method     string
		body       []byte
		wantStatus int
	}{
		{"wrong method", http.MethodGet, nil, http.StatusMethodNotAllowed},
		{"malformed json", http.MethodPost, []byte(`{"url":`), http.StatusBadRequest},
		{"empty body", http.MethodPost, nil, http.StatusBadRequest},
		{"bare port url", http.MethodPost, []byte(`{"url":"3001"}`), http.StatusBadRequest},
		{"invalid namespace", http.MethodPost, []byte(`{"url":"http://localhost:1","sioNamespace":"chat"}`), http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var status int
			if tt.method == http.MethodGet {
				status = ts.getStatus(t, "/socketio/connect")
			} else {
				status, _ = ts.postRaw(t, "/socketio/connect", tt.body)
			}
			if status != tt.wantStatus {
				t.Fatalf("status = %d, want %d", status, tt.wantStatus)
			}
		})
	}
	// A body over the cap is rejected while reading, before decoding.
	status, _ := ts.postRaw(t, "/socketio/connect", bytes.Repeat([]byte(" "), maxRequestBodyBytes+1))
	if status != http.StatusBadRequest {
		t.Fatalf("oversized body status = %d, want 400", status)
	}
}

func TestServerSessionIDsUnique(t *testing.T) {
	backend := holdBackend(t)
	ts := newTestServer(t, Config{})
	first := ts.connect(t, ConnectRequest{URL: backend.URL})
	second := ts.connect(t, ConnectRequest{URL: backend.URL})
	if first == second {
		t.Fatalf("two connects returned the same session id %q", first)
	}
	for _, id := range []string{first, second} {
		raw, err := hex.DecodeString(id)
		if err != nil || len(raw) != 32 {
			t.Fatalf("session id %q is not 32 random bytes as hex", id)
		}
	}
	// Wait for both handshakes to complete so test cleanup cannot reset a connection the
	// backend is still handshaking on.
	for _, id := range []string{first, second} {
		stream := ts.openStream(t, id)
		if event := stream.next(t); event.Type != StreamTypeOpen {
			t.Fatalf("first stream event = %q, want open", event.Type)
		}
	}
}

func TestServerSessionLimitStatus(t *testing.T) {
	backend := holdBackend(t)
	ts := newTestServer(t, Config{MaxSessions: 1})
	sessionID := ts.connect(t, ConnectRequest{URL: backend.URL})
	// Wait for the handshake to complete before the second connect and before cleanup.
	stream := ts.openStream(t, sessionID)
	if event := stream.next(t); event.Type != StreamTypeOpen {
		t.Fatalf("first stream event = %q, want open", event.Type)
	}
	status, raw := ts.post(t, "/socketio/connect", ConnectRequest{URL: backend.URL})
	if status != http.StatusTooManyRequests {
		t.Fatalf("second connect status = %d, want 429 (body %s)", status, raw)
	}
}

func TestServerEmit(t *testing.T) {
	received := make(chan string, 1)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Errorf("reading emitted event: %v", err)
			return
		}
		received <- string(data)
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(backend.Close)

	ts := newTestServer(t, Config{})
	sessionID := ts.connect(t, ConnectRequest{URL: backend.URL})
	stream := ts.openStream(t, sessionID)
	if event := stream.next(t); event.Type != StreamTypeOpen {
		t.Fatalf("first stream event = %q, want open", event.Type)
	}

	status, raw := ts.post(t, "/socketio/emit", emitRequest{
		SessionID: sessionID,
		EventName: "chat", Args: []string{`"hello"`, `42`},
	})
	if status != http.StatusOK {
		t.Fatalf("emit status = %d, body %s", status, raw)
	}
	var result EmitResult
	if err := jsonv1.Unmarshal(raw, &result); err != nil {
		t.Fatalf("decoding emit response %s: %v", raw, err)
	}
	if !result.OK {
		t.Fatalf("emit failed: %s", raw)
	}
	if packet := waitValue(t, received); packet != `42["chat","hello",42]` {
		t.Fatalf("emitted packet = %q", packet)
	}

	// Unknown and malformed emit requests are rejected before touching the manager.
	if status, _ := ts.post(t, "/socketio/emit", emitRequest{SessionID: "nope", EventName: "chat"}); status != http.StatusNotFound {
		t.Fatalf("emit to unknown session status = %d, want 404", status)
	}
	if status, _ := ts.post(t, "/socketio/emit", map[string]string{"eventName": "chat"}); status != http.StatusBadRequest {
		t.Fatalf("emit without sessionId status = %d, want 400", status)
	}
	if status := ts.getStatus(t, "/socketio/emit"); status != http.StatusMethodNotAllowed {
		t.Fatalf("GET emit status = %d, want 405", status)
	}
}

func TestServerEmitAck(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Errorf("reading ack event: %v", err)
			return
		}
		payload := strings.TrimPrefix(string(data), "42")
		digits := 0
		for digits < len(payload) && payload[digits] >= '0' && payload[digits] <= '9' {
			digits++
		}
		if digits == 0 {
			t.Errorf("event has no ack id: %q", data)
			return
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte("43"+payload[:digits]+`["ok",1]`))
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(backend.Close)

	ts := newTestServer(t, Config{})
	sessionID := ts.connect(t, ConnectRequest{URL: backend.URL})
	stream := ts.openStream(t, sessionID)
	if event := stream.next(t); event.Type != StreamTypeOpen {
		t.Fatalf("first stream event = %q, want open", event.Type)
	}

	status, raw := ts.post(t, "/socketio/emit", emitRequest{
		SessionID: sessionID,
		EventName: "greet", Args: []string{`"world"`}, Ack: true,
	})
	if status != http.StatusOK {
		t.Fatalf("emit status = %d, body %s", status, raw)
	}
	var result EmitResult
	if err := jsonv1.Unmarshal(raw, &result); err != nil {
		t.Fatalf("decoding emit response %s: %v", raw, err)
	}
	if !result.OK || result.AckID == 0 {
		t.Fatalf("emit with ack = %s, want ok with an ack id", raw)
	}

	ack := stream.next(t)
	if ack.Type != StreamTypeAck {
		t.Fatalf("stream event type = %q, want %q", ack.Type, StreamTypeAck)
	}
	var ackEvent AckEvent
	if err := jsonv1.Unmarshal(ack.Data, &ackEvent); err != nil {
		t.Fatalf("decoding ack data: %v", err)
	}
	if ackEvent.AckID != result.AckID || ackEvent.EventName != "greet" || len(ackEvent.Args) != 2 || ackEvent.Args[0] != `"ok"` || ackEvent.Args[1] != "1" {
		t.Fatalf("unexpected ack event: %+v (emit result %s)", ackEvent, raw)
	}
}

func TestServerEmitBeforeReady(t *testing.T) {
	// The backend completes the Engine.IO open but never answers the Socket.IO namespace
	// connect, so the session never becomes ready.
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrading: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(testOpenPacket)); err != nil {
			t.Errorf("writing open packet: %v", err)
			return
		}
		_, _, _ = conn.ReadMessage() // the namespace connect packet, never answered
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(backend.Close)

	ts := newTestServer(t, Config{})
	sessionID := ts.connect(t, ConnectRequest{URL: backend.URL})
	status, raw := ts.post(t, "/socketio/emit", emitRequest{SessionID: sessionID, EventName: "chat"})
	if status != http.StatusOK {
		t.Fatalf("emit status = %d, body %s", status, raw)
	}
	var result EmitResult
	if err := jsonv1.Unmarshal(raw, &result); err != nil {
		t.Fatalf("decoding emit response %s: %v", raw, err)
	}
	if result.OK || result.Error != "Socket.IO is not connected" {
		t.Fatalf("emit before ready = %s, want ok:false with the not-connected error", raw)
	}
}

func TestServerStreamValidation(t *testing.T) {
	ts := newTestServer(t, Config{})
	if status := ts.getStatus(t, "/socketio/stream"); status != http.StatusBadRequest {
		t.Fatalf("stream without sessionId status = %d, want 400", status)
	}
	if status := ts.getStatus(t, "/socketio/stream?sessionId=nope"); status != http.StatusNotFound {
		t.Fatalf("stream for unknown session status = %d, want 404", status)
	}
	if status, _ := ts.post(t, "/socketio/stream", map[string]string{"sessionId": "x"}); status != http.StatusMethodNotAllowed {
		t.Fatalf("POST stream status = %d, want 405", status)
	}

	// One stream per session: a second concurrent attach is refused with 409.
	backend := holdBackend(t)
	sessionID := ts.connect(t, ConnectRequest{URL: backend.URL})
	first := ts.openStream(t, sessionID)
	if event := first.next(t); event.Type != StreamTypeOpen {
		t.Fatalf("first stream event = %q, want open", event.Type)
	}
	if status := ts.getStatus(t, "/socketio/stream?sessionId="+sessionID); status != http.StatusConflict {
		t.Fatalf("second concurrent stream status = %d, want 409", status)
	}
}

func TestServerStreamRedactsSecrets(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		// Echo the credentials back in an event arg and in an ack arg: the stream must
		// never carry them.
		if err := conn.WriteMessage(websocket.TextMessage, []byte(`42["echo","header-secret and query-secret"]`)); err != nil {
			t.Errorf("writing echo event: %v", err)
			return
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Errorf("reading emit: %v", err)
			return
		}
		payload := strings.TrimPrefix(string(data), "42")
		digits := 0
		for digits < len(payload) && payload[digits] >= '0' && payload[digits] <= '9' {
			digits++
		}
		if digits > 0 {
			_ = conn.WriteMessage(websocket.TextMessage, []byte("43"+payload[:digits]+`["query-secret"]`))
		}
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(backend.Close)

	ts := newTestServer(t, Config{})
	sessionID := ts.connect(t, ConnectRequest{
		URL:     backend.URL,
		Headers: map[string]string{"Authorization": "Bearer header-secret"},
		Query:   url.Values{"api_key": {"query-secret"}},
	})
	stream := ts.openStream(t, sessionID)

	open := stream.next(t)
	if strings.Contains(string(open.Data), "header-secret") || strings.Contains(string(open.Data), "query-secret") {
		t.Fatalf("open event leaked a secret: %s", open.Data)
	}
	event := stream.next(t)
	if event.Type != StreamTypeEvent {
		t.Fatalf("second stream event type = %q, want %q", event.Type, StreamTypeEvent)
	}
	if strings.Contains(string(event.Data), "header-secret") || strings.Contains(string(event.Data), "query-secret") {
		t.Fatalf("event leaked a secret: %s", event.Data)
	}
	if !strings.Contains(string(event.Data), "[REDACTED]") {
		t.Fatalf("event args were not redacted: %s", event.Data)
	}

	// Ack args are redacted too.
	status, _ := ts.post(t, "/socketio/emit", emitRequest{SessionID: sessionID, EventName: "ask", Ack: true})
	if status != http.StatusOK {
		t.Fatalf("emit status = %d", status)
	}
	ack := stream.next(t)
	if ack.Type != StreamTypeAck {
		t.Fatalf("stream event type = %q, want %q", ack.Type, StreamTypeAck)
	}
	if strings.Contains(string(ack.Data), "query-secret") || !strings.Contains(string(ack.Data), "[REDACTED]") {
		t.Fatalf("ack event not redacted: %s", ack.Data)
	}
}

func TestServerStreamDrainsAfterSessionEnd(t *testing.T) {
	// The backend sends three events and then drops the connection without a close frame,
	// so the session ends on its own.
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		for _, event := range []string{`42["tick",1]`, `42["tick",2]`, `42["tick",3]`} {
			if err := conn.WriteMessage(websocket.TextMessage, []byte(event)); err != nil {
				t.Errorf("writing event: %v", err)
				return
			}
		}
	}))
	t.Cleanup(backend.Close)

	ts := newTestServer(t, Config{})
	sessionID := ts.connect(t, ConnectRequest{URL: backend.URL})

	// Let the session finish before attaching, so every event comes from the queue.
	deadline := time.Now().Add(testWait)
	for ts.server.manager.SessionCount() != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if ts.server.manager.SessionCount() != 0 {
		t.Fatal("session did not end after the backend dropped the connection")
	}

	stream := ts.openStream(t, sessionID)
	wantTypes := []string{StreamTypeOpen, StreamTypeEvent, StreamTypeEvent, StreamTypeEvent, StreamTypeClose, StreamTypeDone}
	for i, want := range wantTypes {
		event := stream.next(t)
		if event.Type != want {
			t.Fatalf("event %d type = %q, want %q", i, event.Type, want)
		}
		if event.SessionID != sessionID {
			t.Fatalf("event %d session = %q, want %q", i, event.SessionID, sessionID)
		}
	}
	stream.expectClosed(t)

	// The drained client was untracked.
	if status := ts.getStatus(t, "/socketio/stream?sessionId="+sessionID); status != http.StatusNotFound {
		t.Fatalf("stream after drain status = %d, want 404", status)
	}
}

func TestServerShutdown(t *testing.T) {
	backend := holdBackend(t)
	ts := newTestServer(t, Config{})
	sessionID := ts.connect(t, ConnectRequest{URL: backend.URL})
	stream := ts.openStream(t, sessionID)
	if event := stream.next(t); event.Type != StreamTypeOpen {
		t.Fatalf("first stream event = %q, want open", event.Type)
	}

	ctx, cancel := context.WithTimeout(context.Background(), testWait)
	defer cancel()
	if err := ts.server.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}

	// The attached stream drains and ends with the done message.
	for {
		event := stream.next(t)
		if event.Type == StreamTypeDone {
			break
		}
	}
	stream.expectClosed(t)

	// New connects are refused, and a second shutdown is a no-op.
	status, _ := ts.post(t, "/socketio/connect", ConnectRequest{URL: backend.URL})
	if status != http.StatusServiceUnavailable {
		t.Fatalf("connect after shutdown status = %d, want 503", status)
	}
	if err := ts.server.Shutdown(ctx); err != nil {
		t.Fatalf("second shutdown: %v", err)
	}
}

// runConcurrentClient exercises one full client lifecycle against the server and returns
// the first error encountered. It avoids testing.T so it can run in its own goroutine.
func runConcurrentClient(serverURL, backendURL string) error {
	ctx, cancel := context.WithTimeout(context.Background(), testWait)
	defer cancel()

	raw, err := jsonv1.Marshal(ConnectRequest{URL: backendURL})
	if err != nil {
		return err
	}
	response, err := http.Post(serverURL+"/socketio/connect", "application/json", bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		return fmt.Errorf("connect body: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("connect status %d: %s", response.StatusCode, body)
	}
	var connected connectResponse
	if err := jsonv1.Unmarshal(body, &connected); err != nil {
		return fmt.Errorf("connect decode: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, serverURL+"/socketio/stream?sessionId="+connected.SessionID, nil)
	if err != nil {
		return err
	}
	stream, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("stream: %w", err)
	}
	defer func() { _ = stream.Body.Close() }()
	scanner := bufio.NewScanner(stream.Body)
	readEvent := func() (rawStreamEvent, error) {
		for scanner.Scan() {
			data, found := strings.CutPrefix(scanner.Text(), "data: ")
			if !found {
				continue
			}
			var event rawStreamEvent
			if err := jsonv1.Unmarshal([]byte(data), &event); err != nil {
				return rawStreamEvent{}, err
			}
			return event, nil
		}
		return rawStreamEvent{}, fmt.Errorf("stream closed: %w", scanner.Err())
	}
	open, err := readEvent()
	if err != nil {
		return fmt.Errorf("open event: %w", err)
	}
	if open.Type != StreamTypeOpen {
		return fmt.Errorf("first event type %q, want open", open.Type)
	}

	emitBody, err := jsonv1.Marshal(emitRequest{SessionID: connected.SessionID, EventName: "tick"})
	if err != nil {
		return err
	}
	emitResponse, err := http.Post(serverURL+"/socketio/emit", "application/json", bytes.NewReader(emitBody))
	if err != nil {
		return fmt.Errorf("emit: %w", err)
	}
	_, _ = io.Copy(io.Discard, emitResponse.Body)
	_ = emitResponse.Body.Close()
	if emitResponse.StatusCode != http.StatusOK {
		return fmt.Errorf("emit status %d", emitResponse.StatusCode)
	}

	disconnectBody, err := jsonv1.Marshal(disconnectRequest(connected))
	if err != nil {
		return err
	}
	disconnectResponse, err := http.Post(serverURL+"/socketio/disconnect", "application/json", bytes.NewReader(disconnectBody))
	if err != nil {
		return fmt.Errorf("disconnect: %w", err)
	}
	_, _ = io.Copy(io.Discard, disconnectResponse.Body)
	_ = disconnectResponse.Body.Close()

	for {
		event, err := readEvent()
		if err != nil {
			return fmt.Errorf("drain: %w", err)
		}
		if event.Type == StreamTypeDone {
			return nil
		}
	}
}

func TestServerConcurrentClients(t *testing.T) {
	backend := holdBackend(t)
	ts := newTestServer(t, Config{})

	const clients = 8
	var wg sync.WaitGroup
	errs := make(chan error, clients)
	for range clients {
		wg.Go(func() {
			if err := runConcurrentClient(ts.url, backend.URL); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent client: %v", err)
	}
}
