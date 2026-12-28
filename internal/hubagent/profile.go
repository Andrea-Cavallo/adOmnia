package hubagent

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// Profile is what an agent may do in its folder. Only a CLI with an entry in controls can be held to one.
type Profile string

const (
	// ProfileRead lets the agent read; edits and commands are off.
	ProfileRead Profile = "read"
	// ProfileWrite lets it edit files in its folder; every command asks first.
	ProfileWrite Profile = "write"
	// ProfileFull runs edits and commands without asking.
	ProfileFull Profile = "full"
	// ProfileOwn leaves files and shell to the CLI's own configuration, because adOmnia cannot enforce
	// them there. The adOmnia tools stay read-only.
	ProfileOwn Profile = "own"
)

// Launch asks for an agent of the Agent Workspace.
type Launch struct {
	Agent    string  `json:"agent"`
	Folder   string  `json:"folder"`
	Profile  Profile `json:"profile"`
	Model    string  `json:"model"`
	LocalURL string  `json:"localUrl"` // OpenAI-compatible loopback server; empty for the CLI's own provider
	// Deny turns adOmnia tool groups off, whatever the profile: see adomniacli.ToolGroups.
	Deny []string `json:"deny"`
	// Conversation is the id a CLI with Resumes keeps; Resume continues it instead of creating it.
	Conversation string `json:"conversation"`
	Resume       bool   `json:"resume"`
	// Identity names the agent to `adomnia mcp`, which reports its activity under it.
	Identity string `json:"identity"`
	// others are the MCP servers of the user's own configuration: the profile does not hold them, so they
	// stay off for this agent.
	others []string
}

// Abilities says what the Agent Workspace may offer for a CLI.
type Abilities struct {
	Profiles []Profile `json:"profiles"`
	Model    bool      `json:"model"`
	Local    bool      `json:"local"`
	Resumes  bool      `json:"resumes"`
}

type control struct {
	Abilities
	apply func(plan *Plan, launch Launch) error
}

// controls are the CLIs whose flags were checked to enforce a profile. Codex has no ProfileWrite: its
// sandbox confines commands but cannot make every one of them ask.
var controls = map[string]control{
	"claude":   {Abilities{Profiles: []Profile{ProfileRead, ProfileWrite, ProfileFull}, Model: true, Resumes: true}, controlClaude},
	"codex":    {Abilities{Profiles: []Profile{ProfileRead, ProfileFull}, Model: true, Local: true}, controlCodex},
	"opencode": {Abilities{Profiles: []Profile{ProfileRead, ProfileWrite, ProfileFull}, Model: true, Local: true}, controlOpenCode},
}

var (
	modelPattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,159}$`)
	conversationPattern = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	localPattern        = regexp.MustCompile(`^http://(127\.0\.0\.1|localhost|\[::1\])(:\d{1,5})?(/v1)?/?$`)
)

// AbilitiesOf returns what agentID supports; a CLI without controls only has ProfileOwn.
func AbilitiesOf(agentID string) Abilities {
	if known, ok := controls[agentID]; ok {
		return known.Abilities
	}
	return Abilities{Profiles: []Profile{ProfileOwn}}
}

// NewLaunchPlan plans an agent held to launch.Profile. It fails when the CLI cannot guarantee it.
func NewLaunchPlan(launch Launch, adomnia, sessionFolder string) (Plan, error) {
	if err := launch.Validate(); err != nil {
		return Plan{}, err
	}
	index := slices.IndexFunc(specs, func(agent spec) bool { return agent.id == launch.Agent })
	if index < 0 {
		return Plan{}, fmt.Errorf("unknown agent %q", launch.Agent)
	}
	executable := specs[index].find()
	if executable == "" {
		return Plan{}, fmt.Errorf("%s is not installed or not on PATH", specs[index].name)
	}
	if list, ok := otherServers[launch.Agent]; ok {
		var err error
		if launch.others, err = list(executable, launch.Folder); err != nil {
			return Plan{}, fmt.Errorf("%s did not list its MCP servers, so its permissions cannot be guaranteed: %w", specs[index].name, err)
		}
	}
	return specs[index].launchPlan(launch, executable, adomnia, sessionFolder)
}

// Validate reports a launch its CLI cannot honour; it does not look for the executable.
func (l Launch) Validate() error {
	abilities := AbilitiesOf(l.Agent)
	switch {
	case !slices.Contains(abilities.Profiles, l.Profile):
		return fmt.Errorf("this agent cannot guarantee the %q profile", l.Profile)
	case l.Model != "" && (!abilities.Model || !modelPattern.MatchString(l.Model)):
		return errors.New("this agent cannot use that model name")
	case l.LocalURL != "" && !abilities.Local:
		return errors.New("this agent cannot use a local model server")
	case l.LocalURL != "" && !localPattern.MatchString(l.LocalURL):
		return errors.New("a local model server must be a loopback address, such as http://127.0.0.1:11434/v1")
	case l.LocalURL != "" && l.Model == "":
		return errors.New("choose a model of the local server")
	case l.Conversation != "" && (!abilities.Resumes || !conversationPattern.MatchString(l.Conversation)):
		return errors.New("invalid conversation id")
	}
	return nil
}

func (a spec) launchPlan(launch Launch, executable, adomnia, sessionFolder string) (Plan, error) {
	write := launch.Profile == ProfileWrite || launch.Profile == ProfileFull
	var extra []string
	if len(launch.Deny) > 0 {
		extra = []string{"--deny=" + strings.Join(launch.Deny, "+")}
	}
	if launch.LocalURL != "" {
		extra = append(extra, "--compact")
	}
	if launch.Identity != "" {
		extra = append(extra, "--agent="+launch.Identity)
	}
	plan, err := a.plan(executable, adomnia, launch.Folder, sessionFolder, write, extra...)
	if err != nil {
		return Plan{}, err
	}
	if known, ok := controls[a.id]; ok {
		if err := known.apply(&plan, launch); err != nil {
			return Plan{}, err
		}
	}
	if launch.LocalURL != "" {
		plan.Environment["ADOMNIA_AGENT_LOCAL"] = "1"
	}
	if err := checkBatchArguments(executable, plan.Arguments); err != nil {
		return Plan{}, err
	}
	plan.Command = commandLine(runtime.GOOS, plan)
	return plan, nil
}

// controlClaude: --strict-mcp-config leaves out the user's other MCP servers, which could write too.
func controlClaude(plan *Plan, launch Launch) error {
	plan.Arguments = append(plan.Arguments, "--strict-mcp-config")
	rules := map[string][]string{}
	switch launch.Profile {
	case ProfileRead:
		// The mode is explicit: the user's default could be one that approves by itself.
		plan.Arguments = append(plan.Arguments, "--permission-mode", "default", "--tools", "Read,Grep,Glob", "--allowedTools", "mcp__adomnia")
	case ProfileWrite:
		// An ask rule wins over acceptEdits and over the user's own allow rules.
		rules["ask"] = []string{"Bash", "PowerShell"}
	default:
		rules["allow"] = []string{"Bash", "PowerShell", "mcp__adomnia"}
	}
	if len(rules) > 0 {
		settings, err := json.Marshal(map[string]any{"permissions": rules})
		if err != nil {
			return err
		}
		plan.Arguments = append(plan.Arguments, "--permission-mode", "acceptEdits", "--settings", string(settings))
	}
	if launch.Model != "" {
		plan.Arguments = append(plan.Arguments, "--model", launch.Model)
	}
	if launch.Conversation != "" {
		flag := "--session-id"
		if launch.Resume {
			flag = "--resume"
		}
		plan.Arguments = append(plan.Arguments, flag, launch.Conversation)
	}
	return nil
}

// controlCodex relies on the operating system sandbox: even ProfileFull writes only inside the folder.
func controlCodex(plan *Plan, launch Launch) error {
	sandbox := "read-only"
	if launch.Profile == ProfileFull {
		sandbox = "workspace-write"
	}
	plan.Arguments = append(plan.Arguments, "--sandbox", sandbox, "--ask-for-approval", "never")
	plan.Arguments = append(plan.Arguments, codexWithoutPlugins...)
	for _, name := range launch.others {
		plan.Arguments = append(plan.Arguments, "-c", "mcp_servers."+name+".enabled=false")
	}
	if launch.LocalURL != "" {
		provider := "lmstudio"
		if strings.Contains(launch.LocalURL, ":11434") {
			provider = "ollama"
		}
		plan.Arguments = append(plan.Arguments, "--oss", "--local-provider", provider)
	}
	if launch.Model != "" {
		plan.Arguments = append(plan.Arguments, "--model", launch.Model)
	}
	return nil
}

func controlOpenCode(plan *Plan, launch Launch) error {
	const variable = "OPENCODE_CONFIG_CONTENT"
	config := map[string]any{}
	if err := json.Unmarshal([]byte(plan.Environment[variable]), &config); err != nil {
		return fmt.Errorf("OpenCode configuration: %w", err)
	}
	effects := map[Profile][2]string{ProfileRead: {"deny", "deny"}, ProfileWrite: {"allow", "ask"}, ProfileFull: {"allow", "allow"}}[launch.Profile]
	permission := map[string]string{"edit": effects[0], "bash": effects[1], "external_directory": "deny"}
	config["permission"] = permission
	if servers, ok := config["mcp"].(map[string]any); ok {
		for _, name := range launch.others {
			// OpenCode ignores an override without type and command.
			servers[name] = map[string]any{"type": "local", "command": []string{"off"}, "enabled": false}
		}
	}
	if launch.Model != "" {
		config["model"] = launch.Model
	}
	if launch.LocalURL != "" {
		// The catalog of the skills installed for other CLIs alone can exceed the context of a local model.
		plan.Environment["OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"] = "1"
		plan.Environment["OPENCODE_DISABLE_EXTERNAL_SKILLS"] = "1"
		// Plain tools: small models loop on the code OpenCode asks them to write to reach an MCP server
		// (its "execute" tool) and never get to edit the file.
		permission["execute"] = "deny"
		if servers, ok := config["mcp"].(map[string]any); ok {
			if adomnia, ok := servers["adomnia"].(map[string]any); ok {
				adomnia["codemode"] = false
			}
		}
		config["model"] = "adomnia-local/" + launch.Model
		// Only the local server: otherwise OpenCode first waits for its own cloud, which never answers offline.
		config["enabled_providers"] = []string{"adomnia-local"}
		// The title would keep the only model busy while the real request waits.
		config["agent"] = map[string]any{"title": map[string]bool{"disable": true}}
		config["provider"] = map[string]any{"adomnia-local": map[string]any{
			"npm": "@ai-sdk/openai-compatible", "name": "Local", "options": map[string]any{"baseURL": launch.LocalURL, "timeout": false},
			"models": map[string]any{launch.Model: map[string]string{"name": launch.Model}},
		}}
	}
	data, err := json.Marshal(config, json.Deterministic(true))
	if err != nil {
		return err
	}
	plan.Config, plan.Environment[variable] = string(data), string(data)
	return nil
}
