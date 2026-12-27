package secrets

import (
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

func useTestNetworkPolicy(t *testing.T) {
	t.Helper()
	netpolicy.Configure(t.TempDir())
	t.Cleanup(func() {
		_, _ = netpolicy.Save(netpolicy.Settings{})
	})
}

func saveTestNetworkPolicy(t *testing.T, settings netpolicy.Settings) {
	t.Helper()
	if _, err := netpolicy.Save(settings); err != nil {
		t.Fatalf("save network policy: %v", err)
	}
}

func TestProviderClientsFollowNetworkPolicyChanges(t *testing.T) {
	useTestNetworkPolicy(t)

	t.Run("proxy is read when the request runs", func(t *testing.T) {
		var proxiedURL string
		proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			proxiedURL = r.URL.String()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{}`)
		}))
		defer proxy.Close()
		saveTestNetworkPolicy(t, netpolicy.Settings{ProxyURL: proxy.URL})

		client := newRESTClient(Config{Timeout: 2 * time.Second})
		response, err := client.Get("http://secrets.corp.test/v3/configs")
		if err != nil {
			t.Fatalf("request through app proxy: %v", err)
		}
		if err := response.Body.Close(); err != nil {
			t.Fatalf("close response: %v", err)
		}
		if proxiedURL != "http://secrets.corp.test/v3/configs" {
			t.Fatalf("proxy saw %q", proxiedURL)
		}
	})

	t.Run("CA bundle is read when the request runs", func(t *testing.T) {
		saveTestNetworkPolicy(t, netpolicy.Settings{NoProxy: "*"})
		vault := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{}`)
		}))
		defer vault.Close()

		provider, err := newVaultProvider(Config{ID: "vault", Address: vault.URL, Timeout: 2 * time.Second}, nil, Environment{})
		if err != nil {
			t.Fatalf("new Vault provider: %v", err)
		}
		if response, err := provider.client.Get(vault.URL); err == nil {
			_ = response.Body.Close()
			t.Fatal("test server certificate unexpectedly trusted before configuring its CA")
		}

		bundle := filepath.Join(t.TempDir(), "vault-ca.pem")
		certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: vault.Certificate().Raw})
		if err := os.WriteFile(bundle, certificate, 0o600); err != nil {
			t.Fatalf("write CA bundle: %v", err)
		}
		saveTestNetworkPolicy(t, netpolicy.Settings{NoProxy: "*", CABundlePath: bundle})

		response, err := provider.client.Get(vault.URL)
		if err != nil {
			t.Fatalf("request with app CA: %v", err)
		}
		if err := response.Body.Close(); err != nil {
			t.Fatalf("close response: %v", err)
		}
	})
}
