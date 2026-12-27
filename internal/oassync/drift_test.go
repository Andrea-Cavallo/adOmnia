package oassync

import (
	jsonv1 "encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

func driftTestSpec(t *testing.T, description string, includeOwners bool) string {
	t.Helper()
	paths := map[string]any{
		"/pets": map[string]any{"get": map[string]any{"operationId": "listPets", "description": description}},
	}
	if includeOwners {
		paths["/owners"] = map[string]any{"get": map[string]any{"operationId": "listOwners"}}
	}
	data, err := jsonv1.Marshal(map[string]any{"openapi": "3.0.3", "info": map[string]any{"title": "Pets"}, "paths": paths})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCheckDriftComparesSnapshotWithURLSource(t *testing.T) {
	root := t.TempDir()
	collectionDir := filepath.Join(root, "collections", "Pets")
	base := driftTestSpec(t, "old", false)
	if err := WriteLastAppliedSpec(collectionDir, base); err != nil {
		t.Fatalf("WriteLastAppliedSpec: %v", err)
	}
	var current atomic.Value
	current.Store(driftTestSpec(t, "new", true))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(current.Load().(string)))
	}))
	defer server.Close()
	request := DriftRequest{
		Root:          root,
		CollectionDir: collectionDir,
		Collection:    "Pets",
		Source:        Source{Kind: SourceKindURL, Location: server.URL + "/spec.json?token=drift-secret"},
	}
	diff, err := CheckDrift(t.Context(), request, FetchOptions{})
	if err != nil {
		t.Fatalf("CheckDrift: %v", err)
	}
	if diff.Collection != "Pets" || diff.InSync || len(diff.Changed) != 1 || diff.Changed[0].Operation != "GET /pets" || len(diff.Added) != 1 || diff.Added[0].Operation != "GET /owners" {
		t.Fatalf("diff = %+v", diff)
	}
	if strings.Contains(diff.Source, "drift-secret") || !strings.Contains(diff.Source, "token={{token}}") {
		t.Fatalf("source metadata = %q", diff.Source)
	}
	if got := ReadLastAppliedSpec(root, collectionDir); got.Content != base {
		t.Fatal("drift check rewrote the base snapshot")
	}

	current.Store(base)
	diff, err = CheckDrift(t.Context(), request, FetchOptions{})
	if err != nil || !diff.InSync || diff.Collection != "Pets" || diff.Source == "" {
		t.Fatalf("in-sync diff = %+v, %v", diff, err)
	}
}

func TestCheckDriftMissingBaseDoesNotFetch(t *testing.T) {
	var called atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called.Store(true)
		_, _ = w.Write([]byte(fetchTestDocument))
	}))
	defer server.Close()
	request := DriftRequest{
		Root:          t.TempDir(),
		CollectionDir: filepath.Join(t.TempDir(), "missing"),
		Collection:    "Pets",
		Source:        Source{Kind: SourceKindURL, Location: server.URL},
	}
	_, err := CheckDrift(t.Context(), request, FetchOptions{})
	if err == nil || !strings.Contains(err.Error(), "has not been synced yet") {
		t.Fatalf("missing base error = %v", err)
	}
	if called.Load() {
		t.Fatal("current source was fetched without a base snapshot")
	}
}

func TestCheckDriftPropagatesPolicyFailure(t *testing.T) {
	root := t.TempDir()
	collectionDir := filepath.Join(root, "collection")
	if err := WriteLastAppliedSpec(collectionDir, driftTestSpec(t, "same", false)); err != nil {
		t.Fatal(err)
	}
	var called atomic.Bool
	current := driftTestSpec(t, "same", false)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called.Store(true)
		_, _ = w.Write([]byte(current))
	}))
	defer server.Close()
	request := DriftRequest{Root: root, CollectionDir: collectionDir, Collection: "Pets", Source: Source{Kind: SourceKindURL, Location: server.URL}}
	options := FetchOptions{Client: server.Client(), AllowNetwork: func(_, _ string) error { return netpolicy.ErrOffline }}
	_, err := CheckDrift(t.Context(), request, options)
	if !errors.Is(err, netpolicy.ErrOffline) || called.Load() {
		t.Fatalf("policy result = %v, called = %v", err, called.Load())
	}
}

func TestCheckDriftReadsFileSource(t *testing.T) {
	root := t.TempDir()
	collectionDir := filepath.Join(root, "collection")
	if err := WriteLastAppliedSpec(collectionDir, driftTestSpec(t, "old", false)); err != nil {
		t.Fatal(err)
	}
	currentPath := filepath.Join(root, "current.json")
	if err := os.WriteFile(currentPath, []byte(driftTestSpec(t, "new", false)), 0o600); err != nil {
		t.Fatal(err)
	}
	request := DriftRequest{Root: root, CollectionDir: collectionDir, Collection: "Pets", Source: Source{Kind: SourceKindFile, Location: currentPath}}
	diff, err := CheckDrift(t.Context(), request, FetchOptions{})
	if err != nil || diff.InSync || diff.Source != currentPath {
		t.Fatalf("file diff = %+v, %v", diff, err)
	}
}

func TestCheckDriftRejectsUnverifiableFilePin(t *testing.T) {
	root := t.TempDir()
	collectionDir := filepath.Join(root, "collection")
	if err := WriteLastAppliedSpec(collectionDir, driftTestSpec(t, "same", false)); err != nil {
		t.Fatal(err)
	}
	currentPath := filepath.Join(root, "current.json")
	if err := os.WriteFile(currentPath, []byte(driftTestSpec(t, "same", false)), 0o600); err != nil {
		t.Fatal(err)
	}
	request := DriftRequest{Root: root, CollectionDir: collectionDir, Source: Source{Kind: SourceKindFile, Location: currentPath, PinnedVersion: "v1"}}
	_, err := CheckDrift(t.Context(), request, FetchOptions{})
	if !errors.Is(err, ErrPinnedVersionUnverified) || !strings.Contains(err.Error(), "file sources") {
		t.Fatalf("file pin error = %v", err)
	}
}

func TestCheckDriftRejectsPinMismatch(t *testing.T) {
	root := t.TempDir()
	collectionDir := filepath.Join(root, "collection")
	if err := WriteLastAppliedSpec(collectionDir, driftTestSpec(t, "same", false)); err != nil {
		t.Fatal(err)
	}
	current := driftTestSpec(t, "same", false)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(SourceVersionHeader, "v2")
		_, _ = w.Write([]byte(current))
	}))
	defer server.Close()
	request := DriftRequest{Root: root, CollectionDir: collectionDir, Source: Source{Kind: SourceKindURL, Location: server.URL, PinnedVersion: "v1"}}
	_, err := CheckDrift(t.Context(), request, FetchOptions{})
	if !errors.Is(err, ErrPinnedVersionMismatch) {
		t.Fatalf("pin mismatch error = %v", err)
	}
}
