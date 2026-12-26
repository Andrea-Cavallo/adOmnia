package client

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const debugMain = `package main

import ("fmt"; "time")

func double(n int) int {
	result := n * 2
	return result
}

func main() {
	for i := 1; ; i++ {
		total := double(i)
		fmt.Println("total", total)
		time.Sleep(20 * time.Millisecond)
	}
}
`

func debugIn(state string) func(map[string]any) bool {
	return func(p map[string]any) bool { return p["state"] == state }
}

// Delve on the server (P4.1): no Go and no dlv on the desktop PATH. Downloads Go and Delve on target b.
func TestFixtureDBGDelveOnTheServer(t *testing.T) {
	m, id, s, r := lspFixture(t, "p41")
	dockerExec(t, targetB, "cat > ~/p41/main.go <<'EOF'\n"+debugMain+"EOF\nrm ~/p41/greet.go")
	request := map[string]any{"sessionId": s.session, "mode": "debug", "workingDirectory": "", "target": "."}
	s.fails("trust this remote folder", "StartDebug", request)
	installDelve(t, s, r)

	// Breakpoints before the start: line 7 can stop, line 400 is not there.
	s.invoke("SetBreakpoints", s.session, "main.go", []any{map[string]any{"line": 7}, map[string]any{"line": 400}})
	started := s.invoke("StartDebug", request).(map[string]any)
	debugID := started["id"].(string)
	if !strings.HasPrefix(debugID, s.session+"~") || started["sessionId"] != s.session {
		t.Fatalf("started = %v", started)
	}
	stopped := r.wait("debug.state", debugID, debugIn("stopped"))
	if stopped["stopReason"] != "breakpoint" {
		t.Fatalf("stopped = %v", stopped)
	}
	checkPausedProgram(t, s, debugID, stopped["threadId"])
	checkSteps(t, s, r, debugID, stopped["threadId"])
	if listening := dockerExec(t, targetB, "cat /proc/net/tcp /proc/net/tcp6 | awk '$4==\"0A\" {print $2}'"); !onlyLoopbackOrSSH(listening) {
		t.Fatalf("a debug port is public: %s", listening)
	}

	// Stop leaves nothing behind; the breakpoints survive a folder closed and opened again.
	s.invoke("StopDebug", debugID)
	r.wait("debug.state", debugID, debugIn("terminated"))
	s.alive(targetB, "0", "^[^ ]*/dlv dap", "^[^ ]*/__debug_bin")
	s.invoke("SetFunctionBreakpoints", s.session, map[string]any{"functions": []any{map[string]any{"name": "main.double"}}, "stopOnPanic": false})
	s.invoke("CloseSession", s.session)
	reopened, err := m.OpenFolder(t.Context(), id, "/home/dev/p41")
	if err != nil {
		t.Fatal(err)
	}
	s.session = reopened["id"].(string)
	if files := s.invoke("ListBreakpoints", s.session).([]any); len(files) != 1 {
		t.Fatalf("breakpoints after reopening = %v", files)
	}
	if view := s.invoke("ListFunctionBreakpoints", s.session).(map[string]any); len(view["functions"].([]any)) != 1 {
		t.Fatalf("function breakpoints after reopening = %v", view)
	}

	// The connection drops while paused: the desktop is told, and the program does not stay on the server.
	request["sessionId"] = s.session
	debugID = s.invoke("StartDebug", request).(map[string]any)["id"].(string)
	r.wait("debug.state", debugID, debugIn("stopped"))
	dockerExec(t, targetB, "pkill -f '[d]ev@notty'")
	if ended := r.wait("debug.state", debugID, debugIn("terminated")); ended["error"] != connectionLost {
		t.Fatalf("after the cut = %v", ended)
	}
	waitNoHelper(t, targetB)
	s.alive(targetB, "0", "^[^ ]*/dlv dap", "^[^ ]*/__debug_bin")
	s.fails("ended with its connection", "DebugThreads", debugID)
}

func checkPausedProgram(t *testing.T, s *shells, debugID string, thread any) {
	t.Helper()
	frames := s.invoke("DebugStackTrace", debugID, thread).([]any)
	top := frames[0].(map[string]any)
	if top["relativePath"] != "main.go" || top["path"] != "/home/dev/p41/main.go" || top["line"] != float64(7) {
		t.Fatalf("top frame = %v", top)
	}
	named := func(list []any, name string) map[string]any {
		index := slices.IndexFunc(list, func(item any) bool { return item.(map[string]any)["name"] == name })
		if index < 0 {
			t.Fatalf("no %s in %v", name, list)
		}
		return list[index].(map[string]any)
	}
	locals := named(s.invoke("DebugScopes", debugID, top["id"]).([]any), "Locals")
	if result := named(s.invoke("DebugVariables", debugID, locals["variablesReference"]).([]any), "result"); result["value"] != "2" {
		t.Fatalf("result = %v", result)
	}
	if watch := s.invoke("DebugEvaluate", debugID, "result + 40", top["id"], "watch").(map[string]any); watch["result"] != "42" {
		t.Fatalf("watch = %v", watch)
	}
	if all := s.invoke("DebugGoroutines", debugID).(map[string]any)["goroutines"].([]any); len(all) == 0 {
		t.Fatal("no goroutines")
	}
	sessions := s.invoke("ListDebugSessions", s.session).([]any)
	if len(sessions) != 1 || sessions[0].(map[string]any)["id"] != debugID {
		t.Fatalf("debug sessions = %v", sessions)
	}
}

// checkSteps walks out of double, over a line, into it again, then continues, pauses and shows the bad breakpoint.
func checkSteps(t *testing.T, s *shells, r *runEvents, debugID string, thread any) {
	t.Helper()
	line := func(action string) float64 {
		t.Helper()
		s.invoke("DebugStep", debugID, action, thread)
		if action != "pause" { // a repeated "stopped" of the last pause may still be in the queue
			r.wait("debug.state", debugID, debugIn("running"))
		}
		stopped := r.wait("debug.state", debugID, debugIn("stopped"))
		thread = stopped["threadId"]
		return s.invoke("DebugStackTrace", debugID, stopped["threadId"]).([]any)[0].(map[string]any)["line"].(float64)
	}
	if got := line("stepOut"); got != 12 {
		t.Fatalf("step out = %v", got)
	}
	if got := line("next"); got != 13 {
		t.Fatalf("step over = %v", got)
	}
	for got := line("next"); got != 12; got = line("next") { // around the loop
		if got != 10 && got != 11 && got != 14 {
			t.Fatalf("around the loop = %v", got)
		}
	}
	if got := line("stepIn"); got != 5 && got != 6 {
		t.Fatalf("step in = %v", got)
	}
	if got := line("continue"); got != 7 {
		t.Fatalf("continue = %v", got)
	}
	states := s.invoke("SetBreakpoints", s.session, "main.go", []any{map[string]any{"line": 400}}).([]any)
	if state := states[0].(map[string]any); state["verified"] != false || state["message"] == nil {
		t.Fatalf("unresolved breakpoint = %v", state)
	}
	s.invoke("DebugStep", debugID, "continue", thread)
	r.wait("debug.state", debugID, debugIn("running"))
	if line("pause") == 0 {
		t.Fatal("pause has no position")
	}
}

// onlyLoopbackOrSSH reads the local addresses of /proc/net/tcp: hexadecimal, port 0016 is sshd.
func onlyLoopbackOrSSH(addresses string) bool {
	for address := range strings.FieldsSeq(addresses) {
		host, port, _ := strings.Cut(address, ":")
		if port != "0016" && !strings.HasSuffix(host, "7F") && host != "00000000000000000000000001000000" {
			return false
		}
	}
	return true
}

// installDelve trusts the folder and installs Go, then Delve, on the server.
func installDelve(t *testing.T, s *shells, r *runEvents) {
	t.Helper()
	installGo(t, s, r)
	run := s.invoke("InstallDelve", s.session, true).(map[string]any)["id"].(string)
	for deadline := time.Now().Add(5 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		runs := s.invoke("ListRuns", s.session).([]any)
		index := slices.IndexFunc(runs, func(item any) bool { return item.(map[string]any)["id"] == run })
		if index >= 0 && runs[index].(map[string]any)["status"] != "running" {
			break
		}
	}
	if dlv := s.invoke("DetectDelve", s.session).(map[string]any); dlv["available"] != true || !strings.HasPrefix(dlv["binary"].(string), "/home/dev/.adomnia-server/tools/") {
		t.Fatalf("dlv = %v", dlv)
	}
}
