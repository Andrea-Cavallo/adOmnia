package markdown

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtraCleanHelpersAndErrors(t *testing.T) {
	if _, err := cleanRoot("   "); err == nil {
		t.Fatal("expected empty root error")
	}
	file := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := cleanRoot(file); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Fatalf("expected not a folder error, got %v", err)
	}
	if _, err := cleanRoot(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected stat error")
	}
	if _, err := cleanFilePath("  "); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected empty path error, got %v", err)
	}
	if _, err := cleanFilePath(file); err == nil || !strings.Contains(err.Error(), "only .md") {
		t.Fatalf("expected extension error, got %v", err)
	}
	if _, err := cleanRelativePath("  "); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected empty rel error, got %v", err)
	}
	if _, err := cleanRelativePath("../escape.md"); err == nil {
		t.Fatal("expected traversal error")
	}
	if _, err := cleanRelativePath("../escape.md"); err == nil {
		t.Fatal("expected traversal error")
	}
	if got, err := cleanRelativePath(`sub\dir\note`); err != nil || filepath.ToSlash(got) != "sub/dir/note.md" {
		t.Fatalf("cleanRelativePath = %q err=%v", got, err)
	}
	if !shouldSkipDir(".git") || !shouldSkipDir(".hidden") || shouldSkipDir("src") {
		t.Fatal("shouldSkipDir mismatch")
	}
}

func TestExtraFileOperationsErrorPaths(t *testing.T) {
	root := t.TempDir()
	// ReadFile invalid extension / missing
	bad := filepath.Join(root, "bad.txt")
	if err := os.WriteFile(bad, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(root, bad); err == nil {
		t.Fatal("expected ReadFile extension error")
	}
	if _, err := ReadFile(root, filepath.Join(root, "missing.md")); err == nil {
		t.Fatal("expected ReadFile missing error")
	}
	if err := WriteFile(root, bad, "x"); err == nil {
		t.Fatal("expected WriteFile extension error")
	}
	// SaveToPath happy and error
	dest := filepath.Join(root, "saved.md")
	entry, err := SaveToPath(dest, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if entry.Name != "saved.md" || entry.Size != 5 || entry.Dir != "." {
		t.Fatalf("SaveToPath entry = %+v", entry)
	}
	if _, err := SaveToPath(filepath.Join(root, "nope.txt"), "x"); err == nil {
		t.Fatal("expected SaveToPath invalid extension")
	}
	missingDir := filepath.Join(root, "no-such-dir", "x.md")
	if _, err := SaveToPath(missingDir, "x"); err == nil {
		t.Fatal("expected SaveToPath write error")
	}

	// CreateFile: invalid root, invalid rel, existing, traversal
	if _, err := CreateFile(filepath.Join(root, "nope"), "a.md", "x"); err == nil {
		t.Fatal("expected CreateFile root error")
	}
	if _, err := CreateFile(root, "  ", "x"); err == nil {
		t.Fatal("expected CreateFile empty rel error")
	}
	if _, err := CreateFile(root, "dup.md", "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateFile(root, "dup.md", "two"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected exists error, got %v", err)
	}
	// Make parent a file so MkdirAll fails
	if err := os.WriteFile(filepath.Join(root, "blocker"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateFile(root, "blocker/sub/a.md", "x"); err == nil {
		t.Fatal("expected CreateFile mkdir error")
	}

	// RenameFile errors
	if _, err := RenameFile(filepath.Join(root, "nope"), "a.md", "b.md"); err == nil {
		t.Fatal("expected RenameFile root error")
	}
	if _, err := RenameFile(root, "  ", "b.md"); err == nil {
		t.Fatal("expected RenameFile old error")
	}
	if _, err := RenameFile(root, "dup.md", "  "); err == nil {
		t.Fatal("expected RenameFile new error")
	}
	if _, err := RenameFile(root, "missing.md", "b.md"); err == nil {
		t.Fatal("expected RenameFile missing source error")
	}
	if _, err := RenameFile(root, "dup.md", "saved.md"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected rename exists error, got %v", err)
	}

	// DeleteFile errors
	if err := DeleteFile(filepath.Join(root, "nope"), "a.md"); err == nil {
		t.Fatal("expected DeleteFile root error")
	}
	if err := DeleteFile(root, "  "); err == nil {
		t.Fatal("expected DeleteFile rel error")
	}
	if err := DeleteFile(root, "missing.md"); err == nil {
		t.Fatal("expected DeleteFile missing error")
	}
	if err := os.MkdirAll(filepath.Join(root, "folder.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := DeleteFile(root, "folder.md"); err == nil || !strings.Contains(err.Error(), "expects a file") {
		t.Fatalf("expected DeleteFile directory error, got %v", err)
	}

	// WriteAgentGraph error path
	if _, err := WriteAgentGraph(filepath.Join(root, "nope"), "{}"); err == nil {
		t.Fatal("expected WriteAgentGraph root error")
	}
	// .adomnia is a file so MkdirAll fails
	if err := os.WriteFile(filepath.Join(root, ".adomnia"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteAgentGraph(root, "{}"); err == nil {
		t.Fatal("expected WriteAgentGraph mkdir error")
	}
}

func TestExtraListAndImportErrors(t *testing.T) {
	if _, err := ListFiles(" "); err == nil {
		t.Fatal("expected ListFiles root error")
	}
	if _, err := ImportFolderToWorkspace(" ", t.TempDir()); err == nil {
		t.Fatal("expected ImportFolderToWorkspace root error")
	}
	// Import copies nested notes and skips dot dirs; non-markdown ignored
	src := t.TempDir()
	writeTestNote(t, src, "a.md", "# A")
	writeTestNote(t, src, "sub/b.markdown", "# B")
	writeTestNote(t, src, ".obsidian/c.md", "# C")
	if err := os.WriteFile(filepath.Join(src, "skip.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	info, err := ImportFolderToWorkspace(src, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Files != 2 || !strings.HasPrefix(filepath.ToSlash(info.Root), filepath.ToSlash(filepath.Clean(dataDir))+"/markdown-workspaces/") {
		t.Fatalf("import info = %+v", info)
	}
}

func TestExtraCreateWriteAndListFiles(t *testing.T) {
	root := t.TempDir()
	entry, err := CreateFile(root, "nested/note", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if entry.RelPath != "nested/note.md" || entry.Size != 5 {
		t.Fatalf("entry = %+v", entry)
	}
	files, err := ListFiles(root)
	if err != nil || len(files) != 1 || files[0].RelPath != "nested/note.md" {
		t.Fatalf("ListFiles = %+v err=%v", files, err)
	}
	// invalid markdown path in CreateFile
	if _, err := CreateFile(root, "../escape", "x"); err == nil {
		t.Fatal("expected invalid rel error")
	}
	// Rename across nested dirs creates parent
	if err := os.MkdirAll(filepath.Join(root, "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := RenameFile(root, "nested/note.md", "moved/again/note.md"); err != nil {
		t.Fatal(err)
	}
	// Delete directory error path done elsewhere
}
