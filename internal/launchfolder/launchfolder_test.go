package launchfolder

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFromArgsResolvesTheFirstDirectory(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "api")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "spec.yaml")
	if err := os.WriteFile(file, []byte("openapi: 3.0.0"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Flags and file arguments are skipped; the first directory wins and is
	// returned cleaned and absolute.
	got := FromArgs("", []string{"--verbose", file, sub, root})
	if want := filepath.Clean(sub); got != want {
		t.Fatalf("FromArgs = %q, want %q", got, want)
	}
}

func TestFromArgsResolvesRelativeDirectories(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)

	if got, want := FromArgs("", []string{"."}), filepath.Clean(root); got != want {
		t.Fatalf("FromArgs(\".\") = %q, want %q", got, want)
	}
	if got, want := FromArgs("", []string{".."}), filepath.Dir(filepath.Clean(root)); got != want {
		t.Fatalf("FromArgs(\"..\") = %q, want %q", got, want)
	}
}

func TestFromArgsUsesTheLaunchingTerminalFolder(t *testing.T) {
	root := t.TempDir()
	t.Chdir(t.TempDir()) // the running instance works somewhere else
	if got := FromArgs(root, []string{"."}); got != filepath.Clean(root) {
		t.Fatalf("FromArgs(root, \".\") = %q, want %q", got, root)
	}
}

func TestFromArgsIgnoresEverythingThatIsNotADirectory(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "spec.yaml")
	if err := os.WriteFile(file, []byte("openapi: 3.0.0"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)

	for name, args := range map[string][]string{
		"no arguments":       {},
		"flags only":         {"-v", "--help"},
		"a file":             {file},
		"a missing path":     {filepath.Join(root, "does-not-exist")},
		"empty argument":     {""},
		"only empty strings": {"", ""},
	} {
		if got := FromArgs("", args); got != "" {
			t.Errorf("FromArgs(%s) = %q, want \"\"", name, got)
		}
	}
}

func TestStoreHandsTheFolderOverOnce(t *testing.T) {
	store := &Store{}
	if got := store.Consume(); got != "" {
		t.Fatalf("empty store Consume = %q, want \"\"", got)
	}

	store.Set("C:\\work\\api")
	if got := store.Consume(); got != "C:\\work\\api" {
		t.Fatalf("Consume = %q, want the stored folder", got)
	}
	if got := store.Consume(); got != "" {
		t.Fatalf("second Consume = %q, want \"\" (consumed exactly once)", got)
	}

	store.Set("first")
	store.Set("second")
	if got := store.Consume(); got != "second" {
		t.Fatalf("Consume after re-Set = %q, want \"second\"", got)
	}
}
