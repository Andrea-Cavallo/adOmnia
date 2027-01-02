package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestProtocolVersionsListsStatelessAndSessionRevisions(t *testing.T) {
	want := []string{DefaultProtocolVersion, "2025-11-25", "2025-06-18", "2025-03-26"}
	got := ProtocolVersions()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ProtocolVersions = %v, want %v", got, want)
	}
	got[0] = "mutated"
	if again := ProtocolVersions(); again[0] != DefaultProtocolVersion {
		t.Fatal("ProtocolVersions shared its backing array")
	}
	spoken := spokenProtocolVersions()
	for _, version := range want {
		if !strings.Contains(spoken, version) {
			t.Errorf("spokenProtocolVersions = %q, missing %s", spoken, version)
		}
	}
}

// TestEndpointKeyIgnoresHeaderOrderAndReservedRows verifies that the session
// registry key does not depend on header order and skips reserved rows.
func TestEndpointKeyIgnoresHeaderOrderAndReservedRows(t *testing.T) {
	rows := func(order ...int) []KeyValue {
		all := []KeyValue{
			{Key: "X-B", Value: "2", Enabled: true},
			{Key: "X-A", Value: "1", Enabled: true},
			{Key: "X-A", Value: "0", Enabled: true},
			{Key: "Mcp-Session-Id", Value: "reserved", Enabled: true},
			{Key: "X-Disabled", Value: "off", Enabled: false},
			{Key: "  ", Value: "blank", Enabled: true},
		}
		out := make([]KeyValue, 0, len(order))
		for _, index := range order {
			out = append(out, all[index])
		}
		return out
	}
	base := HTTPRequest{WorkspaceID: "w", URL: " http://example.test/mcp ", Headers: rows(0, 1, 2, 3, 4, 5)}
	shuffled := HTTPRequest{WorkspaceID: "w", URL: "http://example.test/mcp", Headers: rows(2, 0, 1, 5, 3, 4)}
	first, err := endpointKey(base)
	if err != nil {
		t.Fatalf("endpointKey: %v", err)
	}
	second, err := endpointKey(shuffled)
	if err != nil {
		t.Fatalf("endpointKey: %v", err)
	}
	if first != second {
		t.Fatalf("header order changed the endpoint key: %s vs %s", first, second)
	}
	changed := HTTPRequest{WorkspaceID: "w", URL: "http://example.test/mcp", Headers: rows(0, 1, 2, 3, 4, 5)}
	changed.Headers[1].Value = "9"
	third, err := endpointKey(changed)
	if err != nil {
		t.Fatalf("endpointKey: %v", err)
	}
	if third == first {
		t.Fatal("a changed header value must change the endpoint key")
	}
}

func TestClientRejectsUnsupportedProtocolVersions(t *testing.T) {
	t.Run("http transport with an unknown revision", func(t *testing.T) {
		client := NewClient(statelessResultSender(t))
		t.Cleanup(func() { _ = client.Close() })
		req := runtimeRequest("http://example.test/mcp", methodToolsList)
		req.MCPProtocolVersion = "1900-01-01"
		response, err := client.Call(t.Context(), req)
		if err == nil || !strings.Contains(err.Error(), "adOmnia does not speak MCP 1900-01-01") {
			t.Fatalf("error = %v", err)
		}
		if response.ProtocolVersion != "1900-01-01" {
			t.Errorf("ProtocolVersion = %q", response.ProtocolVersion)
		}
	})

	t.Run("stdio transport with an unknown revision", func(t *testing.T) {
		client := NewClient(statelessResultSender(t))
		t.Cleanup(func() { _ = client.Close() })
		req := runtimeRequest("", methodToolsList)
		req.Transport = TransportStdio
		req.Stdio = &StdioConfig{SessionID: "session", Command: "some-command"}
		req.MCPProtocolVersion = "1900-01-01"
		_, err := client.Call(t.Context(), req)
		if err == nil || !strings.Contains(err.Error(), "adOmnia does not speak MCP 1900-01-01") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("unknown method fails validation inside send", func(t *testing.T) {
		client := NewClient(statelessResultSender(t))
		t.Cleanup(func() { _ = client.Close() })
		req := runtimeRequest("http://example.test/mcp", "sampling/createMessage")
		if _, err := client.Call(t.Context(), req); err == nil || !strings.Contains(err.Error(), "not a supported MCP method") {
			t.Fatalf("error = %v", err)
		}
	})
}

// TestClientSessionFallbackReturnsStatelessErrorWhenHandshakeFails covers the
// stateless to session fallback when no protocol revision was requested.
func TestClientSessionFallbackReturnsStatelessErrorWhenHandshakeFails(t *testing.T) {
	statelessRejection := func(id json.RawMessage) HTTPResponse {
		return HTTPResponse{
			StatusCode: 400,
			Status:     "400 Bad Request",
			Headers:    []KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}},
			Body:       fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32000,"message":"stateless rejected"}}`, id),
		}
	}
	parse := func(req HTTPRequest) (json.RawMessage, string, error) {
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.Unmarshal([]byte(req.Body), &message); err != nil {
			return nil, "", err
		}
		return message.ID, message.Method, nil
	}

	t.Run("handshake fails while the context is alive", func(t *testing.T) {
		var initializeCalls atomic.Int32
		sender := SenderFunc(func(_ context.Context, req HTTPRequest) (HTTPResponse, error) {
			id, method, err := parse(req)
			if err != nil {
				return HTTPResponse{}, err
			}
			if method == "initialize" {
				initializeCalls.Add(1)
				return HTTPResponse{}, errors.New("handshake dial failed")
			}
			return statelessRejection(id), nil
		})
		client := NewClient(sender)
		t.Cleanup(func() { _ = client.Close() })
		// No MCPProtocolVersion: the client tries stateless first, then falls back.
		response, err := client.Call(t.Context(), runtimeRequest("http://example.test/mcp", methodToolsList))
		if err != nil {
			t.Fatalf("the stateless answer must be returned, got error %v", err)
		}
		if response.RPCErrorCode != -32000 || response.RPCErrorMessage != "stateless rejected" {
			t.Fatalf("response = %+v, want the stateless RPC error", response)
		}
		if got := initializeCalls.Load(); got != 1 {
			t.Fatalf("initialize ran %d times, want one fallback attempt", got)
		}
	})

	t.Run("handshake fails because the context was canceled", func(t *testing.T) {
		initializeStarted := make(chan struct{})
		sender := SenderFunc(func(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
			id, method, err := parse(req)
			if err != nil {
				return HTTPResponse{}, err
			}
			if method == "initialize" {
				close(initializeStarted)
				<-ctx.Done()
				return HTTPResponse{}, ctx.Err()
			}
			return statelessRejection(id), nil
		})
		client := NewClient(sender)
		t.Cleanup(func() { _ = client.Close() })
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			_, err := client.Call(ctx, runtimeRequest("http://example.test/mcp", methodToolsList))
			done <- err
		}()
		select {
		case <-initializeStarted:
		case <-time.After(2 * time.Second):
			t.Fatal("fallback initialize did not start")
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("call did not return after cancellation")
		}
	})
}

// TestClientReusesKnownSessionWithoutExplicitVersion verifies that a call
// without a protocol revision reuses the session opened by an earlier call.
func TestClientReusesKnownSessionWithoutExplicitVersion(t *testing.T) {
	server, fake := newRuntimeSessionFake(t, latestSessionProtocolVersion)
	client := NewClient(NewHTTPSender(server.Client()))
	t.Cleanup(func() { _ = client.Close() })

	first := runtimeRequest(server.URL, methodToolsList)
	first.MCPProtocolVersion = latestSessionProtocolVersion
	if _, err := client.Call(t.Context(), first); err != nil {
		t.Fatalf("first call: %v", err)
	}
	second, err := client.Call(t.Context(), runtimeRequest(server.URL, methodToolsList))
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if len(second.Tools) != 1 {
		t.Fatalf("second call tools = %+v", second.Tools)
	}
	initialized, calls := fake.snapshot()
	if initialized != 1 {
		t.Fatalf("initialize ran %d times, want the session to be reused", initialized)
	}
	last := calls[len(calls)-1]
	if last.method != methodToolsList || last.session != "session-1" {
		t.Fatalf("last call = %+v, want tools/list inside session-1", last)
	}
}

// TestClientRehandshakeFailurePropagates verifies that a failed re-handshake
// after a session 404 returns the handshake error.
func TestClientRehandshakeFailurePropagates(t *testing.T) {
	var initializeCalls atomic.Int32
	sender := SenderFunc(func(_ context.Context, req HTTPRequest) (HTTPResponse, error) {
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.Unmarshal([]byte(req.Body), &message); err != nil {
			return HTTPResponse{}, err
		}
		jsonHeaders := []KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}}
		switch message.Method {
		case "initialize":
			if initializeCalls.Add(1) > 1 {
				return HTTPResponse{}, errors.New("re-handshake dial failed")
			}
			return HTTPResponse{
				StatusCode: 200,
				Status:     "200 OK",
				Headers:    append(jsonHeaders, KeyValue{Key: sessionHeader, Value: "s1", Enabled: true}),
				Body:       fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":%q}}`, message.ID, latestSessionProtocolVersion),
			}, nil
		case "notifications/initialized":
			return HTTPResponse{StatusCode: 202, Status: "202 Accepted", Headers: jsonHeaders}, nil
		default:
			return HTTPResponse{
				StatusCode: 404,
				Status:     "404 Not Found",
				Headers:    jsonHeaders,
				Body:       fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32001,"message":"Session not found"}}`, message.ID),
			}, nil
		}
	})
	client := NewClient(sender)
	t.Cleanup(func() { _ = client.Close() })
	req := runtimeRequest("http://example.test/mcp", methodToolsList)
	req.MCPProtocolVersion = latestSessionProtocolVersion
	_, err := client.Call(t.Context(), req)
	if err == nil || !strings.Contains(err.Error(), "re-handshake dial failed") {
		t.Fatalf("error = %v, want the re-handshake failure", err)
	}
	if got := initializeCalls.Load(); got != 2 {
		t.Fatalf("initialize ran %d times, want 2", got)
	}
}

// handshakeScript drives the initialize and notifications/initialized exchanges
// of a session handshake without a server.
type handshakeScript struct {
	initialize func(id json.RawMessage) (HTTPResponse, error)
	ack        func() (HTTPResponse, error)
}

func scriptedHandshakeSender(t *testing.T, script handshakeScript) SenderFunc {
	t.Helper()
	return SenderFunc(func(_ context.Context, req HTTPRequest) (HTTPResponse, error) {
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.Unmarshal([]byte(req.Body), &message); err != nil {
			return HTTPResponse{}, err
		}
		switch message.Method {
		case "initialize":
			return script.initialize(message.ID)
		case "notifications/initialized":
			if script.ack != nil {
				return script.ack()
			}
			return HTTPResponse{StatusCode: 202, Status: "202 Accepted", Headers: []KeyValue{}}, nil
		default:
			return HTTPResponse{}, fmt.Errorf("unexpected method %q", message.Method)
		}
	})
}

func initializeAcceptedWithID(id json.RawMessage, sessionID string) (HTTPResponse, error) {
	return HTTPResponse{
		StatusCode: 200,
		Status:     "200 OK",
		Headers: []KeyValue{
			{Key: "Content-Type", Value: "application/json", Enabled: true},
			{Key: sessionHeader, Value: sessionID, Enabled: true},
		},
		Body: fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":%q}}`, id, latestSessionProtocolVersion),
	}, nil
}

func initializeAccepted(id json.RawMessage) (HTTPResponse, error) {
	return initializeAcceptedWithID(id, "session-1")
}

func jsonHandshakeResponse(id json.RawMessage, statusCode int, status, body string) HTTPResponse {
	return HTTPResponse{
		StatusCode: statusCode,
		Status:     status,
		Headers:    []KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}},
		Body:       body,
	}
}

// TestClientHandshakeFailureMatrix covers the initialize and acknowledge
// failure branches of the session handshake.
func TestClientHandshakeFailureMatrix(t *testing.T) {
	cases := []struct {
		name         string
		script       handshakeScript
		want         string
		wantResponse string
	}{
		{
			name: "initialize answered with an RPC error",
			script: handshakeScript{initialize: func(id json.RawMessage) (HTTPResponse, error) {
				return jsonHandshakeResponse(id, 200, "200 OK", fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32000,"message":"initialize refused"}}`, id)), nil
			}},
			want: "the server did not accept MCP initialize: initialize refused",
		},
		{
			name: "initialize answered with an HTTP status",
			script: handshakeScript{initialize: func(id json.RawMessage) (HTTPResponse, error) {
				return jsonHandshakeResponse(id, 500, "500 Internal Server Error", fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{}}`, id)), nil
			}},
			want: "the server did not accept MCP initialize: 500 Internal Server Error",
		},
		{
			name: "initialize answered with a bare HTTP status",
			script: handshakeScript{initialize: func(id json.RawMessage) (HTTPResponse, error) {
				return jsonHandshakeResponse(id, 500, "", fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{}}`, id)), nil
			}},
			want: "the server did not accept MCP initialize: HTTP 500",
		},
		{
			name: "initialize failure recorded in the response",
			script: handshakeScript{initialize: func(id json.RawMessage) (HTTPResponse, error) {
				return HTTPResponse{StatusCode: 200, Status: "200 OK", Error: "transport exploded"}, nil
			}},
			want: "transport exploded",
		},
		{
			name: "initialize result that is not an object",
			script: handshakeScript{initialize: func(id json.RawMessage) (HTTPResponse, error) {
				return jsonHandshakeResponse(id, 200, "200 OK", fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":"oops"}`, id)), nil
			}},
			want: "the server returned an invalid MCP initialize result",
		},
		{
			name: "session id with control characters",
			script: handshakeScript{initialize: func(id json.RawMessage) (HTTPResponse, error) {
				return initializeAcceptedWithID(id, "bad\r\nid")
			}},
			want: "the server returned an invalid MCP session id",
		},
		{
			name: "session id over the size cap",
			script: handshakeScript{initialize: func(id json.RawMessage) (HTTPResponse, error) {
				return initializeAcceptedWithID(id, strings.Repeat("x", maxSessionIDBytes+1))
			}},
			want: "the server returned an invalid MCP session id",
		},
		{
			name: "initialized notification transport failure",
			script: handshakeScript{
				initialize: initializeAccepted,
				ack:        func() (HTTPResponse, error) { return HTTPResponse{}, errors.New("ack dial failed") },
			},
			// The transport error itself propagates as the Go error; the
			// handshake context is recorded on the portable response.
			want:         "ack dial failed",
			wantResponse: "the server did not accept notifications/initialized: ack dial failed",
		},
		{
			name: "initialized notification HTTP failure with error text",
			script: handshakeScript{
				initialize: initializeAccepted,
				ack:        func() (HTTPResponse, error) { return HTTPResponse{StatusCode: 500, Error: "connection reset"}, nil },
			},
			want: "the server did not accept notifications/initialized: connection reset",
		},
		{
			name: "initialized notification HTTP failure with status text",
			script: handshakeScript{
				initialize: initializeAccepted,
				ack: func() (HTTPResponse, error) {
					return HTTPResponse{StatusCode: 500, Status: "500 Internal Server Error"}, nil
				},
			},
			want: "the server did not accept notifications/initialized: 500 Internal Server Error",
		},
		{
			name: "initialized notification bare HTTP failure",
			script: handshakeScript{
				initialize: initializeAccepted,
				ack:        func() (HTTPResponse, error) { return HTTPResponse{StatusCode: 500}, nil },
			},
			want: "the server did not accept notifications/initialized: HTTP 500",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := NewClient(scriptedHandshakeSender(t, tc.script))
			t.Cleanup(func() { _ = client.Close() })
			req := runtimeRequest("http://example.test/mcp", methodToolsList)
			req.MCPProtocolVersion = latestSessionProtocolVersion
			response, err := client.Call(t.Context(), req)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.want)
			}
			if tc.wantResponse != "" && !strings.Contains(response.Error, tc.wantResponse) {
				t.Fatalf("response.Error = %q, want it to mention %q", response.Error, tc.wantResponse)
			}
		})
	}
}

func TestClientRejectsUnsupportedNegotiatedVersion(t *testing.T) {
	server, _ := newRuntimeSessionFake(t, "1900-01-01")
	client := NewClient(NewHTTPSender(server.Client()))
	t.Cleanup(func() { _ = client.Close() })
	req := runtimeRequest(server.URL, methodToolsList)
	req.MCPProtocolVersion = latestSessionProtocolVersion
	_, err := client.Call(t.Context(), req)
	if err == nil || !strings.Contains(err.Error(), `the server answered initialize with MCP "1900-01-01"`) {
		t.Fatalf("error = %v", err)
	}
}

// handshakeBaseline returns the registry clock while the leader holds the
// in-flight handshake for key, and fails if no flight is pending.
func handshakeBaseline(t *testing.T, client *Client, key string) uint64 {
	t.Helper()
	client.sessions.mu.Lock()
	defer client.sessions.mu.Unlock()
	entry := client.sessions.entries[key]
	if entry == nil || entry.flight == nil {
		t.Fatalf("no in-flight handshake for endpoint key %s", key)
	}
	return client.sessions.clock
}

// waitForHandshakeWaiter blocks until the waiter has attached to the leader's
// in-flight handshake. The waiter's sendInSession snapshot and its ensureSession
// begin each touch the registry clock, so the clock advances by two while the
// leader still holds the flight. The deadline turns a missing attach into a
// loud failure instead of a silent second leader.
func waitForHandshakeWaiter(t *testing.T, client *Client, key string, baseline uint64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		client.sessions.mu.Lock()
		clock := client.sessions.clock
		entry := client.sessions.entries[key]
		flightPending := entry != nil && entry.flight != nil
		client.sessions.mu.Unlock()
		if flightPending && clock >= baseline+2 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiter did not attach to the handshake flight for %s (clock=%d baseline=%d flightPending=%v)", key, clock, baseline, flightPending)
		}
		time.Sleep(time.Millisecond)
	}
}

// waiterRequest is a tools/list call asking for one protocol revision.
func waiterRequest(version string) HTTPRequest {
	req := runtimeRequest("http://example.test/mcp", methodToolsList)
	req.MCPProtocolVersion = version
	return req
}

// parseWaiterRequest reads the JSON-RPC id, method and params a fake sender received.
func parseWaiterRequest(req HTTPRequest) (json.RawMessage, string, map[string]any, error) {
	var message struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params map[string]any  `json:"params"`
	}
	if err := json.Unmarshal([]byte(req.Body), &message); err != nil {
		return nil, "", nil, err
	}
	return message.ID, message.Method, message.Params, nil
}

// TestClientSessionWaiterSharesLeaderOutcome covers the single-flight handshake
// waiter branches: shared failure, revision mismatch retry and cancellation.
func TestClientSessionWaiterSharesLeaderOutcome(t *testing.T) {
	t.Run("same revision shares the leader failure", waiterSharesLeaderFailure)
	t.Run("different revision retries as leader", waiterRetriesOnOtherRevision)
	t.Run("waiter context cancellation", waiterHonorsCancellation)
}

func waiterSharesLeaderFailure(t *testing.T) {
	var initializeCalls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	sender := SenderFunc(func(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
		_, method, _, err := parseWaiterRequest(req)
		if err != nil {
			return HTTPResponse{}, err
		}
		if method != "initialize" {
			return HTTPResponse{}, fmt.Errorf("unexpected method %q", method)
		}
		if initializeCalls.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return HTTPResponse{}, ctx.Err()
			}
		}
		return HTTPResponse{}, errors.New("leader handshake failed")
	})
	client := NewClient(sender)
	t.Cleanup(func() { _ = client.Close() })
	req := waiterRequest(latestSessionProtocolVersion)

	leaderDone := make(chan error, 1)
	go func() { _, err := client.Call(context.Background(), req); leaderDone <- err }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("leader initialize did not start")
	}
	key, err := endpointKey(req)
	if err != nil {
		t.Fatalf("endpointKey: %v", err)
	}
	baseline := handshakeBaseline(t, client, key)
	waiterDone := make(chan error, 1)
	go func() { _, err := client.Call(context.Background(), req); waiterDone <- err }()
	waitForHandshakeWaiter(t, client, key, baseline)
	close(release)

	if err := <-leaderDone; err == nil || !strings.Contains(err.Error(), "leader handshake failed") {
		t.Fatalf("leader error = %v", err)
	}
	if err := <-waiterDone; err == nil || !strings.Contains(err.Error(), "leader handshake failed") {
		t.Fatalf("waiter error = %v, want the shared leader failure", err)
	}
	if got := initializeCalls.Load(); got != 1 {
		t.Fatalf("initialize ran %d times, want one shared flight", got)
	}
}

func waiterRetriesOnOtherRevision(t *testing.T) {
	var initializeCalls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	sender := SenderFunc(func(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
		id, method, _, err := parseWaiterRequest(req)
		if err != nil {
			return HTTPResponse{}, err
		}
		switch method {
		case "initialize":
			if initializeCalls.Add(1) == 1 {
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
					return HTTPResponse{}, ctx.Err()
				}
				return HTTPResponse{}, errors.New("leader handshake failed")
			}
			// The waiter requested latestSessionProtocolVersion, which
			// initializeAcceptedWithID echoes back as the negotiated revision.
			return initializeAcceptedWithID(id, "session-2")
		case "notifications/initialized":
			return HTTPResponse{StatusCode: 202, Status: "202 Accepted", Headers: []KeyValue{}}, nil
		default:
			return jsonHandshakeResponse(id, 200, "200 OK", fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"tools":[]}}`, id)), nil
		}
	})
	client := NewClient(sender)
	t.Cleanup(func() { _ = client.Close() })

	leaderReq := waiterRequest("2025-06-18")
	waiterReq := waiterRequest(latestSessionProtocolVersion)
	leaderDone := make(chan error, 1)
	go func() { _, err := client.Call(context.Background(), leaderReq); leaderDone <- err }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("leader initialize did not start")
	}
	key, err := endpointKey(leaderReq)
	if err != nil {
		t.Fatalf("endpointKey: %v", err)
	}
	if waiterKey, keyErr := endpointKey(waiterReq); keyErr != nil || waiterKey != key {
		t.Fatalf("waiter endpoint key = %q, %v; want the leader key %q so both calls share the flight", waiterKey, keyErr, key)
	}
	baseline := handshakeBaseline(t, client, key)
	waiterDone := make(chan error, 1)
	go func() { _, err := client.Call(context.Background(), waiterReq); waiterDone <- err }()
	waitForHandshakeWaiter(t, client, key, baseline)
	close(release)

	if err := <-leaderDone; err == nil || !strings.Contains(err.Error(), "leader handshake failed") {
		t.Fatalf("leader error = %v", err)
	}
	if err := <-waiterDone; err != nil {
		t.Fatalf("waiter error = %v, want a successful retry", err)
	}
	if got := initializeCalls.Load(); got != 2 {
		t.Fatalf("initialize ran %d times, want 2", got)
	}
}

func waiterHonorsCancellation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce sync.Once
	sender := SenderFunc(func(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
		id, method, _, err := parseWaiterRequest(req)
		if err != nil {
			return HTTPResponse{}, err
		}
		switch method {
		case "initialize":
			startedOnce.Do(func() { close(started) })
			select {
			case <-release:
			case <-ctx.Done():
				return HTTPResponse{}, ctx.Err()
			}
			return initializeAccepted(id)
		case "notifications/initialized":
			return HTTPResponse{StatusCode: 202, Status: "202 Accepted", Headers: []KeyValue{}}, nil
		default:
			return jsonHandshakeResponse(id, 200, "200 OK", fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"tools":[]}}`, id)), nil
		}
	})
	client := NewClient(sender)
	t.Cleanup(func() { _ = client.Close() })
	req := waiterRequest(latestSessionProtocolVersion)

	leaderDone := make(chan error, 1)
	go func() { _, err := client.Call(context.Background(), req); leaderDone <- err }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("leader initialize did not start")
	}
	key, err := endpointKey(req)
	if err != nil {
		t.Fatalf("endpointKey: %v", err)
	}
	baseline := handshakeBaseline(t, client, key)
	ctx, cancel := context.WithCancel(context.Background())
	waiterDone := make(chan error, 1)
	go func() { _, err := client.Call(ctx, req); waiterDone <- err }()
	waitForHandshakeWaiter(t, client, key, baseline)
	cancel()
	select {
	case err := <-waiterDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("waiter error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiter did not return after cancellation")
	}
	close(release)
	if err := <-leaderDone; err != nil {
		t.Fatalf("leader error = %v", err)
	}
}

func TestClientEnsureSessionGuards(t *testing.T) {
	req := runtimeRequest("http://example.test/mcp", methodToolsList)

	t.Run("canceled context", func(t *testing.T) {
		client := NewClient(statelessResultSender(t))
		t.Cleanup(func() { _ = client.Close() })
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, _, err := client.ensureSession(ctx, "key", req, "", false, &callState{}); !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("closed registry", func(t *testing.T) {
		client := NewClient(statelessResultSender(t))
		t.Cleanup(func() { _ = client.Close() })
		client.sessions.Close()
		if _, _, err := client.ensureSession(t.Context(), "key", req, "", false, &callState{}); !errors.Is(err, ErrClientClosed) {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestSessionHeadersMatrix(t *testing.T) {
	t.Run("nil session", func(t *testing.T) {
		rows, err := sessionHeaders(nil)
		if err != nil || rows != nil {
			t.Fatalf("rows = %v, err = %v", rows, err)
		}
	})

	t.Run("legacy version omits the protocol header", func(t *testing.T) {
		rows, err := sessionHeaders(&session{version: "2025-03-26"})
		if err != nil || len(rows) != 0 {
			t.Fatalf("rows = %v, err = %v", rows, err)
		}
	})

	t.Run("id and version produce both headers", func(t *testing.T) {
		rows, err := sessionHeaders(&session{id: "abc", version: "2025-06-18"})
		if err != nil || len(rows) != 2 {
			t.Fatalf("rows = %v, err = %v", rows, err)
		}
		if rows[0].Key != sessionHeader || rows[0].Value != "abc" {
			t.Errorf("rows[0] = %+v", rows[0])
		}
		if rows[1].Key != protocolVersionHeader || rows[1].Value != "2025-06-18" {
			t.Errorf("rows[1] = %+v", rows[1])
		}
	})

	t.Run("id with control characters", func(t *testing.T) {
		if _, err := sessionHeaders(&session{id: "bad\r\nid", version: "v"}); err == nil || !strings.Contains(err.Error(), "invalid session id") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("id over the size cap", func(t *testing.T) {
		if _, err := sessionHeaders(&session{id: strings.Repeat("x", maxSessionIDBytes+1), version: "v"}); err == nil {
			t.Fatal("expected an error")
		}
	})

	t.Run("prepareEnvelope propagates the session header failure", func(t *testing.T) {
		_, _, err := prepareEnvelope(HTTPRequest{}, envelopeSpec{method: methodToolsList, session: &session{id: "bad\r\n", version: "v"}})
		if err == nil || !strings.Contains(err.Error(), "invalid session id") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestSessionCallGuards(t *testing.T) {
	t.Run("nil session", func(t *testing.T) {
		client := NewClient(statelessResultSender(t))
		t.Cleanup(func() { _ = client.Close() })
		if _, err := client.sessionCall(t.Context(), HTTPRequest{}, nil, &callState{}); err == nil || !strings.Contains(err.Error(), "MCP session is nil") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("missing tool name fails after the handshake", func(t *testing.T) {
		server, _ := newRuntimeSessionFake(t, latestSessionProtocolVersion)
		client := NewClient(NewHTTPSender(server.Client()))
		t.Cleanup(func() { _ = client.Close() })
		req := runtimeRequest(server.URL, methodToolsCall)
		req.MCPProtocolVersion = latestSessionProtocolVersion
		if _, err := client.Call(t.Context(), req); err == nil || !strings.Contains(err.Error(), "needs a name") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestMaySpeakSessionsMatrix(t *testing.T) {
	cases := []struct {
		name string
		out  MCPResponse
		want bool
	}{
		{name: "no response at all", out: MCPResponse{}, want: false},
		{name: "transport error", out: MCPResponse{HTTP: HTTPResponse{Error: "dial failed", StatusCode: 400}}, want: false},
		{name: "clean success", out: MCPResponse{HTTP: HTTPResponse{StatusCode: 200}}, want: false},
		{name: "http failure", out: MCPResponse{HTTP: HTTPResponse{StatusCode: 400}}, want: true},
		{name: "rpc error", out: MCPResponse{HTTP: HTTPResponse{StatusCode: 200}, RPCErrorCode: -32000}, want: true},
		{name: "decode error", out: MCPResponse{HTTP: HTTPResponse{StatusCode: 200}, Error: "bad body"}, want: true},
	}
	for _, tc := range cases {
		if got := maySpeakSessions(tc.out); got != tc.want {
			t.Errorf("%s: maySpeakSessions = %v, want %v", tc.name, got, tc.want)
		}
	}
}
