package main

import (
	"context"
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/acpagents"
	"github.com/Andrea-Cavallo/adOmnia/internal/milk"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// ACPAgents runs the agent CLIs that speak ACP natively (OpenCode, Mistral Vibe, …), one shared host each.
type ACPAgents struct{ managers map[string]*milk.Manager }

func NewACPAgents() *ACPAgents {
	managers := make(map[string]*milk.Manager, len(acpagents.Specs))
	for _, spec := range acpagents.Specs {
		manager := milk.NewAgentManager(milk.NewSettingsStoreFile(dataDir(), "acp-"+spec.ID+".json"), spec.Agent())
		manager.SetProjectPermissions(projectPermissions().Rules)
		managers[spec.ID] = manager
	}
	return &ACPAgents{managers: managers}
}

func (a *ACPAgents) manager(id string) (*milk.Manager, error) {
	if manager, ok := a.managers[id]; ok {
		return manager, nil
	}
	return nil, fmt.Errorf("unknown agent %q", id)
}

func (a *ACPAgents) attachDesktop(desktop *application.App) {
	for _, manager := range a.managers {
		manager.SetEmitter(func(event string, payload any) { desktop.Event.Emit(event, payload) })
	}
}

func (a *ACPAgents) setTurnObserver(observer milk.TurnObserver) {
	for _, manager := range a.managers {
		manager.SetTurnObserver(observer)
	}
}

func (a *ACPAgents) ServiceStartup(context.Context, application.ServiceOptions) error {
	for _, manager := range a.managers {
		go func() { _ = manager.Start() }() // a disabled agent only reports its state
	}
	return nil
}

func (a *ACPAgents) ServiceShutdown() error {
	for _, manager := range a.managers {
		manager.Shutdown()
	}
	return nil
}

func (a *ACPAgents) Status(id string) (milk.Status, error) {
	manager, err := a.manager(id)
	if err != nil {
		return milk.Status{}, err
	}
	return manager.Status(), nil
}

func (a *ACPAgents) Settings(id string) (milk.Settings, error) {
	manager, err := a.manager(id)
	if err != nil {
		return milk.Settings{}, err
	}
	return manager.Settings(), nil
}

func (a *ACPAgents) SaveSettings(id string, settings milk.Settings) (milk.Settings, error) {
	manager, err := a.manager(id)
	if err != nil {
		return milk.Settings{}, err
	}
	return manager.SaveSettings(settings)
}

func (a *ACPAgents) Restart(id string) error {
	manager, err := a.manager(id)
	if err != nil {
		return err
	}
	return manager.Restart()
}

func (a *ACPAgents) SetActiveWorkspace(id, root string) error {
	manager, err := a.manager(id)
	if err != nil {
		return err
	}
	manager.SetActiveWorkspace(root)
	return nil
}

func (a *ACPAgents) SessionControls(id, root string) (milk.SessionControls, error) {
	manager, err := a.manager(id)
	if err != nil {
		return milk.SessionControls{}, err
	}
	return manager.SessionControls(root)
}

func (a *ACPAgents) SetSessionControl(ctx context.Context, id, root, control string, value any) (milk.SessionControls, error) {
	manager, err := a.manager(id)
	if err != nil {
		return milk.SessionControls{}, err
	}
	return manager.SetSessionControl(ctx, root, control, value)
}

func (a *ACPAgents) Prompt(ctx context.Context, id string, request milk.PromptRequest) (milk.PromptResponse, error) {
	manager, err := a.manager(id)
	if err != nil {
		return milk.PromptResponse{}, err
	}
	return manager.Prompt(ctx, request)
}

func (a *ACPAgents) ResetSession(id, root string) error {
	manager, err := a.manager(id)
	if err != nil {
		return err
	}
	manager.ResetSession(root)
	return nil
}

func (a *ACPAgents) CancelPrompt(id, token string) error {
	manager, err := a.manager(id)
	if err != nil {
		return err
	}
	manager.CancelPrompt(token)
	return nil
}

func (a *ACPAgents) RespondPermission(id, permission string, allow bool) error {
	manager, err := a.manager(id)
	if err != nil {
		return err
	}
	manager.RespondPermission(permission, allow)
	return nil
}

// RespondPermissionChoice risponde con l'opzione esatta scelta (anche allow_always/reject_always).
func (a *ACPAgents) RespondPermissionChoice(id, permission, optionID string) error {
	manager, err := a.manager(id)
	if err != nil {
		return err
	}
	manager.RespondPermissionChoice(permission, optionID)
	return nil
}

// RespondElicitation risponde a una domanda dell'agente (accept con i valori, decline, cancel).
func (a *ACPAgents) RespondElicitation(id, requestID, action string, content map[string]any) error {
	manager, err := a.manager(id)
	if err != nil {
		return err
	}
	manager.RespondElicitation(requestID, action, content)
	return nil
}

// Steer aggiunge un messaggio al turno in corso, se l'agente lo permette.
func (a *ACPAgents) Steer(ctx context.Context, id, token, message string) error {
	manager, err := a.manager(id)
	if err != nil {
		return err
	}
	return manager.Steer(ctx, token, message)
}
