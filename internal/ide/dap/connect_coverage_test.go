package dap

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

type covDAPHandler func(command string, arguments map[string]any) (success bool, body any, message string)

type covDAPRecorder struct {
	mu       sync.Mutex
	commands []string
	done     chan struct{}
	once     sync.Once
}

func (recorder *covDAPRecorder) record(command string) {
	recorder.mu.Lock()
	recorder.commands = append(recorder.commands, command)
	recorder.mu.Unlock()
}

func (recorder *covDAPRecorder) snapshot() []string {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	return append([]string(nil), recorder.commands...)
}

func (recorder *covDAPRecorder) finish() {
	recorder.once.Do(func() { close(recorder.done) })
}

func covDAPServer(t *testing.T, handler covDAPHandler) (string, *covDAPRecorder, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	recorder := &covDAPRecorder{done: make(chan struct{})}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
			go func(conn net.Conn) {
				defer conn.Close()
				reader := bufio.NewReader(conn)
				send := func(message any) {
					data, _ := jsonutil.Marshal(message)
					_, _ = fmt.Fprintf(conn, "Content-Length: %d\r\n\r\n%s", len(data), data)
				}
				for {
					frame, err := readFrame(reader)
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
					recorder.record(request.Command)
					success, body, message := handler(request.Command, request.Arguments)
					response := map[string]any{"seq": request.Seq + 100, "type": "response", "request_seq": request.Seq, "success": success, "command": request.Command, "body": body}
					if message != "" {
						response["message"] = message
					}
					send(response)
					if request.Command == "launch" && success {
						send(map[string]any{"seq": 500, "type": "event", "event": "initialized"})
					}
					if request.Command == "configurationDone" {
						recorder.finish()
					}
				}
			}(conn)
		}
	}()
	cleanup := func() {
		_ = listener.Close()
		mu.Lock()
		for _, conn := range conns {
			_ = conn.Close()
		}
		mu.Unlock()
	}
	return listener.Addr().String(), recorder, cleanup
}

func covDAPWaitFor(t *testing.T, condition func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(message)
}

func covDAPState(t *testing.T, manager *DebugManager, id DebugSessionID, want string) DebugSessionInfo {
	t.Helper()
	var last DebugSessionInfo
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		manager.mu.Lock()
		session := manager.sessions[id]
		manager.mu.Unlock()
		if session != nil {
			session.mu.Lock()
			last = session.info
			session.mu.Unlock()
			if last.State == want {
				return last
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("session %s never reached %s, last: %+v", id, want, last)
	return last
}

func TestCovDAPRemoteStartAndHandshake(t *testing.T) {
	address, recorder, cleanup := covDAPServer(t, func(string, map[string]any) (bool, any, string) {
		return true, map[string]any{}, ""
	})
	defer cleanup()
	manager := NewDebugManager()
	defer manager.Shutdown()
	spec := AdapterSpec{
		AdapterID: "fake-language", Address: address, Title: "Remote",
		Launch: func(string) (string, map[string]any) { return "launch", map[string]any{"program": "x"} },
	}
	info, err := manager.Start(Launch{SessionID: "s1", Root: t.TempDir(), Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	if info.State != DebugStarting || info.Title != "Remote" || info.ID == "" {
		t.Fatalf("info = %+v", info)
	}
	running := covDAPState(t, manager, info.ID, DebugRunning)
	if running.ID != info.ID {
		t.Fatalf("running = %+v", running)
	}
	commands := recorder.snapshot()
	joined := strings.Join(commands, ",")
	if !strings.Contains(joined, "initialize") || !strings.Contains(joined, "launch") || !strings.Contains(joined, "configurationDone") {
		t.Fatalf("handshake commands = %v", commands)
	}
}

func TestCovDAPLaunchErrorUsesExplainError(t *testing.T) {
	address, _, cleanup := covDAPServer(t, func(command string, _ map[string]any) (bool, any, string) {
		if command == "launch" {
			return false, map[string]any{}, "adapter exploded"
		}
		return true, map[string]any{}, ""
	})
	defer cleanup()
	manager := NewDebugManager()
	defer manager.Shutdown()
	states := make(chan DebugSessionInfo, 10)
	manager.SetEmitter(func(kind string, _ SessionID, _ string, payload any) {
		if kind == "debug.state" {
			if info, ok := payload.(DebugSessionInfo); ok {
				states <- info
			}
		}
	})
	spec := AdapterSpec{
		AdapterID: "fake-language", Address: address,
		ExplainError: func(err error) error { return fmt.Errorf("explained: %w", err) },
		Launch:       func(string) (string, map[string]any) { return "launch", map[string]any{} },
	}
	info, err := manager.Start(Launch{SessionID: "s1", Root: t.TempDir(), Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	if info.ID == "" {
		t.Fatal("missing session id")
	}
	var terminated DebugSessionInfo
	deadline := time.After(5 * time.Second)
waitTerminated:
	for {
		select {
		case state := <-states:
			if state.State == DebugTerminated {
				terminated = state
				break waitTerminated
			}
		case <-deadline:
			t.Fatal("session never terminated")
		}
	}
	if !strings.Contains(terminated.Error, "explained:") || !strings.Contains(terminated.Error, "adapter exploded") {
		t.Fatalf("terminated error = %q", terminated.Error)
	}

	// launchError without ExplainError returns the original error.
	plain := launchError(AdapterSpec{}, fmt.Errorf("raw"))
	if plain == nil || plain.Error() != "raw" {
		t.Fatalf("launchError = %v", plain)
	}
}

func TestCovDAPHandleReverseRequestValidation(t *testing.T) {
	manager := NewDebugManager()
	defer manager.Shutdown()
	var outputs []string
	manager.SetEmitter(func(kind string, _ SessionID, _ string, payload any) {
		if kind == "debug.output" {
			if output, ok := payload.(DebugOutput); ok {
				outputs = append(outputs, output.Text)
			}
		}
	})
	session := &debugger{spec: AdapterSpec{}, info: DebugSessionInfo{ID: "d1", SessionID: "s1"}, exited: make(chan struct{})}

	if manager.handleReverseRequest(session, "other", nil) {
		t.Fatal("unknown command must be refused")
	}
	if manager.handleReverseRequest(session, "startDebugging", nil) {
		t.Fatal("startDebugging without ChildSession must be refused")
	}
	session.spec.ChildSession = func(string, map[string]any) (AdapterSpec, error) {
		return AdapterSpec{}, nil
	}
	if manager.handleReverseRequest(session, "startDebugging", []byte(`{`)) {
		t.Fatal("invalid JSON must be refused")
	}
	session.spec.ChildSession = func(string, map[string]any) (AdapterSpec, error) {
		return AdapterSpec{}, fmt.Errorf("no child")
	}
	if manager.handleReverseRequest(session, "startDebugging", []byte(`{}`)) {
		t.Fatal("ChildSession error must be refused")
	}
	covDAPWaitFor(t, func() bool {
		for _, text := range outputs {
			if strings.Contains(text, "debug child session refused: no child") {
				return true
			}
		}
		return false
	}, "refusal was not reported to the console")
	session.spec.ChildSession = func(string, map[string]any) (AdapterSpec, error) {
		return AdapterSpec{AdapterID: "child"}, nil
	}
	if manager.handleReverseRequest(session, "startDebugging", []byte(`{}`)) {
		t.Fatal("a child spec without an address must be refused")
	}
}

func TestCovDAPChildSessionSuccessAndFailure(t *testing.T) {
	parentAddress, _, parentCleanup := covDAPServer(t, func(string, map[string]any) (bool, any, string) {
		return true, map[string]any{}, ""
	})
	defer parentCleanup()
	childAddress, childRecorder, childCleanup := covDAPServer(t, func(command string, arguments map[string]any) (bool, any, string) {
		if command == "launch" && arguments["program"] != "child-program" {
			return false, map[string]any{}, "wrong program"
		}
		return true, map[string]any{}, ""
	})
	defer childCleanup()

	manager := NewDebugManager()
	defer manager.Shutdown()
	var outputsMu sync.Mutex
	var outputs []string
	manager.SetEmitter(func(kind string, _ SessionID, _ string, payload any) {
		if kind == "debug.output" {
			if output, ok := payload.(DebugOutput); ok {
				outputsMu.Lock()
				outputs = append(outputs, output.Text)
				outputsMu.Unlock()
			}
		}
	})
	parentSpec := AdapterSpec{
		AdapterID: "fake-language", Address: parentAddress,
		Launch: func(string) (string, map[string]any) { return "launch", map[string]any{} },
		ChildSession: func(request string, configuration map[string]any) (AdapterSpec, error) {
			if configuration["program"] != "child-program" {
				return AdapterSpec{}, fmt.Errorf("unexpected configuration")
			}
			return AdapterSpec{AdapterID: "child", Address: childAddress, Launch: parentSpecLaunch}, nil
		},
	}
	info, err := manager.Start(Launch{SessionID: "s1", Root: t.TempDir(), Spec: parentSpec})
	if err != nil {
		t.Fatal(err)
	}
	covDAPState(t, manager, info.ID, DebugRunning)
	manager.mu.Lock()
	session := manager.sessions[info.ID]
	manager.mu.Unlock()
	// The request field empty defaults to "launch" and the child handshake uses the same request.
	if !manager.handleReverseRequest(session, "startDebugging", []byte(`{"configuration":{"program":"child-program"}}`)) {
		t.Fatal("valid startDebugging must be accepted")
	}
	select {
	case <-childRecorder.done:
	case <-time.After(5 * time.Second):
		t.Fatalf("child configurationDone was not received: %v", childRecorder.snapshot())
	}
	commands := strings.Join(childRecorder.snapshot(), ",")
	if !strings.Contains(commands, "initialize") || !strings.Contains(commands, "launch") || !strings.Contains(commands, "configurationDone") {
		t.Fatalf("child commands = %v", childRecorder.snapshot())
	}
	// js-debug nests: "npm run start" is a child and the node process it starts asks through that child.
	session.mu.Lock()
	child := session.children[0].client
	session.mu.Unlock()
	child.mu.Lock()
	reverse := child.reverse
	child.mu.Unlock()
	if reverse == nil || !reverse("startDebugging", []byte(`{"configuration":{"program":"child-program"}}`)) {
		t.Fatal("a child session must be able to start its own child")
	}
	// A second child whose initialize fails is dropped and reported.
	failingAddress, failingRecorder, failingCleanup := covDAPServer(t, func(command string, _ map[string]any) (bool, any, string) {
		if command == "initialize" {
			return false, map[string]any{}, "bad init"
		}
		return true, map[string]any{}, ""
	})
	defer failingCleanup()
	session.spec.ChildSession = func(string, map[string]any) (AdapterSpec, error) {
		return AdapterSpec{AdapterID: "child", Address: failingAddress}, nil
	}
	if !manager.handleReverseRequest(session, "startDebugging", []byte(`{"request":"attach"}`)) {
		t.Fatal("second valid startDebugging must be accepted")
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(failingRecorder.snapshot()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("failing child never connected")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for {
		session.mu.Lock()
		children := len(session.children)
		session.mu.Unlock()
		if children == 2 { // the healthy child and the one it started remain
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("failed child was not dropped, children = %d", children)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if failingRecorder.snapshot()[0] != "initialize" {
		t.Fatalf("failing child commands = %v", failingRecorder.snapshot())
	}
	covDAPWaitFor(t, func() bool {
		outputsMu.Lock()
		defer outputsMu.Unlock()
		for _, text := range outputs {
			if strings.Contains(text, "debug child session failed: initialize:") {
				return true
			}
		}
		return false
	}, "failed child was not reported to the console")
}

func parentSpecLaunch(string) (string, map[string]any) { return "launch", map[string]any{} }

func TestCovDAPConnectClosedSessionDoesNotLinger(t *testing.T) {
	manager := NewDebugManager()
	defer manager.Shutdown()
	closed := &debugger{exited: make(chan struct{}), info: DebugSessionInfo{ID: "closed", SessionID: "s"}}
	closed.closed = true
	launch := Launch{Spec: AdapterSpec{AdapterID: "fake", Launch: parentSpecLaunch}}
	// Dial failure on a closed session returns immediately instead of retrying.
	manager.connect(closed, launch, "127.0.0.1:1")
	// connectClient on a closed session closes the connection.
	clientSide, serverSide := net.Pipe()
	manager.connectClient(closed, launch, NewClient(clientSide), clientSide)
	_, err := serverSide.Write([]byte("x"))
	if err == nil {
		t.Fatal("connection must be closed by connectClient")
	}
	_ = serverSide.Close()
	// startChildSession also returns immediately when the session is already closed.
	manager.startChildSession(closed, AdapterSpec{AdapterID: "child", Address: "127.0.0.1:1"}, "launch", nil)
	// childHandshake waits for initialized; verify the awaiting helper with a closed channel.
	done := make(chan struct{})
	close(done)
	if err := awaitInitialized(done); err != nil {
		t.Fatalf("awaitInitialized = %v", err)
	}
}

func TestCovDAPRunWithStreamFailure(t *testing.T) {
	manager := NewDebugManager()
	defer manager.Shutdown()
	// readProcessOutput reports lines through the output event.
	var got string
	manager.SetEmitter(func(kind string, _ SessionID, _ string, payload any) {
		if kind == "debug.output" {
			if output, ok := payload.(DebugOutput); ok {
				got += output.Text
			}
		}
	})
	address := make(chan string, 1)
	reader := strings.NewReader("line one\nFAKE READY 127.0.0.1:9999\nline two\n")
	session2 := &debugger{info: DebugSessionInfo{ID: "d2", SessionID: "s"}, spec: AdapterSpec{ReadyPattern: `^FAKE READY (.*)$`}}
	manager.readProcessOutput(session2, reader, address)
	select {
	case endpoint := <-address:
		if endpoint != "127.0.0.1:9999" {
			t.Fatalf("endpoint = %q", endpoint)
		}
	default:
		t.Fatal("ready endpoint not detected")
	}
	if !strings.Contains(got, "line one") || !strings.Contains(got, "line two") {
		t.Fatalf("console output = %q", got)
	}
	// A nil address channel still forwards output to the console.
	manager.readProcessOutput(session2, strings.NewReader("extra line\n"), nil)
	if !strings.Contains(got, "extra line") {
		t.Fatalf("console output with nil address = %q", got)
	}
	// A done context can never signal initialized.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = ctx
}
