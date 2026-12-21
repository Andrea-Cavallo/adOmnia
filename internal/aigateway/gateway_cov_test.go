package aigateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func TestStartRejectsInvalidConfigCov(t *testing.T) {
	upstream := httptest.NewServer(http.NotFoundHandler())
	defer upstream.Close()
	g := New()
	cases := []Config{
		{Token: "", UpstreamBaseURL: upstream.URL},
		{Token: "secret", Port: -1, UpstreamBaseURL: upstream.URL},
		{Token: "secret", Port: 70000, UpstreamBaseURL: upstream.URL},
		{Token: "secret", UpstreamBaseURL: "ftp://example.test"},
		{Token: "secret", UpstreamBaseURL: "://bad"},
		{Token: "secret", UpstreamBaseURL: "http://"},
	}
	for index, cfg := range cases {
		if _, err := g.Start(cfg); err == nil {
			t.Errorf("case %d accepted invalid config: %+v", index, cfg)
		}
	}
	if err := g.Stop(); err != nil {
		t.Fatalf("stop idle gateway: %v", err)
	}
}

func TestGatewayCovHealthModelsAndUpstreamError(t *testing.T) {
	var sawPath, sawAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawPath, sawAuth = r.URL.Path, r.Header.Get("Authorization")
		if r.URL.Path == "/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":[]}`)
			return
		}
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer upstream.Close()

	g := New()
	status, err := g.Start(Config{Token: "tok", Provider: "openai", UpstreamBaseURL: upstream.URL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Stop()
	if !status.Running || status.Port == 0 || g.Status().Provider != "openai" {
		t.Fatalf("status = %+v", g.Status())
	}
	base := "http://127.0.0.1:" + itoa(status.Port)

	resp, err := http.Get(base + "/health")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"provider":"openai"`) {
		t.Fatalf("health = %d %s", resp.StatusCode, body)
	}

	// Authorized GET /v1/models with no upstream API key must remove Authorization.
	req, _ := http.NewRequest(http.MethodGet, base+"/v1/models", nil)
	req.Header.Set("Authorization", "Bearer tok")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if sawPath != "/v1/models" || sawAuth != "" {
		t.Fatalf("upstream saw path=%q auth=%q", sawPath, sawAuth)
	}

	// Wrong token gets 401 with WWW-Authenticate.
	req, _ = http.NewRequest(http.MethodGet, base+"/v1/models", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("unauthorized = %d %q", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}

	// Upstream returns 500: reverse proxy forwards the status.
	req, _ = http.NewRequest(http.MethodPost, base+"/v1/chat/completions", strings.NewReader(`{"x":1}`))
	req.Header.Set("Authorization", "Bearer tok")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("upstream error status = %d", resp.StatusCode)
	}
}

func TestGatewayCovErrorHandlerAndRestart(t *testing.T) {
	// Point at an address that refuses connections so the ReverseProxy ErrorHandler writes 502.
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()

	g := New()
	status, err := g.Start(Config{Token: "tok", UpstreamBaseURL: deadURL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+itoa(status.Port)+"/v1/models", nil)
	req.Header.Set("Authorization", "Bearer tok")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(string(body), `"upstream_error"`) {
		t.Fatalf("error handler = %d %s", resp.StatusCode, body)
	}

	// Starting again replaces the running gateway atomically.
	upstream := httptest.NewServer(http.NotFoundHandler())
	defer upstream.Close()
	restarted, err := g.Start(Config{Token: "tok2", UpstreamBaseURL: upstream.URL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	if restarted.Port == status.Port || g.Status().Endpoint == "" {
		t.Fatalf("restart status = %+v", g.Status())
	}
	_ = g.Stop()
}

func TestUpstreamBaseURLDefaultsCov(t *testing.T) {
	cases := []struct {
		provider ai.Provider
		want     string
	}{
		{ai.ProviderOpenAI, "https://api.openai.com/v1"},
		{ai.ProviderDeepSeek, "https://api.deepseek.com"},
		{ai.ProviderHuggingFace, "https://router.huggingface.co/v1"},
		{ai.ProviderOpenAICompatible, "http://localhost:1234/v1"},
	}
	for _, tc := range cases {
		got, err := UpstreamBaseURL(ai.Config{Provider: tc.provider})
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q %v want %q", tc.provider, got, err, tc.want)
		}
	}
}

func TestLoadOrCreateTokenCov(t *testing.T) {
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	if _, err := storage.Get("workspace", tokenKey); err == nil {
		t.Log("token unexpectedly present")
	}
	first, err := LoadOrCreateToken()
	if err != nil || len(first) != 48 {
		t.Fatalf("first token = %q %v", first, err)
	}
	second, err := LoadOrCreateToken()
	if err != nil || second != first {
		t.Fatalf("second token = %q %v, want %q", second, err, first)
	}
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
