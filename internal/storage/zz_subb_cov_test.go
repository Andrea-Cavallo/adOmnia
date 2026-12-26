package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubbIsOpenAndOpenErrors(t *testing.T) {
	saved := db
	savedOpened := opened.Swap(false)
	db = nil
	t.Cleanup(func() {
		db = saved
		opened.Store(savedOpened)
	})
	if IsOpen() {
		t.Fatal("IsOpen must be false before Open")
	}
	// A regular file as data directory fails MkdirAll.
	file := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Open(file); err == nil {
		t.Fatal("Open must fail when data directory cannot be created")
	}
	// A directory named adomnia.db makes bolt.Open fail.
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "adomnia", "adomnia.db"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Open(dir); err == nil {
		t.Fatal("Open must fail when the database path is a directory")
	}
	// Real open flips IsOpen and Close resets it.
	good := t.TempDir()
	if err := Open(good); err != nil {
		t.Fatal(err)
	}
	if !IsOpen() {
		t.Fatal("IsOpen must be true after Open")
	}
	if err := Put("collections", "k", []byte("v")); err != nil {
		t.Fatal(err)
	}
	Close()
	if IsOpen() {
		t.Fatal("IsOpen must be false after Close")
	}
}

func TestSubbStorageHandlerErrorsAndListing(t *testing.T) {
	saved := db
	savedOpened := opened.Swap(false)
	db = nil
	t.Cleanup(func() {
		db = saved
		opened.Store(savedOpened)
	})
	dir := t.TempDir()
	if err := Open(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(Close)

	if err := Put("collections", "b", []byte("2")); err != nil {
		t.Fatal(err)
	}
	if err := Put("collections", "a", []byte("1")); err != nil {
		t.Fatal(err)
	}
	keys, err := List("collections", "")
	if err != nil || len(keys) != 2 {
		t.Fatalf("List = %v %v", keys, err)
	}
	if err := Delete("collections", "a"); err != nil {
		t.Fatal(err)
	}
	if v, err := Get("collections", "missing"); err != nil || v != nil {
		t.Fatalf("missing Get = %v %v", v, err)
	}
	values, err := GetMany([]Key{{Bucket: "collections", Item: "b"}, {Bucket: "collections", Item: "missing"}})
	if err != nil || string(values[Key{Bucket: "collections", Item: "b"}]) != "2" || values[Key{Bucket: "collections", Item: "missing"}] != nil {
		t.Fatalf("GetMany = %v %v", values, err)
	}
	if _, err := GetMany([]Key{{Bucket: "unknown", Item: "x"}}); err == nil {
		t.Fatal("GetMany with unknown bucket must fail")
	}
}

func TestSubbRedactionEdgeCases(t *testing.T) {
	cases := map[string]bool{
		"http://:onlypass@host/path": true,
		"http://user@host/path":      true,
		"user:pass@tcp(localhost)":   true,
		"localhost:3306/app":         false,
		"":                           false,
	}
	for value, want := range cases {
		if got := hasEmbeddedCredentials(value); got != want {
			t.Errorf("hasEmbeddedCredentials(%q) = %v want %v", value, got, want)
		}
	}
	// Invalid JSON fails closed: unverifiable content is never exported as is.
	if got := RedactValueForExport([]byte("not json")); got != `"***REDACTED***"` {
		t.Fatalf("invalid json fallback = %q", got)
	}
	// A bare scalar cannot be assessed field by field: it fails closed too,
	// unless it is a protected vault reference.
	if got := RedactValueForExport([]byte(`"plain"`)); got != `"***REDACTED***"` {
		t.Fatalf("scalar string = %q", got)
	}
	if got := RedactValueForExport([]byte(`"vault:encrypted"`)); !strings.Contains(got, "vault:encrypted") {
		t.Fatalf("vault reference must survive: %q", got)
	}
	// URL field with embedded credentials is redacted.
	out := RedactValueForExport([]byte(`{"url":"postgres://u:secret@host/db","n":42,"ok":true}`))
	if strings.Contains(out, "secret") || !strings.Contains(out, "42") {
		t.Fatalf("url redaction = %s", out)
	}
}
