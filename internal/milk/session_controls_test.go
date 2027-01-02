package milk

import (
	"context"
	"encoding/base64"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/aipolicy"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

func TestSessionControlUsesAdvertisedModelAndDoesNotCrossProjects(t *testing.T) {
	m := NewAgentManager(NewSettingsStore(t.TempDir()), Agent{Name: "fixture", Event: "claude", Protocol: 1})
	pair := newConnPair(t, &handler{manager: m})
	m.current = &process{conn: pair.conn}
	m.status.State = StateReady
	m.sessions["/one"] = "s1"
	m.rootBySession["s1"] = "/one"
	m.controls["/one"] = []SessionControl{{ID: "model", Type: "select", Category: "model", CurrentValue: "sonnet", Options: []ControlValue{{Name: "Models", Options: []ControlValue{{Value: "opus", Name: "Opus"}, {Value: "sonnet", Name: "Sonnet"}}}}}}
	m.controls["/two"] = []SessionControl{{ID: "model", CurrentValue: "other"}}
	if _, err := m.SetSessionControl(context.Background(), "/one", "model", "invented"); err == nil {
		t.Fatal("accepted unadvertised model")
	}
	m.turns["s1"] = "busy"
	if _, err := m.SetSessionControl(context.Background(), "/one", "model", "opus"); err == nil {
		t.Fatal("changed model during turn")
	}
	delete(m.turns, "s1")
	request := make(chan map[string]any, 1)
	go func() {
		wire := pair.readClientLine(t)
		var params map[string]any
		_ = json.Unmarshal(wire["params"], &params)
		params["method"] = string(wire["method"])
		request <- params
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "result": map[string]any{}})
	}()
	result, err := m.SetSessionControl(context.Background(), "/one", "model", "opus")
	if err != nil {
		t.Fatal(err)
	}
	sent := <-request
	if sent["sessionId"] != "s1" || sent["configId"] != "model" || sent["value"] != "opus" {
		t.Fatalf("wrong params: %+v", sent)
	}
	if result.Controls[0].CurrentValue != "opus" || m.controls["/two"][0].CurrentValue != "other" {
		t.Fatal("project state mixed")
	}
	result.Controls[0].Options[0].Name = "mutated"
	if m.controls["/one"][0].Options[0].Name == "mutated" {
		t.Fatal("snapshot aliases manager state")
	}
	// Config changes from slash commands arrive outside a turn too.
	(&handler{manager: m}).HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"config_option_update","configOptions":[{"id":"model","currentValue":"sonnet"}]}}`))
	if m.controls["/one"][0].CurrentValue != "sonnet" {
		t.Fatal("ignored out-of-turn config update")
	}
}

func TestImagesAreValidatedAndNeverSilentlyDropped(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	image := ImageAttachment{Name: "shot.png", MimeType: "image/png", Data: base64.StdEncoding.EncodeToString(append([]byte{137, 80, 78, 71, 13, 10, 26, 10}, make([]byte, 100)...))}
	request := PromptRequest{Message: "explain", Images: []ImageAttachment{image}}
	// Senza blocchi immagine nativi l'immagine diventa un riferimento @path,
	// come fa la TUI di milk: il modello non la perde e il file sparisce a fine turno.
	blocks, cleanup, err := m.promptBlocks(request)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || blocks[0]["type"] != "text" || !strings.Contains(blocks[0]["text"], "@") {
		t.Fatalf("image reference lost: %+v", blocks)
	}
	reference := strings.TrimPrefix(strings.Split(blocks[0]["text"], "\n")[0], "@")
	if _, err := os.Stat(reference); err != nil {
		t.Fatalf("image file not written: %v", err)
	}
	cleanup()
	if _, err := os.Stat(reference); !os.IsNotExist(err) {
		t.Fatal("image file was not cleaned up")
	}
	m.imagePrompts = true
	blocks, cleanup, err = m.promptBlocks(request)
	if err != nil || len(blocks) != 2 || blocks[1]["type"] != "image" || blocks[1]["data"] != image.Data {
		t.Fatalf("%v %+v", err, blocks)
	}
	cleanup()
	request.Images[0].MimeType = "image/jpeg"
	if _, _, err := m.promptBlocks(request); err == nil {
		t.Fatal("accepted false MIME")
	}
	request.Images[0].Data = "not-base64"
	if _, _, err := m.promptBlocks(request); err == nil {
		t.Fatal("accepted invalid data")
	}
}

func TestMilkV2ConfigIDsAndTypedBooleanRequests(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	pair := newConnPair(t, &handler{manager: m})
	m.current = &process{conn: pair.conn}
	m.status.State = StateReady
	m.sessions["/project"] = "session"
	m.rootBySession["session"] = "/project"
	var options []SessionControl
	if err := json.Unmarshal([]byte(`[{"configId":"think","name":"Reasoning","type":"boolean","currentValue":true}]`), &options); err != nil {
		t.Fatal(err)
	}
	m.controls["/project"] = options
	request := make(chan map[string]any, 1)
	go func() {
		wire := pair.readClientLine(t)
		var params map[string]any
		_ = json.Unmarshal(wire["params"], &params)
		request <- params
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "result": map[string]any{}})
	}()
	result, err := m.SetSessionControl(context.Background(), "/project", "think", false)
	if err != nil {
		t.Fatal(err)
	}
	params := <-request
	if params["type"] != "boolean" || params["value"] != false || params["configId"] != "think" || result.Controls[0].CurrentValue != false {
		t.Fatalf("wrong v2 payload: %+v %+v", params, result)
	}
}

func TestMilkAgentChoicePreservesConfigurationAndSecrets(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, ".milk", "config.json")
	_ = os.MkdirAll(filepath.Dir(path), 0700)
	original := `{"agent":"cheap","escalation_agent":"deep","unknown":{"keep":true},"agents":[{"name":"cheap","model":"small","token":"secret"},{"name":"deep","model":"large"}]}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	control, err := configuredAgentControl()
	if err != nil {
		t.Fatal(err)
	}
	data, _ := jsonutil.Marshal(control)
	if strings.Contains(string(data), "secret") || len(control.Options) != 2 {
		t.Fatalf("unsafe model metadata: %s", data)
	}
	if _, err := selectConfiguredAgent("missing"); err == nil {
		t.Fatal("accepted missing agent")
	}
	if changed, err := selectConfiguredAgent("deep"); err != nil || !changed {
		t.Fatalf("selecting another agent must change the config: changed=%v err=%v", changed, err)
	}
	config, err := readConfig(path)
	if err != nil || config["agent"] != "deep" || config["escalation_agent"] != "deep" || config["unknown"] == nil {
		t.Fatalf("config lost: %+v %v", config, err)
	}
	backup, _ := os.ReadFile(path + ".bak")
	if string(backup) != original {
		t.Fatal("backup not preserved")
	}
}

func TestMilkV2PlanUsesNestedEntries(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	m.turns["s"] = "token"
	m.rootBySession["s"] = "/project"
	var event ChatEvent
	m.SetEmitter(func(name string, payload any) {
		if name == "milk.chat" {
			event = payload.(ChatEvent)
		}
	})
	(&handler{manager: m}).HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"s","update":{"sessionUpdate":"plan_update","plan":{"type":"items","planId":"task","entries":[{"content":"Run tests","status":"in_progress"}]}}}`))
	if event.Kind != "plan" || len(event.Plan) != 1 || event.Plan[0].Content != "Run tests" || event.Root != "/project" {
		t.Fatalf("plan lost: %+v", event)
	}
}

func TestAgentControlsRespectProjectPolicyBeforeOpeningSession(t *testing.T) {
	root := t.TempDir()
	if err := aipolicy.Save(root, aipolicy.Off); err != nil {
		t.Fatal(err)
	}
	m := NewManager(NewSettingsStore(t.TempDir()))
	if _, err := m.SessionControls(root); err == nil || !strings.Contains(err.Error(), "policy") {
		t.Fatalf("policy ignored: %v", err)
	}
	if _, err := m.Prompt(context.Background(), PromptRequest{Root: root, Token: "t", Message: "hello"}); err == nil || !strings.Contains(err.Error(), "policy") {
		t.Fatalf("prompt policy ignored: %v", err)
	}
}

// captureSessionNew fa da agente finto: risponde a `rounds` session/new con
// sessionId progressivi (s1, s2, …) e ne cattura i params. La slice replays ha
// una voce per round: una voce non nil viene scritta come session/update prima
// della risposta, come fa milk quando adotta una conversazione precedente.
func captureSessionNew(t *testing.T, m *Manager, replays [][]map[string]any) <-chan map[string]any {
	t.Helper()
	pair := newConnPair(t, &handler{manager: m})
	m.current = &process{conn: pair.conn}
	m.status.State = StateReady
	requests := make(chan map[string]any, len(replays))
	go func() {
		for round, replay := range replays {
			wire := pair.readClientLine(t)
			var params map[string]any
			_ = json.Unmarshal(wire["params"], &params)
			requests <- params
			for _, update := range replay {
				writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": update})
			}
			writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "result": map[string]any{"sessionId": fmt.Sprintf("s%d", round+1)}})
		}
	}()
	return requests
}

// freshFlag legge _meta.milk.fresh dai params di session/new: presente e vero
// sono due cose diverse, una sessione senza il flag riprende la precedente.
func freshFlag(params map[string]any) (value bool, present bool) {
	meta, _ := params["_meta"].(map[string]any)
	agent, _ := meta["milk"].(map[string]any)
	value, present = agent["fresh"].(bool)
	return value, present
}

func TestChatResumesByDefaultAndStaysFreshOnNewChat(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	requests := captureSessionNew(t, m, [][]map[string]any{nil, nil, nil})

	// Aprire la chat riprende la conversazione precedente: senza il flag fresh
	// milk adotta l'ultima sessione della cartella e ne fa il replay.
	if _, err := m.SessionControls("/project"); err != nil {
		t.Fatal(err)
	}
	if value, present := freshFlag(<-requests); present && value {
		t.Fatal("plain chat must let milk adopt the previous conversation")
	}

	// "New chat" è l'azione esplicita: la prossima sessione parte pulita…
	m.ResetSession("/project")
	if _, err := m.SessionControls("/project"); err != nil {
		t.Fatal(err)
	}
	if value, present := freshFlag(<-requests); !present || !value {
		t.Fatal("New chat must request a fresh conversation")
	}

	// …una sola volta: consumata la richiesta, riprendere torna il default.
	m.forgetChatSession("/project")
	if _, err := m.SessionControls("/project"); err != nil {
		t.Fatal(err)
	}
	if value, present := freshFlag(<-requests); present && value {
		t.Fatal("the fresh request must be consumed by a single session")
	}
}

func TestPrimaryAgentChangeOpensAFreshChat(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, ".milk", "config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"agent":"old","agents":[{"name":"old","provider":"local"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m := NewManager(NewSettingsStore(t.TempDir()))
	requests := captureSessionNew(t, m, [][]map[string]any{nil})
	m.mu.Lock()
	m.sessions["/project"] = "s0"
	m.rootBySession["s0"] = "/project"
	m.scopeBySession["s0"] = ""
	m.controls["/project"] = []SessionControl{{
		ID: "_milk_agent", Name: "Primary agent · new chat", Type: "select", CurrentValue: "old",
		Options: []ControlValue{{Value: "old", Name: "Old"}},
	}}
	m.mu.Unlock()

	if _, err := m.SetSessionControl(context.Background(), "/project", "_milk_agent", "old"); err != nil {
		t.Fatal(err)
	}
	// "Primary agent · new chat": la sessione che nasce dal cambio è fresh,
	// non deve adottare (e far riprendere) la conversazione precedente.
	params := <-requests
	if value, present := freshFlag(params); !present || !value {
		t.Fatalf("session/new params = %+v, want a fresh conversation", params)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sessions["/project"] == "s0" {
		t.Fatal("the previous chat session must be unlinked when the primary agent changes")
	}
}

func TestTaskAttemptsAreAlwaysFresh(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	requests := captureSessionNew(t, m, [][]map[string]any{nil, nil, nil})

	if _, err := m.sessionFor("/project", "task-1"); err != nil {
		t.Fatal(err)
	}
	if value, present := freshFlag(<-requests); !present || !value {
		t.Fatal("task attempts must always start fresh")
	}

	// Un tentativo non consuma la richiesta di chat nuova: nasce solo dal
	// "New chat" dell'utente, mai dall'ordine delle chiamate.
	m.ResetSession("/project")
	if _, err := m.sessionFor("/project", "task-2"); err != nil {
		t.Fatal(err)
	}
	<-requests
	if _, err := m.SessionControls("/project"); err != nil {
		t.Fatal(err)
	}
	if value, present := freshFlag(<-requests); !present || !value {
		t.Fatal("task scope must not consume the chat's fresh request")
	}
}

func TestSessionNewReplayPublishesHistory(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	events := &recorder{}
	m.SetEmitter(events.emit)
	replay := []map[string]any{
		{"sessionId": "s1", "update": map[string]any{"sessionUpdate": "user_message", "messageId": "hist-u0", "content": []map[string]any{{"type": "text", "text": "find the bug"}}}},
		{"sessionId": "s1", "update": map[string]any{"sessionUpdate": "agent_message", "messageId": "hist-a0", "content": []map[string]any{{"type": "text", "text": "it is in parser.go"}}}},
		{"sessionId": "other", "update": map[string]any{"sessionUpdate": "agent_message", "messageId": "hist-x9", "content": []map[string]any{{"type": "text", "text": "not this session"}}}},
	}
	requests := captureSessionNew(t, m, [][]map[string]any{replay, nil})

	if _, err := m.SessionControls("/project"); err != nil {
		t.Fatal(err)
	}
	<-requests
	payload, ok := events.find(m.agent.Event + ".history")
	if !ok {
		t.Fatal("adoption replay must be published as history: the user has to see what the agent remembers")
	}
	history := payload.(HistoryEvent)
	if history.Root != "/project" || history.SessionID != "s1" {
		t.Fatalf("history event = %+v", history)
	}
	if len(history.Messages) != 2 || history.Messages[0].Content != "find the bug" || history.Messages[1].Content != "it is in parser.go" {
		t.Fatalf("replayed messages = %+v", history.Messages)
	}

	// Una sessione fresh non adotta: niente replay, niente evento storico.
	m.ResetSession("/project")
	if _, err := m.SessionControls("/project"); err != nil {
		t.Fatal(err)
	}
	<-requests
	events.mu.Lock()
	defer events.mu.Unlock()
	count := 0
	for _, event := range events.events {
		if event.name == m.agent.Event+".history" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("published %d history events, want 1", count)
	}
}

func TestSessionControlsKeepLegacyModelList(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	pair := newConnPair(t, &handler{manager: m})
	m.current = &process{conn: pair.conn}
	m.status.State = StateReady
	request := make(chan map[string]any, 1)
	go func() {
		wire := pair.readClientLine(t)
		var params map[string]any
		_ = json.Unmarshal(wire["params"], &params)
		request <- params
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "result": map[string]any{"sessionId": "fresh", "configOptions": []map[string]any{{"configId": "think", "type": "boolean", "currentValue": true}}, "models": map[string]any{"currentModelId": "sonnet", "availableModels": []map[string]string{{"modelId": "sonnet", "name": "Sonnet"}, {"modelId": "opus", "name": "Opus"}}}}})
	}()
	result, err := m.SessionControls("/project")
	if err != nil {
		t.Fatal(err)
	}
	<-request
	if len(result.Controls) != 2 || result.Controls[0].ID != "think" || result.Controls[1].ID != "_legacy_model" {
		t.Fatalf("capabilities lost: %+v", result)
	}
	model := result.Controls[1]
	if model.CurrentValue != "sonnet" || len(model.Options) != 2 {
		t.Fatalf("legacy model control = %+v", model)
	}
}

func TestImageAttachmentsLiveInAPrivateFolderNotInTheSharedTempDir(t *testing.T) {
	base := filepath.Join(t.TempDir(), "cache", "adomnia", "milk-images")
	original := attachmentRoot
	attachmentRoot = func() string { return base }
	t.Cleanup(func() { attachmentRoot = original })

	path, err := writeImageAttachment(ImageAttachment{Name: "shot.png"}, "image/png", []byte("png-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != base {
		t.Fatalf("attachment written to %s, want the private folder %s", path, base)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "png-bytes" {
		t.Fatalf("content = %q, %v", got, err)
	}
	if runtime.GOOS != "windows" {
		for _, entry := range []string{base, path} {
			info, err := os.Stat(entry)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm()&0o077 != 0 {
				t.Fatalf("%s is accessible to other users: %v", entry, info.Mode().Perm())
			}
		}
	}
}

func TestDefaultAttachmentFolderIsNotTheSharedTempDir(t *testing.T) {
	root := attachmentRoot()
	if root == "" {
		t.Skip("no user cache directory on this machine")
	}
	if rel, err := filepath.Rel(os.TempDir(), root); err == nil && !strings.HasPrefix(rel, "..") {
		t.Fatalf("%s is inside the shared temp dir %s", root, os.TempDir())
	}
}

func TestFailedSessionNewKeepsTheNewChatRequest(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	pair := newConnPair(t, &handler{manager: m})
	m.current = &process{conn: pair.conn}
	m.ResetSession("/project")
	go func() {
		wire := pair.readClientLine(t)
		writeLine(t, pair.agentToClient, map[string]any{"jsonrpc": "2.0", "id": jsonv1.RawMessage(wire["id"]), "error": map[string]any{"code": -32000, "message": "busy"}})
	}()
	if _, err := m.sessionFor("/project", ""); err == nil {
		t.Fatal("session/new error ignored")
	}
	if !m.takeFreshNext("/project") {
		t.Fatal("a failed session/new must not drop the New chat request")
	}
}
