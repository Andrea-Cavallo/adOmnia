package adomniacli

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"
)

// AgentConfig is how one MCP client starts `adomnia mcp`: the text to paste (or the command to run) and
// where it goes. Settings → Agents shows these with the path of the running executable.
type AgentConfig struct {
	ID     string `json:"id"`
	Client string `json:"client"`
	Where  string `json:"where"`
	Kind   string `json:"kind"` // "command" (run in a terminal) or "file" (paste into a config file)
	Text   string `json:"text"`
}

// AgentConfigs builds the MCP configuration of the common clients for executable. write adds --write,
// which lets the agent change collections and workspace files, save Broker Studio connections and run tools.
func AgentConfigs(executable string, write bool) []AgentConfig {
	args := []string{"mcp"}
	if write {
		args = append(args, "--write")
	}
	server := map[string]any{"command": executable, "args": args}
	jsonConfig := func(key string) string {
		data, err := json.Marshal(map[string]any{key: map[string]any{"adomnia": server}}, json.Deterministic(true), jsontext.WithIndent("  "))
		if err != nil {
			return ""
		}
		return string(data)
	}
	quoted := make([]string, len(args))
	for index, arg := range args {
		quoted[index] = fmt.Sprintf("%q", arg)
	}
	return []AgentConfig{
		{ID: "claude-code", Client: "Claude Code", Where: "Run once in a terminal (user scope: every project).", Kind: "command", Text: fmt.Sprintf(`claude mcp add adomnia --scope user -- "%s" %s`, executable, strings.Join(args, " "))},
		{ID: "claude-desktop", Client: "Claude Desktop", Where: "Settings → Developer → Edit Config (claude_desktop_config.json), then restart Claude.", Kind: "file", Text: jsonConfig("mcpServers")},
		{ID: "cursor", Client: "Cursor / Windsurf / Cline", Where: "~/.cursor/mcp.json (or the client's MCP settings).", Kind: "file", Text: jsonConfig("mcpServers")},
		{ID: "vscode", Client: "VS Code (Copilot agent)", Where: ".vscode/mcp.json in the workspace, or the user mcp.json.", Kind: "file", Text: jsonConfig("servers")},
		{ID: "codex", Client: "Codex CLI", Where: "~/.codex/config.toml", Kind: "file", Text: fmt.Sprintf("[mcp_servers.adomnia]\ncommand = '%s'\nargs = [%s]\n", executable, strings.Join(quoted, ", "))},
		{ID: "opencode", Client: "OpenCode", Where: "~/.config/opencode/opencode.json (merge with what is there).", Kind: "file", Text: OpenCodeConfig(append([]string{executable}, args...))},
	}
}

// OpenCodeConfig is the OpenCode configuration that starts command as the adomnia MCP server.
func OpenCodeConfig(command []string) string {
	data, err := json.Marshal(map[string]any{"mcp": map[string]any{"adomnia": map[string]any{"type": "local", "command": command, "enabled": true}}}, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return ""
	}
	return string(data)
}
