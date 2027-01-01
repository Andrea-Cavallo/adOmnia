package git

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCovGitPorcelainStatusMatrix(t *testing.T) {
	input := strings.Join([]string{
		" M worktree.txt",
		"M  staged.txt",
		"?? untracked.txt",
		"UU conflicted.txt",
		"## main...origin/main",
		"bad",
		"",
	}, "\n")
	want := []FileChange{
		{Path: "worktree.txt", Worktree: "M", Status: " M"},
		{Path: "staged.txt", Index: "M", Status: "M "},
		{Path: "untracked.txt", Index: "?", Worktree: "?", Status: "??"},
		{Path: "conflicted.txt", Index: "U", Worktree: "U", Status: "UU", Conflicted: true},
	}
	if got := parsePorcelain(input); !reflect.DeepEqual(got, want) {
		t.Fatalf("parsePorcelain() = %#v, want %#v", got, want)
	}

	for _, code := range []string{"DD", "AU", "UD", "UA", "DU", "AA", "UU"} {
		t.Run(code, func(t *testing.T) {
			changes := parsePorcelain(code + " file.txt")
			if len(changes) != 1 || !changes[0].Conflicted {
				t.Fatalf("parsePorcelain(%q) = %#v, want one conflict", code, changes)
			}
		})
	}
}

func TestCovGitWorkingTreeStatusProjection(t *testing.T) {
	tree := workingTree{
		branch: "feature",
		ahead:  2,
		behind: 3,
		changes: []FileChange{
			{Path: "modified.txt", Status: " M"},
			{Path: "new.txt", Status: "??"},
		},
	}
	want := Status{
		Branch: "feature", Dirty: true, AheadCount: 2, BehindCount: 3,
		Modified: []string{"modified.txt"}, Untracked: []string{"new.txt"},
	}
	if got := tree.status(); !reflect.DeepEqual(got, want) {
		t.Fatalf("workingTree.status() = %#v, want %#v", got, want)
	}

	empty := (workingTree{}).status()
	if empty.Dirty || empty.Modified == nil || empty.Untracked == nil || len(empty.Modified) != 0 || len(empty.Untracked) != 0 {
		t.Fatalf("empty workingTree.status() = %#v, want clean non-nil collections", empty)
	}
}

func TestCovGitReadOnlyCommandBoundaries(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{name: "remote show", args: []string{"remote", "show", "origin"}, want: true},
		{name: "remote update", args: []string{"remote", "update"}, want: false},
		{name: "stash show", args: []string{"stash", "show", "stash@{0}"}, want: true},
		{name: "stash without subcommand", args: []string{"stash"}, want: false},
		{name: "tag contains value", args: []string{"tag", "--contains=HEAD"}, want: true},
		{name: "tag create", args: []string{"tag", "v1", "HEAD"}, want: false},
		{name: "config get all", args: []string{"config", "--get-all", "user.name"}, want: true},
		{name: "config get regexp", args: []string{"config", "--get-regexp", `^user\.}`}, want: true},
		{name: "config short list", args: []string{"config", "-l"}, want: true},
		{name: "config write with global", args: []string{"config", "--global", "user.name", "Test"}, want: false},
		{name: "worktree list porcelain", args: []string{"worktree", "list", "--porcelain"}, want: true},
		{name: "worktree lock", args: []string{"worktree", "lock", "path"}, want: false},
		{name: "branch move value", args: []string{"branch", "--move=old", "new"}, want: false},
		{name: "branch list format", args: []string{"branch", "--format=%(refname)"}, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := readOnlyGit(test.args); got != test.want {
				t.Fatalf("readOnlyGit(%v) = %v, want %v", test.args, got, test.want)
			}
		})
	}
}

func TestCovGitRepositoryPathBoundaries(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "nested", "project")
	sibling := root + "-other"

	if !sameRepository(root, root) || !sameRepository(root, child) || !sameRepository(child, root) {
		t.Fatal("sameRepository must match equal paths and either containment direction")
	}
	if sameRepository(root, sibling) {
		t.Fatal("sameRepository must not match a sibling sharing the same path prefix")
	}
	if pathContains(root, root) || !pathContains(root, child) || pathContains(child, root) || pathContains(root, sibling) {
		t.Fatal("pathContains returned an incorrect containment boundary")
	}
}

func TestCovGitStatusRejectsCorruptIndex(t *testing.T) {
	repo := newRepo(t)
	commit(t, repo, "a.txt", "content\n", "base")
	if err := os.WriteFile(filepath.Join(repo, ".git", "index"), []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readWorkingTree(repo); err == nil || !strings.Contains(err.Error(), "git status --porcelain") {
		t.Fatalf("readWorkingTree(corrupt index) error = %v", err)
	}
}

func TestCovGitTimeoutErrorText(t *testing.T) {
	err := gitTimeoutError([]string{"status", "--porcelain"})
	want := "git status --porcelain: timed out; check for a stuck lock, credential prompt or slow connection"
	if err == nil || err.Error() != want {
		t.Fatalf("gitTimeoutError() = %v, want %q", err, want)
	}
}
