package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// statelessResultSender answers any prepared request with a correlated
// JSON-RPC result, so a test can drive Client.Call without a server.
func statelessResultSender(t *testing.T) SenderFunc {
	t.Helper()
	return SenderFunc(func(_ context.Context, req HTTPRequest) (HTTPResponse, error) {
		var message struct {
			ID json.RawMessage `json:"id"`
		}
		if err := json.Unmarshal([]byte(req.Body), &message); err != nil {
			return HTTPResponse{}, err
		}
		return HTTPResponse{
			StatusCode: 200,
			Status:     "200 OK",
			Headers:    []KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}},
			Body:       fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"resultType":"complete"}}`, message.ID),
		}, nil
	})
}

func statelessRequest(endpoint string) HTTPRequest {
	req := runtimeRequest(endpoint, methodToolsList)
	req.MCPProtocolVersion = DefaultProtocolVersion
	return req
}

// TestClientZeroValueIsReady verifies that a zero-value Client initializes
// itself on first use and fails cleanly on an invalid request, without dialing.
func TestClientZeroValueIsReady(t *testing.T) {
	var client Client
	if got := client.SessionCount(); got != 0 {
		t.Fatalf("SessionCount before use = %d, want 0", got)
	}
	response, err := client.Call(t.Context(), HTTPRequest{
		MCPMethod: methodToolsList,
		Client:    ClientInfo{Name: "adOmnia", Version: "test"},
	})
	if err == nil || !strings.Contains(err.Error(), "no MCP endpoint") {
		t.Fatalf("error = %v, want the missing endpoint failure", err)
	}
	if response.Error == "" {
		t.Fatal("the failure must be visible in the portable response")
	}
	if err := client.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestClientNilGuards(t *testing.T) {
	t.Run("nil client call", func(t *testing.T) {
		var client *Client
		response, err := client.Call(t.Context(), HTTPRequest{})
		if err == nil || !strings.Contains(err.Error(), "MCP client is nil") {
			t.Fatalf("error = %v", err)
		}
		if response.Error == "" || response.Content == nil {
			t.Fatalf("response = %+v, want a normalized error response", response)
		}
	})

	t.Run("nil client send", func(t *testing.T) {
		var client *Client
		response := client.Send(t.Context(), HTTPRequest{})
		if !strings.Contains(response.Error, "MCP client is nil") {
			t.Fatalf("response = %+v", response)
		}
	})

	t.Run("nil client cancel close and count", func(t *testing.T) {
		var client *Client
		client.Cancel("anything")
		if err := client.Close(); err != nil {
			t.Fatalf("Close = %v", err)
		}
		if got := client.SessionCount(); got != 0 {
			t.Fatalf("SessionCount = %d", got)
		}
	})

	t.Run("nil context", func(t *testing.T) {
		client := NewClient(statelessResultSender(t))
		t.Cleanup(func() { _ = client.Close() })
		_, err := client.Call(nilContext, statelessRequest("http://example.test/mcp"))
		if err == nil || !strings.Contains(err.Error(), "MCP call context is nil") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("nil sender func", func(t *testing.T) {
		var sender SenderFunc
		if _, err := sender.Send(t.Context(), HTTPRequest{}); err == nil || !strings.Contains(err.Error(), "MCP sender is nil") {
			t.Fatalf("error = %v", err)
		}
	})
}

// TestClientCancelUnknownAndEmptyIDs verifies that Cancel with an empty or
// unknown id is a no-op that leaves a registered in-flight call untouched,
// while Cancel with the registered id aborts it.
func TestClientCancelUnknownAndEmptyIDs(t *testing.T) {
	started := make(chan struct{})
	var once sync.Once
	sender := SenderFunc(func(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
		once.Do(func() { close(started) })
		<-ctx.Done()
		return HTTPResponse{}, ctx.Err()
	})
	client := NewClient(sender)
	t.Cleanup(func() { _ = client.Close() })
	req := statelessRequest("http://example.test/mcp")
	req.RequestID = "real-id"
	done := make(chan error, 1)
	go func() {
		_, err := client.Call(context.Background(), req)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("call did not start")
	}
	client.Cancel("")
	client.Cancel("never-registered")
	client.mu.Lock()
	_, registered := client.cancels["real-id"]
	client.mu.Unlock()
	if !registered {
		t.Fatal("Cancel with an empty or unknown id removed the registered call")
	}
	client.Cancel("real-id")
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the registered call was not canceled")
	}
}

// TestClientSendReturnsPortableResponse covers the Send convenience wrapper on
// a successful call.
func TestClientSendReturnsPortableResponse(t *testing.T) {
	client := NewClient(statelessResultSender(t))
	t.Cleanup(func() { _ = client.Close() })
	response := client.Send(t.Context(), statelessRequest("http://example.test/mcp"))
	if response.Error != "" || response.ResultType != "complete" {
		t.Fatalf("response = %+v", response)
	}
}

func TestClientRejectsInvalidTimeouts(t *testing.T) {
	cases := []struct {
		name      string
		timeoutMs int
		want      string
	}{
		{name: "negative", timeoutMs: -1, want: "MCP timeout must not be negative"},
		{name: "overflowing", timeoutMs: math.MaxInt64, want: "MCP timeout is too large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := NewClient(statelessResultSender(t))
			t.Cleanup(func() { _ = client.Close() })
			req := statelessRequest("http://example.test/mcp")
			req.TimeoutMs = tc.timeoutMs
			_, err := client.Call(t.Context(), req)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

// TestClientCallWithCanceledContextReturnsEarly verifies that an already
// canceled context stops the call before any sender interaction.
func TestClientCallWithCanceledContextReturnsEarly(t *testing.T) {
	client := NewClient(SenderFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		t.Error("sender must not be called for a canceled context")
		return HTTPResponse{}, errors.New("unexpected call")
	}))
	t.Cleanup(func() { _ = client.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := client.Call(ctx, statelessRequest("http://example.test/mcp"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

// TestClientDuplicateRequestIDCancelsPreviousCall verifies that registering a
// second call under the same request ID cancels the first one.
func TestClientDuplicateRequestIDCancelsPreviousCall(t *testing.T) {
	var calls atomic.Int32
	firstStarted := make(chan struct{})
	sender := SenderFunc(func(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
		if calls.Add(1) == 1 {
			close(firstStarted)
			<-ctx.Done()
			return HTTPResponse{}, ctx.Err()
		}
		var message struct {
			ID json.RawMessage `json:"id"`
		}
		if err := json.Unmarshal([]byte(req.Body), &message); err != nil {
			return HTTPResponse{}, err
		}
		return HTTPResponse{
			StatusCode: 200,
			Status:     "200 OK",
			Headers:    []KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}},
			Body:       fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"resultType":"complete"}}`, message.ID),
		}, nil
	})
	client := NewClient(sender)
	t.Cleanup(func() { _ = client.Close() })
	req := statelessRequest("http://example.test/mcp")
	req.RequestID = "duplicate-id"

	firstDone := make(chan error, 1)
	go func() {
		_, err := client.Call(context.Background(), req)
		firstDone <- err
	}()
	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first call did not start")
	}

	secondDone := make(chan error, 1)
	go func() {
		_, err := client.Call(context.Background(), req)
		secondDone <- err
	}()

	select {
	case err := <-firstDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("first call error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the duplicate request ID did not cancel the first call")
	}
	select {
	case err := <-secondDone:
		if err != nil {
			t.Fatalf("second call error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second call did not finish")
	}
}

// TestClientBeginCallSeqWraparound covers the sequence guard directly: reaching
// it through public calls would require 2^64 requests. The counter is forced
// under the client lock, the same lock beginCall reads it with.
func TestClientBeginCallSeqWraparound(t *testing.T) {
	client := NewClient(statelessResultSender(t))
	t.Cleanup(func() { _ = client.Close() })
	client.mu.Lock()
	client.requestSeq = math.MaxUint64
	client.mu.Unlock()
	ctx, cancel, seq, err := client.beginCall(t.Context(), "")
	if err != nil {
		t.Fatalf("beginCall: %v", err)
	}
	if seq != 1 {
		t.Fatalf("seq = %d, want the wraparound guard to restart at 1", seq)
	}
	if ctx.Err() != nil {
		t.Fatalf("ctx.Err() = %v before cancel", ctx.Err())
	}
	cancel()
	client.endCall("", seq)
}

func TestClientRoundTripWithoutSender(t *testing.T) {
	var client Client
	if _, err := client.roundTrip(t.Context(), HTTPRequest{}); err == nil || !strings.Contains(err.Error(), "MCP sender is nil") {
		t.Fatalf("error = %v", err)
	}
}

func TestClientNextRequestIDResetsNonPositive(t *testing.T) {
	var client Client
	if id := client.nextRequestID(); id != 1 {
		t.Fatalf("first id = %d, want 1", id)
	}
	if id := client.nextRequestID(); id != 2 {
		t.Fatalf("second id = %d, want 2", id)
	}
}

// TestClientCollectsSecretsFromURLUserInfoAndQuery verifies that credentials in
// the endpoint URL are masked from returned errors while ordinary query values
// stay readable.
func TestClientCollectsSecretsFromURLUserInfoAndQuery(t *testing.T) {
	const (
		password = "url-password-9x"
		token    = "query-token-7q"
	)
	sender := SenderFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return HTTPResponse{}, fmt.Errorf("dial failed for %s and %s (plain=visible)", password, token)
	})
	client := NewClient(sender)
	t.Cleanup(func() { _ = client.Close() })
	req := statelessRequest("http://alice:" + password + "@example.test/mcp?access_token=" + token + "&plain=visible")
	_, err := client.Call(t.Context(), req)
	if err == nil {
		t.Fatal("expected the sender error")
	}
	if strings.Contains(err.Error(), password) || strings.Contains(err.Error(), token) {
		t.Fatalf("secret leaked in error: %q", err)
	}
	if !strings.Contains(err.Error(), "plain=visible") {
		t.Fatalf("non-secret query value was over-redacted: %q", err)
	}
}

// TestClientOptionDefaultsClampNegatives verifies that negative options fall
// back to the documented defaults and that a nil sender selects HTTPSender.
func TestClientOptionDefaultsClampNegatives(t *testing.T) {
	client := NewClient(nil, ClientOptions{MaxSessions: -1, Timeout: -time.Second})
	if client.timeout != DefaultRequestTimeout {
		t.Errorf("timeout = %v, want %v", client.timeout, DefaultRequestTimeout)
	}
	if client.sessions == nil || client.sessions.limit != DefaultMaxSessions {
		t.Errorf("sessions limit = %+v, want %d", client.sessions, DefaultMaxSessions)
	}
	if _, ok := client.sender.(*HTTPSender); !ok {
		t.Errorf("nil sender selected %T, want *HTTPSender", client.sender)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// TestClientHelperGuards covers the nil-safety contracts of the small runtime
// helpers that the call path relies on.
func TestClientHelperGuards(t *testing.T) {
	t.Run("cloneMCPResponse keeps nil slices nil", func(t *testing.T) {
		cloned := cloneMCPResponse(MCPResponse{})
		if cloned.Content != nil || cloned.Tools != nil || cloned.HTTP.Headers != nil || cloned.Warnings != nil {
			t.Fatalf("cloned = %+v", cloned)
		}
	})

	t.Run("stateSecrets of nil", func(t *testing.T) {
		if got := stateSecrets(nil); got != nil {
			t.Fatalf("stateSecrets(nil) = %v", got)
		}
	})

	t.Run("mergeFlightSecrets guards and merges flight secrets", func(t *testing.T) {
		state := &callState{secrets: []string{"a"}}
		mergeFlightSecrets(state, nil) // a nil flight leaves the state untouched
		if got := strings.Join(state.secrets, ","); got != "a" {
			t.Fatalf("secrets after nil flight = %q", got)
		}
		mergeFlightSecrets(nil, &handshakeFlight{secrets: []string{"b"}}) // a nil state is a no-op
		flight := &handshakeFlight{secrets: []string{"b", "a"}, session: &session{id: "sess"}}
		mergeFlightSecrets(state, flight)
		if got := strings.Join(state.secrets, ","); got != "a,b,sess" {
			t.Fatalf("secrets after merge = %q, want %q", got, "a,b,sess")
		}
	})

	t.Run("rememberRequestSecrets collects request secrets", func(t *testing.T) {
		rememberRequestSecrets(nil, HTTPRequest{}) // a nil state is a no-op
		state := &callState{}
		rememberRequestSecrets(state, HTTPRequest{
			Headers: []KeyValue{{Key: "Authorization", Value: "Bearer tok", Enabled: true}},
		})
		if got := strings.Join(state.secrets, ","); got != "Bearer tok,tok" {
			t.Fatalf("secrets = %q, want %q", got, "Bearer tok,tok")
		}
	})

	t.Run("compactStrings drops empty and duplicate values", func(t *testing.T) {
		got := compactStrings([]string{"", "a", "a", "", "b", "a"})
		if strings.Join(got, ",") != "a,b" {
			t.Fatalf("compactStrings = %v", got)
		}
	})

	t.Run("redactRuntimeMessage ignores empty secrets", func(t *testing.T) {
		if got := redactRuntimeMessage("text", []string{""}); got != "text" {
			t.Fatalf("redactRuntimeMessage = %q", got)
		}
	})

	t.Run("redactRuntimeError of nil", func(t *testing.T) {
		if err := redactRuntimeError(nil, []string{"x"}); err != nil {
			t.Fatalf("redactRuntimeError(nil) = %v", err)
		}
	})
}
