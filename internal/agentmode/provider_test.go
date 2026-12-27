package agentmode

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

type capturedProviderRequest struct {
	path   string
	header http.Header
	body   []byte
}

func TestHTTPProviderCompletesOpenAIWithToolsAndRedaction(t *testing.T) {
	const secret = "provider-secret-value"
	captured := make(chan capturedProviderRequest, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("read request: %v", err)
			return
		}
		captured <- capturedProviderRequest{path: request.URL.Path, header: request.Header.Clone(), body: body}
		writer.Header().Set("Content-Type", "application/json")
		response := fmt.Sprintf(`{"choices":[{"message":{"content":%q}}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`, "answer "+secret)
		if _, err := writer.Write([]byte(response)); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer server.Close()

	destinationSeen := make(chan ProviderDestination, 1)
	provider, err := NewHTTPProvider(ProviderConfig{
		Connections: connectionResolverFunc(func(context.Context, string) (ProviderConnection, error) {
			return ProviderConnection{
				ID: "connection-1", Kind: connections.KindOpenAI, Provider: connections.ProviderOpenAI,
				BaseURL: server.URL + "/v1", Model: "fallback-model", Credential: secret,
			}, nil
		}),
		Authorize: providerAuthorizerFunc(func(_ context.Context, destination ProviderDestination) error {
			destinationSeen <- destination
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.Close() })

	var deltas []StreamDelta
	response, err := provider.Complete(t.Context(), ProviderRequest{
		ThreadID: "thread-1", TurnID: "turn-1", ConnectionID: "connection-1", Model: "thread-model",
		Messages: []Message{userMessage("hello")},
		Tools:    []ToolDefinition{{Name: "lookup", InputSchema: `{"type":"object"}`}},
	}, func(delta StreamDelta) error {
		deltas = append(deltas, delta)
		return nil
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if len(response.Blocks) != 1 || response.Blocks[0].Text != "answer [secret]" {
		t.Fatalf("response was not redacted: %+v", response)
	}
	if !response.HasUsage || response.Usage.Input != 3 || response.Usage.Output != 2 {
		t.Fatalf("usage = %+v", response.Usage)
	}
	if len(deltas) != 1 || strings.Contains(deltas[0].Text, secret) {
		t.Fatalf("deltas leaked a secret: %+v", deltas)
	}

	request := <-captured
	if request.path != "/v1/chat/completions" || request.header.Get("Authorization") != "Bearer "+secret {
		t.Fatalf("wire request = path %q, headers %v", request.path, request.header)
	}
	var body map[string]any
	if err := json.Unmarshal(request.body, &body); err != nil {
		t.Fatal(err)
	}
	if body["model"] != "thread-model" || body["stream"] != false || len(body["tools"].([]any)) != 1 {
		t.Fatalf("request body = %+v", body)
	}
	destination := <-destinationSeen
	if destination.Endpoint != server.URL+"/v1/chat/completions" || destination.ThreadID != "thread-1" || destination.Model != "thread-model" {
		t.Fatalf("destination = %+v", destination)
	}
}

func TestHTTPProviderUsesAnthropicCodec(t *testing.T) {
	called := false
	provider, err := NewHTTPProvider(ProviderConfig{
		Connections: connectionResolverFunc(func(context.Context, string) (ProviderConnection, error) {
			return ProviderConnection{
				ID: "anthropic-1", Kind: connections.KindAnthropic, Provider: connections.ProviderAnthropic,
				BaseURL: "https://anthropic.example/v1", Model: "claude-test", Credential: "anthropic-secret",
			}, nil
		}),
		Authorize: providerAuthorizerFunc(func(context.Context, ProviderDestination) error { return nil }),
		Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			called = true
			if request.URL.Path != "/v1/messages" || request.Header.Get("x-api-key") != "anthropic-secret" || request.Header.Get("anthropic-version") == "" {
				t.Errorf("Anthropic request = %s, %v", request.URL.Path, request.Header)
			}
			body, err := io.ReadAll(request.Body)
			if err != nil {
				t.Errorf("read Anthropic body: %v", err)
			}
			var payload map[string]any
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Errorf("decode Anthropic body: %v", err)
			}
			if payload["model"] != "claude-test" || payload["max_tokens"] != float64(providerMaxOutputTokens) {
				t.Errorf("Anthropic body = %+v", payload)
			}
			return adapterTestResponse(http.StatusOK, `{"type":"message","content":[{"type":"text","text":"hello"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":2}}`), nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.Close() })
	response, err := provider.Complete(t.Context(), ProviderRequest{
		ThreadID: "thread-1", TurnID: "turn-1", ConnectionID: "anthropic-1",
		Messages: []Message{userMessage("hello")},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !called || response.StopReason != "end_turn" || response.Usage.Output != 2 || response.Blocks[0].Text != "hello" {
		t.Fatalf("Anthropic response = %+v, called=%v", response, called)
	}
}

func TestHTTPProviderDeniesDestinationBeforeTransport(t *testing.T) {
	var calls atomic.Int32
	provider, err := NewHTTPProvider(ProviderConfig{
		Connections: connectionResolverFunc(func(context.Context, string) (ProviderConnection, error) {
			return ProviderConnection{
				ID: "connection-1", Kind: connections.KindOpenAI, Provider: connections.ProviderOpenAI,
				BaseURL: "https://api.example.com/v1", Model: "model", Credential: "secret",
			}, nil
		}),
		Authorize: providerAuthorizerFunc(func(context.Context, ProviderDestination) error {
			return errors.New("project is local-only")
		}),
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			return adapterTestResponse(http.StatusOK, `{}`), nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.Close() })
	_, err = provider.Complete(t.Context(), ProviderRequest{
		ThreadID: "thread-1", TurnID: "turn-1", ConnectionID: "connection-1", Messages: []Message{userMessage("hello")},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "provider destination denied") || calls.Load() != 0 {
		t.Fatalf("destination denial = %v, calls=%d", err, calls.Load())
	}
}

func TestHTTPProviderRedactsResolutionAndUpstreamErrors(t *testing.T) {
	const secret = "error-secret-value"
	t.Run("resolver", func(t *testing.T) {
		provider, err := NewHTTPProvider(ProviderConfig{
			Connections: connectionResolverFunc(func(context.Context, string) (ProviderConnection, error) {
				return ProviderConnection{Credential: secret}, errors.New("keyring failed for " + secret)
			}),
			Authorize: providerAuthorizerFunc(func(context.Context, ProviderDestination) error { return nil }),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = provider.Close() })
		_, err = provider.Complete(t.Context(), ProviderRequest{}, nil)
		if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "[secret]") {
			t.Fatalf("resolver error leaked a secret: %v", err)
		}
	})
	t.Run("upstream", func(t *testing.T) {
		provider, err := NewHTTPProvider(ProviderConfig{
			Connections: connectionResolverFunc(func(context.Context, string) (ProviderConnection, error) {
				return ProviderConnection{
					ID: "connection-1", Kind: connections.KindOpenAI, Provider: connections.ProviderOpenAI,
					BaseURL: "https://api.example.com/v1", Model: "model", Credential: secret,
				}, nil
			}),
			Authorize: providerAuthorizerFunc(func(context.Context, ProviderDestination) error { return nil }),
			Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return adapterTestResponse(http.StatusUnauthorized, fmt.Sprintf(`{"error":{"message":%q}}`, "rejected "+secret)), nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = provider.Close() })
		_, err = provider.Complete(t.Context(), ProviderRequest{
			ThreadID: "thread-1", TurnID: "turn-1", ConnectionID: "connection-1", Messages: []Message{userMessage("hello")},
		}, nil)
		if err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "[secret]") {
			t.Fatalf("upstream error leaked a secret: %v", err)
		}
	})
}

func TestHTTPProviderRefusesRedirect(t *testing.T) {
	var targetCalls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		targetCalls.Add(1)
	}))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, target.URL, http.StatusFound)
	}))
	defer redirect.Close()
	provider, err := NewHTTPProvider(ProviderConfig{
		Connections: connectionResolverFunc(func(context.Context, string) (ProviderConnection, error) {
			return ProviderConnection{
				ID: "connection-1", Kind: connections.KindCompatible, Provider: connections.ProviderOpenAI,
				BaseURL: redirect.URL + "/v1", Model: "model",
			}, nil
		}),
		Authorize: providerAuthorizerFunc(func(context.Context, ProviderDestination) error { return nil }),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.Close() })
	_, err = provider.Complete(t.Context(), ProviderRequest{
		ThreadID: "thread-1", TurnID: "turn-1", ConnectionID: "connection-1", Messages: []Message{userMessage("hello")},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "redirect") || targetCalls.Load() != 0 {
		t.Fatalf("redirect error = %v, target calls=%d", err, targetCalls.Load())
	}
}

func TestHTTPProviderCloseCancelsActiveCall(t *testing.T) {
	started := make(chan struct{})
	var startOnce sync.Once
	provider, err := NewHTTPProvider(ProviderConfig{
		Connections: connectionResolverFunc(func(context.Context, string) (ProviderConnection, error) {
			return ProviderConnection{
				ID: "connection-1", Kind: connections.KindCompatible, Provider: connections.ProviderOpenAI,
				BaseURL: "http://127.0.0.1:1/v1", Model: "model",
			}, nil
		}),
		Authorize: providerAuthorizerFunc(func(context.Context, ProviderDestination) error { return nil }),
		Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			startOnce.Do(func() { close(started) })
			<-request.Context().Done()
			return nil, request.Context().Err()
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	completeDone := make(chan error, 1)
	go func() {
		_, err := provider.Complete(t.Context(), ProviderRequest{
			ThreadID: "thread-1", TurnID: "turn-1", ConnectionID: "connection-1", Messages: []Message{userMessage("hello")},
		}, nil)
		completeDone <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("provider call did not start")
	}
	closeDone := make(chan error, 1)
	go func() { closeDone <- provider.Close() }()
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("close: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("close did not cancel the active call")
	}
	if err := <-completeDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("active call error = %v", err)
	}
	if _, err := provider.Complete(t.Context(), ProviderRequest{}, nil); !errors.Is(err, ErrAdapterClosed) {
		t.Fatalf("call after close = %v", err)
	}
	if err := provider.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
}
