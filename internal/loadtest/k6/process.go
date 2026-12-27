package k6

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const (
	runWaitDelay = 2 * time.Second
	stopGrace    = 10 * time.Second
)

// ProcessOptions configures one k6 process. The caller must authorize process execution,
// validate the plan and resolve linked secrets before calling Start.
type ProcessOptions struct {
	Executable  string
	Export      ExportResult
	Environment []string
	// Secrets contains values that must never reach OnLine or returned error text.
	Secrets []string
	// OnLine is called serially before Wait returns, after the progress snapshot is updated.
	// It must return promptly and must not call Wait or Close.
	OnLine func(string)
}

// Process owns one k6 process, its cancellation, output goroutines and temporary directory.
// Read artifacts from Directory after Wait and before Close.
type Process struct {
	command       *exec.Cmd
	cancel        context.CancelFunc
	done          chan struct{}
	directory     string
	secrets       []string
	exitCode      int
	err           error
	stopping      atomic.Bool
	exited        atomic.Bool
	stopOnce      sync.Once
	stopMu        sync.Mutex
	stopErr       error
	stopGraceDone chan struct{}
	closeMu       sync.Mutex
	closed        bool
	stateMu       sync.RWMutex
	progress      LoadRunProgress
	hasProgress   bool
	dashboardURL  string
}

// Start writes the export into a private temporary directory and starts k6 through
// adOmnia's hidden, process-tree-aware command wrappers.
func Start(ctx context.Context, options ProcessOptions) (*Process, error) {
	process, err := startProcess(ctx, options)
	if err != nil {
		return nil, redactRunError(err, options.Secrets)
	}
	return process, nil
}

func startProcess(ctx context.Context, options ProcessOptions) (*Process, error) {
	if ctx == nil {
		return nil, errors.New("k6 run needs a context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := resolveBinaryPath(options.Executable)
	if err != nil {
		return nil, err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve k6 path: %w", err)
	}
	files, err := validatedExportFiles(options.Export)
	if err != nil {
		return nil, err
	}
	environment, err := validateProcessEnvironment(options.Environment)
	if err != nil {
		return nil, err
	}
	if err := validateProcessSecrets(options.Secrets); err != nil {
		return nil, err
	}
	directory, err := createRunDirectory(files)
	if err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithCancel(ctx)
	run := &Process{
		cancel: cancel, done: make(chan struct{}), directory: directory,
		secrets: slices.Clone(options.Secrets), exitCode: -1,
	}
	command := procutil.CommandContext(runCtx, path, "run", "--no-color", "--summary-export", "summary.json", options.Export.FileName)
	command.Dir = directory
	command.Env = append(os.Environ(), environment...)
	command.Env = append(command.Env, "K6_NO_USAGE_REPORT=true")
	if hasEnvironmentEntry(command.Env, "K6_WEB_DASHBOARD_EXPORT") {
		command.Env = append(command.Env, "K6_WEB_DASHBOARD_EXPORT="+reportFileName)
	}
	command.WaitDelay = runWaitDelay
	procutil.ConfigureChild(command)
	output := newRunOutput(func(line string) {
		run.observe(line)
		if options.OnLine != nil {
			options.OnLine(line)
		}
	}, run.secrets)
	command.Stdout = output
	command.Stderr = output
	run.command = command
	command.Cancel = func() error { return run.stop() }
	if err := command.Start(); err != nil {
		cancel()
		_ = os.RemoveAll(directory) // Start failed, so no caller owns this directory yet
		return nil, fmt.Errorf("start k6: %w", err)
	}
	go run.wait(output)
	return run, nil
}

func (r *Process) wait(output *runOutput) {
	err := r.command.Wait()
	r.exited.Store(true)
	output.flush()
	r.exitCode = processExitCode(r.command, err)
	r.err = runWaitError(r.command, err, r.secrets)
	if artifactErr := secureRunArtifacts(r.directory); artifactErr != nil {
		r.err = errors.Join(r.err, redactRunError(artifactErr, r.secrets))
	}
	r.cancel()
	close(r.done)
}

func processExitCode(command *exec.Cmd, err error) int {
	if command.ProcessState != nil {
		return command.ProcessState.ExitCode()
	}
	if err == nil {
		return 0
	}
	return -1
}

func runWaitError(command *exec.Cmd, err error, secrets []string) error {
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil
	}
	if command.ProcessState == nil {
		return redactRunError(fmt.Errorf("wait for k6: %w", err), secrets)
	}
	return redactRunError(fmt.Errorf("wait for k6 output: %w", err), secrets)
}

// Directory returns the private run directory. Its artifacts remain available after Wait
// until Close removes the directory.
func (r *Process) Directory() string {
	return r.directory
}

// Progress returns the latest snapshot produced by the existing k6 progress parser.
func (r *Process) Progress() (LoadRunProgress, bool) {
	r.stateMu.RLock()
	defer r.stateMu.RUnlock()
	return r.progress, r.hasProgress
}

// DashboardURL returns the latest dashboard address produced by the existing URL parser.
func (r *Process) DashboardURL() string {
	r.stateMu.RLock()
	defer r.stateMu.RUnlock()
	return r.dashboardURL
}

func (r *Process) observe(line string) {
	progress, hasProgress := ParseProgress(line)
	dashboardURL := ParseDashboardURL(line)
	if !hasProgress && dashboardURL == "" {
		return
	}
	r.stateMu.Lock()
	if hasProgress {
		r.progress = progress
		r.hasProgress = true
	}
	if dashboardURL != "" {
		r.dashboardURL = dashboardURL
	}
	r.stateMu.Unlock()
}

// Stop requests termination of the whole process tree. It is safe to call repeatedly.
func (r *Process) Stop() error {
	return r.stop()
}

func (r *Process) stop() error {
	if r.exited.Load() {
		return r.stopError()
	}
	r.stopOnce.Do(func() {
		r.stopping.Store(true)
		graceful, err := requestProcessStop(r.command)
		r.stopMu.Lock()
		r.stopErr = err
		r.stopMu.Unlock()
		if graceful && !r.exited.Load() {
			r.startGraceStop()
		}
	})
	return r.stopError()
}

func (r *Process) stopError() error {
	r.stopMu.Lock()
	err := r.stopErr
	r.stopMu.Unlock()
	return redactRunError(err, r.secrets)
}

func (r *Process) startGraceStop() {
	done := make(chan struct{})
	r.stopMu.Lock()
	r.stopGraceDone = done
	r.stopMu.Unlock()
	// Close joins done before removing artifacts, bounding the grace goroutine's lifetime.
	go func() {
		defer close(done)
		timer := time.NewTimer(stopGrace)
		defer timer.Stop()
		select {
		case <-r.done:
			return
		case <-timer.C:
		}
		if r.exited.Load() {
			return
		}
		err := terminateProcessTree(r.command)
		r.stopMu.Lock()
		r.stopErr = errors.Join(r.stopErr, err)
		r.stopMu.Unlock()
		r.cancel()
	}()
}

func (r *Process) waitGraceStop(ctx context.Context) error {
	r.stopMu.Lock()
	done := r.stopGraceDone
	r.stopMu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// IsStopping reports whether cancellation or Stop was requested before process exit.
func (r *Process) IsStopping() bool {
	return r.stopping.Load()
}

// Wait waits for process exit and output draining, or for ctx cancellation. Cancelling
// the wait context does not stop the process; call Stop or Close to change its lifecycle.
func (r *Process) Wait(ctx context.Context) (int, error) {
	if ctx == nil {
		return -1, errors.New("k6 wait needs a context")
	}
	select {
	case <-r.done:
		return r.exitCode, r.err
	default:
	}
	select {
	case <-r.done:
		return r.exitCode, r.err
	case <-ctx.Done():
		return -1, ctx.Err()
	}
}

// Close stops the process if needed, waits for exit and removes the private directory.
// A failed wait leaves the directory intact so Close can be retried with a fresh context.
func (r *Process) Close(ctx context.Context) error {
	if ctx == nil {
		return errors.New("k6 close needs a context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.closeMu.Lock()
	defer r.closeMu.Unlock()
	if r.closed {
		return nil
	}
	stopErr := r.Stop()
	_, waitErr := r.Wait(ctx)
	if waitErr != nil {
		return errors.Join(stopErr, waitErr)
	}
	if err := r.waitGraceStop(ctx); err != nil {
		return errors.Join(stopErr, err)
	}
	stopErr = r.Stop()
	if err := os.RemoveAll(r.directory); err != nil {
		return errors.Join(stopErr, redactRunError(fmt.Errorf("remove k6 run directory: %w", err), r.secrets))
	}
	if stopErr != nil {
		return stopErr
	}
	r.closed = true
	return nil
}
