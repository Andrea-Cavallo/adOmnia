package adomniacli

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestAgentConfigsUseTheExecutable(t *testing.T) {
	exe := `C:\Program Files\adOmnia\adomnia.exe`
	configs := AgentConfigs(exe, true)
	if !strings.Contains(configs[0].Text, `"`+exe+`" mcp --write`) {
		t.Fatalf("Claude Code command: %s", configs[0].Text)
	}
	var desktop struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(configs[1].Text), &desktop); err != nil {
		t.Fatalf("Claude Desktop config is not JSON: %v\n%s", err, configs[1].Text)
	}
	if server := desktop.MCPServers["adomnia"]; server.Command != exe || strings.Join(server.Args, " ") != "mcp --write" {
		t.Fatalf("server entry %+v", server)
	}
	if strings.Contains(AgentConfigs(exe, false)[0].Text, "--write") {
		t.Fatal("read-only configs must not pass --write")
	}
}
