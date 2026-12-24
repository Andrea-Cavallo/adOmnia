package collectionfs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Collection files over the cap must be refused on the import/inspect path instead of
// being read whole into memory (security audit F-2708193b74).
func TestReadCollectionFileRefusesOversizedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "request.json")
	big := strings.Repeat(" ", maxCollectionFileBytes+1)
	if err := os.WriteFile(path, []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readCollectionFile(path); err == nil {
		t.Fatal("expected an error for an oversized collection file")
	}
}

func TestReadCollectionFileReadsSmallFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(path, []byte(`{"name":"r"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := readCollectionFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"name":"r"}` {
		t.Fatalf("unexpected content %q", data)
	}
}
