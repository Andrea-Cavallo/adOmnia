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

func TestSQLiteBackupVerifyRetentionAndRestore(t *testing.T) {
	cfg := editFixture(t)
	folder := t.TempDir()
	req := dbQueryRequest{Connection: cfg}
	var last backupResult
	for i, kind := range []string{"native", "logical", "native"} {
		res, err := runBackup(context.Background(), req, "people db", backupOptions{Folder: folder, Kind: kind, Compress: i == 1, Retention: 2})
		if err != nil {
			t.Fatalf("%s backup: %v", kind, err)
		}
		if res.Manifest.SHA256 == "" || res.Verified == "" {
			t.Fatalf("%s: not verified: %+v", kind, res)
		}
		last = res
		time.Sleep(1100 * time.Millisecond) // file names carry seconds
	}
	if !strings.Contains(last.Verified, "integrity_check") {
		t.Fatalf("native SQLite must run integrity_check: %s", last.Verified)
	}
	left, _ := filepath.Glob(filepath.Join(folder, "people_db-*.manifest.json"))
	if len(left) != 2 {
		t.Fatalf("retention 2 must keep 2 backups, got %v", left)
	}

	// Change the live database, then restore the last native backup over it.
	db, err := openSQLite(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM people`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close() // read-only use done
	body := map[string]any{"connection": cfg, "file": last.Path}
	w := serveDatabase(t, http.MethodPost, "/database/restore/preview", body)
	if p := decodeBody[restorePreview](t, w.Body.String()); !p.Compatible || p.Manifest.Kind != "native" {
		t.Fatalf("preview: %s", w.Body.String())
	}
	if w = serveDatabase(t, http.MethodPost, "/database/restore", body); w.Code != http.StatusConflict {
		t.Fatalf("restore without confirm: %d", w.Code)
	}
	body["confirm"] = true
	if w = serveDatabase(t, http.MethodPost, "/database/restore", body); w.Code != 200 {
		t.Fatalf("restore: %d %s", w.Code, w.Body.String())
	}
	w = serveDatabase(t, http.MethodPost, "/database/query", map[string]any{"connection": cfg, "query": "SELECT COUNT(*) AS n FROM people"})
	if !strings.Contains(w.Body.String(), `"n":4`) {
		t.Fatalf("rows must be back: %s", w.Body.String())
	}
	if kept, _ := filepath.Glob(cfg.SQLitePath + ".before-restore-*"); len(kept) != 1 {
		t.Fatalf("the replaced file must be kept: %v", kept)
	}
}

func TestBackupVerificationCatchesTampering(t *testing.T) {
	cfg := editFixture(t)
	res, err := runBackup(context.Background(), dbQueryRequest{Connection: cfg}, "x", backupOptions{Folder: t.TempDir(), Kind: "logical"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(res.Path, []byte("CREATE TABLE x (a INT);"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyBackup(context.Background(), res.Path, res.Manifest); err == nil {
		t.Fatal("a changed backup must fail verification")
	}
}

func TestScheduleNextRunAndMissedRuns(t *testing.T) {
	base := time.Date(2026, 3, 30, 10, 15, 0, 0, time.Local) // Monday
	cases := []struct {
		s    backupSchedule
		want time.Time
	}{
		{backupSchedule{Every: "hourly", At: "00:30"}, time.Date(2026, 3, 30, 10, 30, 0, 0, time.Local)},
		{backupSchedule{Every: "daily", At: "02:00"}, time.Date(2026, 3, 31, 2, 0, 0, 0, time.Local)},
		{backupSchedule{Every: "weekly", At: "09:00", Weekday: 0}, time.Date(2026, 4, 5, 9, 0, 0, 0, time.Local)},
		{backupSchedule{Every: "monthly", At: "01:00", Day: 31}, time.Date(2026, 3, 31, 1, 0, 0, 0, time.Local)},
	}
	for _, c := range cases {
		if got := nextRun(c.s, base); !got.Equal(c.want) {
			t.Errorf("%s: got %v want %v", c.s.Every, got, c.want)
		}
	}
	// April has 30 days: "day 31" runs on the 30th.
	if got := nextRun(backupSchedule{Every: "monthly", At: "01:00", Day: 31}, time.Date(2026, 3, 31, 2, 0, 0, 0, time.Local)); got.Day() != 30 {
		t.Errorf("monthly clamp: %v", got)
	}
	s := backupSchedule{Every: "daily", At: "02:00", LastRun: base}
	due, missed := dueRuns(s, base.Add(72*time.Hour))
	if !due || missed != 2 {
		t.Fatalf("closed for 3 days: due=%v missed=%d", due, missed)
	}
}
