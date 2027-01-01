// Package acpagents lists the coding-agent CLIs that speak ACP on stdio natively, so Code Studio can chat
// with them through the shared milk host with no adapter of its own. Pi, milk and Claude Code keep their
// own packages: they need a bridge, an installer or a native-binary rule.
package acpagents

import (
	"fmt"
	"os/exec"

	"github.com/Andrea-Cavallo/adOmnia/internal/milk"
)

// Spec is one agent: the executables to look for (preferred first) and the arguments that open its ACP mode.
type Spec struct {
	ID       string
	Name     string
	Commands []string
	Args     []string
	Install  string
}

// Specs is the allowlist: nothing outside it is started from the AI hub. IDs are also the event prefixes
// after "acp-" and the settings file names, so they never change.
var Specs = []Spec{
	{ID: "opencode", Name: "OpenCode", Commands: []string{"opencode"}, Args: []string{"acp"}, Install: "npm install -g opencode-ai"},
	{ID: "vibe", Name: "Mistral Vibe", Commands: []string{"vibe-acp"}, Install: "uv tool install mistral-vibe"},
	{ID: "gemini", Name: "Gemini CLI", Commands: []string{"gemini"}, Args: []string{"--experimental-acp"}, Install: "npm install -g @google/gemini-cli"},
	{ID: "qwen", Name: "Qwen Code", Commands: []string{"qwen"}, Args: []string{"--experimental-acp"}, Install: "npm install -g @qwen-code/qwen-code"},
	{ID: "goose", Name: "Goose", Commands: []string{"goose"}, Args: []string{"acp"}, Install: "see block.github.io/goose"},
	{ID: "kimi", Name: "Kimi CLI", Commands: []string{"kimi", "kimi-code"}, Args: []string{"acp"}, Install: "uv tool install kimi-cli"},
	// Codex has no ACP mode of its own: the open-source codex-acp adapter wraps it and uses the same login.
	{ID: "codex", Name: "Codex", Commands: []string{"codex-acp"}, Install: "npm install -g @zed-industries/codex-acp"},
	{ID: "hermes", Name: "Hermes Agent", Commands: []string{"hermes"}, Args: []string{"acp"}, Install: "pip install 'hermes-agent[acp]'"},
}

// Find returns the spec with this id.
func Find(id string) (Spec, bool) {
	for _, spec := range Specs {
		if spec.ID == id {
			return spec, true
		}
	}
	return Spec{}, false
}

// Agent is the ACP host description: the agent uses its own login and model configuration.
func (s Spec) Agent() milk.Agent {
	return milk.Agent{Name: s.Name, Event: "acp-" + s.ID, Protocol: 1, Resolve: func(settings milk.Settings, _ string) (milk.Launch, error) {
		binary, err := s.binary(settings.BinaryPath, exec.LookPath)
		if err != nil {
			return milk.Launch{}, err
		}
		return milk.Launch{Binary: binary, Args: append([]string{}, s.Args...)}, nil
	}}
}

func (s Spec) binary(custom string, lookPath func(string) (string, error)) (string, error) {
	if custom != "" {
		return custom, nil
	}
	for _, command := range s.Commands {
		if path, err := lookPath(command); err == nil {
			return path, nil
		}
	}
	return "", milk.NotInstalled(fmt.Sprintf("%s is not installed: install it (%s) and restart adOmnia, or choose its executable in the settings", s.Name, s.Install))
}
