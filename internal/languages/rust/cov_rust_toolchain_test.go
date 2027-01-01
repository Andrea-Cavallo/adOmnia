package rust

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCovRustSetProjectToolchainRemoveFailureSurfaces: se il file delle impostazioni è una cartella
// non vuota, la rimozione per azzerare la scelta fallisce e l'errore arriva al chiamante invece di
// essere ignorato.
func TestCovRustSetProjectToolchainRemoveFailureSurfaces(t *testing.T) {
	root := t.TempDir()
	settingsDir := filepath.Join(root, filepath.FromSlash(ProjectRustSettingsFile))
	if err := os.MkdirAll(filepath.Join(settingsDir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SetProjectToolchain(root, "", ""); err == nil {
		t.Fatal("clearing onto a non-empty directory must fail")
	}
}

// TestCovRustSetProjectToolchainMkdirFailureSurfaces: con la radice del progetto che è un file, la
// creazione della cartella .adomnia fallisce e l'errore arriva al chiamante; nessuna scelta viene
// salvata.
func TestCovRustSetProjectToolchainMkdirFailureSurfaces(t *testing.T) {
	root := t.TempDir()
	rootFile := writeFile(t, root, "project-file", "not a folder")
	cargo := writeFile(t, root, "cargo.exe", "")
	if err := SetProjectToolchain(rootFile, "", cargo); err == nil {
		t.Fatal("saving onto a root that is a file must fail")
	}
	if got := ProjectToolchain(rootFile, ""); got != "" {
		t.Fatalf("nothing must be persisted, got %q", got)
	}
}
