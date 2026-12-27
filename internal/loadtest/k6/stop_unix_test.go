//go:build !windows

package k6

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestProcessStopAllowsGracefulInterrupt(t *testing.T) {
	t.Setenv(helperModeEnv, "run-grace")
	ready := make(chan struct{}, 1)
	var lines []string
	process, err := startHelper(t, ProcessOptions{
		Export: ExportResult{Script: "script", FileName: "script.k6.js"},
		OnLine: func(line string) {
			lines = append(lines, line)
			if line == "READY" {
				ready <- struct{}{}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForHelperSignal(t, ready)
	started := time.Now()
	if err := process.Stop(); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("Stop blocked for %s instead of returning after the interrupt", elapsed)
	}
	code, err := waitForProcess(t, process)
	if err != nil || code != 105 {
		t.Fatalf("Wait() = %d, %v; want graceful exit 105", code, err)
	}
	if !slices.Contains(lines, "INTERRUPTED") {
		t.Fatalf("helper did not handle the interrupt: %q", lines)
	}
	if _, err := os.Stat(filepath.Join(process.Directory(), "summary.json")); err != nil {
		t.Fatalf("graceful stop did not preserve the summary: %v", err)
	}
	if RunStatus(code, process.IsStopping(), err) != "stopped" {
		t.Fatal("graceful stop has the wrong runner status")
	}
}

func TestProcessStopEscalatesAfterGrace(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the production stop grace period")
	}
	t.Setenv(helperModeEnv, "run-ignore-interrupt")
	ready := make(chan struct{}, 1)
	process, err := startHelper(t, ProcessOptions{
		Export: ExportResult{Script: "script", FileName: "script.k6.js"},
		OnLine: func(line string) {
			if line == "READY" {
				ready <- struct{}{}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForHelperSignal(t, ready)
	started := time.Now()
	if err := process.Stop(); err != nil {
		t.Fatal(err)
	}
	// This test intentionally crosses the production 10 second grace period.
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	code, err := process.Wait(ctx)
	elapsed := time.Since(started)
	if err != nil {
		t.Fatalf("Wait() after grace escalation: %v", err)
	}
	if elapsed < 8*time.Second || elapsed > 15*time.Second {
		t.Fatalf("stop escalated after %s, want the configured grace period", elapsed)
	}
	if !process.IsStopping() || RunStatus(code, true, err) != "stopped" {
		t.Fatalf("escalated stop state = %v, exit code %d", process.IsStopping(), code)
	}
}
