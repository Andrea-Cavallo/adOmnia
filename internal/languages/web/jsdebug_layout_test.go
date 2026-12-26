package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The debugger must be found where its own install command extracts it.
func TestJSDebugIsFoundWhereTheInstallExtractsIt(t *testing.T) {
	tools := t.TempDir()
	plan, err := JSDebugInstallPlan(tools)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.Command, "extract") {
		t.Fatalf("the install no longer extracts into a folder named extract: %s", plan.Command)
	}
	directory := jsDebugDirectory(tools)
	server := filepath.Join(directory, "extract", "js-debug", "src", "dapDebugServer.js")
	if err := os.MkdirAll(filepath.Dir(server), 0o755); err != nil {
		t.Fatal(err)
	}
	report, err := jsDebugReport()
	if err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string][]byte{server: []byte("//"), filepath.Join(directory, "install-report.json"): report} {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if found, _, err := LocateJSDebug(tools); err != nil || found != server {
		t.Fatalf("found %q, %v", found, err)
	}
}
