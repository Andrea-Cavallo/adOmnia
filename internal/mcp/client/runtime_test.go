package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestClientRedactsReturnedErrors(t *testing.T) {
	secret := "runtime-secret/+?"
	sentinel := errors.New("sentinel")
	sender := SenderFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return HTTPResponse{}, fmt.Errorf("dial %s: %w", url.QueryEscape(secret), sentinel)
	})
	client := NewClient(sender)
	t.Cleanup(func() { _ = client.Close() })
	req := runtimeRequest("http://example.test/mcp?access_token="+url.QueryEscape(secret), methodToolsList)
	req.MCPProtocolVersion = DefaultProtocolVersion
	req.SecretEnvironmentValues = []string{secret}
	response, err := client.Call(t.Context(), req)
	if err == nil {
		t.Fatal("expected sender error")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), url.QueryEscape(secret)) {
		t.Fatalf("secret leaked in error: %q", err)
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("error identity was lost: %v", err)
	}
	if strings.Contains(response.Error, secret) || strings.Contains(response.Error, url.QueryEscape(secret)) {
		t.Fatalf("secret leaked in response error: %q", response.Error)
	}
}

func TestClientRedactsReturnedResponse(t *testing.T) {
	const secret = "response-secret"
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
			Headers: []KeyValue{
				{Key: "Content-Type", Value: "application/json", Enabled: true},
				{Key: "Authorization", Value: "Bearer " + secret, Enabled: true},
			},
			Body: fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"%s"}]}}`, message.ID, secret),
		}, nil
	})
	client := NewClient(sender)
	t.Cleanup(func() { _ = client.Close() })
	req := runtimeRequest("http://example.test/mcp", methodToolsCall)
	req.MCPName = "echo"
	req.MCPProtocolVersion = DefaultProtocolVersion
	req.Headers = []KeyValue{{Key: "Authorization", Value: "Bearer " + secret, Enabled: true}}
	response, err := client.Call(t.Context(), req)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	if strings.Contains(string(encoded), secret) {
		t.Fatalf("secret leaked in response: %s", encoded)
	}
	if !strings.Contains(string(encoded), "[secret]") {
		t.Fatalf("redaction marker missing: %s", encoded)
	}
}

func TestClientCloseCancelsUnnamedCall(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce sync.Once
	var releaseOnce sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startOnce.Do(func() { close(started) })
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(release) })
		server.Close()
	})
	client := NewClient(NewHTTPSender(server.Client()))
	req := runtimeRequest(server.URL, methodToolsList)
	req.MCPProtocolVersion = latestSessionProtocolVersion
	callDone := make(chan error, 1)
	go func() {
		_, err := client.Call(context.Background(), req)
		callDone <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("call did not start")
	}
	closeDone := make(chan error, 1)
	go func() { closeDone <- client.Close() }()
	select {
	case err := <-callDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("call error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not cancel the unnamed call")
	}
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return")
	}
	if _, err := client.Call(t.Context(), req); !errors.Is(err, ErrClientClosed) {
		t.Fatalf("call after Close error = %v", err)
	}
	releaseOnce.Do(func() { close(release) })
}

func TestClientConcurrentCallsShareHandshake(t *testing.T) {
	server, fake := newRuntimeSessionFake(t, latestSessionProtocolVersion)
	base := NewHTTPSender(server.Client())
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	sender := SenderFunc(func(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
		if strings.Contains(req.Body, `"method": "initialize"`) {
			once.Do(func() { close(started) })
			select {
			case <-release:
			case <-ctx.Done():
				return HTTPResponse{}, ctx.Err()
			}
		}
		return base.Send(ctx, req)
	})
	client := NewClient(sender, ClientOptions{MaxSessions: 2})
	t.Cleanup(func() { _ = client.Close() })
	req := runtimeRequest(server.URL, methodToolsList)
	req.MCPProtocolVersion = latestSessionProtocolVersion
	const callers = 8
	errorsCh := make(chan error, callers)
	var workers sync.WaitGroup
	workers.Add(callers)
	for range callers {
		go func() {
			defer workers.Done()
			_, err := client.Call(context.Background(), req)
			errorsCh <- err
		}()
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("initialize did not start")
	}
	close(release)
	workers.Wait()
	close(errorsCh)
	for err := range errorsCh {
		if err != nil {
			t.Errorf("concurrent call: %v", err)
		}
	}
	initialized, _ := fake.snapshot()
	if initialized != 1 {
		t.Fatalf("initialize ran %d times, want one flight", initialized)
	}
}

func TestHTTPRequestRuntimeSecretsStayOutOfJSON(t *testing.T) {
	req := runtimeRequest("http://example.test/mcp", methodToolsList)
	req.SecretEnvironmentValues = []string{"do-not-serialize"}
	encoded, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(encoded), "do-not-serialize") || strings.Contains(string(encoded), "secretEnvironmentValues") {
		t.Fatalf("runtime secret appeared in JSON: %s", encoded)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, name := range []string{"requestId", "workspaceId", "timeoutMs"} {
		if _, present := fields[name]; present {
			t.Errorf("empty runtime field %q changed legacy JSON", name)
		}
	}
}
