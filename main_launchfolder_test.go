package main

import (
	"path/filepath"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/launchfolder"
)

// fakeLaunchWindow records what the second-launch hand-off does to the window.
type fakeLaunchWindow struct {
	calls  []string
	events map[string]map[string]any
}

func (f *fakeLaunchWindow) Restore() { f.calls = append(f.calls, "restore") }

func (f *fakeLaunchWindow) Focus() { f.calls = append(f.calls, "focus") }

func (f *fakeLaunchWindow) EmitEvent(name string, data ...any) bool {
	if f.events == nil {
		f.events = map[string]map[string]any{}
	}
	payload := map[string]any{}
	if len(data) > 0 {
		payload, _ = data[0].(map[string]any)
	}
	f.events[name] = payload
	return true
}

func TestSeedLaunchFolderRemembersTheFolder(t *testing.T) {
	dir := t.TempDir()
	store := &launchfolder.Store{}

	seedLaunchFolder(store, []string{"adomnia.exe", "--verbose", dir})
	if got := store.Consume().Folder; got != filepath.Clean(dir) {
		t.Fatalf("seeded folder = %q, want %q", got, filepath.Clean(dir))
	}
	if got := store.Consume().Folder; got != "" {
		t.Fatalf("second Consume = %q, want \"\"", got)
	}
}

func TestSeedLaunchFolderWithoutFolder(t *testing.T) {
	store := &launchfolder.Store{}
	seedLaunchFolder(store, []string{"adomnia.exe"})
	seedLaunchFolder(store, []string{"adomnia.exe", "--help"})
	seedLaunchFolder(store, []string{"adomnia.exe", "not-a-directory"})
	if got := store.Consume().Folder; got != "" {
		t.Fatalf("Consume = %q, want \"\" (no folder in any launch)", got)
	}
}

func TestHandleSecondLaunchSwitchesToTheFolder(t *testing.T) {
	dir := t.TempDir()
	store := &launchfolder.Store{}
	win := &fakeLaunchWindow{}

	handleSecondLaunch(win, store, []string{"adomnia.exe", "."}, dir)

	if len(win.calls) != 2 || win.calls[0] != "restore" || win.calls[1] != "focus" {
		t.Fatalf("window calls = %v, want [restore focus]", win.calls)
	}
	if _, ok := win.events[openFolderEvent]; !ok {
		t.Fatalf("no %s event was emitted: %v", openFolderEvent, win.events)
	}
	// The frontend takes the folder with App.ConsumeLaunchTarget.
	if got := store.Consume().Folder; got != filepath.Clean(dir) {
		t.Fatalf("stored folder = %q, want %q", got, filepath.Clean(dir))
	}
}

func TestHandleSecondLaunchWithoutFolderOnlyFocuses(t *testing.T) {
	store := &launchfolder.Store{}
	win := &fakeLaunchWindow{}

	handleSecondLaunch(win, store, []string{"adomnia.exe"}, "")
	handleSecondLaunch(win, store, []string{"adomnia.exe", "--help", "missing-path"}, "")

	if len(win.calls) != 4 {
		t.Fatalf("window calls = %v, want two [restore focus] pairs", win.calls)
	}
	if len(win.events) != 0 {
		t.Fatalf("events = %v, want none without a folder", win.events)
	}
	if got := store.Consume().Folder; got != "" {
		t.Fatalf("Consume = %q, want \"\"", got)
	}
}
