package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type capturedRuntimeCall struct {
	method   string
	id       string
	session  string
	protocol string
	params   map[string]any
	headers  http.Header
}

type runtimeSessionFake struct {
	mu          sync.Mutex
	version     string
	sessions    map[string]bool
	next        int
	initialized int
	calls       []capturedRuntimeCall
}

func newRuntimeSessionFake(t *testing.T, version string) (*httptest.Server, *runtimeSessionFake) {
	t.Helper()
	fake := &runtimeSessionFake{version: version, sessions: make(map[string]bool)}
	server := httptest.NewServer(http.HandlerFunc(fake.serveHTTP))
	t.Cleanup(server.Close)
	return server, fake
}

func (f *runtimeSessionFake) serveHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var message struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params map[string]any  `json:"params"`
	}
	_ = json.Unmarshal(raw, &message)
	call := capturedRuntimeCall{
		method:   message.Method,
		id:       string(message.ID),
		session:  r.Header.Get(sessionHeader),
		protocol: r.Header.Get(protocolVersionHeader),
		params:   message.Params,
		headers:  r.Header.Clone(),
	}
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.mu.Unlock()

	if message.Method == "initialize" {
		f.mu.Lock()
		f.next++
		f.initialized++
		id := fmt.Sprintf("session-%d", f.next)
		f.sessions[id] = true
		f.mu.Unlock()
		w.Header().Set(sessionHeader, id)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progress\":1}}\n\n")
		fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"protocolVersion\":%q,\"capabilities\":{\"tools\":{}},\"serverInfo\":{\"name\":\"legacy-demo\",\"version\":\"1.4.0\"},\"instructions\":\"Use echo.\"}}\n\n", message.ID, f.version)
		return
	}

	f.mu.Lock()
	valid := f.sessions[call.session]
	f.mu.Unlock()
	if call.session == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":null,"error":{"code":-32000,"message":"No valid session ID provided"}}`)
		return
	}
	if !valid {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":null,"error":{"code":-32001,"message":"Session not found"}}`)
		return
	}
	if message.Method == "notifications/initialized" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch message.Method {
	case methodToolsList:
		writeRuntimeResult(w, message.ID, `{"tools":[{"name":"echo","inputSchema":{"type":"object","properties":{"text":{"type":"string"}}}}]}`)
	case methodToolsCall:
		arguments, _ := message.Params["arguments"].(map[string]any)
		writeRuntimeResult(w, message.ID, fmt.Sprintf(`{"content":[{"type":"text","text":"echo: %v"}]}`, arguments["text"]))
	default:
		writeRuntimeResult(w, message.ID, `{"resultType":"complete"}`)
	}
}

func writeRuntimeResult(w http.ResponseWriter, id json.RawMessage, result string) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, id, result)
}

func (f *runtimeSessionFake) expire() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions = make(map[string]bool)
}

func (f *runtimeSessionFake) snapshot() (int, []capturedRuntimeCall) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.initialized, append([]capturedRuntimeCall(nil), f.calls...)
}

func runtimeRequest(endpoint, method string) HTTPRequest {
	return HTTPRequest{
		URL:       endpoint,
		MCPMethod: method,
		Client:    ClientInfo{Name: "adOmnia", Version: "test"},
	}
}

func TestClientHandshakeNegotiatesAndReusesSession(t *testing.T) {
	server, fake := newRuntimeSessionFake(t, "2025-06-18")
	client := NewClient(NewHTTPSender(server.Client()), ClientOptions{MaxSessions: 4})
	t.Cleanup(func() { _ = client.Close() })

	discovered, err := client.Call(t.Context(), runtimeRequest(server.URL, methodDiscover))
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if discovered.ServerName != "legacy-demo" || discovered.ProtocolVersion != "2025-06-18" {
		t.Fatalf("discover = %+v", discovered)
	}
	if len(discovered.Notifications) != 1 {
		t.Fatalf("initialize notifications = %+v", discovered.Notifications)
	}

	listed, err := client.Call(t.Context(), runtimeRequest(server.URL, methodToolsList))
	if err != nil || len(listed.Tools) != 1 || listed.ProtocolVersion != "2025-06-18" {
		t.Fatalf("tools/list = %+v, err = %v", listed, err)
	}
	call := runtimeRequest(server.URL, methodToolsCall)
	call.MCPName = "echo"
	call.MCPArguments = `{"text":"hi"}`
	called, err := client.Call(t.Context(), call)
	if err != nil || len(called.Content) != 1 || called.Content[0].Text != "echo: hi" {
		t.Fatalf("tools/call = %+v, err = %v", called, err)
	}

	initialized, calls := fake.snapshot()
	if initialized != 1 {
		t.Fatalf("initialize ran %d times, want one reusable session", initialized)
	}
	methods := make([]string, 0, len(calls))
	ids := make(map[string]bool)
	for _, captured := range calls {
		methods = append(methods, captured.method)
		if captured.id != "" && captured.id != "null" {
			if ids[captured.id] {
				t.Errorf("duplicate JSON-RPC id %s", captured.id)
			}
			ids[captured.id] = true
		}
	}
	wantMethods := []string{methodDiscover, "initialize", "notifications/initialized", methodToolsList, methodToolsCall}
	if strings.Join(methods, ",") != strings.Join(wantMethods, ",") {
		t.Fatalf("methods = %s, want %s", strings.Join(methods, ","), strings.Join(wantMethods, ","))
	}
	if got := calls[1].params["protocolVersion"]; got != latestSessionProtocolVersion {
		t.Errorf("initialize offered %v, want %s", got, latestSessionProtocolVersion)
	}
	for _, captured := range calls[3:] {
		if captured.session != "session-1" || captured.protocol != "2025-06-18" {
			t.Errorf("%s session = %q, protocol = %q", captured.method, captured.session, captured.protocol)
		}
		if _, present := captured.params["_meta"]; present {
			t.Errorf("%s carried stateless _meta", captured.method)
		}
	}
	if got := client.SessionCount(); got != 1 {
		t.Errorf("SessionCount = %d, want 1", got)
	}
}

func TestClientRehandshakesOnceAfterSession404(t *testing.T) {
	server, fake := newRuntimeSessionFake(t, latestSessionProtocolVersion)
	client := NewClient(NewHTTPSender(server.Client()))
	t.Cleanup(func() { _ = client.Close() })
	req := runtimeRequest(server.URL, methodToolsList)
	req.MCPProtocolVersion = latestSessionProtocolVersion

	if _, err := client.Call(t.Context(), req); err != nil {
		t.Fatalf("first call: %v", err)
	}
	fake.expire()
	response, err := client.Call(t.Context(), req)
	if err != nil || len(response.Tools) != 1 {
		t.Fatalf("call after expiry = %+v, err = %v", response, err)
	}
	initialized, calls := fake.snapshot()
	if initialized != 2 {
		t.Fatalf("initialize ran %d times, want two", initialized)
	}
	var listCalls int
	for _, captured := range calls {
		if captured.method == methodToolsList {
			listCalls++
		}
	}
	if listCalls != 3 { // initial call, expired attempt, successful retry
		t.Fatalf("tools/list attempts = %d, want 3", listCalls)
	}
}

func TestClientSessionVersionHeaderCompatibility(t *testing.T) {
	server, fake := newRuntimeSessionFake(t, "2025-03-26")
	client := NewClient(NewHTTPSender(server.Client()))
	t.Cleanup(func() { _ = client.Close() })
	req := runtimeRequest(server.URL, methodToolsList)
	req.MCPProtocolVersion = "2025-03-26"
	if _, err := client.Call(t.Context(), req); err != nil {
		t.Fatalf("call: %v", err)
	}
	_, calls := fake.snapshot()
	last := calls[len(calls)-1]
	if last.protocol != "" {
		t.Errorf("2025-03-26 sent protocol header %q", last.protocol)
	}
	if got := calls[0].params["protocolVersion"]; got != "2025-03-26" {
		t.Errorf("initialize offered %v", got)
	}
}

func TestClientAcceptsSupportedNegotiatedVersion(t *testing.T) {
	server, _ := newRuntimeSessionFake(t, "2025-06-18")
	client := NewClient(NewHTTPSender(server.Client()))
	t.Cleanup(func() { _ = client.Close() })
	req := runtimeRequest(server.URL, methodToolsList)
	req.MCPProtocolVersion = latestSessionProtocolVersion
	response, err := client.Call(t.Context(), req)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if response.ProtocolVersion != "2025-06-18" {
		t.Fatalf("negotiated protocol = %q, want server's supported version", response.ProtocolVersion)
	}
}

func TestClientCorrelatesStreamedResponsesAndNotifications(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var message struct {
			ID json.RawMessage `json:"id"`
		}
		_ = json.Unmarshal(raw, &message)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"id\":999999,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"wrong\"}]}}\n\n")
		fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progress\":2}}\n\n")
		fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"right\"}]}}\n\n", message.ID)
	}))
	t.Cleanup(server.Close)
	client := NewClient(NewHTTPSender(server.Client()))
	t.Cleanup(func() { _ = client.Close() })
	req := runtimeRequest(server.URL, methodToolsCall)
	req.MCPName = "echo"
	req.MCPProtocolVersion = DefaultProtocolVersion
	response, err := client.Call(t.Context(), req)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if len(response.Content) != 1 || response.Content[0].Text != "right" {
		t.Fatalf("correlated content = %+v", response.Content)
	}
	if len(response.Notifications) != 1 || response.Notifications[0].Method != "notifications/progress" {
		t.Fatalf("notifications = %+v", response.Notifications)
	}
}

func TestClientRejectsMismatchedResponseID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":999999,"result":{"resultType":"complete"}}`)
	}))
	t.Cleanup(server.Close)
	client := NewClient(NewHTTPSender(server.Client()))
	t.Cleanup(func() { _ = client.Close() })
	req := runtimeRequest(server.URL, methodToolsList)
	req.MCPProtocolVersion = DefaultProtocolVersion
	response, err := client.Call(t.Context(), req)
	if err == nil || !strings.Contains(err.Error(), "expected JSON-RPC response id") {
		t.Fatalf("error = %v, response = %+v", err, response)
	}
	if response.ResultType != "" {
		t.Fatalf("mismatched result was applied: %+v", response)
	}
}

func TestClientCancelInterruptsHandshake(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(started) })
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})
	client := NewClient(NewHTTPSender(server.Client()))
	t.Cleanup(func() { _ = client.Close() })
	req := runtimeRequest(server.URL, methodToolsList)
	req.MCPProtocolVersion = latestSessionProtocolVersion
	req.RequestID = "cancel-handshake"
	type callResult struct {
		response MCPResponse
		err      error
	}
	done := make(chan callResult, 1)
	go func() {
		response, err := client.Call(context.Background(), req)
		done <- callResult{response: response, err: err}
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("initialize did not start")
	}
	client.Cancel(req.RequestID)
	select {
	case result := <-done:
		if !errors.Is(result.err, context.Canceled) {
			t.Fatalf("cancellation error = %v, response = %+v", result.err, result.response)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("call did not exit after cancellation")
	}
}

func TestClientSessionRegistryIsBounded(t *testing.T) {
	sender := SenderFunc(func(_ context.Context, req HTTPRequest) (HTTPResponse, error) {
		var message struct {
			ID json.RawMessage `json:"id"`
		}
		if err := json.Unmarshal([]byte(req.Body), &message); err != nil {
			return HTTPResponse{}, err
		}
		return HTTPResponse{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Headers:    []KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}},
			Body:       fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"resultType":"complete"}}`, message.ID),
		}, nil
	})
	client := NewClient(sender, ClientOptions{MaxSessions: 2})
	t.Cleanup(func() { _ = client.Close() })
	for i := range 5 {
		req := runtimeRequest(fmt.Sprintf("http://example.test/mcp/%d", i), methodToolsList)
		req.MCPProtocolVersion = DefaultProtocolVersion
		if _, err := client.Call(t.Context(), req); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if got := client.SessionCount(); got != 2 {
		t.Fatalf("SessionCount = %d, want bounded value 2", got)
	}
}
