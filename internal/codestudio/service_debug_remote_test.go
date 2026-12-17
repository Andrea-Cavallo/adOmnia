package codestudio

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDelveServer is a headless "dlv --headless" stand-in: it speaks DAP over TCP, accepts the
// remote attach, stops on thread 1 and answers the inspection requests with fixed values.
type fakeDelveServer struct {
	listener net.Listener
	source   string
	mu       sync.Mutex
	commands []string
}

func startFakeDelveServer(t *testing.T, source string) *fakeDelveServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &fakeDelveServer{listener: listener, source: source}
	t.Cleanup(func() { _ = listener.Close() })
	go server.serve()
	return server
}

func (f *fakeDelveServer) address() string { return f.listener.Addr().String() }

func (f *fakeDelveServer) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.commands...)
}

func (f *fakeDelveServer) serve() {
	conn, err := f.listener.Accept()
	if err != nil {
		return
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)
	seq := 1000
	send := func(message map[string]any) {
		seq++
		message["seq"] = seq
		data, _ := json.Marshal(message)
		_, _ = fmt.Fprintf(conn, "Content-Length: %d\r\n\r\n%s", len(data), data)
	}
	for {
		frame, err := readDAPFrame(reader)
		if err != nil {
			return
		}
		var request struct {
			Seq       int            `json:"seq"`
			Command   string         `json:"command"`
			Arguments map[string]any `json:"arguments"`
		}
		if json.Unmarshal(frame, &request) != nil {
			return
		}
		f.mu.Lock()
		f.commands = append(f.commands, request.Command)
		f.mu.Unlock()
		success, message, body := f.answer(request.Command, request.Arguments)
		response := map[string]any{"type": "response", "request_seq": request.Seq, "success": success, "command": request.Command, "body": body}
		if message != "" {
			response["message"] = message
		}
		send(response)
		switch request.Command {
		case "attach":
			send(map[string]any{"type": "event", "event": "initialized"})
		case "configurationDone", "next", "continue":
			send(map[string]any{"type": "event", "event": "stopped", "body": map[string]any{"reason": "breakpoint", "threadId": 1, "allThreadsStopped": true}})
		case "disconnect":
			return
		}
	}
}

func (f *fakeDelveServer) answer(command string, arguments map[string]any) (bool, string, any) {
	switch command {
	case "initialize":
		return true, "", map[string]any{"supportsConfigurationDoneRequest": true, "supportsReadMemoryRequest": true, "supportsDisassembleRequest": true, "supportsFunctionBreakpoints": true}
	case "threads":
		return true, "", map[string]any{"threads": []map[string]any{{"id": 1, "name": "main.main"}}}
	case "setBreakpoints":
		// Come Delve: ogni breakpoint richiesto su una riga del sorgente è verificato.
		requested, _ := arguments["breakpoints"].([]any)
		breakpoints := make([]map[string]any, 0, len(requested))
		for _, item := range requested {
			line := 0
			if entry, ok := item.(map[string]any); ok {
				if value, ok := entry["line"].(float64); ok {
					line = int(value)
				}
			}
			breakpoints = append(breakpoints, map[string]any{"verified": true, "line": line})
		}
		return true, "", map[string]any{"breakpoints": breakpoints}
	case "stackTrace":
		return true, "", map[string]any{"totalFrames": 1, "stackFrames": []map[string]any{{"id": 7, "name": "main.main", "line": 3, "column": 1, "instructionPointerReference": "0x1000", "source": map[string]any{"name": "main.go", "path": f.source}}}}
	case "scopes":
		return true, "", map[string]any{"scopes": []map[string]any{{"name": "Locals", "variablesReference": 11}}}
	case "variables":
		return true, "", map[string]any{"variables": []map[string]any{{"name": "answer", "value": "42", "type": "int", "variablesReference": 0}}}
	case "evaluate":
		if expression, _ := arguments["expression"].(string); strings.HasPrefix(expression, "missing") {
			return false, "Unable to evaluate expression: could not find symbol value for missing", map[string]any{}
		}
		// Delve legge la memoria con evaluate `*(*[N]uint8)(addr)`: risponde con l'array di byte.
		if expression, _ := arguments["expression"].(string); strings.HasPrefix(expression, "*(*[8]uint8)") {
			return true, "", map[string]any{"result": "[8]uint8 [97,100,79,109,110,105,97,33]", "type": "[8]uint8", "variablesReference": 0}
		}
		return true, "", map[string]any{"result": "42", "type": "int", "variablesReference": 0}
	case "readMemory":
		return true, "", map[string]any{"address": "0x1000", "data": base64.StdEncoding.EncodeToString([]byte("adOmnia!"))}
	case "disassemble":
		return true, "", map[string]any{"instructions": []map[string]any{{"address": "0x1000", "instruction": "MOVQ AX, BX"}}}
	}
	return true, "", map[string]any{}
}

func readDAPFrame(reader *bufio.Reader) ([]byte, error) {
	header, err := textproto.NewReader(reader).ReadMIMEHeader()
	if err != nil {
		return nil, err
	}
	length, err := strconv.Atoi(header.Get("Content-Length"))
	if err != nil {
		return nil, err
	}
	body := make([]byte, length)
	_, err = io.ReadFull(reader, body)
	return body, err
}

func waitDebugInfo(t *testing.T, service *Service, sessionID string, predicate func(DebugSessionInfo) bool) DebugSessionInfo {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		sessions, err := service.ListDebugSessions(sessionID)
		if err != nil {
			t.Fatal(err)
		}
		for _, info := range sessions {
			if predicate(info) {
				return info
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	sessions, _ := service.ListDebugSessions(sessionID)
	t.Fatalf("debug session never reached the expected state: %+v", sessions)
	return DebugSessionInfo{}
}

func TestRemoteDebugAttachDrivesTheDebuggerThroughService(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.test/remote\n\ngo 1.22\n")
	writeFixtureFile(t, root, "main.go", "package main\n\nfunc main() {}\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	fake := startFakeDelveServer(t, filepath.Join(session.Project.RealPath, "main.go"))

	request := DebugRequest{SessionID: session.ID, Mode: debugModeRemote, Address: fake.address(), RemoteSourceRoot: "/srv/app"}
	if _, err := service.StartDebug(request); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("remote debug of an untrusted project: %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetFunctionBreakpoints(id, FunctionBreakpointSettings{Functions: []FunctionBreakpoint{{Name: "main.main"}}, StopOnPanic: true}); err != nil {
		t.Fatal(err)
	}
	saved, err := service.ListFunctionBreakpoints(id)
	if err != nil || len(saved.Functions) != 1 || saved.Functions[0].Name != "main.main" || !saved.StopOnPanic {
		t.Fatalf("function breakpoints not saved: %+v %v", saved, err)
	}

	started, err := service.StartDebug(request)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(started.Title, "remote ") {
		t.Fatalf("title = %q", started.Title)
	}
	debugID := string(started.ID)
	waitDebugInfo(t, service, id, func(info DebugSessionInfo) bool { return info.ID == started.ID && info.State == DebugStopped })

	inspectStoppedRemoteSession(t, service, debugID)
	if err := service.DebugRunToCursor(debugID, "../outside.go", 3, 1); err == nil {
		t.Fatal("run to cursor accepted a path outside the project")
	}
	if err := service.DebugRunToCursor(debugID, "main.go", 3, 1); err != nil {
		t.Fatalf("run to cursor: %v", err)
	}
	waitDebugInfo(t, service, id, func(info DebugSessionInfo) bool { return info.ID == started.ID && info.State == DebugStopped })
	if err := service.DebugStep(debugID, "next", 1); err != nil {
		t.Fatalf("step: %v", err)
	}
	if err := service.StopDebug(debugID); err != nil {
		t.Fatalf("stop: %v", err)
	}
	waitDebugSessionGone(t, service, id, started.ID)

	commands := strings.Join(fake.seen(), " ")
	for _, expected := range []string{"initialize", "attach", "setFunctionBreakpoints", "configurationDone", "disconnect"} {
		if !strings.Contains(commands, expected) {
			t.Fatalf("the debugger never received %s: %s", expected, commands)
		}
	}
}

func TestStartDebugValidatesRequestsBeforeLaunching(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.test/debugcheck\n\ngo 1.22\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		request DebugRequest
		want    string
	}{
		{"remote without port", DebugRequest{Mode: debugModeRemote, Address: "localhost"}, "host:port"},
		{"remote with path", DebugRequest{Mode: debugModeRemote, Address: "a/b:2345"}, "host:port"},
		{"remote bad port", DebugRequest{Mode: debugModeRemote, Address: "127.0.0.1:70000"}, "port"},
		{"remote relative source root", DebugRequest{Mode: debugModeRemote, Address: "127.0.0.1:2345", RemoteSourceRoot: "relative/dir"}, "absolute"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.request.SessionID = session.ID
			if _, err := service.StartDebug(tc.request); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
	if _, err := service.StartDebug(DebugRequest{SessionID: "missing"}); err == nil {
		t.Fatal("unknown session accepted")
	}
	if _, err := service.ListDebugSessions("missing"); err == nil {
		t.Fatal("unknown session listed")
	}
	if err := service.DebugRunToCursor("missing-debug", "main.go", 1, 1); err == nil {
		t.Fatal("run to cursor on an unknown debug session")
	}

	// A custom dlv path must point to a file; an empty one restores the automatic search.
	if err := service.ConfigureDelve(id, filepath.Join(root, "missing-dlv")); err == nil {
		t.Fatal("a missing dlv binary was accepted")
	}
	if err := service.ConfigureDelve(id, root); err == nil {
		t.Fatal("a directory was accepted as dlv")
	}
	fakeDelve := filepath.Join(root, "dlv-custom")
	writeFixtureFile(t, root, "dlv-custom", "not really delve")
	if err := service.ConfigureDelve(id, fakeDelve); err != nil {
		t.Fatal(err)
	}
	// The configured binary is not a working dlv: detection explains it and debug refuses to start.
	info, err := service.DetectDelve(id)
	if err != nil || info.Available {
		t.Fatalf("a broken dlv is reported as available: %+v %v", info, err)
	}
	if _, err := service.StartDebug(DebugRequest{SessionID: session.ID, Mode: "debug"}); err == nil {
		t.Fatal("debug started without a working dlv")
	}
	if err := service.ConfigureDelve(id, ""); err != nil {
		t.Fatal(err)
	}
	if err := service.ConfigureDelve("missing", ""); err == nil {
		t.Fatal("unknown session configured")
	}
	if _, err := service.DetectDelve("missing"); err == nil {
		t.Fatal("unknown session detected")
	}
	if _, err := service.InstallDelve(id, false); err == nil {
		t.Fatal("delve installed without confirmation")
	}
}

// inspectStoppedRemoteSession reads every view of a stopped session: threads, stack, scopes, variables,
// watches, memory, disassembly, registers and goroutines.
func inspectStoppedRemoteSession(t *testing.T, service *Service, debugID string) {
	t.Helper()
	threads, err := service.DebugThreads(debugID)
	if err != nil || len(threads) != 1 || threads[0].ID != 1 {
		t.Fatalf("threads = %+v, %v", threads, err)
	}
	frames, err := service.DebugStackTrace(debugID, 1)
	if err != nil || len(frames) != 1 || frames[0].Name != "main.main" || frames[0].Line != 3 {
		t.Fatalf("frames = %+v, %v", frames, err)
	}
	scopes, err := service.DebugScopes(debugID, frames[0].ID)
	if err != nil || len(scopes) == 0 || scopes[0].Name != "Locals" {
		t.Fatalf("scopes = %+v, %v", scopes, err)
	}
	variables, err := service.DebugVariables(debugID, scopes[0].VariablesReference)
	if err != nil || len(variables) != 1 || variables[0].Value != "42" {
		t.Fatalf("variables = %+v, %v", variables, err)
	}
	evaluated, err := service.DebugEvaluate(debugID, "answer", frames[0].ID, "watch")
	if err != nil || evaluated.Result != "42" {
		t.Fatalf("evaluate = %+v, %v", evaluated, err)
	}
	// Delve's raw error is turned into a short, actionable message.
	if _, err := service.DebugEvaluate(debugID, "missing", frames[0].ID, "watch"); err == nil || !strings.Contains(err.Error(), "not visible in the selected frame") {
		t.Fatalf("evaluate of a missing symbol: %v", err)
	}
	if memory, err := service.DebugReadMemory(debugID, "0x1000", 8, frames[0].ID); err != nil || memory.Address == "" {
		t.Fatalf("memory = %+v, %v", memory, err)
	}
	if instructions, err := service.DebugDisassemble(debugID, "0x1000", 0, 1); err != nil || len(instructions) == 0 {
		t.Fatalf("disassemble = %+v, %v", instructions, err)
	}
	if err := service.DebugShowRegisters(debugID, true); err != nil {
		t.Fatalf("show registers: %v", err)
	}
	if overview, err := service.DebugGoroutines(debugID); err != nil || len(overview.Goroutines) == 0 {
		t.Fatalf("goroutines = %+v, %v", overview, err)
	}
}

// waitDebugSessionGone waits until a stopped session leaves the list or stays only as terminated.
func waitDebugSessionGone(t *testing.T, service *Service, id string, debugID DebugSessionID) {
	t.Helper()
	// Una sessione fermata esce dall'elenco (o vi resta come terminated): in entrambi i casi non è più attiva.
	deadline := time.Now().Add(10 * time.Second)
	for {
		sessions, err := service.ListDebugSessions(id)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(sessions, func(info DebugSessionInfo) bool { return info.ID == debugID && info.State != DebugTerminated }) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("debug session still active after stop: %+v", sessions)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
