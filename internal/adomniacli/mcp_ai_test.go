package adomniacli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agentcontrol"
)

// isolateUserConfig points os.UserConfigDir at a temporary folder: it reads
// APPDATA on Windows, XDG_CONFIG_HOME on Linux and HOME on macOS.
func isolateUserConfig(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	for _, name := range []string{"APPDATA", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(name, base)
	}
	return base
}

// The ai_* tools pilot the running desktop app, so they must keep the same
// gates as the other app-lane tools: --write for mutating/executing tools and
// a reachable desktop bridge for every tool.

func TestAIToolsRequireWriteGate(t *testing.T) {
	server := &mcpServer{} // allowWrite is false
	for _, name := range []string{
		"ai_connection_save", "ai_connection_delete", "ai_connection_default",
		"ai_request_save", "ai_request_delete", "ai_request_run",
		"ai_stress_start", "ai_stress_cancel",
		"ai_agent_thread_create", "ai_agent_thread_delete",
		"ai_agent_turn_start", "ai_agent_turn_cancel", "ai_agent_approval_resolve",
	} {
		if !aiWriteTools[name] {
			t.Errorf("%s must be in aiWriteTools", name)
		}
		if _, err := server.callAITool(name, json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "--write") {
			t.Errorf("%s without --write = %v, want the write gate error", name, err)
		}
	}
	for _, name := range []string{
		"ai_context", "ai_connections_list", "ai_connection_models", "ai_models_discover",
		"ai_requests_list", "ai_stress_status", "ai_agent_threads", "ai_agent_turns", "ai_agent_approvals",
	} {
		if aiWriteTools[name] {
			t.Errorf("read-only %s must not be in aiWriteTools", name)
		}
	}
}

func TestAIToolsNeedTheRunningApp(t *testing.T) {
	previous := appOpen
	appOpen = func() bool { return false }
	t.Cleanup(func() { appOpen = previous })

	server := &mcpServer{allowWrite: true}
	if _, err := server.callAITool("ai_context", json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "adOmnia is not open") {
		t.Errorf("ai_context without the app = %v, want the not-open error", err)
	}
	// The write gate fires before the app check.
	locked := &mcpServer{}
	if _, err := locked.callAITool("ai_request_run", json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Errorf("ai_request_run without --write = %v, want the write gate error first", err)
	}
}

// startFakeAppBridge points the app-lane discovery directory at a temp folder
// and starts a bridge that echoes the operation and its arguments.
func startFakeAppBridge(t *testing.T) *agentcontrol.Server {
	t.Helper()
	isolateUserConfig(t)
	directory, err := agentcontrol.Directory()
	if err != nil {
		t.Fatalf("bridge directory: %v", err)
	}
	server, err := agentcontrol.Start(directory, func(_ context.Context, request agentcontrol.Request) (any, error) {
		return map[string]any{"operation": request.Operation, "arguments": request.Arguments}, nil
	})
	if err != nil {
		t.Fatalf("start fake bridge: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	previous := appOpen
	appOpen = func() bool { return true }
	t.Cleanup(func() { appOpen = previous })
	return server
}

func TestAIToolPilotsTheRunningApp(t *testing.T) {
	startFakeAppBridge(t)
	server := &mcpServer{allowWrite: true}

	text, err := server.callAITool("ai_context", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("ai_context: %v", err)
	}
	var reply map[string]any
	if err := json.Unmarshal([]byte(text), &reply); err != nil {
		t.Fatalf("ai_context reply is not JSON: %v\n%s", err, text)
	}
	if reply["operation"] != "ai_context" {
		t.Errorf("operation = %v, want ai_context", reply["operation"])
	}

	// Arguments cross the bridge unchanged, write tools included.
	text, err = server.callAITool("ai_request_run", json.RawMessage(`{"requestId":"req-1","workspaceId":"ws-1"}`))
	if err != nil {
		t.Fatalf("ai_request_run: %v", err)
	}
	if err := json.Unmarshal([]byte(text), &reply); err != nil {
		t.Fatalf("ai_request_run reply is not JSON: %v", err)
	}
	arguments, _ := reply["arguments"].(map[string]any)
	if arguments["requestId"] != "req-1" || arguments["workspaceId"] != "ws-1" {
		t.Errorf("arguments = %v, want requestId and workspaceId passthrough", arguments)
	}
}

func TestAIToolRejectsInvalidArguments(t *testing.T) {
	startFakeAppBridge(t)
	server := &mcpServer{allowWrite: true}
	if _, err := server.callAITool("ai_context", json.RawMessage(`{"broken"`)); err == nil || !strings.Contains(err.Error(), "invalid arguments") {
		t.Errorf("ai_context with malformed JSON = %v, want the invalid arguments error", err)
	}
}

func TestMCPToolsIncludeTheAITools(t *testing.T) {
	names := map[string]bool{}
	for _, tool := range mcpTools() {
		names[tool.Name] = true
	}
	for _, tool := range mcpAITools() {
		if !names[tool.Name] {
			t.Errorf("mcpTools() is missing %s", tool.Name)
		}
		if !aiTool(tool.Name) {
			t.Errorf("%s must match the ai_ prefix routing", tool.Name)
		}
	}
	if aiTool("collection_list_requests") || aiTool("ide_open") {
		t.Error("non-AI tools must not match the ai_ prefix routing")
	}
	if len(mcpAITools()) != len(aiWriteTools)+9 {
		t.Errorf("mcpAITools() = %d tools, want %d write + 9 read-only", len(mcpAITools()), len(aiWriteTools))
	}
}

// The discovery directory must stay the per-user one: the fake bridge test
// relies on isolateUserConfig, and a regression here would make the CLI
// probe the developer's real app during tests.
func TestAIBridgeDirectoryFollowsUserConfigDir(t *testing.T) {
	base := isolateUserConfig(t)
	directory, err := agentcontrol.Directory()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(directory, base) || filepath.Base(filepath.Dir(directory)) != "adOmnia" {
		t.Errorf("directory = %s, want it under %s/adOmnia", directory, base)
	}
}
