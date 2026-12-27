package adomniacli

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
)

// AI tools pilot the AI features of the RUNNING adOmnia desktop app through
// the app lane of the desktop bridge (the same services the AI Studio panel
// uses): saved AI connections, saved AI requests, the AI stress runner and
// agent-mode threads. They need the app open; credentials never cross the
// bridge. Mutating and executing tools require --write.

const aiToolTimeout = 90 * time.Second

// aiWriteTools are the ai_* tools that mutate state or spend provider tokens.
var aiWriteTools = map[string]bool{
	"ai_connection_save":        true,
	"ai_connection_delete":      true,
	"ai_connection_default":     true,
	"ai_request_save":           true,
	"ai_request_delete":         true,
	"ai_request_run":            true,
	"ai_stress_start":           true,
	"ai_stress_cancel":          true,
	"ai_agent_thread_create":    true,
	"ai_agent_thread_delete":    true,
	"ai_agent_turn_start":       true,
	"ai_agent_turn_cancel":      true,
	"ai_agent_approval_resolve": true,
}

func aiTool(name string) bool { return strings.HasPrefix(name, "ai_") }

func mcpAITools() []mcpTool {
	str := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	intArg := func(description string) map[string]any {
		return map[string]any{"type": "integer", "description": description}
	}
	boolean := func(description string) map[string]any {
		return map[string]any{"type": "boolean", "description": description}
	}
	object := func(props map[string]any, required ...string) map[string]any {
		schema := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			schema["required"] = required
		}
		return schema
	}
	readOnly := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	write := map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": true}
	id := str("Id returned by the matching list operation.")
	scope := map[string]any{
		"workspace":   str("Thread workspace name; defaults to the app workspace (see ai_context)."),
		"workspaceId": str("Workspace id from ai_context (activeWorkspaceId)."),
	}
	threadRef := map[string]any{
		"chatId":      str("Thread id (chatId) from ai_agent_threads."),
		"workspace":   scope["workspace"],
		"workspaceId": scope["workspaceId"],
	}
	connection := map[string]any{"type": "object", "description": "Connection fields: kind (openrouter, routerai, anthropic, openai, compatible, local), label, baseUrl, model and optional write-only key (stored in the OS keyring, never returned).", "properties": map[string]any{
		"id": str("Existing connection id to update."), "kind": str("Connection kind."), "label": str("Display label."),
		"baseUrl": str("API base URL."), "key": str("Write-only API key."), "model": str("Default model."),
	}}
	request := map[string]any{"type": "object", "description": "Saved AI request fields: name, connectionId, model, system, messages (role + blocks with type/text), settings, variables, headers. Template variables use {{name}} and resolve from the request, the active environment and the secret stores.", "properties": map[string]any{
		"id": str("Existing request id to update."), "name": str("Request name."), "connectionId": str("Connection id; empty uses the default connection."),
		"model": str("Model override."), "system": str("System prompt."),
		"messages":  map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
		"settings":  map[string]any{"type": "object"},
		"variables": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
	}}
	runScope := map[string]any{
		"workspaceId":   str("Workspace id for secret resolution; optional."),
		"environmentId": str("Environment id from ai_context; empty uses the active environment."),
	}

	tools := []mcpTool{
		{"ai_context", "AI context", "Describe the AI surface of the running app: workspaces, environments, collections, saved AI connections and saved AI requests (ids and names, never credentials). Call this first to discover the ids the other ai_* tools need. Requires the adOmnia desktop app open.", object(map[string]any{}), readOnly},
		{"ai_connections_list", "List AI connections", "List saved AI connections (id, kind, label, baseUrl, model, hasKey, default). Keys never leave the OS keyring. Requires the app open.", object(map[string]any{}), readOnly},
		{"ai_connection_save", "Save an AI connection", "Create or update a saved AI connection. The optional key is write-only and lands in the OS keyring. Requires --write and the app open.", object(map[string]any{"connection": connection}, "connection"), write},
		{"ai_connection_delete", "Delete an AI connection", "Delete a saved AI connection and its OS keyring credential. Requires --write and the app open.", object(map[string]any{"id": id}, "id"), write},
		{"ai_connection_default", "Set default AI connection", "Make one saved connection the default used by requests without connectionId. Requires --write and the app open.", object(map[string]any{"id": id}, "id"), write},
		{"ai_connection_models", "List connection models", "Fetch the model catalog of one saved connection (the key is read server-side and never returned). Requires the app open.", object(map[string]any{"id": id}, "id"), readOnly},
		{"ai_models_discover", "Discover local models", "Probe well-known local OpenAI-compatible runtimes (Ollama, LM Studio, llama.cpp) and list their models. Requires the app open.", object(map[string]any{}), readOnly},
		{"ai_requests_list", "List saved AI requests", "List saved AI requests with ids, names, models and connection ids. Requires the app open.", object(map[string]any{}), readOnly},
		{"ai_request_save", "Save an AI request", "Create or update a saved AI request (prompt, system, model, connection, settings, template variables). Requires --write and the app open.", object(map[string]any{"request": request}, "request"), write},
		{"ai_request_delete", "Delete an AI request", "Delete a saved AI request. Requires --write and the app open.", object(map[string]any{"id": id}, "id"), write},
		{"ai_request_run", "Run an AI request", "Execute a saved AI request once against its connection and return the completion (text, usage, latency). Template variables resolve from the request, the environment and the secret stores; secrets are redacted from the reply. Spends provider tokens: requires --write and the app open.", object(mergeProps(map[string]any{"requestId": str("Saved request id from ai_requests_list.")}, runScope), "requestId"), write},
		{"ai_stress_start", "Start an AI stress run", "Run a saved AI request N times with C parallel workers on the app's AI stress runner. Returns a runId to poll with ai_stress_status. Spends provider tokens: requires --write and the app open.", object(mergeProps(map[string]any{
			"requestId": str("Saved request id."), "runs": intArg("Total runs, 1-500."), "concurrency": intArg("Parallel workers, 1-16 and not more than runs."),
		}, runScope), "requestId", "runs", "concurrency"), write},
		{"ai_stress_status", "AI stress run status", "Poll one AI stress run: state, progress and, when finished, the aggregate (latency p50/p90/p95/p99, token totals, provider-reported cost, grouped errors). Requires the app open.", object(map[string]any{"runId": str("Run id from ai_stress_start.")}, "runId"), readOnly},
		{"ai_stress_cancel", "Cancel an AI stress run", "Stop a running AI stress run. Requires --write and the app open.", object(map[string]any{"runId": str("Run id from ai_stress_start.")}, "runId"), write},
		{"ai_agent_threads", "List agent threads", "List agent-mode threads of a workspace scope (id, title, updatedAt). Requires the app open.", object(scope), readOnly},
		{"ai_agent_thread_create", "Create an agent thread", "Create an agent-mode thread bound to a collection, environment and AI connection. allowedHosts restricts every provider and tool call of the thread; mode 'ask' (default) approves every tool call, 'auto' skips approvals for allowedTools. Requires --write and the app open.", object(map[string]any{
			"title": str("Thread title."), "workspace": scope["workspace"], "workspaceId": scope["workspaceId"],
			"collection": str("Collection id from ai_context."), "environment": str("Environment id from ai_context."),
			"connectionId": str("AI connection id from ai_context."), "model": str("Model override."),
			"mode": str("ask or auto."), "allowedTools": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"allowedHosts": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"budgetTokens": intArg("Optional token budget."), "budgetRequests": intArg("Optional request budget."),
		}, "workspaceId", "collection"), write},
		{"ai_agent_thread_delete", "Delete an agent thread", "Delete an agent-mode thread and its history (no active turn). Requires --write and the app open.", object(threadRef, "chatId"), write},
		{"ai_agent_turns", "Read agent turns", "Read the completed turns of an agent thread (messages, text, usage, warnings, errors). Requires the app open.", object(threadRef, "chatId"), readOnly},
		{"ai_agent_turn_start", "Start an agent turn", "Send a prompt to an agent thread. The turn runs asynchronously in the app: poll ai_agent_turns and ai_agent_approvals, and answer tool approvals with ai_agent_approval_resolve. Spends provider tokens: requires --write and the app open.", object(mergeProps(threadRef, map[string]any{
			"prompt": str("The user prompt."), "systemPrompt": str("Optional system prompt override."), "maxSteps": intArg("Optional max agent steps."),
		}), "chatId", "prompt"), write},
		{"ai_agent_turn_cancel", "Cancel an agent turn", "Cancel the active turn of a thread. Requires --write and the app open.", object(threadRef, "chatId"), write},
		{"ai_agent_approvals", "List pending approvals", "List tool calls waiting for an approval decision in a workspace scope. Requires the app open.", object(scope), readOnly},
		{"ai_agent_approval_resolve", "Resolve an approval", "Allow or deny one pending tool call. Denying stops the turn. Requires --write and the app open.", object(mergeProps(threadRef, map[string]any{
			"turnId": str("Turn id from the approval."), "toolUseId": str("Tool use id from the approval."), "allow": boolean("true to allow, false to deny."),
		}), "chatId", "turnId", "toolUseId", "allow"), write},
	}
	return tools
}

// mergeProps joins argument property maps for tool schemas.
func mergeProps(base map[string]any, extra map[string]any) map[string]any {
	out := map[string]any{}
	maps.Copy(out, base)
	maps.Copy(out, extra)
	return out
}

// callAITool pilots one AI operation of the running desktop app through the
// app lane of the desktop bridge.
func (s *mcpServer) callAITool(name string, raw jsonv1.RawMessage) (string, error) {
	if aiWriteTools[name] {
		if err := s.requireWrite(); err != nil {
			return "", err
		}
	}
	var args map[string]any
	if len(raw) > 0 && string(raw) != "null" {
		if err := jsonv1.Unmarshal(raw, &args); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	if args == nil {
		args = map[string]any{}
	}
	if !appOpen() {
		return "", errors.New("adOmnia is not open: start the app, then call " + name + " again (AI tools pilot the running app)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), aiToolTimeout)
	defer cancel()
	result, err := appCall(ctx, name, args)
	if err != nil {
		return "", err
	}
	return jsonText(result)
}
