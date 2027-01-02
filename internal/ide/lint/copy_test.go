package lint

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, root, name, content string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func skipOutput(_, name string) bool { return name == "out" }

// privateTemp makes every temporary folder of the test visible in the returned directory.
func privateTemp(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, directory)
	}
	return directory
}

func assertEmpty(t *testing.T, directory string) {
	t.Helper()
	if entries, err := os.ReadDir(directory); err != nil || len(entries) != 0 {
		t.Fatalf("left behind: %v, %v", entries, err)
	}
}

func TestPreviewReturnsWhatTheFixChangedAndKeepsTheProject(t *testing.T) {
	temporary := privateTemp(t)
	root := filepath.Join(t.TempDir(), "my project")
	changed := write(t, root, "src/a b.txt", "one\r\n")
	same := write(t, root, "src/same.txt", "same\n")
	first := write(t, root, "first.txt", "1")
	write(t, root, ".git/config", "git")
	write(t, root, "out/big", "output")
	changes, err := Preview(t.Context(), root, skipOutput, func(_ context.Context, directory string) error {
		for _, name := range []string{".git", "out"} {
			if _, err := os.Stat(filepath.Join(directory, name)); err == nil {
				t.Errorf("%s was copied", name)
			}
		}
		write(t, directory, "out/new.txt", "made by the tool")
		write(t, directory, "sub/tool.lock", "made by the tool")
		write(t, directory, "src/a b.txt", "two\r\n")
		write(t, directory, "first.txt", "2")
		return nil
	}, "tool.lock")
	want := []FixedFile{{Path: first, Original: "1", Fixed: "2"}, {Path: changed, Original: "one\r\n", Fixed: "two\r\n"}}
	if err != nil || !slices.Equal(changes, want) {
		t.Fatalf("changes = %v, %v", changes, err)
	}
	if read(t, changed) != "one\r\n" || read(t, same) != "same\n" {
		t.Fatal("the project changed")
	}
	assertEmpty(t, temporary)
}

func TestPreviewRemovesTheCopyAfterAnErrorOrACancel(t *testing.T) {
	temporary := privateTemp(t)
	root := t.TempDir()
	write(t, root, "a.txt", "one")
	boom := errors.New("boom")
	if _, err := Preview(t.Context(), root, skipOutput, func(context.Context, string) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("error = %v", err)
	}
	assertEmpty(t, temporary)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Preview(ctx, root, skipOutput, func(context.Context, string) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
	assertEmpty(t, temporary)
}

func TestPreviewRefusesAnswersItCannotShow(t *testing.T) {
	for name, test := range map[string]struct {
		fix  func(t *testing.T, root, directory string) error
		want string
	}{
		"deleted file": {func(_ *testing.T, _, directory string) error { return os.Remove(filepath.Join(directory, "a.txt")) }, "delete a.txt"},
		"created file": {func(t *testing.T, _, directory string) error {
			write(t, directory, "new/b.txt", "new")
			return nil
		}, "create new/b.txt"},
		"binary result": {func(t *testing.T, _, directory string) error {
			write(t, directory, "a.txt", "\xff\xfe\x00")
			return nil
		}, "not text"},
		"project edited meanwhile": {func(t *testing.T, root, directory string) error {
			write(t, directory, "a.txt", "fixed")
			write(t, root, "a.txt", "typed by the user")
			return nil
		}, "changed"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "a.txt", "one")
			_, err := Preview(t.Context(), root, skipOutput, func(_ context.Context, directory string) error { return test.fix(t, root, directory) })
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestPreviewRemovesOnlyOldCopiesOfACrashedRun(t *testing.T) {
	temporary := privateTemp(t)
	old := time.Now().Add(-25 * time.Hour)
	for name, modified := range map[string]time.Time{copyPrefix + "old": old, copyPrefix + "running": time.Now(), "other": old} {
		path := write(t, temporary, name+"/a.txt", "a")
		if err := os.Chtimes(filepath.Dir(path), modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Preview(t.Context(), t.TempDir(), skipOutput, func(context.Context, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for name, kept := range map[string]bool{copyPrefix + "old": false, copyPrefix + "running": true, "other": true} {
		if _, err := os.Stat(filepath.Join(temporary, name)); (err == nil) != kept {
			t.Errorf("%s: kept = %v, want %v", name, err == nil, kept)
		}
	}
}

func TestCopyRefusesAProjectAboveTheLimit(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "12345")
	write(t, root, "b.txt", "12345")
	if _, err := copyTree(t.Context(), root, t.TempDir(), copyRules{skip: skipOutput, limit: 9}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("error = %v", err)
	}
	if _, err := copyTree(t.Context(), root, t.TempDir(), copyRules{skip: skipOutput, limit: 10}); err != nil {
		t.Fatal(err)
	}
}

func TestCopyKeepsLinksInsideAndNeverPointsBackToTheProject(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need a privilege on Windows")
	}
	outside := write(t, t.TempDir(), "secret.txt", "secret")
	root := t.TempDir()
	target := write(t, root, "src/real.txt", "one")
	for link, to := range map[string]string{"outside": outside, "outsideDir": filepath.Dir(outside), "absolute": target, "relative": "src/real.txt", "broken": "nowhere"} {
		if err := os.Symlink(to, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	copied := t.TempDir()
	if _, err := copyTree(t.Context(), root, copied, copyRules{skip: skipOutput, limit: 100}); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{"outside", "outsideDir", "broken"} {
		if _, err := os.Lstat(filepath.Join(copied, link)); err == nil {
			t.Errorf("%s was copied", link)
		}
	}
	write(t, copied, "absolute", "two")
	if read(t, filepath.Join(copied, "relative")) != "two" || read(t, target) != "one" {
		t.Fatal("a link in the copy reaches the project")
	}
}

func TestPreviewScopeCopiesAndComparesOnlyItsFiles(t *testing.T) {
	root := t.TempDir()
	source := write(t, root, "a.src", "old")
	write(t, root, "lock", "1")
	write(t, root, "private.txt", "secret")
	scope := Scope{
		Root: root, SkipDirectory: skipOutput, IgnoreCreated: true,
		SkipFile: func(path string) bool { return filepath.Base(path) == "private.txt" },
		Fixes:    func(path string) bool { return filepath.Ext(path) == ".src" },
	}
	changes, err := PreviewScope(t.Context(), scope, func(_ context.Context, directory string) error {
		if _, err := os.Stat(filepath.Join(directory, "private.txt")); err == nil {
			t.Error("a skipped file was copied")
		}
		write(t, directory, "a.src", "new")
		write(t, directory, "lock", "2")
		write(t, directory, "generated", "by the build")
		return nil
	})
	if err != nil || !slices.Equal(changes, []FixedFile{{Path: source, Original: "old", Fixed: "new"}}) {
		t.Fatalf("changes = %v, %v", changes, err)
	}
}
