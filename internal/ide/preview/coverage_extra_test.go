package preview

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

type covPreviewLauncher struct {
	mu          sync.Mutex
	onStart     func(run.CommandSpec) (run.Execution, error)
	onStop      func(run.RunID)
	waitStopped bool
	started     []string
	stopped     []run.RunID
}

func (launcher *covPreviewLauncher) Start(spec run.CommandSpec) (run.Execution, error) {
	launcher.mu.Lock()
	launcher.started = append(launcher.started, spec.DisplayCommand)
	onStart := launcher.onStart
	launcher.mu.Unlock()
	if onStart != nil {
		return onStart(spec)
	}
	return run.Execution{}, errors.New("no start handler")
}

func (launcher *covPreviewLauncher) Stop(id run.RunID) error {
	launcher.mu.Lock()
	launcher.stopped = append(launcher.stopped, id)
	onStop := launcher.onStop
	launcher.mu.Unlock()
	if onStop != nil {
		onStop(id)
	}
	return nil
}

func (launcher *covPreviewLauncher) WaitStopped(run.RunID, time.Duration) bool {
	launcher.mu.Lock()
	defer launcher.mu.Unlock()
	return launcher.waitStopped
}

func covPreviewWait(t *testing.T, manager *Manager, session, id string, want State) Preview {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last Preview
	for time.Now().Before(deadline) {
		preview, ok := manager.Get(session, id)
		if ok {
			last = preview
			if preview.State == want {
				return preview
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("preview %s never reached %s, last: %+v", id, want, last)
	return last
}

func TestCovPreviewReportAndNotify(t *testing.T) {
	var changes []Preview
	manager := NewManager(nil, func(preview Preview) { changes = append(changes, preview) })
	if manager.onChange == nil {
		t.Fatal("onChange missing")
	}
	failed := manager.Report(Preview{ID: "a", SessionID: "s", Label: "missing runtime", FailureKind: FailureSpawn, Error: "no node"})
	if failed.State != StateFailed || failed.StartedAt.IsZero() || len(changes) != 1 {
		t.Fatalf("reported = %+v changes=%d", failed, len(changes))
	}
	// An active preview wins over a late failure report.
	server, err := StartStatic(StaticOptions{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	active := manager.Report(Preview{ID: "active", SessionID: "s", State: StateReady})
	_ = active
	// Store an active entry through StartStatic.
	if _, err := manager.StartStatic(StaticRequest{ID: "active", SessionID: "s", Options: StaticOptions{Root: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	replaced := manager.Report(Preview{ID: "active", SessionID: "s", Error: "late failure"})
	if replaced.State != StateReady {
		t.Fatalf("an active preview must not be replaced by a report: %+v", replaced)
	}
	// A failed entry can be replaced by a newer report.
	manager.Report(Preview{ID: "a", SessionID: "s", Error: "second"})
	if got, _ := manager.Get("s", "a"); got.Error != "second" {
		t.Fatalf("failed preview not replaced: %+v", got)
	}
	// Missing preview.
	if _, ok := manager.Get("s", "missing"); ok {
		t.Fatal("missing preview returned")
	}
	if len(manager.List("s")) < 2 {
		t.Fatalf("list = %+v", manager.List("s"))
	}
	manager.Forget("s")
	if _, ok := manager.Get("s", "a"); ok {
		t.Fatal("failed preview must be forgotten")
	}
	if _, ok := manager.Get("s", "active"); !ok {
		t.Fatal("active preview must survive Forget")
	}
	manager.StopSession("s")
	manager.Shutdown()
}

func TestCovPreviewStartDevServerLifecycleAndHooks(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>ok</html>"))
	}))
	defer web.Close()
	launcher := &covPreviewLauncher{waitStopped: true}
	var registeredPID, releasedPID int
	var registeredName string
	var exit func(run.Execution)
	var changesMu sync.Mutex
	states := []State{}
	manager := NewManager(launcher, func(preview Preview) {
		changesMu.Lock()
		states = append(states, preview.State)
		changesMu.Unlock()
	})
	manager.SetProcessHooks(func(pid int, name string) {
		registeredPID, registeredName = pid, name
	}, func(pid int) {
		releasedPID = pid
	})
	launcher.onStart = func(spec run.CommandSpec) (run.Execution, error) {
		exit = spec.OnExit
		if spec.OutputTap != nil {
			spec.OutputTap("stdout", []byte("  Local: "+web.URL+"\n"))
		}
		return run.Execution{ID: "run-1", PID: 4242, Status: "running"}, nil
	}
	launcher.onStop = func(run.RunID) {
		if exit != nil {
			exit(run.Execution{ID: "run-1", PID: 4242, Status: "stopped"})
		}
	}
	spec := run.CommandSpec{Executable: filepath.Join("bin", "node"), DisplayCommand: "node server.js", WorkingDirectory: t.TempDir()}
	started, err := manager.StartDevServer(DevServerRequest{ID: "web", SessionID: "s", Label: "Web", Spec: spec, Timeout: 5 * time.Second})
	if err != nil || started.State != StateStarting || started.RunID != "run-1" {
		t.Fatalf("started = %+v, %v", started, err)
	}
	// Reuse of the active dev server.
	duplicate, err := manager.StartDevServer(DevServerRequest{ID: "web", SessionID: "s", Spec: spec})
	if err != nil || duplicate.RunID != "run-1" {
		t.Fatalf("duplicate = %+v, %v", duplicate, err)
	}
	ready := covPreviewWait(t, manager, "s", "web", StateReady)
	if !ready.Bridged || ready.DirectURL == ready.URL || ready.Port == 0 {
		t.Fatalf("ready preview = %+v", ready)
	}
	if registeredPID != 4242 || registeredName != "node" {
		t.Fatalf("child hooks = pid %d name %q", registeredPID, registeredName)
	}
	// List/Get snapshot of an active preview.
	if list := manager.List("s"); len(list) != 1 || list[0].ID != "web" {
		t.Fatalf("list = %+v", list)
	}
	if active, ok := manager.active("s", "web"); !ok || active.ID != "web" {
		t.Fatalf("active = %+v %v", active, ok)
	}
	if _, ok := manager.active("s", "missing"); ok {
		t.Fatal("missing preview reported active")
	}

	// NotifyChanges and ReloadSession must not panic without subscribers.
	manager.NotifyChanges("s", []string{filepath.Join(ready.Root, "index.html")})
	manager.ReloadSession("s")
	manager.NotifyChanges("other", []string{filepath.Join(ready.Root, "style.css")})

	if err := manager.Stop("s", "web"); err != nil {
		t.Fatal(err)
	}
	stopped := covPreviewWait(t, manager, "s", "web", StateStopped)
	if stopped.FailureKind != "" || stopped.Error != "" {
		t.Fatalf("stopped preview = %+v", stopped)
	}
	if releasedPID != 4242 {
		t.Fatalf("release hook pid = %d", releasedPID)
	}
	// Stopping a missing or already stopped preview is a no-op.
	if err := manager.Stop("s", "web"); err != nil {
		t.Fatal(err)
	}
	if err := manager.Stop("s", "missing"); err != nil {
		t.Fatal(err)
	}
	launcher.mu.Lock()
	stoppedCalls := append([]run.RunID(nil), launcher.stopped...)
	launcher.mu.Unlock()
	if len(stoppedCalls) != 1 || stoppedCalls[0] != "run-1" {
		t.Fatalf("launcher stops = %v", stoppedCalls)
	}
}

func TestCovPreviewStartErrorsAndReleaseFailure(t *testing.T) {
	launcher := &covPreviewLauncher{}
	manager := NewManager(launcher, nil)
	if _, err := manager.StartDevServer(DevServerRequest{ID: "web", SessionID: "s", Spec: run.CommandSpec{}}); err == nil {
		t.Fatal("a launcher with no handler must fail the start")
	}
	failed, ok := manager.Get("s", "web")
	if !ok || failed.State != StateFailed || failed.FailureKind != FailureSpawn {
		t.Fatalf("failed preview = %+v, %v", failed, ok)
	}
	// A later start can retry the same ID.
	launcher.onStart = func(spec run.CommandSpec) (run.Execution, error) {
		return run.Execution{ID: "run-2", PID: 7, Status: "running"}, nil
	}
	if _, err := manager.StartDevServer(DevServerRequest{ID: "web", SessionID: "s", Spec: run.CommandSpec{}, Timeout: 100 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	// No URL arrives: awaitReady times out and marks the preview failed with the timeout kind.
	timedOut := covPreviewWait(t, manager, "s", "web", StateFailed)
	if timedOut.FailureKind != FailureTimeout || timedOut.Error == "" {
		t.Fatalf("timed out preview = %+v", timedOut)
	}
	// Launcher nil: no process launcher configured.
	noLauncher := NewManager(nil, nil)
	if _, err := noLauncher.StartDevServer(DevServerRequest{ID: "x", SessionID: "s"}); err == nil || !strings.Contains(err.Error(), "no process launcher") {
		t.Fatalf("nil launcher err = %v", err)
	}

	// Stop with a launcher that never confirms the stop: the preview is failed with FailureExited.
	stuck := &covPreviewLauncher{onStart: func(run.CommandSpec) (run.Execution, error) {
		return run.Execution{ID: "run-stuck", PID: 9, Status: "running"}, nil
	}, waitStopped: false}
	stuckManager := NewManager(stuck, nil)
	if _, err := stuckManager.StartDevServer(DevServerRequest{ID: "stuck", SessionID: "s", Spec: run.CommandSpec{}, Timeout: 5 * time.Second}); err != nil {
		t.Fatal(err)
	}
	if err := stuckManager.Stop("s", "stuck"); err != nil {
		t.Fatal(err)
	}
	released := covPreviewWait(t, stuckManager, "s", "stuck", StateFailed)
	if released.FailureKind != FailureExited {
		t.Fatalf("stuck preview = %+v", released)
	}
}

func TestCovPreviewProcessExitedClassificationAndExitCode(t *testing.T) {
	manager := NewManager(nil, nil)
	newEntry := func(state State, output string) *entry {
		tail := &outputTail{}
		tail.Add([]byte(output))
		return &entry{tail: tail, done: make(chan struct{}), preview: Preview{ID: "p", SessionID: "s", State: state}}
	}

	starting := newEntry(StateStarting, "Error: listen EADDRINUSE: address already in use :::3000")
	manager.processExited(starting, run.Execution{Status: "exited"})
	if starting.preview.State != StateFailed || starting.preview.FailureKind != FailurePortInUse {
		t.Fatalf("port conflict = %+v", starting.preview)
	}

	readyEntry := newEntry(StateReady, "")
	manager.processExited(readyEntry, run.Execution{Status: "exited"})
	if readyEntry.preview.State != StateStopped || readyEntry.preview.FailureKind != FailureExited {
		t.Fatalf("ready exit = %+v", readyEntry.preview)
	}

	missingDeps := newEntry(StateStarting, "Cannot find module 'vite'")
	manager.processExited(missingDeps, run.Execution{Status: "exited"})
	if missingDeps.preview.State != StateFailed || missingDeps.preview.FailureKind != FailureMissingDeps {
		t.Fatalf("missing deps = %+v", missingDeps.preview)
	}

	alreadyFailed := newEntry(StateFailed, "")
	alreadyFailed.preview.Error = "kept"
	manager.processExited(alreadyFailed, run.Execution{Status: "exited"})
	if alreadyFailed.preview.State != StateFailed || alreadyFailed.preview.Error != "kept" {
		t.Fatalf("failed preview changed = %+v", alreadyFailed.preview)
	}

	stillStarting := newEntry(StateStarting, "")
	manager.processExited(stillStarting, run.Execution{Status: "exited", ExitCode: new(3)})
	if stillStarting.preview.State != StateFailed || !strings.Contains(stillStarting.preview.Error, "code 3") {
		t.Fatalf("unexpected exit = %+v", stillStarting.preview)
	}

	// Direct call to the low-level helpers.
	if exitCode(run.Execution{}) != -1 {
		t.Fatal("nil ExitCode must map to -1")
	}
	if exitCode(run.Execution{ExitCode: new(7)}) != 7 {
		t.Fatal("ExitCode pointer must be read")
	}
	manager.notify(Preview{ID: "no-emitter"})
}

//go:fix inline
func TestCovPreviewLiveEventsAndRelativePaths(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	css := filepath.Join(root, "assets", "app.css")
	html := filepath.Join(root, "index.html")
	outside := filepath.Join(filepath.Dir(root), "outside.css")
	ignored := filepath.Join(root, "node_modules", "pkg.css")
	hidden := filepath.Join(root, ".git", "config")

	if event, ok := liveEventFor(root, []string{css}); !ok || event.Type != "css" || len(event.Paths) != 1 || event.Paths[0] != "assets/app.css" {
		t.Fatalf("css event = %+v %v", event, ok)
	}
	if event, ok := liveEventFor(root, []string{css, html}); !ok || event.Type != "reload" || len(event.Paths) != 2 {
		t.Fatalf("reload event = %+v %v", event, ok)
	}
	if _, ok := liveEventFor(root, []string{outside}); ok {
		t.Fatal("outside change must be ignored")
	}
	if _, ok := liveEventFor(root, []string{ignored, hidden}); ok {
		t.Fatal("ignored or hidden directories must not trigger an event")
	}
	if _, ok := liveEventFor(root, []string{root}); ok {
		t.Fatal("root itself has no relative path")
	}
	if relative, ok := relativeWithin(root, html); !ok || relative != "index.html" {
		t.Fatalf("relativeWithin = %q %v", relative, ok)
	}
	if _, ok := relativeWithin(root, outside); ok {
		t.Fatal("outside path must fail relativeWithin")
	}

	// snapshotLocked includes live subscriber counts for static and proxy servers.
	manager := NewManager(nil, nil)
	preview, err := manager.StartStatic(StaticRequest{ID: "site", SessionID: "s", Options: StaticOptions{Root: root}})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Shutdown()
	if preview.State != StateReady || preview.Bridged != true {
		t.Fatalf("static preview = %+v", preview)
	}
	again, err := manager.StartStatic(StaticRequest{ID: "site", SessionID: "s", Options: StaticOptions{Root: root}})
	if err != nil || again.ID != "site" {
		t.Fatalf("reuse static = %+v %v", again, err)
	}
	manager.NotifyChanges("s", []string{css})
	manager.ReloadSession("s")
	// A proxy entry snapshot reports its subscribers too.
	state := manager.previews[key("s", "site")]
	manager.mu.Lock()
	state.proxy = &ProxyServer{hub: newHub(1234)}
	manager.mu.Unlock()
	if current, ok := manager.Get("s", "site"); !ok || current.Subscribers != 0 {
		t.Fatalf("proxy snapshot = %+v %v", current, ok)
	}
	manager.mu.Lock()
	state.proxy = nil
	manager.mu.Unlock()
}
