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

	// Flags are skipped; the first path wins and is returned cleaned and absolute.
	got := FromArgs("", []string{"--verbose", sub, file, root})
	if want := (Target{Folder: sub}); got != want {
		t.Fatalf("FromArgs = %+v, want %+v", got, want)
	}
}

func TestFromArgsOpensAFileInItsProject(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "api", "v1", "main.go")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Outside a repository the folder of the file is the project.
	if got, want := FromArgs(filepath.Dir(file), []string{"main.go"}), (Target{Folder: filepath.Dir(file), File: "main.go"}); got != want {
		t.Fatalf("FromArgs = %+v, want %+v", got, want)
	}
	// In a worktree .git is a file.
	if err := os.WriteFile(filepath.Join(root, "api", ".git"), []byte("gitdir: x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := FromArgs("", []string{file}), (Target{Folder: filepath.Join(root, "api"), File: "v1/main.go"}); got != want {
		t.Fatalf("FromArgs = %+v, want %+v", got, want)
	}
}

func TestFromArgsResolvesRelativeDirectories(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)

	if got, want := FromArgs("", []string{"."}).Folder, filepath.Clean(root); got != want {
		t.Fatalf("FromArgs(\".\") = %q, want %q", got, want)
	}
	if got, want := FromArgs("", []string{".."}).Folder, filepath.Dir(filepath.Clean(root)); got != want {
		t.Fatalf("FromArgs(\"..\") = %q, want %q", got, want)
	}
}

func TestFromArgsUsesTheLaunchingTerminalFolder(t *testing.T) {
	root := t.TempDir()
	t.Chdir(t.TempDir()) // the running instance works somewhere else
	if got := FromArgs(root, []string{"."}).Folder; got != filepath.Clean(root) {
		t.Fatalf("FromArgs(root, \".\") = %q, want %q", got, root)
	}
}

func TestFromArgsIgnoresEverythingThatIsNotAPath(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)

	for name, args := range map[string][]string{
		"no arguments":       {},
		"flags only":         {"-v", "--help"},
		"a missing path":     {filepath.Join(root, "does-not-exist")},
		"empty argument":     {""},
		"only empty strings": {"", ""},
	} {
		if got := FromArgs("", args); got != (Target{}) {
			t.Errorf("FromArgs(%s) = %+v, want nothing", name, got)
		}
	}
}

func TestStoreHandsTheTargetOverOnce(t *testing.T) {
	store := &Store{}
	if got := store.Consume(); got != (Target{}) {
		t.Fatalf("empty store Consume = %+v", got)
	}
	store.Set(Target{Folder: "first"})
	store.Set(Target{Folder: "second", File: "main.go"})
	if got, want := store.Consume(), (Target{Folder: "second", File: "main.go"}); got != want {
		t.Fatalf("Consume = %+v, want %+v", got, want)
	}
	if got := store.Consume(); got != (Target{}) {
		t.Fatalf("second Consume = %+v, want nothing (consumed exactly once)", got)
	}
}
