package secrets

import (
	"crypto/tls"
	"net/http"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

// providerTransport applies adOmnia's network policy at request time. Provider
// clients can be created before the desktop loads its network settings, and a
// settings change must not leave them using stale proxy or CA configuration.
type providerTransport struct {
	configure func(*http.Transport)

	mu          sync.Mutex
	initialized bool
	settings    netpolicy.Settings
	inner       *http.Transport
	err         error
}

func newProviderTransport(configure func(*http.Transport)) *providerTransport {
	return &providerTransport{configure: configure}
}

func (t *providerTransport) current() (*http.Transport, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	settings := netpolicy.Current()
	if t.initialized && settings == t.settings {
		return t.inner, t.err
	}

	next := cloneProviderBaseTransport()
	next.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if t.configure != nil {
		t.configure(next)
	}
	policy := &http.Transport{TLSClientConfig: cloneProviderTLSConfig(next.TLSClientConfig)}
	err := netpolicy.Apply(policy)
	next.Proxy = policy.Proxy
	applyProviderPolicyRoots(next.TLSClientConfig, policy.TLSClientConfig)
	if t.inner != nil {
		t.inner.CloseIdleConnections()
	}
	t.inner, t.settings, t.err, t.initialized = next, settings, err, true
	return next, err
}

func (t *providerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	inner, err := t.current()
	if err != nil {
		return nil, err
	}
	return inner.RoundTrip(request)
}

func (t *providerTransport) CloseIdleConnections() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.inner != nil {
		t.inner.CloseIdleConnections()
	}
}

func cloneProviderBaseTransport() *http.Transport {
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		return base.Clone()
	}
	return &http.Transport{Proxy: http.ProxyFromEnvironment}
}

func cloneProviderTLSConfig(config *tls.Config) *tls.Config {
	if config == nil {
		return &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return config.Clone()
}

// applyProviderPolicyRoots adds the app bundle only when the provider did not
// supply its own roots or explicitly disable verification. This matches the
// provider contract: a provider CA is deliberate and must not be replaced by a
// different global bundle.
func applyProviderPolicyRoots(provider, policy *tls.Config) {
	if provider == nil || policy == nil || provider.InsecureSkipVerify || provider.RootCAs != nil {
		return
	}
	provider.RootCAs = policy.RootCAs
}
