package golang

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const moveFileSource = `// Copyright header kept with the file.

//go:build !never

package a

import (
	"fmt"
	"strings"
)

// Greeting is moved with the whole file.
const Greeting = "hi"

var Count, Total = 1, 2

type Box struct{ Value string }

func (b Box) Show() string { return fmt.Sprint(strings.ToUpper(b.Value)) }

func Make() Box { return Box{Value: Greeting} }
`

func TestMoveGoFileMovesDeclarationsAndRewritesUsers(t *testing.T) {
	dir, goBinary, environment := moveTestModule(t, map[string]string{
		"a/box.go":  moveFileSource,
		"a/keep.go": "package a\n\n// Shared stays in a.\nconst Shared = 1\n\nfunc Keep() string { return Make().Value }\n",
		"c/c.go":    "package c\n\nimport \"example.com/m/a\"\n\nfunc Use() string { return a.Make().Value + a.Greeting }\n",
	})
	source := filepath.Join(dir, "a", "box.go")
	destination := filepath.Join(dir, "box", "moved.go")
	err := MoveGoFile(MoveFileRequest{ModuleDir: dir, SourcePath: source, DestinationPath: destination, GoBinary: goBinary, Environment: environment})
	if err != nil {
		t.Fatalf("MoveGoFile: %v", err)
	}
	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Fatalf("source file must be removed, stat err = %v", err)
	}
	moved := readText(t, destination)
	for _, want := range []string{"// Copyright header kept", "//go:build !never", "package box", "func Make() Box", "\"strings\"", "var Count, Total = 1, 2"} {
		if !strings.Contains(moved, want) {
			t.Fatalf("moved file misses %q:\n%s", want, moved)
		}
	}
	keep := readText(t, filepath.Join(dir, "a", "keep.go"))
	if !strings.Contains(keep, "box.Make().Value") || !strings.Contains(keep, "\"example.com/m/box\"") {
		t.Fatalf("source package user not rewritten:\n%s", keep)
	}
	user := readText(t, filepath.Join(dir, "c", "c.go"))
	if !strings.Contains(user, "box.Make().Value + box.Greeting") || strings.Contains(user, "example.com/m/a\"") {
		t.Fatalf("external user not rewritten:\n%s", user)
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPlanMoveFileRejectsInvalidMoves(t *testing.T) {
	dir, _, environment := moveTestModule(t, map[string]string{
		"a/a.go":        "package a\n\nfunc Helper() int { return 1 }\n",
		"a/empty.go":    "package a\n\nimport _ \"fmt\"\n",
		"b/b.go":        "package b\n\nfunc Helper() int { return 2 }\n",
		"cmd/main.go":   "package main\n\nfunc main() {}\n",
		"nested/go.mod": "module example.com/nested\n\ngo 1.22\n",
		"other/x.go":    "package other\n",
	})
	a := func(name string) string { return filepath.Join(dir, "a", name) }
	cases := []struct {
		name, source, destination, want string
	}{
		{"unknown file", filepath.Join(dir, "missing.go"), filepath.Join(dir, "b", "x.go"), "not part of a Go package"},
		{"same package", a("a.go"), a("z.go"), "source package"},
		{"outside module", a("a.go"), filepath.Join(filepath.Dir(dir), "x", "x.go"), "same Go module"},
		{"nested module", a("a.go"), filepath.Join(dir, "nested", "x.go"), "same Go module"},
		{"destination exists", a("a.go"), filepath.Join(dir, "other", "x.go"), "already exists"},
		{"into main", a("a.go"), filepath.Join(dir, "cmd", "x.go"), "package main"},
		{"out of main", filepath.Join(dir, "cmd", "main.go"), filepath.Join(dir, "c", "x.go"), "package main"},
		{"name clash", a("a.go"), filepath.Join(dir, "b", "x.go"), "already exists in"},
		{"nothing to move", a("empty.go"), filepath.Join(dir, "c", "x.go"), "no declarations"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := planMoveFile(context.Background(), environment, dir, test.source, test.destination)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("err = %v, want %q", err, test.want)
			}
		})
	}
}

func TestPlanMoveFileIntoRootPackageAndInvalidFolder(t *testing.T) {
	dir, _, environment := moveTestModule(t, map[string]string{
		"a/a.go":   "package a\n\nfunc Helper() int { return 1 }\n",
		"bad/x.go": "not go at all",
	})
	if _, err := planMoveFile(context.Background(), environment, dir, filepath.Join(dir, "a", "a.go"), filepath.Join(dir, "bad", "y.go")); err == nil {
		t.Fatal("a module that does not compile must be rejected")
	}

	dir, _, environment = moveTestModule(t, map[string]string{"a/a.go": "package a\n\nfunc Helper() int { return 1 }\n"})
	plan, err := planMoveFile(context.Background(), environment, dir, filepath.Join(dir, "a", "a.go"), filepath.Join(dir, "a.go"))
	if err != nil {
		t.Fatalf("move into the module root: %v", err)
	}
	if plan.target != "example.com/m" || plan.symbol != "a.go" {
		t.Fatalf("plan = %+v", plan)
	}
	found := false
	for _, file := range plan.files {
		if file.created && strings.Contains(file.content, "func Helper") {
			found = true
		}
	}
	if !found {
		t.Fatalf("root destination not created: %+v", plan.files)
	}
}

func TestApplyMoveFilePlanRollsBackOnFailure(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "a", "a.go")
	user := filepath.Join(dir, "c", "c.go")
	clash := filepath.Join(dir, "b", "b.go")
	for path, content := range map[string]string{source: "source", user: "user original", clash: "already there"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plan := movePlan{files: []movedFile{
		{path: source, original: "source", content: "source edited"},
		{path: user, original: "user original", content: "user edited"},
		{path: clash, content: "new", created: true},
	}}
	if err := applyMoveFilePlan(plan, source); err == nil {
		t.Fatal("creating an existing file must fail")
	}
	if got := readText(t, user); got != "user original" {
		t.Fatalf("written file not rolled back: %q", got)
	}
	if got := readText(t, source); got != "source" {
		t.Fatalf("source not restored: %q", got)
	}
	if got := readText(t, clash); got != "already there" {
		t.Fatalf("existing file touched: %q", got)
	}

	created := filepath.Join(dir, "d", "new.go")
	ok := movePlan{files: []movedFile{
		{path: source, original: "source"},
		{path: user, original: "user original", content: "user edited"},
		{path: created, content: "created", created: true},
	}}
	if err := applyMoveFilePlan(ok, source); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if readText(t, user) != "user edited" || readText(t, created) != "created" {
		t.Fatal("plan not applied")
	}
	if _, err := os.Stat(source); !os.IsNotExist(err) {
		t.Fatal("source must be removed")
	}

	// Removing a source that no longer exists rolls back the created file and restores the source.
	again := movePlan{files: []movedFile{
		{path: source, original: "restored source"},
		{path: filepath.Join(dir, "e", "other.go"), content: "x", created: true},
	}}
	if err := applyMoveFilePlan(again, source); err == nil || !strings.Contains(err.Error(), "could not remove") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "e", "other.go")); !os.IsNotExist(err) {
		t.Fatal("created file must be rolled back")
	}
	if readText(t, source) != "restored source" {
		t.Fatal("source must be restored from the plan")
	}
}

// linkDir creates a directory link at link pointing at target: a symlink where the platform
// allows it, a junction on Windows (which needs no elevation).
func linkDir(link, target string) error {
	if err := os.Symlink(target, link); err == nil {
		return nil
	} else if junctionErr := exec.Command("cmd", "/c", "mklink", "/J", link, target).Run(); junctionErr == nil {
		return nil
	} else {
		return err
	}
}

func TestApplyMoveFilePlanRefusesLinks(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	source := filepath.Join(dir, "a.go")
	target := filepath.Join(outside, "user.go")
	for path, content := range map[string]string{source: "source", target: "original"} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("symlink", func(t *testing.T) {
		link := filepath.Join(dir, "link.go")
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("file symlinks not available: %v", err)
		}
		plan := movePlan{files: []movedFile{
			{path: source, original: "source"},
			{path: link, original: "original", content: "overwritten"},
		}}
		if err := applyMoveFilePlan(plan, source); err == nil {
			t.Fatal("writing through a symlink must be refused")
		}
		if got := readText(t, target); got != "original" {
			t.Fatalf("the symlink target was overwritten: %q", got)
		}
	})

	t.Run("junction parent", func(t *testing.T) {
		linked := filepath.Join(dir, "linked")
		if err := linkDir(linked, outside); err != nil {
			t.Skipf("directory links not available: %v", err)
		}
		plan := movePlan{files: []movedFile{
			{path: source, original: "source"},
			{path: filepath.Join(linked, "user.go"), original: "original", content: "overwritten"},
		}}
		if err := applyMoveFilePlan(plan, source); err == nil {
			t.Fatal("writing through a linked parent directory must be refused")
		}
		if got := readText(t, target); got != "original" {
			t.Fatalf("the file behind the linked directory was overwritten: %q", got)
		}
	})
}
