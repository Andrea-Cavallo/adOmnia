//go:build windows

package systemtool

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLookPathFindsBloodWithoutARestart(t *testing.T) {
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("PATH", t.TempDir())
	bin := filepath.Join(local, "Programs", "Blood", "bin")
	if slices.Contains(systemPath(), bin) {
		t.Fatal("a missing folder must not be added")
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "blood.exe"), []byte("MZ"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(systemPath(), bin) {
		t.Fatalf("systemPath = %v, want %s", systemPath(), bin)
	}
	if _, err := LookPath("blood"); err != nil {
		t.Fatal(err)
	}
}
