package requestwindow

import (
	"strings"
	"testing"
)

func TestDetachRejectsMissingTabOrSnapshot(t *testing.T) {
	manager := New(nil)
	if err := manager.Detach("", `{"url":"/"}`, "Orders"); err == nil {
		t.Fatal("empty tab id must be rejected")
	}
	if err := manager.Detach("tab-1", "  ", "Orders"); err == nil {
		t.Fatal("empty snapshot must be rejected")
	}
	if err := manager.DetachRequestAndResponse("tab-1", "", "Orders"); err == nil {
		t.Fatal("split detach must reject an empty snapshot")
	}
}

func TestDetachWithoutDesktopFailsCleanly(t *testing.T) {
	var manager *Manager
	if err := manager.Detach("tab-1", `{"url":"/"}`, "Orders"); err == nil {
		t.Fatal("nil manager must fail")
	}
	if err := New(nil).Detach("tab-1", `{"url":"/"}`, "Orders"); err == nil || !strings.Contains(err.Error(), "desktop runtime") {
		t.Fatalf("missing desktop runtime: %v", err)
	}
	if err := New(nil).DetachRequestAndResponse("tab-1", `{"url":"/"}`, "Orders"); err == nil {
		t.Fatal("split detach requires the desktop runtime")
	}
}

func TestSnapshotAndUpdateFollowTheDetachedSession(t *testing.T) {
	manager := New(nil)
	manager.sessions["tab-1"] = Session{TabID: "tab-1", Snapshot: `{"url":"/orders"}`}

	got, err := manager.Snapshot("tab-1")
	if err != nil || got != `{"url":"/orders"}` {
		t.Fatalf("snapshot = %q %v", got, err)
	}
	if _, err := manager.Snapshot("missing"); err == nil {
		t.Fatal("unknown tab must fail")
	}
	if err := manager.Update("tab-1", ""); err == nil {
		t.Fatal("empty snapshot must be rejected")
	}
	if err := manager.Update("missing", `{"url":"/"}`); err == nil {
		t.Fatal("update of an unknown tab must fail")
	}
	if err := manager.Update("tab-1", `{"url":"/health"}`); err != nil {
		t.Fatal(err)
	}
	got, err = manager.Snapshot("tab-1")
	if err != nil || got != `{"url":"/health"}` {
		t.Fatalf("updated snapshot = %q %v", got, err)
	}
}

func TestAttachClearsTheSessionWithoutADesktopWindow(t *testing.T) {
	manager := New(nil)
	manager.sessions["tab-1"] = Session{TabID: "tab-1", Snapshot: `{"url":"/"}`}
	if err := manager.Attach("tab-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Snapshot("tab-1"); err == nil {
		t.Fatal("attached tab must leave the detached session map")
	}
	if err := manager.Attach("tab-1"); err != nil {
		t.Fatal("attaching an unknown tab is a no-op")
	}
	var managerNil *Manager
	if err := managerNil.Attach("tab-1"); err == nil {
		t.Fatal("nil manager must fail")
	}
}
