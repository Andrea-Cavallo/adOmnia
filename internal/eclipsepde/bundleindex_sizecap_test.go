package eclipsepde

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Manifest reads (jar or exploded) are capped to bound zip-bomb expansion during
// indexing (security audit F-0c8f6ec573).
func TestReadFileCappedRefusesOversizedManifest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MANIFEST.MF")
	big := strings.Repeat(" ", maxBundleManifestBytes+1)
	if err := os.WriteFile(path, []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readFileCapped(path, maxBundleManifestBytes); err == nil {
		t.Fatal("expected an error for an oversized manifest")
	}
}

func TestReadFileCappedReadsSmallManifest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MANIFEST.MF")
	content := "Manifest-Version: 1.0\nBundle-SymbolicName: com.acme.test\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := readFileCapped(path, maxBundleManifestBytes)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != content {
		t.Fatalf("unexpected content %q", data)
	}
}
