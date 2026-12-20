package dap

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	inspectProject = SessionID("inspect-project")
	waitTimeout    = 10 * time.Second
)

// pausedSession starts the fake adapter, waits for it to run, then pauses it: the state a user is
// in when they inspect a program.
func pausedSession(t *testing.T) (*DebugManager, DebugSessionInfo, string, chan DebugSessionInfo) {
	t.Helper()
	root := t.TempDir()
	manager := NewDebugManager()
	t.Cleanup(manager.Shutdown)
	states := make(chan DebugSessionInfo, 50)
	manager.SetEmitter(func(kind string, _ SessionID, _ string, payload any) {
		if kind == "debug.state" {
			states <- payload.(DebugSessionInfo)
		}
	})
	spec := AdapterSpec{
		AdapterID: "fake-language", Executable: os.Args[0], Arguments: []string{"-test.run=^TestDAPAdapterProcess$"},
		Environment:      append(os.Environ(), "ADOMNIA_DAP_HELPER=stdio", "ADOMNIA_DAP_ROOT="+root),
		WorkingDirectory: root, Transport: Stdio, PanicFunction: "runtime.gopanic",
		Launch: func(string) (string, map[string]any) { return "launch", map[string]any{"program": "fake-program"} },
	}
	started, err := manager.Start(Launch{SessionID: inspectProject, Root: root, Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	awaitState(t, states, DebugRunning)
	if err := manager.Step(started.ID, "pause", 1); err != nil {
		t.Fatalf("pause: %v", err)
	}
	awaitState(t, states, DebugStopped)
	return manager, started, root, states
}

func awaitState(t *testing.T, states <-chan DebugSessionInfo, want string) DebugSessionInfo {
	t.Helper()
	deadline := time.After(waitTimeout)
	for {
		select {
		case state := <-states:
			if state.State == want {
				return state
			}
			if state.State == DebugTerminated {
				t.Fatalf("session terminated while waiting for %s: %+v", want, state)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for state %s", want)
		}
	}
}

func TestInspectPausedProgram(t *testing.T) {
	manager, started, _, _ := pausedSession(t)

	frames, err := manager.StackTrace(started.ID, 1)
	if err != nil || len(frames) != 1 {
		t.Fatalf("StackTrace = %+v, %v", frames, err)
	}
	if frames[0].RelativePath != "cmd/main.go" || frames[0].InstructionPointer != "0x10" {
		t.Fatalf("frame paths must be project-relative: %+v", frames[0])
	}
	if limited, err := manager.StackTraceLimit(started.ID, 1, 1); err != nil || len(limited) != 1 {
		t.Fatalf("StackTraceLimit = %+v, %v", limited, err)
	}

	scopes, err := manager.Scopes(started.ID, frames[0].ID)
	if err != nil || len(scopes) != 1 {
		t.Fatalf("Scopes = %+v, %v", scopes, err)
	}
	variables, err := manager.Variables(started.ID, 3)
	if err != nil || len(variables) != 1 || variables[0].Value != "42" {
		t.Fatalf("Variables = %+v, %v", variables, err)
	}

	instructions, err := manager.Disassemble(started.ID, "0x10", 1, 0)
	if err != nil || len(instructions) != 2 {
		t.Fatalf("Disassemble = %+v, %v", instructions, err)
	}
	if instructions[0].Current || !instructions[1].Current || instructions[0].RelativePath != "cmd/main.go" {
		t.Fatalf("the current instruction is the requested address: %+v", instructions)
	}
	if _, err := manager.Disassemble(started.ID, " ", 1, 1); err == nil {
		t.Fatal("a frame without instruction pointer must be explained")
	}

	if _, err := manager.Evaluate(started.ID, "  ", 0, "repl"); err == nil {
		t.Fatal("an empty expression must be rejected")
	}
	if value, err := manager.Evaluate(started.ID, "answer", 7, "unknown-context"); err != nil || value.Result != "42" {
		t.Fatalf("Evaluate = %+v, %v", value, err)
	}
	var threads struct {
		Threads []DebugThread `json:"threads"`
	}
	if err := manager.Call(started.ID, "threads", nil, &threads); err != nil || len(threads.Threads) != 1 {
		t.Fatalf("Call threads = %+v, %v", threads, err)
	}

	if project, err := manager.SessionOf(started.ID); err != nil || project != inspectProject {
		t.Fatalf("SessionOf = %q, %v", project, err)
	}
	if _, err := manager.BuildDirectory(started.ID); err != nil {
		t.Fatalf("BuildDirectory: %v", err)
	}
	if _, err := manager.SessionOf("missing"); err == nil {
		t.Fatal("an unknown debug session must be reported")
	}
	if err := manager.Step(started.ID, "jump", 1); err == nil {
		t.Fatal("an unsupported action must be rejected")
	}
}

func TestSteppingReturnsToStopped(t *testing.T) {
	manager, started, _, states := pausedSession(t)
	for _, action := range []string{"next", "stepIn", "stepOut", "continue"} {
		if err := manager.Step(started.ID, action, 1); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if state := awaitState(t, states, DebugStopped); state.StopReason != action {
			t.Fatalf("%s: stop reason = %q", action, state.StopReason)
		}
	}
}

func TestBreakpointsAreVerifiedByTheAdapter(t *testing.T) {
	manager, _, root, _ := pausedSession(t)
	file := filepath.Join(root, "cmd", "main.go")

	states := manager.SetBreakpoints(inspectProject, root, file, []Breakpoint{
		{Line: 12, Condition: "x > 1"},
		{Line: 99},
		{Line: 20, Disabled: true},
	})
	if len(states) != 3 || !states[0].Verified || states[1].Verified || states[2].Verified {
		t.Fatalf("verification = %+v", states)
	}

	view := manager.SetFunctionBreakpoints(inspectProject, FunctionBreakpointSettings{
		Functions:   []FunctionBreakpoint{{Name: "main.handler"}},
		StopOnPanic: true,
	})
	if len(view.Functions) != 1 || !view.Functions[0].Verified || view.PanicMessage != "" {
		t.Fatalf("function breakpoints = %+v", view)
	}
	if cleared := manager.SetBreakpoints(inspectProject, root, file, nil); len(cleared) != 0 {
		t.Fatalf("clearing a file must return no breakpoints, got %+v", cleared)
	}
}

func TestRunToCursor(t *testing.T) {
	manager, started, root, states := pausedSession(t)
	file := filepath.Join(root, "cmd", "main.go")

	if err := manager.RunToCursor(started.ID, file, 99, 1); err == nil || !strings.Contains(err.Error(), "line 99") {
		t.Fatalf("a line without code must be refused, got %v", err)
	}
	if err := manager.RunToCursor(started.ID, file, 0, 1); err == nil {
		t.Fatal("an invalid line must be refused")
	}
	if err := manager.RunToCursor(started.ID, file, 14, 1); err != nil {
		t.Fatalf("RunToCursor: %v", err)
	}
	awaitState(t, states, DebugStopped)

	manager.StopSession(inspectProject)
	awaitState(t, states, DebugTerminated)
	if err := manager.RunToCursor(started.ID, file, 14, 1); err == nil {
		t.Fatal("Run to Cursor on a finished session must fail")
	}
}

func TestBreakpointUnmarshalReadsLegacyLineNumbers(t *testing.T) {
	var breakpoints []Breakpoint
	if err := json.Unmarshal([]byte(`[12, {"line": 20, "condition": "ok"}]`), &breakpoints); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(breakpoints) != 2 || breakpoints[0].Line != 12 || breakpoints[1].Condition != "ok" {
		t.Fatalf("breakpoints = %+v", breakpoints)
	}
	var bad Breakpoint
	if err := json.Unmarshal([]byte(`"twelve"`), &bad); err == nil {
		t.Fatal("a string is not a breakpoint")
	}
}

func TestNormalizeBreakpoints(t *testing.T) {
	got, err := NormalizeBreakpoints([]Breakpoint{
		{Line: 0},
		{Line: 5, Condition: " a "},
		{Line: 3},
		{Line: 5, Condition: "last wins"},
	})
	if err != nil || len(got) != 2 || got[0].Line != 3 || got[1].Condition != "last wins" {
		t.Fatalf("NormalizeBreakpoints = %+v, %v", got, err)
	}
	if _, err := NormalizeBreakpoints([]Breakpoint{{Line: 1, Condition: strings.Repeat("x", maxBreakpointTextLength+1)}}); err == nil {
		t.Fatal("an oversized condition must be rejected")
	}
	if _, err := NormalizeBreakpoints([]Breakpoint{{Line: 1, HitCondition: "1\n2"}}); err == nil {
		t.Fatal("a multi-line hit count must be rejected")
	}
}

func TestNormalizeFunctionBreakpoints(t *testing.T) {
	got, err := NormalizeFunctionBreakpoints(FunctionBreakpointSettings{
		Functions:   []FunctionBreakpoint{{Name: " main.run "}, {Name: "main.run"}, {Name: ""}},
		StopOnPanic: true,
	})
	if err != nil || len(got.Functions) != 1 || got.Functions[0].Name != "main.run" || !got.StopOnPanic {
		t.Fatalf("NormalizeFunctionBreakpoints = %+v, %v", got, err)
	}
	invalid := []FunctionBreakpointSettings{
		{Functions: []FunctionBreakpoint{{Name: "a\nb"}}},
		{Functions: []FunctionBreakpoint{{Name: "f", HitCondition: "1\r2"}}},
	}
	tooMany := FunctionBreakpointSettings{}
	for index := range maxFunctionBreakpoints + 1 {
		tooMany.Functions = append(tooMany.Functions, FunctionBreakpoint{Name: "f" + strings.Repeat("x", index)})
	}
	invalid = append(invalid, tooMany)
	for _, settings := range invalid {
		if _, err := NormalizeFunctionBreakpoints(settings); err == nil {
			t.Fatalf("settings must be rejected: %d functions", len(settings.Functions))
		}
	}
}

func TestDAPRequestsSkipDisabledAndAddTemporaryStops(t *testing.T) {
	requested, indexes := DAPSourceBreakpoints([]Breakpoint{
		{Line: 4, HitCondition: ">= 2", LogMessage: "hit {x}"},
		{Line: 8, Disabled: true},
		{Line: 10, Condition: "y"},
	}, 10)
	// The conditional breakpoint on the run-to line leaves room for the unconditional stop.
	if len(requested) != 2 || indexes[0] != 0 || indexes[1] != -1 || requested[1]["line"] != 10 {
		t.Fatalf("requested = %+v, indexes = %v", requested, indexes)
	}

	functions, positions := DAPFunctionBreakpoints(FunctionBreakpointSettings{
		Functions:   []FunctionBreakpoint{{Name: "a", Condition: "c", HitCondition: "2"}, {Name: "b", Disabled: true}},
		StopOnPanic: true,
	}, "runtime.gopanic")
	if len(functions) != 2 || positions[1] != -1 || functions[1]["name"] != "runtime.gopanic" || functions[0]["condition"] != "c" {
		t.Fatalf("functions = %+v, positions = %v", functions, positions)
	}
}
