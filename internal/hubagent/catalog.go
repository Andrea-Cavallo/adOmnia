package hubagent

import (
	"os/exec"

	"github.com/Andrea-Cavallo/adOmnia/internal/milk"
)

// spec describes one agent CLI. An agent with wire is connected for the session only; one without it
// reads MCP servers from its own configuration alone, so the Hub shows what to add there and never
// edits that file itself.
type spec struct {
	id, name string
	// commands are the executable names, the preferred one first.
	commands []string
	// arguments always come first: some CLIs need them to open their interactive screen.
	arguments []string
	wire      func(plan *Plan, launch launch) error
	// setup is the text to add by hand; where says to which file, or that it is a command to run.
	setup func(server []string) (string, error)
	where string
}

const (
	runOnce     = "terminal"
	ownSettings = "" // the location is not documented: the Hub says "its MCP settings"
)

// specs is the allowlist: nothing outside it can be started from the Hub.
var specs = []spec{
	{id: "claude", name: "Claude Code", commands: []string{"claude"}, wire: wireClaude},
	{id: "codex", name: "Codex", commands: []string{"codex"}, wire: wireCodex},
	{id: "opencode", name: "OpenCode", commands: []string{"opencode", "opencode2"}, wire: wireOpenCode},
	{id: "pi", name: "Pi", commands: []string{"pi"}, wire: wirePi},
	{id: "milk", name: "Milk", commands: []string{"milk"}, setup: milkSetup, where: runOnce},
	{id: "copilot", name: "GitHub Copilot", commands: []string{"copilot"}, wire: wireFile("--additional-mcp-config", "@", wrapped)},
	{id: "gemini", name: "Gemini CLI", commands: []string{"gemini"}, setup: jsonSetup, where: "~/.gemini/settings.json"},
	{id: "antigravity", name: "Antigravity", commands: []string{"agy"}, setup: jsonSetup, where: "~/.gemini/config/mcp_config.json"},
	{id: "cursor", name: "Cursor", commands: []string{"cursor-agent"}, setup: jsonSetup, where: "~/.cursor/mcp.json"},
	{id: "grok", name: "Grok", commands: []string{"grok"}, setup: tomlSetup, where: "~/.grok/config.toml"},
	{id: "amp", name: "Amp", commands: []string{"amp"}, wire: wireFile("--mcp-config", "", bare)},
	{id: "goose", name: "Goose", commands: []string{"goose"}, arguments: []string{"session"}, wire: wireGoose},
	{id: "droid", name: "Droid", commands: []string{"droid"}, setup: jsonSetup, where: "~/.factory/mcp.json"},
	{id: "kilo", name: "Kilo Code", commands: []string{"kilo"}, wire: wireVariable("KILO_CONFIG_CONTENT")},
	{id: "mimo", name: "MiMo Code", commands: []string{"mimo"}, wire: wireVariable("MIMOCODE_CONFIG_CONTENT")},
	{id: "kiro", name: "Kiro", commands: []string{"kiro-cli"}, arguments: []string{"chat", "--tui"}, setup: jsonSetup, where: "~/.kiro/settings/mcp.json"},
	{id: "kimi", name: "Kimi", commands: []string{"kimi", "kimi-code"}, setup: jsonSetup, where: "~/.kimi-code/mcp.json"},
	{id: "vibe", name: "Mistral Vibe", commands: []string{"vibe", "mistral-vibe"}, setup: vibeSetup, where: runOnce},
	{id: "qwen", name: "Qwen Code", commands: []string{"qwen"}, wire: wireFile("--mcp-config", "", wrapped)},
	{id: "qoder", name: "Qoder", commands: []string{"qodercli", "qoder"}, wire: wireFile("--mcp-config", "", wrapped)},
	{id: "qoder-cn", name: "Qoder CN", commands: []string{"qoderclicn", "qodercn"}, wire: wireFile("--mcp-config", "", wrapped)},
	{id: "codebuddy", name: "CodeBuddy", commands: []string{"codebuddy", "cbc"}, wire: wireFile("--mcp-config", "", wrapped)},
	{id: "openclaude", name: "OpenClaude", commands: []string{"openclaude"}, wire: wireFile("--mcp-config", "", wrapped)},
	{id: "auggie", name: "Auggie", commands: []string{"auggie"}, wire: wireFile("--mcp-config", "", wrapped)},
	{id: "crush", name: "Crush", commands: []string{"crush"}, setup: crushSetup, where: "~/.config/crush/crush.json"},
	{id: "cline", name: "Cline", commands: []string{"cline"}, setup: jsonSetup, where: "cline_mcp_settings.json"},
	{id: "hermes", name: "Hermes Agent", commands: []string{"hermes"}, arguments: []string{"--tui"}, setup: hermesSetup, where: runOnce},
	{id: "omp", name: "oh-my-pi", commands: []string{"omp"}, setup: jsonSetup, where: "~/.omp/agent/mcp.json"},
	{id: "muse", name: "Muse", commands: []string{"muse"}, setup: jsonSetup, where: "~/.config/muse/settings.json"},
	{id: "zcode", name: "ZCode", commands: []string{"zcode"}, setup: zcodeSetup, where: "~/.zcode/cli/config.json"},
	{id: "command-code", name: "Command Code", commands: []string{"command-code"}, setup: jsonSetup, where: ownSettings},
	{id: "continue", name: "Continue", commands: []string{"cn"}, setup: jsonSetup, where: ownSettings},
	{id: "devin", name: "Devin", commands: []string{"devin"}, setup: jsonSetup, where: ownSettings},
	{id: "rovo", name: "Rovo Dev", commands: []string{"acli"}, arguments: []string{"rovodev", "run"}, setup: jsonSetup, where: ownSettings},
	{id: "autohand", name: "Autohand Code", commands: []string{"autohand"}, setup: jsonSetup, where: ownSettings},
	{id: "openclaw", name: "OpenClaw", commands: []string{"openclaw"}, setup: jsonSetup, where: ownSettings},
	{id: "minimax", name: "MiniMax Code", commands: []string{"mcode"}, setup: jsonSetup, where: ownSettings},
	{id: "deepseek", name: "DeepSeek Harness", commands: []string{"dsh-tui", "dst"}, arguments: []string{"."}, setup: jsonSetup, where: ownSettings},
	{id: "trae", name: "Trae", commands: []string{"traecli"}, setup: jsonSetup, where: ownSettings},
	{id: "ante", name: "Ante", commands: []string{"ante"}, setup: jsonSetup, where: ownSettings},
	{id: "prime-agent", name: "Prime Agent", commands: []string{"prime-agent"}, setup: jsonSetup, where: ownSettings},
	{id: "codebuff", name: "Codebuff", commands: []string{"codebuff"}, setup: jsonSetup, where: ownSettings},
	{id: "freebuff", name: "Freebuff", commands: []string{"freebuff"}, setup: jsonSetup, where: ownSettings},
	{id: "jcode", name: "jcode", commands: []string{"jcode"}, setup: jsonSetup, where: ownSettings},
	{id: "reasonix", name: "Reasonix", commands: []string{"reasonix"}, setup: jsonSetup, where: ownSettings},
	{id: "aider", name: "Aider", commands: []string{"aider"}, setup: jsonSetup, where: ownSettings},
}

// find returns the executable of the agent, empty when it is not installed.
func (a spec) find() string {
	if a.id == "claude" { // the npm shim would mangle its inline JSON
		return milk.NativeClaude(exec.LookPath)
	}
	for _, command := range a.commands {
		if path, err := exec.LookPath(command); err == nil {
			return path
		}
	}
	return ""
}
