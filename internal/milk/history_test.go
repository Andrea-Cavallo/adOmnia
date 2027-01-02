package milk

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

// TestHistoryBuilderTurnsReplayIntoThreadMessages ripina la traduzione da
// replay ACP a messaggi del thread: un turno utente è un messaggio; pensiero,
// risposta e tool di un turno dell'agent finiscono in un messaggio solo.
func TestHistoryBuilderTurnsReplayIntoThreadMessages(t *testing.T) {
	var builder historyBuilder
	builder.add("user_message", jsonv1.RawMessage(`{"messageId":"hist-u0","content":[{"type":"text","text":"find the bug"}]}`))
	builder.add("agent_thought", jsonv1.RawMessage(`{"messageId":"hist-think1","content":[{"type":"text","text":"checking the parser"}]}`))
	builder.add("agent_message", jsonv1.RawMessage(`{"messageId":"hist-a1","content":[{"type":"text","text":"it is in parser.go"}]}`))
	builder.add("tool_call_update", jsonv1.RawMessage(`{"toolCallId":"t1","name":"read","status":"completed","rawOutput":"file contents"}`))
	// L'upsert dello stesso id fa la patch, non duplica.
	builder.add("agent_message", jsonv1.RawMessage(`{"messageId":"hist-a1","content":[{"type":"text","text":"it is in parser.go line 7"}]}`))

	if len(builder.messages) != 2 {
		t.Fatalf("messages = %+v, want one per turn", builder.messages)
	}
	user, agent := builder.messages[0], builder.messages[1]
	if user.Role != "user" || user.Content != "find the bug" || user.ID != "hist-u0" {
		t.Fatalf("user turn = %+v", user)
	}
	if agent.Thought != "checking the parser" || agent.Content != "it is in parser.go line 7" {
		t.Fatalf("agent turn = %+v", agent)
	}
	if len(agent.Tools) != 1 || agent.Tools[0].Name != "read" || agent.Tools[0].Status != "completed" || agent.Tools[0].RawOutput != "file contents" {
		t.Fatalf("agent tools = %+v", agent.Tools)
	}
}

// TestHistoryBuilderKeepsConsecutiveTurnsApart: due turni utente di fila non
// finiscono nello stesso messaggio.
func TestHistoryBuilderKeepsConsecutiveTurnsApart(t *testing.T) {
	var builder historyBuilder
	builder.add("user_message", jsonv1.RawMessage(`{"messageId":"u0","content":[{"type":"text","text":"one"}]}`))
	builder.add("user_message", jsonv1.RawMessage(`{"messageId":"u1","content":[{"type":"text","text":"two"}]}`))
	builder.add("nonsense", jsonv1.RawMessage(`{}`))
	builder.add("user_message", jsonv1.RawMessage(`{"messageId":"","content":[]}`))
	if len(builder.messages) != 2 || builder.messages[0].Content != "one" || builder.messages[1].Content != "two" {
		t.Fatalf("messages = %+v", builder.messages)
	}
}

// TestReplayCollectorDrainsOnlyTheResumedSession: le entry di altre sessioni
// (eco di thread paralleli senza turno) restano fuori dallo storico.
func TestReplayCollectorDrainsOnlyTheResumedSession(t *testing.T) {
	collector := &replayCollector{}
	collector.add("s1", "user_message", jsonv1.RawMessage(`{"messageId":"u0","content":[{"type":"text","text":"mine"}]}`))
	collector.add("other", "user_message", jsonv1.RawMessage(`{"messageId":"u9","content":[{"type":"text","text":"not mine"}]}`))

	messages := collector.drain("s1")
	if len(messages) != 1 || messages[0].Content != "mine" {
		t.Fatalf("drain = %+v", messages)
	}
	if rest := collector.drain("s1"); len(rest) != 0 {
		t.Fatalf("second drain = %+v, want empty", rest)
	}
}

// TestCollectReplayAcceptsOnlyReplayKinds: solo gli upsert dei messaggi e le
// righe dei tool sono storico; il resto resta senza destinatario.
func TestCollectReplayAcceptsOnlyReplayKinds(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	collector := m.armReplay()
	defer m.disarmReplay()
	for _, kind := range []string{"user_message", "agent_message", "agent_thought", "tool_call_update"} {
		if !m.collectReplay("s1", kind, jsonv1.RawMessage(`{}`)) {
			t.Fatalf("collectReplay(%q) = false, want true", kind)
		}
	}
	for _, kind := range []string{"state_update", "plan_update", "available_commands_update"} {
		if m.collectReplay("s1", kind, jsonv1.RawMessage(`{}`)) {
			t.Fatalf("collectReplay(%q) = true, want false", kind)
		}
	}
	if messages := collector.drain("s1"); len(messages) == 0 {
		t.Fatal("replay kinds were not collected")
	}
	// Collezionatore chiuso: aggiornamenti senza turno droppati come prima.
	m.disarmReplay()
	if m.collectReplay("s1", "user_message", jsonv1.RawMessage(`{}`)) {
		t.Fatal("collectReplay without an armed collector must be false")
	}
}

// TestListSessionsAsksTheAgentForOneProject: session/list filtra per cwd e
// restituisce id, titolo e ultimo uso delle sessioni salvate.
func TestListSessionsAsksTheAgentForOneProject(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	pair := newConnPair(t, &handler{manager: m})
	m.current = &process{conn: pair.conn}
	m.status.State = StateReady
	request := make(chan map[string]any, 1)
	go func() {
		wire := pair.readClientLine(t)
		var params map[string]any
		_ = json.Unmarshal(wire["params"], &params)
		params["method"] = string(wire["method"])
		request <- params
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "result": map[string]any{"sessions": []map[string]any{{"sessionId": "s1", "title": "yesterday", "updatedAt": "2026-01-01T10:00:00Z"}}}})
	}()

	sessions, err := m.ListSessions("/project")
	if err != nil {
		t.Fatal(err)
	}
	sent := <-request
	if sent["method"] != "\"session/list\"" || sent["cwd"] != "/project" {
		t.Fatalf("wrong params: %+v", sent)
	}
	if len(sessions) != 1 || sessions[0].SessionID != "s1" || sessions[0].Title != "yesterday" || sessions[0].UpdatedAt == "" {
		t.Fatalf("sessions = %+v", sessions)
	}
}

// TestResumeSessionReplaysHistoryAndBindsTheChat: session/resume chiede il
// replay dall'inizio, restituisce lo storico e la sessione diventa la chat
// della cartella (con la richiesta di chat nuova annullata: una ripresa
// esplicita sceglie la continuità).
func TestResumeSessionReplaysHistoryAndBindsTheChat(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	events := &recorder{}
	m.SetEmitter(events.emit)
	m.freshNext[sessionMapKey("/project", "")] = true
	pair := newConnPair(t, &handler{manager: m})
	m.current = &process{conn: pair.conn}
	m.status.State = StateReady
	request := make(chan map[string]any, 1)
	go func() {
		wire := pair.readClientLine(t)
		var params map[string]any
		_ = json.Unmarshal(wire["params"], &params)
		params["method"] = string(wire["method"])
		request <- params
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "s1", "update": map[string]any{"sessionUpdate": "user_message", "messageId": "hist-u0", "content": []map[string]any{{"type": "text", "text": "where we left off"}}}}})
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "result": map[string]any{"configOptions": []map[string]any{{"configId": "think", "type": "boolean", "currentValue": true}}}})
	}()

	messages, err := m.ResumeSession("/project", "s1")
	if err != nil {
		t.Fatal(err)
	}
	sent := <-request
	if sent["method"] != "\"session/resume\"" || sent["sessionId"] != "s1" || sent["cwd"] != "/project" {
		t.Fatalf("wrong params: %+v", sent)
	}
	replay, _ := jsonutil.Marshal(sent["replayFrom"])
	if string(replay) != `{"type":"start"}` {
		t.Fatalf("replayFrom = %s", replay)
	}
	if len(messages) != 1 || messages[0].Content != "where we left off" {
		t.Fatalf("messages = %+v", messages)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sessions[sessionMapKey("/project", "")] != "s1" {
		t.Fatalf("sessions = %+v, want s1 bound to the project chat", m.sessions)
	}
	if m.freshNext[sessionMapKey("/project", "")] {
		t.Fatal("an explicit resume must clear the new-chat request: the user chose continuity")
	}
	if len(m.controls["/project"]) != 1 {
		t.Fatalf("controls = %+v, want the resumed session's options", m.controls)
	}
}

// TestDeleteSessionUnlinksTheProjectChat: eliminare la sessione attiva
// scollega la chat e la prossima conversazione parte pulita, non dalla
// precedente.
func TestDeleteSessionUnlinksTheProjectChat(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	pair := newConnPair(t, &handler{manager: m})
	m.current = &process{conn: pair.conn}
	m.status.State = StateReady
	m.sessions[sessionMapKey("/project", "")] = "s1"
	m.rootBySession["s1"] = "/project"
	m.scopeBySession["s1"] = ""
	go func() {
		wire := pair.readClientLine(t)
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "result": map[string]any{}})
	}()

	if err := m.DeleteSession("s1"); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sessions[sessionMapKey("/project", "")]; ok {
		t.Fatalf("sessions = %+v, want the deleted chat unlinked", m.sessions)
	}
	if !m.freshNext[sessionMapKey("/project", "")] {
		t.Fatal("deleting the active chat must make the next conversation fresh")
	}
}

// TestDeleteSessionKeepsOtherSessions: una sessione che non è la chat di una
// cartella si elimina senza toccare la chat.
func TestDeleteSessionKeepsOtherSessions(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	pair := newConnPair(t, &handler{manager: m})
	m.current = &process{conn: pair.conn}
	m.status.State = StateReady
	m.sessions[sessionMapKey("/project", "")] = "s1"
	m.rootBySession["s1"] = "/project"
	m.scopeBySession["s1"] = ""
	go func() {
		wire := pair.readClientLine(t)
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "result": map[string]any{}})
	}()

	if err := m.DeleteSession("s2"); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sessions[sessionMapKey("/project", "")] != "s1" {
		t.Fatalf("sessions = %+v, want the chat untouched", m.sessions)
	}
	if m.freshNext[sessionMapKey("/project", "")] {
		t.Fatal("deleting an unrelated session must not touch the chat")
	}
}

// TestHistoryCallsRefuseToRunWithoutAProject: elenco, ripresa ed eliminazione
// senza un riferimento chiaro non partono.
func TestHistoryCallsRefuseToRunWithoutAProject(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	if _, err := m.ListSessions(" "); err == nil {
		t.Fatal("ListSessions without a project must fail")
	}
	if _, err := m.ResumeSession("", "s1"); err == nil {
		t.Fatal("ResumeSession without a project must fail")
	}
	if _, err := m.ResumeSession("/project", " "); err == nil {
		t.Fatal("ResumeSession without a session must fail")
	}
	if err := m.DeleteSession(""); err == nil {
		t.Fatal("DeleteSession without a session must fail")
	}
}
