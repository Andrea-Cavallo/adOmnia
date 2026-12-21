package requestwindow

import (
	"strings"
	"testing"
)

func TestManagerNilAndMissingStateCov(t *testing.T) {
	var nilManager *Manager
	if _, err := nilManager.Snapshot("tab"); err == nil || !strings.Contains(err.Error(), "desktop runtime") {
		t.Fatalf("nil Snapshot = %v", err)
	}
	if err := nilManager.Update("tab", "{}"); err == nil || !strings.Contains(err.Error(), "desktop runtime") {
		t.Fatalf("nil Update = %v", err)
	}
	nilManager.SetMainWindow(nil)
	nilManager.attach("tab", true)

	manager := New(nil)
	manager.SetMainWindow(nil)
	if _, err := manager.Snapshot("missing"); err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("Snapshot missing = %v", err)
	}
	if err := manager.Update("missing", `{"url":"/"}`); err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("Update missing = %v", err)
	}
	if err := manager.Detach("   ", "{}", "Title"); err == nil {
		t.Fatal("blank tab id must be rejected")
	}
	if err := manager.DetachRequestAndResponse("  ", "{}", "Title"); err == nil {
		t.Fatal("blank tab id for split detach must be rejected")
	}
	// attach for a missing session is a no-op without closing windows.
	manager.attach("missing", true)
	// Attach clears existing session map entry even without windows.
	manager.sessions["tab-1"] = Session{TabID: "tab-1", Snapshot: "{}"}
	if err := manager.Attach("tab-1"); err != nil {
		t.Fatal(err)
	}
	if len(manager.sessions) != 0 || len(manager.windows) != 0 {
		t.Fatalf("sessions=%v windows=%v", manager.sessions, manager.windows)
	}
	// Updating a session with no associated window group must not panic.
	manager.sessions["tab-2"] = Session{TabID: "tab-2", Snapshot: "{}"}
	if err := manager.Update("tab-2", `{"url":"/next"}`); err != nil {
		t.Fatalf("Update without window: %v", err)
	}
	if snap, err := manager.Snapshot("tab-2"); err != nil || snap != `{"url":"/next"}` {
		t.Fatalf("updated snapshot = %q %v", snap, err)
	}
}
