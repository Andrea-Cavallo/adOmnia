package golang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const oldModule = "github.com/Andrea-Cavallo/adOmnia"
const newModule = "github.com/Andrea-Cavallo/ado"

func moduleFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
func moduleContent(t *testing.T, root, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRenameModuleAndBuild(t *testing.T) {
	files := map[string]string{
		"go.mod":             "module " + oldModule + " // keep\r\n\r\ngo 1.22\r\n",
		"pkg/msg.go":         "package pkg\nconst Message=42\n",
		"main.go":            "package main\r\nimport m \"" + oldModule + "/pkg\" // keep\r\nconst doc=\"" + oldModule + "/pkg\"\r\nfunc main(){println(m.Message)}\r\n",
		"main_test.go":       "package main\nimport _ `" + oldModule + "/pkg`\n",
		"x_linux.go":         "//go:build linux\n\npackage main\nimport _ \"" + oldModule + "/pkg\"\n",
		"testdata/sample.go": "package sample\nimport _ \"" + oldModule + "/pkg\"\n",
	}
	root := moduleFixture(t, files)
	preview, err := RenameModule(root, root, oldModule, newModule, "")
	if err != nil || len(preview.Files) != 4 || preview.Imports != 3 {
		t.Fatalf("%+v %v", preview, err)
	}
	if moduleContent(t, root, "go.mod") != files["go.mod"] {
		t.Fatal("preview edited disk")
	}
	if _, err = RenameModule(root, root, oldModule, newModule, preview.Digest); err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		if !strings.HasPrefix(name, "testdata") {
			want = strings.Replace(want, oldModule, newModule, 1)
		}
		if got := moduleContent(t, root, name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	cmd := procutil.Command("go", "test", "./...")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

func TestRenameModuleWorkspace(t *testing.T) {
	files := map[string]string{
		"go.work":           "go 1.22\nuse (\n ./app\n ./client\n)\nreplace " + oldModule + " v1.0.0 => ./app\n",
		"app/go.mod":        "module \"" + oldModule + "\"\nrequire github.com/Andrea-Cavallo/adOmnia-extra v1.0.0\n",
		"client/go.mod":     "module example.org/client\nrequire (\n " + oldModule + " v1.0.0 // indirect\n)\nreplace " + oldModule + " => ../app\n",
		"client/pkg.go":     "package client\nimport (\n _ \"" + oldModule + "\"\n _ \"" + oldModule + "-extra\"\n _ \"" + oldModule + "/nested/pkg\"\n)\n",
		"app/nested/go.mod": "module " + oldModule + "/nested\n",
		"vendor/lib/lib.go": "package lib\nimport _ \"" + oldModule + "\"\n",
	}
	root := moduleFixture(t, files)
	dir := filepath.Join(root, "app")
	p, err := RenameModule(root, dir, oldModule, newModule, "")
	if err != nil || len(p.Files) != 4 || p.Imports != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := RenameModule(root, dir, oldModule, newModule, p.Digest); err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		switch name {
		case "app/go.mod":
			want = strings.Replace(want, "\""+oldModule+"\"", newModule, 1)
		case "go.work", "client/go.mod":
			want = strings.ReplaceAll(want, oldModule, newModule)
		case "client/pkg.go":
			want = strings.Replace(want, oldModule, newModule, 1)
		}
		if got := moduleContent(t, root, name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
func TestRenameModuleRejectsStalePreview(t *testing.T) {
	root := moduleFixture(t, map[string]string{"go.mod": "module " + oldModule + "\n"})
	for _, bad := range []string{"", "../outside", "bad path", oldModule, "example.org/p/v1"} {
		if _, err := RenameModule(root, root, oldModule, bad, ""); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	p, err := RenameModule(root, root, oldModule, newModule, "")
	if err != nil {
		t.Fatal(err)
	}
	changed := "module " + oldModule + "\n// external edit\n"
	if err = os.WriteFile(filepath.Join(root, "go.mod"), []byte(changed), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := RenameModule(root, root, oldModule, newModule, p.Digest); err == nil || moduleContent(t, root, "go.mod") != changed {
		t.Fatal("accepted stale change")
	}
}
func TestRenameModuleRollback(t *testing.T) {
	root := moduleFixture(t, map[string]string{"a": "original", "b": "external"})
	edits := []moduleEdit{{filepath.Join(root, "a"), []byte("original"), []byte("new"), 0644}, {filepath.Join(root, "b"), []byte("original"), []byte("new"), 0644}}
	if err := applyModuleEdits(edits); err == nil || moduleContent(t, root, "a") != "original" || moduleContent(t, root, "b") != "external" {
		t.Fatal("rollback failed")
	}
}
