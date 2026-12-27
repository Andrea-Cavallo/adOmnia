package client

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestClientConcurrentDiscoverResponsesAreIsolated(t *testing.T) {
	const (
		leaderSecret = "leader-flight-secret"
		waiterSecret = "waiter-flight-secret"
		sessionID    = "shared-flight-session"
	)
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce sync.Once
	var mu sync.Mutex
	initializeCalls := 0
	sender := SenderFunc(func(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.Unmarshal([]byte(req.Body), &message); err != nil {
			return HTTPResponse{}, err
		}
		switch message.Method {
		case "initialize":
			mu.Lock()
			initializeCalls++
			callNumber := initializeCalls
			mu.Unlock()
			if callNumber == 1 {
				startOnce.Do(func() { close(started) })
				select {
				case <-release:
				case <-ctx.Done():
					return HTTPResponse{}, ctx.Err()
				}
			}
			secret := leaderSecret
			if len(req.SecretEnvironmentValues) > 0 {
				secret = req.SecretEnvironmentValues[0]
			}
			return HTTPResponse{
				StatusCode: 200,
				Status:     "200 OK",
				Headers: []KeyValue{
					{Key: "Content-Type", Value: "application/json", Enabled: true},
					{Key: sessionHeader, Value: sessionID, Enabled: true},
				},
				Body: fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":%q,"serverInfo":{"name":%q},"instructions":%q}}`, message.ID, latestSessionProtocolVersion, secret, secret),
			}, nil
		case "notifications/initialized":
			return HTTPResponse{StatusCode: 202, Status: "202 Accepted", Headers: []KeyValue{}}, nil
		default:
			return HTTPResponse{}, fmt.Errorf("unexpected method %s", message.Method)
		}
	})
	client := NewClient(sender)
	t.Cleanup(func() { _ = client.Close() })
	newRequest := func(secret string) HTTPRequest {
		req := runtimeRequest("http://example.test/mcp", methodDiscover)
		req.MCPProtocolVersion = latestSessionProtocolVersion
		req.SecretEnvironmentValues = []string{secret}
		return req
	}
	type result struct {
		response MCPResponse
		err      error
	}
	leaderDone := make(chan result, 1)
	go func() {
		response, err := client.Call(context.Background(), newRequest(leaderSecret))
		leaderDone <- result{response: response, err: err}
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("leader initialize did not start")
	}
	waiterDone := make(chan result, 1)
	waiterEntered := make(chan struct{})
	go func() {
		close(waiterEntered)
		response, err := client.Call(context.Background(), newRequest(waiterSecret))
		waiterDone <- result{response: response, err: err}
	}()
	<-waiterEntered
	// Let the waiter attach to the existing flight before releasing its leader.
	time.Sleep(10 * time.Millisecond)
	close(release)
	results := []result{<-leaderDone, <-waiterDone}
	for _, result := range results {
		if result.err != nil {
			t.Fatalf("concurrent discover: %v", result.err)
		}
		encoded, err := json.Marshal(result.response)
		if err != nil {
			t.Fatalf("marshal response: %v", err)
		}
		for _, secret := range []string{leaderSecret, waiterSecret, sessionID} {
			if strings.Contains(string(encoded), secret) {
				t.Errorf("secret %q leaked in shared response: %s", secret, encoded)
			}
		}
	}
	mu.Lock()
	calls := initializeCalls
	mu.Unlock()
	if calls != 1 {
		t.Fatalf("initialize calls = %d, want one", calls)
	}
}
