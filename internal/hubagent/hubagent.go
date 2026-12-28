// Package hubagent plans the agent CLIs the Hub terminal starts: which ones are installed, and the
// command that connects each to `adomnia mcp` for one session without touching the user's own config.
package hubagent

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/terminal"
)

// Agent is one CLI of the allowlist; Path is empty when it is not installed.
type Agent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	// Connected agents get adOmnia for the session; the others need it in their own configuration.
	Connected bool `json:"connected"`
}

// Plan is exactly what a session runs: the Hub shows it, and Open executes the same value.
type Plan struct {
	Agent     string `json:"agent"`
	Name      string `json:"name"`
	Workspace string `json:"workspace"`
	Write     bool   `json:"write"`
	// Command is the full command line, with the session variables, for the copy panel.
	Command string `json:"command"`
	// Config is the MCP configuration the agent receives or, when it is not Connected, the text to add.
	Config string `json:"config"`
	// Connected is false for an agent that reads MCP servers only from its own configuration.
	Connected bool `json:"connected"`
	// Where the Config goes when not Connected: a file, "terminal" for a command, empty when unknown.
	Where       string            `json:"where"`
	Executable  string            `json:"-"`
	Arguments   []string          `json:"-"`
	Environment map[string]string `json:"-"`
}

// Request starts an agent. SessionID is an open Code Studio project, empty for adOmnia's own agent
// folder. The type lives here, not in the root package: the root models load at startup.
type Request struct {
	Agent     string `json:"agent"`
	SessionID string `json:"sessionId"`
	Write     bool   `json:"write"`
	Columns   int    `json:"columns"`
	Rows      int    `json:"rows"`
}

// Session is an agent terminal with the plan it was started from.
type Session struct {
	Terminal terminal.TerminalSession `json:"terminal"`
	Plan     Plan                     `json:"plan"`
}

// Detect lists the allowlisted agents with the executable found on this machine.
func Detect() []Agent {
	agents := make([]Agent, 0, len(specs))
	for _, agent := range specs {
		agents = append(agents, Agent{ID: agent.id, Name: agent.name, Path: agent.find(), Connected: agent.wire != nil})
	}
	return agents
}

// Locate returns the executable of agentID, empty when it is unknown or not installed.
func Locate(agentID string) string {
	for _, agent := range specs {
		if agent.id == agentID {
			return agent.find()
		}
	}
	return ""
}

// launch is what wiring an agent needs: the MCP server command and adOmnia's folder for session files.
type launch struct {
	server []string
	folder string
}

// NewPlan builds the launch of agentID on workspace. adomnia is this app's executable, which the agent
// starts as its MCP server; without write the server refuses every change. Session files go in folder.
func NewPlan(agentID, adomnia, workspace, folder string, write bool) (Plan, error) {
	for _, agent := range specs {
		if agent.id != agentID {
			continue
		}
		executable := agent.find()
		if executable == "" {
			return Plan{}, fmt.Errorf("%s is not installed or not on PATH", agent.name)
		}
		return agent.plan(executable, adomnia, workspace, folder, write)
	}
	return Plan{}, fmt.Errorf("unknown agent %q", agentID)
}

// plan connects the agent to `adomnia mcp`; extra are more arguments for that server.
func (a spec) plan(executable, adomnia, workspace, folder string, write bool, extra ...string) (Plan, error) {
	access := "--read-only"
	if write {
		access = "--write"
	}
	plan := Plan{Agent: a.id, Name: a.name, Workspace: workspace, Write: write, Executable: executable, Arguments: slices.Clone(a.arguments), Environment: map[string]string{}}
	if a.wire != nil {
		plan.Connected = true
		if err := a.wire(&plan, launch{server: append([]string{adomnia, "mcp", "--workspace", workspace, access}, extra...), folder: folder}); err != nil {
			return Plan{}, err
		}
	} else {
		// Without --workspace: this text stays in the agent's configuration for every project.
		config, err := a.setup(append([]string{adomnia, "mcp", access}, extra...))
		if err != nil {
			return Plan{}, err
		}
		plan.Config, plan.Where = config, a.where
	}
	if err := checkBatchArguments(executable, plan.Arguments); err != nil {
		return Plan{}, err
	}
	plan.Command = commandLine(runtime.GOOS, plan)
	return plan, nil
}

// checkBatchArguments refuses what cmd.exe would interpret when the CLI is an npm .cmd shim.
func checkBatchArguments(executable string, arguments []string) error {
	extension := strings.ToLower(filepath.Ext(executable))
	if extension != ".cmd" && extension != ".bat" {
		return nil
	}
	for _, argument := range arguments {
		if strings.ContainsAny(argument, "&|<>^%!\"\r\n") {
			return fmt.Errorf("the workspace path has characters that %s cannot receive safely; open a folder without & | < > ^ %% ! in its path", filepath.Base(executable))
		}
	}
	return nil
}

// Environ is the environment of the agent: the app's own, a colour terminal and the plan's variables.
func (p Plan) Environ() []string {
	environment := append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	for name, value := range p.Environment {
		environment = append(environment, name+"="+value) // the last value of a name wins
	}
	return environment
}

// commandLine writes the plan for the platform's shell (PowerShell on Windows, POSIX elsewhere).
func commandLine(goos string, plan Plan) string {
	quote := func(text string) string { return shellQuote(goos, text) }
	var line strings.Builder
	for name, value := range plan.Environment {
		if goos == "windows" {
			fmt.Fprintf(&line, "$env:%s = %s\n", name, quote(value))
		} else {
			fmt.Fprintf(&line, "%s=%s ", name, quote(value))
		}
	}
	executable := quote(plan.Executable)
	if goos == "windows" && strings.HasPrefix(executable, "'") {
		executable = "& " + executable
	}
	line.WriteString(executable)
	for _, argument := range plan.Arguments {
		line.WriteString(" " + quote(argument))
	}
	return line.String()
}

// shellQuote quotes text for PowerShell on Windows and a POSIX shell elsewhere.
func shellQuote(goos, text string) string {
	if text != "" && !strings.ContainsAny(text, " \t\r\n'\"`$&|;<>()[]{}*?!#%^=,@") {
		return text
	}
	escaped := `'\''`
	if goos == "windows" {
		escaped = "''"
	}
	return "'" + strings.ReplaceAll(text, "'", escaped) + "'"
}
