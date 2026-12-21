package strix

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func strixCovHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func TestStrixCleanAndSnapshotCov(t *testing.T) {
	line := "\x1b[31msecret sk-123\x1b[0m"
	cleaned := clean(line, "sk-123")
	if strings.Contains(cleaned, "sk-123") || strings.Contains(cleaned, "\x1b") || !strings.Contains(cleaned, "***") {
		t.Fatalf("clean = %q", cleaned)
	}
	long := strings.Repeat("a", maxLogLineSize+50)
	if got := clean(long, ""); len(got) != maxLogLineSize+len("…") && !strings.HasSuffix(got, "…") {
		t.Fatalf("clean truncation len = %d suffix=%q", len(got), got[len(got)-3:])
	}
	if got := firstLine("\x1b[32m1.2.3\x1b[0m\nignored"); got != "1.2.3" {
		t.Fatalf("firstLine = %q", got)
	}
	if got := firstLine("   "); got != "" {
		t.Fatalf("blank firstLine = %q", got)
	}

	r := &run{}
	for range maxLogLines + 10 {
		r.log("line")
	}
	snap := r.snapshot(0)
	if len(snap.Output) != maxLogLines || snap.Offset != maxLogLines+10 {
		t.Fatalf("snapshot len=%d offset=%d", len(snap.Output), snap.Offset)
	}
	// Asking from an old absolute index is clamped after truncation.
	old := r.snapshot(2)
	if len(old.Output) != maxLogLines {
		t.Fatalf("old snapshot len = %d", len(old.Output))
	}
	// Asking from the current offset yields no new lines.
	if fresh := r.snapshot(snap.Offset); len(fresh.Output) != 0 {
		t.Fatalf("fresh output = %v", fresh.Output)
	}
	r.finish(StateFailed, 3, errors.New("boom"))
	finished := r.snapshot(0)
	if finished.State != StateFailed || finished.ExitCode != 3 || finished.Error != "boom" || finished.FinishedAt.IsZero() {
		t.Fatalf("finished = %+v", finished)
	}
}

func TestStrixManagerErrorPathsCov(t *testing.T) {
	manager := NewManager(t.TempDir())
	if _, err := manager.Start(Options{}, LLM{Model: "x"}); err == nil {
		t.Fatal("invalid options must fail")
	}
	root := t.TempDir()
	if _, err := manager.Start(Options{Root: root}, LLM{}); err == nil || !strings.Contains(err.Error(), "no AI model") {
		t.Fatalf("missing model = %v", err)
	}
	manager.binary = func() (string, error) { return "", errors.New("binary missing") }
	if _, err := manager.Start(Options{Root: root}, LLM{Model: "x"}); err == nil || !strings.Contains(err.Error(), "binary missing") {
		t.Fatalf("binary error = %v", err)
	}
	for _, id := range []string{"unknown"} {
		if _, err := manager.Status(id, 0); err == nil {
			t.Fatal("Status unknown must fail")
		}
		if err := manager.Cancel(id); err == nil {
			t.Fatal("Cancel unknown must fail")
		}
		if _, err := manager.Report(id); err == nil {
			t.Fatal("Report unknown must fail")
		}
		if _, err := manager.Export(id); err == nil {
			t.Fatal("Export unknown must fail")
		}
	}
	if _, err := manager.Install(InstallPlan{}); err == nil || !strings.Contains(err.Error(), "no install plan") {
		t.Fatalf("empty install plan = %v", err)
	}

	// Cancel a registered run whose context cancels cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancelled := &run{cancel: cancel, info: Run{ID: "run-1", State: StateRunning}}
	manager.mu.Lock()
	manager.runs["run-1"] = cancelled
	manager.mu.Unlock()
	if err := manager.Cancel("run-1"); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("Cancel must cancel the run context")
	}
	// Report/Export on a run without results return a readable error instead of panicking.
	if _, err := manager.Report("run-1"); err == nil {
		t.Fatal("report without results should fail")
	}
	if _, err := manager.Export("run-1"); err == nil {
		t.Fatal("export without results should fail")
	}
}

func TestStrixExecuteFailsWhenCommandMissingCov(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(t.TempDir())
	manager.binary = func() (string, error) { return filepath.Join(t.TempDir(), "missing-binary"), nil }
	started, err := manager.Start(Options{Root: root, Mode: ModeQuick}, LLM{Model: "x"})
	if err != nil {
		t.Fatal(err)
	}
	var status Run
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		status, err = manager.Status(started.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		if status.State != StatePreparing && status.State != StateRunning {
			break
		}
	}
	if status.State != StateFailed || status.Error == "" {
		t.Fatalf("status = %+v", status)
	}
}

func TestStrixDetectAndPlanInstallCov(t *testing.T) {
	home := strixCovHome(t)
	emptyBin := t.TempDir()
	t.Setenv("PATH", emptyBin)
	t.Setenv("Path", emptyBin)

	// No binary anywhere.
	if _, err := FindBinary(); err == nil {
		t.Fatal("FindBinary should fail without strix")
	}
	// PlanInstall without uv or pipx fails cleanly.
	if _, err := PlanInstall(); err == nil || !strings.Contains(err.Error(), "uv or pipx") {
		t.Fatalf("PlanInstall error = %v", err)
	}
	// Place a home candidate binary.
	name := "strix"
	if runtime.GOOS == "windows" {
		name = "strix.exe"
	}
	candidate := filepath.Join(home, ".local", "bin", name)
	if err := os.MkdirAll(filepath.Dir(candidate), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(candidate, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	found, err := FindBinary()
	if err != nil || found != candidate {
		t.Fatalf("FindBinary = %q err=%v", found, err)
	}
	// Detect with an already-cancelled context avoids waiting on Docker.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	info := Detect(ctx)
	if !info.Installed || info.Binary != candidate || info.DockerReady || info.DockerNote == "" {
		t.Fatalf("detect = %+v", info)
	}
}

func TestStrixTerminateNilProcessCov(t *testing.T) {
	if err := terminate(&execCmdCov); err != nil {
		t.Fatalf("terminate zero command = %v", err)
	}
}
