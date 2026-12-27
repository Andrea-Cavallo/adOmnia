package loadtest

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestK6RunnerStartsNativeFlowStressPlan(t *testing.T) {
	options := k6RunnerTestOptions(t)
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	plan := k6RunnerFlowPlan()
	if err := runner.StartPlan(t.Context(), plan, FlowInput{}); err != nil {
		t.Fatal(err)
	}
	result, err := waitForK6Runner(t, runner)
	if err != nil {
		t.Fatal(err)
	}
	if result.Details.Status != "passed" || result.Native.Name != "Checkout" || result.Native.Executor != ExecutorVUs {
		t.Fatalf("flow plan result = %+v", result)
	}
	if result.Native.Manifest == nil || result.Native.Manifest.Target != "flow" || result.Native.TotalRequests != 4 {
		t.Fatalf("flow plan native manifest or totals = %+v", result.Native)
	}
	if len(result.Native.GateFailures) != 0 {
		t.Fatalf("flow plan unexpected gate failures: %v", result.Native.GateFailures)
	}
	if err := runner.StartPlan(t.Context(), plan, FlowInput{}); err == nil || !strings.Contains(err.Error(), "already been started") {
		t.Fatalf("second StartPlan() error = %v", err)
	}
}

func k6RunnerFlowPlan() Plan {
	maxError := 100.0
	return Plan{
		Format: PlanFormat, Version: 1, FlowName: "Checkout",
		Graph: Graph{
			Nodes: []Node{
				{ID: "start", Type: "start"},
				{ID: "create-node", Type: "request", Label: "Create order", Config: NodeConfig{
					Request: &requestcontract.Request{
						ID: "req-create", Name: "Create order", Type: "http", Method: "POST", URL: "https://api.test/orders",
						Headers: []requestcontract.KVRow{{Key: "Content-Type", Value: "application/json", Enabled: true}},
						Bodies:  []requestcontract.Body{{Type: "raw", Raw: `{"item":"book"}`}},
					},
				}},
				{ID: "end", Type: "end"},
			},
			Edges: []Edge{
				{Source: "start", Target: "create-node", Branch: "next"},
				{Source: "create-node", Target: "end", Branch: "next"},
			},
		},
		Config: StressConfig{Mode: "duration", VUs: 1, DurationS: 1, MaxErrorPct: &maxError},
	}
}

type k6RunnerWaitOutcome struct {
	result K6RunResult
	err    error
}

func TestK6RunnerConcurrentStopWaitAndClose(t *testing.T) {
	options := k6RunnerTestOptions(t)
	t.Setenv(k6RunnerModeEnv, "wait")
	ready := make(chan struct{}, 1)
	options.OnLine = func(line string) {
		if line != "READY" {
			return
		}
		select {
		case ready <- struct{}{}:
		default:
		}
	}
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	if err := runner.StartScenario(t.Context(), k6RunnerScenario(), FlowInput{}); err != nil {
		t.Fatal(err)
	}
	waitForK6RunnerSignal(t, ready)
	waitResults := make(chan k6RunnerWaitOutcome, 4)
	closeErrors := make(chan error, 4)
	stopErrors := make(chan error, 8)
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			result, err := runner.Wait(ctx)
			waitResults <- k6RunnerWaitOutcome{result: result, err: err}
		})
		workers.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			closeErrors <- runner.Close(ctx)
		})
	}
	for range 8 {
		workers.Go(func() {
			stopErrors <- runner.Stop()
		})
	}
	allDone := make(chan struct{})
	go func() {
		workers.Wait()
		close(allDone)
	}()
	select {
	case <-allDone:
	case <-time.After(15 * time.Second):
		_ = runner.Stop()
		t.Fatal("concurrent lifecycle calls did not finish")
	}
	close(waitResults)
	close(closeErrors)
	close(stopErrors)
	for outcome := range waitResults {
		if outcome.err != nil {
			t.Errorf("Wait() error: %v", outcome.err)
		}
		if outcome.result.Details.Status != "stopped" || !outcome.result.Native.Aborted {
			t.Errorf("Wait() status = %q, aborted = %t", outcome.result.Details.Status, outcome.result.Native.Aborted)
		}
	}
	for err := range closeErrors {
		if err != nil {
			t.Errorf("Close() error: %v", err)
		}
	}
	for err := range stopErrors {
		if err != nil {
			t.Errorf("Stop() error: %v", err)
		}
	}
}

func TestK6RunnerWaitTimeoutDoesNotStopProcess(t *testing.T) {
	options := k6RunnerTestOptions(t)
	t.Setenv(k6RunnerModeEnv, "wait")
	ready := make(chan struct{}, 1)
	options.OnLine = func(line string) {
		if line == "READY" {
			select {
			case ready <- struct{}{}:
			default:
			}
		}
	}
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	if err := runner.StartScenario(t.Context(), k6RunnerScenario(), FlowInput{}); err != nil {
		t.Fatal(err)
	}
	waitForK6RunnerSignal(t, ready)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := runner.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait() error = %v, want deadline", err)
	}
	if err := runner.Stop(); err != nil {
		t.Fatal(err)
	}
	result, err := waitForK6Runner(t, runner)
	if err != nil || result.Details.Status != "stopped" {
		t.Fatalf("final Wait() = %+v, %v", result, err)
	}
}

func TestK6RunnerParentCancellationStopsProcess(t *testing.T) {
	options := k6RunnerTestOptions(t)
	t.Setenv(k6RunnerModeEnv, "wait")
	ready := make(chan struct{}, 1)
	options.OnLine = func(line string) {
		if line == "READY" {
			select {
			case ready <- struct{}{}:
			default:
			}
		}
	}
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	runCtx, cancelRun := context.WithCancel(t.Context())
	if err := runner.StartScenario(runCtx, k6RunnerScenario(), FlowInput{}); err != nil {
		t.Fatal(err)
	}
	waitForK6RunnerSignal(t, ready)
	cancelRun()
	result, err := waitForK6Runner(t, runner)
	if err != nil || result.Details.Status != "stopped" || !result.Native.Aborted {
		t.Fatalf("Wait() after cancellation = %+v, %v", result, err)
	}
}

func TestK6RunnerCloseBeforeStartPreventsLaunch(t *testing.T) {
	runner := NewK6Runner(k6RunnerTestOptions(t))
	if err := runner.Stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := waitForK6Runner(t, runner); err == nil || !strings.Contains(err.Error(), "not been started") {
		t.Fatalf("Wait() before Start error = %v", err)
	}
	if err := runner.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := runner.StartScenario(t.Context(), k6RunnerScenario(), FlowInput{}); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("StartScenario() after Close error = %v", err)
	}
}

func waitForK6RunnerSignal(t *testing.T, ready <-chan struct{}) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-ready:
	case <-timer.C:
		t.Fatal("helper did not become ready")
	}
}
