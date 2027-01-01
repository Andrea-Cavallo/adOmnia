package clilauncher

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteLauncherNeverReplacesAForeignCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bin", "adomnia")
	for _, content := range []string{"# " + marker + " 1", "# " + marker + " 2"} { // install, then update
		if err := writeLauncher(path, content); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != content {
			t.Fatalf("launcher = %q, want %q", got, content)
		}
	}
	if err := os.WriteFile(path, []byte("someone else"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeLauncher(path, marker); err == nil {
		t.Fatal("a foreign command was replaced")
	}
	if got, _ := os.ReadFile(path); string(got) != "someone else" {
		t.Fatalf("the foreign command changed: %q", got)
	}
}

func TestRunRefusesUnknownArguments(t *testing.T) {
	for _, args := range [][]string{{CommandInstall, "folder"}, {CommandInstallWSL, "a", "b"}, {CommandInstall, "--nope"}} {
		var stdout, stderr bytes.Buffer
		if code := Run("adomnia", args, &stdout, &stderr); code != 2 || stderr.Len() == 0 {
			t.Errorf("Run(%v) = %d, %q", args, code, stderr.String())
		}
	}
	if got := shellQuote("/it's here"); got != `'/it'\''s here'` || strings.Count(got, "'") != 5 {
		t.Errorf("shellQuote = %s", got)
	}
}
