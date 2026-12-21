package codestudiowindow

import (
	"strings"
	"testing"
)

func TestManagerStateCov(t *testing.T) {
	manager := New(nil, true, nil)
	// Unknown window operations return errors.
	if err := manager.Focus("go-studio-x"); err == nil || !strings.Contains(err.Error(), "non aperta") {
		t.Fatalf("Focus unknown = %v", err)
	}
	if err := manager.RequestClose("go-studio-x"); err == nil || !strings.Contains(err.Error(), "non aperta") {
		t.Fatalf("RequestClose unknown = %v", err)
	}
	if err := manager.ConfirmClose("go-studio-x"); err == nil || !strings.Contains(err.Error(), "non aperta") {
		t.Fatalf("ConfirmClose unknown = %v", err)
	}
	manager.SetDirtyCount("go-studio-x", 3)

	// Inject window entries without OS webviews for pure state methods.
	manager.mu.Lock()
	manager.windows["go-studio-a"] = &entry{sessionID: "a", dirty: -1}
	manager.windows["go-studio-b"] = &entry{sessionID: "b", dirty: 2}
	manager.mu.Unlock()

	list := manager.windowListForTest()
	if len(list) != 2 {
		t.Fatalf("windows = %v", list)
	}
	id, dirty, ok := manager.FirstDirty()
	if !ok || id != "go-studio-b" || dirty != 2 {
		t.Fatalf("FirstDirty = %q %d %v", id, dirty, ok)
	}
	// Negative dirty counts clamp to zero; cleaning the dirty window makes FirstDirty false.
	manager.SetDirtyCount("go-studio-b", -5)
	if _, _, ok := manager.FirstDirty(); ok {
		t.Fatal("negative dirty count must clamp to zero")
	}
	manager.SetDirtyCount("go-studio-b", 4)
	if id, dirty, ok := manager.FirstDirty(); !ok || id != "go-studio-b" || dirty != 4 {
		t.Fatalf("FirstDirty after set = %q %d %v", id, dirty, ok)
	}
	// CloseAll over entries without a window: avoid panicking by clearing windows first? CloseAll calls Close on each non-nil window.
	manager.mu.Lock()
	manager.windows = map[string]*entry{}
	manager.mu.Unlock()
	manager.CloseAll()
}

func (m *Manager) windowListForTest() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.windows))
	for id := range m.windows {
		out = append(out, id)
	}
	return out
}

func TestPreviewWindowsCov(t *testing.T) {
	var nilRegistry *PreviewWindows
	nilRegistry.Close("s", "p")
	nilRegistry.CloseAll()
	if err := nilRegistry.Open("s", "p", "t", "http://127.0.0.1/"); err == nil {
		t.Fatal("nil registry Open must fail")
	}
	registry := NewPreviewWindows(nil)
	if err := registry.Open("s", "p", "t", "http://127.0.0.1/"); err == nil || !strings.Contains(err.Error(), "runtime desktop non inizializzato") {
		t.Fatalf("Open without app = %v", err)
	}
	// Close on unknown preview and CloseAll on empty registry are safe no-ops.
	registry.Close("s", "p")
	registry.CloseAll()
	if got := previewKey("session", "preview"); got != "session\x00preview" {
		t.Fatalf("previewKey = %q", got)
	}
	name := previewWindowName(previewKey("session", "preview"))
	if !strings.HasPrefix(name, previewWindowPrefix) || len(name) != len(previewWindowPrefix)+12 {
		t.Fatalf("previewWindowName = %q", name)
	}
	if name != previewWindowName(previewKey("session", "preview")) {
		t.Fatal("previewWindowName must be deterministic")
	}
}
