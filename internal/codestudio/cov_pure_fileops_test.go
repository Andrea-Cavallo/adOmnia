package codestudio

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
)

// covPureReadText reads a project file written by writeProjectFiles.
func covPureReadText(t *testing.T, root, rel string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// covPureGoProject is a project with one Go module rooted at root.
func covPureGoProject(root, modulePath string) Project {
	return Project{
		RealPath: root, RootPath: root,
		Units: []project.Unit{{
			Language: golang.ID, Kind: golang.UnitModule, Root: root,
			Name: modulePath, Manifest: filepath.Join(root, "go.mod"),
		}},
	}
}

func TestCovPureResolveExistingEntryRejectsInvalidPaths(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{"pkg/a.go": "package pkg\n"})
	proj := Project{RealPath: root, RootPath: root}
	cases := []string{
		"", " ", ".", "..", "../outside", "..\\outside",
		filepath.Join(root, "pkg", "a.go"), // absolute
		string(filepath.Separator) + "rooted",
		"pkg/\x00a.go",
	}
	for _, bad := range cases {
		if _, _, err := resolveExistingEntry(proj, bad); err == nil {
			t.Errorf("resolveExistingEntry(%q) accepted an invalid path", bad)
		}
	}
	if _, _, err := resolveExistingEntry(proj, "pkg/missing.go"); err == nil || !strings.Contains(err.Error(), "no longer exists") {
		t.Errorf("missing entry: %v", err)
	}
	path, info, err := resolveExistingEntry(proj, "pkg/a.go")
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(root, "pkg", "a.go") || info.IsDir() || info.Name() != "a.go" {
		t.Errorf("resolved %q %v", path, info)
	}
	// Whitespace and duplicate separators are normalized.
	if normalized, _, err := resolveExistingEntry(proj, "  pkg//a.go  "); err != nil || normalized != path {
		t.Errorf("normalized path = %q, %v", normalized, err)
	}
}

func TestCovPureResolveExistingEntrySymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeProjectFiles(t, outside, map[string]string{"secret.txt": "top secret\n"})
	writeProjectFiles(t, root, map[string]string{"real/file.txt": "data\n"})
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	proj := Project{RealPath: root, RootPath: root}
	// The link itself is a valid entry: Lstat sees the link, not its target.
	if _, info, err := resolveExistingEntry(proj, "link"); err != nil || info.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("link entry = %v %v", info, err)
	}
	// A path through the link escapes the project and is refused.
	if _, _, err := resolveExistingEntry(proj, "link/secret.txt"); err == nil {
		t.Error("a parent symlink escaping the project must be refused")
	}
	// A symlink that stays inside the project still resolves.
	if err := os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "inner")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveExistingEntry(proj, "inner/file.txt"); err != nil {
		t.Errorf("internal symlink should resolve: %v", err)
	}
}

func TestCovPureSameOrChildPath(t *testing.T) {
	cases := []struct {
		candidate, parent string
		want              bool
	}{
		{"/a/b", "/a/b", true},
		{"/a/b/c", "/a/b", true},
		{"/a/b/c/d", "/a/b", true},
		{"/a/b", "/a/b/c", false},
		{"/a/bc", "/a/b", false},
		{"/a/c", "/a/b", false},
		{"/a/b/../c", "/a/b", false}, // cleaned to /a/c before comparing
		{"rel", "/a/b", false},       // Rel fails on mixed absolute/relative
		{"/a/b", "rel", false},
	}
	for _, tc := range cases {
		if got := sameOrChildPath(tc.candidate, tc.parent); got != tc.want {
			t.Errorf("sameOrChildPath(%q, %q) = %v, want %v", tc.candidate, tc.parent, got, tc.want)
		}
	}
	if runtime.GOOS == "windows" && sameOrChildPath("D:\\x", "C:\\x") {
		t.Error("different volumes must not match")
	}
}

func TestCovPureModuleImportPath(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "nested")
	proj := Project{
		RealPath: root, RootPath: root,
		Units: []project.Unit{
			{Language: golang.ID, Kind: golang.UnitModule, Root: root, Name: "example.com/app", Manifest: filepath.Join(root, "go.mod")},
			{Language: golang.ID, Kind: golang.UnitModule, Root: nested, Name: "example.com/nested", Manifest: filepath.Join(nested, "go.mod")},
			{Language: golang.ID, Kind: golang.UnitModule, Root: filepath.Join(root, "nameless"), Name: ""},
			// A non-Go unit must be ignored even when it sits deeper.
			{Language: "python", Kind: golang.UnitModule, Root: filepath.Join(nested, "deep"), Name: "python.deep"},
		},
	}
	cases := []struct {
		dir  string
		want string
		ok   bool
	}{
		{"", "example.com/app", true}, // the module root itself
		{"/", "example.com/app", true},
		{"internal/old", "example.com/app/internal/old", true},
		{"/internal/old/", "example.com/app/internal/old", true},
		{"nested", "example.com/nested", true}, // the deepest module wins
		{"nested/sub", "example.com/nested/sub", true},
		{"nested/deep", "example.com/nested/deep", true}, // python unit ignored
		{"nameless", "example.com/app/nameless", true},   // empty module path skipped, outer module owns it
	}
	for _, tc := range cases {
		got, ok := moduleImportPath(proj, tc.dir)
		if got != tc.want || ok != tc.ok {
			t.Errorf("moduleImportPath(%q) = %q, %v; want %q, %v", tc.dir, got, ok, tc.want, tc.ok)
		}
	}
	// A project without Go modules has no import paths.
	bare := Project{RealPath: root, RootPath: root}
	if got, ok := moduleImportPath(bare, "internal/old"); ok || got != "" {
		t.Errorf("module-less project = %q, %v", got, ok)
	}
}

func TestCovPurePlanMovedPackageImports(t *testing.T) {
	root := t.TempDir()
	mainGo := "package main\n\nimport (\n\toldalias \"example.com/app/internal/old\"\n\t\"example.com/app/internal/old/sub\"\n\t\"example.com/app/other\"\n)\n\nconst untouched = \"example.com/app/internal/old\"\n// example.com/app/internal/old in a comment\n"
	writeProjectFiles(t, root, map[string]string{
		"go.mod":                "module example.com/app\n",
		"internal/old/value.go": "package old\n",
		"internal/old/sub/v.go": "package sub\n",
		"cmd/app/main.go":       mainGo,
		"cmd/app/broken.go":     "package main\n\nimport \"example.com/app/internal/old\n\nfunc broken() {}\n", // unterminated import: unparseable
		"notes.txt":             "example.com/app/internal/old\n",
		"vendor/v/v.go":         "package v\n\nimport \"example.com/app/internal/old\"\n",
		"node_modules/n/n.go":   "package n\n\nimport \"example.com/app/internal/old\"\n",
		".git/g/g.go":           "package g\n\nimport \"example.com/app/internal/old\"\n",
	})
	proj := covPureGoProject(root, "example.com/app")

	// Not a directory: nothing to plan.
	if rewrites, err := planMovedPackageImports(proj, "internal/old/value.go", "moved.go", false); err != nil || rewrites != nil {
		t.Errorf("file move planned rewrites: %v, %v", rewrites, err)
	}
	// Same import path before and after: nothing to rewrite.
	if rewrites, err := planMovedPackageImports(proj, "internal/old", "internal/old", true); err != nil || rewrites != nil {
		t.Errorf("same-path move planned rewrites: %v, %v", rewrites, err)
	}
	// A project without Go modules has no import paths to rewrite.
	bare := Project{RealPath: root, RootPath: root}
	if rewrites, err := planMovedPackageImports(bare, "internal/old", "pkg/new", true); err != nil || rewrites != nil {
		t.Errorf("module-less project planned rewrites: %v, %v", rewrites, err)
	}

	rewrites, err := planMovedPackageImports(proj, "internal/old", "pkg/new", true)
	if err != nil {
		t.Fatal(err)
	}
	// Only cmd/app/main.go matches: broken.go does not parse, notes.txt is not Go,
	// vendor/node_modules/.git are skipped.
	if len(rewrites) != 1 {
		t.Fatalf("expected 1 rewrite, got %d: %+v", len(rewrites), rewrites)
	}
	rewrite := rewrites[0]
	if rewrite.path != filepath.Join(root, "cmd", "app", "main.go") {
		t.Errorf("rewrite path = %q", rewrite.path)
	}
	if string(rewrite.original) != mainGo {
		t.Error("original content not preserved")
	}
	// The mode is the one of the source file on disk (Windows reports 0666).
	info, err := os.Stat(filepath.Join(root, "cmd", "app", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if rewrite.mode.Perm() != info.Mode().Perm() {
		t.Errorf("mode = %v, want the source file mode %v", rewrite.mode, info.Mode())
	}
	updated := string(rewrite.updated)
	for _, want := range []string{
		`oldalias "example.com/app/pkg/new"`,               // alias preserved, path rewritten
		`"example.com/app/pkg/new/sub"`,                    // sub-package prefix rewritten
		`"example.com/app/other"`,                          // unrelated import untouched
		`const untouched = "example.com/app/internal/old"`, // string literal untouched
		"// example.com/app/internal/old in a comment",     // comment untouched
	} {
		if !strings.Contains(updated, want) {
			t.Errorf("missing %q in:\n%s", want, updated)
		}
	}
	// Planning is pure: the disk still has the old import.
	if content := covPureReadText(t, root, "cmd/app/main.go"); content != mainGo {
		t.Error("plan modified the disk")
	}

	// A symlinked .go file is never rewritten.
	outside := t.TempDir()
	writeProjectFiles(t, outside, map[string]string{"link.go": "package main\n\nimport \"example.com/app/internal/old\"\n"})
	if err := os.Symlink(filepath.Join(outside, "link.go"), filepath.Join(root, "cmd", "app", "link.go")); err == nil {
		again, err := planMovedPackageImports(proj, "internal/old", "pkg/new", true)
		if err != nil {
			t.Fatal(err)
		}
		if len(again) != 1 {
			t.Errorf("symlinked file was planned: %d rewrites", len(again))
		}
	} else {
		t.Logf("symlink unavailable, skipping symlink case: %v", err)
	}
}

func TestCovPureCreateDirectory(t *testing.T) {
	root := t.TempDir()
	proj := Project{RealPath: root, RootPath: root}
	manager := &DocumentManager{}
	if err := manager.CreateDirectory(proj, "a/b/c"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(root, "a", "b", "c")); err != nil || !info.IsDir() {
		t.Fatalf("nested directory not created: %v", err)
	}
	// An existing path is refused: creation never reuses what is already there.
	if err := manager.CreateDirectory(proj, "a/b/c"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("existing directory: %v", err)
	}
	for _, bad := range []string{"", ".", "..", "../outside", filepath.Join(root, "abs")} {
		if err := manager.CreateDirectory(proj, bad); err == nil {
			t.Errorf("CreateDirectory(%q) accepted", bad)
		}
	}
	// A regular file in the way makes MkdirAll fail.
	writeProjectFiles(t, root, map[string]string{"blocker": "x\n"})
	if err := manager.CreateDirectory(proj, "blocker/sub"); err == nil || !strings.Contains(err.Error(), "could not create the folder") {
		t.Errorf("expected an MkdirAll failure, got %v", err)
	}
	// A project root that is a regular file cannot be opened as an os.Root.
	writeProjectFiles(t, root, map[string]string{"afile": "x\n"})
	fileProj := Project{RealPath: filepath.Join(root, "afile"), RootPath: root}
	if err := manager.CreateDirectory(fileProj, "sub"); err == nil || !strings.Contains(err.Error(), "could not open the project folder") {
		t.Errorf("expected an openProjectFS failure, got %v", err)
	}
}

func TestCovPureMovePath(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{
		"go.mod":    "module example.com/app\n",
		"plain.txt": "hello\n",
		"blocker":   "x\n",
	})
	proj := covPureGoProject(root, "example.com/app")
	manager := &DocumentManager{}
	// A file moved into a directory that does not exist yet.
	if err := manager.MovePath(proj, "plain.txt", "deep/deeper/plain.txt"); err != nil {
		t.Fatal(err)
	}
	if content := covPureReadText(t, root, "deep/deeper/plain.txt"); content != "hello\n" {
		t.Errorf("moved content = %q", content)
	}
	if _, err := os.Lstat(filepath.Join(root, "plain.txt")); err == nil {
		t.Error("source still exists")
	}
	// Existing target refused.
	if err := manager.MovePath(proj, "deep/deeper/plain.txt", "go.mod"); err == nil {
		t.Error("existing target accepted")
	}
	// Missing source refused.
	if err := manager.MovePath(proj, "missing.txt", "x.txt"); err == nil {
		t.Error("missing source accepted")
	}
	// Escaping target refused.
	if err := manager.MovePath(proj, "go.mod", "../outside"); err == nil {
		t.Error("escaping target accepted")
	}
	// A file blocking the destination folder fails before the rename.
	if err := manager.MovePath(proj, "go.mod", "blocker/sub/go.mod"); err == nil || !strings.Contains(err.Error(), "could not create the destination folder") {
		t.Errorf("expected a destination folder failure, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "go.mod")); err != nil {
		t.Error("failed move touched the source")
	}
}

func TestCovPureMovePathRewritesImportsInsideMovedDir(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{
		"go.mod":                "module example.com/app\n",
		"internal/old/value.go": "package old\n",
		// A file inside the moved folder that imports the moved package itself:
		// its rewrite must be applied at the new location.
		"internal/old/self.go": "package old\n\nimport _ \"example.com/app/internal/old\"\n",
		"cmd/app/main.go":      "package main\n\nimport _ \"example.com/app/internal/old\"\n",
	})
	proj := covPureGoProject(root, "example.com/app")
	manager := &DocumentManager{}
	if err := manager.MovePath(proj, "internal/old", "pkg/newplace"); err != nil {
		t.Fatal(err)
	}
	// The file moved with its folder and its import was rewritten at the new path.
	if content := covPureReadText(t, root, "pkg/newplace/self.go"); !strings.Contains(content, `"example.com/app/pkg/newplace"`) {
		t.Errorf("self.go import not rewritten at the new location: %q", content)
	}
	if content := covPureReadText(t, root, "pkg/newplace/value.go"); content != "package old\n" {
		t.Errorf("value.go = %q", content)
	}
	// A file outside the moved folder is rewritten in place.
	if content := covPureReadText(t, root, "cmd/app/main.go"); !strings.Contains(content, `"example.com/app/pkg/newplace"`) {
		t.Errorf("main.go import not rewritten: %q", content)
	}
	if _, err := os.Lstat(filepath.Join(root, "internal", "old")); err == nil {
		t.Error("source folder still exists")
	}
}

func TestCovPureMovePathRollsBackWhenRewriteFails(t *testing.T) {
	root := t.TempDir()
	mainA := "package main\n\nimport _ \"example.com/app/internal/old\"\n"
	mainB := "package main\n\nimport _ \"example.com/app/internal/old\"\n"
	writeProjectFiles(t, root, map[string]string{
		"go.mod":                "module example.com/app\n",
		"internal/old/value.go": "package old\n",
		"cmd/app/a.go":          mainA,
		"cmd/app/b.go":          mainB,
	})
	// Read-only files must actually refuse writes here (they do not when running as root).
	probe := filepath.Join(root, "probe.txt")
	if err := os.WriteFile(probe, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(probe, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(probe, 0o644) })
	if err := os.WriteFile(probe, []byte("y"), 0o644); err == nil {
		t.Skip("read-only files are still writable in this environment")
	}

	readOnly := filepath.Join(root, "cmd", "app", "b.go")
	if err := os.Chmod(readOnly, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(readOnly, 0o644) })

	proj := covPureGoProject(root, "example.com/app")
	manager := &DocumentManager{}
	// a.go is rewritten first (lexical walk order), then b.go refuses the write:
	// the move is cancelled, a.go is restored and the rename is rolled back.
	err := manager.MovePath(proj, "internal/old", "pkg/newplace")
	if err == nil || !strings.Contains(err.Error(), "move cancelled") {
		t.Fatalf("expected a cancelled move, got %v", err)
	}
	if content := covPureReadText(t, root, "internal/old/value.go"); content != "package old\n" {
		t.Errorf("source not restored: %q", content)
	}
	if _, err := os.Lstat(filepath.Join(root, "pkg", "newplace")); err == nil {
		t.Error("target still exists after rollback")
	}
	if content := covPureReadText(t, root, "cmd/app/a.go"); content != mainA {
		t.Errorf("first rewrite not restored: %q", content)
	}
	if content := covPureReadText(t, root, "cmd/app/b.go"); content != mainB {
		t.Errorf("read-only file changed: %q", content)
	}
}

func TestCovPureDuplicatePath(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{
		"docs/a.txt":     "alpha\n",
		"docs/sub/b.txt": "beta\n",
		"single.txt":     "one\n",
		"blocker":        "x\n",
	})
	proj := Project{RealPath: root, RootPath: root}
	manager := &DocumentManager{}
	// Single file.
	if err := manager.DuplicatePath(proj, "single.txt", "single-copy.txt"); err != nil {
		t.Fatal(err)
	}
	if content := covPureReadText(t, root, "single-copy.txt"); content != "one\n" {
		t.Errorf("copy content = %q", content)
	}
	if content := covPureReadText(t, root, "single.txt"); content != "one\n" {
		t.Error("source modified")
	}
	// Directory tree.
	if err := manager.DuplicatePath(proj, "docs", "docs-copy"); err != nil {
		t.Fatal(err)
	}
	if content := covPureReadText(t, root, "docs-copy/a.txt"); content != "alpha\n" {
		t.Errorf("copied file = %q", content)
	}
	if content := covPureReadText(t, root, "docs-copy/sub/b.txt"); content != "beta\n" {
		t.Errorf("copied nested file = %q", content)
	}
	// Errors.
	if err := manager.DuplicatePath(proj, "docs", "docs-copy"); err == nil {
		t.Error("existing target accepted")
	}
	if err := manager.DuplicatePath(proj, "docs", "docs/inner"); err == nil || !strings.Contains(err.Error(), "into itself") {
		t.Errorf("folder into itself: %v", err)
	}
	if err := manager.DuplicatePath(proj, "missing.txt", "x.txt"); err == nil {
		t.Error("missing source accepted")
	}
	if err := manager.DuplicatePath(proj, "single.txt", ""); err == nil {
		t.Error("invalid target accepted")
	}
	// A file blocking the destination makes the walk fail and the partial copy is cleaned up.
	if err := manager.DuplicatePath(proj, "docs", "blocker/copy"); err == nil || !strings.Contains(err.Error(), "duplication failed") {
		t.Errorf("expected a duplication failure, got %v", err)
	}
	if content := covPureReadText(t, root, "docs/a.txt"); content != "alpha\n" {
		t.Error("source modified by the failed duplication")
	}
	// Symlink sources are refused.
	if err := os.Symlink(filepath.Join(root, "single.txt"), filepath.Join(root, "alink")); err == nil {
		if err := manager.DuplicatePath(proj, "alink", "alink-copy"); err == nil || !strings.Contains(err.Error(), "symbolic links") {
			t.Errorf("symlink source: %v", err)
		}
	} else {
		t.Logf("symlink unavailable, skipping symlink case: %v", err)
	}
}

func TestCovPureCopyFileExclusive(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{"a.txt": "alpha\n", "taken.txt": "taken\n"})
	pfs, err := openProjectFS(Project{RealPath: root, RootPath: root})
	if err != nil {
		t.Fatal(err)
	}
	defer pfs.Close()
	// A fresh destination in a new folder copies the content.
	if err := copyFileExclusive(pfs, "a.txt", "dir/b.txt"); err != nil {
		t.Fatal(err)
	}
	if content := covPureReadText(t, root, "dir/b.txt"); content != "alpha\n" {
		t.Errorf("copied content = %q", content)
	}
	// An existing destination is refused (O_EXCL).
	if err := copyFileExclusive(pfs, "a.txt", "taken.txt"); err == nil {
		t.Error("existing destination accepted")
	}
	if content := covPureReadText(t, root, "taken.txt"); content != "taken\n" {
		t.Error("existing destination overwritten")
	}
	// A missing source fails before creating anything.
	if err := copyFileExclusive(pfs, "missing.txt", "c.txt"); err == nil {
		t.Error("missing source accepted")
	}
	if _, err := os.Lstat(filepath.Join(root, "c.txt")); err == nil {
		t.Error("failed copy left a file behind")
	}
	// A regular file blocking the destination folder fails the MkdirAll.
	writeProjectFiles(t, root, map[string]string{"blocker": "x\n"})
	if err := copyFileExclusive(pfs, "a.txt", "blocker/c.txt"); err == nil {
		t.Error("blocked destination folder accepted")
	}
	// A project root that cannot be opened fails early.
	if _, err := openProjectFS(Project{RealPath: filepath.Join(root, "missing"), RootPath: root}); err == nil {
		t.Error("missing project root accepted")
	}
}

func TestCovPureDeletePathKeepCallback(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{
		"sub/a.txt":   "alpha\n",
		"sub/bin.dat": "binary\x00data", // NUL byte: not a UTF-8 text document
	})
	proj := Project{RealPath: root, RootPath: root}
	manager := &DocumentManager{}
	var kept []string
	contents := map[string]string{}
	if err := manager.DeletePath(proj, "sub", func(rel, content string) {
		kept = append(kept, rel)
		contents[rel] = content
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, "sub")); err == nil {
		t.Error("directory still exists")
	}
	// Only the text file reaches the callback, with its slash-relative path and content.
	if len(kept) != 1 || kept[0] != "sub/a.txt" || contents["sub/a.txt"] != "alpha\n" {
		t.Errorf("kept = %v %v", kept, contents)
	}
	// A nil callback deletes without keeping anything.
	writeProjectFiles(t, root, map[string]string{"solo.txt": "x\n"})
	if err := manager.DeletePath(proj, "solo.txt", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, "solo.txt")); err == nil {
		t.Error("file still exists")
	}
	// A missing path is an error.
	if err := manager.DeletePath(proj, "solo.txt", nil); err == nil {
		t.Error("missing path accepted")
	}
}

func TestCovPureDeletePathKeepCap(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{}
	for i := 0; i < maxDeleteHistoryFiles+50; i++ {
		files[fmt.Sprintf("bulk/f%03d.txt", i)] = "content\n"
	}
	writeProjectFiles(t, root, files)
	proj := Project{RealPath: root, RootPath: root}
	manager := &DocumentManager{}
	kept := 0
	if err := manager.DeletePath(proj, "bulk", func(_, _ string) { kept++ }); err != nil {
		t.Fatal(err)
	}
	if kept != maxDeleteHistoryFiles {
		t.Errorf("keep called %d times, want the cap %d", kept, maxDeleteHistoryFiles)
	}
	if _, err := os.Lstat(filepath.Join(root, "bulk")); err == nil {
		t.Error("directory still exists")
	}
}

func TestCovPureDeletePathSymlinkKeepsTarget(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeProjectFiles(t, outside, map[string]string{"secret.txt": "top secret\n"})
	writeProjectFiles(t, root, map[string]string{"real.txt": "data\n"})
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	proj := Project{RealPath: root, RootPath: root}
	manager := &DocumentManager{}
	kept := 0
	if err := manager.DeletePath(proj, "link", func(_, _ string) { kept++ }); err != nil {
		t.Fatal(err)
	}
	if kept != 0 {
		t.Errorf("symlink target must not be read into history: %d calls", kept)
	}
	if _, err := os.Lstat(filepath.Join(root, "link")); err == nil {
		t.Error("link still exists")
	}
	if _, err := os.Stat(filepath.Join(outside, "secret.txt")); err != nil {
		t.Error("symlink target was touched")
	}
}
