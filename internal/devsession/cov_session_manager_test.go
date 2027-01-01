package devsession

import (
	"testing"
	"time"
)

func TestCovSessionStartAndEndAreIdempotent(t *testing.T) {
	manager, events := covSessionManager(Hooks{})
	manager.RunStarted("go", "r", "run", "go run .", 0)
	manager.RunStarted("go", "r", "run", "go run .", 0)
	if got := len(manager.Snapshot().Sessions); got != 1 {
		t.Fatalf("duplicate start created %d sessions", got)
	}
	if got := covSessionEventCount(events, "service.started"); got != 1 {
		t.Fatalf("service.started events = %d, want 1", got)
	}

	manager.RunFinished("r", "")
	manager.RunFinished("r", "")
	manager.RunFinished("missing", "")
	if got := covSessionEventCount(events, "service.stopped"); got != 1 {
		t.Fatalf("service.stopped events = %d, want 1", got)
	}
}

func TestCovSessionEndingSessionFailsInflightRun(t *testing.T) {
	manager, events := covSessionManager(Hooks{})
	id := covSessionStartRun(t, manager, "r", 8080)
	run, err := manager.Begin(BeginRequest{SessionID: id, Method: "GET", URL: "http://localhost:8080/"})
	if err != nil {
		t.Fatal(err)
	}

	manager.RunFinished("r", "boom")
	session := manager.Snapshot().Sessions[0]
	if session.State != StateError || session.Error != "boom" || session.EndedAt == nil || session.Pause != nil {
		t.Fatalf("ended session = %+v", session)
	}
	done, err := manager.Run(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.State != RunError || done.Error != "the service stopped" || done.CompletedAt == nil {
		t.Fatalf("in-flight run = %+v", done)
	}
	if got := covSessionEventCount(events, "request.completed"); got != 1 {
		t.Fatalf("request.completed events = %d, want 1", got)
	}
}

func TestCovSessionSnapshotDeepCopiesPauseHitsAndCaptures(t *testing.T) {
	manager, _ := covSessionManager(Hooks{
		Stack: func(string, int) ([]Frame, error) {
			return []Frame{{Function: "main.handler", File: "main.go", Line: 10}}, nil
		},
		Threads: func(string) ([]Thread, error) {
			return []Thread{{ID: 7, Name: "main"}}, nil
		},
	})
	manager.DebugState("go", "d", "running", "api", "", 0, "")
	id := sessionKey("debug", "d")
	run, err := manager.Begin(BeginRequest{SessionID: id, Method: "GET", URL: "http://localhost:8080/"})
	if err != nil {
		t.Fatal(err)
	}
	manager.DebugState("go", "d", "stopped", "", "breakpoint", 7, "")
	waitFor(t, "pause and goroutine capture", func() bool {
		snapshot := manager.Snapshot()
		return len(snapshot.Sessions) == 1 && snapshot.Sessions[0].State == StatePaused &&
			len(snapshot.Runs) == 1 && len(snapshot.Runs[0].Hits) == 1 && len(snapshot.Runs[0].GoroutineCaptures) == 1
	})

	snapshot := manager.Snapshot()
	snapshot.Sessions[0].Pause.Stack[0].Line = 99
	snapshot.Runs[0].SessionIDs[0] = "mutated"
	snapshot.Runs[0].Hits[0].Stack[0].Line = 99
	snapshot.Runs[0].GoroutineCaptures[0].Goroutines[0].Stack[0].Line = 99

	fresh := manager.Snapshot()
	if fresh.Sessions[0].Pause.Stack[0].Line != 10 || fresh.Runs[0].Hits[0].Stack[0].Line != 10 {
		t.Fatalf("pause or hit stack aliases the snapshot: %+v", fresh)
	}
	if fresh.Runs[0].SessionIDs[0] != id {
		t.Fatalf("session members alias the snapshot: %+v", fresh.Runs[0].SessionIDs)
	}
	capture := fresh.Runs[0].GoroutineCaptures[0]
	if len(capture.Goroutines) != 1 || capture.Goroutines[0].Stack[0].Line != 10 {
		t.Fatalf("goroutine capture aliases the snapshot: %+v", capture)
	}
	if fresh.Runs[0].ID != run.ID {
		t.Fatalf("run identity changed: %+v", fresh.Runs[0])
	}
}

func TestCovSessionResumeWaitsForEveryPausedMember(t *testing.T) {
	manager, _ := covSessionManager(Hooks{Stack: func(string, int) ([]Frame, error) {
		return []Frame{{Function: "main.handler", RelativePath: "main.go", Line: 10}}, nil
	}})
	manager.DebugState("go-a", "a", "running", "a", "", 0, "")
	manager.DebugState("go-b", "b", "running", "b", "", 0, "")
	run, err := manager.Begin(BeginRequest{
		SessionID:  "debug:a",
		SessionIDs: []string{"debug:a", "debug:b"},
		Method:     "GET",
		URL:        "http://localhost:8080/",
	})
	if err != nil {
		t.Fatal(err)
	}
	manager.DebugState("go-a", "a", "stopped", "", "breakpoint", 1, "")
	waitFor(t, "first pause", func() bool {
		got, _ := manager.Run(run.ID)
		return len(got.Hits) == 1
	})
	manager.DebugState("go-b", "b", "stopped", "", "breakpoint", 2, "")
	waitFor(t, "second pause", func() bool {
		got, _ := manager.Run(run.ID)
		return len(got.Hits) == 2
	})

	manager.DebugState("go-a", "a", "running", "", "", 0, "")
	if got, _ := manager.Run(run.ID); got.State != RunPaused {
		t.Fatalf("run resumed while another member was paused: %+v", got)
	}
	manager.DebugState("go-b", "b", "running", "", "", 0, "")
	if got, _ := manager.Run(run.ID); got.State != RunSent {
		t.Fatalf("run did not resume after the last member: %+v", got)
	}
}

func TestCovSessionStoppedDebugStateCreatesSession(t *testing.T) {
	manager, _ := covSessionManager(Hooks{Stack: func(string, int) ([]Frame, error) {
		return []Frame{{Function: "main.handler", File: "main.go", Line: 12}}, nil
	}})
	manager.DebugState("go", "d", "stopped", "api", "breakpoint", 4, "")
	waitFor(t, "paused session", func() bool {
		sessions := manager.Snapshot().Sessions
		return len(sessions) == 1 && sessions[0].State == StatePaused
	})
	session := manager.Snapshot().Sessions[0]
	if session.ID != "debug:d" || session.Pause == nil || session.Pause.ThreadID != 4 || session.Pause.Reason != "breakpoint" {
		t.Fatalf("session created by stopped state = %+v", session)
	}
}

func TestCovSessionResumeAfterTerminationIsIgnored(t *testing.T) {
	manager, _ := covSessionManager(Hooks{})
	manager.DebugState("go", "d", "running", "api", "", 0, "")
	manager.DebugState("go", "d", "terminated", "", "", 0, "done")
	manager.DebugState("go", "d", "running", "", "", 0, "")
	session := manager.Snapshot().Sessions[0]
	if session.EndedAt == nil || session.State != StateError || session.Error != "done" {
		t.Fatalf("terminated session was resurrected: %+v", session)
	}
}

func TestCovSessionSetPortUsesRemoteTunnel(t *testing.T) {
	local := 18080
	manager, _ := covSessionManager(Hooks{Tunnel: func(goSessionID string, _ int) (int, bool) {
		return local, goSessionID == "ssh"
	}})
	manager.RunStartedIn("ssh", "r", "run", "go run .", "", 0)
	id := sessionKey("run", "r")
	if err := manager.SetPort(id, 9090); err != nil {
		t.Fatal(err)
	}
	session := manager.Snapshot().Sessions[0]
	if session.Port != local || session.ServerPort != 9090 || session.PortSource != "manual" {
		t.Fatalf("remote manual port = %+v", session)
	}
	if got := manager.MatchURL("http://localhost:18080/"); got != id {
		t.Fatalf("local tunnel URL matched %q, want %q", got, id)
	}
	if got := manager.MatchURL("http://localhost:9090/"); got != "" {
		t.Fatalf("server port unexpectedly matched %q", got)
	}
}

func TestCovSessionSnapshotRunsAreNewestFirstForMatching(t *testing.T) {
	manager, _ := covSessionManager(Hooks{})
	first := covSessionStartRun(t, manager, "first", 8080)
	second := covSessionStartRun(t, manager, "second", 8080)
	manager.mu.Lock()
	manager.sessions[first].StartedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	manager.sessions[second].StartedAt = time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	manager.mu.Unlock()
	if got := manager.MatchURL("http://localhost:8080/"); got != second {
		t.Fatalf("MatchURL = %q, want newest session %q", got, second)
	}
}
