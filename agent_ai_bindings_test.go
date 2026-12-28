package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agentcontrol"
)

// fakeOpenAIProvider answers OpenAI chat completions with a fixed text and
// usage, so the AI operations can be driven end to end without a real provider.
func fakeOpenAIProvider(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{
			"id": "chatcmpl-smoke", "model": "gpt-test",
			"choices": [{"index": 0, "message": {"role": "assistant", "content": "Hello from the fake provider"}, "finish_reason": "stop"}],
			"usage": {"prompt_tokens": 11, "completion_tokens": 7, "total_tokens": 18}
		}`)
	}))
	t.Cleanup(server.Close)
	return server
}

// startAIBridge starts a real desktop bridge with the AI operations and
// returns a caller bound to it.
func startAIBridge(t *testing.T, ai *AIRequests, agent *AgentMode) (string, *agentcontrol.Server) {
	t.Helper()
	directory := t.TempDir()
	router := &agentcontrol.Router{AppOperations: agentAIOperations(ai, agent, nil)}
	server, err := agentcontrol.Start(directory, router.Handle)
	if err != nil {
		t.Fatalf("start bridge: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	return directory, server
}

func callAIOperation(t *testing.T, directory, operation string, args map[string]any) map[string]any {
	t.Helper()
	value, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{Operation: operation, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", operation, err)
	}
	decoded, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("%s: unexpected reply type %T", operation, value)
	}
	return decoded
}

func assertAIContext(t *testing.T, directory string) {
	t.Helper()
	ctx := callAIOperation(t, directory, "ai_context", map[string]any{})
	if ctx["activeWorkspaceId"] != "ws-1" {
		t.Errorf("activeWorkspaceId = %v, want ws-1", ctx["activeWorkspaceId"])
	}
	workspaces, _ := ctx["workspaces"].([]any)
	if len(workspaces) != 1 {
		t.Errorf("workspaces = %v, want 1", workspaces)
	}
	environments, _ := ctx["environments"].([]any)
	if len(environments) != 1 {
		t.Errorf("environments = %v, want 1", environments)
	}
	collections, _ := ctx["collections"].([]any)
	if len(collections) != 2 {
		t.Errorf("collections = %v, want 2 (API + Sockets)", collections)
	}
}

func TestAIBridgeContextAndConnections(t *testing.T) {
	seedMainTestWorkspace(t)
	provider := fakeOpenAIProvider(t)
	ai := newWiredAIRequests(nil)
	agent, err := newWiredAgentMode(ai)
	if err != nil {
		t.Fatalf("agent mode: %v", err)
	}
	// attachDesktop wires the emitter to Wails in production; the bridge test
	// uses a no-op emitter so turns can run without a desktop application.
	agent.service.SetEventEmitter(func(event string, payload any) {})
	directory, _ := startAIBridge(t, ai, agent)

	assertAIContext(t, directory)

	// Save a local connection (no keyring involved) through the bridge. Save
	// replies with the bare connections array, so read it with a raw call.
	if _, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
		Operation: "ai_connection_save",
		Arguments: map[string]any{"connection": map[string]any{
			"kind": "local", "label": "Fake local", "baseUrl": provider.URL + "/v1", "model": "gpt-test",
		}},
	}); err != nil {
		t.Fatalf("ai_connection_save: %v", err)
	}

	// List replies are bare JSON arrays too.
	raw, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{Operation: "ai_connections_list", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("ai_connections_list: %v", err)
	}
	arr, ok := raw.([]any)
	if !ok || len(arr) != 1 {
		t.Fatalf("ai_connections_list = %#v, want one connection", raw)
	}
	connection := arr[0].(map[string]any)
	connectionID, _ := connection["id"].(string)
	if connectionID == "" {
		t.Fatal("connection id is empty")
	}
	if connection["hasKey"] != false {
		t.Errorf("hasKey = %v, want false for a local connection", connection["hasKey"])
	}

	// Save and run an AI request against the fake provider.
	saveRaw, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
		Operation: "ai_request_save",
		Arguments: map[string]any{"request": map[string]any{
			"name": "Smoke greeting", "connectionId": connectionID, "model": "gpt-test",
			"messages": []any{map[string]any{"role": "user", "blocks": []any{map[string]any{"type": "text", "text": "Say hi"}}}},
			"settings": map[string]any{"stream": false},
		}},
	})
	if err != nil {
		t.Fatalf("ai_request_save: %v", err)
	}
	savedRequests, ok := saveRaw.([]any)
	if !ok || len(savedRequests) != 1 {
		t.Fatalf("ai_request_save = %#v, want one request", saveRaw)
	}
	requestID := savedRequests[0].(map[string]any)["id"].(string)

	runRaw, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
		Operation: "ai_request_run",
		Arguments: map[string]any{"requestId": requestID, "workspaceId": "ws-1", "environmentId": "env-1"},
	})
	if err != nil {
		t.Fatalf("ai_request_run: %v", err)
	}
	completion := runRaw.(map[string]any)
	if completion["text"] != "Hello from the fake provider" {
		t.Errorf("completion text = %v", completion["text"])
	}
	usage, _ := completion["usage"].(map[string]any)
	if usage["input"] != float64(11) && usage["input"] != 11 {
		t.Errorf("usage = %v, want input 11", usage)
	}

	// Stress run: start, poll to completion, check the aggregate.
	startRaw, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
		Operation: "ai_stress_start",
		Arguments: map[string]any{"requestId": requestID, "runs": 2, "concurrency": 1, "workspaceId": "ws-1", "environmentId": "env-1"},
	})
	if err != nil {
		t.Fatalf("ai_stress_start: %v", err)
	}
	runID := startRaw.(map[string]any)["runId"].(string)
	var status map[string]any
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		raw, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
			Operation: "ai_stress_status", Arguments: map[string]any{"runId": runID},
		})
		if err != nil {
			t.Fatalf("ai_stress_status: %v", err)
		}
		status = raw.(map[string]any)
		if status["state"] != "running" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if status["state"] != "done" {
		t.Fatalf("stress state = %v, want done (status %v)", status["state"], status)
	}
	result := status["result"].(map[string]any)
	if result["succeeded"] != float64(2) && result["succeeded"] != 2 {
		t.Errorf("stress succeeded = %v, want 2", result["succeeded"])
	}
	tokens := result["tokens"].(map[string]any)
	if tokens["input"] != float64(22) && tokens["input"] != 22 {
		t.Errorf("stress tokens.input = %v, want 22 (2 runs x 11)", tokens["input"])
	}

	// Agent mode: create a thread, start a turn, read the finished turn.
	threadRaw, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
		Operation: "ai_agent_thread_create",
		Arguments: map[string]any{
			"title": "MCP smoke thread", "workspace": "api", "workspaceId": "ws-1",
			"collection": "coll-1", "environment": "env-1",
			"connectionId": connectionID, "model": "gpt-test", "mode": "ask",
			"allowedHosts": []any{"127.0.0.1"},
		},
	})
	if err != nil {
		t.Fatalf("ai_agent_thread_create: %v", err)
	}
	thread := threadRaw.(map[string]any)
	chatID := thread["id"].(string)

	turnRaw, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
		Operation: "ai_agent_turn_start",
		Arguments: map[string]any{
			"chatId": chatID, "workspace": "api", "workspaceId": "ws-1",
			"prompt": "Hello agent", "maxSteps": 2,
		},
	})
	if err != nil {
		t.Fatalf("ai_agent_turn_start: %v", err)
	}
	if turnRaw.(map[string]any)["status"] != "running" {
		t.Errorf("turn status = %v, want running", turnRaw.(map[string]any)["status"])
	}

	var turns []any
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		raw, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
			Operation: "ai_agent_turns",
			Arguments: map[string]any{"chatId": chatID, "workspace": "api", "workspaceId": "ws-1"},
		})
		if err != nil {
			t.Fatalf("ai_agent_turns: %v", err)
		}
		turns = raw.([]any)
		if len(turns) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(turns) != 1 {
		t.Fatalf("turns = %d, want 1", len(turns))
	}
	turn := turns[0].(map[string]any)
	if turn["text"] != "Hello from the fake provider" {
		t.Errorf("turn text = %v", turn["text"])
	}

	// Thread listing sees the thread; deletion removes it.
	threadsRaw, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
		Operation: "ai_agent_threads", Arguments: map[string]any{"workspace": "api", "workspaceId": "ws-1"},
	})
	if err != nil {
		t.Fatalf("ai_agent_threads: %v", err)
	}
	if len(threadsRaw.([]any)) != 1 {
		t.Errorf("ai_agent_threads = %d, want 1", len(threadsRaw.([]any)))
	}
	// "workspace" is optional everywhere: the default finds what was created in "api".
	threadsRaw, err = agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
		Operation: "ai_agent_threads", Arguments: map[string]any{"workspaceId": "ws-1"},
	})
	if err != nil || len(threadsRaw.([]any)) != 1 {
		t.Errorf("ai_agent_threads without workspace = %v, %v", threadsRaw, err)
	}
	if _, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
		Operation: "ai_agent_turn_start", Arguments: map[string]any{"chatId": "missing", "workspaceId": "ws-1", "prompt": "hi"},
	}); err == nil {
		t.Error("a turn on an unknown thread must fail at once, not in the background")
	}
	if _, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
		Operation: "ai_agent_thread_delete",
		Arguments: map[string]any{"chatId": chatID, "workspace": "api", "workspaceId": "ws-1"},
	}); err != nil {
		t.Fatalf("ai_agent_thread_delete: %v", err)
	}
}

func TestAIBridgeValidatesArguments(t *testing.T) {
	seedMainTestWorkspace(t)
	ai := newWiredAIRequests(nil)
	agent, err := newWiredAgentMode(ai)
	if err != nil {
		t.Fatalf("agent mode: %v", err)
	}
	directory, _ := startAIBridge(t, ai, agent)

	for _, operation := range []string{"ai_request_run", "ai_stress_start", "ai_agent_turn_start", "ai_connection_delete", "ai_stress_status"} {
		if _, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{Operation: operation, Arguments: map[string]any{}}); err == nil {
			t.Errorf("%s with empty arguments: want error", operation)
		}
	}
	if _, err := agentcontrol.Call(context.Background(), directory, agentcontrol.Request{
		Operation: "ai_agent_thread_create",
		Arguments: map[string]any{"title": "no workspace"},
	}); err == nil {
		t.Error("ai_agent_thread_create without workspaceId: want error")
	}
}
