package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

func TestScanRecentProjectReadsRoutesOfRecentFoldersOnly(t *testing.T) {
	root := t.TempDir()
	source := "package main\n\nimport \"net/http\"\n\nfunc main() {\n\thttp.HandleFunc(\"GET /health\", health)\n}\n\nfunc health(http.ResponseWriter, *http.Request) {}\n"
	for name, content := range map[string]string{"go.mod": "module example.com/a\n", "main.go": source, ".env": "SECRET=x\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d := newDevContext(nil)
	d.recent = func() ([]codestudio.RecentProject, error) {
		return []codestudio.RecentProject{{RootPath: root, RealPath: root, Available: true}}, nil
	}
	snap, err := d.ScanRecentProject(root)
	if err != nil || len(snap.Entities) != 1 || snap.Entities[0].Attrs["path"] != "/health" {
		t.Fatalf("want only the /health route, got %v %+v", err, snap.Entities)
	}
	if _, err := d.ScanRecentProject(t.TempDir()); err == nil {
		t.Fatal("a folder outside the recent projects must be refused")
	}
}

func TestDevContextReactsToGoIDEEvents(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := newDevContext(func(string) (string, error) { return root, nil })
	snap, err := d.GetContext("s1")
	if err != nil || len(snap.Entities) != 1 {
		t.Fatalf("initial scan: %v %+v", err, snap)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.handleGoIDEEvent(codestudio.EventEnvelope{Type: "document.saved", SessionID: "s1", Payload: codestudio.Document{RelativePath: "main.go"}})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if snap, _ = d.GetContext("s1"); len(snap.Entities) == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(snap.Entities) != 2 {
		t.Fatalf("document.saved must rescan the file, got %+v", snap.Entities)
	}
	d.handleGoIDEEvent(codestudio.EventEnvelope{Type: "session.closed", SessionID: "s1"})
	if snap, _ = d.GetContext("s1"); snap.Version != 1 {
		t.Fatalf("session.closed must drop the context, got version %d", snap.Version)
	}
}
