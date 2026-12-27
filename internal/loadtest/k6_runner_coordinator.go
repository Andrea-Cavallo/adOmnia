package loadtest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	k6CoordinatorCleanupTimeout = 15 * time.Second
	k6CoordinatorWaitLifetime   = time.Duration(MaxDurationS)*time.Second + 5*time.Minute
	maxK6CoordinatorRecords     = 20
)

// K6Output is one bounded, redacted line emitted by a k6 run.
type K6Output struct {
	RunID string `json:"runId"`
	Line  string `json:"line"`
}

// K6Finished is the detailed k6 companion to the native loadtest:finished event.
type K6Finished struct {
	RunID  string      `json:"runId"`
	Result K6RunResult `json:"result"`
	Error  string      `json:"error,omitempty"`
}

// EventK6Output carries redacted k6 console lines without changing the native progress contract.
const EventK6Output = "loadtest:k6-output"

// EventK6Finished carries the k6 details and the native result for one completed run.
const EventK6Finished = "loadtest:k6-finished"

type k6Runner interface {
	RunID() string
	StartScenario(context.Context, Scenario, FlowInput) error
	StartPlan(context.Context, Plan, FlowInput) error
	Stop() error
	Wait(context.Context) (K6RunResult, error)
	Close(context.Context) error
}

type k6RunnerFactory func(K6RunnerOptions) k6Runner

type k6RunRecord struct {
	id        string
	runner    k6Runner
	done      chan struct{}
	watchDone chan struct{}
	result    K6RunResult
	err       error
	closeErr  error
	finished  bool
}

type k6OutputRouter struct {
	mu     sync.RWMutex
	record *k6RunRecord
}

func (r *k6OutputRouter) set(record *k6RunRecord) {
	r.mu.Lock()
	r.record = record
	r.mu.Unlock()
}

func (r *k6OutputRouter) get() *k6RunRecord {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.record
}

// K6Coordinator owns k6 runners, their terminal events and k6 history writes.
// It permits one active run, retains recent terminal results for Wait, and never
// delegates history writing to a runner. Configure must be called before Start.
type K6Coordinator struct {
	startMu sync.Mutex
	mu      sync.Mutex
	options K6RunnerOptions
	history *History
	emit    func(event string, payload any)
	runs    map[string]*k6RunRecord
	order   []string
	active  int
	closed  bool
	factory k6RunnerFactory
}

// NewK6Coordinator returns a coordinator whose history owner is history.
// A nil history disables persistence without changing run behavior.
func NewK6Coordinator(history *History) *K6Coordinator {
	return &K6Coordinator{history: history, runs: map[string]*k6RunRecord{}}
}

// Configure sets the process, executable and linked-secret dependencies used by
// subsequent runs. The coordinator retains sole ownership of history writes.
func (c *K6Coordinator) Configure(options K6RunnerOptions) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("k6 coordinator is shut down")
	}
	if c.active != 0 {
		return ErrBusy
	}
	options.History = nil
	c.options = options
	return nil
}

// SetEmitter connects run output and terminal notifications to the host event bus.
// The callback must return promptly and must not call Wait from the output path.
func (c *K6Coordinator) SetEmitter(emit func(event string, payload any)) {
	c.mu.Lock()
	c.emit = emit
	c.mu.Unlock()
}

// StartScenario adapts and starts one native scenario with a new K6Runner.
// The allocated RunID is returned with a start error as well, so callers can
// Wait or Close the failed run without losing correlation.
func (c *K6Coordinator) StartScenario(ctx context.Context, scenario Scenario, input FlowInput) (string, error) {
	return c.start(ctx, func(runner k6Runner) error {
		return runner.StartScenario(ctx, scenario, input)
	})
}

// StartPlan adapts and starts one native Flow Stress plan with a new K6Runner.
func (c *K6Coordinator) StartPlan(ctx context.Context, plan Plan, input FlowInput) (string, error) {
	return c.start(ctx, func(runner k6Runner) error {
		return runner.StartPlan(ctx, plan, input)
	})
}

func (c *K6Coordinator) start(ctx context.Context, begin func(k6Runner) error) (string, error) {
	if ctx == nil {
		return "", errors.New("k6 run needs a context")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	c.startMu.Lock()
	if err := ctx.Err(); err != nil {
		c.startMu.Unlock()
		return "", err
	}
	startLocked := true
	defer func() {
		if startLocked {
			c.startMu.Unlock()
		}
	}()

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return "", errors.New("k6 coordinator is shut down")
	}
	if c.active != 0 {
		c.mu.Unlock()
		return "", ErrBusy
	}
	options := c.options
	factory := c.factory
	c.mu.Unlock()
	if factory == nil {
		factory = func(options K6RunnerOptions) k6Runner { return NewK6Runner(options) }
	}

	// The router is assigned before begin can start process output. It also
	// keeps test factories and other runners from racing the registration.
	router := &k6OutputRouter{}
	parentOnLine := options.OnLine
	options.OnLine = func(line string) {
		if parentOnLine != nil {
			parentOnLine(line)
		}
		if record := router.get(); record != nil {
			c.observeLine(record, line)
		}
	}
	options.History = nil
	runner := factory(options)
	if runner == nil {
		return "", errors.New("k6 runner factory returned nil")
	}
	id := strings.TrimSpace(runner.RunID())
	if id == "" {
		_ = c.closeRunner(ctx, runner) // No run was registered, so cleanup belongs to Start
		return "", errors.New("k6 runner has an empty run id")
	}
	record := &k6RunRecord{
		id: id, runner: runner, done: make(chan struct{}), watchDone: make(chan struct{}),
	}
	router.set(record)

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = c.closeRunner(ctx, runner) // Shutdown won the race with registration
		return "", errors.New("k6 coordinator is shut down")
	}
	if c.active != 0 {
		c.mu.Unlock()
		_ = c.closeRunner(ctx, runner) // Another owner registered while this runner was constructed
		return "", ErrBusy
	}
	if _, exists := c.runs[id]; exists {
		c.mu.Unlock()
		_ = c.closeRunner(ctx, runner) // Runner IDs are correlation keys and must be unique
		return "", fmt.Errorf("duplicate k6 run id %q", id)
	}
	if c.runs == nil {
		c.runs = map[string]*k6RunRecord{}
	}
	c.runs[id] = record
	c.order = append(c.order, id)
	c.active++
	c.mu.Unlock()
	c.startMu.Unlock()
	startLocked = false

	if err := begin(runner); err != nil {
		closeErr := c.closeRunner(ctx, runner)
		err = errors.Join(err, closeErr)
		c.failStart(record, err, closeErr)
		return id, err
	}
	go c.watch(ctx, record, runner)
	return id, nil
}

func (c *K6Coordinator) failStart(record *k6RunRecord, runErr, closeErr error) {
	c.mu.Lock()
	record.err = runErr
	record.closeErr = closeErr
	record.runner = nil
	record.finished = true
	c.active--
	c.pruneLocked()
	c.mu.Unlock()
	close(record.done)
	close(record.watchDone)
}

func (c *K6Coordinator) watch(ctx context.Context, record *k6RunRecord, runner k6Runner) {
	defer close(record.watchDone)
	waitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), k6CoordinatorWaitLifetime)
	result, waitErr := runner.Wait(waitCtx)
	cancel()
	closeErr := c.closeRunner(ctx, runner)
	c.complete(record, result, waitErr, closeErr)
}

func (c *K6Coordinator) closeRunner(ctx context.Context, runner k6Runner) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), k6CoordinatorCleanupTimeout)
	defer cancel()
	return runner.Close(cleanupCtx)
}

// Stop requests termination of one run. Unknown and already finished IDs are no-ops.
func (c *K6Coordinator) Stop(runID string) error {
	c.mu.Lock()
	record := c.runs[runID]
	var runner k6Runner
	if record != nil {
		runner = record.runner
	}
	c.mu.Unlock()
	if runner == nil {
		return nil
	}
	return runner.Stop()
}

// Wait waits for terminal cleanup and the single history write. Its context
// bounds only the wait, not the process lifetime.
func (c *K6Coordinator) Wait(ctx context.Context, runID string) (K6RunResult, error) {
	if ctx == nil {
		return K6RunResult{}, errors.New("k6 wait needs a context")
	}
	c.mu.Lock()
	record := c.runs[runID]
	c.mu.Unlock()
	if record == nil {
		return K6RunResult{}, fmt.Errorf("unknown k6 run %q", runID)
	}
	select {
	case <-record.done:
	default:
	}
	select {
	case <-record.done:
	case <-ctx.Done():
		return K6RunResult{}, ctx.Err()
	}
	c.mu.Lock()
	result, err := record.result, record.err
	c.mu.Unlock()
	return result, err
}

// Close stops and cleans one run. It is safe to call concurrently with Stop,
// Wait, the completion watcher and other Close calls.
func (c *K6Coordinator) Close(ctx context.Context, runID string) error {
	if ctx == nil {
		return errors.New("k6 close needs a context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	record := c.runs[runID]
	if record == nil {
		c.mu.Unlock()
		return fmt.Errorf("unknown k6 run %q", runID)
	}
	runner, previous := record.runner, record.closeErr
	c.mu.Unlock()
	if runner == nil {
		return previous
	}
	err := runner.Close(ctx)
	c.mu.Lock()
	record.closeErr = errors.Join(previous, err)
	c.mu.Unlock()
	return errors.Join(previous, err)
}

// Running returns the active RunID, or an empty string when no k6 run is active.
func (c *K6Coordinator) Running() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range c.order {
		if record := c.runs[id]; record != nil && !record.finished {
			return id
		}
	}
	return ""
}

// Shutdown prevents new runs, stops every owned runner and waits for all
// completion watchers. Cleanup has its own bounded context so cancellation of
// the caller does not leave child processes or temporary files behind.
func (c *K6Coordinator) Shutdown(ctx context.Context) error {
	if ctx == nil {
		return errors.New("k6 shutdown needs a context")
	}
	c.startMu.Lock()
	defer c.startMu.Unlock()
	c.mu.Lock()
	c.closed = true
	records := make([]*k6RunRecord, 0, len(c.runs))
	for _, record := range c.runs {
		records = append(records, record)
	}
	c.mu.Unlock()

	var errs []error
	for _, record := range records {
		if err := c.stopRecord(record); err != nil {
			errs = append(errs, err)
		}
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), k6CoordinatorCleanupTimeout)
	defer cancel()
	for _, record := range records {
		if err := c.closeRecord(cleanupCtx, record); err != nil {
			errs = append(errs, err)
		}
	}
	for _, record := range records {
		select {
		case <-record.watchDone:
			continue
		default:
		}
		select {
		case <-record.watchDone:
		case <-ctx.Done():
			errs = append(errs, ctx.Err())
		case <-cleanupCtx.Done():
			errs = append(errs, cleanupCtx.Err())
		}
	}
	return errors.Join(errs...)
}

func (c *K6Coordinator) stopRecord(record *k6RunRecord) error {
	c.mu.Lock()
	runner := record.runner
	c.mu.Unlock()
	if runner == nil {
		return nil
	}
	return runner.Stop()
}

func (c *K6Coordinator) closeRecord(ctx context.Context, record *k6RunRecord) error {
	c.mu.Lock()
	runner, previous := record.runner, record.closeErr
	c.mu.Unlock()
	if runner == nil {
		return previous
	}
	err := runner.Close(ctx)
	c.mu.Lock()
	record.closeErr = errors.Join(previous, err)
	c.mu.Unlock()
	return err
}

func (c *K6Coordinator) pruneLocked() {
	finished := 0
	for _, id := range c.order {
		if record := c.runs[id]; record != nil && record.finished {
			finished++
		}
	}
	for index := 0; index < len(c.order) && finished > maxK6CoordinatorRecords; index++ {
		id := c.order[index]
		record := c.runs[id]
		if record == nil || !record.finished {
			continue
		}
		delete(c.runs, id)
		c.order = append(c.order[:index], c.order[index+1:]...)
		index--
		finished--
	}
}
