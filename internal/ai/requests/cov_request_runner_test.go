package requests

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

// nilContext is the nil context the guards under test must reject; a literal nil trips SA1012.
var nilContext context.Context

type covRequestRoundTripFunc func(*http.Request) (*http.Response, error)

func (f covRequestRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type covRequestBody struct {
	reader  io.Reader
	readErr error
	closed  bool
}

func (b *covRequestBody) Read(p []byte) (int, error) {
	if b.readErr != nil {
		return 0, b.readErr
	}
	return b.reader.Read(p)
}

func (b *covRequestBody) Close() error {
	b.closed = true
	return nil
}

func covRequestFakeClient(fn covRequestRoundTripFunc) *http.Client {
	return &http.Client{Transport: fn}
}

func covRequestResponse(status int, body io.ReadCloser) *http.Response {
	return &http.Response{StatusCode: status, Body: body, Header: make(http.Header)}
}

func covRequestStringResponse(status int, body string) *http.Response {
	return covRequestResponse(status, io.NopCloser(strings.NewReader(body)))
}

func covRequestDirectConnection(provider string) connections.ConnectionInfo {
	kind := connections.KindOpenAI
	if provider == connections.ProviderAnthropic {
		kind = connections.KindAnthropic
	}
	return connections.ConnectionInfo{
		ID: "cov-connection", Kind: kind, Provider: provider,
		BaseURL: "http://provider.test/v1", Model: "cov-model",
	}
}

func covRequestDirectRequest() SavedRequest {
	return SavedRequest{Messages: []connections.Message{{
		Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "hello"}},
	}}}
}

func TestCovRequestCompleteRejectsNilContextAndMissingStore(t *testing.T) {
	t.Run("nil context", func(t *testing.T) {
		runner := &Runner{}
		if _, err := runner.Complete(nilContext, SavedRequest{}, ResolutionScope{}); err == nil || !strings.Contains(err.Error(), "completion context is required") {
			t.Fatalf("error = %v, want completion context error", err)
		}
	})
	t.Run("nil connection store", func(t *testing.T) {
		called := false
		runner := &Runner{client: covRequestFakeClient(func(*http.Request) (*http.Response, error) {
			called = true
			return nil, errors.New("unexpected transport call")
		})}
		_, err := runner.Complete(t.Context(), SavedRequest{}, ResolutionScope{})
		if err == nil || !strings.Contains(err.Error(), "AI connection store is not configured") {
			t.Fatalf("error = %v, want missing store error", err)
		}
		if called {
			t.Fatal("transport called without a connection store")
		}
	})
}

func TestCovRequestCredentialForConnectionBranches(t *testing.T) {
	t.Run("local bypasses credential accessor", func(t *testing.T) {
		runner := &Runner{credentialFor: func(string) (string, error) {
			t.Fatal("local connection accessed credentials")
			return "", nil
		}}
		key, secrets, err := runner.credentialForConnection(connections.ConnectionInfo{Kind: connections.KindLocal}, []string{"environment"})
		if err != nil || key != "" || len(secrets) != 1 || secrets[0] != "environment" {
			t.Fatalf("key/secrets/error = %q/%q/%v", key, secrets, err)
		}
	})
	t.Run("missing accessor", func(t *testing.T) {
		runner := &Runner{}
		if _, _, err := runner.credentialForConnection(covRequestDirectConnection(connections.ProviderOpenAI), nil); err == nil || !strings.Contains(err.Error(), "credential accessor is not configured") {
			t.Fatalf("error = %v, want missing accessor", err)
		}
	})
	t.Run("credential error retains redaction material", func(t *testing.T) {
		rawKey := "  sk-cov-credential-canary  "
		trimmedKey := strings.TrimSpace(rawKey)
		sentinel := errors.New("backend echoed " + rawKey)
		runner := &Runner{credentialFor: func(string) (string, error) { return rawKey, sentinel }}
		key, secrets, err := runner.credentialForConnection(covRequestDirectConnection(connections.ProviderOpenAI), []string{"environment-secret"})
		if key != "" || !errors.Is(err, sentinel) {
			t.Fatalf("key/error = %q/%v, want wrapped credential error", key, err)
		}
		if len(secrets) != 3 || secrets[1] != rawKey || secrets[2] != trimmedKey {
			t.Fatalf("secrets = %q, want environment, raw and trimmed key", secrets)
		}
		redacted := redactText(err.Error(), secrets)
		if strings.Contains(redacted, rawKey) || strings.Contains(redacted, trimmedKey) {
			t.Fatalf("credential error was not redacted: %q", redacted)
		}
	})
	t.Run("trimmed key is returned and redacted", func(t *testing.T) {
		rawKey := "  sk-cov-trimmed-canary  "
		runner := &Runner{credentialFor: func(string) (string, error) { return rawKey, nil }}
		key, secrets, err := runner.credentialForConnection(covRequestDirectConnection(connections.ProviderOpenAI), nil)
		if err != nil || key != strings.TrimSpace(rawKey) {
			t.Fatalf("key/error = %q/%v", key, err)
		}
		if len(secrets) != 2 || secrets[0] != rawKey || secrets[1] != key {
			t.Fatalf("secrets = %q, want raw and trimmed key", secrets)
		}
	})
	for _, test := range []struct {
		name string
		kind string
		want string
	}{
		{name: "cloud credential miss", kind: connections.KindOpenAI, want: "has no API key"},
		{name: "compatible credential miss is allowed", kind: connections.KindCompatible},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := &Runner{credentialFor: func(string) (string, error) { return "", connections.ErrCredentialNotFound }}
			key, _, err := runner.credentialForConnection(connections.ConnectionInfo{Kind: test.kind}, nil)
			if test.want == "" && (err != nil || key != "") {
				t.Fatalf("key/error = %q/%v, want keyless compatible connection", key, err)
			}
			if test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
}

func TestCovRequestValidateConnectionAndTimeoutBoundaries(t *testing.T) {
	for _, test := range []struct {
		name       string
		connection connections.ConnectionInfo
		want       string
	}{
		{name: "OpenAI", connection: connections.ConnectionInfo{Kind: connections.KindOpenAI, Provider: connections.ProviderOpenAI}},
		{name: "Anthropic", connection: connections.ConnectionInfo{Kind: connections.KindAnthropic, Provider: connections.ProviderAnthropic}},
		{name: "unknown kind", connection: connections.ConnectionInfo{Kind: "unknown", Provider: connections.ProviderOpenAI}, want: "connection type is not supported"},
		{name: "unknown provider", connection: connections.ConnectionInfo{Kind: connections.KindOpenAI, Provider: "gemini"}, want: "connection provider is not supported"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateConnection(test.connection)
			if test.want == "" && err != nil {
				t.Fatalf("validateConnection: %v", err)
			}
			if test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
	for _, test := range []struct {
		seconds int
		want    time.Duration
	}{
		{seconds: -1, want: defaultTimeoutSec * time.Second},
		{seconds: 0, want: defaultTimeoutSec * time.Second},
		{seconds: 12, want: 12 * time.Second},
		{seconds: maxTimeoutSec + 1, want: maxTimeoutSec * time.Second},
	} {
		if got := timeoutFor(test.seconds); got != test.want {
			t.Errorf("timeoutFor(%d) = %s, want %s", test.seconds, got, test.want)
		}
	}
}

func TestCovRequestBuildHTTPRequestStripsConnectionHeadersAndStream(t *testing.T) {
	connection := covRequestDirectConnection(connections.ProviderOpenAI)
	connection.Kind = connections.KindOpenRouter
	connection.BaseURL = "https://openrouter.ai/api/v1"
	req := covRequestDirectRequest()
	req.Settings.Stream = true
	req.Headers = []connections.Header{
		{Key: " authorization ", Value: "Bearer evil", Enabled: true},
		{Key: "X-Api-Key", Value: "evil", Enabled: true},
		{Key: "HTTP-Referer", Value: "https://evil.test", Enabled: true},
		{Key: "X-Title", Value: "evil", Enabled: true},
		{Key: " X-Custom ", Value: "keep", Enabled: true},
		{Key: "X-Disabled", Value: "skip", Enabled: false},
		{Key: " ", Value: "skip", Enabled: true},
	}
	request, err := (&Runner{}).buildHTTPRequest(t.Context(), req, connection, "sk-cov-key", "cov-model")
	if err != nil {
		t.Fatalf("buildHTTPRequest: %v", err)
	}
	if request.Method != http.MethodPost || request.URL.String() != "https://openrouter.ai/api/v1/chat/completions" {
		t.Errorf("request = %s %s", request.Method, request.URL)
	}
	for key, want := range map[string]string{
		"Accept":        "application/json",
		"Content-Type":  "application/json",
		"Authorization": "Bearer sk-cov-key",
		"HTTP-Referer":  "https://github.com/Andrea-Cavallo/adOmnia",
		"X-Title":       "adOmnia",
		"X-Custom":      "keep",
	} {
		if got := request.Header.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	for _, key := range []string{"X-Api-Key", "X-Disabled"} {
		if got := request.Header.Get(key); got != "" {
			t.Errorf("%s = %q, want stripped", key, got)
		}
	}
	body, err := io.ReadAll(request.Body)
	if err != nil {
		t.Fatal(err)
	}
	parsed := decodeBody(t, body)
	if parsed["stream"] != false || parsed["model"] != "cov-model" {
		t.Errorf("body model/stream = %v/%v", parsed["model"], parsed["stream"])
	}
}

func TestCovRequestBuildHTTPRequestAddsAndPreservesAnthropicVersion(t *testing.T) {
	t.Run("codec header is added when kind did not set it", func(t *testing.T) {
		connection := covRequestDirectConnection(connections.ProviderAnthropic)
		connection.Kind = connections.KindCompatible
		connection.BaseURL = "https://anthropic.test/v1"
		req := covRequestDirectRequest()
		req.Settings.Stream = true
		request, err := (&Runner{}).buildHTTPRequest(t.Context(), req, connection, "sk-cov-key", "cov-model")
		if err != nil {
			t.Fatal(err)
		}
		if got := request.Header.Get("anthropic-version"); got != "2023-06-01" {
			t.Errorf("anthropic-version = %q", got)
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatal(err)
		}
		parsed := decodeBody(t, body)
		if parsed["stream"] != false || parsed["max_tokens"] != float64(8192) {
			t.Errorf("body stream/max_tokens = %v/%v", parsed["stream"], parsed["max_tokens"])
		}
	})
	t.Run("request header is not overwritten by codec default", func(t *testing.T) {
		connection := covRequestDirectConnection(connections.ProviderAnthropic)
		req := covRequestDirectRequest()
		req.Headers = []connections.Header{{Key: "anthropic-version", Value: "custom-version", Enabled: true}}
		request, err := (&Runner{}).buildHTTPRequest(t.Context(), req, connection, "sk-cov-key", "cov-model")
		if err != nil {
			t.Fatal(err)
		}
		if got := request.Header.Get("anthropic-version"); got != "custom-version" {
			t.Errorf("anthropic-version = %q, want custom-version", got)
		}
	})
}

func TestCovRequestBuildHTTPRequestErrors(t *testing.T) {
	t.Run("unsupported provider", func(t *testing.T) {
		connection := covRequestDirectConnection("gemini")
		if _, err := (&Runner{}).buildHTTPRequest(t.Context(), covRequestDirectRequest(), connection, "key", "model"); err == nil || !strings.Contains(err.Error(), "provider is not supported") {
			t.Fatalf("error = %v, want unsupported provider", err)
		}
	})
	t.Run("codec encoding error", func(t *testing.T) {
		req := covRequestDirectRequest()
		nan := math.NaN()
		req.Settings.Temperature = &nan
		if _, err := (&Runner{}).buildHTTPRequest(t.Context(), req, covRequestDirectConnection(connections.ProviderOpenAI), "key", "model"); err == nil || !strings.Contains(err.Error(), "building the request") {
			t.Fatalf("error = %v, want codec building error", err)
		}
	})
	t.Run("invalid endpoint prevents transport", func(t *testing.T) {
		called := false
		runner := &Runner{client: covRequestFakeClient(func(*http.Request) (*http.Response, error) {
			called = true
			return nil, errors.New("unexpected transport call")
		})}
		connection := covRequestDirectConnection(connections.ProviderOpenAI)
		connection.BaseURL = "://bad"
		_, err := runner.roundTrip(t.Context(), covRequestDirectRequest(), connection, "key", "model")
		if err == nil || !strings.Contains(err.Error(), "building the request") {
			t.Fatalf("error = %v, want request building error", err)
		}
		if called {
			t.Fatal("transport called for an invalid endpoint")
		}
	})
}

func TestCovRequestRoundTripTransportAndContextErrors(t *testing.T) {
	t.Run("transport failure includes host", func(t *testing.T) {
		runner := &Runner{client: covRequestFakeClient(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("fake dial failure")
		})}
		_, err := runner.roundTrip(t.Context(), covRequestDirectRequest(), covRequestDirectConnection(connections.ProviderOpenAI), "key", "model")
		if err == nil || !strings.Contains(err.Error(), "could not reach provider.test") || !strings.Contains(err.Error(), "fake dial failure") {
			t.Fatalf("error = %v, want host and transport cause", err)
		}
	})
	for _, test := range []struct {
		name string
		ctx  func(*testing.T) context.Context
		want string
	}{
		{
			name: "already canceled",
			ctx: func(t *testing.T) context.Context {
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				return ctx
			},
			want: "cancelled",
		},
		{
			name: "already expired",
			ctx: func(t *testing.T) context.Context {
				ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
				t.Cleanup(cancel)
				return ctx
			},
			want: "did not answer within 1s",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := &Runner{client: covRequestFakeClient(func(request *http.Request) (*http.Response, error) {
				return nil, request.Context().Err()
			})}
			req := covRequestDirectRequest()
			req.TimeoutSec = 1
			_, err := runner.roundTrip(test.ctx(t), req, covRequestDirectConnection(connections.ProviderOpenAI), "key", "model")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
}

func TestCovRequestRoundTripResponseFailures(t *testing.T) {
	t.Run("body read error and close", func(t *testing.T) {
		body := &covRequestBody{readErr: errors.New("fake read failure")}
		runner := &Runner{client: covRequestFakeClient(func(*http.Request) (*http.Response, error) {
			return covRequestResponse(http.StatusOK, body), nil
		})}
		_, err := runner.roundTrip(t.Context(), covRequestDirectRequest(), covRequestDirectConnection(connections.ProviderOpenAI), "key", "model")
		if err == nil || !strings.Contains(err.Error(), "could not read the answer of provider.test") {
			t.Fatalf("error = %v, want response read error", err)
		}
		if !body.closed {
			t.Fatal("response body was not closed")
		}
	})
	t.Run("invalid success JSON", func(t *testing.T) {
		runner := &Runner{client: covRequestFakeClient(func(*http.Request) (*http.Response, error) {
			return covRequestStringResponse(http.StatusOK, "not-json"), nil
		})}
		_, err := runner.roundTrip(t.Context(), covRequestDirectRequest(), covRequestDirectConnection(connections.ProviderOpenAI), "key", "model")
		if err == nil || !strings.Contains(err.Error(), "response is not valid JSON") {
			t.Fatalf("error = %v, want invalid response JSON", err)
		}
	})
	t.Run("unknown response provider", func(t *testing.T) {
		if _, err := decodeResponse("gemini", []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "provider is not supported") {
			t.Fatalf("error = %v, want unsupported response provider", err)
		}
	})
}

func TestCovRequestRoundTripResponseSizeBoundary(t *testing.T) {
	raw := []byte(openAIResponse)
	atLimit := append(append([]byte(nil), raw...), bytes.Repeat([]byte(" "), responseLimitBytes-len(raw))...)
	if len(atLimit) != responseLimitBytes {
		t.Fatalf("fixture length = %d, want %d", len(atLimit), responseLimitBytes)
	}
	for _, test := range []struct {
		name string
		body []byte
		want string
	}{
		{name: "exact limit is decoded", body: atLimit},
		{name: "one byte over limit is rejected", body: append(append([]byte(nil), atLimit...), ' '), want: "the provider answer is too large"},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := &Runner{client: covRequestFakeClient(func(*http.Request) (*http.Response, error) {
				return covRequestResponse(http.StatusOK, io.NopCloser(bytes.NewReader(test.body))), nil
			})}
			completion, err := runner.roundTrip(t.Context(), covRequestDirectRequest(), covRequestDirectConnection(connections.ProviderOpenAI), "key", "model")
			if test.want == "" {
				if err != nil || completion.Text != "Hello World" {
					t.Fatalf("completion/error = %+v/%v", completion, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
}

func TestCovRequestRoundTripNilClientUsesLocalCompletionClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(openAIResponse))
	}))
	defer server.Close()
	connection := covRequestDirectConnection(connections.ProviderOpenAI)
	connection.BaseURL = server.URL + "/v1"
	completion, err := (&Runner{}).roundTrip(t.Context(), covRequestDirectRequest(), connection, "", "cov-model")
	if err != nil {
		t.Fatalf("roundTrip with default client: %v", err)
	}
	if completion.Text != "Hello World" || completion.ConnectionID != connection.ID {
		t.Fatalf("completion = %+v", completion)
	}
}

func TestCovRequestStatusErrorVariants(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{name: "unauthorized without detail", status: http.StatusUnauthorized, body: `{}`, want: "the API key was not accepted"},
		{name: "forbidden with detail", status: http.StatusForbidden, body: `{"error":{"message":" denied "}}`, want: "the API key was not accepted: denied"},
		{name: "provider detail", status: http.StatusInternalServerError, body: `{"message":"boom"}`, want: "the provider answered 500: boom"},
		{name: "status text fallback", status: http.StatusServiceUnavailable, body: `not-json`, want: "the provider answered 503 Service Unavailable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := statusError(test.status, []byte(test.body))
			if err == nil || err.Error() != test.want {
				t.Fatalf("error = %q, want %q", err, test.want)
			}
		})
	}
}
