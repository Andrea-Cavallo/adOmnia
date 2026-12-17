package codestudio

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRenameGoModuleService(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.org/old\n\ngo 1.22\n"), 0644); err != nil {
		t.Fatal(err)
	}
	service := NewService(&memoryStore{}, nil)
	defer service.Shutdown()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	rename := func(dir, digest string) (ModuleRename, error) {
		return service.RenameGoModule(id, dir, "example.org/old", "example.org/new", digest)
	}
	if _, err := rename(root, ""); err == nil {
		t.Fatal("untrusted rename")
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := rename(t.TempDir(), ""); err == nil {
		t.Fatal("outside workspace")
	}
	p, err := rename(root, "")
	if err != nil || p.Digest == "" {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err = rename(root, p.Digest); err != nil {
		t.Fatal(err)
	}
	state, err := service.ListDependencies(id, root)
	if err != nil || state.ModulePath != "example.org/new" {
		t.Fatalf("%+v %v", state, err)
	}
}
