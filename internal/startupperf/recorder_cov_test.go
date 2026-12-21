package startupperf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordCovNullFrontendAndBadDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := Record(dir, "null", nil); err != nil {
		t.Fatalf("null frontend: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, Filename))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "\n") != 1 || !strings.Contains(string(data), `"frontend":{}`) {
		t.Fatalf("sample = %q", data)
	}
	// A regular file cannot be used as a directory.
	file := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Record(file, `{}`, nil); err == nil || !strings.Contains(err.Error(), "create startup performance directory") {
		t.Fatalf("bad dir error = %v", err)
	}
}
