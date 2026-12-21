package fileio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCovFileioAtomicWriteErrorsAndOverwrite(t *testing.T) {
	// A missing parent folder is reported as a preparation failure.
	missing := filepath.Join(t.TempDir(), "missing", "file.txt")
	if err := AtomicWriteFile(missing, []byte("x"), 0o644); err == nil || !strings.Contains(err.Error(), "could not prepare the save") {
		t.Fatalf("missing folder = %v", err)
	}
	// Writing over an existing file replaces its content and leaves no temp files behind.
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.go")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWriteFile(path, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "new" {
		t.Fatalf("content = %q %v", data, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("leftover temporary files: %v %v", entries, err)
	}
	// Empty data creates an empty file.
	empty := filepath.Join(dir, "empty.txt")
	if err := AtomicWriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(empty); err != nil || info.Size() != 0 {
		t.Fatalf("empty file = %v %v", info, err)
	}
}
