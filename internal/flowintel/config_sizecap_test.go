package flowintel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A .adomnia/flows.json over maxFlowFileLen must be refused instead of read whole
// (security audit F-d6c37057e6); the .java/.xml siblings already enforce the same cap.
func TestLoadConfigRefusesOversizedFlowsJSON(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".adomnia")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat(" ", maxFlowFileLen+1)
	if err := os.WriteFile(filepath.Join(dir, "flows.json"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadConfig(root); err == nil {
		t.Fatal("expected an error for oversized flows.json")
	}
}

// A missing flows.json is still not an error.
func TestLoadConfigMissingFileStillOk(t *testing.T) {
	if _, found, err := LoadConfig(t.TempDir()); err != nil || found {
		t.Fatalf("missing flows.json must be (false, nil), got found=%v err=%v", found, err)
	}
}
