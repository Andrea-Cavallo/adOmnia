package connections

import (
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
)

type covAIRoundTripFunc func(*http.Request) (*http.Response, error)

func (f covAIRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type covAIErrorReader struct {
	err error
}

func (r covAIErrorReader) Read([]byte) (int, error) {
	return 0, r.err
}

func covAIResponse(status int, body io.ReadCloser) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       body,
	}
}

func covAINoDialClient(t *testing.T, calls *int) *http.Client {
	t.Helper()
	return &http.Client{Transport: covAIRoundTripFunc(func(*http.Request) (*http.Response, error) {
		(*calls)++
		t.Error("transport must not be called")
		return nil, errors.New("unexpected dial")
	})}
}

func TestCovAIDefaultLocalCandidatesAndCatalogClient(t *testing.T) {
	candidates := DefaultLocalCandidates()
	if len(candidates) != 2 {
		t.Fatalf("candidates = %+v", candidates)
	}
	if candidates[0].Name != "Ollama" || candidates[0].Root != "http://127.0.0.1:11434" || !candidates[0].Ollama {
		t.Fatalf("Ollama candidate = %+v", candidates[0])
	}
	if candidates[1].Name != "LM Studio" || candidates[1].Root != "http://127.0.0.1:1234" || candidates[1].Ollama {
		t.Fatalf("LM Studio candidate = %+v", candidates[1])
	}
	client := NewCatalogHTTPClient()
	if client == nil || client.Transport == nil || client.Timeout != catalogTimeout {
		t.Fatalf("catalog client = %+v", client)
	}
}

func TestCovAIRequestHeadersCredentialBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name            string
		kind            string
		key             string
		wantAuth        string
		wantAPIKey      string
		wantVersion     bool
		wantAttribution bool
	}{
		{name: "Anthropic key", kind: KindAnthropic, key: "secret", wantAPIKey: "secret", wantVersion: true},
		{name: "Anthropic without key", kind: KindAnthropic, wantVersion: true},
		{name: "local never receives key", kind: KindLocal, key: "secret"},
		{name: "compatible key", kind: KindCompatible, key: "secret", wantAuth: "Bearer secret"},
		{name: "OpenRouter attribution", kind: KindOpenRouter, key: "secret", wantAuth: "Bearer secret", wantAttribution: true},
		{name: "OpenRouter attribution without key", kind: KindOpenRouter, wantAttribution: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := RequestHeaders(tc.kind, tc.key)
			if headers.Get("Accept") != "application/json" || headers.Get("Authorization") != tc.wantAuth || headers.Get("x-api-key") != tc.wantAPIKey {
				t.Fatalf("headers = %+v", headers)
			}
			if got := headers.Get("anthropic-version") != ""; got != tc.wantVersion {
				t.Errorf("anthropic-version presence = %v, want %v", got, tc.wantVersion)
			}
			if got := headers.Get("HTTP-Referer") == openRouterRefererHeader && headers.Get("X-Title") == openRouterTitleHeader; got != tc.wantAttribution {
				t.Errorf("attribution presence = %v, want %v", got, tc.wantAttribution)
			}
		})
	}
}

func TestCovAIGetAndPostRejectInvalidInputBeforeDial(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(*http.Client) error
	}{
		{name: "GET malformed URL", call: func(client *http.Client) error {
			_, err := get(t.Context(), client, "://", nil)
			return err
		}},
		{name: "POST malformed URL", call: func(client *http.Client) error {
			_, err := post(t.Context(), client, "://", nil, map[string]string{"model": "x"})
			return err
		}},
		{name: "POST invalid JSON value", call: func(client *http.Client) error {
			_, err := post(t.Context(), client, "http://provider.test/models", nil, map[string]float64{"value": math.NaN()})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			if err := tc.call(covAINoDialClient(t, &calls)); err == nil {
				t.Fatal("expected an error")
			}
			if calls != 0 {
				t.Fatalf("transport called %d times", calls)
			}
		})
	}
}

func TestCovAITransportAndBodyReadErrorsKeepTheirCauses(t *testing.T) {
	t.Run("round trip", func(t *testing.T) {
		dialErr := errors.New("dial failed")
		client := &http.Client{Transport: covAIRoundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, dialErr
		})}
		_, err := get(t.Context(), client, "http://provider.test/v1/models", nil)
		if !errors.Is(err, dialErr) || !strings.Contains(err.Error(), "could not reach provider.test") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("body read", func(t *testing.T) {
		readErr := errors.New("read failed")
		client := &http.Client{Transport: covAIRoundTripFunc(func(*http.Request) (*http.Response, error) {
			return covAIResponse(http.StatusOK, io.NopCloser(covAIErrorReader{err: readErr})), nil
		})}
		_, err := get(t.Context(), client, "http://provider.test/v1/models", nil)
		if !errors.Is(err, readErr) || !strings.Contains(err.Error(), "could not read the answer of provider.test") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestCovAIPostClonesHeadersAndWritesJSON(t *testing.T) {
	headers := http.Header{"X-Test": []string{"original"}}
	client := &http.Client{Transport: covAIRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.Header.Get("Content-Type") != "application/json" || request.Header.Get("X-Test") != "original" {
			t.Errorf("request = %+v", request)
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("read request: %v", err)
		}
		if string(body) != `{"model":"x"}` {
			t.Errorf("request body = %s", body)
		}
		return covAIResponse(http.StatusOK, io.NopCloser(strings.NewReader(`{"ok":true}`))), nil
	})}
	body, err := post(t.Context(), client, "http://provider.test/api/show", headers, map[string]string{"model": "x"})
	if err != nil || string(body) != `{"ok":true}` {
		t.Fatalf("post = %s, %v", body, err)
	}
	if headers.Get("Content-Type") != "" {
		t.Fatalf("caller headers were mutated: %+v", headers)
	}
}

func TestCovAIDoCapsBodyAndReturnsHTTPErrorDetails(t *testing.T) {
	t.Run("body cap", func(t *testing.T) {
		client := &http.Client{Transport: covAIRoundTripFunc(func(*http.Request) (*http.Response, error) {
			return covAIResponse(http.StatusOK, io.NopCloser(strings.NewReader(strings.Repeat("x", catalogLimitBytes+1)))), nil
		})}
		body, err := get(t.Context(), client, "http://provider.test/models", nil)
		if err != nil || len(body) != catalogLimitBytes {
			t.Fatalf("body length = %d, error = %v", len(body), err)
		}
	})

	t.Run("status error", func(t *testing.T) {
		client := &http.Client{Transport: covAIRoundTripFunc(func(*http.Request) (*http.Response, error) {
			return covAIResponse(http.StatusTooManyRequests, io.NopCloser(strings.NewReader(`{"message":"slow down"}`))), nil
		})}
		body, err := get(t.Context(), client, "http://provider.test/models", nil)
		if string(body) != `{"message":"slow down"}` {
			t.Fatalf("error body = %s", body)
		}
		var httpErr *httpError
		if !errors.As(err, &httpErr) || httpErr.status != http.StatusTooManyRequests || httpErr.Error() != "the provider answered 429: slow down" {
			t.Fatalf("error = %#v", err)
		}
	})
}

func TestCovAIStatusMessageMatrix(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{name: "unauthorized detail", status: http.StatusUnauthorized, body: `{"message":"bad key"}`, want: "the API key was not accepted: bad key"},
		{name: "forbidden without detail", status: http.StatusForbidden, body: `{}`, want: "the API key was not accepted"},
		{name: "not found has actionable URL error", status: http.StatusNotFound, body: `{"message":"ignored"}`, want: "this server has no model list at the base URL; check the URL"},
		{name: "provider detail", status: http.StatusBadGateway, body: `{"detail":"upstream failed"}`, want: "the provider answered 502: upstream failed"},
		{name: "status text fallback", status: http.StatusServiceUnavailable, body: `not json`, want: "the provider answered 503 Service Unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := statusMessage(tc.status, []byte(tc.body)); got != tc.want {
				t.Fatalf("statusMessage() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCovAIRedactKeysSinglePassLongestFirstAndTokenBoundaries(t *testing.T) {
	if got := RedactKeys("abcdef", []string{"abc", "abcdef"}); got != "[your key]" {
		t.Fatalf("longest-first redaction = %q", got)
	}
	if got := RedactKeys("secret", []string{"secret", "[your key]"}); got != "[your key]" {
		t.Fatalf("replacement was scanned again: %q", got)
	}
	if got := RedactKey("a-b", "-"); got != "a[your key]b" {
		t.Fatalf("short punctuation redaction = %q", got)
	}
	if got := RedactKey("k k2 2k k", "k"); got != "[your key] k2 2k [your key]" {
		t.Fatalf("short token boundaries = %q", got)
	}
}
