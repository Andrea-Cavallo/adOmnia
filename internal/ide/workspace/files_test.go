package workspace

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReadTextFileReturnsContentAndDiskToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.go")
	content := "package main\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	text, info, token, err := ReadTextFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if text != content {
		t.Fatalf("text = %q", text)
	}
	if info == nil || info.Size() != int64(len(content)) {
		t.Fatalf("info = %#v", info)
	}
	if token != DiskToken([]byte(content), info) {
		t.Fatalf("token = %q", token)
	}
}

func TestReadTextFileRejectsMissingBinaryAndInvalidUTF8(t *testing.T) {
	dir := t.TempDir()
	if _, _, _, err := ReadTextFile(filepath.Join(dir, "missing.go")); err == nil {
		t.Fatal("missing file must fail")
	}

	binary := filepath.Join(dir, "blob.bin")
	if err := os.WriteFile(binary, []byte{'a', 0, 'b'}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ReadTextFile(binary); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("binary file: %v", err)
	}

	invalid := filepath.Join(dir, "bad.txt")
	if err := os.WriteFile(invalid, []byte{0xff, 0xfe, 0xfd}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ReadTextFile(invalid); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("invalid utf-8: %v", err)
	}
}

func TestReadTextFileRejectsDocumentsLargerThanTheLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "huge.txt")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(MaxDocumentBytes + 1); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ReadTextFile(path); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("oversize document: %v", err)
	}
}

func TestDiskTokenChangesWhenContentOrSizeChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	first := DiskToken([]byte("one"), info)
	second := DiskToken([]byte("two"), info)
	if first == second {
		t.Fatal("different content must produce a different disk token")
	}
	if !strings.Contains(first, "-3-") {
		t.Fatalf("token should include size: %q", first)
	}
}

func TestNewIDUsesPrefixAndHexSuffix(t *testing.T) {
	id := NewID("doc")
	if !strings.HasPrefix(id, "doc-") {
		t.Fatalf("id = %q", id)
	}
	suffix := strings.TrimPrefix(id, "doc-")
	if len(suffix) != 24 {
		t.Fatalf("suffix = %q", suffix)
	}
	if _, err := hex.DecodeString(suffix); err != nil {
		t.Fatalf("suffix is not hex: %v", err)
	}
	if other := NewID("doc"); other == id {
		t.Fatal("two ids are equal")
	}
	if !utf8.ValidString(id) {
		t.Fatalf("id is not utf-8: %q", id)
	}
}
