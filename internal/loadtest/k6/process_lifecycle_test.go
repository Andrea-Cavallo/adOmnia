package k6

import (
	"context"
	"errors"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestProcessWaitPreservesK6ExitCodes(t *testing.T) {
	for _, test := range []struct {
		mode   string
		code   int
		status string
	}{
		{mode: "threshold-error", code: ExitThresholdsFailed, status: "failed"},
		{mode: "run-error", code: 107, status: "error"},
	} {
		t.Run(test.mode, func(t *testing.T) {
			t.Setenv(helperModeEnv, test.mode)
			process, err := startHelper(t, ProcessOptions{
				Export: ExportResult{Script: "script", FileName: "script.k6.js"},
			})
			if err != nil {
				t.Fatal(err)
			}
			code, waitErr := process.Wait(t.Context())
			if waitErr != nil || code != test.code {
				t.Fatalf("Wait() = %d, %v; want %d, nil", code, waitErr, test.code)
			}
			if process.IsStopping() {
				t.Fatal("natural process exit was marked as stopping")
			}
			if status := RunStatus(code, process.IsStopping(), waitErr); status != test.status {
				t.Fatalf("RunStatus() = %q, want %q", status, test.status)
			}
		})
	}
}

type processWaitResult struct {
	code int
	err  error
}

func TestProcessStopIsConcurrentAndWaitIsIdempotent(t *testing.T) {
	t.Setenv(helperModeEnv, "run-progress")
	ready := make(chan struct{}, 1)
	process, err := startHelper(t, ProcessOptions{
		Export: ExportResult{Script: "script", FileName: "script.k6.js"},
		OnLine: func(string) {
			select {
			case ready <- struct{}{}:
			default:
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForHelperSignal(t, ready)

	readersDone := make(chan struct{})
	var readers sync.WaitGroup
	for range 4 {
		readers.Go(func() {
			for {
				select {
				case <-readersDone:
					return
				default:
					process.Progress()
					process.DashboardURL()
					runtime.Gosched()
				}
			}
		})
	}

	stopErrors := make(chan error, 8)
	var stoppers sync.WaitGroup
	for range 8 {
		stoppers.Go(func() {
			stopErrors <- process.Stop()
		})
	}
	stoppers.Wait()
	close(stopErrors)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	results := make(chan processWaitResult, 4)
	for range 4 {
		go func() {
			code, err := process.Wait(ctx)
			results <- processWaitResult{code: code, err: err}
		}()
	}
	exitCode := 0
	consistent := true
	var waitErr error
	for index := range 4 {
		result := <-results
		if index == 0 {
			exitCode = result.code
		}
		consistent = consistent && result.code == exitCode
		if result.err != nil && waitErr == nil {
			waitErr = result.err
		}
	}
	cancel()
	close(readersDone)
	readers.Wait()
	for err := range stopErrors {
		if err != nil {
			t.Errorf("Stop() error: %v", err)
		}
	}
	if waitErr != nil {
		t.Fatalf("concurrent Wait() error: %v", waitErr)
	}
	if !consistent {
		t.Fatal("concurrent Wait() calls returned different exit codes")
	}
	if !process.IsStopping() || RunStatus(exitCode, true, nil) != "stopped" {
		t.Fatalf("stop state = %v, exit code %d", process.IsStopping(), exitCode)
	}
	secondCode, secondErr := process.Wait(t.Context())
	if secondCode != exitCode || secondErr != nil {
		t.Fatalf("second Wait() = %d, %v; first = %d, nil", secondCode, secondErr, exitCode)
	}
	if progress, ok := process.Progress(); !ok || progress.Iterations < 1 {
		t.Fatalf("final Progress() = %+v, %v", progress, ok)
	}
}

func TestProcessStartContextCancellationStopsRun(t *testing.T) {
	t.Setenv(helperProcessEnv, "1")
	t.Setenv(helperModeEnv, "run-wait")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready := make(chan struct{}, 1)
	process, err := Start(ctx, ProcessOptions{
		Executable: executable,
		Export:     ExportResult{Script: "script", FileName: "script.k6.js"},
		OnLine: func(line string) {
			if line == "READY" {
				ready <- struct{}{}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, process)
	waitForHelperSignal(t, ready)
	cancel()
	code, waitErr := waitForProcess(t, process)
	if waitErr != nil {
		t.Fatalf("Wait() after context cancellation: %v", waitErr)
	}
	if !process.IsStopping() || RunStatus(code, true, waitErr) != "stopped" {
		t.Fatalf("cancellation state = %v, exit code %d", process.IsStopping(), code)
	}
}

func TestProcessWaitTimeoutDoesNotStopRun(t *testing.T) {
	t.Setenv(helperModeEnv, "run-wait")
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
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	code, err := process.Wait(ctx)
	if code != -1 || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait() = %d, %v; want -1, deadline", code, err)
	}
	if process.IsStopping() {
		t.Fatal("wait timeout stopped the process")
	}
	if err := process.Stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := waitForProcess(t, process); err != nil {
		t.Fatalf("Wait() after Stop: %v", err)
	}
}

func TestProcessCloseRejectsCanceledContextBeforeSideEffects(t *testing.T) {
	t.Setenv(helperModeEnv, "run-wait")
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
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := process.Close(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Close() error = %v, want context canceled", err)
	}
	if process.IsStopping() {
		t.Fatal("Close with a canceled context stopped the process")
	}
	if _, err := os.Stat(process.Directory()); err != nil {
		t.Fatalf("Close with a canceled context removed the directory: %v", err)
	}
	if err := process.Close(t.Context()); err != nil {
		t.Fatalf("Close() retry: %v", err)
	}
	if _, err := os.Stat(process.Directory()); !os.IsNotExist(err) {
		t.Fatalf("directory remains after successful Close retry: %v", err)
	}
}

func TestProcessCloseIsConcurrentAndIdempotent(t *testing.T) {
	process, err := startHelper(t, ProcessOptions{
		Export: ExportResult{Script: "script", FileName: "script.k6.js"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if code, err := process.Wait(t.Context()); err != nil || code != 0 {
		t.Fatalf("Wait() = %d, %v", code, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	errorsCh := make(chan error, 4)
	var closers sync.WaitGroup
	for range 4 {
		closers.Go(func() {
			errorsCh <- process.Close(ctx)
		})
	}
	closers.Wait()
	close(errorsCh)
	for err := range errorsCh {
		if err != nil {
			t.Errorf("Close() error: %v", err)
		}
	}
	if _, err := os.Stat(process.Directory()); !os.IsNotExist(err) {
		t.Fatalf("directory remains after concurrent Close calls: %v", err)
	}
}

func waitForHelperSignal(t *testing.T, ready <-chan struct{}) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-ready:
	case <-timer.C:
		t.Fatal("helper did not become ready")
	}
}

func waitForProcess(t *testing.T, process *Process) (int, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	return process.Wait(ctx)
}
