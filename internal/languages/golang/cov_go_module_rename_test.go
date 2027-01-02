package golang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func covGoModuleFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		covGoWriteLayoutFile(t, root, name, content)
	}
	return root
}

func TestCovGoModuleRewritePathBoundariesAndProtectedModules(t *testing.T) {
	plan := moduleRenamePlan{
		old:       "example.com/old",
		next:      "example.com/new",
		protected: map[string]bool{"example.com/old/nested": true},
	}
	tests := []struct {
		path string
		want string
	}{
		{"example.com/old", "example.com/new"},
		{"example.com/old/pkg", "example.com/new/pkg"},
		{"example.com/old-extra", "example.com/old-extra"},
		{"example.com/other", "example.com/other"},
		{"example.com/old/nested", "example.com/old/nested"},
		{"example.com/old/nested/pkg", "example.com/old/nested/pkg"},
		{"example.com/new", "example.com/new"},
	}
	for _, test := range tests {
		if got := plan.rewrite(test.path); got != test.want {
			t.Errorf("rewrite(%q) = %q, want %q", test.path, got, test.want)
		}
	}
}

func TestCovGoRenameModuleRewritesToolDirectivesAndPreservesCRLF(t *testing.T) {
	const old = "example.com/old"
	const next = "example.com/new"
	const manifest = "module \"" + old + "\" // keep\r\n\r\ngo 1.24.0\r\n\r\ntool " + old + "/cmd/tool\r\ntool example.com/other/tool\r\n"
	root := covGoModuleFixture(t, map[string]string{"go.mod": manifest})
	preview, err := RenameModule(root, root, old, next, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Files) != 1 || preview.Files[0] != "go.mod" || preview.Imports != 0 || preview.Digest == "" {
		t.Fatalf("preview = %+v", preview)
	}
	if got := moduleContent(t, root, "go.mod"); got != manifest {
		t.Fatal("preview changed the manifest")
	}
	if _, err := RenameModule(root, root, old, next, preview.Digest); err != nil {
		t.Fatal(err)
	}
	want := "module " + next + " // keep\r\n\r\ngo 1.24.0\r\n\r\ntool " + next + "/cmd/tool\r\ntool example.com/other/tool\r\n"
	if got := moduleContent(t, root, "go.mod"); got != want {
		t.Fatalf("manifest = %q, want %q", got, want)
	}
}

func TestCovGoRenameModuleLeavesNonImportOccurrencesUntouched(t *testing.T) {
	const old = "example.com/old"
	const next = "example.com/new"
	const notes = "package notes\n\n// " + old + " in a comment\nconst Text = \"" + old + "/pkg\"\nconst Windows = `C:\\tmp`\n"
	root := covGoModuleFixture(t, map[string]string{
		"go.mod":   "module " + old + "\n",
		"notes.go": notes,
	})
	preview, err := RenameModule(root, root, old, next, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Files) != 1 || preview.Files[0] != "go.mod" || preview.Imports != 0 {
		t.Fatalf("preview = %+v", preview)
	}
	if _, err := RenameModule(root, root, old, next, preview.Digest); err != nil {
		t.Fatal(err)
	}
	if got := moduleContent(t, root, "notes.go"); got != notes {
		t.Fatalf("non-import occurrences changed:\n%s", got)
	}
}

func TestCovGoRenameModuleProtectsRequiredNestedModules(t *testing.T) {
	const old = "example.com/old"
	const next = "example.com/new"
	const clientManifest = "module example.com/client\n\nrequire " + old + "/nested v1.0.0\n"
	const source = "package client\n\nimport (\n\t_ \"" + old + "/nested/pkg\"\n\t_ \"" + old + "/pkg\"\n)\n"
	root := covGoModuleFixture(t, map[string]string{
		"go.mod":           "module " + old + "\n",
		"client/go.mod":    clientManifest,
		"client/client.go": source,
	})
	preview, err := RenameModule(root, root, old, next, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Files) != 2 || preview.Imports != 1 {
		t.Fatalf("preview = %+v", preview)
	}
	if _, err := RenameModule(root, root, old, next, preview.Digest); err != nil {
		t.Fatal(err)
	}
	if got := moduleContent(t, root, "client/go.mod"); got != clientManifest {
		t.Fatalf("protected requirement changed:\n%s", got)
	}
	want := "package client\n\nimport (\n\t_ \"" + old + "/nested/pkg\"\n\t_ \"" + next + "/pkg\"\n)\n"
	if got := moduleContent(t, root, "client/client.go"); got != want {
		t.Fatalf("protected import changed:\n%s", got)
	}
}

func TestCovGoRenameModuleRejectsInvalidManifestsAndSources(t *testing.T) {
	const old = "example.com/old"
	const next = "example.com/new"
	tests := []struct {
		name      string
		files     map[string]string
		wantError string
	}{
		{
			"selected manifest missing",
			map[string]string{"nested/go.mod": "module example.com/other\n"},
			"selected go.mod is missing or excluded",
		},
		{
			"malformed manifest",
			map[string]string{"go.mod": "module\n"},
			"go.mod",
		},
		{
			"malformed workspace",
			map[string]string{"go.mod": "module " + old + "\n", "go.work": "go (\n"},
			"go.work",
		},
		{
			"module directive missing",
			map[string]string{"go.mod": "go 1.22\n"},
			"missing module directive",
		},
		{
			"selected module changed",
			map[string]string{"go.mod": "module example.com/other\n"},
			"module changed on disk",
		},
		{
			"old path already used",
			map[string]string{"go.mod": "module " + old + "\n", "nested/go.mod": "module " + old + "\n"},
			"module path already used",
		},
		{
			"new path already used",
			map[string]string{"go.mod": "module " + old + "\n", "nested/go.mod": "module " + next + "\n"},
			"module path already used",
		},
		{
			"target already required",
			map[string]string{"go.mod": "module " + old + "\n\nrequire " + next + " v1.0.0\n"},
			"target path is already required",
		},
		{
			"malformed candidate source",
			map[string]string{"go.mod": "module " + old + "\n", "broken.go": "package broken\nimport \"" + old},
			"broken.go",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := covGoModuleFixture(t, test.files)
			if _, err := RenameModule(root, root, old, next, ""); err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("error = %v, want %q", err, test.wantError)
			}
		})
	}
}

func TestCovGoModuleRenamePlanAddValidatesFiles(t *testing.T) {
	root := t.TempDir()
	plan := moduleRenamePlan{}
	if err := plan.add(root, []byte("before"), []byte("after")); err == nil || !strings.Contains(err.Error(), "cannot edit") {
		t.Fatalf("directory add error = %v", err)
	}
	if err := plan.add(filepath.Join(root, "missing.go"), []byte("before"), []byte("after")); err == nil {
		t.Fatal("missing file accepted")
	}
	path := covGoWriteLayoutFile(t, root, "regular.go", "before")
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.add(path, []byte("before"), []byte("after")); err != nil {
		t.Fatal(err)
	}
	if len(plan.edits) != 1 || plan.edits[0].mode != info.Mode().Perm() {
		t.Fatalf("edits = %+v", plan.edits)
	}
}

func TestCovGoModuleEditWriteDetectsChangesAndMissingFiles(t *testing.T) {
	root := t.TempDir()
	path := covGoWriteLayoutFile(t, root, "file.go", "current")
	edit := moduleEdit{path: path, before: []byte("before"), after: []byte("after"), mode: 0o644}
	if err := edit.write(edit.before, edit.after); err == nil || !strings.Contains(err.Error(), "file changed") {
		t.Fatalf("stale write error = %v", err)
	}
	if got := moduleContent(t, root, "file.go"); got != "current" {
		t.Fatalf("stale write changed content to %q", got)
	}
	edit.before = []byte("current")
	if err := edit.write(edit.before, edit.after); err != nil {
		t.Fatal(err)
	}
	if got := moduleContent(t, root, "file.go"); got != "after" {
		t.Fatalf("written content = %q", got)
	}
	missing := moduleEdit{path: filepath.Join(root, "missing.go"), before: []byte("before"), after: []byte("after"), mode: 0o644}
	if err := missing.write(missing.before, missing.after); err == nil {
		t.Fatal("missing file accepted")
	}
	directory := moduleEdit{path: root, before: []byte("before"), after: []byte("after"), mode: 0o644}
	if err := directory.write(directory.before, directory.after); err == nil {
		t.Fatal("directory accepted as a module edit")
	}
}

func TestCovGoModuleEditWriteRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	target := covGoWriteLayoutFile(t, outside, "target.go", "original")
	link := filepath.Join(root, "link.go")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("file symlinks unavailable: %v", err)
	}
	edit := moduleEdit{path: link, before: []byte("original"), after: []byte("changed"), mode: 0o644}
	if err := edit.write(edit.before, edit.after); err == nil || !strings.Contains(err.Error(), "path changed") {
		t.Fatalf("symlink write error = %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "original" {
		t.Fatalf("symlink target changed to %q", data)
	}
}

func TestCovGoRenameModuleSkipsSymbolicLinks(t *testing.T) {
	const old = "example.com/old"
	const next = "example.com/new"
	root := covGoModuleFixture(t, map[string]string{"go.mod": "module " + old + "\n"})
	outside := t.TempDir()
	target := covGoWriteLayoutFile(t, outside, "external.go", "package external\nimport _ \""+old+"/pkg\"\n")
	link := filepath.Join(root, "linked.go")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("file symlinks unavailable: %v", err)
	}
	preview, err := RenameModule(root, root, old, next, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Files) != 1 || preview.Files[0] != "go.mod" {
		t.Fatalf("symlink included in preview: %+v", preview)
	}
	if _, err := RenameModule(root, root, old, next, preview.Digest); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), old) {
		t.Fatalf("symlink target changed:\n%s", data)
	}
}
