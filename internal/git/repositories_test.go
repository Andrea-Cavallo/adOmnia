package git

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRepositoryFoldersIncludesWorktreesAndSkipsDependencies(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"api/.git", "worker", "node_modules/ignored/.git", ".cache/ignored/.git"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "worker/.git"), []byte("gitdir: /some/worktree\n"), 0600); err != nil {
		t.Fatal(err)
	}
	repos, err := RepositoryFolders(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 2 || repos[0] != filepath.Join(root, "api") || repos[1] != filepath.Join(root, "worker") {
		t.Fatalf("unexpected repository folders: %v", repos)
	}
}

func TestRepositoryFoldersWorkspaceBoundary(t *testing.T) {
	root := filepath.Join(t.TempDir(), "example-workspace")
	for _, name := range []string{"_study/gortex", "OpenHack", "example", "example/vendor/dep", "example/fixtures/clone"} {
		if err := os.MkdirAll(filepath.Join(root, name, ".git"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	project := filepath.Join(root, "example")
	for _, folder := range []string{root, project} {
		repos, err := RepositoryFolders(folder)
		if err != nil || len(repos) != 1 || repos[0] != project {
			t.Fatalf("got %v %v", repos, err)
		}
	}
}
