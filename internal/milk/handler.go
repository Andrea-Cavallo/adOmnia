package milk

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

// handler riceve notifiche e richieste di milk e le traduce in eventi adOmnia.
type handler struct {
	manager *Manager
}

// HandleNotification elabora session/update e le notifiche estese _milk/*.
func (h *handler) HandleNotification(method string, params jsonv1.RawMessage) {
	switch method {
	case "session/update":
		h.handleSessionUpdate(params)
	case "_milk/route":
		h.handleRoute(params)
	case "_milk/warning":
		h.handleWarning(params)
	case "_milk/notification":
		h.handleNotification(params)
	case "_auth/status_update":
		h.handleAuthStatus(params)
	}
}

// handleUsage registra il modello che ha servito davvero il turno (Claude Code lo mette in _meta).
func (h *handler) handleUsage(update jsonv1.RawMessage) {
	var usage struct {
		Meta struct {
			Model string `json:"_claude/model"`
		} `json:"_meta"`
	}
	if json.Unmarshal(update, &usage) != nil || usage.Meta.Model == "" || usage.Meta.Model == h.manager.Status().Model {
		return
	}
	h.manager.setStatus(func(status *Status) { status.Model = usage.Meta.Model })
}

// handleAuthStatus registra il backend annunciato dall'agente (Claude Code: piano, API key,
// Bedrock/Vertex/Foundry, gateway). Solo etichette: mai email né credenziali.
func (h *handler) handleAuthStatus(params jsonv1.RawMessage) {
	var update struct {
		AuthStatus struct {
			Label  string `json:"label"`
			Detail string `json:"detail"`
		} `json:"authStatus"`
	}
	if json.Unmarshal(params, &update) != nil || update.AuthStatus.Label == "" {
		return
	}
	backend := update.AuthStatus.Label
	if update.AuthStatus.Detail != "" {
		backend += " · " + update.AuthStatus.Detail
	}
	h.manager.setStatus(func(status *Status) { status.Backend = backend })
}

func (h *handler) handleSessionUpdate(params jsonv1.RawMessage) {
	var notification struct {
		SessionID string            `json:"sessionId"`
		Update    jsonv1.RawMessage `json:"update"`
	}
	if json.Unmarshal(params, &notification) != nil {
		return
	}
	var discriminator struct {
		SessionUpdate string `json:"sessionUpdate"`
	}
	if json.Unmarshal(notification.Update, &discriminator) != nil {
		return
	}
	if discriminator.SessionUpdate == "usage_update" {
		h.handleUsage(notification.Update)
		return
	}
	if discriminator.SessionUpdate == "config_option_update" {
		var update struct {
			ConfigOptions []SessionControl `json:"configOptions"`
		}
		if json.Unmarshal(notification.Update, &update) == nil {
			h.manager.mu.Lock()
			if root := h.manager.rootBySession[notification.SessionID]; root != "" && h.manager.scopeBySession[notification.SessionID] == "" {
				h.manager.controls[root] = update.ConfigOptions
			}
			h.manager.mu.Unlock()
		}
		return
	}
	if discriminator.SessionUpdate == "available_commands_update" {
		h.handleCommands(notification.SessionID, notification.Update)
		return
	}
	token := h.manager.tokenForSession(notification.SessionID)
	if token == "" && discriminator.SessionUpdate == "state_update" {
		// milk può avviare un turno da solo quando un background agent finisce:
		// arriva un `running` senza che adOmnia abbia inviato un prompt.
		var update struct {
			State string `json:"state"`
		}
		if json.Unmarshal(notification.Update, &update) == nil && update.State == "running" {
			token = h.manager.beginAmbient(notification.SessionID)
		}
	}
	if token == "" {
		// Nessun turno attivo: o è lo storico che session/new (adozione) o
		// session/resume sta replayando — va raccolto e mostrato — o è rumore
		// senza destinatario e resta droppato come prima.
		h.manager.collectReplay(notification.SessionID, discriminator.SessionUpdate, notification.Update)
		return
	}
	root := h.manager.rootForSession(notification.SessionID)
	switch discriminator.SessionUpdate {
	case "plan", "plan_update":
		var update struct {
			Entries []PlanEntry `json:"entries"`
			Plan    struct {
				Entries []PlanEntry `json:"entries"`
			} `json:"plan"`
		}
		if json.Unmarshal(notification.Update, &update) == nil {
			if discriminator.SessionUpdate == "plan_update" {
				update.Entries = update.Plan.Entries
			}
			h.manager.publish("chat", ChatEvent{Token: token, Root: root, SessionID: notification.SessionID, Kind: "plan", Plan: update.Entries})
		}
	case "state_update":
		var update struct {
			State      string `json:"state"`
			StopReason string `json:"stopReason"`
			Meta       struct {
				// milk 0.7 riassume la decisione di routing alla fine del turno:
				// è l'unico posto dove arriva il nome dell'agente che ha risposto.
				Route struct {
					Agent  string `json:"agent"`
					Target string `json:"target"`
					Reason string `json:"reason"`
				} `json:"milk/route"`
			} `json:"_meta"`
		}
		if json.Unmarshal(notification.Update, &update) != nil {
			return
		}
		if route := update.Meta.Route; route.Agent != "" || route.Target != "" {
			h.manager.publish("chat", ChatEvent{Token: token, Root: root, SessionID: notification.SessionID, Kind: "route", Route: &RouteInfo{Agent: route.Agent, Target: route.Target, Reason: route.Reason}})
		}
		switch update.State {
		case "running":
			h.manager.publish("chat", ChatEvent{Token: token, Root: root, SessionID: notification.SessionID, Kind: "begin"})
		case "idle":
			h.manager.publish("chat", ChatEvent{Token: token, Root: root, SessionID: notification.SessionID, Kind: "end", StopReason: update.StopReason})
			h.manager.endAmbient(notification.SessionID)
		}
	case "agent_message_chunk", "agent_thought_chunk":
		kind := "text"
		if discriminator.SessionUpdate == "agent_thought_chunk" {
			kind = "thought"
		}
		var update struct {
			Content struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(notification.Update, &update) != nil {
			return
		}
		if update.Content.Text != "" {
			h.manager.publish("chat", ChatEvent{Token: token, Root: root, SessionID: notification.SessionID, Kind: kind, Reply: update.Content.Text})
		}
	case "tool_call", "tool_call_update":
		// milk manda name; ACP v1 manda title ("Read `main.go`"), più leggibile.
		var update struct {
			ToolCallID string            `json:"toolCallId"`
			Name       string            `json:"name"`
			Title      string            `json:"title"`
			Status     string            `json:"status"`
			RawOutput  jsonv1.RawMessage `json:"rawOutput"`
		}
		if json.Unmarshal(notification.Update, &update) != nil {
			return
		}
		name := update.Title
		if name == "" {
			name = update.Name
		}
		tool := &ToolUpdate{ToolCallID: update.ToolCallID, Name: name, Status: update.Status, RawOutput: summarizeRaw(update.RawOutput)}
		h.manager.publish("chat", ChatEvent{Token: token, Root: root, SessionID: notification.SessionID, Kind: "tool", Tool: tool})
	case "tool_call_content_chunk":
		var update struct {
			ToolCallID string `json:"toolCallId"`
			Content    struct {
				Type    string `json:"type"`
				Content *struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"content"`
		}
		if json.Unmarshal(notification.Update, &update) != nil {
			return
		}
		output := ""
		if update.Content.Content != nil {
			output = update.Content.Content.Text
		}
		tool := &ToolUpdate{ToolCallID: update.ToolCallID, Status: "in_progress", RawOutput: output}
		h.manager.publish("chat", ChatEvent{Token: token, Root: root, SessionID: notification.SessionID, Kind: "tool", Tool: tool})
	}
}

func (h *handler) handleRoute(params jsonv1.RawMessage) {
	var route struct {
		Agent  string `json:"agent"`
		Target string `json:"target"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(params, &route) != nil {
		return
	}
	token := h.manager.soleToken()
	if token == "" {
		return
	}
	h.manager.publish("chat", ChatEvent{Token: token, Kind: "route", Route: &RouteInfo{Agent: route.Agent, Target: route.Target, Reason: route.Reason}})
}

func (h *handler) handleWarning(params jsonv1.RawMessage) {
	var warning struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(params, &warning) != nil {
		return
	}
	token := h.manager.soleToken()
	if token == "" {
		return
	}
	h.manager.publish("chat", ChatEvent{Token: token, Kind: "warning", Reply: warning.Message})
}

// handleNotification pubblica un toast ADR-0048 (_milk/notification) come evento
// notification: non è legato a un turno, quindi non passa per il thread di chat.
func (h *handler) handleNotification(params jsonv1.RawMessage) {
	var toast struct {
		Severity    string `json:"severity"`
		CommandHint string `json:"command_hint"`
		Body        string `json:"body"`
	}
	if json.Unmarshal(params, &toast) != nil || toast.Body == "" {
		return
	}
	h.manager.publish("notification", NotificationToast{Severity: toast.Severity, CommandHint: toast.CommandHint, Body: toast.Body})
}

// handleCommands registra le slash command che l'agente esegue (milk le annuncia
// subito dopo session/new) e le pubblica per il completamento nell'input.
func (h *handler) handleCommands(sessionID string, update jsonv1.RawMessage) {
	var notification struct {
		AvailableCommands []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Input       *struct {
				Hint string `json:"hint"`
			} `json:"input"`
		} `json:"availableCommands"`
	}
	if json.Unmarshal(update, &notification) != nil {
		return
	}
	commands := make([]Command, 0, len(notification.AvailableCommands))
	for _, item := range notification.AvailableCommands {
		name := strings.TrimPrefix(item.Name, "/")
		if name == "" {
			continue
		}
		command := Command{Name: name, Description: item.Description}
		if item.Input != nil {
			command.Hint = item.Input.Hint
		}
		commands = append(commands, command)
	}
	root := h.manager.setCommands(sessionID, commands)
	if root != "" {
		h.manager.publish("commands", CommandEvent{Root: root, SessionID: sessionID, Commands: commands})
	}
}

// HandleRequest risponde alle richieste ACP supportate dal client.
func (h *handler) HandleRequest(ctx context.Context, method string, params jsonv1.RawMessage) (any, error) {
	if method == "fs/read_text_file" {
		return h.readTextFile(ctx, params)
	}
	if method == "elicitation/create" {
		return h.elicit(ctx, params)
	}
	if method != "session/request_permission" {
		return nil, ErrMethodNotFound
	}
	var request struct {
		SessionID   string             `json:"sessionId"`
		Title       string             `json:"title"`
		Description string             `json:"description"`
		Options     []PermissionOption `json:"options"`
		Subject     *struct {
			ToolCall struct {
				ToolCallID string `json:"toolCallId"`
				Kind       string `json:"kind"`
			} `json:"toolCall"`
		} `json:"subject"`
		// v1 porta il tool call in un campo dedicato, non in subject.
		ToolCall *struct {
			ToolCallID string `json:"toolCallId"`
			Title      string `json:"title"`
			Kind       string `json:"kind"`
		} `json:"toolCall"`
	}
	if json.Unmarshal(params, &request) != nil {
		return nil, ErrMethodNotFound
	}
	allowID, denyID := binaryOptionID(request.Options, true), binaryOptionID(request.Options, false)
	toolKind := ""
	if request.Subject != nil {
		toolKind = request.Subject.ToolCall.Kind
	} else if request.ToolCall != nil {
		toolKind = request.ToolCall.Kind
		if request.Title == "" {
			request.Title = request.ToolCall.Title
		}
	}
	category := permissionCategory(toolKind)
	if decision := h.manager.permissionDecision(category, request.SessionID); decision != RuleAsk {
		// Decisa da una regola: nessuno viene interpellato, ma la decisione resta visibile.
		outcome, optionID := "allowed", allowID
		if decision == RuleDeny {
			outcome, optionID = "denied", denyID
		}
		h.manager.publish("permissionAuto", AutoPermissionEvent{
			SessionID: request.SessionID, SessionKey: h.manager.scopeForSession(request.SessionID),
			Title: request.Title, Category: category, Outcome: outcome,
		})
		return permissionResponse(optionID), nil
	}

	requestID := newRequestID()
	toolCallID := ""
	if request.Subject != nil {
		toolCallID = request.Subject.ToolCall.ToolCallID
	} else if request.ToolCall != nil {
		toolCallID = request.ToolCall.ToolCallID
		if request.Title == "" {
			request.Title = request.ToolCall.Title
		}
	}
	options := make([]PermissionOption, 0, len(request.Options))
	options = append(options, request.Options...)
	perm := &permission{ch: make(chan permissionChoice, 1), options: request.Options}
	h.manager.mu.Lock()
	h.manager.pending[requestID] = perm
	h.manager.mu.Unlock()
	// outcome dice chi osserva la risoluzione (Agent Tasks) se il permesso è stato concesso.
	outcome := "denied"
	defer func() {
		// Risposta, timeout o annullamento: la richiesta non è più attiva.
		h.manager.mu.Lock()
		delete(h.manager.pending, requestID)
		h.manager.mu.Unlock()
		h.manager.publish("permissionResolved", map[string]string{"requestId": requestID, "outcome": outcome})
	}()
	h.manager.publish("permission", PermissionEvent{
		RequestID: requestID, SessionID: request.SessionID, SessionKey: h.manager.scopeForSession(request.SessionID), ToolCallID: toolCallID,
		Title: request.Title, Description: request.Description, Options: options, Category: category,
	})

	timeout := time.NewTimer(permissionTimeout)
	defer timeout.Stop()
	select {
	case choice := <-perm.ch:
		if choice.allow {
			outcome = "allowed"
		}
		return permissionResponse(choice.optionID), nil
	case <-ctx.Done():
		outcome = "cancelled"
		return permissionResponse(denyID), nil
	case <-timeout.C:
		outcome = "timeout"
		return permissionResponse(denyID), nil
	}
}

// binaryOptionID estrae l'opzione per la scelta binaria allow/deny:
// la variante *_once se c'è, altrimenti *_always. Senza un'opzione del tipo
// giusto la risposta è "cancelled" (optionId vuoto): un id inventato non
// sarebbe riconosciuto dall'agente.
func binaryOptionID(options []PermissionOption, allow bool) string {
	want, fallback := "reject_once", "reject_always"
	if allow {
		want, fallback = "allow_once", "allow_always"
	}
	deferred := ""
	for _, option := range options {
		if option.Kind == want {
			return option.OptionID
		}
		if option.Kind == fallback && deferred == "" {
			deferred = option.OptionID
		}
	}
	return deferred
}

func permissionResponse(optionID string) map[string]any {
	if optionID == "" {
		return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}
	}
	return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": optionID}}
}

// tokenForSession restituisce il token del turno attivo per una sessione:
// un prompt inviato da adOmnia o un turno avviato da milk (background follow-up).
func (m *Manager) tokenForSession(sessionID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if token := m.turns[sessionID]; token != "" {
		return token
	}
	return m.ambient[sessionID]
}

// beginAmbient crea (o riusa) il token di un turno che milk ha avviato da solo.
func (m *Manager) beginAmbient(sessionID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if token := m.ambient[sessionID]; token != "" {
		return token
	}
	m.ambientSeq++
	token := fmt.Sprintf("bg-%s-%d", sessionID, m.ambientSeq)
	m.ambient[sessionID] = token
	return token
}

// endAmbient dimentica il turno avviato da milk quando torna idle.
func (m *Manager) endAmbient(sessionID string) {
	m.mu.Lock()
	delete(m.ambient, sessionID)
	m.mu.Unlock()
}

// setCommands salva le slash command della sessione e restituisce il progetto.
func (m *Manager) setCommands(sessionID string, commands []Command) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.scopeBySession[sessionID] != "" {
		return ""
	}
	root := m.rootBySession[sessionID]
	if root != "" {
		m.commands[root] = commands
	}
	return root
}

func (m *Manager) rootForSession(sessionID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rootBySession[sessionID]
}

// soleToken restituisce l'unico turno attivo, o "" se non è unico.
func (m *Manager) soleToken() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.turns)+len(m.ambient) != 1 {
		return ""
	}
	for _, token := range m.turns {
		return token
	}
	for _, token := range m.ambient {
		return token
	}
	return ""
}

func newRequestID() string {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return time.Now().Format("perm-150405.000000000")
	}
	return hex.EncodeToString(raw)
}

// summarizeRaw normalizza un rawOutput arbitrario (stringa o oggetto) in testo
// leggibile, senza mai fallire la decodifica dell'evento.
func summarizeRaw(raw jsonv1.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return string(raw)
	}
	if text, ok := value.(string); ok {
		return text
	}
	data, err := jsonutil.Marshal(value)
	if err != nil {
		return string(raw)
	}
	return string(data)
}
