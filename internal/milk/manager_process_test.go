package milk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type turnCounter struct {
	begun, ended int
	root, agent  string
}

func (c *turnCounter) BeginTurn(root, agent string) func() {
	c.begun++
	c.root, c.agent = root, agent
	return func() { c.ended++ }
}

func TestFakeAgentStartsAndStreamsATurn(t *testing.T) {
	manager, events := newFakeAgentManager(t, "ok")
	root := t.TempDir()
	manager.SetActiveWorkspace(root)
	waitUntil(t, "agent ready", func() bool { return manager.Status().State == StateReady })

	status := manager.Status()
	if !status.Running || status.Version != "0.9.9-fake" || status.Capabilities.ProtocolVersion != 1 ||
		!status.Capabilities.CloseSession || !status.Capabilities.ResumeSession || !status.Capabilities.PromptImages {
		t.Fatalf("status = %+v", status)
	}
	waitUntil(t, "redacted stderr in log", func() bool { return logHas(manager, "fake agent booting") })
	if logHas(manager, "supersecret") {
		t.Fatal("agent secret reached the log")
	}

	var listened []string
	remove := manager.AddListener(func(name string, _ any) { listened = append(listened, name) })
	observer := &turnCounter{}
	manager.SetTurnObserver(observer)

	response, err := manager.Prompt(context.Background(), PromptRequest{Token: "t1", Message: "hello agent"})
	if err != nil {
		t.Fatal(err)
	}
	if response.Token != "t1" || response.MessageID != "msg-1" {
		t.Fatalf("response = %+v", response)
	}
	if observer.begun != 1 || observer.ended != 1 || observer.root != root || observer.agent != "fixture" {
		t.Fatalf("turn observer = %+v", observer)
	}
	remove()
	if len(listened) == 0 || !strings.HasPrefix(listened[0], "fixture.") {
		t.Fatalf("listener events = %v", listened)
	}

	kinds := map[string]ChatEvent{}
	for _, event := range events.chat("t1") {
		kinds[event.Kind] = event
	}
	for _, kind := range []string{"begin", "thought", "text", "tool", "plan", "warning", "route", "end"} {
		if _, ok := kinds[kind]; !ok {
			t.Fatalf("missing %q chat event: %+v", kind, events.chat("t1"))
		}
	}
	if kinds["text"].Reply != "Hi there" || kinds["end"].StopReason != "end_turn" || kinds["route"].Route.Agent != "coder" || kinds["warning"].Reply != "careful" {
		t.Fatalf("chat events = %+v", kinds)
	}
	if kinds["plan"].Plan[0].Content != "step one" {
		t.Fatalf("plan = %+v", kinds["plan"])
	}
	waitUntil(t, "status from auth and usage updates", func() bool {
		status := manager.Status()
		return status.Backend == "Claude Pro · fake" && status.Model == "served-model"
	})

	// A second prompt reuses the session; a scoped session gets its own.
	if _, err := manager.Prompt(context.Background(), PromptRequest{Token: "t2", Message: "plain", Root: root}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Prompt(context.Background(), PromptRequest{Token: "t3", Message: "plain", Root: root, SessionKey: "task-1"}); err != nil {
		t.Fatal(err)
	}
	manager.mu.Lock()
	chat, task := manager.sessions[root], manager.sessions[sessionMapKey(root, "task-1")]
	manager.mu.Unlock()
	if chat == "" || task == "" || chat == task {
		t.Fatalf("sessions chat=%q task=%q", chat, task)
	}
	manager.ForgetScopedSession(root, "task-1")
	manager.ResetSession(root)
	waitUntil(t, "sessions closed in the agent", func() bool { return logHas(manager, "closed") && logHas(manager, task) && logHas(manager, chat) })
}

func TestPromptValidationErrors(t *testing.T) {
	manager, _ := newFakeAgentManager(t, "ok")
	tests := []struct {
		name    string
		request PromptRequest
		want    string
	}{
		{"missing token", PromptRequest{Message: "x"}, "required"},
		{"missing message", PromptRequest{Token: "t", Message: "  "}, "required"},
		{"too large", PromptRequest{Token: "t", Message: strings.Repeat("a", maxPromptBytes+1)}, "exceeds"},
		{"not ready", PromptRequest{Token: "t", Message: "hi", Root: t.TempDir()}, "not ready"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := manager.Prompt(context.Background(), tt.request); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Prompt() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestPermissionRequestsAreAskedOrDecidedByRule(t *testing.T) {
	manager, events := newFakeAgentManager(t, "ok")
	root := t.TempDir()
	manager.SetActiveWorkspace(root)
	waitUntil(t, "agent ready", func() bool { return manager.Status().State == StateReady })

	// The user is asked and allows.
	go func() {
		waitUntil(t, "permission event", func() bool { _, ok := events.find("fixture.permission"); return ok })
		payload, _ := events.find("fixture.permission")
		request := payload.(PermissionEvent)
		manager.RespondPermission("unknown-id", false)
		manager.RespondPermission(request.RequestID, true)
	}()
	response, err := manager.Prompt(context.Background(), PromptRequest{Token: "p1", Message: "permission please"})
	if err != nil {
		t.Fatal(err)
	}
	if response.MessageID != "yes" {
		t.Fatalf("allowed permission answered %q", response.MessageID)
	}
	payload, _ := events.find("fixture.permission")
	if event := payload.(PermissionEvent); event.Title != "Run tests" || event.ToolCallID != "t2" || len(event.Options) != 2 {
		t.Fatalf("permission event = %+v", event)
	}
	if resolved, ok := events.find("fixture.permissionResolved"); !ok || resolved.(map[string]string)["outcome"] != "allowed" {
		t.Fatalf("resolution = %+v", resolved)
	}

	// A project rule denies without asking.
	manager.SetProjectPermissions(func(string) map[string]string { return map[string]string{permissionCategory("execute"): RuleDeny} })
	response, err = manager.Prompt(context.Background(), PromptRequest{Token: "p2", Message: "permission again"})
	if err != nil {
		t.Fatal(err)
	}
	if response.MessageID != "no" {
		t.Fatalf("rule-denied permission answered %q", response.MessageID)
	}
	if auto, ok := events.find("fixture.permissionAuto"); !ok || auto.(AutoPermissionEvent).Outcome != "denied" {
		t.Fatalf("auto permission = %+v", auto)
	}
}

func TestCancelPromptStopsTheRunningTurn(t *testing.T) {
	manager, _ := newFakeAgentManager(t, "ok")
	manager.SetActiveWorkspace(t.TempDir())
	waitUntil(t, "agent ready", func() bool { return manager.Status().State == StateReady })

	manager.CancelPrompt("nobody") // no running turn: nothing happens
	done := make(chan error, 1)
	go func() {
		_, err := manager.Prompt(context.Background(), PromptRequest{Token: "slow-1", Message: "slow turn"})
		done <- err
	}()
	waitUntil(t, "turn registered", func() bool {
		manager.mu.Lock()
		defer manager.mu.Unlock()
		return len(manager.turns) == 1
	})
	if _, err := manager.Prompt(context.Background(), PromptRequest{Token: "slow-2", Message: "slow again"}); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("concurrent prompt error = %v", err)
	}
	manager.CancelPrompt("slow-1")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("cancelled turn error = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("turn not cancelled")
	}
	// The turn can end before the agent has written the cancel to its log: wait for it.
	waitUntil(t, "session/cancel received by the agent", func() bool { return logHas(manager, "cancel sess-") })
}

func TestPromptTimeLimitAndParentCancellation(t *testing.T) {
	manager, _ := newFakeAgentManager(t, "ok")
	manager.SetActiveWorkspace(t.TempDir())
	waitUntil(t, "agent ready", func() bool { return manager.Status().State == StateReady })

	if _, err := manager.Prompt(context.Background(), PromptRequest{Token: "limit", Message: "slow turn", TimeLimit: 200 * time.Millisecond}); err == nil || !strings.Contains(err.Error(), "did not finish in time") {
		t.Fatalf("time limit error = %v", err)
	}
	waitUntil(t, "turn released", func() bool {
		manager.mu.Lock()
		defer manager.mu.Unlock()
		return len(manager.turns) == 0
	})
	parent, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	if _, err := manager.Prompt(parent, PromptRequest{Token: "parent", Message: "slow turn"}); err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("parent cancellation error = %v", err)
	}
}

func TestCrashTriggersRestartThenSuspension(t *testing.T) {
	saved := restartBackoff
	restartBackoff = []time.Duration{0}
	t.Cleanup(func() { restartBackoff = saved })
	manager, _ := newFakeAgentManager(t, "ok")
	manager.SetActiveWorkspace(t.TempDir())
	waitUntil(t, "agent ready", func() bool { return manager.Status().State == StateReady })

	if _, err := manager.Prompt(context.Background(), PromptRequest{Token: "c1", Message: "crash now"}); err == nil {
		t.Fatal("prompt to a crashing agent succeeded")
	}
	waitUntil(t, "restart after crash", func() bool {
		status := manager.Status()
		return status.State == StateReady && status.Restarts == 1
	})
	if !logHas(manager, "fixture process exited") {
		t.Fatal("crash not logged")
	}

	// A successful start resets the counter, so force the budget to be exhausted.
	manager.mu.Lock()
	manager.crashes = len(restartBackoff)
	manager.mu.Unlock()
	if _, err := manager.Prompt(context.Background(), PromptRequest{Token: "c2", Message: "crash again"}); err == nil {
		t.Fatal("prompt to a crashing agent succeeded")
	}
	waitUntil(t, "suspension", func() bool { return manager.Status().State == StateError })
	if !strings.Contains(manager.Status().Message, "temporarily disabled") {
		t.Fatalf("status = %+v", manager.Status())
	}
	if err := manager.Restart(); err != nil {
		t.Fatal(err)
	}
	if manager.Status().State != StateReady {
		t.Fatalf("status after Restart = %+v", manager.Status())
	}
}

func TestStartupFailuresAreExplained(t *testing.T) {
	tests := []struct {
		mode string
		want string
	}{
		{"fail", "could not resolve a network host"},
		{"silent-exit", "exited during startup (exit code 3)"},
		{"v2", "negotiated ACP version 2"},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			manager, _ := newFakeAgentManager(t, tt.mode)
			manager.mu.Lock()
			manager.root = t.TempDir()
			manager.mu.Unlock()
			err := manager.Start()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Start() error = %v, want %q", err, tt.want)
			}
			if status := manager.Status(); status.State != StateError || status.Running {
				t.Fatalf("status = %+v", status)
			}
		})
	}
}

func TestStartMapsResolveErrorsToStates(t *testing.T) {
	tests := []struct {
		err  error
		want State
	}{
		{NotInstalled("install it"), StateNotInstalled},
		{Outdated("too old"), StateOutdated},
		{errors.New("broken"), StateError},
	}
	for _, tt := range tests {
		store := NewSettingsStore(t.TempDir())
		if _, err := store.Save(Settings{Enabled: true}); err != nil {
			t.Fatal(err)
		}
		agent := Agent{Name: "fixture", Event: "fixture", Protocol: 1, Resolve: func(Settings, string) (Launch, error) {
			return Launch{Binary: "/opt/agent", Version: "0.1"}, tt.err
		}}
		manager := NewAgentManager(store, agent)
		if err := manager.Start(); err == nil {
			t.Fatal("Start() succeeded")
		}
		status := manager.Status()
		if status.State != tt.want || status.Message != tt.err.Error() || status.Binary != "/opt/agent" || status.Version != "0.1" {
			t.Fatalf("status = %+v, want %s", status, tt.want)
		}
		if !errors.Is(tt.err, ErrNotInstalled) && !errors.Is(tt.err, ErrOutdated) && tt.want != StateError {
			t.Fatal("unexpected sentinel mapping")
		}
	}
	disabled := NewManager(NewSettingsStore(t.TempDir()))
	if err := disabled.Start(); err != nil || disabled.Status().State != StateDisabled {
		t.Fatalf("disabled Start() = %v, %+v", err, disabled.Status())
	}
}

func TestSaveSettingsStopsAndRestartsTheAgent(t *testing.T) {
	manager, _ := newFakeAgentManager(t, "ok")
	manager.SetActiveWorkspace(t.TempDir())
	waitUntil(t, "agent ready", func() bool { return manager.Status().State == StateReady })

	settings := manager.Settings()
	settings.PermissionRules = map[string]string{"read": RuleAllow}
	if _, err := manager.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	if manager.Status().State != StateReady {
		t.Fatal("a rules-only change restarted the agent")
	}

	settings.Enabled = false
	if _, err := manager.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	if status := manager.Status(); status.State != StateDisabled || status.Running {
		t.Fatalf("status after disable = %+v", status)
	}

	settings.Enabled = true
	settings.Env = map[string]string{"FIXTURE_FLAG": "1"}
	if _, err := manager.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "agent restarted", func() bool { return manager.Status().State == StateReady })

	settings.TurnTimeoutMinutes = -1
	if _, err := manager.SaveSettings(settings); err == nil {
		t.Fatal("SaveSettings accepted a negative timeout")
	}
	if got := manager.turnTimeout(); got != DefaultTurnTimeout {
		t.Fatalf("turnTimeout = %s", got)
	}
}

func TestIdleAgentWakesOnNextPrompt(t *testing.T) {
	manager, _ := newFakeAgentManager(t, "ok")
	manager.SetActiveWorkspace(t.TempDir())
	waitUntil(t, "agent ready", func() bool { return manager.Status().State == StateReady })
	manager.mu.Lock()
	running := manager.current
	manager.lastUsed = time.Now().Add(-2 * idleLimit)
	manager.mu.Unlock()
	if !manager.markIdle(running) {
		t.Fatal("markIdle() = false for an idle agent")
	}
	manager.Stop()
	if manager.Status().Running {
		t.Fatal("agent still running after idle stop")
	}
	if _, err := manager.Prompt(context.Background(), PromptRequest{Token: "wake", Message: "plain"}); err != nil {
		t.Fatalf("Prompt after idle stop = %v", err)
	}
	manager.mu.Lock()
	restarted := manager.current != nil && manager.current != running
	manager.mu.Unlock()
	if !restarted {
		t.Fatal("agent was not restarted")
	}
}

func TestEqualSettingsEnvironment(t *testing.T) {
	base := Settings{Env: map[string]string{"A": "1"}, ExtraArgs: []string{"--x"}}
	tests := []struct {
		name  string
		other Settings
		want  bool
	}{
		{"same", Settings{Env: map[string]string{"A": "1"}, ExtraArgs: []string{"--x"}}, true},
		{"value differs", Settings{Env: map[string]string{"A": "2"}, ExtraArgs: []string{"--x"}}, false},
		{"arg differs", Settings{Env: map[string]string{"A": "1"}, ExtraArgs: []string{"--y"}}, false},
		{"length differs", Settings{Env: map[string]string{"A": "1", "B": "2"}, ExtraArgs: []string{"--x"}}, false},
	}
	for _, tt := range tests {
		if got := equalSettingsEnvironment(base, tt.other); got != tt.want {
			t.Fatalf("%s: equalSettingsEnvironment = %v", tt.name, got)
		}
	}
}

func TestResolveBinaryCandidates(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "milk")
	if err := os.WriteFile(binary, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveBinary(Settings{BinaryPath: binary}); err != nil || got != binary {
		t.Fatalf("resolveBinary(custom) = %q, %v", got, err)
	}
	if _, err := resolveBinary(Settings{BinaryPath: filepath.Join(dir, "missing")}); err == nil {
		t.Fatal("missing custom binary resolved")
	}

	t.Setenv("PATH", t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	if _, err := resolveBinary(Settings{}); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("resolveBinary without install = %v", err)
	}
	candidates := defaultBinaryCandidates()
	want := filepath.Join(local, "milk", "bin", "milk")
	if len(candidates) == 0 || candidates[0] != want {
		t.Fatalf("candidates = %v", candidates)
	}
	installed := filepath.Join(home, ".local", "bin", "milk")
	if runtime.GOOS == "windows" {
		installed += ".exe"
	}
	if err := os.MkdirAll(filepath.Dir(installed), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installed, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveBinary(Settings{}); err != nil || got != installed {
		t.Fatalf("resolveBinary(known location) = %q, %v", got, err)
	}
	if path, err := DefaultInstallPath(); err != nil || path == "" {
		t.Fatalf("DefaultInstallPath() = %q, %v", path, err)
	}
	if !samePath(filepath.Join(dir, "a", ".."), dir) {
		t.Fatal("samePath did not clean paths")
	}
}

func TestRedactionAndStartupMessages(t *testing.T) {
	redacted := RedactAgentText(`ANTHROPIC_API_KEY="abc" see https://user:pw@proxy.corp/login?token=1.`)
	if strings.Contains(redacted, "abc") || strings.Contains(redacted, "token=1") || strings.Contains(redacted, "pw@") {
		t.Fatalf("redacted = %q", redacted)
	}
	if !strings.Contains(redacted, "https://proxy.corp") {
		t.Fatalf("redacted URL lost host: %q", redacted)
	}
	// URL paths can carry tokens: only scheme and host survive redaction.
	if strings.Contains(redacted, "/login") {
		t.Fatalf("redacted URL kept the path: %q", redacted)
	}
	code := 2
	tests := []struct {
		stderr []string
		cause  string
		want   string
	}{
		{[]string{"npm ERR! EMAXREDIRECT https://portal.corp/x"}, "eof", "(host portal.corp)"},
		{nil, "connect ECONNREFUSED", "connection was refused"},
		{[]string{"SELF_SIGNED_CERT_IN_CHAIN"}, "eof", "TLS certificate"},
		{nil, "stdout closed", "agent process is not available (stdout closed)"},
		{[]string{"panic: boom"}, "eof", "exited during startup (exit code 2): panic: boom"},
	}
	for _, tt := range tests {
		got := StartupFailureMessage("agent", errors.New(tt.cause), tt.stderr, &code)
		if !strings.Contains(got, tt.want) {
			t.Fatalf("StartupFailureMessage(%v, %q) = %q, want %q", tt.stderr, tt.cause, got, tt.want)
		}
	}
}

func TestAgentErrorSentinels(t *testing.T) {
	notInstalled := NotInstalled("install the agent")
	if notInstalled.Error() != "install the agent" || !errors.Is(notInstalled, ErrNotInstalled) || errors.Is(notInstalled, ErrOutdated) {
		t.Fatalf("NotInstalled = %v", notInstalled)
	}
	if outdated := Outdated("update it"); !errors.Is(outdated, ErrOutdated) {
		t.Fatalf("Outdated = %v", outdated)
	}
}

func TestHandlerIgnoresMalformedAndOrphanUpdates(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	events := &recorder{}
	m.SetEmitter(events.emit)
	h := &handler{manager: m}
	h.HandleNotification("session/update", []byte(`not json`))
	h.HandleNotification("session/update", []byte(`{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"text":"lost"}}}`))
	h.HandleNotification("_milk/route", []byte(`{"agent":"x"}`))
	h.HandleNotification("_milk/warning", []byte(`{"message":"x"}`))
	h.HandleNotification("_auth/status_update", []byte(`{"authStatus":{}}`))
	if len(events.events) != 0 {
		t.Fatalf("orphan updates published: %+v", events.events)
	}
	if _, err := h.HandleRequest(context.Background(), "terminal/create", nil); !errors.Is(err, ErrMethodNotFound) {
		t.Fatalf("unsupported request error = %v", err)
	}
	if _, err := h.HandleRequest(context.Background(), "session/request_permission", []byte(`[`)); !errors.Is(err, ErrMethodNotFound) {
		t.Fatalf("malformed permission error = %v", err)
	}

	// A milk-initiated turn (background follow-up) gets its own token until idle.
	m.rootBySession["s1"] = "/p"
	h.HandleNotification("session/update", []byte(`{"sessionId":"s1","update":{"sessionUpdate":"state_update","state":"running"}}`))
	h.HandleNotification("session/update", []byte(`{"sessionId":"s1","update":{"sessionUpdate":"tool_call_update","toolCallId":"t","name":"grep","status":"completed","rawOutput":"plain text"}}`))
	h.HandleNotification("session/update", []byte(`{"sessionId":"s1","update":{"sessionUpdate":"state_update","state":"idle","stopReason":"end_turn","_meta":{"milk/route":{"agent":"bg"}}}}`))
	var tool *ToolUpdate
	var ended bool
	for _, event := range events.events {
		chat := event.payload.(ChatEvent)
		if chat.Kind == "tool" {
			tool = chat.Tool
		}
		ended = ended || chat.Kind == "end"
	}
	if tool == nil || tool.Name != "grep" || tool.RawOutput != "plain text" || !ended {
		t.Fatalf("background events = %+v", events.events)
	}
	if m.tokenForSession("s1") != "" {
		t.Fatal("background token kept after idle")
	}
	if got := summarizeRaw([]byte(`{bad`)); got != "{bad" {
		t.Fatalf("summarizeRaw(invalid) = %q", got)
	}
	if first, second := newRequestID(), newRequestID(); first == second {
		t.Fatal("request ids repeat")
	}
}
