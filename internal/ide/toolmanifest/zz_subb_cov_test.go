package toolmanifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubbEnsureWriteFailure(t *testing.T) {
	// The manifest path is a directory, so the first write fails clearly.
	path := filepath.Join(t.TempDir(), "manifest-dir")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	err := Ensure(path, "demo", "1.0.0", nil, []byte("{}"))
	if err == nil || !strings.Contains(err.Error(), "could not record the demo manifest") {
		t.Fatalf("Ensure write failure = %v", err)
	}
}
