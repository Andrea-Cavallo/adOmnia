package web

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A project-controlled package.json over the cap must be refused with ManifestError
// instead of being read whole into memory (security audit F-41a82e6c56).
func TestInspectRefusesOversizedPackageJSON(t *testing.T) {
	dir := t.TempDir()
	big := strings.Repeat(" ", maxPackageJSONBytes+1)
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Inspect(dir, dir)
	var manifestErr *ManifestError
	if err == nil {
		t.Fatal("expected ManifestError for oversized package.json")
	}
	if !errors.As(err, &manifestErr) {
		t.Fatalf("expected ManifestError, got %T: %v", err, err)
	}
}

// A package.json exactly at the cap still parses.
func TestInspectAcceptsPackageJSONAtTheCap(t *testing.T) {
	dir := t.TempDir()
	prefix := `{"name":"x","description":"`
	suffix := `"}`
	padding := maxPackageJSONBytes - len(prefix) - len(suffix)
	content := prefix + strings.Repeat("a", padding) + suffix
	if len(content) != maxPackageJSONBytes {
		t.Fatalf("test content must be exactly at the cap, got %d", len(content))
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := Inspect(dir, dir)
	if err != nil {
		t.Fatalf("package.json at the cap must parse: %v", err)
	}
	if info.Name != "x" {
		t.Fatalf("expected name x, got %q", info.Name)
	}
}
