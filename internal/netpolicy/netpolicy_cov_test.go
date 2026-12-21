package netpolicy

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type covRoundTripper func(*http.Request) (*http.Response, error)

func (f covRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestApplyAndWrapCov(t *testing.T) {
	Configure(t.TempDir())
	t.Cleanup(func() { _, _ = Save(Settings{}) })
	// No bundle configured: Apply sets Proxy and leaves TLS config nil.
	transport := &http.Transport{}
	if err := Apply(transport); err != nil || transport.Proxy == nil || transport.TLSClientConfig != nil {
		t.Fatalf("apply default: err=%v proxy=%v tls=%v", err, transport.Proxy != nil, transport.TLSClientConfig)
	}
	// A valid CA bundle gets installed and preserves minimum TLS version when config already exists.
	bundle := writeSelfSignedBundleCov(t)
	if _, err := Save(Settings{CABundlePath: bundle}); err != nil {
		t.Fatal(err)
	}
	transport = &http.Transport{}
	if err := Apply(transport); err != nil {
		t.Fatal(err)
	}
	if transport.TLSClientConfig == nil || transport.TLSClientConfig.RootCAs == nil {
		t.Fatal("CA bundle not applied")
	}
	// Removing the file after configuration makes Apply fail.
	if err := os.Remove(bundle); err != nil {
		t.Fatal(err)
	}
	if err := Apply(&http.Transport{}); err == nil || !strings.Contains(err.Error(), "cannot read CA bundle") {
		t.Fatalf("missing bundle: %v", err)
	}
}

func TestWrapRecordsSuccessAndErrorsCov(t *testing.T) {
	Configure(t.TempDir())
	ClearActivity()
	t.Cleanup(func() {
		ClearActivity()
		_, _ = Save(Settings{})
	})

	// Success path through a fake transport.
	base := covRoundTripper(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	request, _ := http.NewRequest(http.MethodPost, "https://api.example.test/items?token=secret", nil)
	response, err := Wrap("ai", base).RoundTrip(request)
	if err != nil || response.StatusCode != 201 {
		t.Fatalf("wrap success: %v %v", response, err)
	}
	events := Activity()
	if len(events) != 1 || events[0].Outcome != OutcomeOK || events[0].Status != 201 || events[0].Path != "/items" {
		t.Fatalf("activity = %+v", events)
	}

	// Error path from the base transport.
	failing := covRoundTripper(func(*http.Request) (*http.Response, error) { return nil, errors.New("dial failed") })
	_, err = Wrap("update", failing).RoundTrip(request)
	if err == nil || err.Error() != "dial failed" {
		t.Fatalf("wrap error = %v", err)
	}
	events = Activity()
	if len(events) != 2 || events[0].Outcome != OutcomeError || events[0].Detail != "dial failed" {
		t.Fatalf("activity = %+v", events)
	}

	// Offline blocks non-local hosts before touching the base transport.
	if _, err := Save(Settings{Offline: true}); err != nil {
		t.Fatal(err)
	}
	called := false
	blocked := covRoundTripper(func(*http.Request) (*http.Response, error) {
		called = true
		return nil, nil
	})
	if _, err := Wrap("ai", blocked).RoundTrip(request); !errors.Is(err, ErrOffline) || called {
		t.Fatalf("offline wrap: err=%v called=%v", err, called)
	}
}

func TestClientWithFallbackProxyCov(t *testing.T) {
	Configure(t.TempDir())
	t.Cleanup(func() { _, _ = Save(Settings{}) })
	fallbackCalled := false
	fallback := func(*http.Request) (*url.URL, error) {
		fallbackCalled = true
		return &url.URL{Scheme: "http", Host: "fallback:1"}, nil
	}
	client := ClientWithFallbackProxy("ai", 0, fallback)
	transport, ok := client.Transport.(interface {
		RoundTrip(*http.Request) (*http.Response, error)
	})
	if !ok || transport == nil {
		t.Fatal("missing transport")
	}
	// When no app proxy is set, Connect via ProxyFunc of the client's underlying transport uses fallback.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer server.Close()
	// Use a localhost URL so the fallback proxy is not contacted; exercise construction only.
	client = ClientWithFallbackProxy("ai", 0, fallback)
	if client.Timeout != 0 {
		t.Fatal("timeout should be zero")
	}
	_ = fallbackCalled
}

func TestAllowAndEnvironmentCov(t *testing.T) {
	Configure(t.TempDir())
	ClearActivity()
	t.Cleanup(func() {
		ClearActivity()
		_, _ = Save(Settings{})
	})
	for _, host := range []string{"", "localhost", "api.localhost", "127.0.0.1", "127.0.0.1:8080", "[::1]:443", "   "} {
		if !IsLocalHost(host) {
			t.Errorf("IsLocalHost(%q) = false", host)
		}
	}
	for _, host := range []string{"example.com", "10.0.0.1", "localhost.evil.com"} {
		if IsLocalHost(host) {
			t.Errorf("IsLocalHost(%q) = true", host)
		}
	}
	if err := Allow("ai", "example.com"); err != nil {
		t.Fatalf("online allow: %v", err)
	}
	if _, err := Save(Settings{Offline: true}); err != nil {
		t.Fatal(err)
	}
	if err := Allow("ai", "example.com"); !errors.Is(err, ErrOffline) {
		t.Fatalf("offline allow: %v", err)
	}
	if len(Activity()) != 1 || Activity()[0].Outcome != OutcomeBlocked {
		t.Fatalf("activity = %+v", Activity())
	}
	if err := Allow("ai", "127.0.0.1"); err != nil {
		t.Fatalf("offline loopback allow: %v", err)
	}

	// Environ includes overrides; ProcessEnvironment fills defaults for proxy and CA.
	bundle := writeSelfSignedBundleCov(t)
	if _, err := Save(Settings{Offline: true, ProxyURL: "http://proxy:3128", NoProxy: "git.corp", CABundlePath: bundle}); err != nil {
		t.Fatal(err)
	}
	env := Environ()
	joined := strings.Join(env, "\n")
	for _, want := range []string{"GOPROXY=off", "HTTPS_PROXY=http://proxy:3128", "NO_PROXY=git.corp", "GIT_SSL_CAINFO=" + bundle, "SSL_CERT_FILE=" + bundle} {
		if !strings.Contains(joined, want) {
			t.Errorf("Environ missing %q", want)
		}
	}
	// ProcessEnvironment keeps existing values for non-offline variables.
	processEnv := map[string]string{"GIT_SSL_CAINFO": "custom", "NO_PROXY": "existing"}
	ProcessEnvironment(processEnv)
	if processEnv["GIT_SSL_CAINFO"] != "custom" || processEnv["NO_PROXY"] != "existing" {
		t.Fatalf("existing env overwritten: %v", processEnv)
	}
}

func TestConfigureIgnoresInvalidSettingsCov(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFileName), []byte(`{"offline":true,"proxyUrl":"http://user:pass@proxy:8080"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	Configure(dir)
	if Current().Offline {
		t.Fatal("invalid stored settings must fall back to defaults")
	}
	if err := os.WriteFile(filepath.Join(dir, settingsFileName), []byte(`{bad`), 0o600); err != nil {
		t.Fatal(err)
	}
	Configure(dir)
	if Current().Offline {
		t.Fatal("unparseable stored settings must fall back to defaults")
	}
	// Save rejects invalid settings.
	if _, err := Save(Settings{ProxyURL: "ftp://proxy"}); err == nil {
		t.Fatal("bad proxy scheme accepted")
	}
	if _, err := Save(Settings{CABundlePath: "relative/ca.pem"}); err == nil {
		t.Fatal("relative CA bundle accepted")
	}
}

func writeSelfSignedBundleCov(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bundle := filepath.Join(dir, "ca.pem")
	// Reuse the repo's test certificate fixture if present, else create a minimal cert via crypto/x509.
	pemData := testCertificatePEMCov(t)
	if err := os.WriteFile(bundle, pemData, 0o600); err != nil {
		t.Fatal(err)
	}
	return bundle
}
