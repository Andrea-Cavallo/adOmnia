package copilot

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// eventRecorder collects the events the manager publishes to the frontend.
type eventRecorder struct {
	mu     sync.Mutex
	events []recordedEvent
}

type recordedEvent struct {
	name    string
	payload any
}

func (r *eventRecorder) emit(name string, payload any) {
	r.mu.Lock()
	r.events = append(r.events, recordedEvent{name, payload})
	r.mu.Unlock()
}

func (r *eventRecorder) has(match func(recordedEvent) bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.ContainsFunc(r.events, match)
}

func statusIs(state State) func(recordedEvent) bool {
	return func(event recordedEvent) bool {
		status, ok := event.payload.(Status)
		return event.name == "copilot.status" && ok && status.State == state
	}
}

func TestApplyAuthStatus(t *testing.T) {
	tests := []struct {
		auth, user  string
		wantState   State
		wantUser    string
		wantMessage string
	}{
		{"OK", "octocat", StateReady, "octocat", ""},
		{"AlreadySignedIn", "octocat", StateReady, "octocat", ""},
		{"MaybeOk", "octocat", StateReady, "octocat", ""},
		{"NotAuthorized", "octocat", StateUnauthorized, "octocat", "no GitHub Copilot access on github.com"},
		{"NotSignedIn", "octocat", StateSignedOut, "", ""},
		{"FailedToGetToken", "", StateError, "previous", "FailedToGetToken"},
		{"", "", StateStarting, "previous", ""},
	}
	for _, tt := range tests {
		t.Run(tt.auth, func(t *testing.T) {
			status := Status{State: StateStarting, User: "previous", Profile: DefaultProfile()}
			applyAuthStatus(&status, tt.auth, tt.user)
			if status.State != tt.wantState || status.User != tt.wantUser || !strings.Contains(status.Message, tt.wantMessage) {
				t.Fatalf("status = %+v", status)
			}
		})
	}
}

func TestFriendlyError(t *testing.T) {
	enterprise, err := NewProfile("work", "Work", "company.ghe.com")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		err     string
		profile GitHubProfile
		want    string
	}{
		{"proxy", "407 Proxy Authentication Required", DefaultProfile(), "proxy error while contacting github.com"},
		{"tls", "self signed certificate in chain", DefaultProfile(), "TLS error with github.com"},
		{"enterprise unreachable", "getaddrinfo ENOTFOUND company.ghe.com", enterprise, "cannot reach company.ghe.com"},
		{"public unreachable stays raw", "getaddrinfo ENOTFOUND github.com", DefaultProfile(), "getaddrinfo ENOTFOUND github.com"},
		{"other", "boom", DefaultProfile(), "boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := friendlyError(errors.New(tt.err), tt.profile)
			if !strings.HasPrefix(got.Error(), tt.want) {
				t.Fatalf("friendlyError() = %q, want prefix %q", got, tt.want)
			}
		})
	}
}

func TestOpenExternalOnlyOpensHTTPS(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()), NewInstaller(t.TempDir()))
	if manager.openExternal("https://github.com/login/device") {
		t.Fatal("opened without an opener")
	}
	var opened []string
	manager.SetURLOpener(func(target string) error {
		if strings.Contains(target, "fail") {
			return errors.New("no browser")
		}
		opened = append(opened, target)
		return nil
	})
	for raw, want := range map[string]bool{
		"https://github.com/login/device": true,
		"http://github.com/login/device":  false,
		"file:///etc/passwd":              false,
		"https://":                        false,
		"https://fail.example":            false,
		"%zz":                             false,
	} {
		if got := manager.openExternal(raw); got != want {
			t.Fatalf("openExternal(%q) = %v, want %v", raw, got, want)
		}
	}
	if !slices.Equal(opened, []string{"https://github.com/login/device"}) {
		t.Fatalf("opened = %v", opened)
	}
}

func TestApplyServerStatusTransitions(t *testing.T) {
	tests := []struct {
		name        string
		from        State
		kind        string
		wantState   State
		wantMessage string
	}{
		{"warning on ready", StateReady, "Warning", StateWarning, "quota"},
		{"warning keeps signed out", StateSignedOut, "Warning", StateSignedOut, "quota"},
		{"error signs out", StateReady, "Error", StateSignedOut, "quota"},
		{"normal clears warning", StateWarning, "Normal", StateReady, ""},
		{"normal keeps signed out", StateSignedOut, "Normal", StateSignedOut, "old"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			manager := NewManager(NewSettingsStore(t.TempDir()), NewInstaller(t.TempDir()))
			t.Cleanup(manager.Shutdown)
			manager.status.State = tt.from
			manager.status.Message = "old"
			manager.applyServerStatus(serverStatus{Busy: true, Kind: tt.kind, Message: "quota"})
			status := manager.Status()
			if status.State != tt.wantState || status.Message != tt.wantMessage || !status.Busy {
				t.Fatalf("status = %+v", status)
			}
		})
	}
}

func TestBoundedTextKeepsUTF8Valid(t *testing.T) {
	if got := boundedText("short", 10); got != "short" {
		t.Fatalf("boundedText(short) = %q", got)
	}
	got := boundedText("aé€bc", 3) // 'é' is 2 bytes: the cut moves back before the euro sign
	if !strings.HasPrefix(got, "aé\n") || !strings.Contains(got, "truncated") {
		t.Fatalf("boundedText = %q", got)
	}
}

func TestExcludedPathsHonoursAIIgnore(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".adomnia"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".adomnia", "aiignore"), []byte("data/**\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := ExcludedPaths(root, []string{"main.go", ".env", "data/rows.csv"}, false)
	if !slices.Equal(got, []string{".env", "data/rows.csv"}) {
		t.Fatalf("ExcludedPaths = %v", got)
	}
}

func TestStartReportsMissingServerAndDisabledState(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	store := NewSettingsStore(directory)
	manager := NewManager(store, NewInstaller(directory))
	t.Cleanup(manager.Shutdown)
	if err := manager.Start(); err != nil || manager.Status().State != StateDisabled {
		t.Fatalf("disabled Start() = %v, status %+v", err, manager.Status())
	}
	settings := DefaultSettings()
	settings.Enabled = true
	if _, err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	manager = NewManager(store, NewInstaller(directory))
	t.Cleanup(manager.Shutdown)
	if err := manager.Start(); err != nil {
		t.Fatalf("Start() without workspace = %v", err)
	}
	manager.mu.Lock()
	manager.root = t.TempDir()
	manager.mu.Unlock()
	if err := manager.Start(); !errors.Is(err, ErrServerNotInstalled) {
		t.Fatalf("Start() error = %v", err)
	}
	if status := manager.Status(); status.State != StateNotInstalled {
		t.Fatalf("status = %+v", status)
	}
	if _, err := manager.SignIn(context.Background()); err == nil {
		t.Fatal("SignIn without a server succeeded")
	}
	if err := manager.SignOut(context.Background()); err == nil {
		t.Fatal("SignOut without a server succeeded")
	}
}

func TestInstallThroughManager(t *testing.T) {
	tarball := fakeTarball(t, "package/copilot-language-server", []byte("#!/bin/sh\necho ok\n"))
	installer, settings := fakeRegistry(t, tarball, integrityOf(tarball))
	store := NewSettingsStore(t.TempDir())
	if _, err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(store, installer)
	recorder := &eventRecorder{}
	manager.SetEmitter(recorder.emit)
	binary, err := manager.Install(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if binary.Version != "1.2.3" || manager.Status().Binary.Path != binary.Path || manager.Status().State != StateDisabled {
		t.Fatalf("binary %+v, status %+v", binary, manager.Status())
	}
	if !recorder.has(statusIs(StateInstalling)) || !recorder.has(func(e recordedEvent) bool { return e.name == "copilot.install" }) {
		t.Fatal("install progress was not published")
	}

	broken, brokenSettings := fakeRegistry(t, tarball, integrityOf([]byte("other")))
	brokenStore := NewSettingsStore(t.TempDir())
	if _, err := brokenStore.Save(brokenSettings); err != nil {
		t.Fatal(err)
	}
	failing := NewManager(brokenStore, broken)
	if _, err := failing.Install(context.Background()); err == nil || failing.Status().State != StateNotInstalled {
		t.Fatalf("failed install = %v, status %+v", err, failing.Status())
	}
}

func TestSignInSignOutAndDocumentNotifications(t *testing.T) {
	root := t.TempDir()
	manager := startFakeManager(t, DefaultProfile(), root)
	recorder := &eventRecorder{}
	manager.SetEmitter(recorder.emit)

	prompt, err := manager.SignIn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if prompt.UserCode != "ABCD-1234" || prompt.VerificationURI != "https://github.com/login/device" || prompt.Host != "github.com" {
		t.Fatalf("prompt = %+v", prompt)
	}
	waitFor(t, func() bool { return logContains(manager, "exec github.copilot.finishDeviceFlow") }, "device flow command")

	if err := manager.SignOut(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !recorder.has(statusIs(StateSignedOut)) {
		t.Fatal("sign-out state not published")
	}
	waitFor(t, func() bool { return manager.Status().State == StateReady }, "status re-checked after sign-out")

	uri := lsp.FileURI(filepath.Join(root, "main.go"))
	manager.DocumentOpened(OpenedDocument{ID: "doc", URI: uri, Root: root, RootName: "demo", RelativePath: "main.go", LanguageID: "go", Text: "package main\n"})
	manager.DocumentSaved("doc")
	manager.DocumentFocused("doc")
	if ctx, ok := (&handler{manager: manager}).HandleRequest(context.Background(), "conversation/context", jsonv1.RawMessage(`{"skillId":"current-editor"}`)); ok != nil || ctx == nil {
		t.Fatalf("current editor context = %v, %v", ctx, ok)
	}
	raw := jsonv1.RawMessage(`{"insertText":"x","command":{"command":"github.copilot.didAcceptCompletionItem","arguments":["id-1"]}}`)
	manager.DidShowCompletion(raw)
	manager.DidPartiallyAcceptCompletion(raw, 1)
	manager.DidAcceptCompletion(raw)
	manager.DidAcceptCompletion(jsonv1.RawMessage(`{"insertText":"no command"}`))
	manager.DestroyChat("conversation-9")
	manager.DestroyChat("   ")
	manager.DocumentClosed("doc")
	for _, want := range []string{
		"notify textDocument/didSave", "notify textDocument/didFocus", "notify textDocument/didShowCompletion",
		"notify textDocument/didPartiallyAcceptCompletion", "exec github.copilot.didAcceptCompletionItem",
		`destroy {"conversationId":"conversation-9"}`, "notify textDocument/didClose",
	} {
		waitFor(t, func() bool { return logContains(manager, want) }, want)
	}
	manager.mu.Lock()
	_, tracked := manager.byID["doc"]
	focused := manager.focusedURI
	manager.mu.Unlock()
	if tracked || focused != "" {
		t.Fatalf("closed document still tracked=%v focused=%q", tracked, focused)
	}
}

func TestCancelChatEndsOnlyKnownOperations(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()), NewInstaller(t.TempDir()))
	recorder := &eventRecorder{}
	manager.SetEmitter(recorder.emit)
	if manager.CancelChat("unknown") {
		t.Fatal("cancelled an unknown chat")
	}
	ctx, cancel := context.WithCancel(context.Background())
	operation := &chatOperation{cancel: cancel, done: make(chan struct{})}
	manager.mu.Lock()
	manager.chatOperations["chat-1"] = operation
	manager.mu.Unlock()
	if !manager.CancelChat("chat-1") {
		t.Fatal("CancelChat() = false")
	}
	if ctx.Err() == nil {
		t.Fatal("operation context not cancelled")
	}
	if manager.CancelChat("chat-1") {
		t.Fatal("second CancelChat() = true")
	}
	if !recorder.has(func(e recordedEvent) bool {
		event, ok := e.payload.(ChatEvent)
		return ok && event.Token == "chat-1" && event.Error == "Cancelled"
	}) {
		t.Fatal("cancel event not published")
	}
}

func TestHandlerServesServerRequests(t *testing.T) {
	root := t.TempDir()
	manager := startFakeManager(t, DefaultProfile(), root)
	recorder := &eventRecorder{}
	manager.SetEmitter(recorder.emit)
	var opened string
	manager.SetURLOpener(func(target string) error { opened = target; return nil })
	manager.mu.Lock()
	running := manager.current
	manager.mu.Unlock()
	h := &handler{manager: manager, process: running}
	ctx := context.Background()

	if result, err := h.HandleRequest(ctx, "conversation/context", jsonv1.RawMessage(`{"skillId":"other"}`)); err != nil || result != nil {
		t.Fatalf("other skill = %v, %v", result, err)
	}
	if result, err := h.HandleRequest(ctx, "conversation/context", jsonv1.RawMessage(`{"skillId":"current-editor"}`)); err != nil || result != nil {
		t.Fatalf("no focused editor = %v, %v", result, err)
	}
	result, _ := h.HandleRequest(ctx, "window/showDocument", jsonv1.RawMessage(`{"uri":"https://github.com/login/device","external":true}`))
	if result.(map[string]bool)["success"] != true || opened != "https://github.com/login/device" {
		t.Fatalf("showDocument = %v, opened %q", result, opened)
	}
	result, _ = h.HandleRequest(ctx, "window/showDocument", jsonv1.RawMessage(`not json`))
	if result.(map[string]bool)["success"] != false {
		t.Fatalf("invalid showDocument = %v", result)
	}
	if result, err := h.HandleRequest(ctx, "window/showMessageRequest", jsonv1.RawMessage(`{"type":2,"message":"Quota reached","actions":[{"title":"Upgrade"}]}`)); err != nil || result != nil {
		t.Fatalf("showMessageRequest = %v, %v", result, err)
	}
	if !recorder.has(func(e recordedEvent) bool {
		message, ok := e.payload.(Message)
		return ok && message.Message == "Quota reached" && slices.Equal(message.Actions, []string{"Upgrade"})
	}) {
		t.Fatal("license message not published")
	}
	result, _ = h.HandleRequest(ctx, "workspace/configuration", jsonv1.RawMessage(`{"items":[{},{}]}`))
	if items := result.([]any); len(items) != 2 || items[0].(map[string]any)["telemetry"] == nil {
		t.Fatalf("configuration = %v", result)
	}
	if _, err := h.HandleRequest(ctx, "workspace/workspaceFolders", nil); err != nil {
		t.Fatal(err)
	}
	if result, err := h.HandleRequest(ctx, "client/registerCapability", nil); err != nil || result != nil {
		t.Fatalf("registerCapability = %v, %v", result, err)
	}
	if _, err := h.HandleRequest(ctx, "unknown/method", nil); !errors.Is(err, lsp.ErrMethodNotFound) {
		t.Fatalf("unknown method error = %v", err)
	}

	h.HandleNotification("window/logMessage", jsonv1.RawMessage(`{"type":3,"message":"from server log"}`))
	h.HandleNotification("window/showMessage", jsonv1.RawMessage(`{"type":1,"message":"visible warning"}`))
	h.HandleNotification("didChangeStatus", jsonv1.RawMessage(`{"busy":true,"kind":"Warning","message":"slow"}`))
	if !logContains(manager, "from server log") || !logContains(manager, "visible warning") {
		t.Fatal("server messages not logged")
	}
	if status := manager.Status(); status.State != StateWarning || status.Message != "slow" || !status.Busy {
		t.Fatalf("status after warning = %+v", status)
	}
	// Notifications of a superseded process are ignored.
	stale := &handler{manager: manager, process: &process{}}
	stale.HandleNotification("window/logMessage", jsonv1.RawMessage(`{"message":"stale line"}`))
	if logContains(manager, "stale line") {
		t.Fatal("stale process notification was applied")
	}
}

func TestCrashRestartsAndRestartResetsCounter(t *testing.T) {
	saved := restartBackoff
	restartBackoff = []time.Duration{0}
	t.Cleanup(func() { restartBackoff = saved })
	manager := startFakeManager(t, DefaultProfile(), t.TempDir())
	manager.mu.Lock()
	first := manager.current
	manager.mu.Unlock()
	if err := first.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		manager.mu.Lock()
		defer manager.mu.Unlock()
		return manager.current != nil && manager.current != first && manager.status.State == StateReady
	}, "automatic restart after crash")
	if status := manager.Status(); status.Restarts != 1 {
		t.Fatalf("restarts = %d", status.Restarts)
	}
	if !logContains(manager, "Copilot language server exited") {
		t.Fatal("crash not logged")
	}

	// Past the backoff budget Copilot stays suspended.
	manager.mu.Lock()
	second := manager.current
	manager.mu.Unlock()
	if err := second.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return manager.Status().State == StateError }, "suspension after repeated crashes")
	if !strings.Contains(manager.Status().Message, "temporarily disabled") {
		t.Fatalf("status = %+v", manager.Status())
	}

	if err := manager.Restart(); err != nil {
		t.Fatal(err)
	}
	manager.mu.Lock()
	crashes := manager.crashes
	manager.mu.Unlock()
	if crashes != 0 {
		t.Fatalf("crashes after Restart = %d", crashes)
	}
	waitFor(t, func() bool { return manager.Status().State == StateReady }, "ready after Restart")
}

func TestSaveSettingsAndWorkspaceSwitchRestartServer(t *testing.T) {
	root := t.TempDir()
	manager := startFakeManager(t, DefaultProfile(), root)
	settings := manager.Settings()

	settings.InlineCompletion = false
	if _, err := manager.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	if manager.Status().InlineCompletion {
		t.Fatal("inline completion flag not applied")
	}

	settings.Enabled = false
	if _, err := manager.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		manager.mu.Lock()
		defer manager.mu.Unlock()
		return manager.current == nil && manager.status.State == StateDisabled
	}, "server stopped when disabled")

	settings.Enabled = true
	if _, err := manager.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return manager.Status().State == StateReady }, "server restarted when enabled")

	manager.mu.Lock()
	before := manager.current
	manager.mu.Unlock()
	manager.SetActiveWorkspace(t.TempDir())
	waitFor(t, func() bool {
		manager.mu.Lock()
		defer manager.mu.Unlock()
		return manager.current != nil && manager.current != before && manager.status.State == StateReady
	}, "restart on workspace switch")

	settings.Proxy.URL = "::bad"
	if _, err := manager.SaveSettings(settings); err == nil {
		t.Fatal("SaveSettings accepted an invalid proxy")
	}
}
