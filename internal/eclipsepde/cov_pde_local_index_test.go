package eclipsepde

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func covPDEStoredZip(t *testing.T, entry, content string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	writer, err := archive.CreateHeader(&zip.FileHeader{Name: entry, Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func covPDEPatchZipCompression(data []byte, method uint16) {
	for index := 0; index+18 < len(data); index++ {
		switch binary.LittleEndian.Uint32(data[index : index+4]) {
		case 0x04034b50:
			binary.LittleEndian.PutUint16(data[index+8:index+10], method)
		case 0x02014b50:
			binary.LittleEndian.PutUint16(data[index+10:index+12], method)
		}
	}
}

func covPDEWriteBytes(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCovPDEReadJarManifestRejectsInvalidUnsupportedAndCorruptArchives(t *testing.T) {
	t.Run("invalid zip", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "invalid.jar")
		writeText(t, path, "not a zip")
		if _, err := readJarManifest(path); err == nil {
			t.Fatal("an invalid zip must fail")
		}
	})

	t.Run("unsupported compression", func(t *testing.T) {
		data := covPDEStoredZip(t, "META-INF/MANIFEST.MF", "Manifest-Version: 1.0\n")
		covPDEPatchZipCompression(data, 99)
		if _, err := xmlFromJar(data, "META-INF/MANIFEST.MF"); err == nil || !strings.Contains(err.Error(), "compression") {
			t.Fatalf("xmlFromJar compression error = %v", err)
		}
		path := filepath.Join(t.TempDir(), "unsupported.jar")
		covPDEWriteBytes(t, path, data)
		if _, err := readJarManifest(path); err == nil || !strings.Contains(err.Error(), "compression") {
			t.Fatalf("readJarManifest compression error = %v", err)
		}
	})

	t.Run("checksum mismatch", func(t *testing.T) {
		content := "Manifest-Version: 1.0\nBundle-SymbolicName: checksum\nBundle-Version: 1.0.0\n"
		data := covPDEStoredZip(t, "META-INF/MANIFEST.MF", content)
		index := bytes.Index(data, []byte(content))
		if index < 0 {
			t.Fatal("stored manifest content not found")
		}
		data[index] ^= 0xff
		path := filepath.Join(t.TempDir(), "corrupt.jar")
		covPDEWriteBytes(t, path, data)
		if _, err := readJarManifest(path); err == nil || !strings.Contains(strings.ToLower(err.Error()), "checksum") {
			t.Fatalf("checksum error = %v", err)
		}
	})

	t.Run("oversized manifest", func(t *testing.T) {
		data := covPDEStoredZip(t, "META-INF/MANIFEST.MF", strings.Repeat("x", maxBundleManifestBytes+1))
		path := filepath.Join(t.TempDir(), "large.jar")
		covPDEWriteBytes(t, path, data)
		if _, err := readJarManifest(path); err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("oversized manifest error = %v", err)
		}
	})
}

func TestCovPDEIndexTargetDirectoryValidatesRoot(t *testing.T) {
	index := NewBundleIndex()
	missing := filepath.Join(t.TempDir(), "missing")
	if err := index.IndexTargetDirectory(missing); !os.IsNotExist(err) {
		t.Fatalf("missing root error = %v", err)
	}
	file := filepath.Join(t.TempDir(), "target")
	writeText(t, file, "not a directory")
	if err := index.IndexTargetDirectory(file); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("file root error = %v", err)
	}
}

func TestCovPDEParseTargetEntryReportsExplodedManifestProblems(t *testing.T) {
	directory := t.TempDir()
	entry := targetEntry{path: directory, exploded: true}
	if bundle, problem := parseTargetEntry(entry); bundle != nil || problem == nil || !strings.Contains(problem.Message, "exploded bundle manifest is not readable") {
		t.Fatalf("missing exploded manifest = %+v %+v", bundle, problem)
	}
	writeText(t, filepath.Join(directory, "META-INF", "MANIFEST.MF"), "not a manifest\n")
	if bundle, problem := parseTargetEntry(entry); bundle != nil || problem == nil || !strings.Contains(problem.Message, "exploded bundle manifest is not a valid bundle") {
		t.Fatalf("invalid exploded manifest = %+v %+v", bundle, problem)
	}
}

func TestCovPDESingleEntryIndexHelpersAddJarAndExplodedBundles(t *testing.T) {
	index := NewBundleIndex()
	jar := filepath.Join(t.TempDir(), "jar.jar")
	writeJar(t, jar, "Bundle-SymbolicName: jar.bundle\nBundle-Version: 1.0.0\n")
	index.indexJarBundle(jar)
	exploded := filepath.Join(t.TempDir(), "exploded")
	writeText(t, filepath.Join(exploded, "META-INF", "MANIFEST.MF"), "Bundle-SymbolicName: exploded.bundle\nBundle-Version: 2.0.0\n")
	index.indexExplodedBundle(exploded)

	entries := index.All()
	if len(entries) != 2 || len(index.Problems) != 0 {
		t.Fatalf("entries = %+v problems = %+v", entries, index.Problems)
	}
	if entries[0].Bundle.SymbolicName != "jar.bundle" || entries[0].Exploded || entries[0].Source != SourceTarget {
		t.Fatalf("jar entry = %+v", entries[0])
	}
	if entries[1].Bundle.SymbolicName != "exploded.bundle" || !entries[1].Exploded || entries[1].Source != SourceTarget {
		t.Fatalf("exploded entry = %+v", entries[1])
	}
}
