package python

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Project files on the environment path are read through readLimited like every
// sibling read (security audit F-00c58c5683): an oversized pyproject.toml or
// .python-version must not be loaded whole into memory.
func TestHasProjectTableRefusesOversizedPyproject(t *testing.T) {
	root := t.TempDir()
	big := strings.Repeat(" ", maxManifestBytes+1)
	if err := os.WriteFile(filepath.Join(root, "pyproject.toml"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	if hasProjectTable(root) {
		t.Fatal("oversized pyproject.toml must not be treated as declaring [project]")
	}
}

func TestReadPythonVersionRefusesOversizedFile(t *testing.T) {
	root := t.TempDir()
	big := strings.Repeat("3.12\n", maxManifestBytes)
	if err := os.WriteFile(filepath.Join(root, ".python-version"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readPythonVersion(root); got != "" {
		t.Fatalf("oversized .python-version must yield empty, got %q", got)
	}
}

func TestReadPythonVersionReadsSmallFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".python-version"), []byte("3.12\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readPythonVersion(root); got != "3.12" {
		t.Fatalf("expected 3.12, got %q", got)
	}
}
