package startupperf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubbRecordOpenFailure(t *testing.T) {
	dir := t.TempDir()
	// Creating a directory where the samples file should live makes OpenFile fail.
	if err := os.MkdirAll(filepath.Join(dir, Filename), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Record(dir, `{}`, nil); err == nil || !strings.Contains(err.Error(), "open startup performance samples") {
		t.Fatalf("open error = %v", err)
	}
}
