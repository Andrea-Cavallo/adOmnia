package main

import (
	"context"
	"errors"

	"github.com/Andrea-Cavallo/adOmnia/internal/agentmode"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// AgentMode is the thin Wails facade for the owned internal agent runtime.
// The composition root constructs, registers and attaches this service directly;
// no fields or methods are added to App.
type AgentMode struct {
	service *agentmode.Service
}

// AgentModeConfig is the root wiring contract for the internal runtime.
type AgentModeConfig struct {
	Provider agentmode.Provider
	History  *agentmode.History
	Tools    agentmode.ReadOnlyToolBridge
	Secrets  []string
	Emit     agentmode.EventEmitter
}

// NewAgentMode constructs an independent agent-mode service.
func NewAgentMode(config AgentModeConfig) *AgentMode {
	return &AgentMode{service: agentmode.NewService(agentmode.ServiceConfig{
		Provider: config.Provider, History: config.History, Tools: config.Tools,
		Secrets: config.Secrets, Emit: config.Emit,
	})}
}

func (a *AgentMode) ready() (*agentmode.Service, error) {
	if a == nil || a.service == nil {
		return nil, errors.New("agent mode service is not initialized")
	}
	return a.service, nil
}

// attachDesktop connects the service event stream to Wails. The parent calls it
// after application.New and before StartTurn, matching the other desktop services.
func (a *AgentMode) attachDesktop(desktop *application.App) error {
	service, err := a.ready()
	if err != nil {
		return err
	}
	if desktop == nil {
		return errors.New("desktop application is required")
	}
	service.SetEventEmitter(func(event string, payload any) {
		desktop.Event.Emit(event, payload)
	})
	return nil
}

// CreateThread starts a local agent history thread.
func (a *AgentMode) CreateThread(thread agentmode.Thread) (agentmode.Thread, error) {
	service, err := a.ready()
	if err != nil {
		return agentmode.Thread{}, err
	}
	return service.CreateThread(thread)
}

// StartTurn starts asynchronous work and returns its chatId and turnId.
// Cancellation is explicit through CancelTurn or ServiceShutdown.
func (a *AgentMode) StartTurn(request agentmode.TurnRequest) (agentmode.TurnHandle, error) {
	service, err := a.ready()
	if err != nil {
		return agentmode.TurnHandle{}, err
	}
	return service.StartTurn(context.Background(), request)
}

// CancelTurn stops the active turn in the exact workspace and thread scope.
func (a *AgentMode) CancelTurn(ref agentmode.ThreadRef) bool {
	service, err := a.ready()
	if err != nil {
		return false
	}
	return service.CancelTurn(ref)
}

// ResolveApproval allows or rejects one pending scoped tool call.
func (a *AgentMode) ResolveApproval(ref agentmode.ThreadRef, turnID, toolUseID string, decision agentmode.ApprovalDecision) error {
	service, err := a.ready()
	if err != nil {
		return err
	}
	return service.ResolveApproval(ref, turnID, toolUseID, decision)
}

// PendingApprovals lists decisions waiting in one workspace scope.
func (a *AgentMode) PendingApprovals(scope agentmode.ThreadScope) ([]agentmode.PendingApproval, error) {
	service, err := a.ready()
	if err != nil {
		return nil, err
	}
	return service.PendingApprovals(scope)
}

// ListThreads lists local thread summaries in one workspace scope.
func (a *AgentMode) ListThreads(scope agentmode.ThreadScope) ([]agentmode.ThreadSummary, error) {
	service, err := a.ready()
	if err != nil {
		return nil, err
	}
	return service.Threads(scope)
}

// GetThread loads one scope-checked thread.
func (a *AgentMode) GetThread(ref agentmode.ThreadRef) (agentmode.Thread, error) {
	service, err := a.ready()
	if err != nil {
		return agentmode.Thread{}, err
	}
	return service.Thread(ref)
}

// GetTurns loads one scope-checked thread's turns.
func (a *AgentMode) GetTurns(ref agentmode.ThreadRef) ([]agentmode.Turn, error) {
	service, err := a.ready()
	if err != nil {
		return nil, err
	}
	return service.Turns(ref)
}

// RenameThread changes a local thread title.
func (a *AgentMode) RenameThread(ref agentmode.ThreadRef, title string) (agentmode.Thread, error) {
	service, err := a.ready()
	if err != nil {
		return agentmode.Thread{}, err
	}
	return service.RenameThread(ref, title)
}

// RemoveThread deletes local history when no turn is active.
func (a *AgentMode) RemoveThread(ref agentmode.ThreadRef) error {
	service, err := a.ready()
	if err != nil {
		return err
	}
	return service.RemoveThread(ref)
}

// ServiceShutdown cancels work, closes adapters and waits for owned workers.
func (a *AgentMode) ServiceShutdown() error {
	if a == nil || a.service == nil {
		return nil
	}
	return a.service.Shutdown()
}
