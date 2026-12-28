package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/hubagent"
)

// HubAgent runs the user's own agent CLI in the Hub terminal, connected to `adomnia mcp`. Input, resize
// and close go through the terminal methods of GoIDE, which address a terminal by id.
type HubAgent struct {
	service *codestudio.Service
	mu      sync.Mutex
	plans   map[codestudio.TerminalID]hubagent.Plan
}

func NewHubAgent(ide *GoIDE) *HubAgent {
	return &HubAgent{service: ide.service, plans: map[codestudio.TerminalID]hubagent.Plan{}}
}

// Agents lists the supported CLIs and where they were found.
func (h *HubAgent) Agents() []hubagent.Agent { return hubagent.Detect() }

// Preview returns the plan Open would run for the same request, without starting anything.
func (h *HubAgent) Preview(request hubagent.Request) (hubagent.Plan, error) {
	workspace, err := h.workspace(request.SessionID)
	if err != nil {
		return hubagent.Plan{}, err
	}
	adomnia, err := currentExecutable()
	if err != nil {
		return hubagent.Plan{}, err
	}
	return hubagent.NewPlan(request.Agent, adomnia, workspace, filepath.Join(dataDir(), "hub-agent-sessions"), request.Write)
}

// Open starts the agent in a new Hub terminal.
func (h *HubAgent) Open(request hubagent.Request) (hubagent.Session, error) {
	plan, err := h.Preview(request)
	if err != nil {
		return hubagent.Session{}, err
	}
	// Held across the start: List never sees a terminal without its plan.
	h.mu.Lock()
	defer h.mu.Unlock()
	terminal, err := h.service.OpenHubTerminal(codestudio.TerminalRequest{
		Name: plan.Name, Shell: plan.Executable, ShellArguments: plan.Arguments,
		WorkingDirectory: plan.Workspace, Columns: request.Columns, Rows: request.Rows,
	}, plan.Environ())
	if err != nil {
		return hubagent.Session{}, fmt.Errorf("%s did not start: %w", plan.Name, err)
	}
	h.plans[terminal.ID] = plan
	return hubagent.Session{Terminal: terminal, Plan: plan}, nil
}

// List returns the Hub's agent terminals, oldest first, so the Hub reattaches when it is shown again.
func (h *HubAgent) List() []hubagent.Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	terminals := h.service.ListHubTerminals()
	slices.SortFunc(terminals, func(a, b codestudio.TerminalSession) int { return a.StartedAt.Compare(b.StartedAt) })
	sessions := make([]hubagent.Session, 0, len(terminals))
	open := make(map[codestudio.TerminalID]hubagent.Plan, len(terminals))
	for _, terminal := range terminals {
		open[terminal.ID] = h.plans[terminal.ID]
		sessions = append(sessions, hubagent.Session{Terminal: terminal, Plan: open[terminal.ID]})
	}
	h.plans = open // drops the plans of closed terminals
	return sessions
}

func (h *HubAgent) workspace(sessionID string) (string, error) {
	if sessionID != "" {
		return h.service.AuthorizedProjectRoot(sessionID)
	}
	folder := filepath.Join(dataDir(), "hub-agent")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", errors.Join(errors.New("the agent folder could not be created"), err)
	}
	return folder, nil
}

func currentExecutable() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		return resolved, nil
	}
	return executable, nil
}
