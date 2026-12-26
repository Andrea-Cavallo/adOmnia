package database

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

// Restore, schedules and history of §7. Schedules run inside the desktop app:
// while adOmnia is closed nothing runs; at the next start a schedule that missed
// its time runs once ("catch-up") and the history records how many runs were missed.

type backupRunRequest struct {
	dbQueryRequest
	backupOptions
	Name string `json:"name"`
}

type restoreRequest struct {
	dbQueryRequest
	File string `json:"file"`
}

type restorePreview struct {
	Manifest   backupManifest `json:"manifest"`
	Target     string         `json:"target"`
	Compatible bool           `json:"compatible"`
	Warnings   []string       `json:"warnings"`
	Overwrites string         `json:"overwrites"`
}

type historyEntry struct {
	Time       time.Time `json:"time"`
	Kind       string    `json:"kind"`    // backup | restore
	Trigger    string    `json:"trigger"` // manual | scheduled | catch-up
	ScheduleID string    `json:"scheduleId,omitempty"`
	Connection string    `json:"connection"`
	File       string    `json:"file,omitempty"`
	Outcome    string    `json:"outcome"` // ok | error
	Error      string    `json:"error,omitempty"`
	Size       int64     `json:"size,omitempty"`
	Verified   string    `json:"verified,omitempty"`
	Missed     int       `json:"missed,omitempty"`
	DurationMS int64     `json:"durationMs"`
}

type backupSchedule struct {
	ID           string `json:"id"`
	ConnectionID string `json:"connectionId"`
	Name         string `json:"name"`
	Every        string `json:"every"` // hourly | daily | weekly | monthly
	At           string `json:"at"`    // HH:MM (hourly uses the minutes)
	Weekday      int    `json:"weekday"`
	Day          int    `json:"day"`
	backupOptions
	Enabled     bool      `json:"enabled"`
	Created     time.Time `json:"created"`
	LastRun     time.Time `json:"lastRun,omitzero"`
	LastOutcome string    `json:"lastOutcome,omitempty"`
	NextRun     time.Time `json:"nextRun,omitzero"`
}

var backupMu sync.Mutex // guards the schedule and history files

func schedulesPath() string {
	return filepath.Join(storage.DataDir(), "database-backup-schedules.json")
}
func historyPath() string { return filepath.Join(storage.DataDir(), "database-backup-history.jsonl") }

func loadSchedules() []backupSchedule {
	var out []backupSchedule
	if data, err := os.ReadFile(schedulesPath()); err == nil {
		_ = json.Unmarshal(data, &out) // a damaged file starts empty rather than blocking backups
	}
	return out
}

func saveSchedules(list []backupSchedule) error {
	data, err := jsonutil.Marshal(list)
	if err != nil {
		return err
	}
	return os.WriteFile(schedulesPath(), data, 0o600)
}

func appendHistory(e historyEntry) {
	backupMu.Lock()
	defer backupMu.Unlock()
	data, err := jsonutil.Marshal(e)
	if err != nil {
		return
	}
	path := historyPath()
	if info, err := os.Stat(path); err == nil && info.Size() > auditMaxBytes {
		_ = os.Rename(path, path+".1") // best effort roll, like the audit log
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) // #nosec G304 -- fixed file in the data dir
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(data, '\n')) // a failing history never blocks a backup
}

func readHistory(limit int) []historyEntry {
	out := []historyEntry{}
	f, err := os.Open(historyPath())
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e historyEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	slices.Reverse(out)
	return out[:min(limit, len(out))]
}

// nextRun is the first scheduled time strictly after t.
func nextRun(s backupSchedule, t time.Time) time.Time {
	hh, mm := 0, 0
	if parts := strings.SplitN(s.At, ":", 2); len(parts) == 2 {
		hh, _ = strconv.Atoi(parts[0])
		mm, _ = strconv.Atoi(parts[1])
	}
	t = t.Local()
	if s.Every == "hourly" {
		c := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), mm, 0, 0, time.Local)
		if !c.After(t) {
			c = c.Add(time.Hour)
		}
		return c
	}
	for i := range 400 {
		d := t.AddDate(0, 0, i)
		c := time.Date(d.Year(), d.Month(), d.Day(), hh, mm, 0, 0, time.Local)
		if !c.After(t) {
			continue
		}
		switch s.Every {
		case "weekly":
			if int(c.Weekday()) != s.Weekday {
				continue
			}
		case "monthly":
			last := time.Date(c.Year(), c.Month()+1, 0, 0, 0, 0, 0, time.Local).Day()
			if c.Day() != min(max(s.Day, 1), last) {
				continue
			}
		}
		return c
	}
	return t.Add(24 * time.Hour)
}

// dueRuns says whether a schedule is due at now and how many runs were missed.
func dueRuns(s backupSchedule, now time.Time) (bool, int) {
	base := s.LastRun
	if base.IsZero() {
		base = s.Created
	}
	next := nextRun(s, base)
	if now.Before(next) {
		return false, 0
	}
	missed := 0
	for n := nextRun(s, next); !n.After(now) && missed < 10000; n = nextRun(s, n) {
		missed++
	}
	return true, missed
}

var schedulerOnce sync.Once

// StartBackupScheduler checks the schedules every minute while the app runs.
func StartBackupScheduler() {
	schedulerOnce.Do(func() {
		go func() {
			time.Sleep(30 * time.Second) // let the app start before a catch-up run
			for {
				runDueSchedules(context.Background(), time.Now())
				time.Sleep(time.Minute)
			}
		}()
	})
}

func runDueSchedules(ctx context.Context, now time.Time) {
	for _, s := range loadSchedules() {
		due, missed := dueRuns(s, now)
		if !s.Enabled || !due {
			continue
		}
		trigger := "scheduled"
		if missed > 0 || now.Sub(nextRun(s, s.LastRun)) > 5*time.Minute && !s.LastRun.IsZero() {
			trigger = "catch-up"
		}
		bctx, cancel := context.WithTimeout(ctx, 6*time.Hour)
		e := backupWithHistory(bctx, dbQueryRequest{ConnectionID: s.ConnectionID}, s.Name, s.backupOptions, trigger)
		cancel()
		e.ScheduleID, e.Missed = s.ID, missed
		appendHistory(e)
		updateSchedule(s.ID, func(cur *backupSchedule) {
			cur.LastRun, cur.LastOutcome = now, e.Outcome
			cur.NextRun = nextRun(*cur, now)
		})
	}
}

func updateSchedule(id string, fn func(*backupSchedule)) {
	backupMu.Lock()
	defer backupMu.Unlock()
	list := loadSchedules()
	for i := range list {
		if list[i].ID == id {
			fn(&list[i])
		}
	}
	_ = saveSchedules(list) // best effort: the next tick retries
}

func backupWithHistory(ctx context.Context, req dbQueryRequest, name string, opt backupOptions, trigger string) historyEntry {
	start := time.Now()
	res, err := runBackup(ctx, req, name, opt)
	e := historyEntry{Time: start.UTC(), Kind: "backup", Trigger: trigger, Connection: name, File: res.Path, Outcome: "ok",
		Size: res.Manifest.Size, Verified: res.Verified, DurationMS: time.Since(start).Milliseconds()}
	if err != nil {
		e.Outcome, e.Error = "error", err.Error()
	}
	recordOperation("backup", dbQueryRequest{ConnectionID: req.ConnectionID, Connection: dbConnectionRequest{Driver: res.Manifest.Engine}, Query: "-- " + opt.Kind + " backup " + filepath.Base(res.Path)}, dbQueryResponse{}, err, time.Since(start))
	return e
}

func databaseBackupRunHandler(w http.ResponseWriter, r *http.Request) {
	var req backupRunRequest
	if !decodePost(w, r, &req) {
		return
	}
	e := backupWithHistory(r.Context(), req.dbQueryRequest, req.Name, req.backupOptions, "manual")
	appendHistory(e)
	if e.Outcome != "ok" {
		http.Error(w, e.Error, http.StatusBadRequest)
		return
	}
	man, _ := readManifest(e.File)
	dbWriteJSON(w, backupResult{Manifest: man, Path: e.File, Verified: e.Verified})
}

func databaseBackupSchedulesHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action   string         `json:"action"` // list | save | delete
		Schedule backupSchedule `json:"schedule"`
	}
	if !decodePost(w, r, &req) {
		return
	}
	backupMu.Lock()
	defer backupMu.Unlock()
	list := loadSchedules()
	s := req.Schedule
	switch req.Action {
	case "save":
		if err := validateSchedule(s); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		idx := slices.IndexFunc(list, func(x backupSchedule) bool { return x.ID == s.ID })
		if idx < 0 {
			s.ID, s.Created = strconv.FormatInt(time.Now().UnixNano(), 36), time.Now()
			list = append(list, s)
		} else {
			s.Created, s.LastRun, s.LastOutcome = list[idx].Created, list[idx].LastRun, list[idx].LastOutcome
			list[idx] = s
		}
	case "delete":
		list = slices.DeleteFunc(list, func(x backupSchedule) bool { return x.ID == s.ID })
	}
	if req.Action == "save" || req.Action == "delete" {
		if err := saveSchedules(list); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	for i := range list {
		base := list[i].LastRun
		if base.IsZero() {
			base = list[i].Created
		}
		list[i].NextRun = nextRun(list[i], base)
	}
	if list == nil {
		list = []backupSchedule{}
	}
	dbWriteJSON(w, list)
}

func validateSchedule(s backupSchedule) error {
	switch {
	case s.ConnectionID == "":
		return errors.New("choose a saved connection")
	case !slices.Contains([]string{"hourly", "daily", "weekly", "monthly"}, s.Every):
		return errors.New("every must be hourly, daily, weekly or monthly")
	case !filepath.IsAbs(strings.TrimSpace(s.Folder)):
		return errors.New("choose an absolute destination folder")
	}
	if _, err := time.Parse("15:04", s.At); err != nil {
		return errors.New("the time must be HH:MM")
	}
	return nil
}

func databaseBackupHistoryHandler(w http.ResponseWriter, _ *http.Request) {
	dbWriteJSON(w, readHistory(200))
}

// restoreTarget checks the backup against the target connection.
func restoreTarget(ctx context.Context, req restoreRequest) (restorePreview, dbConnectionRequest, func(), error) {
	p := restorePreview{Warnings: []string{}}
	path, _, err := sourceFile(req.File)
	if err != nil {
		return p, dbConnectionRequest{}, nil, err
	}
	cfg, closeTunnel, err := cliConfig(ctx, req.dbQueryRequest)
	if err != nil {
		return p, cfg, nil, err
	}
	engine := engineName(cfg.Driver)
	man, err := readManifest(path)
	if err != nil {
		if !strings.HasSuffix(strings.TrimSuffix(strings.ToLower(path), ".gz"), ".sql") {
			closeTunnel()
			return p, cfg, nil, errors.New("this file has no adOmnia manifest: restore a backup made here, or import a .sql script")
		}
		man = backupManifest{File: filepath.Base(path), Engine: engine, Kind: "logical", Compressed: strings.HasSuffix(path, ".gz")}
		p.Warnings = append(p.Warnings, "No manifest: the file is run as a SQL script and cannot be verified first.")
	}
	p.Manifest, p.Target = man, cfg.Database
	if engine == "sqlite" {
		p.Target = cfg.SQLitePath
	}
	p.Compatible = man.Engine == engine
	if !p.Compatible {
		p.Warnings = append(p.Warnings, "The backup is a "+man.Engine+" backup and the target is "+engine+".")
	} else if v := serverVersion(ctx, req.dbQueryRequest, engine); majorOf(man.ServerVersion) > majorOf(v) && majorOf(v) > 0 {
		p.Warnings = append(p.Warnings, "The backup comes from a newer server ("+man.ServerVersion+" → "+v+"): it may not restore.")
	}
	p.Overwrites = map[bool]string{true: "The whole database file is replaced (a copy of the current file is kept next to it).",
		false: "Objects in the backup are dropped and recreated; data written since the backup in those objects is lost."}[engine == "sqlite" && man.Kind == "native"]
	if man.Kind == "logical" {
		p.Overwrites = "The script runs on the target: CREATE TABLE fails if the table exists, rows are inserted."
	}
	return p, cfg, closeTunnel, nil
}

func majorOf(v string) int {
	n, _ := strconv.Atoi(strings.SplitN(strings.TrimSpace(v), ".", 2)[0])
	return n
}

func databaseRestorePreviewHandler(w http.ResponseWriter, r *http.Request) {
	var req restoreRequest
	if !decodePost(w, r, &req) {
		return
	}
	p, _, closeTunnel, err := restoreTarget(r.Context(), req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	closeTunnel()
	dbWriteJSON(w, p)
}

func databaseRestoreHandler(w http.ResponseWriter, r *http.Request) {
	var req restoreRequest
	if !decodePost(w, r, &req) {
		return
	}
	cfgForPolicy := req.dbQueryRequest
	if req.ConnectionID != "" {
		if saved, err := savedConfig(req.ConnectionID); err == nil {
			cfgForPolicy.Connection = saved
		}
	}
	if cfgForPolicy.Connection.ReadOnly {
		http.Error(w, errReadOnly.Error(), http.StatusForbidden)
		return
	}
	if !req.Confirm {
		http.Error(w, "a restore overwrites the target: review it and confirm", http.StatusConflict)
		return
	}
	start := time.Now()
	p, cfg, closeTunnel, err := restoreTarget(r.Context(), req)
	if err == nil {
		defer closeTunnel()
		if !p.Compatible {
			err = errors.New(p.Warnings[len(p.Warnings)-1])
		} else if p.Manifest.SHA256 != "" {
			_, err = verifyBackup(r.Context(), req.File, p.Manifest)
		}
	}
	if err == nil {
		err = restoreFile(r.Context(), req, cfg, p.Manifest)
	}
	e := historyEntry{Time: start.UTC(), Kind: "restore", Trigger: "manual", Connection: cfgForPolicy.Connection.Name, File: req.File, Outcome: "ok", DurationMS: time.Since(start).Milliseconds()}
	if err != nil {
		e.Outcome, e.Error = "error", err.Error()
	}
	appendHistory(e)
	audit := req.dbQueryRequest
	audit.Query = "-- restore " + filepath.Base(req.File)
	recordOperation("restore", audit, dbQueryResponse{}, err, time.Since(start))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	dbWriteJSON(w, map[string]any{"ok": true, "durationMs": e.DurationMS})
}

func openBackupStream(path string, gz bool) (io.ReadCloser, error) {
	f, err := os.Open(path) // #nosec G304 -- backup chosen by the user
	if err != nil {
		return nil, err
	}
	if !gz {
		return f, nil
	}
	zr, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{zr, f}, nil
}

func restoreFile(ctx context.Context, req restoreRequest, cfg dbConnectionRequest, man backupManifest) error {
	if man.Kind == "logical" {
		in, err := openBackupStream(req.File, man.Compressed)
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(in, maxScriptBytes+1))
		_ = in.Close() // read-only handle
		if err != nil || len(data) > maxScriptBytes {
			return errors.New("the script is larger than 256 MB or unreadable")
		}
		db, driver, cleanup, _, err := openSQL(ctx, &req.dbQueryRequest)
		if err != nil {
			return err
		}
		defer cleanup()
		sum, err := runScript(ctx, db, splitScript(driver, string(data)), sqlScriptRequest{Transaction: driver == "postgres" || driver == "sqlite"}, func(int) {})
		if err == nil && sum.Failed > 0 {
			err = fmt.Errorf("%d statements failed, first: %s", sum.Failed, sum.Errors[0].Reason)
		}
		return err
	}
	switch man.Engine {
	case "sqlite":
		return restoreSQLite(ctx, req, cfg, man)
	case "postgres":
		return restoreTool(ctx, "pg_restore", pgEnv(cfg), nil, "--clean", "--if-exists", "--no-owner", "--no-password", "-h", cfg.Host, "-p", strconv.Itoa(cfg.Port), "-U", cfg.User, "-d", cfg.Database, req.File)
	case "mysql":
		in, err := openBackupStream(req.File, man.Compressed)
		if err != nil {
			return err
		}
		defer in.Close()
		return restoreTool(ctx, "mysql", []string{"MYSQL_PWD=" + cfg.Password}, in, "-h", cfg.Host, "-P", strconv.Itoa(cfg.Port), "-u", cfg.User, cfg.Database)
	case "mongodb":
		args, config, err := mongoToolArgs(cfg, "--archive="+req.File, "--drop")
		if err != nil {
			return err
		}
		defer os.Remove(config)
		if man.Compressed {
			args = append(args, "--gzip")
		}
		return restoreTool(ctx, "mongorestore", nil, nil, args...)
	}
	return errors.New("native restore is not available for " + man.Engine)
}

func restoreTool(ctx context.Context, tool string, env []string, stdin io.Reader, args ...string) error {
	bin, err := exec.LookPath(tool)
	if err != nil {
		return fmt.Errorf("%s was not found on PATH: install the client tools", tool)
	}
	cmd := procutil.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = stdin
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s failed: %s", tool, clip(strings.TrimSpace(string(out)), 600))
	}
	return nil
}

// restoreSQLite swaps the database file: the backup is written next to it,
// checked, the current file is kept as .before-restore, then renamed over.
func restoreSQLite(ctx context.Context, req restoreRequest, cfg dbConnectionRequest, man backupManifest) error {
	target, err := SanitizeSQLitePath(cfg.SQLitePath)
	if err != nil || target == ":memory:" {
		return errors.New("the target SQLite file is not valid")
	}
	if req.ConnectionID != "" {
		connections.disconnect(req.ConnectionID) // release the file before replacing it
	}
	tmp := target + ".restoring"
	in, err := openBackupStream(req.File, man.Compressed)
	if err != nil {
		return err
	}
	err = writeCompressed(tmp, false, func(w io.Writer) error { _, err := io.Copy(w, in); return err })
	_ = in.Close() // read-only handle
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	check := backupManifest{Engine: "sqlite", Kind: "native"}
	if check.Size, check.SHA256, err = fileDigest(tmp); err != nil {
		return err
	}
	if _, err := verifyBackup(ctx, tmp, check); err != nil {
		return err
	}
	if _, err := os.Stat(target); err == nil {
		if err := os.Rename(target, target+".before-restore-"+time.Now().Format("20060102-150405")); err != nil {
			return fmt.Errorf("the database file is in use: close other programs using it: %w", err)
		}
	}
	return os.Rename(tmp, target)
}
