package project

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSubbEnsureWithinRelativeSamePath(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "a", "b.go")
	if err := EnsureWithin(root, nested); err != nil {
		t.Fatalf("descendant must be within: %v", err)
	}
	if err := EnsureWithin(root, root); err != nil {
		t.Fatalf("root itself must be within: %v", err)
	}
	outside := filepath.Join(filepath.Dir(root), "other")
	if err := EnsureWithin(root, outside); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("outside error = %v", err)
	}
	if err := EnsureWithin(root, filepath.Join(root, "..", "escape")); err == nil {
		t.Fatal(".. escape must be rejected")
	}

	if got := RelativeWithin(root, nested); got != "a/b.go" {
		t.Fatalf("RelativeWithin = %q", got)
	}
	if got := RelativeWithin(root, root); got != "." {
		t.Fatalf("RelativeWithin root = %q", got)
	}
	if got := RelativeWithin("", nested); got != "" {
		t.Fatal("empty root must yield empty")
	}
	if got := RelativeWithin(root, ""); got != "" {
		t.Fatal("empty path must yield empty")
	}
	if got := RelativeWithin(root, outside); got != "" {
		t.Fatal("outside path must yield empty")
	}

	if !SamePath(root, root) || !SamePath(root, strings.ToUpper(root)) {
		t.Fatal("SamePath should ignore case and clean")
	}
	if !SamePath(filepath.Join(root, "x", ".."), root) {
		t.Fatal("SamePath should clean paths")
	}
	if SamePath(root, nested) {
		t.Fatal("different paths must not match")
	}
}

func TestSubbGitIgnoreCacheOverflow(t *testing.T) {
	// More roots than the cache limit force a cache reset without breaking lookups.
	for range maxCachedGitIgnores + 2 {
		root := t.TempDir()
		ignore := LoadGitIgnore(root)
		if ignore == nil {
			t.Fatal("LoadGitIgnore must never return nil")
		}
	}
	ignore := &GitIgnore{}
	if ignore.Ignored("", false) || ignore.Ignored("x", true) {
		t.Fatal("empty ignore should not match")
	}
	var nilIgnore *GitIgnore
	if nilIgnore.Ignored("x", false) {
		t.Fatal("nil ignore should not match")
	}
}
