package devsession

import (
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func covSessionOpenServiceStore(t *testing.T) string {
	t.Helper()
	// ServiceNames uses the package storage singleton. Keep these tests
	// sequential and isolate each one in its own temporary database.
	storage.Close()
	dir := t.TempDir()
	if err := storage.Open(dir); err != nil {
		t.Fatalf("open temporary service store: %v", err)
	}
	t.Cleanup(storage.Close)
	return dir
}

func TestCovSessionServiceNamesRetriesLoadAfterStoreOpens(t *testing.T) {
	dir := covSessionOpenServiceStore(t)
	names := LoadServiceNames()
	storage.Close()
	if got := names.Get("/retry"); got != "" {
		t.Fatalf("name read while store was closed = %q", got)
	}
	names.mu.Lock()
	loaded := names.loaded
	names.mu.Unlock()
	if loaded {
		t.Fatal("failed store read was cached as a successful load")
	}

	if err := storage.Open(dir); err != nil {
		t.Fatalf("reopen temporary service store: %v", err)
	}
	if err := storage.Put(servicesBucket, servicesKey, []byte(`{"/retry":"users-service"}`)); err != nil {
		t.Fatalf("seed service name: %v", err)
	}
	if got := names.Get("/retry"); got != "users-service" {
		t.Fatalf("name after retry = %q, want users-service", got)
	}
}

func TestCovSessionServiceNamesCanReplaceMalformedPayload(t *testing.T) {
	covSessionOpenServiceStore(t)
	if err := storage.Put(servicesBucket, servicesKey, []byte(`{not-json`)); err != nil {
		t.Fatalf("seed malformed service names: %v", err)
	}
	names := LoadServiceNames()
	if got := names.Get("/p"); got != "" {
		t.Fatalf("malformed payload produced name %q", got)
	}
	if err := names.Set("/p", "  users-service  "); err != nil {
		t.Fatalf("replace malformed payload: %v", err)
	}
	if got := LoadServiceNames().Get("/p"); got != "users-service" {
		t.Fatalf("reloaded replacement = %q", got)
	}
}
