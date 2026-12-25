package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Folder comparison must apply the per-file byte cap on the walk path too, not only
// in compareTextFile (security audit F-c9087e605d).
func TestTreeFingerprintsRefusesOversizedFile(t *testing.T) {
	root := t.TempDir()
	big := strings.Repeat(" ", maxCompareFileBytes+1)
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := treeFingerprints(root); err == nil {
		t.Fatal("expected an error for a file over the comparison limit")
	}
}

func TestTreeFingerprintsHashesSmallFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := treeFingerprints(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
}
