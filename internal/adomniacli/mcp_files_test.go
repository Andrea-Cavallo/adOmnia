package adomniacli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRequireWriteAndSecureWorkspacePath(t *testing.T) {
	server := &mcpServer{}
	if err := server.requireWrite(); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Fatalf("requireWrite = %v", err)
	}
	server.allowWrite = true
	if err := server.requireWrite(); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	if _, err := secureWorkspacePath(root, ""); err == nil || !strings.Contains(err.Error(), "path is required") {
		t.Fatalf("empty path = %v", err)
	}
	if _, err := secureWorkspacePath(root, "../outside.txt"); err == nil || !strings.Contains(err.Error(), "outside the workspace") {
		t.Fatalf("traversal = %v", err)
	}
	outside := filepath.Join(filepath.Dir(root), "escape.txt")
	if _, err := secureWorkspacePath(root, outside); err == nil {
		t.Fatal("absolute path outside the workspace must be refused")
	}
	inside, err := secureWorkspacePath(root, "nested/file.txt")
	if err != nil || inside != filepath.Join(root, "nested", "file.txt") {
		t.Fatalf("inside = %q %v", inside, err)
	}
	if !isWithin(root, root) || isWithin(root, filepath.Dir(root)) {
		t.Fatal("isWithin")
	}
}

func TestSecureWorkspacePathRefusesSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "leak")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlinks are not available")
	}
	if _, err := secureWorkspacePath(root, "leak/secret.txt"); err == nil || !strings.Contains(err.Error(), "outside the workspace") {
		t.Fatalf("symlink escape = %v", err)
	}
}

func TestWorkspaceReadWriteGuardsAndErrors(t *testing.T) {
	root := t.TempDir()
	writeMCPFile(t, filepath.Join(root, "notes.txt"), "hello")
	writeMCPFile(t, filepath.Join(root, "folder", "keep.txt"), "keep")
	if err := os.WriteFile(filepath.Join(root, "blob.bin"), []byte{0xff, 0xfe, 0x00}, 0o644); err != nil {
		t.Fatal(err)
	}
	server := osgiMCPServer(t, root, false)

	text, err := server.workspaceReadFile(mcpWorkspaceArgs{Path: "notes.txt"})
	if err != nil || !strings.Contains(text, "hello") || !strings.Contains(text, sha256Bytes([]byte("hello"))) {
		t.Fatalf("read = %s %v", text, err)
	}
	if _, err := server.workspaceReadFile(mcpWorkspaceArgs{Path: "missing.txt"}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing = %v", err)
	}
	if _, err := server.workspaceReadFile(mcpWorkspaceArgs{Path: "folder"}); err == nil || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("directory read = %v", err)
	}
	if _, err := server.workspaceReadFile(mcpWorkspaceArgs{Path: "blob.bin"}); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("binary = %v", err)
	}
	if _, err := server.workspaceWriteFile(mcpWorkspaceArgs{Path: "notes.txt", Content: "x"}); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Fatalf("write without opt-in = %v", err)
	}

	server.allowWrite = true
	createDirs := false
	if _, err := server.workspaceWriteFile(mcpWorkspaceArgs{Path: "missing/dir/file.txt", Content: "x", CreateDirs: &createDirs}); err == nil {
		t.Fatal("createDirs=false must fail when the parent is missing")
	}
	text, err = server.workspaceWriteFile(mcpWorkspaceArgs{Path: "nested/new.txt", Content: "created"})
	if err != nil || !strings.Contains(text, `"created": true`) && !strings.Contains(text, `"created":true`) {
		t.Fatalf("create = %s %v", text, err)
	}
	huge := strings.Repeat("a", mcpMaxFileBytes+1)
	if _, err := server.workspaceWriteFile(mcpWorkspaceArgs{Path: "huge.txt", Content: huge}); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("oversize write = %v", err)
	}
}

func TestWorkspaceListFilesHonoursLimitsAndIgnoredFolders(t *testing.T) {
	root := t.TempDir()
	writeMCPFile(t, filepath.Join(root, "src", "main.go"), "package main")
	writeMCPFile(t, filepath.Join(root, "node_modules", "pkg", "index.js"), "ignored")
	writeMCPFile(t, filepath.Join(root, ".git", "config"), "ignored")
	server := osgiMCPServer(t, root, false)

	text, err := server.workspaceListFiles(mcpWorkspaceArgs{Depth: 99, Limit: 5000})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "src/main.go") {
		t.Fatalf("listing = %s", text)
	}
	if strings.Contains(text, "node_modules") || strings.Contains(text, ".git") {
		t.Fatalf("ignored folders leaked: %s", text)
	}
	if !strings.Contains(text, `"depth": 6`) && !strings.Contains(text, `"depth":6`) {
		t.Fatalf("depth must be capped at 6: %s", text)
	}

	if _, err := server.workspaceListFiles(mcpWorkspaceArgs{Path: "src/main.go"}); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Fatalf("list a file = %v", err)
	}
	if defaultString("", ".") != "." || defaultString("src", ".") != "src" {
		t.Fatal("defaultString")
	}
	if !ignoredWorkspaceDir("Node_Modules") || ignoredWorkspaceDir("src") {
		t.Fatal("ignoredWorkspaceDir")
	}
}

func TestWriteFileAtomicPreservesMode(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(path, []byte("new"), false); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no Unix permission bits: every writable file reports 0666.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
	data, _ := os.ReadFile(path)
	if string(data) != "new" {
		t.Fatalf("content = %q", data)
	}
}
