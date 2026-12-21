package codestudio

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agenttask"
	"github.com/Andrea-Cavallo/adOmnia/internal/milk"
)

func csa2ACPRuntime(t *testing.T, skipPermissions bool) (*milk.Manager, *AgentTaskRuntime, string) {
	t.Helper()
	helper := csa2BuildHelper(t)
	store := milk.NewSettingsStore(t.TempDir())
	settings := milk.Settings{Enabled: true, DisableBuiltinMCP: true, SkipPermissions: skipPermissions}
	if _, err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	agent := milk.Agent{
		Name: "fixture", Event: "fixture", Protocol: 1,
		Resolve: func(milk.Settings, string) (milk.Launch, error) {
			return milk.Launch{
				Binary: helper, Version: "1.0.0", Key: "csa2",
				Env: append(os.Environ(), "CSA2_ACP=1"),
			}, nil
		},
	}
	manager := milk.NewAgentManager(store, agent)
	t.Cleanup(manager.Shutdown)
	root := t.TempDir()
	manager.SetActiveWorkspace(root)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if manager.Status().State == milk.StateReady {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if manager.Status().State != milk.StateReady {
		t.Skipf("fake ACP agent did not become ready: %+v", manager.Status())
	}
	runtime := NewAgentTaskRuntime(map[string]*milk.Manager{"fixture": manager})
	return manager, runtime, root
}

func csa2CollectionPublisher() (func(agenttask.Event), func() []agenttask.Event) {
	var mu sync.Mutex
	var events []agenttask.Event
	publish := func(event agenttask.Event) {
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
	}
	snapshot := func() []agenttask.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]agenttask.Event(nil), events...)
	}
	return publish, snapshot
}

func TestCSA2AgentTaskRuntimeFakeAgentSuccessRefusalAndEvents(t *testing.T) {
	_, runtime, root := csa2ACPRuntime(t, false)
	request := func(message string) agenttask.RunRequest {
		return agenttask.RunRequest{
			Task:    agenttask.Task{Agent: "fixture", Root: root},
			Attempt: agenttask.Attempt{ID: "attempt-" + strings.ReplaceAll(message, " ", "-")},
			Message: message,
		}
	}
	publish, events := csa2CollectionPublisher()
	if err := runtime.Run(context.Background(), request("events"), publish); err != nil {
		t.Fatalf("events turn: %v", err)
	}
	seenEnd := false
	for _, event := range events() {
		if event.Kind == "end" && event.Message == "end_turn" {
			seenEnd = true
		}
	}
	if !seenEnd {
		t.Fatalf("end event not published: %+v", events())
	}

	publish, events = csa2CollectionPublisher()
	if err := runtime.Run(context.Background(), request("refusal"), publish); err == nil || !strings.Contains(err.Error(), "stopped before completing") {
		t.Fatalf("refusal error = %v", err)
	}
	seenEnd = false
	for _, event := range events() {
		if event.Kind == "end" && event.Message == "refusal" {
			seenEnd = true
		}
	}
	if !seenEnd {
		t.Fatalf("refusal end event missing: %+v", events())
	}

	// Unknown agent still reports a clear error.
	if err := runtime.Run(context.Background(), agenttask.RunRequest{Task: agenttask.Task{Agent: "missing"}}, publish); err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("missing agent = %v", err)
	}
}

func TestCSA2AgentTaskRuntimeFakeAgentPermissionFlow(t *testing.T) {
	manager, runtime, root := csa2ACPRuntime(t, false)
	publish, events := csa2CollectionPublisher()
	managerRef := manager
	seenPermission := false
	wrapped := func(event agenttask.Event) {
		publish(event)
		if event.Kind == "permission" && event.RequestID != "" {
			seenPermission = true
			managerRef.RespondPermission(event.RequestID, true)
		}
	}
	request := agenttask.RunRequest{
		Task:    agenttask.Task{Agent: "fixture", Root: root},
		Attempt: agenttask.Attempt{ID: "attempt-permission"},
		Message: "permission please",
	}
	if err := runtime.Run(context.Background(), request, wrapped); err != nil {
		t.Fatalf("permission turn: %v", err)
	}
	if !seenPermission {
		t.Fatalf("permission event not forwarded: %+v", events())
	}
	resolved := false
	for _, event := range events() {
		if event.Kind == "permission_resolved" && event.Message == "allowed" {
			resolved = true
		}
	}
	if !resolved {
		t.Fatalf("permission resolution not published: %+v", events())
	}
}

func TestCSA2AgentTaskRuntimeFakeAgentAutoPermission(t *testing.T) {
	_, runtime, root := csa2ACPRuntime(t, true)
	publish, events := csa2CollectionPublisher()
	request := agenttask.RunRequest{
		Task:    agenttask.Task{Agent: "fixture", Root: root},
		Attempt: agenttask.Attempt{ID: "attempt-auto-permission"},
		Message: "autopermission run",
	}
	if err := runtime.Run(context.Background(), request, publish); err != nil {
		t.Fatalf("auto permission turn: %v", err)
	}
	resolved := false
	for _, event := range events() {
		if event.Kind == "permission_resolved" && event.ToolName == "Run tests" && event.ToolStatus == "rule: shell" && event.Message == "allowed" {
			resolved = true
		}
	}
	if !resolved {
		t.Fatalf("auto permission event not published: %+v", events())
	}
}
