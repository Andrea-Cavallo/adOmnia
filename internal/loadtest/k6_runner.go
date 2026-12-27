package loadtest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
)

const (
	maxK6RunLifetime = time.Duration(MaxDurationS)*time.Second + 2*time.Minute
	k6CleanupTimeout = 15 * time.Second
)

// K6LinkedSecretResolver resolves one complete linked value in memory. The input can be a
// vault reference or text containing adOmnia secret markers; the output replaces that complete
// value. Implementations must honor ctx and must not persist or log the returned secret.
type K6LinkedSecretResolver func(ctx context.Context, linkedValue string) (string, error)

// K6RunnerOptions configures one native adOmnia load run through Grafana k6.
type K6RunnerOptions struct {
	// Executable is the verified k6 binary path. Empty discovers k6 on PATH.
	Executable string
	// AuthorizeProcess checks project trust before secret resolution or process discovery.
	// It is required and fails closed when nil.
	AuthorizeProcess func(context.Context) error
	// ResolveLinkedSecret resolves linked values only. It is required when a plan contains them.
	ResolveLinkedSecret K6LinkedSecretResolver
	// IncludeReport enables a loopback-only k6 dashboard and retains its HTML report.
	IncludeReport bool
	// OnLine receives serial, bounded and redacted k6 output. It must return promptly and must
	// not call Wait or Close on the same runner.
	OnLine func(string)
	// History saves each completed native result under the runner's RunID. Nil disables saving.
	History *History
}

// K6RunResult contains the native adOmnia report, the k6 execution details and the history
// entry when saving was enabled. Wait returns immutable data shared by concurrent callers.
type K6RunResult struct {
	Native  Result           `json:"native"`
	Details k6.LoadRunResult `json:"details"`
	Saved   *RunSummary      `json:"saved,omitempty"`
}

// K6Runner owns one k6 run, its cancellation, output waiter and temporary artifacts.
// A runner is single-use, including after a failed Start. Create a new runner for each run.
type K6Runner struct {
	options K6RunnerOptions
	id      string

	startMu  sync.Mutex
	mu       sync.Mutex
	started  bool
	closed   bool
	done     chan struct{}
	cancel   context.CancelFunc
	process  *k6.Process
	result   K6RunResult
	summary  []byte
	report   []byte
	startErr error
	runErr   error
	closeErr error
}

// NewK6Runner returns a single-use runner with a native load-test run ID.
func NewK6Runner(options K6RunnerOptions) *K6Runner {
	return &K6Runner{options: options, id: newRunID()}
}

// RunID returns the id used for native progress, history and caller correlation.
func (r *K6Runner) RunID() string { return r.id }

// StartScenario adapts and starts a native scenario. Input supplies flow variables, dataset
// rows and transport settings; pass a zero FlowInput for a self-contained scenario.
func (r *K6Runner) StartScenario(ctx context.Context, scenario Scenario, input FlowInput) error {
	return r.start(ctx, func() (Scenario, k6.Plan, error) {
		plan, err := PlanFromScenario(scenario, input)
		if err != nil {
			return Scenario{}, k6.Plan{}, fmt.Errorf("adapt k6 scenario: %w", err)
		}
		return scenario, plan, nil
	})
}

// StartPlan adapts and starts a native Flow Stress plan, not a storage-independent k6.Plan.
func (r *K6Runner) StartPlan(ctx context.Context, plan Plan, input FlowInput) error {
	return r.start(ctx, func() (Scenario, k6.Plan, error) {
		scenario, err := plan.Scenario(input)
		if err != nil {
			return Scenario{}, k6.Plan{}, fmt.Errorf("adapt stress plan: %w", err)
		}
		adapted, err := PlanFromScenario(scenario)
		if err != nil {
			return Scenario{}, k6.Plan{}, fmt.Errorf("adapt k6 flow plan: %w", err)
		}
		return scenario, adapted, nil
	})
}

func (r *K6Runner) start(ctx context.Context, adapt func() (Scenario, k6.Plan, error)) error {
	if ctx == nil {
		return errors.New("k6 run needs a context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.startMu.Lock()
	defer r.startMu.Unlock()
	r.mu.Lock()
	if r.started {
		r.mu.Unlock()
		return errors.New("k6 runner has already been started")
	}
	if r.closed {
		r.mu.Unlock()
		return errors.New("k6 runner is closed")
	}
	runCtx, cancel := context.WithTimeout(ctx, maxK6RunLifetime)
	r.started, r.done, r.cancel = true, make(chan struct{}), cancel
	r.mu.Unlock()

	prepared, err := r.prepare(runCtx, adapt)
	if err != nil {
		r.failStart(cancel, err)
		return err
	}
	prepared.startedAt = time.Now()
	process, err := k6.Start(runCtx, prepared.processOptions)
	if err != nil {
		r.failStart(cancel, err)
		return err
	}
	r.mu.Lock()
	r.process = process
	r.mu.Unlock()
	go r.execute(runCtx, cancel, process, prepared)
	return nil
}

func (r *K6Runner) failStart(cancel context.CancelFunc, err error) {
	cancel()
	r.mu.Lock()
	r.startErr = err
	r.cancel = nil
	done := r.done
	r.mu.Unlock()
	close(done)
}

// Stop requests termination of the k6 process tree. It is safe to call repeatedly and while
// Start is preparing. Stopping a runner that has not started or has finished is a no-op.
func (r *K6Runner) Stop() error {
	r.mu.Lock()
	if !r.started {
		r.mu.Unlock()
		return nil
	}
	done, cancel, process := r.done, r.cancel, r.process
	r.mu.Unlock()
	select {
	case <-done:
		return nil
	default:
	}
	if process != nil {
		err := process.Stop()
		if cancel != nil {
			cancel()
		}
		return err
	}
	if cancel != nil {
		cancel()
	}
	return nil
}

// Wait waits for process exit, artifact reads, history saving and cleanup. Its context bounds
// only the wait, not the run. The returned result is immutable and safe to share between callers.
func (r *K6Runner) Wait(ctx context.Context) (K6RunResult, error) {
	if ctx == nil {
		return K6RunResult{}, errors.New("k6 wait needs a context")
	}
	r.mu.Lock()
	started, done := r.started, r.done
	r.mu.Unlock()
	if !started {
		return K6RunResult{}, errors.New("k6 run has not been started")
	}
	select {
	case <-done:
	default:
		select {
		case <-done:
		case <-ctx.Done():
			return K6RunResult{}, ctx.Err()
		}
	}
	r.mu.Lock()
	result, startErr, runErr := r.result, r.startErr, r.runErr
	r.mu.Unlock()
	return result, errors.Join(startErr, runErr)
}

// Close marks the runner closed, stops an active process and waits for terminal cleanup.
// A canceled or expired context leaves the run owned by the runner so Close can be retried.
func (r *K6Runner) Close(ctx context.Context) error {
	if ctx == nil {
		return errors.New("k6 close needs a context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	r.closed = true
	started, done, cancel, process := r.started, r.done, r.cancel, r.process
	r.mu.Unlock()
	if !started {
		return nil
	}
	var stopErr error
	if process != nil {
		stopErr = process.Stop()
	}
	if cancel != nil {
		cancel()
	}
	select {
	case <-done:
	case <-ctx.Done():
		return errors.Join(stopErr, ctx.Err())
	}
	r.mu.Lock()
	closeErr := r.closeErr
	r.mu.Unlock()
	return errors.Join(stopErr, closeErr)
}

// SummaryJSON returns a copy of the valid k6 summary read before process cleanup.
func (r *K6Runner) SummaryJSON() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.summary)
}

// ReportHTML returns a copy of the k6 dashboard report read before process cleanup.
func (r *K6Runner) ReportHTML() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.report)
}
