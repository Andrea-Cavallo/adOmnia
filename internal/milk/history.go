package milk

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// SessionSummary è una sessione salvata dell'agente come la restituisce
// session/list: id, titolo e ultimo uso. Il filtro per cwd è lato agente.
type SessionSummary struct {
	SessionID string `json:"sessionId"`
	Title     string `json:"title,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// HistoryMessage è un messaggio dello storico replayato da session/resume:
// rispecchia AgentChatMessage del frontend (un turno utente o la risposta
// dell'agent con ragionamento e tool).
type HistoryMessage struct {
	ID      string       `json:"id"`
	Role    string       `json:"role"` // user | assistant
	Content string       `json:"content"`
	Thought string       `json:"thought,omitempty"`
	Tools   []ToolUpdate `json:"tools,omitempty"`
}

// HistoryEvent porta al frontend lo storico che l'adozione di session/new ha
// replayato: il thread lo premette ai messaggi già presenti (il messaggio che
// l'utente ha appena inviato resta l'ultimo).
type HistoryEvent struct {
	Root      string           `json:"root"`
	SessionID string           `json:"sessionId"`
	Messages  []HistoryMessage `json:"messages"`
}

// replayEntry è un aggiornamento grezzo arrivato durante il replay.
type replayEntry struct {
	sessionID string
	kind      string
	update    jsonv1.RawMessage
}

// replayCollector raccoglie lo storico replayato mentre session/new (con
// adozione) o session/resume è in corso: gli aggiornamenti arrivano prima
// della risposta, senza un turno a cui agganciarsi, e senza il collezionatore
// verrebbero silenziosamente scartati. Un solo collezionatore alla volta: le
// chiamate che creano o riprendono sessioni sono serializzate da sessionMu.
type replayCollector struct {
	mu      sync.Mutex
	entries []replayEntry
}

func (c *replayCollector) add(sessionID, kind string, update jsonv1.RawMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = append(c.entries, replayEntry{sessionID: sessionID, kind: kind, update: update})
}

// drain costruisce i messaggi dello storico della sessione indicata. Le entry
// di altre sessioni (eco di altri thread senza turno) restano fuori.
func (c *replayCollector) drain(sessionID string) []HistoryMessage {
	c.mu.Lock()
	entries := c.entries
	c.entries = nil
	c.mu.Unlock()
	var builder historyBuilder
	for _, entry := range entries {
		if entry.sessionID != sessionID {
			continue
		}
		builder.add(entry.kind, entry.update)
	}
	return builder.messages
}

// historyBuilder raggruppa il replay nei messaggi che il thread mostra: ogni
// turno utente è un messaggio; ragionamento, risposta e tool di un turno
// dell'agent finiscono in un unico messaggio, come nei turni live.
type historyBuilder struct {
	messages []HistoryMessage
	byID     map[string]int
}

func (b *historyBuilder) add(kind string, update jsonv1.RawMessage) {
	if kind == "tool_call_update" {
		b.addTool(update)
		return
	}
	role := "assistant"
	if kind == "user_message" {
		role = "user"
	}
	if kind != "user_message" && kind != "agent_message" && kind != "agent_thought" {
		return
	}
	id, text := upsertText(update)
	if id == "" && text == "" {
		return
	}
	if index, ok := b.byID[id]; ok && id != "" {
		// Upsert: lo stesso messageId aggiorna il messaggio, non lo duplica.
		if kind == "agent_thought" {
			b.messages[index].Thought = text
		} else {
			b.messages[index].Content = text
		}
		return
	}
	if last := b.last(); last != nil && last.Role == role {
		// Il ragionamento e la risposta di un turno arrivano come messaggi
		// distinti (hist-think5 / hist-a5): qui tornano un messaggio solo.
		if kind == "agent_thought" && last.Content == "" {
			last.Thought = joinText(last.Thought, text)
			if last.ID == "" {
				last.ID = id
			}
			b.index(id, len(b.messages)-1)
			return
		}
		if kind == "agent_message" && last.Content == "" {
			last.Content = text
			if last.ID == "" {
				last.ID = id
			}
			b.index(id, len(b.messages)-1)
			return
		}
	}
	message := HistoryMessage{ID: id, Role: role}
	if message.ID == "" {
		// Un messaggio senza id non avrebbe un posto stabile nel thread.
		message.ID = fmt.Sprintf("hist-%d", len(b.messages))
	}
	if kind == "agent_thought" {
		message.Thought = text
	} else {
		message.Content = text
	}
	b.append(message)
	b.index(id, len(b.messages)-1)
}

func (b *historyBuilder) addTool(update jsonv1.RawMessage) {
	var row struct {
		ToolCallID string            `json:"toolCallId"`
		Name       string            `json:"name"`
		Title      string            `json:"title"`
		Status     string            `json:"status"`
		RawOutput  jsonv1.RawMessage `json:"rawOutput"`
	}
	if json.Unmarshal(update, &row) != nil {
		return
	}
	name := row.Title
	if name == "" {
		name = row.Name
	}
	tool := ToolUpdate{ToolCallID: row.ToolCallID, Name: name, Status: row.Status, RawOutput: summarizeRaw(row.RawOutput)}
	if tool.Status == "" {
		tool.Status = "completed"
	}
	if last := b.last(); last != nil && last.Role == "assistant" {
		for i := range last.Tools {
			if last.Tools[i].ToolCallID == tool.ToolCallID {
				last.Tools[i] = tool // riga ripetuta: patch, come negli upsert
				return
			}
		}
		last.Tools = append(last.Tools, tool)
		return
	}
	b.append(HistoryMessage{ID: tool.ToolCallID, Role: "assistant", Tools: []ToolUpdate{tool}})
}

func (b *historyBuilder) last() *HistoryMessage {
	if len(b.messages) == 0 {
		return nil
	}
	return &b.messages[len(b.messages)-1]
}

func (b *historyBuilder) append(message HistoryMessage) {
	b.messages = append(b.messages, message)
}

func (b *historyBuilder) index(id string, position int) {
	if id == "" {
		return
	}
	if b.byID == nil {
		b.byID = map[string]int{}
	}
	b.byID[id] = position
}

// upsertText estrae id e testo da un MessageUpsert v2 (content: array di
// blocchi). Il replay conserva solo la forma testuale: i blocchi non testuali
// non portano testo.
func upsertText(update jsonv1.RawMessage) (string, string) {
	var upsert struct {
		MessageID string `json:"messageId"`
		Content   []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(update, &upsert) != nil {
		return "", ""
	}
	var text strings.Builder
	for _, block := range upsert.Content {
		if block.Type != "text" || block.Text == "" {
			continue
		}
		text.WriteString(block.Text)
	}
	return upsert.MessageID, text.String()
}

func joinText(current, next string) string {
	if current == "" {
		return next
	}
	if next == "" {
		return current
	}
	return current + "\n\n" + next
}

// ListSessions elenca le sessioni salvate dell'agente per una cartella
// (session/list). Restituisce la prima pagina: l'elenco della cronologia non
// supera la pagina che l'agente restituisce per volta.
func (m *Manager) ListSessions(root string) ([]SessionSummary, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, errors.New("open a project first")
	}
	if err := m.wakeIfIdle(); err != nil {
		return nil, err
	}
	conn, err := m.connection()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), sessionTimeout)
	defer cancel()
	var result struct {
		Sessions []SessionSummary `json:"sessions"`
	}
	if err := conn.Call(ctx, "session/list", map[string]any{"cwd": root}, &result); err != nil {
		return nil, fmt.Errorf("cannot list %s sessions: %w", m.agent.Name, err)
	}
	return result.Sessions, nil
}

// ResumeSession continua una sessione salvata dell'agente (session/resume con
// replay) e ne restituisce lo storico: il frontend sostituisce il thread con
// questi messaggi. La sessione ripresa diventa la chat della cartella.
func (m *Manager) ResumeSession(root, sessionID string) ([]HistoryMessage, error) {
	root = strings.TrimSpace(root)
	sessionID = strings.TrimSpace(sessionID)
	if root == "" || sessionID == "" {
		return nil, errors.New("a project and a session are required")
	}
	if err := m.wakeIfIdle(); err != nil {
		return nil, err
	}
	conn, err := m.connection()
	if err != nil {
		return nil, err
	}
	m.sessionMu.Lock()
	defer m.sessionMu.Unlock()
	if oldConn, oldID := m.forgetChatSession(root); oldConn != nil && oldID != sessionID {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = oldConn.Call(ctx, "session/close", map[string]any{"sessionId": oldID}, nil)
		cancel()
	}
	messages, configOptions, commands, err := m.resumeLocked(conn, root, sessionID)
	if err != nil {
		return nil, err
	}
	m.bindChatSession(root, sessionID, configOptions, commands)
	return messages, nil
}

// resumeLocked esegue session/resume con replay e raccoglie lo storico. Il
// chiamante tiene sessionMu.
func (m *Manager) resumeLocked(conn *Conn, root, sessionID string) ([]HistoryMessage, []SessionControl, []Command, error) {
	collector := m.armReplay()
	defer m.disarmReplay()
	ctx, cancel := context.WithTimeout(context.Background(), initializeTimeout)
	defer cancel()
	var result struct {
		ConfigOptions     []SessionControl `json:"configOptions"`
		AvailableCommands []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Input       *struct {
				Hint string `json:"hint"`
			} `json:"input"`
		} `json:"availableCommands"`
	}
	params := map[string]any{
		"sessionId":  sessionID,
		"cwd":        root,
		"replayFrom": map[string]any{"type": "start"},
	}
	if err := conn.Call(ctx, "session/resume", params, &result); err != nil {
		return nil, nil, nil, fmt.Errorf("cannot resume session %s: %w", sessionID, err)
	}
	commands := make([]Command, 0, len(result.AvailableCommands))
	for _, item := range result.AvailableCommands {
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
	return collector.drain(sessionID), result.ConfigOptions, commands, nil
}

// DeleteSession elimina una sessione salvata dell'agente (session/delete).
// Se era la chat attiva della cartella la chat resta scollegata e la prossima
// conversazione parte pulita, non da quella precedente.
func (m *Manager) DeleteSession(sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return errors.New("a session is required")
	}
	if err := m.wakeIfIdle(); err != nil {
		return err
	}
	conn, err := m.connection()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), sessionTimeout)
	defer cancel()
	if err := conn.Call(ctx, "session/delete", map[string]any{"sessionId": sessionID}, nil); err != nil {
		return fmt.Errorf("cannot delete session %s: %w", sessionID, err)
	}
	m.mu.Lock()
	if root, ok := m.rootBySession[sessionID]; ok && m.scopeBySession[sessionID] == "" {
		key := sessionMapKey(root, "")
		delete(m.sessions, key)
		delete(m.rootBySession, sessionID)
		delete(m.scopeBySession, sessionID)
		m.freshNext[key] = true
	}
	m.mu.Unlock()
	return nil
}

// bindChatSession lega una sessione ripresa alla chat di una cartella e
// cancella l'intenzione di una chat nuova: una ripresa esplicita sceglie la
// continuità.
func (m *Manager) bindChatSession(root, sessionID string, configOptions []SessionControl, commands []Command) {
	m.mu.Lock()
	key := sessionMapKey(root, "")
	m.sessions[key] = sessionID
	m.rootBySession[sessionID] = root
	m.scopeBySession[sessionID] = ""
	m.controls[root] = configOptions
	if len(commands) > 0 {
		m.commands[root] = commands
	}
	delete(m.freshNext, key)
	m.mu.Unlock()
}

// takeFreshNext consuma (se presente) l'intenzione di una chat nuova per la
// cartella: impostata da ResetSession, cioè dal "New chat" dell'utente.
func (m *Manager) takeFreshNext(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	fresh := m.freshNext[key]
	delete(m.freshNext, key)
	return fresh
}

// armReplay apre la raccolta dello storico replayato per la chiamata in
// corso a session/new o session/resume.
func (m *Manager) armReplay() *replayCollector {
	collector := &replayCollector{}
	m.mu.Lock()
	m.replay = collector
	m.mu.Unlock()
	return collector
}

// disarmReplay chiude la raccolta dello storico.
func (m *Manager) disarmReplay() {
	m.mu.Lock()
	m.replay = nil
	m.mu.Unlock()
}

// collectReplay smista verso il collezionatore gli aggiornamenti dello
// storico replayato. Vero se l'aggiornamento è stato consumato: accetta solo
// i kind del replay (gli upsert dei messaggi e le righe dei tool) — i chunk
// restano sul percorso live. Il chiamante passa solo aggiornamenti senza
// turno attivo: il traffico live mantiene il proprio percorso.
func (m *Manager) collectReplay(sessionID, kind string, update jsonv1.RawMessage) bool {
	m.mu.Lock()
	collector := m.replay
	m.mu.Unlock()
	if collector == nil {
		return false
	}
	switch kind {
	case "user_message", "agent_message", "agent_thought", "tool_call_update":
	default:
		return false
	}
	collector.add(sessionID, kind, update)
	return true
}
