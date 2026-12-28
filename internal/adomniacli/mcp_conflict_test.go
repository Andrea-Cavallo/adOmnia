package adomniacli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two agents are two server processes on one workspace.
func TestSecondAgentCannotSilentlyOverwriteTheFirst(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "main.go")
	if err := os.WriteFile(file, []byte("one\ntwo\nthree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	first := &mcpServer{workspace: root, allowWrite: true}
	second := &mcpServer{workspace: root, allowWrite: true}
	for _, agent := range []*mcpServer{first, second} {
		if _, err := agent.workspaceReadFile(mcpWorkspaceArgs{Path: "main.go"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := first.workspaceWriteFile(mcpWorkspaceArgs{Path: "main.go", Content: "one\nFIRST\nthree\n"}); err != nil {
		t.Fatal(err)
	}
	stale := mcpWorkspaceArgs{Path: "main.go", Content: "one\nSECOND\nthree\n"}
	_, err := second.workspaceWriteFile(stale)
	if err == nil || !strings.Contains(err.Error(), "-FIRST") || !strings.Contains(err.Error(), "+SECOND") || strings.Contains(err.Error(), "three") {
		t.Fatalf("conflict = %v", err)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), "FIRST") {
		t.Fatalf("the first agent's change was lost: %s", data)
	}
	// Reading again is how the agent recomputes its change; its own later writes are not conflicts.
	if _, err := second.workspaceReadFile(mcpWorkspaceArgs{Path: "main.go"}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := second.workspaceWriteFile(stale); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeniedGroupsWinOverWrite(t *testing.T) {
	denied, err := parseDeniedGroups("api+kafka")
	if err != nil {
		t.Fatal(err)
	}
	server := &mcpServer{allowWrite: true, denied: denied}
	for _, tool := range []string{"collection_run", "stress_run", "kafka_produce"} {
		if server.checkDenied(tool) == nil {
			t.Errorf("%s was allowed", tool)
		}
	}
	if err := server.checkDenied("workspace_write_file"); err != nil {
		t.Error(err)
	}
	// A renamed tool must not leave its group unnoticed.
	for group, tools := range toolGroups {
		for _, tool := range tools {
			if !mcpKnownTool(tool) {
				t.Errorf("group %s names the unknown tool %s", group, tool)
			}
		}
	}
	var stderr bytes.Buffer
	if code := MCP([]string{"mcp", "--deny=kafak"}, strings.NewReader(""), &stderr, &stderr); code == 0 {
		t.Error("a misspelled group was ignored")
	}
}

func TestListedToolsLeaveOutDeniedAndUnneededOnes(t *testing.T) {
	names := func(server *mcpServer) string {
		var list []string
		for _, tool := range server.listedTools(mcpTools()) {
			list = append(list, tool.Name)
		}
		return " " + strings.Join(list, " ") + " "
	}
	if all := names(&mcpServer{}); !strings.Contains(all, " osgi_target ") || !strings.Contains(all, " kafka_produce ") {
		t.Error(all)
	}
	small := names(&mcpServer{compact: true, denied: map[string]bool{GroupKafka: true}})
	if strings.Contains(small, " osgi_target ") || strings.Contains(small, " kafka_produce ") || !strings.Contains(small, " kafka_browse ") || !strings.Contains(small, " workspace_read_file ") {
		t.Error(small)
	}
}
