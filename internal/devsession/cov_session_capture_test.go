package devsession

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func covSessionPausedCaptureManager(hooks Hooks) (*Manager, RequestRun, string) {
	manager, _ := covSessionManager(hooks)
	id := sessionKey("debug", "d")
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	session := &Session{
		ID: id, GoSessionID: "go", Kind: "debug", ResourceID: "d",
		State: StatePaused, Pause: &Pause{ThreadID: 1}, StartedAt: now,
	}
	run := &RequestRun{
		ID: "run-capture", SessionID: id, SessionIDs: []string{id},
		State: RunPaused, StartedAt: now, Hits: []Hit{},
	}
	manager.mu.Lock()
	manager.addSessionLocked(session)
	manager.runs[run.ID] = run
	manager.runOrder = append(manager.runOrder, run.ID)
	manager.debugGen[id] = 1
	manager.mu.Unlock()
	return manager, *run, id
}

func TestCovSessionNilEventSinkIsNoop(t *testing.T) {
	manager := NewManager(Hooks{}, nil)
	manager.detect = detectConfig{interval: time.Millisecond, timeout: -time.Second}
	manager.RunStarted("go", "r", "run", "go run .", 0)
	manager.RunFinished("r", "")
	if got := len(manager.Snapshot().Sessions); got != 1 {
		t.Fatalf("sessions with nil event sink = %d", got)
	}
}

func TestCovSessionPauseRejectsStaleGeneration(t *testing.T) {
	manager, events := covSessionManager(Hooks{Stack: func(string, int) ([]Frame, error) {
		return []Frame{{Function: "main.handler", File: "main.go", Line: 10}}, nil
	}})
	manager.DebugState("go", "d", "running", "api", "", 0, "")
	id := sessionKey("debug", "d")
	manager.mu.Lock()
	generation := manager.debugGen[id]
	manager.mu.Unlock()

	// Invoke the worker synchronously with an old generation so the stale
	// result guard is deterministic and needs no debugger process.
	manager.pause(id, "d", 3, "breakpoint", generation-1)
	session := manager.Snapshot().Sessions[0]
	if session.State != StateRunning || session.Pause != nil {
		t.Fatalf("stale pause changed session: %+v", session)
	}
	if got := covSessionEventCount(events, "debug.paused"); got != 0 {
		t.Fatalf("stale pause emitted %d events", got)
	}
}

func TestCovSessionCaptureTruncatesGoroutineList(t *testing.T) {
	threads := make([]Thread, MaxCapturedGoroutines+1)
	for i := range threads {
		threads[i] = Thread{ID: i + 1, Name: "worker"}
	}
	manager, run, id := covSessionPausedCaptureManager(Hooks{
		Threads: func(string) ([]Thread, error) { return threads, nil },
		Stack: func(string, int) ([]Frame, error) {
			return []Frame{{Function: "main.worker", File: "main.go"}}, nil
		},
	})
	got, err := manager.CaptureGoroutines(run.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	capture := got.GoroutineCaptures[0]
	if capture.Total != len(threads) || !capture.Truncated || len(capture.Goroutines) != MaxCapturedGoroutines {
		t.Fatalf("truncated capture = %+v", capture)
	}
}

func TestCovSessionCaptureRejectsResumeDuringStack(t *testing.T) {
	tests := []struct {
		name        string
		threadCount int
		want        string
	}{
		{name: "during iteration", threadCount: 2, want: "the service resumed while capturing goroutines"},
		{name: "before commit", threadCount: 1, want: "goroutine capture is stale"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			started := make(chan struct{})
			release := make(chan struct{})
			var startedOnce sync.Once
			var releaseOnce sync.Once
			releaseCapture := func() { releaseOnce.Do(func() { close(release) }) }
			defer releaseCapture()
			threads := make([]Thread, test.threadCount)
			for i := range threads {
				threads[i] = Thread{ID: i + 1}
			}
			manager, run, id := covSessionPausedCaptureManager(Hooks{
				Threads: func(string) ([]Thread, error) { return threads, nil },
				Stack: func(string, int) ([]Frame, error) {
					startedOnce.Do(func() { close(started) })
					<-release
					return []Frame{{Function: "main.worker", File: "main.go"}}, nil
				},
			})
			result := make(chan error, 1)
			go func() {
				_, err := manager.CaptureGoroutines(run.ID, id)
				result <- err
			}()
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("capture did not reach the fake stack hook")
			}
			manager.DebugState("go", "d", "running", "", "", 0, "")
			releaseCapture()
			select {
			case err := <-result:
				if err == nil || !strings.Contains(err.Error(), test.want) {
					t.Fatalf("capture error = %v, want text %q", err, test.want)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("capture did not finish after resume")
			}
		})
	}
}
