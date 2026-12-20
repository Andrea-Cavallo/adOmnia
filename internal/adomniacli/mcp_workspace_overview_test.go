package adomniacli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceOverviewDetectsLanguagesAndHonoursWriteFlag(t *testing.T) {
	root := t.TempDir()
	writeMCPFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n")
	writeMCPFile(t, filepath.Join(root, "package.json"), `{"name":"demo"}`)
	writeMCPFile(t, filepath.Join(root, "src", "main.go"), "package main")
	writeMCPFile(t, filepath.Join(root, "node_modules", "leftpad", "index.js"), "ignored")
	server := osgiMCPServer(t, root, true)

	text, err := server.workspaceOverview(mcpWorkspaceArgs{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"go"`, `"typescript"`, `"src"`} {
		if !strings.Contains(text, want) {
			t.Errorf("overview missing %s: %s", want, text)
		}
	}
	if !strings.Contains(text, `"writeEnabled": true`) && !strings.Contains(text, `"writeEnabled":true`) {
		t.Errorf("overview missing writeEnabled: %s", text)
	}
	if strings.Contains(text, `"osgi"`) {
		t.Fatalf("non-OSGi project must not include osgi details: %s", text)
	}
	if strings.Contains(text, "node_modules") {
		t.Fatalf("ignored folder counted in top level: %s", text)
	}
}

func TestWorkspaceFindFilesRequiresQueryOrPatternAndStaysInside(t *testing.T) {
	root := t.TempDir()
	writeMCPFile(t, filepath.Join(root, "src", "Handler.java"), "class Handler {}")
	writeMCPFile(t, filepath.Join(root, "src", "readme.md"), "docs")
	writeMCPFile(t, filepath.Join(root, "target", "Handler.java"), "ignored")
	server := osgiMCPServer(t, root, false)

	if _, err := server.workspaceFindFiles(mcpWorkspaceArgs{}); err == nil || !strings.Contains(err.Error(), "query or pattern") {
		t.Fatalf("missing query = %v", err)
	}
	if _, err := server.workspaceFindFiles(mcpWorkspaceArgs{Path: "../", Query: "Handler"}); err == nil {
		t.Fatal("find outside the workspace must fail")
	}
	if _, err := server.workspaceFindFiles(mcpWorkspaceArgs{Path: "src/Handler.java", Query: "Handler"}); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Fatalf("find under a file = %v", err)
	}

	text, err := server.workspaceFindFiles(mcpWorkspaceArgs{Pattern: "*.java", Limit: 5000})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "src/Handler.java") || strings.Contains(text, "target/Handler.java") {
		t.Fatalf("find = %s", text)
	}
	if !strings.Contains(text, `"limit": 100`) && !strings.Contains(text, `"limit":100`) {
		t.Fatalf("limit above the maximum must fall back to the default: %s", text)
	}

	text, err = server.workspaceFindFiles(mcpWorkspaceArgs{Query: "readme"})
	if err != nil || !strings.Contains(text, "src/readme.md") {
		t.Fatalf("query find = %s %v", text, err)
	}
}

func TestWorkspaceOverviewAndFindRejectMissingWorkspace(t *testing.T) {
	server := &mcpServer{workspace: filepath.Join(t.TempDir(), "missing")}
	if _, err := server.workspaceOverview(mcpWorkspaceArgs{}); err == nil {
		t.Fatal("overview of a missing workspace must fail")
	}
	if _, err := server.workspaceFindFiles(mcpWorkspaceArgs{Query: "x"}); err == nil {
		t.Fatal("find in a missing workspace must fail")
	}
	if _, err := os.Stat(server.workspace); err == nil {
		t.Fatal("fixture")
	}
}
