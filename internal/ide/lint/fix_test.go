package lint

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestFix(t *testing.T) (fix Fix, a, b string) {
	t.Helper()
	root := t.TempDir()
	a, b = write(t, root, "a.txt", "a1"), write(t, root, "b.txt", "b1")
	fix, err := NewFix(map[string]string{b: "b2", a: "a2"})
	if err != nil {
		t.Fatal(err)
	}
	return fix, a, b
}

func TestFixWritesEveryFileAndKeepsItsMode(t *testing.T) {
	fix, a, b := newTestFix(t)
	if len(fix.Files) != 2 || fix.Files[0] != (FixedFile{Path: a, Original: "a1", Fixed: "a2"}) {
		t.Fatalf("files = %+v", fix.Files)
	}
	if err := fix.Apply(); err != nil {
		t.Fatal(err)
	}
	if read(t, a) != "a2" || read(t, b) != "b2" {
		t.Fatal("not written")
	}
	if info, _ := os.Stat(a); info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("mode = %v", info.Mode())
	}
}

func TestFixWritesNothingWhenOneFileChanged(t *testing.T) {
	fix, a, b := newTestFix(t)
	write(t, filepath.Dir(b), "b.txt", "typed")
	if err := fix.Apply(); !errors.Is(err, ErrStale) || !strings.Contains(err.Error(), "b.txt") {
		t.Fatalf("error = %v", err)
	}
	if read(t, a) != "a1" || read(t, b) != "typed" {
		t.Fatal("something was written")
	}
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	if err := fix.Apply(); err == nil || read(t, a) != "a1" {
		t.Fatalf("a deleted file: %v", err)
	}
}

func TestFixPutsBackTheFilesAlreadyWrittenWhenOneFails(t *testing.T) {
	fix, a, b := newTestFix(t)
	full := errors.New("disk full")
	err := fix.apply(func(path string, data []byte, mode os.FileMode) error {
		if path == b {
			return full
		}
		return os.WriteFile(path, data, mode)
	})
	if !errors.Is(err, full) || read(t, a) != "a1" || read(t, b) != "b1" {
		t.Fatalf("error = %v, a = %q, b = %q", err, read(t, a), read(t, b))
	}
}
