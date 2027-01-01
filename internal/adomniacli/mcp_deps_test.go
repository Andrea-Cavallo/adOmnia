package adomniacli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Offline, so the test never reaches OSV: the go.mod is still found and the report is returned.
func TestMCPScanDependenciesReadsTheProjectManifests(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	root := t.TempDir()
	gomod := "module example.com/demo\n\ngo 1.22\n\nrequire github.com/google/uuid v1.6.0\n"
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}
	server := &mcpServer{workspace: root}
	text, err := server.callTool("project_scan_dependencies", []byte(`{"project":`+strconv.Quote(root)+`,"offline":true}`))
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	for _, want := range []string{`"report"`, `"summary"`, `"findings"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %s in %s", want, text)
		}
	}
	if _, err := server.projectScanDependencies(filepath.Join(root, "missing"), true); err == nil {
		t.Fatal("a missing folder must be refused")
	}
}
