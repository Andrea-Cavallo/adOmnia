package milk

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
)

type covMilkNopWriteCloser struct{}

func (covMilkNopWriteCloser) Write(data []byte) (int, error) { return len(data), nil }
func (covMilkNopWriteCloser) Close() error                   { return nil }

func covMilkSessionManager(t *testing.T) (*Manager, *connPair) {
	t.Helper()
	manager := NewAgentManager(NewSettingsStore(t.TempDir()), Agent{Name: "fixture", Event: "fixture", Protocol: 1})
	manager.settings.DisableBuiltinMCP = true
	pair := newConnPair(t, &handler{manager: manager})
	manager.current = &process{conn: pair.conn}
	return manager, pair
}

func TestCovMilkManagerStartSkipsResolveWhenAlreadyActive(t *testing.T) {
	store := NewSettingsStore(t.TempDir())
	if _, err := store.Save(Settings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	resolveCalls := 0
	manager := NewAgentManager(store, Agent{Name: "fixture", Resolve: func(Settings, string) (Launch, error) {
		resolveCalls++
		return Launch{}, nil
	}})
	manager.current = &process{}
	if err := manager.Start(); err != nil {
		t.Fatal(err)
	}
	manager.current = nil
	manager.launching = true
	if err := manager.Start(); err != nil {
		t.Fatal(err)
	}
	if resolveCalls != 0 {
		t.Fatalf("Start() resolved %d times while already active", resolveCalls)
	}
}

func TestCovMilkManagerNeedsRelaunchChecksProjectCommand(t *testing.T) {
	resolveCalls := 0
	manager := NewAgentManager(NewSettingsStore(t.TempDir()), Agent{
		Name: "fixture",
		Resolve: func(Settings, string) (Launch, error) {
			resolveCalls++
			return Launch{Key: "new"}, nil
		},
	})
	if manager.needsRelaunch(t.TempDir()) || resolveCalls != 0 {
		t.Fatal("a project-independent agent requested a relaunch")
	}

	manager.agent.ProjectScoped = true
	manager.agent.Resolve = func(Settings, string) (Launch, error) {
		return Launch{}, errors.New("resolve failed")
	}
	if manager.needsRelaunch(t.TempDir()) {
		t.Fatal("a resolve failure requested a relaunch")
	}
	manager.agent.Resolve = func(Settings, string) (Launch, error) {
		return Launch{Key: "same"}, nil
	}
	manager.launchKey = "same"
	if manager.needsRelaunch(t.TempDir()) {
		t.Fatal("an unchanged launch key requested a relaunch")
	}
	manager.launchKey = "old"
	if !manager.needsRelaunch(t.TempDir()) {
		t.Fatal("a changed project launch key did not request a relaunch")
	}
}

func TestCovMilkSetActiveWorkspaceRestartsForChangedProjectCommand(t *testing.T) {
	store := NewSettingsStore(t.TempDir())
	if _, err := store.Save(Settings{Enabled: true, DisableBuiltinMCP: true}); err != nil {
		t.Fatal(err)
	}
	var resolveCalls atomic.Int32
	manager := NewAgentManager(store, Agent{
		Name:          "fixture",
		Event:         "fixture",
		ProjectScoped: true,
		Resolve: func(Settings, string) (Launch, error) {
			if resolveCalls.Add(1) == 1 {
				return Launch{Key: "new"}, nil
			}
			return Launch{}, errors.New("stop after restart")
		},
	})
	manager.launchKey = "old"
	exited := make(chan struct{})
	close(exited)
	manager.current = &process{cmd: &exec.Cmd{}, stdin: covMilkNopWriteCloser{}, exited: exited}
	t.Cleanup(manager.Shutdown)
	root := t.TempDir()

	manager.SetActiveWorkspace(root)
	waitUntil(t, "project-scoped restart", func() bool {
		manager.mu.Lock()
		launching := manager.launching
		manager.mu.Unlock()
		return resolveCalls.Load() >= 2 && manager.Status().State == StateError && !launching
	})
	if got := resolveCalls.Load(); got != 2 {
		t.Fatalf("Resolve() calls = %d, want relaunch check and restart", got)
	}
}

func TestCovMilkSessionForWrapsProtocolFailure(t *testing.T) {
	manager, pair := covMilkSessionManager(t)
	go func() {
		wire := pair.readClientLine(t)
		writeLine(t, pair.agentToClient, map[string]any{
			"jsonrpc": "2.0",
			"id":      jsonv1.RawMessage(wire["id"]),
			"error":   map[string]any{"code": -32000, "message": "no session"},
		})
	}()

	if _, err := manager.sessionFor(t.TempDir(), ""); err == nil || !strings.Contains(err.Error(), "cannot open fixture session") {
		t.Fatalf("sessionFor() error = %v, want wrapped protocol failure", err)
	}
}

func TestCovMilkSessionForRejectsMissingSessionID(t *testing.T) {
	manager, pair := covMilkSessionManager(t)
	go func() {
		wire := pair.readClientLine(t)
		writeLine(t, pair.agentToClient, map[string]any{
			"jsonrpc": "2.0",
			"id":      jsonv1.RawMessage(wire["id"]),
			"result":  map[string]any{},
		})
	}()

	if _, err := manager.sessionFor(t.TempDir(), ""); err == nil || !strings.Contains(err.Error(), "agent returned no session ID") {
		t.Fatalf("sessionFor() error = %v, want missing session ID", err)
	}
}

func TestCovMilkSessionForDetectsProcessReplacement(t *testing.T) {
	manager, pair := covMilkSessionManager(t)
	go func() {
		wire := pair.readClientLine(t)
		manager.mu.Lock()
		manager.current = nil
		manager.mu.Unlock()
		writeLine(t, pair.agentToClient, map[string]any{
			"jsonrpc": "2.0",
			"id":      jsonv1.RawMessage(wire["id"]),
			"result":  map[string]any{"sessionId": "replaced"},
		})
	}()

	if _, err := manager.sessionFor(t.TempDir(), ""); !errors.Is(err, ErrClosed) {
		t.Fatalf("sessionFor() error = %v, want ErrClosed after process replacement", err)
	}
}

func TestCovMilkSessionForNormalizesModelControl(t *testing.T) {
	manager, pair := covMilkSessionManager(t)
	go func() {
		wire := pair.readClientLine(t)
		writeLine(t, pair.agentToClient, map[string]any{
			"jsonrpc": "2.0",
			"id":      jsonv1.RawMessage(wire["id"]),
			"result": map[string]any{
				"sessionId":     "session",
				"configOptions": []map[string]any{{"id": "model", "type": "select", "currentValue": "one"}},
				"models": map[string]any{
					"currentModelId":  "one",
					"availableModels": []map[string]string{{"modelId": "one", "name": "One"}, {"modelId": "two", "name": "Two"}},
				},
			},
		})
	}()
	root := t.TempDir()
	if _, err := manager.sessionFor(root, ""); err != nil {
		t.Fatal(err)
	}

	manager.mu.Lock()
	controls := append([]SessionControl(nil), manager.controls[root]...)
	manager.mu.Unlock()
	if len(controls) != 1 || controls[0].ID != "model" || controls[0].Category == "" {
		t.Fatalf("normalized controls = %+v", controls)
	}
	if controls[0].Category != "model" {
		t.Fatalf("model category = %q, want model", controls[0].Category)
	}
}

func TestCovMilkForgetScopedSessionFindsScopeSuffix(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	chatKey := sessionMapKey("/old/root", "")
	taskKey := sessionMapKey("/old/root", "task")
	manager.sessions[chatKey] = "chat"
	manager.sessions[taskKey] = "task-session"
	manager.rootBySession["task-session"] = "/old/root"
	manager.scopeBySession["task-session"] = "task"
	manager.turns["task-session"] = "token"
	manager.ambient["task-session"] = "ambient"

	manager.ForgetScopedSession("/different/root", " task ")
	if _, exists := manager.sessions[taskKey]; exists {
		t.Fatal("scoped session was not found by its suffix")
	}
	for name, values := range map[string]map[string]string{
		"rootBySession":  manager.rootBySession,
		"scopeBySession": manager.scopeBySession,
		"turns":          manager.turns,
		"ambient":        manager.ambient,
	} {
		if _, exists := values["task-session"]; exists {
			t.Errorf("%s still references the forgotten session", name)
		}
	}
	if manager.sessions[chatKey] != "chat" {
		t.Fatal("forgetting a scoped session removed the chat")
	}
}

func TestCovMilkPromptRejectsAmbientTurn(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	root := t.TempDir()
	manager.status.State = StateReady
	manager.sessions[root] = "session"
	manager.ambient["session"] = "background"

	if _, err := manager.Prompt(context.Background(), PromptRequest{Token: "token", Message: "hello", Root: root}); err == nil || !strings.Contains(err.Error(), "background agent") {
		t.Fatalf("Prompt() error = %v, want ambient-turn rejection", err)
	}
}

func TestCovMilkPromptReturnsSessionOpenFailure(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	manager.status.State = StateReady

	if _, err := manager.Prompt(context.Background(), PromptRequest{Token: "token", Message: "hello", Root: t.TempDir()}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Prompt() error = %v, want session open ErrClosed", err)
	}
}

func TestCovMilkPromptReleasesTurnWhenConnectionIsLost(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	root := t.TempDir()
	manager.status.State = StateReady
	manager.sessions[root] = "session"

	if _, err := manager.Prompt(context.Background(), PromptRequest{Token: "token", Message: "hello", Root: root}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Prompt() error = %v, want ErrClosed", err)
	}
	manager.mu.Lock()
	turns := len(manager.turns)
	manager.mu.Unlock()
	if turns != 0 {
		t.Fatalf("turn registration leaked after connection failure: %d", turns)
	}
}

func TestCovMilkPromptValidatesImagesBeforeLifecycle(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	request := PromptRequest{
		Token:   "token",
		Message: "hello",
		Root:    t.TempDir(),
		Images:  make([]ImageAttachment, 5),
	}
	if _, err := manager.Prompt(context.Background(), request); err == nil || !strings.Contains(err.Error(), "at most four") {
		t.Fatalf("Prompt() error = %v, want image validation failure", err)
	}
}

func TestCovMilkPromptReturnsWakeFailure(t *testing.T) {
	store := NewSettingsStore(t.TempDir())
	if _, err := store.Save(Settings{Enabled: true, DisableBuiltinMCP: true}); err != nil {
		t.Fatal(err)
	}
	manager := NewAgentManager(store, Agent{Name: "fixture", Event: "fixture", Resolve: func(Settings, string) (Launch, error) {
		return Launch{}, errors.New("resolve failed")
	}})
	manager.idleStopped = true
	manager.status.State = StateReady
	t.Cleanup(manager.Shutdown)

	if _, err := manager.Prompt(context.Background(), PromptRequest{Token: "token", Message: "hello", Root: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "resolve failed") {
		t.Fatalf("Prompt() error = %v, want wake failure", err)
	}
}

func TestCovMilkCancelSessionWithoutConnectionIsNoOp(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	manager.CancelSession("missing")
}

func TestCovMilkInstallRejectsConcurrentInstallation(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	manager.status.State = StateInstalling
	status, err := manager.Install(context.Background())
	if err == nil || !strings.Contains(err.Error(), "already being installed") {
		t.Fatalf("Install() error = %v, want concurrent-install rejection", err)
	}
	if status.State != StateInstalling {
		t.Fatalf("Install() status = %+v", status)
	}
}

func TestCovMilkAppendLogKeepsNewestEntries(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	for index := 0; index < maxLogLines+2; index++ {
		manager.appendLog(fmt.Sprintf("line-%d\r\n", index))
	}
	log := manager.Log()
	if len(log) != maxLogLines {
		t.Fatalf("log length = %d, want %d", len(log), maxLogLines)
	}
	if !strings.HasSuffix(log[0], " line-2") || !strings.HasSuffix(log[len(log)-1], fmt.Sprintf(" line-%d", maxLogLines+1)) {
		t.Fatalf("log retained wrong entries: first %q last %q", log[0], log[len(log)-1])
	}
}

func TestCovMilkRedactAgentTextDropsHostlessURL(t *testing.T) {
	redacted := RedactAgentText("see http:///private/path")
	if !strings.Contains(redacted, "<redacted-url>") || strings.Contains(redacted, "private") {
		t.Fatalf("RedactAgentText() = %q", redacted)
	}
}

func TestCovMilkProcessExitCodeWithoutProcessState(t *testing.T) {
	running := &process{cmd: &exec.Cmd{}}
	if code := running.exitCode(); code != nil {
		t.Fatalf("exitCode() = %d, want nil before process completion", *code)
	}
}
