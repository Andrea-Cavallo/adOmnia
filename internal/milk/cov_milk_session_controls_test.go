package milk

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func covMilkControlManager(t *testing.T, root string, control SessionControl) *Manager {
	t.Helper()
	manager := NewAgentManager(NewSettingsStore(t.TempDir()), Agent{Name: "fixture", Event: "fixture", Protocol: 1})
	manager.settings.DisableBuiltinMCP = true
	manager.status.State = StateReady
	manager.sessions[root] = "session"
	manager.rootBySession["session"] = root
	manager.controls[root] = []SessionControl{control}
	return manager
}

func covMilkModeControl() SessionControl {
	return SessionControl{
		ID: "mode", Type: "select", CurrentValue: "a",
		Options: []ControlValue{{Value: "a", Name: "A"}, {Value: "b", Name: "B"}},
	}
}

func TestCovMilkSessionControlsReportsNativeImageMode(t *testing.T) {
	root := t.TempDir()
	manager := covMilkControlManager(t, root, covMilkModeControl())
	manager.imagePrompts = true

	controls, err := manager.SessionControls(root)
	if err != nil {
		t.Fatal(err)
	}
	if !controls.Images || controls.ImageMode != "native" || len(controls.Controls) != 1 {
		t.Fatalf("SessionControls() = %+v", controls)
	}
}

func TestCovMilkSessionControlsReturnsWakeFailure(t *testing.T) {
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

	if _, err := manager.SessionControls(t.TempDir()); err == nil || !strings.Contains(err.Error(), "resolve failed") {
		t.Fatalf("SessionControls() error = %v, want wake failure", err)
	}
}

func TestCovMilkSetSessionControlRequiresReadyManager(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	if _, err := manager.SetSessionControl(context.Background(), t.TempDir(), "mode", "a"); err == nil || !strings.Contains(err.Error(), "start the agent") {
		t.Fatalf("SetSessionControl() error = %v, want readiness failure", err)
	}
}

func TestCovMilkSetSessionControlPropagatesAgentSelectionError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := t.TempDir()
	manager := covMilkControlManager(t, root, SessionControl{
		ID: "_milk_agent", Type: "select",
		Options: []ControlValue{{Value: "missing", Name: "Missing"}},
	})

	if _, err := manager.SetSessionControl(context.Background(), root, "_milk_agent", "missing"); err == nil || !strings.Contains(err.Error(), "no longer configured") {
		t.Fatalf("SetSessionControl() error = %v, want agent selection failure", err)
	}
	manager.mu.Lock()
	turns := len(manager.turns)
	manager.mu.Unlock()
	if turns != 0 {
		t.Fatalf("settings turn leaked after selection failure: %d", turns)
	}
}

func TestCovMilkSetSessionControlReturnsRestartFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, ".milk", "config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	config := `{"agent":"old","agents":[{"name":"old","provider":"local"},{"name":"new","provider":"local"}]}`
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewSettingsStore(t.TempDir())
	if _, err := store.Save(Settings{Enabled: true, DisableBuiltinMCP: true}); err != nil {
		t.Fatal(err)
	}
	manager := NewAgentManager(store, Agent{Name: "fixture", Event: "fixture", Resolve: func(Settings, string) (Launch, error) {
		return Launch{}, errors.New("resolve failed")
	}})
	root := t.TempDir()
	manager.status.State = StateReady
	manager.sessions[root] = "session"
	manager.rootBySession["session"] = root
	manager.controls[root] = []SessionControl{{
		ID: "_milk_agent", Type: "select", CurrentValue: "old",
		Options: []ControlValue{{Value: "old", Name: "Old"}, {Value: "new", Name: "New"}},
	}}
	t.Cleanup(manager.Shutdown)

	if _, err := manager.SetSessionControl(context.Background(), root, "_milk_agent", "new"); err == nil || !strings.Contains(err.Error(), "resolve failed") {
		t.Fatalf("SetSessionControl() error = %v, want restart failure", err)
	}
	manager.mu.Lock()
	turns := len(manager.turns)
	manager.mu.Unlock()
	if turns != 0 {
		t.Fatalf("settings turn leaked after restart failure: %d", turns)
	}
}

func TestCovMilkSetSessionControlReturnsCallFailure(t *testing.T) {
	root := t.TempDir()
	manager := covMilkControlManager(t, root, covMilkModeControl())
	conn := NewConn(strings.NewReader(""), io.Discard, nil)
	conn.shutdown(nil)
	manager.current = &process{conn: conn}

	if _, err := manager.SetSessionControl(context.Background(), root, "mode", "b"); !errors.Is(err, ErrClosed) {
		t.Fatalf("SetSessionControl() error = %v, want call ErrClosed", err)
	}
	manager.mu.Lock()
	turns := len(manager.turns)
	manager.mu.Unlock()
	if turns != 0 {
		t.Fatalf("settings turn leaked after call failure: %d", turns)
	}
}

func TestCovMilkSetSessionControlDetectsSessionReplacement(t *testing.T) {
	root := t.TempDir()
	manager := covMilkControlManager(t, root, covMilkModeControl())
	pair := newConnPair(t, &handler{manager: manager})
	manager.current = &process{conn: pair.conn}
	go func() {
		wire := pair.readClientLine(t)
		manager.mu.Lock()
		manager.sessions[root] = "replacement"
		manager.mu.Unlock()
		writeLine(t, pair.agentToClient, map[string]any{
			"jsonrpc": "2.0",
			"id":      jsonv1.RawMessage(wire["id"]),
			"result":  map[string]any{},
		})
	}()

	if _, err := manager.SetSessionControl(context.Background(), root, "mode", "b"); err == nil || !strings.Contains(err.Error(), "session changed") {
		t.Fatalf("SetSessionControl() error = %v, want session replacement failure", err)
	}
}

func TestCovMilkWriteImageAttachmentReportsWriteFailure(t *testing.T) {
	root := t.TempDir()
	originalRoot := attachmentRoot
	attachmentRoot = func() string { return root }
	t.Cleanup(func() { attachmentRoot = originalRoot })
	attachment := ImageAttachment{Name: "shot.png"}
	data := []byte("image")

	path, err := writeImageAttachment(attachment, "image/png", data)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := writeImageAttachment(attachment, "image/png", data); err == nil || !strings.Contains(err.Error(), "cannot write shot.png") {
		t.Fatalf("writeImageAttachment() error = %v, want file write failure", err)
	}
}
