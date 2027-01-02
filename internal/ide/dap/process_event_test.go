package dap

import (
	"os/exec"
	"testing"
)

// The port of a debugged service is found by the process that owns its socket: the state must name it.
func TestStateCarriesTheDebuggedProcess(t *testing.T) {
	manager, started, _, states := pausedSession(t)
	if err := manager.Step(started.ID, "continue", 1); err != nil {
		t.Fatal(err)
	}
	if state := awaitState(t, states, DebugStopped); state.PID != fakeProgramPID {
		t.Fatalf("pid = %d, want %d", state.PID, fakeProgramPID)
	}
}

func TestProcessEventNamesOnlyTheProgramOfThisSession(t *testing.T) {
	local := &exec.Cmd{}
	child := &childSession{}
	cases := map[string]struct {
		command *exec.Cmd
		known   int
		child   *childSession
		body    string
		want    int
	}{
		"the program":                               {command: local, body: `{"systemProcessId": 7}`, want: 7},
		"a process the program started":             {command: local, known: 7, body: `{"systemProcessId": 8}`, want: 7},
		"the node process behind npm":               {command: local, known: 7, child: child, body: `{"systemProcessId": 8}`, want: 8},
		"an adapter that does not say":              {command: local, body: `{}`, want: 0},
		"a process of another computer":             {command: local, body: `{"systemProcessId": 7, "isLocalProcess": false}`, want: 0},
		"a debug server that may be somewhere else": {body: `{"systemProcessId": 7}`, want: 0},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			session := &debugger{command: test.command, info: DebugSessionInfo{State: DebugStarting, PID: test.known}}
			NewDebugManager().programStarted(session, []byte(test.body), test.child)
			if session.info.PID != test.want {
				t.Fatalf("pid = %d, want %d", session.info.PID, test.want)
			}
		})
	}
}

// debugpy names the process after the program started: the state is published again, except while it is
// paused, where it would look like a second stop.
func TestLateProcessEventIsPublishedOnlyWhileRunning(t *testing.T) {
	for state, want := range map[string]int{DebugStarting: 0, DebugRunning: 1, DebugStopped: 0} {
		manager := NewDebugManager()
		published := 0
		manager.SetEmitter(func(string, SessionID, string, any) { published++ })
		manager.programStarted(&debugger{command: &exec.Cmd{}, info: DebugSessionInfo{State: state}}, []byte(`{"systemProcessId": 7}`), nil)
		if published != want {
			t.Errorf("%s: published %d times, want %d", state, published, want)
		}
	}
}
