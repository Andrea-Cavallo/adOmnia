package main

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/Andrea-Cavallo/adOmnia/internal/agentspace"
	"github.com/Andrea-Cavallo/adOmnia/internal/hubagent"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agentcontrol"
	"github.com/Andrea-Cavallo/adOmnia/internal/panelwindow"
)

const (
	// EventAgentSpaceChanged tells every window that the agents of a session changed.
	EventAgentSpaceChanged = "agentspace:changed"
	// EventAgentSpaceActivity carries one adOmnia tool call of an agent.
	EventAgentSpaceActivity = "agentspace:activity"
)

// AgentSpace is the Agent Workspace: projects, named sessions and their parallel agents. Input and resize
// go through the terminal methods of GoIDE.
type AgentSpace struct {
	gitTrusted func(string) bool
	*agentspace.Manager
	app *App
}

func NewAgentSpace(app *App, ide *GoIDE) *AgentSpace {
	space := &AgentSpace{app: app, gitTrusted: ide.service.Trusted}
	space.Manager = agentspace.NewManager(ide.service, planAgent, func(sessionID string) { space.emit(EventAgentSpaceChanged, sessionID) })
	return space
}

func planAgent(launch hubagent.Launch) (hubagent.Plan, error) {
	adomnia, err := currentExecutable()
	if err != nil {
		return hubagent.Plan{}, err
	}
	return hubagent.NewLaunchPlan(launch, adomnia, filepath.Join(dataDir(), "hub-agent-sessions"))
}

func (a *AgentSpace) emit(name string, data any) {
	if a.app.desktop != nil {
		a.app.desktop.Event.Emit(name, data)
	}
}

// PickFolder authorizes the folder chosen in the native dialog; empty when the user cancels.
func (a *AgentSpace) PickFolder(title string) (string, error) {
	folder, err := a.app.SelectFolder(title)
	if err != nil || folder == "" {
		return "", err
	}
	return agentspace.ApproveFolder(folder)
}

// Abilities says which profiles and options the agent CLI can honour.
func (a *AgentSpace) Abilities(cli string) hubagent.Abilities { return hubagent.AbilitiesOf(cli) }

// OpenAgentWindow shows an agent's terminal or activity in its own window; place is a saved position or zero.
func (a *AgentSpace) OpenAgentWindow(sessionID, title string, place panelwindow.AgentWindow) error {
	if a.app.panelWindows == nil {
		return errors.New("desktop runtime is not initialized")
	}
	return a.app.panelWindows.OpenAgent(sessionID, title, place)
}

// CloseAgentWindow closes only the view: the agent keeps running.
func (a *AgentSpace) CloseAgentWindow(agentID string, view panelwindow.AgentView) {
	if key, err := panelwindow.AgentWindowKey(agentID, view); err == nil && a.app.panelWindows != nil {
		a.app.panelWindows.Close(key)
	}
}

// AgentWindows lists the open windows of these agents, to save where they are.
func (a *AgentSpace) AgentWindows(agents []string) []panelwindow.AgentWindow {
	if a.app.panelWindows == nil {
		return []panelwindow.AgentWindow{}
	}
	return a.app.panelWindows.AgentWindows(agents)
}

func (a *AgentSpace) operations() map[string]agentcontrol.Operation {
	return map[string]agentcontrol.Operation{
		"agent_activity": agentcontrol.Typed(func(_ context.Context, _ string, reported agentspace.ReportedActivity) (any, error) {
			if reported.ID == "" || reported.Phase == "" {
				return nil, errors.New("id and phase are required")
			}
			activity, err := a.Record(reported)
			if err != nil {
				return nil, err
			}
			a.emit(EventAgentSpaceActivity, activity)
			return map[string]any{"ok": true}, nil
		}),
	}
}
