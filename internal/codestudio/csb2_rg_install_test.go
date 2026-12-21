package codestudio

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

func TestCSB2InstallRipgrepErrors(t *testing.T) {
	if _, ok := RipgrepInstallable(); !ok {
		t.Skip("no ripgrep build for this platform")
	}
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.InstallRipgrep(context.Background()); err == nil {
		t.Fatal("expected error without toolsRoot")
	}
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	service.toolsRoot = file
	if _, err := service.InstallRipgrep(context.Background()); err == nil {
		t.Fatal("expected mkdir error when toolsRoot is a file")
	}

	service.toolsRoot = t.TempDir()
	previous := netpolicy.Current()
	if _, err := netpolicy.Save(netpolicy.Settings{Offline: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = netpolicy.Save(previous) })
	if _, err := service.InstallRipgrep(context.Background()); err == nil {
		t.Fatal("expected download error in offline mode")
	}
}

func TestCSB2ExtractRipgrepBinaryErrors(t *testing.T) {
	work := t.TempDir()
	if _, err := extractRipgrepBinary(filepath.Join(work, "missing.zip"), "missing.zip", work, "rg.exe"); err == nil {
		t.Fatal("missing zip should error")
	}
	badZip := filepath.Join(work, "bad.zip")
	if err := os.WriteFile(badZip, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractRipgrepBinary(badZip, "bad.zip", work, "rg.exe"); err == nil {
		t.Fatal("invalid zip should error")
	}

	var zipMissing bytes.Buffer
	zw := zip.NewWriter(&zipMissing)
	entry, err := zw.Create("ripgrep/README.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("readme")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipMissingPath := filepath.Join(work, "missing-entry.zip")
	if err := os.WriteFile(zipMissingPath, zipMissing.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractRipgrepBinary(zipMissingPath, "missing-entry.zip", work, "rg.exe"); err == nil {
		t.Fatal("zip without binary should error")
	}

	if _, err := extractRipgrepBinary(filepath.Join(work, "missing.tar.gz"), "missing.tar.gz", work, "rg"); err == nil {
		t.Fatal("missing tar should error")
	}
	badGzip := filepath.Join(work, "bad.tar.gz")
	if err := os.WriteFile(badGzip, []byte("not gzip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractRipgrepBinary(badGzip, "bad.tar.gz", work, "rg"); err == nil {
		t.Fatal("invalid gzip should error")
	}

	var invalidTar bytes.Buffer
	gz := gzip.NewWriter(&invalidTar)
	if _, err := gz.Write([]byte("this is not a tar archive")); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	invalidTarPath := filepath.Join(work, "invalid.tar.gz")
	if err := os.WriteFile(invalidTarPath, invalidTar.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractRipgrepBinary(invalidTarPath, "invalid.tar.gz", work, "rg"); err == nil {
		t.Fatal("invalid tar should error")
	}

	makeTar := func(entries map[string][]byte, dirs []string) []byte {
		var buf bytes.Buffer
		gzw := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gzw)
		for _, dir := range dirs {
			if err := tw.WriteHeader(&tar.Header{Name: dir, Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
				t.Fatal(err)
			}
		}
		for name, payload := range entries {
			if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(payload))}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(payload); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gzw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	missingTar := filepath.Join(work, "no-binary.tar.gz")
	if err := os.WriteFile(missingTar, makeTar(map[string][]byte{"ripgrep/README": []byte("r")}, []string{"ripgrep/"}), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractRipgrepBinary(missingTar, "no-binary.tar.gz", work, "rg"); err == nil {
		t.Fatal("tar without binary should error")
	}

	withBinary := filepath.Join(work, "with-binary.tar.gz")
	if err := os.WriteFile(withBinary, makeTar(map[string][]byte{"ripgrep/rg": []byte("payload")}, []string{"ripgrep/"}), 0o644); err != nil {
		t.Fatal(err)
	}
	binary, err := extractRipgrepBinary(withBinary, "with-binary.tar.gz", work, "rg")
	if err != nil || string(binary) != "payload" {
		t.Fatalf("tar binary = %q, %v", binary, err)
	}
}
