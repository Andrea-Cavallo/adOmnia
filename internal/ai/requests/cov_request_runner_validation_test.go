package requests

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func covRequestSeedDefaultWithoutKeyring(t *testing.T, record wireRecord) {
	t.Helper()
	openStorage(t)
	// An empty id makes ConnectionInfo.hasKey fail before the keyring lookup.
	record.ID = ""
	record.Default = true
	seedConnections(t, record)
}

func TestCovRequestCompleteValidatesConnectionBeforeCredentialOrTransport(t *testing.T) {
	for _, test := range []struct {
		name   string
		record wireRecord
		want   string
	}{
		{
			name:   "unsupported saved kind",
			record: wireRecord{Kind: "unknown", BaseURL: "http://provider.test/v1", Model: "cov-model"},
			want:   "saved AI connection type is not supported",
		},
		{
			name:   "invalid saved base URL",
			record: wireRecord{Kind: connections.KindOpenAI, BaseURL: "://bad", Model: "cov-model"},
			want:   "base URL is not an http or https URL",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			covRequestSeedDefaultWithoutKeyring(t, test.record)
			transportCalled := false
			runner := NewRunner(connections.NewStore(), covRequestFakeClient(func(*http.Request) (*http.Response, error) {
				transportCalled = true
				return nil, errors.New("unexpected transport call")
			}))
			runner.credentialFor = func(string) (string, error) {
				t.Fatal("credential accessed before connection validation completed")
				return "", nil
			}
			_, err := runner.Complete(t.Context(), SavedRequest{}, ResolutionScope{})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
			if transportCalled {
				t.Fatal("transport called for an invalid connection")
			}
		})
	}
}

func TestCovRequestCompleteFlattensAndRedactsCredentialBackendErrors(t *testing.T) {
	covRequestSeedDefaultWithoutKeyring(t, wireRecord{
		Kind: connections.KindOpenAI, BaseURL: "http://provider.test/v1", Model: "cov-model",
	})
	rawKey := "  sk-cov-public-credential-canary  "
	trimmedKey := strings.TrimSpace(rawKey)
	const environmentSecret = "cov-environment-secret-canary"
	sentinel := errors.New("backend echoed " + rawKey)
	transportCalled := false
	runner := NewRunner(connections.NewStore(), covRequestFakeClient(func(*http.Request) (*http.Response, error) {
		transportCalled = true
		return nil, errors.New("unexpected transport call")
	}))
	runner.credentialFor = func(id string) (string, error) {
		if id != "" {
			t.Fatalf("credential id = %q, want empty fixture id", id)
		}
		return rawKey, sentinel
	}
	_, err := runner.Complete(t.Context(), SavedRequest{}, ResolutionScope{
		Secrets: map[string]string{"token": environmentSecret},
	})
	if err == nil || !strings.Contains(err.Error(), "reading the AI connection API key") {
		t.Fatalf("error = %v, want credential backend context", err)
	}
	if errors.Is(err, sentinel) {
		t.Fatal("Complete retained the unredacted credential error chain")
	}
	for _, secret := range []string{rawKey, trimmedKey, environmentSecret} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaks %q: %q", secret, err)
		}
	}
	if transportCalled {
		t.Fatal("transport called after a credential backend failure")
	}
}

func TestCovRequestCompleteReturnsConnectionStoreReadFailure(t *testing.T) {
	openStorage(t)
	if err := storage.Put(connections.Bucket, connectionsRecordsKey, []byte("not-json")); err != nil {
		t.Fatal(err)
	}
	transportCalled := false
	runner := NewRunner(connections.NewStore(), covRequestFakeClient(func(*http.Request) (*http.Response, error) {
		transportCalled = true
		return nil, errors.New("unexpected transport call")
	}))
	runner.credentialFor = func(string) (string, error) {
		t.Fatal("credential accessed after a connection store failure")
		return "", nil
	}
	_, err := runner.Complete(t.Context(), SavedRequest{ConnectionID: "cov-connection"}, ResolutionScope{})
	if err == nil || !strings.Contains(err.Error(), "saved AI connections are corrupt") {
		t.Fatalf("error = %v, want connection store read failure", err)
	}
	if transportCalled {
		t.Fatal("transport called after a connection store failure")
	}
}
