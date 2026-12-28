// Package mcpsetup connects MCP clients to `adomnia mcp`: it finds the clients of this computer, edits only
// the adOmnia entry of their configuration, keeps a copy of the file and checks the result.
package mcpsetup

import (
	"os"
	"path/filepath"

	"github.com/Andrea-Cavallo/adOmnia/internal/hubagent"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/systemtool"
)

// client is an MCP client whose configuration file adOmnia can edit.
type client struct {
	id, name string
	// file is the configuration to edit; installed says whether the client is on this computer.
	file      func() (string, error)
	installed func() bool
	format    format
	// tool is the command systemtool can install when the client is missing, empty for a desktop program.
	tool string
	// download is where to get a client adOmnia cannot install.
	download string
}

func clients() []client {
	return []client{
		{id: "claude-code", name: "Claude Code", file: claudeCodeFile, installed: agentInstalled("claude"), format: jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}, tool: "claude", download: "https://claude.com/product/claude-code"},
		{id: "claude-desktop", name: "Claude Desktop", file: configFile("Claude", "claude_desktop_config.json"), installed: folderExists(configFile("Claude", "")), format: jsonFormat{containers: [][]string{{"mcpServers"}}, entry: plainEntry}, download: "https://claude.ai/download"},
		{id: "cursor", name: "Cursor", file: homeFile(".cursor", "mcp.json"), installed: folderExists(homeFile(".cursor")), format: jsonFormat{containers: [][]string{{"mcpServers"}}, entry: plainEntry}, download: "https://cursor.com/download"},
		{id: "windsurf", name: "Windsurf", file: homeFile(".codeium", "windsurf", "mcp_config.json"), installed: folderExists(homeFile(".codeium", "windsurf")), format: jsonFormat{containers: [][]string{{"mcpServers"}}, entry: plainEntry}, download: "https://windsurf.com/download"},
		{id: "vscode", name: "VS Code", file: configFile("Code", "User", "mcp.json"), installed: folderExists(configFile("Code", "User")), format: jsonFormat{containers: [][]string{{"servers"}}, entry: standardEntry}, download: "https://code.visualstudio.com/download"},
		{id: "codex", name: "Codex", file: codexFile, installed: agentInstalled("codex"), format: tomlFormat{}, tool: "codex", download: "https://developers.openai.com/codex/cli"},
		// OpenCode 2 also reads servers nested under mcp.servers: a file that has them keeps them together.
		{id: "opencode", name: "OpenCode", file: openCodeFile, installed: agentInstalled("opencode"), format: jsonFormat{containers: [][]string{{"mcp", "servers"}, {"mcp"}}, entry: openCodeEntry}, download: "https://opencode.ai"},
	}
}

func agentInstalled(id string) func() bool {
	return func() bool {
		systemtool.RefreshPath() // it may have been installed while adOmnia was running
		return hubagent.Locate(id) != ""
	}
}

func homeFile(parts ...string) func() (string, error) {
	return func() (string, error) {
		home, err := os.UserHomeDir()
		return filepath.Join(append([]string{home}, parts...)...), err
	}
}

func configFile(parts ...string) func() (string, error) {
	return func() (string, error) {
		folder, err := os.UserConfigDir()
		return filepath.Join(append([]string{folder}, parts...)...), err
	}
}

func folderExists(folder func() (string, error)) func() bool {
	return func() bool {
		path, err := folder()
		if err != nil {
			return false
		}
		info, err := os.Stat(path)
		return err == nil && info.IsDir()
	}
}

func claudeCodeFile() (string, error) {
	if folder := os.Getenv("CLAUDE_CONFIG_DIR"); folder != "" {
		return filepath.Join(folder, ".claude.json"), nil
	}
	return homeFile(".claude.json")()
}

func codexFile() (string, error) {
	if folder := os.Getenv("CODEX_HOME"); folder != "" {
		return filepath.Join(folder, "config.toml"), nil
	}
	return homeFile(".codex", "config.toml")()
}

func openCodeFile() (string, error) {
	folder := os.Getenv("XDG_CONFIG_HOME")
	if folder == "" {
		var err error
		if folder, err = homeFile(".config")(); err != nil {
			return "", err
		}
	}
	folder = filepath.Join(folder, "opencode")
	plain, commented := filepath.Join(folder, "opencode.json"), filepath.Join(folder, "opencode.jsonc")
	if !fileExists(plain) && fileExists(commented) {
		return commented, nil
	}
	return plain, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path) // #nosec G703 -- existence check on the config folder of the user's own client, from their environment
	return err == nil && !info.IsDir()
}
