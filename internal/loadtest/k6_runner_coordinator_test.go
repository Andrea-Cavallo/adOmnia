package loadtest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
)

type fakeK6Runner struct {
	id       string
	options  K6RunnerOptions
	result   K6RunResult
	startErr error
	block    bool
	resolve  bool

	mu         sync.Mutex
	startOnce  sync.Once
	stopOnce   sync.Once
	started    chan struct{}
	done       chan struct{}
	startCalls int
}

func newFakeK6Runner(id string, options K6RunnerOptions) *fakeK6Runner {
	return &fakeK6Runner{
		id: id, options: options, started: make(chan struct{}), done: make(chan struct{}),
		result: K6RunResult{
			Native:  Result{Name: "fake " + id, StartedAt: time.Unix(1700000000, 0).UTC().Format(time.RFC3339Nano)},
			Details: k6.LoadRunResult{Status: "passed"},
		},
	}
}

func (f *fakeK6Runner) RunID() string { return f.id }

func (f *fakeK6Runner) StartScenario(ctx context.Context, _ Scenario, _ FlowInput) error {
	return f.start(ctx)
}

func (f *fakeK6Runner) StartPlan(ctx context.Context, _ Plan, _ FlowInput) error {
	return f.start(ctx)
}

func (f *fakeK6Runner) start(ctx context.Context) error {
	f.mu.Lock()
	f.startCalls++
	f.mu.Unlock()
	if f.options.AuthorizeProcess != nil {
		if err := f.options.AuthorizeProcess(ctx); err != nil {
			return err
		}
	}
	if f.resolve && f.options.ResolveLinkedSecret != nil {
		if _, err := f.options.ResolveLinkedSecret(ctx, "vault:test"); err != nil {
			return err
		}
	}
	if f.startErr != nil {
		return f.startErr
	}
	f.startOnce.Do(func() { close(f.started) })
	if f.options.OnLine != nil {
		f.options.OnLine("running (01.0s), 2/3 VUs, 2 complete and 1 interrupted iterations")
	}
	return nil
}

func (f *fakeK6Runner) Stop() error {
	f.stopOnce.Do(func() {
		f.mu.Lock()
		f.result.Details.Status = "stopped"
		f.result.Native.Aborted = true
		f.mu.Unlock()
		close(f.done)
	})
	return nil
}

func (f *fakeK6Runner) Wait(ctx context.Context) (K6RunResult, error) {
	if f.block {
		select {
		case <-f.done:
		case <-ctx.Done():
			return K6RunResult{}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.result, nil
}

func (f *fakeK6Runner) Close(ctx context.Context) error {
	_ = f.Stop()
	select {
	case <-f.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *fakeK6Runner) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.startCalls
}

type coordinatorEvent struct {
	name    string
	payload any
}

func TestK6CoordinatorCreatesRunnerPerRunAndOwnsHistory(t *testing.T) {
	base, _ := newK6MemoryHistory()
	var puts atomic.Int64
	history := &History{
		Put: func(bucket, key string, value []byte) error {
			puts.Add(1)
			return base.Put(bucket, key, value)
		},
		Get: base.Get, List: base.List, Delete: base.Delete,
	}
	coordinator := NewK6Coordinator(history)
	var runners []*fakeK6Runner
	coordinator.factory = func(options K6RunnerOptions) k6Runner {
		runner := newFakeK6Runner(fmt.Sprintf("run-%d", len(runners)+1), options)
		runners = append(runners, runner)
		return runner
	}
	var eventsMu sync.Mutex
	var events []coordinatorEvent
	coordinator.SetEmitter(func(name string, payload any) {
		eventsMu.Lock()
		events = append(events, coordinatorEvent{name: name, payload: payload})
		eventsMu.Unlock()
	})

	for index := range 2 {
		id, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{})
		if err != nil {
			t.Fatal(err)
		}
		if want := fmt.Sprintf("run-%d", index+1); id != want {
			t.Fatalf("RunID = %q, want %q", id, want)
		}
		if _, err := coordinator.Wait(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	if len(runners) != 2 || runners[0] == runners[1] {
		t.Fatalf("runners = %p, want two distinct instances", runners)
	}
	for _, runner := range runners {
		if runner.calls() != 1 {
			t.Errorf("start calls = %d, want 1", runner.calls())
		}
		if runner.options.History != nil {
			t.Error("runner received a second history owner")
		}
	}
	if puts.Load() != 4 {
		t.Fatalf("history Put calls = %d, want two writes per run and no duplicate owner", puts.Load())
	}
	waitForCoordinatorEvents(t, &eventsMu, &events, func() int {
		count := 0
		for _, event := range events {
			if event.name == EventFinished {
				count++
			}
		}
		return count
	}, 2)
}

func TestK6CoordinatorRunsDefaultRunner(t *testing.T) {
	history, _ := newK6MemoryHistory()
	coordinator := NewK6Coordinator(history)
	if err := coordinator.Configure(k6RunnerTestOptions(t)); err != nil {
		t.Fatal(err)
	}
	id, err := coordinator.StartScenario(t.Context(), k6RunnerScenario(), FlowInput{})
	if err != nil {
		t.Fatal(err)
	}
	result, err := coordinator.Wait(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if result.Details.Status != "passed" || result.Saved == nil {
		t.Fatalf("default runner result = %+v, error = %v", result, err)
	}
}

func TestK6CoordinatorInjectsDependenciesAndProgress(t *testing.T) {
	type contextKey struct{}
	coordinator := NewK6Coordinator(nil)
	var runner *fakeK6Runner
	coordinator.factory = func(options K6RunnerOptions) k6Runner {
		runner = newFakeK6Runner("injected", options)
		runner.resolve = true
		return runner
	}
	var authorizeCalls, resolverCalls atomic.Int64
	var parentLines []string
	err := coordinator.Configure(K6RunnerOptions{
		Executable: "configured-k6", IncludeReport: true,
		AuthorizeProcess: func(ctx context.Context) error {
			authorizeCalls.Add(1)
			if ctx.Value(contextKey{}) != "parent" {
				return errors.New("parent context was not propagated")
			}
			return nil
		},
		ResolveLinkedSecret: func(ctx context.Context, value string) (string, error) {
			resolverCalls.Add(1)
			if ctx.Value(contextKey{}) != "parent" || value != "vault:test" {
				return "", errors.New("resolver input or context changed")
			}
			return "resolved", nil
		},
		OnLine: func(line string) { parentLines = append(parentLines, line) },
	})
	if err != nil {
		t.Fatal(err)
	}
	var eventsMu sync.Mutex
	var events []coordinatorEvent
	coordinator.SetEmitter(func(name string, payload any) {
		eventsMu.Lock()
		events = append(events, coordinatorEvent{name: name, payload: payload})
		eventsMu.Unlock()
	})
	ctx := context.WithValue(t.Context(), contextKey{}, "parent")
	id, err := coordinator.StartScenario(ctx, Scenario{}, FlowInput{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := coordinator.Wait(ctx, id); err != nil {
		t.Fatal(err)
	}
	if authorizeCalls.Load() != 1 || resolverCalls.Load() != 1 {
		t.Fatalf("authorization/resolver calls = %d/%d, want 1/1", authorizeCalls.Load(), resolverCalls.Load())
	}
	if runner.options.Executable != "configured-k6" || !runner.options.IncludeReport {
		t.Fatalf("runner options were not preserved: %+v", runner.options)
	}
	if len(parentLines) != 1 {
		t.Fatalf("parent OnLine calls = %d, want 1", len(parentLines))
	}
	waitForCoordinatorEvents(t, &eventsMu, &events, func() int {
		count := 0
		for _, event := range events {
			if event.name == EventProgress {
				progress, ok := event.payload.(Progress)
				if ok && progress.RunID == id && progress.VUs == 2 && progress.Iterations == 2 {
					count++
				}
			}
		}
		return count
	}, 1)
}

func TestK6CoordinatorConcurrentStopWaitClose(t *testing.T) {
	coordinator := NewK6Coordinator(nil)
	var runner *fakeK6Runner
	coordinator.factory = func(options K6RunnerOptions) k6Runner {
		runner = newFakeK6Runner("concurrent", options)
		runner.block = true
		return runner
	}
	id, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{})
	if err != nil {
		t.Fatal(err)
	}
	<-runner.started

	var workers sync.WaitGroup
	errorsCh := make(chan error, 16)
	for range 4 {
		workers.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err := coordinator.Wait(ctx, id)
			errorsCh <- err
		})
		workers.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			errorsCh <- coordinator.Close(ctx, id)
		})
	}
	for range 8 {
		workers.Go(func() {
			errorsCh <- coordinator.Stop(id)
		})
	}
	done := make(chan struct{})
	go func() {
		workers.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("concurrent coordinator lifecycle calls did not finish")
	}
	close(errorsCh)
	for err := range errorsCh {
		if err != nil {
			t.Errorf("lifecycle error: %v", err)
		}
	}
	if coordinator.Running() != "" {
		t.Fatal("completed run is still marked running")
	}
}

func TestK6CoordinatorStartFailureAndShutdown(t *testing.T) {
	coordinator := NewK6Coordinator(nil)
	var runners []*fakeK6Runner
	coordinator.factory = func(options K6RunnerOptions) k6Runner {
		runner := newFakeK6Runner(fmt.Sprintf("life-%d", len(runners)+1), options)
		runners = append(runners, runner)
		if len(runners) == 1 {
			runner.startErr = errors.New("authorization denied")
		} else {
			runner.block = true
		}
		return runner
	}
	id, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{})
	if err == nil || id == "" || !strings.Contains(err.Error(), "authorization denied") {
		t.Fatalf("start failure = %q, %v", id, err)
	}
	if _, waitErr := coordinator.Wait(t.Context(), id); waitErr == nil {
		t.Fatal("failed start did not retain its terminal error")
	}
	id, err = coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{})
	if err != nil {
		t.Fatal(err)
	}
	<-runners[1].started
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := coordinator.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := coordinator.StartScenario(t.Context(), Scenario{}, FlowInput{}); err == nil {
		t.Fatal("start after Shutdown succeeded")
	}
	if _, err := coordinator.Wait(ctx, id); err != nil {
		t.Fatalf("terminal result unavailable after Shutdown: %v", err)
	}
}

func TestK6CoordinatorShutdownWaitsForRunnerRegistration(t *testing.T) {
	coordinator := NewK6Coordinator(nil)
	factoryStarted := make(chan struct{})
	releaseFactory := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseFactory) }) }
	defer release()
	coordinator.factory = func(options K6RunnerOptions) k6Runner {
		close(factoryStarted)
		<-releaseFactory
		runner := newFakeK6Runner("registration", options)
		runner.block = true
		return runner
	}
	startResult := make(chan error, 1)
	go func() {
		_, err := coordinator.StartScenario(context.Background(), Scenario{}, FlowInput{})
		startResult <- err
	}()
	<-factoryStarted
	shutdownResult := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownResult <- coordinator.Shutdown(ctx)
	}()
	select {
	case err := <-shutdownResult:
		t.Fatalf("Shutdown returned before runner registration: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	release()
	if err := <-startResult; err != nil {
		t.Fatalf("Start during Shutdown: %v", err)
	}
	select {
	case err := <-shutdownResult:
		if err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Shutdown did not join the registered runner")
	}
}

func waitForCoordinatorEvents(t *testing.T, mu *sync.Mutex, events *[]coordinatorEvent, count func() int, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := count()
		mu.Unlock()
		if got >= want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("event count = %d, want at least %d; events = %+v", count(), want, *events)
}
