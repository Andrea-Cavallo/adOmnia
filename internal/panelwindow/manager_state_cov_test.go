package panelwindow

import (
	"strings"
	"testing"
)

func TestManagerStateCovWithoutWindows(t *testing.T) {
	manager := New(nil, true)
	if list := manager.List(); len(list) != 0 {
		t.Fatalf("fresh manager list = %v", list)
	}
	if manager.Focus("database") {
		t.Fatal("Focus on missing panel must return false")
	}
	// Closing / confirming / listing missing panels must be safe no-ops.
	manager.Close("database")
	manager.ConfirmClose("database")
	if err := manager.OpenTool("session-1", "unknown-tool", "X"); err == nil || !strings.Contains(err.Error(), "invalid tool") {
		t.Fatalf("unknown tool error = %v", err)
	}
	if err := manager.OpenTool("bad/session", "run", "X"); err == nil || !strings.Contains(err.Error(), "invalid tool session") {
		t.Fatalf("bad session error = %v", err)
	}
	if err := manager.Open("BadPanel", "Title"); err == nil || !strings.Contains(err.Error(), "invalid panel") {
		t.Fatalf("invalid panel error = %v", err)
	}
	// CloseAllThen with no windows must not call done.
	called := false
	if manager.CloseAllThen(func() { called = true }) || called {
		t.Fatal("CloseAllThen with no windows must return false and not call done")
	}
	if manager.onAllClose != nil {
		t.Fatal("onAllClose must not be retained")
	}
}

func TestToolWindowKeyBoundaryCov(t *testing.T) {
	maxSession := strings.Repeat("a", 80)
	if key, err := ToolWindowKey(maxSession, "run"); err != nil || key != "tool-"+maxSession+"-run" {
		t.Fatalf("max session key = %q err=%v", key, err)
	}
	if _, err := ToolWindowKey(strings.Repeat("a", 81), "run"); err == nil {
		t.Fatal("session longer than 80 chars must be rejected")
	}
	for _, id := range []string{"", strings.Repeat("a", 41), "A", "0abc", "a_b"} {
		if ValidPanel(id) {
			t.Errorf("ValidPanel(%q) should be false", id)
		}
	}
}
