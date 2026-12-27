package oassync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLastAppliedSpecPathAndIsLastAppliedSpecPath(t *testing.T) {
	dir := t.TempDir()
	path := LastAppliedSpecPath(dir)
	if want := filepath.Join(dir, "openapi", "spec.json"); path != want {
		t.Fatalf("LastAppliedSpecPath = %q, want %q", path, want)
	}
	cases := []struct {
		path string
		want bool
	}{
		{filepath.Join(dir, "openapi", "spec.json"), true},
		{filepath.Join(dir, "other", "spec.json"), false},
		{filepath.Join(dir, "openapi", "other.json"), false},
		{filepath.Join(dir, "spec.json"), false},
	}
	for _, tc := range cases {
		if got := IsLastAppliedSpecPath(tc.path); got != tc.want {
			t.Errorf("IsLastAppliedSpecPath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestWriteReadDeleteLastAppliedSpec(t *testing.T) {
	root := t.TempDir()
	collectionDir := filepath.Join(root, "workspaces", "Team", "collections", "Pets")

	if got := ReadLastAppliedSpec(root, collectionDir); got.Exists || got.Error != "" {
		t.Fatalf("read before write = %+v", got)
	}
	if err := WriteLastAppliedSpec(collectionDir, `{"openapi":"3.0.0"}`); err != nil {
		t.Fatalf("WriteLastAppliedSpec: %v", err)
	}
	got := ReadLastAppliedSpec(root, collectionDir)
	if !got.Exists || got.Content != `{"openapi":"3.0.0"}` || got.Error != "" {
		t.Fatalf("read after write = %+v", got)
	}
	if want := "workspaces/Team/collections/Pets/openapi/spec.json"; got.Path != want {
		t.Fatalf("Path = %q, want %q", got.Path, want)
	}
	if data, err := os.ReadFile(LastAppliedSpecPath(collectionDir)); err != nil || string(data) != `{"openapi":"3.0.0"}` {
		t.Fatalf("snapshot file = %q, %v", data, err)
	}

	if err := DeleteLastAppliedSpec(collectionDir); err != nil {
		t.Fatalf("DeleteLastAppliedSpec: %v", err)
	}
	if _, err := os.Stat(filepath.Join(collectionDir, "openapi")); !os.IsNotExist(err) {
		t.Fatalf("openapi folder still exists: %v", err)
	}
	if got := ReadLastAppliedSpec(root, collectionDir); got.Exists || got.Error != "" {
		t.Fatalf("read after delete = %+v", got)
	}
	if err := DeleteLastAppliedSpec(collectionDir); err != nil {
		t.Fatalf("delete of a missing snapshot: %v", err)
	}
}

func TestWriteLastAppliedSpecRefusesANonRegularFile(t *testing.T) {
	collectionDir := t.TempDir()
	if err := os.MkdirAll(LastAppliedSpecPath(collectionDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteLastAppliedSpec(collectionDir, "{}"); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("write over a folder = %v", err)
	}
	if got := ReadLastAppliedSpec(t.TempDir(), collectionDir); got.Error == "" || !strings.Contains(got.Error, "not a regular file") {
		t.Fatalf("read of a folder snapshot = %+v", got)
	}
}

func TestLastAppliedSpecSizeCap(t *testing.T) {
	collectionDir := t.TempDir()
	tooBig := strings.Repeat("x", maxSpecReadBytes+1)
	if err := WriteLastAppliedSpec(collectionDir, tooBig); err == nil || !strings.Contains(err.Error(), "larger than 100 MB") {
		t.Fatalf("write over the cap = %v", err)
	}

	root := t.TempDir()
	path := filepath.Join(root, "big.yaml")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, maxSpecReadBytes+1); err != nil {
		t.Fatal(err)
	}
	if got := ReadSourceFile(root, "big.yaml"); !strings.Contains(got.Error, "larger than 100 MB") {
		t.Fatalf("read over the cap = %+v", got)
	}
}
