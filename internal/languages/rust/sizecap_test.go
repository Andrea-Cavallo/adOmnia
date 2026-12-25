package rust

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Cargo.toml / Cargo.lock reads on the dependency path go through readLimited like
// the sibling manifest reads (security audit F-149244e3d7, F-acd08df72b).
func TestReadCargoDependenciesRefusesOversizedManifest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Cargo.toml")
	big := strings.Repeat(" ", maxManifestBytes+1)
	if err := os.WriteFile(path, []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadCargoDependencies(path); err == nil {
		t.Fatal("expected an error for an oversized Cargo.toml")
	}
}

func TestCargoLockTreeRefusesOversizedLockfile(t *testing.T) {
	root := t.TempDir()
	big := strings.Repeat(" ", maxManifestBytes+1)
	if err := os.WriteFile(filepath.Join(root, "Cargo.lock"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := CargoLockTree(root); err == nil {
		t.Fatal("expected an error for an oversized Cargo.lock")
	}
}

func TestReadCargoDependenciesReadsSmallManifest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Cargo.toml")
	content := "[dependencies]\nserde = \"1\"\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	deps, err := ReadCargoDependencies(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(deps) != 1 || deps[0].Name != "serde" {
		t.Fatalf("unexpected deps %+v", deps)
	}
}
