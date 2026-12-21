package database

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const scheduledConnectionID = "people-db"

// savedPeopleConnection stores the SQLite fixture as a saved connection in a temporary data dir,
// which also isolates the schedule and history files.
func savedPeopleConnection(t *testing.T) dbConnectionRequest {
	t.Helper()
	cfg := editFixture(t)
	cfg.ID = scheduledConnectionID
	openSavedConnections(t, cfg)
	t.Cleanup(func() { connections.disconnect(cfg.ID) }) // the pool stays open after a run: Windows cannot delete the file until it closes
	return cfg
}

func saveSchedule(t *testing.T, schedule map[string]any) (int, string) {
	t.Helper()
	w := serveDatabase(t, http.MethodPost, "/database/backup/schedules", map[string]any{"action": "save", "schedule": schedule})
	return w.Code, w.Body.String()
}

func TestBackupScheduleValidation(t *testing.T) {
	savedPeopleConnection(t)
	folder := t.TempDir()
	invalid := map[string]map[string]any{
		"no connection": {"every": "daily", "at": "02:00", "folder": folder},
		"bad frequency": {"connectionId": scheduledConnectionID, "every": "yearly", "at": "02:00", "folder": folder},
		"relative dir":  {"connectionId": scheduledConnectionID, "every": "daily", "at": "02:00", "folder": "backups"},
		"bad time":      {"connectionId": scheduledConnectionID, "every": "daily", "at": "2am", "folder": folder},
	}
	for name, schedule := range invalid {
		if code, body := saveSchedule(t, schedule); code != http.StatusBadRequest {
			t.Errorf("%s: status %d (%s), want 400", name, code, body)
		}
	}
}

func TestBackupSchedulesLifecycleAndCatchUpRun(t *testing.T) {
	savedPeopleConnection(t)
	folder := t.TempDir()

	code, body := saveSchedule(t, map[string]any{
		"connectionId": scheduledConnectionID, "name": "people nightly", "every": "daily", "at": "02:00",
		"folder": folder, "kind": "logical", "enabled": true,
	})
	if code != http.StatusOK {
		t.Fatalf("save: %d %s", code, body)
	}
	saved := decodeBody[[]backupSchedule](t, body)
	if len(saved) != 1 || saved[0].ID == "" || saved[0].NextRun.IsZero() {
		t.Fatalf("saved schedules = %+v", saved)
	}

	// Editing keeps the identity and the creation time.
	edit := map[string]any{
		"id": saved[0].ID, "connectionId": scheduledConnectionID, "name": "people nightly", "every": "daily",
		"at": "03:00", "folder": folder, "kind": "logical", "enabled": true,
	}
	if code, body = saveSchedule(t, edit); code != http.StatusOK {
		t.Fatalf("edit: %d %s", code, body)
	}
	edited := decodeBody[[]backupSchedule](t, body)
	if len(edited) != 1 || edited[0].At != "03:00" || !edited[0].Created.Equal(saved[0].Created) {
		t.Fatalf("edited schedules = %+v", edited)
	}

	// The app was closed for three days: the next tick runs the backup once and records the gap.
	runDueSchedules(context.Background(), time.Now().Add(72*time.Hour))
	backups, _ := filepath.Glob(filepath.Join(folder, "people_nightly-*.manifest.json"))
	if len(backups) != 1 {
		t.Fatalf("the catch-up run must write one backup, got %v", backups)
	}
	w := serveDatabase(t, http.MethodPost, "/database/backup/history", map[string]any{})
	history := decodeBody[[]historyEntry](t, w.Body.String())
	if len(history) != 1 || history[0].Outcome != "ok" || history[0].Trigger != "catch-up" || history[0].ScheduleID != saved[0].ID {
		t.Fatalf("history = %s", w.Body.String())
	}

	w = serveDatabase(t, http.MethodPost, "/database/backup/schedules", map[string]any{"action": "list"})
	listed := decodeBody[[]backupSchedule](t, w.Body.String())
	if len(listed) != 1 || listed[0].LastOutcome != "ok" || listed[0].LastRun.IsZero() {
		t.Fatalf("the run must be recorded on the schedule: %s", w.Body.String())
	}

	w = serveDatabase(t, http.MethodPost, "/database/backup/schedules", map[string]any{"action": "delete", "schedule": map[string]any{"id": saved[0].ID}})
	if remaining := decodeBody[[]backupSchedule](t, w.Body.String()); len(remaining) != 0 {
		t.Fatalf("delete left %+v", remaining)
	}
}

func TestDisabledScheduleDoesNotRun(t *testing.T) {
	savedPeopleConnection(t)
	folder := t.TempDir()
	if code, body := saveSchedule(t, map[string]any{
		"connectionId": scheduledConnectionID, "name": "off", "every": "hourly", "at": "00:05",
		"folder": folder, "kind": "logical", "enabled": false,
	}); code != http.StatusOK {
		t.Fatalf("save: %d %s", code, body)
	}
	runDueSchedules(context.Background(), time.Now().Add(48*time.Hour))
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Fatalf("a disabled schedule must not run, found %d files", len(entries))
	}
}

func TestManualBackupRunRecordsHistory(t *testing.T) {
	savedPeopleConnection(t)
	folder := t.TempDir()
	w := serveDatabase(t, http.MethodPost, "/database/backup/run", map[string]any{
		"connectionId": scheduledConnectionID, "name": "people", "folder": folder, "kind": "native",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("run: %d %s", w.Code, w.Body.String())
	}
	result := decodeBody[backupResult](t, w.Body.String())
	if result.Manifest.Engine != "sqlite" || result.Verified == "" {
		t.Fatalf("result = %+v", result)
	}

	failed := serveDatabase(t, http.MethodPost, "/database/backup/run", map[string]any{
		"connectionId": "missing", "name": "x", "folder": folder, "kind": "native",
	})
	if failed.Code != http.StatusBadRequest {
		t.Fatalf("a missing connection must fail the run, got %d", failed.Code)
	}

	history := readHistory(10)
	if len(history) != 2 || history[0].Outcome != "error" || history[1].Outcome != "ok" || history[1].Trigger != "manual" {
		t.Fatalf("history (newest first) = %+v", history)
	}
	if limited := readHistory(1); len(limited) != 1 {
		t.Fatalf("readHistory must honour the limit, got %d", len(limited))
	}
}

func TestDamagedScheduleFileStartsEmpty(t *testing.T) {
	savedPeopleConnection(t)
	if err := os.WriteFile(schedulesPath(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if list := loadSchedules(); len(list) != 0 {
		t.Fatalf("a damaged file must start empty, got %+v", list)
	}
	w := serveDatabase(t, http.MethodPost, "/database/backup/schedules", map[string]any{"action": "list"})
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("list = %s", w.Body.String())
	}
}
