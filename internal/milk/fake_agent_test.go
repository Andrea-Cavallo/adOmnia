package milk

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	fakeAgentEnv     = "ADOMNIA_FAKE_ACP_AGENT"
	fakeAgentModeEnv = "ADOMNIA_FAKE_ACP_MODE"
)

// TestMain turns the test binary into a fake ACP agent when the manager launches it.
func TestMain(m *testing.M) {
	if os.Getenv(fakeAgentEnv) == "1" {
		runFakeAgent(os.Getenv(fakeAgentModeEnv))
		return
	}
	os.Exit(m.Run())
}

type fakeAgent struct {
	conn      *Conn
	sessions  atomic.Int64
	cancelled chan string
}

func runFakeAgent(mode string) {
	// A secret on stderr checks that diagnostics are redacted before reaching the log.
	fmt.Fprintln(os.Stderr, "fake agent booting ANTHROPIC_API_KEY=supersecret")
	switch mode {
	case "fail":
		fmt.Fprintln(os.Stderr, "getaddrinfo ENOTFOUND registry.npmjs.org")
		os.Exit(7)
	case "silent-exit":
		os.Exit(3)
	}
	agent := &fakeAgent{cancelled: make(chan string, 4)}
	agent.conn = NewConn(os.Stdin, os.Stdout, agent)
	agent.conn.Run()
}

func (a *fakeAgent) HandleNotification(method string, params jsonv1.RawMessage) {
	if method == "session/cancel" {
		var request struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(params, &request)
		fmt.Fprintln(os.Stderr, "cancel "+request.SessionID)
		a.cancelled <- request.SessionID
	}
}

func (a *fakeAgent) update(sessionID string, update map[string]any) {
	_ = a.conn.Notify("session/update", map[string]any{"sessionId": sessionID, "update": update})
}

func (a *fakeAgent) HandleRequest(ctx context.Context, method string, params jsonv1.RawMessage) (any, error) {
	switch method {
	case "initialize":
		version := 1
		if os.Getenv(fakeAgentModeEnv) == "v2" {
			version = 2
		}
		return map[string]any{
			"protocolVersion": version,
			"agentCapabilities": map[string]any{
				"loadSession":         true,
				"promptCapabilities":  map[string]bool{"image": true},
				"sessionCapabilities": map[string]any{"resume": map[string]any{}, "close": map[string]any{}},
			},
			"agentInfo": map[string]string{"version": "0.9.9-fake"},
			"_meta":     map[string]any{"steering": map[string]bool{"supported": os.Getenv(fakeAgentModeEnv) != "no-steering"}},
		}, nil
	case "session/new":
		id := fmt.Sprintf("sess-%d", a.sessions.Add(1))
		_ = a.conn.Notify("_auth/status_update", map[string]any{"authStatus": map[string]string{"label": "Claude Pro", "detail": "fake"}})
		return map[string]any{
			"sessionId": id,
			"models":    map[string]any{"currentModelId": "fake-model", "availableModels": []map[string]string{{"modelId": "fake-model", "name": "Fake"}}},
		}, nil
	case "session/close":
		fmt.Fprintln(os.Stderr, "closed "+string(params))
		return map[string]any{}, nil
	case "session/prompt":
		return a.prompt(ctx, params)
	case steerMethod:
		fmt.Fprintln(os.Stderr, "steer "+string(params))
		if strings.Contains(string(params), "too late") {
			return map[string]string{"outcome": "promptRequired"}, nil
		}
		return map[string]string{"outcome": "injected"}, nil
	}
	return nil, ErrMethodNotFound
}

func (a *fakeAgent) prompt(ctx context.Context, params jsonv1.RawMessage) (any, error) {
	var request struct {
		SessionID string              `json:"sessionId"`
		Prompt    []map[string]string `json:"prompt"`
	}
	_ = json.Unmarshal(params, &request)
	text := ""
	if len(request.Prompt) > 0 {
		text = request.Prompt[0]["text"]
	}
	sid := request.SessionID
	switch {
	case strings.HasPrefix(text, "hello"):
		a.update(sid, map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]string{"type": "text", "text": "thinking"}})
		a.update(sid, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "Hi there"}})
		a.update(sid, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "Read `main.go`", "status": "pending", "rawOutput": map[string]int{"lines": 3}})
		a.update(sid, map[string]any{"sessionUpdate": "tool_call_content_chunk", "toolCallId": "t1", "content": map[string]any{"type": "content", "content": map[string]string{"type": "text", "text": "package main"}}})
		a.update(sid, map[string]any{"sessionUpdate": "plan", "entries": []map[string]string{{"content": "step one", "status": "pending"}}})
		a.update(sid, map[string]any{"sessionUpdate": "usage_update", "_meta": map[string]string{"_claude/model": "served-model"}})
		_ = a.conn.Notify("_milk/warning", map[string]string{"message": "careful"})
		_ = a.conn.Notify("_milk/route", map[string]string{"agent": "coder", "target": "local", "reason": "small"})
		return map[string]any{"messageId": "msg-1", "stopReason": "end_turn"}, nil
	case strings.HasPrefix(text, "permission"):
		var outcome map[string]any
		err := a.conn.Call(ctx, "session/request_permission", map[string]any{
			"sessionId": sid,
			"toolCall":  map[string]string{"toolCallId": "t2", "title": "Run tests", "kind": "execute"},
			"options": []map[string]string{
				{"optionId": "yes", "name": "Allow", "kind": "allow_once"},
				{"optionId": "no", "name": "Deny", "kind": "reject_once"},
			},
		}, &outcome)
		if err != nil {
			return nil, err
		}
		selected, _ := outcome["outcome"].(map[string]any)
		return map[string]any{"messageId": fmt.Sprintf("%v", selected["optionId"]), "stopReason": "end_turn"}, nil
	case strings.HasPrefix(text, "question"):
		var answer map[string]any
		err := a.conn.Call(ctx, "elicitation/create", map[string]any{
			"sessionId": sid, "mode": strings.TrimPrefix(text, "question "), "message": "Which database?",
			"requestedSchema": jsonv1.RawMessage(`{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"integer"}}}`),
		}, &answer)
		if err != nil {
			return map[string]any{"messageId": err.Error(), "stopReason": "end_turn"}, nil
		}
		reply, _ := json.Marshal(answer, json.Deterministic(true))
		return map[string]any{"messageId": string(reply), "stopReason": "end_turn"}, nil
	case strings.HasPrefix(text, "slow"):
		select {
		case <-a.cancelled:
			return map[string]any{"stopReason": "cancelled"}, nil
		case <-time.After(20 * time.Second):
			return map[string]any{"stopReason": "end_turn"}, nil
		}
	case strings.HasPrefix(text, "crash"):
		os.Exit(9)
	}
	return map[string]any{"messageId": "plain", "stopReason": "end_turn"}, nil
}

// fakeAgentDefinition launches this test binary as the agent in the given mode.
func fakeAgentDefinition(t *testing.T, mode string) Agent {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Agent{Name: "fixture", Event: "fixture", Protocol: 1, Resolve: func(Settings, string) (Launch, error) {
		env := append(os.Environ(), fakeAgentEnv+"=1", fakeAgentModeEnv+"="+mode)
		return Launch{Binary: executable, Version: "1.0.0", Env: env, Key: mode}, nil
	}}
}

// recorder captures the events a Manager publishes.
type recorder struct {
	mu     sync.Mutex
	events []recordedEvent
}

type recordedEvent struct {
	name    string
	payload any
}

func (r *recorder) emit(name string, payload any) {
	r.mu.Lock()
	r.events = append(r.events, recordedEvent{name, payload})
	r.mu.Unlock()
}

func (r *recorder) chat(token string) []ChatEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []ChatEvent
	for _, event := range r.events {
		if chat, ok := event.payload.(ChatEvent); ok && chat.Token == token {
			out = append(out, chat)
		}
	}
	return out
}

func (r *recorder) find(name string) (any, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, event := range r.events {
		if event.name == name {
			return event.payload, true
		}
	}
	return nil, false
}

func newFakeAgentManager(t *testing.T, mode string) (*Manager, *recorder) {
	t.Helper()
	store := NewSettingsStore(t.TempDir())
	if _, err := store.Save(Settings{Enabled: true, DisableBuiltinMCP: true}); err != nil {
		t.Fatal(err)
	}
	manager := NewAgentManager(store, fakeAgentDefinition(t, mode))
	events := &recorder{}
	manager.SetEmitter(events.emit)
	t.Cleanup(manager.Shutdown)
	return manager, events
}

func waitUntil(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func logHas(manager *Manager, text string) bool {
	for _, line := range manager.Log() {
		if strings.Contains(line, text) {
			return true
		}
	}
	return false
}
