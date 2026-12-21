package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(nil, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "usage") {
		t.Fatalf("missing args: code %d, stderr %q", code, errOut.String())
	}

	dataDir, project := t.TempDir(), t.TempDir()
	for i, want := range []string{"seeded", "note: replacing existing state"} {
		out.Reset()
		if code := run([]string{dataDir, project}, &out, &errOut); code != 0 {
			t.Fatalf("run %d: code %d, stderr %q", i, code, errOut.String())
		}
		if !strings.Contains(out.String(), want) || !strings.Contains(out.String(), filepath.Base(project)) {
			t.Fatalf("run %d: stdout %q, want %q", i, out.String(), want)
		}
	}

	// A data "directory" that is a plain file cannot be opened.
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{file, project}, &out, &errOut); code != 1 {
		t.Fatalf("bad data dir: code %d", code)
	}
}
