package agentmode

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

// adHocSavedRequest is the minimal saved request every ad-hoc fixture carries:
// it gives the workspace a known.example host candidate and a matchable ID.
func adHocSavedRequest() requestcontract.Request {
	return requestcontract.Request{
		ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/health",
	}
}

// adHocFixture builds a tool fixture whose workspace uses known.example and
// whose thread allows it. The caller always supplies the transport so no test
// can reach the network.
func adHocFixture(t *testing.T, thread Thread, saved requestcontract.Request, transport http.RoundTripper) toolFixture {
	t.Helper()
	if len(thread.AllowedHosts) == 0 {
		thread.AllowedHosts = []string{"known.example"}
	}
	return newToolFixture(t, toolFixtureOptions{
		thread: thread,
		snapshot: WorkspaceSnapshot{
			WorkspaceHosts: []string{"known.example"},
			Collection:     toolTestCollection(t, saved),
		},
		transport: transport,
	})
}

func countingTransport(calls *atomic.Int32, status int, body string) http.RoundTripper {
	return roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return adapterTestResponse(status, body), nil
	})
}

func readRequestBody(t *testing.T, request *http.Request) string {
	t.Helper()
	if request.Body == nil {
		return ""
	}
	raw, err := io.ReadAll(request.Body)
	if err != nil {
		t.Fatalf("read request body: %v", err)
	}
	return string(raw)
}

func TestScopedToolBridgeSendAdHocRequestSuccess(t *testing.T) {
	for _, test := range []struct {
		name  string
		input string
		check func(t *testing.T, request *http.Request, body string, result ToolResult)
	}{
		{
			name:  "defaults to GET without body or headers",
			input: `{"url":"https://known.example/health"}`,
			check: func(t *testing.T, request *http.Request, body string, result ToolResult) {
				if request.Method != http.MethodGet || body != "" {
					t.Errorf("request = %s body %q", request.Method, body)
				}
				if !strings.Contains(result.Text, `"status":200`) {
					t.Errorf("result = %s", result.Text)
				}
			},
		},
		{
			name:  "normalizes method and sends headers and body",
			input: `{"url":"https://known.example/health","method":"head","headers":{"X-Normal":"value"},"body":"ping"}`,
			check: func(t *testing.T, request *http.Request, body string, _ ToolResult) {
				if request.Method != http.MethodHead || request.Header.Get("X-Normal") != "value" || body != "ping" {
					t.Errorf("request = %s %v body %q", request.Method, request.Header, body)
				}
			},
		},
		{
			name:  "resolves non-secret variable overrides",
			input: `{"url":"{{baseUrl}}/health","method":"options","variables":{"baseUrl":"https://known.example"}}`,
			check: func(t *testing.T, request *http.Request, _ string, _ ToolResult) {
				if request.Method != http.MethodOptions || request.URL.String() != "https://known.example/health" {
					t.Errorf("request = %s %s", request.Method, request.URL)
				}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			var seen *http.Request
			var seenBody string
			fixture := adHocFixture(t, Thread{Title: "ad-hoc"}, adHocSavedRequest(), roundTripFunc(func(request *http.Request) (*http.Response, error) {
				calls.Add(1)
				seen = request
				seenBody = readRequestBody(t, request)
				return adapterTestResponse(http.StatusOK, `{"ok":true}`), nil
			}))
			result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolSendRequest, test.input))
			if err != nil || result.IsError {
				t.Fatalf("ad-hoc call = %+v, %v", result, err)
			}
			if calls.Load() != 1 {
				t.Fatalf("transport calls = %d", calls.Load())
			}
			test.check(t, seen, seenBody, result)
		})
	}
}

func TestScopedToolBridgeSendAdHocRequestRejectionMatrix(t *testing.T) {
	manyHeaders := map[string]string{}
	for index := range maxToolHeaders + 1 {
		manyHeaders[fmt.Sprintf("X-H%d", index)] = "v"
	}
	manyHeadersJSON, err := jsonv1.Marshal(manyHeaders)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name     string
		input    string
		wantText string
	}{
		{name: "malformed input", input: `{"url":123}`, wantText: "invalid tool arguments"},
		{
			name:     "too many headers",
			input:    fmt.Sprintf(`{"url":"https://known.example/health","headers":%s}`, manyHeadersJSON),
			wantText: fmt.Sprintf("at most %d ad-hoc headers", maxToolHeaders),
		},
		{name: "blank header name", input: `{"url":"https://known.example/health","headers":{"":"v"}}`, wantText: "header name or value is invalid"},
		{name: "unsafe method", input: `{"url":"https://known.example/health","method":"post"}`, wantText: "read-only tool contract"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			fixture := adHocFixture(t, Thread{Title: "ad-hoc reject"}, adHocSavedRequest(), countingTransport(&calls, http.StatusOK, `{}`))
			result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolSendRequest, test.input))
			if err == nil || !result.IsError || !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("call = %+v, %v", result, err)
			}
			if calls.Load() != 0 {
				t.Fatalf("transport was called %d times", calls.Load())
			}
		})
	}
}

func TestScopedToolBridgeRunSavedRequestInputRejections(t *testing.T) {
	for _, test := range []struct {
		name     string
		input    string
		wantText string
	}{
		{name: "malformed input", input: `{"requestId":123}`, wantText: "invalid tool arguments"},
		{name: "unknown request id", input: `{"requestId":"missing"}`, wantText: "no saved request matches"},
		{name: "secret variable override", input: `{"requestId":"req-1","variables":{"token":"literal"}}`, wantText: "secret variable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			fixture := adHocFixture(t, Thread{Title: "saved reject"}, adHocSavedRequest(), countingTransport(&calls, http.StatusOK, `{}`))
			result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, test.input))
			if err == nil || !result.IsError || !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("call = %+v, %v", result, err)
			}
			if calls.Load() != 0 {
				t.Fatalf("transport was called %d times", calls.Load())
			}
		})
	}
}

func TestScopedToolBridgePrepareSafeRequestMatrix(t *testing.T) {
	for _, test := range []struct {
		name       string
		saved      requestcontract.Request
		wantText   string
		wantMethod string
	}{
		{
			name:       "empty method defaults to GET",
			saved:      requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", URL: "https://known.example/health"},
			wantMethod: http.MethodGet,
		},
		{
			name:     "scripts are refused",
			saved:    requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/health", Scripts: requestcontract.Scripts{Pre: "log(1)"}},
			wantText: "scripts are not executed",
		},
		{
			name:     "subscriptions are refused",
			saved:    requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/health", GraphQLSubscription: true},
			wantText: "subscriptions and MCP",
		},
		{
			name:     "oauth2 auth is refused",
			saved:    requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/health", Auth: requestcontract.Auth{Type: "oauth2"}},
			wantText: "requires the authorized request runner",
		},
		{
			name:     "formdata bodies are refused",
			saved:    requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/health", Bodies: []requestcontract.Body{{Type: "formdata"}}, ActiveBodyIdx: 0},
			wantText: "multipart and file bodies",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			var seenMethod string
			fixture := adHocFixture(t, Thread{Title: "safe request"}, test.saved, roundTripFunc(func(request *http.Request) (*http.Response, error) {
				calls.Add(1)
				seenMethod = request.Method
				return adapterTestResponse(http.StatusOK, `{}`), nil
			}))
			result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
			if test.wantText == "" {
				if err != nil || result.IsError {
					t.Fatalf("call = %+v, %v", result, err)
				}
				if calls.Load() != 1 || seenMethod != test.wantMethod {
					t.Fatalf("calls = %d, method = %s", calls.Load(), seenMethod)
				}
				return
			}
			if err == nil || !result.IsError || !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("call = %+v, %v", result, err)
			}
			if calls.Load() != 0 {
				t.Fatalf("transport was called %d times", calls.Load())
			}
		})
	}
}

func TestScopedToolBridgeDefaultPreparerRejections(t *testing.T) {
	for _, test := range []struct {
		name     string
		saved    requestcontract.Request
		wantText string
	}{
		{
			name:     "unparseable URL fails the payload build",
			saved:    requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "http://exa mple.com/"},
			wantText: "invalid URL",
		},
		{
			name:     "vault marker in a resolved URL is refused",
			saved:    requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/vault:token"},
			wantText: "unresolved secret markers",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			fixture := adHocFixture(t, Thread{Title: "preparer"}, test.saved, countingTransport(&calls, http.StatusOK, `{}`))
			result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
			if err == nil || !result.IsError || !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("call = %+v, %v", result, err)
			}
			if calls.Load() != 0 {
				t.Fatalf("transport was called %d times", calls.Load())
			}
		})
	}
}

func TestScopedToolBridgeExecuteRequestGuards(t *testing.T) {
	t.Run("injected preparer payload with secret markers is refused", func(t *testing.T) {
		var calls atomic.Int32
		fixture := adHocFixture(t, Thread{Title: "markers"}, adHocSavedRequest(), countingTransport(&calls, http.StatusOK, `{}`))
		fixture.bridge.prepare = toolRequestPreparerFunc(func(context.Context, ThreadRef, requestcontract.Request, map[string]string) (httpexec.HTTPExecRequest, []string, error) {
			return httpexec.HTTPExecRequest{Method: http.MethodGet, URL: "https://known.example/health", TimeoutMs: 1000, Body: "{{leftover}}"}, nil, nil
		})
		result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
		if err == nil || !result.IsError || !strings.Contains(err.Error(), "unresolved secret markers") {
			t.Fatalf("call = %+v, %v", result, err)
		}
		if calls.Load() != 0 {
			t.Fatalf("transport was called %d times", calls.Load())
		}
	})

	t.Run("cancelled context stops the request before sending", func(t *testing.T) {
		var calls atomic.Int32
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		fixture := adHocFixture(t, Thread{Title: "cancelled"}, adHocSavedRequest(), countingTransport(&calls, http.StatusOK, `{}`))
		fixture.bridge.prepare = toolRequestPreparerFunc(func(context.Context, ThreadRef, requestcontract.Request, map[string]string) (httpexec.HTTPExecRequest, []string, error) {
			cancel()
			return httpexec.HTTPExecRequest{Method: http.MethodGet, URL: "https://known.example/health", TimeoutMs: 1000}, nil, nil
		})
		_, err := fixture.bridge.CallTool(ctx, toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
		if calls.Load() != 0 {
			t.Fatalf("transport was called %d times", calls.Load())
		}
	})

	t.Run("cancelled workspace load reaches the default preparer context check", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		saved := adHocSavedRequest()
		fixture := newToolFixture(t, toolFixtureOptions{
			thread: Thread{Title: "cancelled load", AllowedHosts: []string{"known.example"}},
			source: workspaceSourceFunc(func(_ context.Context, ref ThreadRef, thread Thread) (WorkspaceSnapshot, error) {
				cancel()
				return WorkspaceSnapshot{
					Ref:            ref,
					CollectionRef:  thread.Collection,
					WorkspaceHosts: []string{"known.example"},
					Collection:     toolTestCollection(t, saved),
				}, nil
			}),
			transport: countingTransport(&atomic.Int32{}, http.StatusOK, `{}`),
		})
		_, err := fixture.bridge.CallTool(ctx, toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestScopedToolBridgeValidatesPreparedPayloadMatrix(t *testing.T) {
	manyHeaders := map[string]string{}
	for index := range maxToolHeaders + 1 {
		manyHeaders[fmt.Sprintf("X-H%d", index)] = "v"
	}
	for _, test := range []struct {
		name     string
		payload  httpexec.HTTPExecRequest
		wantText string
	}{
		{
			name:     "non-http scheme",
			payload:  httpexec.HTTPExecRequest{Method: http.MethodGet, URL: "ftp://known.example/x", TimeoutMs: 1000},
			wantText: "absolute http or https URL",
		},
		{
			name:     "user info in URL",
			payload:  httpexec.HTTPExecRequest{Method: http.MethodGet, URL: "https://user@known.example/x", TimeoutMs: 1000},
			wantText: "must not contain user information",
		},
		{
			name:     "fragment in URL",
			payload:  httpexec.HTTPExecRequest{Method: http.MethodGet, URL: "https://known.example/x#frag", TimeoutMs: 1000},
			wantText: "must not contain a fragment",
		},
		{
			name:     "unsafe resolved method",
			payload:  httpexec.HTTPExecRequest{Method: http.MethodPost, URL: "https://known.example/x", TimeoutMs: 1000},
			wantText: "resolved request method is outside the read-only contract",
		},
		{
			name:     "too many resolved headers",
			payload:  httpexec.HTTPExecRequest{Method: http.MethodGet, URL: "https://known.example/x", TimeoutMs: 1000, Headers: manyHeaders},
			wantText: fmt.Sprintf("at most %d request headers", maxToolHeaders),
		},
		{
			name:     "header name with separator characters",
			payload:  httpexec.HTTPExecRequest{Method: http.MethodGet, URL: "https://known.example/x", TimeoutMs: 1000, Headers: map[string]string{"X-Bad:Key": "v"}},
			wantText: "request header name or value is invalid",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			fixture := adHocFixture(t, Thread{Title: "payload limits"}, adHocSavedRequest(), countingTransport(&calls, http.StatusOK, `{}`))
			fixture.bridge.prepare = toolRequestPreparerFunc(func(context.Context, ThreadRef, requestcontract.Request, map[string]string) (httpexec.HTTPExecRequest, []string, error) {
				return test.payload, nil, nil
			})
			result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
			if err == nil || !result.IsError || !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("call = %+v, %v", result, err)
			}
			if calls.Load() != 0 {
				t.Fatalf("transport was called %d times", calls.Load())
			}
		})
	}
}

func TestScopedToolBridgeSendPayloadOutcomes(t *testing.T) {
	t.Run("transport failure surfaces the send error", func(t *testing.T) {
		fixture := adHocFixture(t, Thread{Title: "send failure"}, adHocSavedRequest(), roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("dial failed")
		}))
		result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
		if err == nil || !result.IsError || !strings.Contains(err.Error(), "dial failed") {
			t.Fatalf("call = %+v, %v", result, err)
		}
	})

	t.Run("saved assertions are evaluated against the response", func(t *testing.T) {
		saved := adHocSavedRequest()
		saved.Assertions = []requestcontract.Assertion{{Enabled: true, Target: "statusCode", Operator: "eq", Expected: "201"}}
		fixture := adHocFixture(t, Thread{Title: "assertions"}, saved, countingTransport(&atomic.Int32{}, http.StatusOK, `{}`))
		result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
		if err != nil || result.IsError {
			t.Fatalf("call = %+v, %v", result, err)
		}
		if !strings.Contains(result.Text, "statusCode expected 201, got 200") {
			t.Fatalf("assertion missing from result: %s", result.Text)
		}
	})

	t.Run("response headers are capped and credentials excluded", func(t *testing.T) {
		fixture := adHocFixture(t, Thread{Title: "header cap"}, adHocSavedRequest(), roundTripFunc(func(*http.Request) (*http.Response, error) {
			response := adapterTestResponse(http.StatusOK, `{}`)
			for index := range maxToolHeaders + 10 {
				response.Header.Set(fmt.Sprintf("X-H%02d", index), "v")
			}
			response.Header.Set("Set-Cookie", "session=secret")
			response.Header.Set("Authorization", "Bearer secret")
			return response, nil
		}))
		result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
		if err != nil || result.IsError {
			t.Fatalf("call = %+v, %v", result, err)
		}
		var decoded struct {
			Headers map[string]string `json:"headers"`
		}
		if err := jsonv1.Unmarshal([]byte(result.Text), &decoded); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if len(decoded.Headers) != maxToolHeaders {
			t.Fatalf("headers = %d, want %d", len(decoded.Headers), maxToolHeaders)
		}
		for key := range decoded.Headers {
			lower := strings.ToLower(key)
			if lower == "set-cookie" || lower == "authorization" {
				t.Fatalf("credential header %q was returned", key)
			}
		}
	})

	t.Run("invalid request method fails before the transport", func(t *testing.T) {
		// White-box: validatePayload already restricts methods on the public path,
		// so sendPayload's own request-construction guard is only reachable directly.
		fixture := adHocFixture(t, Thread{Title: "bad method"}, adHocSavedRequest(), countingTransport(&atomic.Int32{}, http.StatusOK, `{}`))
		_, err := fixture.bridge.sendPayload(t.Context(), workspaceView{redactor: newAdapterRedactor(nil)}, httpexec.HTTPExecRequest{
			Method: "BAD METHOD", URL: "https://known.example/health", TimeoutMs: 1000,
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "invalid method") {
			t.Fatalf("error = %v", err)
		}
	})
}
