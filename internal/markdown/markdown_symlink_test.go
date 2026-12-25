package markdown

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-5027ebe25a: a symlink inside the selected root must not let note operations
// read, overwrite, rename, delete or copy files outside that root.
func TestSymlinkEscapeIsRejected(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(secret, []byte("topsecret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "note.md")
	if err := os.Symlink(secret, link); err != nil {
		t.Skip("symlinks are not available")
	}

	// The booby-trapped note must not be listed as an ordinary note.
	files, err := ListFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.RelPath == "note.md" {
			t.Errorf("symlinked note was listed: %+v", file)
		}
	}

	// Reading and writing through the link are refused and the target is untouched.
	if _, err := ReadFile(root, link); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("ReadFile through symlink = %v", err)
	}
	if err := WriteFile(root, link, "pwned"); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("WriteFile through symlink = %v", err)
	}
	if data, err := os.ReadFile(secret); err != nil || string(data) != "topsecret" {
		t.Errorf("outside file was modified: %q %v", data, err)
	}

	// The root-aware operations refuse paths that resolve outside the root.
	if _, err := CreateFile(root, "note.md", "x"); err == nil || !strings.Contains(err.Error(), "inside the selected folder") {
		t.Errorf("CreateFile on symlink = %v", err)
	}
	if _, err := RenameFile(root, "note.md", "moved.md"); err == nil || !strings.Contains(err.Error(), "inside the selected folder") {
		t.Errorf("RenameFile on symlink = %v", err)
	}
	if err := DeleteFile(root, "note.md"); err == nil || !strings.Contains(err.Error(), "inside the selected folder") {
		t.Errorf("DeleteFile on symlink = %v", err)
	}
	if _, err := os.Stat(link); err != nil {
		t.Errorf("the symlink itself must not be removed: %v", err)
	}

	// Importing the folder must not copy the outside content into the workspace.
	dataDir := t.TempDir()
	info, err := ImportFolderToWorkspace(root, dataDir)
	if err != nil {
		t.Fatalf("ImportFolderToWorkspace = %v", err)
	}
	if info.Files != 0 {
		t.Errorf("imported %d files through a symlink", info.Files)
	}
	if _, err := os.Stat(info.Root); os.IsNotExist(err) {
		return // nothing was imported, so no target folder was created
	}
	err = filepath.WalkDir(info.Root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, readErr := os.ReadFile(path)
		if readErr == nil && strings.Contains(string(data), "topsecret") {
			t.Errorf("outside content was copied to %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// F-5027ebe25a: a symlinked directory inside the root must not let root-aware
// operations create notes outside the root.
func TestSymlinkedDirectoryEscapeIsRejected(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(secret, []byte("topsecret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlinks are not available")
	}

	linkedSecret := filepath.Join(link, "secret.md")
	if _, err := ReadFile(root, linkedSecret); err == nil || !strings.Contains(err.Error(), "inside the selected folder") {
		t.Errorf("ReadFile through symlinked directory = %v", err)
	}
	if err := WriteFile(root, linkedSecret, "pwned"); err == nil || !strings.Contains(err.Error(), "inside the selected folder") {
		t.Errorf("WriteFile through symlinked directory = %v", err)
	}
	if _, err := CreateFile(root, filepath.Join("linked", "evil.md"), "pwned"); err == nil || !strings.Contains(err.Error(), "inside the selected folder") {
		t.Errorf("CreateFile through symlinked directory = %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "evil.md")); !os.IsNotExist(err) {
		t.Errorf("note was created outside the root: %v", err)
	}
	if _, err := RenameFile(root, filepath.Join("linked", "secret.md"), "moved.md"); err == nil || !strings.Contains(err.Error(), "inside the selected folder") {
		t.Errorf("RenameFile through symlinked directory = %v", err)
	}
	if err := DeleteFile(root, filepath.Join("linked", "secret.md")); err == nil || !strings.Contains(err.Error(), "inside the selected folder") {
		t.Errorf("DeleteFile through symlinked directory = %v", err)
	}
	if data, err := os.ReadFile(secret); err != nil || string(data) != "topsecret" {
		t.Errorf("outside file was touched: %q %v", data, err)
	}
}
