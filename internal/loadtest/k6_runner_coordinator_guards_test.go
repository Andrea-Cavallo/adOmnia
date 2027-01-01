package loadtest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// nilContext is the nil context the guards under test must reject; a literal nil trips SA1012.
var nilContext context.Context

func TestK6CoordinatorStartPlanAndStartGuards(t *testing.T) {
	t.Run("StartPlan runs and waits", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		coordinator.factory = func(options K6RunnerOptions) k6Runner {
			return newFakeK6Runner("plan-run", options)
		}
		id, err := coordinator.StartPlan(t.Context(), Plan{}, FlowInput{})
		if err != nil {
			t.Fatal(err)
		}
		if id != "plan-run" {
			t.Fatalf("id = %q", id)
		}
		result, err := coordinator.Wait(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if result.Details.Status != "passed" {
			t.Fatalf("result = %+v", result)
		}
	})
	t.Run("nil context", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		if _, err := coordinator.StartScenario(nilContext, Scenario{}, FlowInput{}); err == nil || !strings.Contains(err.Error(), "needs a context") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("canceled context", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := coordinator.StartScenario(ctx, Scenario{}, FlowInput{}); !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("nil runner from the factory", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		coordinator.factory = func(options K6RunnerOptions) k6Runner { return nil }
		if _, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{}); err == nil || !strings.Contains(err.Error(), "factory returned nil") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("empty run id", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		coordinator.factory = func(options K6RunnerOptions) k6Runner {
			return newFakeK6Runner("  ", options)
		}
		if _, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{}); err == nil || !strings.Contains(err.Error(), "empty run id") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("duplicate run id", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		coordinator.factory = func(options K6RunnerOptions) k6Runner {
			return newFakeK6Runner("dup", options)
		}
		id, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := coordinator.Wait(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if _, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{}); err == nil || !strings.Contains(err.Error(), `duplicate k6 run id "dup"`) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("busy coordinator", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		var runner *fakeK6Runner
		coordinator.factory = func(options K6RunnerOptions) k6Runner {
			runner = newFakeK6Runner("busy", options)
			runner.block = true
			return runner
		}
		id, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{}); !errors.Is(err, ErrBusy) {
			t.Fatalf("error = %v, want ErrBusy", err)
		}
		if err := coordinator.Stop(id); err != nil {
			t.Fatal(err)
		}
		if _, err := coordinator.Wait(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("shut down coordinator", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		if err := coordinator.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{}); err == nil || !strings.Contains(err.Error(), "shut down") {
			t.Fatalf("start error = %v", err)
		}
		if err := coordinator.Configure(K6RunnerOptions{}); err == nil || !strings.Contains(err.Error(), "shut down") {
			t.Fatalf("configure error = %v", err)
		}
	})
}

func TestK6CoordinatorConfigureGuards(t *testing.T) {
	t.Run("configure while a run is active", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		coordinator.factory = func(options K6RunnerOptions) k6Runner {
			runner := newFakeK6Runner("active", options)
			runner.block = true
			return runner
		}
		id, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{})
		if err != nil {
			t.Fatal(err)
		}
		if err := coordinator.Configure(K6RunnerOptions{Executable: "k6"}); !errors.Is(err, ErrBusy) {
			t.Fatalf("error = %v, want ErrBusy", err)
		}
		if err := coordinator.Stop(id); err != nil {
			t.Fatal(err)
		}
		if _, err := coordinator.Wait(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("configure strips the history owner from the options", func(t *testing.T) {
		history, _ := newK6MemoryHistory()
		coordinator := NewK6Coordinator(nil)
		if err := coordinator.Configure(K6RunnerOptions{Executable: "k6", History: history}); err != nil {
			t.Fatal(err)
		}
		coordinator.mu.Lock()
		defer coordinator.mu.Unlock()
		if coordinator.options.History != nil {
			t.Fatal("Configure kept a second history owner")
		}
		if coordinator.options.Executable != "k6" {
			t.Fatalf("options = %+v", coordinator.options)
		}
	})
}

func TestK6CoordinatorWaitCloseAndStopGuards(t *testing.T) {
	t.Run("wait guards", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		if _, err := coordinator.Wait(nilContext, "x"); err == nil || !strings.Contains(err.Error(), "wait needs a context") {
			t.Fatalf("nil context error = %v", err)
		}
		if _, err := coordinator.Wait(t.Context(), "missing"); err == nil || !strings.Contains(err.Error(), `unknown k6 run "missing"`) {
			t.Fatalf("unknown run error = %v", err)
		}
	})
	t.Run("wait honors context cancellation while the run is active", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		coordinator.factory = func(options K6RunnerOptions) k6Runner {
			runner := newFakeK6Runner("waiting", options)
			runner.block = true
			return runner
		}
		id, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := coordinator.Wait(ctx, id); !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if err := coordinator.Stop(id); err != nil {
			t.Fatal(err)
		}
		if _, err := coordinator.Wait(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("close guards", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		if err := coordinator.Close(nilContext, "x"); err == nil || !strings.Contains(err.Error(), "close needs a context") {
			t.Fatalf("nil context error = %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := coordinator.Close(ctx, "x"); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled context error = %v", err)
		}
		if err := coordinator.Close(t.Context(), "missing"); err == nil || !strings.Contains(err.Error(), `unknown k6 run "missing"`) {
			t.Fatalf("unknown run error = %v", err)
		}
	})
	t.Run("close on a finished run returns the retained cleanup error", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		coordinator.factory = func(options K6RunnerOptions) k6Runner {
			return newFakeK6Runner("finished", options)
		}
		id, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := coordinator.Wait(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if err := coordinator.Close(t.Context(), id); err != nil {
			t.Fatalf("close on a finished run = %v", err)
		}
	})
	t.Run("stop on unknown ids is a no-op", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		if err := coordinator.Stop("missing"); err != nil {
			t.Fatalf("stop = %v", err)
		}
		if err := coordinator.Stop(""); err != nil {
			t.Fatalf("stop = %v", err)
		}
	})
}

func TestK6CoordinatorPrunesFinishedRecords(t *testing.T) {
	coordinator := NewK6Coordinator(nil)
	counter := 0
	coordinator.factory = func(options K6RunnerOptions) k6Runner {
		counter++
		return newFakeK6Runner(fmt.Sprintf("prune-%d", counter), options)
	}
	const total = maxK6CoordinatorRecords + 5
	for index := 1; index <= total; index++ {
		id, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := coordinator.Wait(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	coordinator.mu.Lock()
	retained := len(coordinator.runs)
	order := len(coordinator.order)
	coordinator.mu.Unlock()
	if retained != maxK6CoordinatorRecords || order != maxK6CoordinatorRecords {
		t.Fatalf("retained %d records (order %d), want %d", retained, order, maxK6CoordinatorRecords)
	}
	if _, err := coordinator.Wait(t.Context(), "prune-1"); err == nil || !strings.Contains(err.Error(), "unknown k6 run") {
		t.Fatalf("pruned run error = %v", err)
	}
	if _, err := coordinator.Wait(t.Context(), fmt.Sprintf("prune-%d", total)); err != nil {
		t.Fatalf("newest run was pruned: %v", err)
	}
	if running := coordinator.Running(); running != "" {
		t.Fatalf("Running() = %q after all runs finished", running)
	}
}

func TestK6CoordinatorRunningAndShutdownGuards(t *testing.T) {
	t.Run("running tracks the active run", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		if running := coordinator.Running(); running != "" {
			t.Fatalf("Running() = %q with no runs", running)
		}
		coordinator.factory = func(options K6RunnerOptions) k6Runner {
			runner := newFakeK6Runner("tracked", options)
			runner.block = true
			return runner
		}
		id, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{})
		if err != nil {
			t.Fatal(err)
		}
		if running := coordinator.Running(); running != id {
			t.Fatalf("Running() = %q, want %q", running, id)
		}
		if err := coordinator.Stop(id); err != nil {
			t.Fatal(err)
		}
		if _, err := coordinator.Wait(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if running := coordinator.Running(); running != "" {
			t.Fatalf("Running() = %q after completion", running)
		}
	})
	t.Run("shutdown needs a context", func(t *testing.T) {
		coordinator := NewK6Coordinator(nil)
		if err := coordinator.Shutdown(nilContext); err == nil || !strings.Contains(err.Error(), "shutdown needs a context") {
			t.Fatalf("error = %v", err)
		}
	})
}

// k6ErroringRunner fails Stop and Close so Shutdown error aggregation is observable.
type k6ErroringRunner struct {
	*fakeK6Runner
	stopErr  error
	closeErr error
}

func (r *k6ErroringRunner) Stop() error {
	_ = r.fakeK6Runner.Stop()
	return r.stopErr
}

func (r *k6ErroringRunner) Close(ctx context.Context) error {
	_ = r.fakeK6Runner.Close(ctx)
	return r.closeErr
}

// k6HangingRunner keeps its Wait blocked until the test releases it, so a
// Shutdown join can be observed while the completion watcher is still running.
type k6HangingRunner struct {
	id      string
	release chan struct{}
}

func (r *k6HangingRunner) RunID() string { return r.id }

func (r *k6HangingRunner) StartScenario(context.Context, Scenario, FlowInput) error { return nil }

func (r *k6HangingRunner) StartPlan(context.Context, Plan, FlowInput) error { return nil }

func (r *k6HangingRunner) Stop() error { return nil }

func (r *k6HangingRunner) Wait(ctx context.Context) (K6RunResult, error) {
	select {
	case <-r.release:
		return K6RunResult{Native: Result{Name: "hanging"}}, nil
	case <-ctx.Done():
		return K6RunResult{}, ctx.Err()
	}
}

func (r *k6HangingRunner) Close(context.Context) error { return nil }

func TestK6CoordinatorShutdownAggregatesCleanupErrors(t *testing.T) {
	coordinator := NewK6Coordinator(nil)
	coordinator.factory = func(options K6RunnerOptions) k6Runner {
		runner := newFakeK6Runner("cleanup", options)
		runner.block = true
		return &k6ErroringRunner{fakeK6Runner: runner, stopErr: errors.New("stop failed"), closeErr: errors.New("close failed")}
	}
	if _, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := coordinator.Shutdown(ctx)
	if err == nil || !strings.Contains(err.Error(), "stop failed") || !strings.Contains(err.Error(), "close failed") {
		t.Fatalf("Shutdown error = %v, want both cleanup errors", err)
	}
}

func TestK6CoordinatorShutdownReportsCallerCancellation(t *testing.T) {
	coordinator := NewK6Coordinator(nil)
	release := make(chan struct{})
	coordinator.factory = func(options K6RunnerOptions) k6Runner {
		return &k6HangingRunner{id: "hanging", release: release}
	}
	if _, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := coordinator.Shutdown(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Shutdown error = %v, want context.Canceled", err)
	}
	close(release) // let the completion watcher finish before the test ends
}
