package devcontext

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeCovContextFile(t *testing.T, root, rel, content string) string {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return full
}

func TestCovContextScanRoutesIsOneShotAndFiltersEntities(t *testing.T) {
	root := t.TempDir()
	writeCovContextFile(t, root, "cmd/api/main.go", `package main
import "net/http"
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health)
}
func health(w http.ResponseWriter, r *http.Request) {}
`)
	writeCovContextFile(t, root, "api/openapi.yaml", "openapi: 3.0.0\npaths:\n  /openapi:\n    get: {}\n")
	writeCovContextFile(t, root, ".env", "API_TOKEN=secret\n")
	writeCovContextFile(t, root, "internal/store/store.go", `package store
func run(db DB) { db.Query("SELECT * FROM payments") }
type DB interface { Query(string, ...any) }
`)

	changes := 0
	m := NewManager(func(string) (string, error) { return root, nil }, func(string, int64) { changes++ })
	snapshot, err := m.ScanRoutes(root)
	if err != nil {
		t.Fatal(err)
	}
	ids := byID(snapshot.Entities)
	if len(snapshot.Entities) != 2 || ids["route:GET /health"].ID == "" || ids["route:GET /openapi"].ID == "" {
		t.Fatalf("ScanRoutes must return only code and contract routes: %+v", snapshot.Entities)
	}
	for _, entity := range snapshot.Entities {
		if entity.Kind != "route" {
			t.Errorf("non-route entity leaked into ScanRoutes: %+v", entity)
		}
	}
	if snapshot.Root != root {
		t.Fatalf("ScanRoutes root = %q, want %q", snapshot.Root, root)
	}
	if m.Scanned(root) || changes != 0 {
		t.Fatalf("one-shot scan cached state or notified changes: scanned=%v changes=%d", m.Scanned(root), changes)
	}
}

func TestCovContextScannedTracksSessionLifecycle(t *testing.T) {
	root := t.TempDir()
	writeCovContextFile(t, root, "openapi.yaml", "openapi: 3.0.0\n")
	m := NewManager(func(id string) (string, error) {
		if id == "bad" {
			return "", errors.New("no root")
		}
		return root, nil
	}, nil)
	if m.Scanned("missing") {
		t.Fatal("unknown session must not be scanned")
	}
	if _, err := m.Get("bad"); err == nil {
		t.Fatal("expected root resolution failure")
	}
	if m.Scanned("bad") {
		t.Fatal("failed first scan must leave the session unscanned")
	}
	if _, err := m.Get("good"); err != nil {
		t.Fatal(err)
	}
	if !m.Scanned("good") {
		t.Fatal("successful scan must mark the session scanned")
	}
	m.Drop("good")
	if m.Scanned("good") {
		t.Fatal("dropped session must forget its scanned state")
	}
}

func newCovContextContractManager(t *testing.T) (*Manager, string, string) {
	t.Helper()
	root := t.TempDir()
	full := writeCovContextFile(t, root, "openapi.yaml", "openapi: 3.0.0\npaths:\n  /health:\n    get: {}\n")
	m := NewManager(func(string) (string, error) { return root, nil }, nil)
	if _, err := m.Get("session"); err != nil {
		t.Fatal(err)
	}
	return m, root, full
}

func TestCovContextReadFileRejectsParentAndDeletedContracts(t *testing.T) {
	t.Run("exact parent path", func(t *testing.T) {
		m, _, _ := newCovContextContractManager(t)
		if _, err := m.ReadFile("session", ".."); err == nil || !strings.Contains(err.Error(), "outside") {
			t.Fatalf("exact parent path error = %v", err)
		}
	})
	t.Run("deleted after scan", func(t *testing.T) {
		m, _, full := newCovContextContractManager(t)
		if err := os.Remove(full); err != nil {
			t.Fatal(err)
		}
		if _, err := m.ReadFile("session", "openapi.yaml"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("deleted contract error = %v, want os.ErrNotExist", err)
		}
	})
}

func TestCovContextReadFileChecksSizeAfterCachedDetection(t *testing.T) {
	m, _, full := newCovContextContractManager(t)
	if err := os.Truncate(full, maxReadBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ReadFile("session", "openapi.yaml"); err == nil || !strings.Contains(err.Error(), "larger than 5 MB") {
		t.Fatalf("oversized detected contract error = %v", err)
	}
}

func TestCovContextReadFileRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	target := writeCovContextFile(t, outside, "outside.yaml", "openapi: 3.0.0\n")
	link := filepath.Join(root, "linked.yaml")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks are unavailable in this environment: %v", err)
	}
	m := NewManager(func(string) (string, error) { return root, nil }, nil)
	if _, err := m.Get("session"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ReadFile("session", "linked.yaml"); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("symlink escape error = %v", err)
	}
}

func TestCovContextReadFileHandlesSessionDroppedDuringScan(t *testing.T) {
	root := t.TempDir()
	writeCovContextFile(t, root, "openapi.yaml", "openapi: 3.0.0\n")
	var m *Manager
	m = NewManager(func(string) (string, error) { return root, nil }, func(id string, _ int64) {
		m.Drop(id)
	})
	if _, err := m.ReadFile("session", "openapi.yaml"); err == nil || !strings.Contains(err.Error(), "not a contract") {
		t.Fatalf("dropped session must be refused cleanly, got %v", err)
	}
	if m.Scanned("session") {
		t.Fatal("change callback must be able to drop the session during a scan")
	}
}

func TestCovContextCheckStaleTimeoutKeepsSnapshot(t *testing.T) {
	root := t.TempDir()
	writeCovContextFile(t, root, "openapi.yaml", "openapi: 3.0.0\npaths:\n  /health:\n    get: {}\n")
	m := NewManager(func(string) (string, error) { return root, nil }, nil)
	before, err := m.Get("session")
	if err != nil {
		t.Fatal(err)
	}
	m.timeout = -time.Nanosecond
	changed, err := m.CheckStale("session")
	if err != nil || changed {
		t.Fatalf("timed-out stale check = changed %v, err %v", changed, err)
	}
	after, err := m.Get("session")
	if err != nil {
		t.Fatal(err)
	}
	if after.Version != before.Version || byID(after.Entities)["route:GET /health"].ID == "" {
		t.Fatalf("partial walk changed the cached snapshot: before=%+v after=%+v", before, after)
	}
}

func TestCovContextScanFileReadFailureReturnsWarning(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "broken.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	result := scanFile(root, "broken.go", nil, AdapterHints{})
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "broken.go") {
		t.Fatalf("directory read failure must produce a file warning: %+v", result)
	}
}

func TestCovContextScanLayoutExcludesTestsAndDependencies(t *testing.T) {
	root := t.TempDir()
	writeCovContextFile(t, root, "routes.go", `package api
func register(m *http.ServeMux) { m.HandleFunc("GET /live", live) }
`)
	writeCovContextFile(t, root, "routes_test.go", `package api
func registerTest(m *http.ServeMux) { m.HandleFunc("GET /test-only", testOnly) }
`)
	writeCovContextFile(t, root, "vendor/ignored.go", `package ignored
func register(m *http.ServeMux) { m.HandleFunc("GET /vendored", vendored) }
`)
	writeCovContextFile(t, root, ".hidden/hidden.go", `package hidden
func register(m *http.ServeMux) { m.HandleFunc("GET /hidden", hidden) }
`)
	m := NewManager(func(string) (string, error) { return root, nil }, nil)
	snapshot, err := m.Get("session")
	if err != nil {
		t.Fatal(err)
	}
	ids := byID(snapshot.Entities)
	if ids["route:GET /live"].ID == "" {
		t.Fatalf("project route missing: %v", keys(ids))
	}
	for _, id := range []string{"route:GET /test-only", "route:GET /vendored", "route:GET /hidden"} {
		if ids[id].ID != "" {
			t.Errorf("excluded layout produced %s", id)
		}
	}
}
