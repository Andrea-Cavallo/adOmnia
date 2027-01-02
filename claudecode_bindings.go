package main

import (
	"context"

	"github.com/Andrea-Cavallo/adOmnia/internal/claudecode"
	"github.com/Andrea-Cavallo/adOmnia/internal/milk"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// ClaudeCode espone a React Claude Code come agente ACP di Code Studio. Il client è
// quello di milk (internal/milk); internal/claudecode dice solo come avviarlo.
type ClaudeCode struct {
	manager *milk.Manager
}

// NewClaudeCode crea il servizio; l'adapter parte solo con ServiceStartup se attivo.
func NewClaudeCode() *ClaudeCode {
	manager := milk.NewAgentManager(milk.NewSettingsStoreFile(dataDir(), "claude-code.json"), claudecode.Agent())
	manager.SetMCPServers(milk.NewMCPServerStore(dataDir()).Load)
	manager.SetProjectPermissions(projectPermissions().Rules)
	return &ClaudeCode{manager: manager}
}

func (c *ClaudeCode) attachDesktop(desktop *application.App) {
	c.manager.SetEmitter(func(event string, payload any) { desktop.Event.Emit(event, payload) })
}

// ServiceStartup avvia Claude Code solo se l'utente lo ha attivato.
func (c *ClaudeCode) ServiceStartup(context.Context, application.ServiceOptions) error {
	go func() { _ = c.manager.Start() }()
	return nil
}

// ServiceShutdown chiude l'adapter senza lasciare processi orfani.
func (c *ClaudeCode) ServiceShutdown() error {
	c.manager.Shutdown()
	return nil
}

// Status restituisce lo stato corrente dell'integrazione.
func (c *ClaudeCode) Status() milk.Status { return c.manager.Status() }

func (c *ClaudeCode) SessionControls(root string) (milk.SessionControls, error) {
	return c.manager.SessionControls(root)
}
func (c *ClaudeCode) SetSessionControl(ctx context.Context, root, id string, value any) (milk.SessionControls, error) {
	return c.manager.SetSessionControl(ctx, root, id, value)
}

// Settings restituisce la configurazione. Mai credenziali.
func (c *ClaudeCode) Settings() milk.Settings { return c.manager.Settings() }

// SaveSettings valida, salva e applica la configurazione.
func (c *ClaudeCode) SaveSettings(settings milk.Settings) (milk.Settings, error) {
	return c.manager.SaveSettings(settings)
}

// Restart riavvia l'adapter azzerando il contatore dei crash.
func (c *ClaudeCode) Restart() error { return c.manager.Restart() }

// Log restituisce le ultime righe di log dell'adapter.
func (c *ClaudeCode) Log() []string { return c.manager.Log() }

// SetActiveWorkspace comunica il progetto attivo in Code Studio.
func (c *ClaudeCode) SetActiveWorkspace(root string) { c.manager.SetActiveWorkspace(root) }

// Prompt invia un turno di chat. I delta arrivano come evento claude.chat.
func (c *ClaudeCode) Prompt(ctx context.Context, request milk.PromptRequest) (milk.PromptResponse, error) {
	return c.manager.Prompt(ctx, request)
}

// ResetSession fa ripartire da zero la conversazione di un progetto.
func (c *ClaudeCode) ResetSession(root string) { c.manager.ResetSession(root) }

// CancelPrompt interrompe il turno individuando la sessione dal token.
func (c *ClaudeCode) CancelPrompt(token string) { c.manager.CancelPrompt(token) }

// RespondPermission risponde a una richiesta di autorizzazione tool.
func (c *ClaudeCode) RespondPermission(requestID string, allow bool) {
	c.manager.RespondPermission(requestID, allow)
}

// RespondPermissionChoice risponde con l'opzione esatta scelta (anche allow_always/reject_always).
func (c *ClaudeCode) RespondPermissionChoice(requestID, optionID string) {
	c.manager.RespondPermissionChoice(requestID, optionID)
}

// Inspect mostra quale backend (account, API key, Bedrock, Vertex, Foundry, gateway) e quale
// modello Claude Code userà nel progetto root, letti dai suoi settings. Mai i valori dei segreti.
func (c *ClaudeCode) Inspect(root string) claudecode.Config {
	return claudecode.Inspect(root, c.manager.Settings().IgnoreAPIKey)
}

// Diagnose controlla adapter, tool locali, rete npm e identità Bedrock senza esporre segreti.
func (c *ClaudeCode) Diagnose(ctx context.Context, root string) claudecode.Diagnosis {
	return claudecode.Diagnose(ctx, root, c.manager.Settings(), c.manager.Log())
}

// InstallAdapter installa l'adapter solo dopo il click esplicito dell'utente.
func (c *ClaudeCode) InstallAdapter(ctx context.Context) (milk.Status, error) {
	path, err := claudecode.InstallAdapter(ctx)
	if err != nil {
		return c.manager.Status(), err
	}
	settings := c.manager.Settings()
	settings.BinaryPath, settings.Enabled = path, true
	if _, err := c.manager.SaveSettings(settings); err != nil {
		return c.manager.Status(), err
	}
	return c.manager.Status(), nil
}

// RespondElicitation risponde a una domanda dell'agente (accept con i valori, decline, cancel).
func (c *ClaudeCode) RespondElicitation(requestID, action string, content map[string]any) {
	c.manager.RespondElicitation(requestID, action, content)
}

// Steer aggiunge un messaggio al turno in corso, se l'agente lo permette.
func (c *ClaudeCode) Steer(ctx context.Context, token, message string) error {
	return c.manager.Steer(ctx, token, message)
}
