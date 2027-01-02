package main

import (
	"context"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/milk"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Milk espone a React l'integrazione milk di Code Studio. La logica vive in internal/milk.
type Milk struct {
	manager    *milk.Manager
	mcpServers *milk.MCPServerStore
}

// projectPermissions sono le regole di permesso per progetto, condivise da milk, Claude Code e Pi.
var projectPermissions = sync.OnceValue(func() *milk.ProjectPermissionStore { return milk.NewProjectPermissionStore(dataDir()) })

// ProjectPermissionRules restituisce le regole di permesso del progetto (valgono per ogni agente).
func (m *Milk) ProjectPermissionRules(root string) map[string]string {
	return projectPermissions().Rules(root)
}

// SaveProjectPermissionRules salva le regole del progetto; valgono dalla prossima richiesta di permesso.
func (m *Milk) SaveProjectPermissionRules(root string, rules map[string]string) (map[string]string, error) {
	return projectPermissions().Save(root, rules)
}

// NewMilk crea il servizio; il processo `milk serve --acp` parte solo con ServiceStartup.
func NewMilk() *Milk {
	store := milk.NewMCPServerStore(dataDir())
	manager := milk.NewManager(milk.NewSettingsStore(dataDir()))
	manager.SetMCPServers(store.Load)
	manager.SetProjectPermissions(projectPermissions().Rules)
	return &Milk{manager: manager, mcpServers: store}
}

// MCPServers restituisce i context server passati a ogni agente ACP.
func (m *Milk) MCPServers() []milk.MCPServer { return m.mcpServers.Load() }

// SaveMCPServers valida e salva i context server condivisi (valgono dalla prossima sessione).
func (m *Milk) SaveMCPServers(servers []milk.MCPServer) ([]milk.MCPServer, error) {
	return m.mcpServers.Save(servers)
}

func (m *Milk) attachDesktop(desktop *application.App) {
	m.manager.SetEmitter(func(event string, payload any) { desktop.Event.Emit(event, payload) })
}

// ServiceStartup avvia milk solo se l'utente lo ha attivato.
func (m *Milk) ServiceStartup(context.Context, application.ServiceOptions) error {
	go func() { _ = m.manager.Start() }()
	return nil
}

// ServiceShutdown chiude il processo milk senza lasciare processi orfani.
func (m *Milk) ServiceShutdown() error {
	m.manager.Shutdown()
	return nil
}

// Status restituisce lo stato corrente dell'integrazione.
func (m *Milk) Status() milk.Status { return m.manager.Status() }

func (m *Milk) SessionControls(root string) (milk.SessionControls, error) {
	return m.manager.SessionControls(root)
}
func (m *Milk) SetSessionControl(ctx context.Context, root, id string, value any) (milk.SessionControls, error) {
	return m.manager.SetSessionControl(ctx, root, id, value)
}

// Settings restituisce la configurazione. Mai credenziali.
func (m *Milk) Settings() milk.Settings { return m.manager.Settings() }

// SaveSettings valida, salva e applica la configurazione.
func (m *Milk) SaveSettings(settings milk.Settings) (milk.Settings, error) {
	return m.manager.SaveSettings(settings)
}

// Install scarica e installa l'ultima release di milk dal repo upstream.
func (m *Milk) Install(ctx context.Context) (milk.Status, error) { return m.manager.Install(ctx) }

// Restart riavvia il processo azzerando il contatore dei crash.
func (m *Milk) Restart() error { return m.manager.Restart() }

// Log restituisce le ultime righe di log del processo.
func (m *Milk) Log() []string { return m.manager.Log() }

// SetActiveWorkspace comunica il progetto attivo in Code Studio.
func (m *Milk) SetActiveWorkspace(root string) { m.manager.SetActiveWorkspace(root) }

// Prompt invia un turno di chat. I delta arrivano come evento milk.chat.
func (m *Milk) Prompt(ctx context.Context, request milk.PromptRequest) (milk.PromptResponse, error) {
	return m.manager.Prompt(ctx, request)
}

// ResetSession fa ripartire da zero la conversazione milk di un progetto.
func (m *Milk) ResetSession(root string) { m.manager.ResetSession(root) }

// ListSessions elenca le sessioni salvate dell'agente per una cartella
// (session/list): id, titolo e ultimo uso.
func (m *Milk) ListSessions(root string) ([]milk.SessionSummary, error) {
	return m.manager.ListSessions(root)
}

// ResumeSession riprende una sessione salvata (session/resume con replay) e ne
// restituisce lo storico: la sessione diventa la chat della cartella.
func (m *Milk) ResumeSession(root, sessionID string) ([]milk.HistoryMessage, error) {
	return m.manager.ResumeSession(root, sessionID)
}

// DeleteSession elimina una sessione salvata dell'agente (session/delete).
func (m *Milk) DeleteSession(sessionID string) error { return m.manager.DeleteSession(sessionID) }

// CancelSession interrompe il turno in corso su una sessione.
func (m *Milk) CancelSession(sessionID string) { m.manager.CancelSession(sessionID) }

// CancelPrompt interrompe il turno individuando la sessione dal token.
func (m *Milk) CancelPrompt(token string) { m.manager.CancelPrompt(token) }

// RespondPermission risponde a una richiesta di autorizzazione tool.
func (m *Milk) RespondPermission(requestID string, allow bool) {
	m.manager.RespondPermission(requestID, allow)
}

// RespondPermissionChoice risponde con l'opzione esatta scelta (anche allow_always/reject_always).
func (m *Milk) RespondPermissionChoice(requestID, optionID string) {
	m.manager.RespondPermissionChoice(requestID, optionID)
}

// Agents restituisce gli agenti di milk e i provider con una chiave nell'env (mai i valori).
func (m *Milk) Agents() (milk.AgentsInfo, error) { return milk.Agents() }

// UseProvider aggiunge al config di milk l'agente di un provider rilevato nell'env e lo
// assegna al ruolo (primary | escalation). milk applica i ruoli all'avvio del processo:
// quando il config cambia il processo riparte prima di rispondere, così il turno dopo
// arriva già all'agente scelto (il config reload di milk non riallinea i runner).
func (m *Milk) UseProvider(id, role string) (milk.AgentsInfo, error) {
	changed, err := milk.UseProvider(id, role)
	if err != nil {
		return milk.AgentsInfo{}, err
	}
	if changed && m.manager.Settings().Enabled {
		if err := m.manager.Restart(); err != nil {
			return milk.AgentsInfo{}, err
		}
	}
	return milk.Agents()
}

// RespondElicitation risponde a una domanda dell'agente (accept con i valori, decline, cancel).
func (m *Milk) RespondElicitation(requestID, action string, content map[string]any) {
	m.manager.RespondElicitation(requestID, action, content)
}
