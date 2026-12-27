package agentmode

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestHTTPProviderRejectsOversizedResolvedSecret(t *testing.T) {
	var calls atomic.Int32
	provider, err := NewHTTPProvider(ProviderConfig{
		Connections: connectionResolverFunc(func(context.Context, string) (ProviderConnection, error) {
			return ProviderConnection{
				ID: "connection-1", Kind: connections.KindOpenAI, Provider: connections.ProviderOpenAI,
				BaseURL: "https://api.example.com/v1", Model: "model", Credential: strings.Repeat("x", maxSecretBytes+1),
			}, nil
		}),
		Authorize: providerAuthorizerFunc(func(context.Context, ProviderDestination) error { return nil }),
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
	if err == nil || !strings.Contains(err.Error(), "redaction safety limit") || calls.Load() != 0 {
		t.Fatalf("oversized secret error = %v, calls=%d", err, calls.Load())
	}
}

func TestScopedToolBridgeEnforcesPreparedPayloadLimits(t *testing.T) {
	for _, test := range []struct {
		name     string
		payload  httpexec.HTTPExecRequest
		secrets  []string
		wantText string
		check    func(*testing.T, *http.Request)
	}{
		{
			name: "timeout is clamped",
			payload: httpexec.HTTPExecRequest{
				Method: http.MethodGet, URL: "https://known.example/health", TimeoutMs: 40_000,
			},
			check: func(t *testing.T, request *http.Request) {
				deadline, ok := request.Context().Deadline()
				if !ok || time.Until(deadline) > maxToolRequestDuration || time.Until(deadline) < maxToolRequestDuration-5*time.Second {
					t.Errorf("request deadline was not clamped: %v, %v", deadline, ok)
				}
			},
		},
		{
			name: "attachments are rejected",
			payload: httpexec.HTTPExecRequest{
				Method: http.MethodGet, URL: "https://known.example/health", TimeoutMs: 1000, BodyBase64: "aa==",
			},
			wantText: "attachments",
		},
		{
			name: "oversized resolved secret is rejected",
			payload: httpexec.HTTPExecRequest{
				Method: http.MethodGet, URL: "https://known.example/health", TimeoutMs: 1000,
			},
			secrets:  []string{strings.Repeat("s", maxSecretBytes+1)},
			wantText: "redaction safety limit",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			saved := requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/health"}
			fixture := newToolFixture(t, toolFixtureOptions{
				thread:   Thread{Title: "prepared limits", AllowedHosts: []string{"known.example"}},
				snapshot: WorkspaceSnapshot{Collection: toolTestCollection(t, saved)},
				prepare: toolRequestPreparerFunc(func(context.Context, ThreadRef, requestcontract.Request, map[string]string) (httpexec.HTTPExecRequest, []string, error) {
					return test.payload, test.secrets, nil
				}),
				transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
					calls.Add(1)
					if test.check != nil {
						test.check(t, request)
					}
					return adapterTestResponse(http.StatusOK, `{}`), nil
				}),
			})
			_, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
			if test.wantText == "" && err != nil {
				t.Fatalf("prepared call: %v", err)
			}
			if test.wantText != "" && (err == nil || !strings.Contains(err.Error(), test.wantText)) {
				t.Fatalf("prepared limit error = %v", err)
			}
			if test.wantText != "" && calls.Load() != 0 {
				t.Fatalf("transport was called %d times", calls.Load())
			}
		})
	}
}
