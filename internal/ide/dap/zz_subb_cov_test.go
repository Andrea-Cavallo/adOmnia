package dap

import (
	"bufio"
	"context"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

type subbFailWriter struct{}

func (subbFailWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestSubbClientErrorPathsAndReverseHandler(t *testing.T) {
	if got := (&ResponseError{Command: "evaluate"}).Error(); !strings.Contains(got, "evaluate") {
		t.Fatalf("ResponseError without message = %q", got)
	}
	if got := (&ResponseError{Command: "evaluate", Message: "boom"}).Error(); got != "boom" {
		t.Fatalf("ResponseError with message = %q", got)
	}

	clientSide, adapterSide := net.Pipe()
	client := NewClient(clientSide)
	t.Cleanup(func() { _ = adapterSide.Close(); _ = clientSide.Close() })
	// Reverse handler that accepts startDebugging.
	client.SetReverseHandler(func(command string, _ stdjson.RawMessage) bool { return command == "startDebugging" })
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		reader := bufio.NewReader(adapterSide)
		send := func(value map[string]any) {
			data, _ := jsonutil.Marshal(value)
			fmt.Fprintf(adapterSide, "Content-Length: %d\r\n\r\n%s", len(data), data)
		}
		// Send a reverse request first; client handler should accept it and write a response.
		send(map[string]any{"seq": 1, "type": "request", "command": "startDebugging", "arguments": map[string]any{}})
		for {
			frame, err := readFrame(reader)
			if err != nil {
				return
			}
			var msg map[string]any
			_ = stdjson.Unmarshal(frame, &msg)
			if msg["type"] == "response" {
				continue
			}
			seq := msg["seq"]
			switch msg["command"] {
			case "ok":
				send(map[string]any{"seq": 2, "type": "response", "request_seq": seq, "success": true, "command": "ok", "body": map[string]any{"value": 42}})
			case "fail":
				send(map[string]any{"seq": 3, "type": "response", "request_seq": seq, "success": false, "command": "fail", "message": "generic failure"})
			case "badbody":
				send(map[string]any{"seq": 4, "type": "response", "request_seq": seq, "success": true, "command": "badbody", "body": "not-an-object"})
			case "empty":
				send(map[string]any{"seq": 5, "type": "response", "request_seq": seq, "success": true, "command": "empty"})
			case "hang":
				// Do not answer; the caller's context expires.
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var okBody struct {
		Value int `json:"value"`
	}
	if err := client.Call(ctx, "ok", nil, &okBody); err != nil || okBody.Value != 42 {
		t.Fatalf("ok call = %+v %v", okBody, err)
	}
	// Result decode error surfaces.
	var wanted int
	if err := client.Call(ctx, "badbody", nil, &wanted); err == nil {
		t.Fatal("invalid result body must error")
	}
	// Empty body leaves result untouched and succeeds.
	if err := client.Call(ctx, "empty", nil, nil); err != nil {
		t.Fatalf("empty call = %v", err)
	}
	// Failure with only a generic message.
	if err := client.Call(ctx, "fail", nil, nil); err == nil || err.Error() != "generic failure" {
		t.Fatalf("fail call = %v", err)
	}
	// Context cancellation forgets the pending request.
	shortCtx, shortCancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer shortCancel()
	if err := client.Call(shortCtx, "hang", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hang call = %v", err)
	}
	_ = client.Events()
	// Closing the adapter side terminates the client and records EOF.
	_ = adapterSide.Close()
	select {
	case <-client.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("client did not stop after adapter close")
	}
	if client.Err() == nil {
		t.Fatal("Err should report the closed stream error")
	}
	<-serverDone

	// Write failures are returned from Call and Notify-like paths.
	failing := &Client{writer: subbFailWriter{}, pending: map[int]chan rawMessage{}, events: make(chan Event), done: make(chan struct{})}
	if err := failing.Call(context.Background(), "x", nil, nil); err == nil {
		t.Fatal("write failure must be returned")
	}
	if len(failing.pending) != 0 {
		t.Fatalf("pending request not forgotten: %v", failing.pending)
	}
	// Call on a client with nil pending map reports ErrClosed.
	closed := &Client{pending: nil, done: make(chan struct{})}
	if err := closed.Call(context.Background(), "x", nil, nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("nil pending = %v", err)
	}
	// forget on a nil pending map is safe.
	closed.forget(1)
	if closed.Err() != nil {
		t.Fatal("fresh Err must be nil")
	}
}

func TestSubbReadFrameErrors(t *testing.T) {
	for name, input := range map[string]string{
		"invalid length": "Content-Length: abc\r\n\r\n",
		"negative":       "Content-Length: -1\r\n\r\n",
		"too big":        "Content-Length: 999999999\r\n\r\n",
		"no length":      "X: 1\r\n\r\n",
		"eof headers":    "Content-Length: 1\r\n",
	} {
		if _, err := readFrame(bufio.NewReader(strings.NewReader(input))); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	// Truncated body returns an error.
	if _, err := readFrame(bufio.NewReader(strings.NewReader("Content-Length: 5\r\n\r\nab"))); err == nil || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated body = %v", err)
	}
}

func TestSubbBreakpointsPureAndManagerState(t *testing.T) {
	normalized, err := normalizeBreakpoints([]Breakpoint{{Line: 0}, {Line: 10, Condition: " x > 0 "}, {Line: 10, LogMessage: " hi "}, {Line: 5}})
	if err != nil || len(normalized) != 2 || normalized[0].Line != 5 || normalized[1].Line != 10 || normalized[1].LogMessage != "hi" {
		t.Fatalf("normalizeBreakpoints = %+v %v", normalized, err)
	}
	if _, err := normalizeBreakpoints([]Breakpoint{{Line: 1, Condition: strings.Repeat("x", maxBreakpointTextLength+1)}}); err == nil {
		t.Fatal("long condition must fail")
	}
	if _, err := normalizeBreakpoints([]Breakpoint{{Line: 1, HitCondition: "a\nb"}}); err == nil {
		t.Fatal("bad hit condition must fail")
	}
	functions, err := normalizeFunctionBreakpoints(FunctionBreakpointSettings{StopOnPanic: true, Functions: []FunctionBreakpoint{
		{Name: "  "}, {Name: " main.a ", Condition: " ok "}, {Name: "main.a"}, {Name: "main.b", Disabled: true},
	}})
	if err != nil || !functions.StopOnPanic || len(functions.Functions) != 2 || functions.Functions[0].Name != "main.a" {
		t.Fatalf("normalizeFunctionBreakpoints = %+v %v", functions, err)
	}
	if _, err := normalizeFunctionBreakpoints(FunctionBreakpointSettings{Functions: []FunctionBreakpoint{{Name: "bad\nname"}}}); err == nil {
		t.Fatal("newline function name must fail")
	}
	if _, err := normalizeFunctionBreakpoints(FunctionBreakpointSettings{Functions: []FunctionBreakpoint{{Name: strings.Repeat("x", 301)}}}); err == nil {
		t.Fatal("long function name must fail")
	}
	tooMany := make([]FunctionBreakpoint, maxFunctionBreakpoints+1)
	for i := range tooMany {
		tooMany[i] = FunctionBreakpoint{Name: fmt.Sprintf("fn%d", i)}
	}
	if _, err := normalizeFunctionBreakpoints(FunctionBreakpointSettings{Functions: tooMany}); err == nil {
		t.Fatal("too many function breakpoints must fail")
	}

	// dapSourceBreakpoints: disabled skipped, runTo added, conditional replaced by temporary line.
	requested, indexes := dapSourceBreakpoints([]Breakpoint{{Line: 1, Disabled: true}, {Line: 2, Condition: "c"}, {Line: 3}}, 2)
	if len(requested) != 2 || len(indexes) != 2 || requested[0]["line"] != 3 || requested[1]["line"] != 2 || indexes[1] != -1 {
		t.Fatalf("dapSourceBreakpoints = %v %v", requested, indexes)
	}
	// runTo on a plain active breakpoint needs no duplicate.
	requested, indexes = dapSourceBreakpoints([]Breakpoint{{Line: 4}}, 4)
	if len(requested) != 1 || len(indexes) != 1 || indexes[0] != 0 {
		t.Fatalf("plain runTo = %v %v", requested, indexes)
	}
	// Function breakpoints include panic function.
	fnRequested, fnIndexes := dapFunctionBreakpoints(FunctionBreakpointSettings{StopOnPanic: true, Functions: []FunctionBreakpoint{{Name: "a"}, {Name: "b", Disabled: true}}}, "runtime.gopanic")
	if len(fnRequested) != 2 || len(fnIndexes) != 2 || fnIndexes[1] != -1 || fnRequested[1]["name"] != "runtime.gopanic" {
		t.Fatalf("dapFunctionBreakpoints = %v %v", fnRequested, fnIndexes)
	}
	// Exception filters: trimmed, deduped, bounded, long dropped.
	filters := normalizeExceptionFilters(ExceptionBreakpointSettings{Filters: []string{"", " keep ", "keep", strings.Repeat("x", 101), "b"}})
	if len(filters.Filters) != 2 || filters.Filters[0] != "keep" {
		t.Fatalf("exception filters = %+v", filters)
	}
	manyFilters := make([]string, maxExceptionFilters+5)
	for i := range manyFilters {
		manyFilters[i] = fmt.Sprintf("f%d", i)
	}
	if got := normalizeExceptionFilters(ExceptionBreakpointSettings{Filters: manyFilters}); len(got.Filters) != maxExceptionFilters {
		t.Fatalf("filter limit = %d", len(got.Filters))
	}
}

func TestSubbManagerSeedingAndNoSessionPaths(t *testing.T) {
	manager := NewDebugManager()
	session := SessionID("s1")
	manager.SeedBreakpoints(session, map[string][]Breakpoint{
		"a.go": {{Line: 0}, {Line: 5}},
		"b.go": {{Line: 0}},
	}, FunctionBreakpointSettings{Functions: []FunctionBreakpoint{{Name: "fn"}}}, ExceptionBreakpointSettings{Filters: []string{" raised ", "raised"}})
	if got := manager.breakpointsFor(session); len(got) != 1 || len(got["a.go"]) != 1 || got["a.go"][0].Line != 5 {
		t.Fatalf("seeded breakpoints = %+v", got)
	}
	if got := manager.functionsFor(session); len(got.Functions) != 1 || got.Functions[0].Name != "fn" {
		t.Fatalf("seeded functions = %+v", got)
	}
	if got := manager.exceptionsFor(session); len(got.Filters) != 1 || got.Filters[0] != "raised" {
		t.Fatalf("seeded exceptions = %+v", got)
	}
	// Seeding again must not overwrite existing in-memory state.
	manager.SeedBreakpoints(session, map[string][]Breakpoint{"c.go": {{Line: 9}}}, FunctionBreakpointSettings{}, ExceptionBreakpointSettings{Filters: []string{"other"}})
	if got := manager.breakpointsFor(session); len(got) != 1 || len(got["a.go"]) != 1 {
		t.Fatalf("seed overwrote breakpoints: %+v", got)
	}
	if got := manager.exceptionsFor(session); len(got.Filters) != 1 || got.Filters[0] != "raised" {
		t.Fatalf("seed overwrote exceptions: %+v", got)
	}

	// Operations without any debug session return unverified views.
	states := manager.SetBreakpoints(session, t.TempDir(), "a.go", []Breakpoint{{Line: 3}})
	if len(states) != 1 || states[0].Verified {
		t.Fatalf("SetBreakpoints states = %+v", states)
	}
	// Clearing breakpoints removes the path.
	manager.SetBreakpoints(session, t.TempDir(), "a.go", nil)
	if got := manager.breakpointsFor(session); len(got) != 0 {
		t.Fatalf("cleared breakpoints = %+v", got)
	}
	view := manager.SetFunctionBreakpoints(session, FunctionBreakpointSettings{Functions: []FunctionBreakpoint{{Name: "fn2"}}})
	if len(view.Functions) != 1 || view.Functions[0].Verified {
		t.Fatalf("SetFunctionBreakpoints view = %+v", view)
	}
	excView := manager.SetExceptionBreakpoints(session, ExceptionBreakpointSettings{Filters: []string{"x"}})
	if len(excView.Filters) != 1 || excView.Message != "" {
		t.Fatalf("SetExceptionBreakpoints view = %+v", excView)
	}
	// nil/absent clients make send helpers return nil.
	if got := manager.sendFunctionBreakpoints(&debugger{}, FunctionBreakpointSettings{}); got != nil {
		t.Fatalf("sendFunctionBreakpoints without client = %+v", got)
	}
	if got := manager.sendExceptionBreakpoints(&debugger{}, ExceptionBreakpointSettings{}); got != nil {
		t.Fatalf("sendExceptionBreakpoints without client = %+v", got)
	}
	if states, verified := manager.sendBreakpointsTo(nil, "a.go", nil, 0); states != nil || verified {
		t.Fatalf("sendBreakpointsTo nil = %v %v", states, verified)
	}
	if _, verified := manager.sendBreakpointsReport(&debugger{spec: AdapterSpec{AcceptsSource: func(string) bool { return false }}}, "a.go", nil); verified {
		t.Fatal("source rejected by AcceptsSource must not verify")
	}

	// RunToCursor error branches.
	if err := manager.RunToCursor("missing", "a.go", 1, 1); err == nil {
		t.Fatal("missing session must fail")
	}
	paused := &debugger{info: DebugSessionInfo{ID: "d1", SessionID: session, State: DebugStopped}, exited: make(chan struct{})}
	manager.sessions["d1"] = paused
	if err := manager.RunToCursor("d1", "a.go", 0, 1); err == nil || !strings.Contains(err.Error(), "line not valid") {
		t.Fatalf("invalid line = %v", err)
	}
	running := &debugger{info: DebugSessionInfo{ID: "d2", SessionID: session, State: DebugRunning}, exited: make(chan struct{})}
	manager.sessions["d2"] = running
	if err := manager.RunToCursor("d2", "a.go", 3, 1); err == nil || !strings.Contains(err.Error(), "paused") {
		t.Fatalf("running runTo = %v", err)
	}
	// paused but disconnected: no client -> states nil -> error.
	if err := manager.RunToCursor("d1", "a.go", 3, 1); err == nil {
		t.Fatal("disconnected runTo must fail")
	}
	if paused.runTo != nil {
		t.Fatal("failed runTo must be cleared")
	}

	// Active sorts sessions and newID uses prefix.
	manager.sessions["d3"] = &debugger{info: DebugSessionInfo{ID: "d3", SessionID: "other", StartedAt: time.Now().Add(-time.Hour)}}
	if active := manager.Active(""); len(active) < 3 {
		t.Fatalf("Active all = %+v", active)
	}
	if id := newID("dbg"); !strings.HasPrefix(id, "dbg-") || len(id) <= 4 {
		t.Fatalf("newID = %q", id)
	}
	if got := relativeWithin("/root", "/root/a/b.go"); got == "" {
		t.Fatal("relativeWithin should accept child")
	}
	if got := relativeWithin("/root", "/other/x"); got != "" {
		t.Fatalf("relativeWithin outside = %q", got)
	}
	// Stop on a missing id is a no-op returning nil.
	if err := manager.Stop("missing"); err != nil {
		t.Fatal(err)
	}
}

func TestSubbInspectErrorPathsAndActiveClient(t *testing.T) {
	manager := NewDebugManager()
	if err := manager.Step("missing", "continue", 1); err == nil {
		t.Fatal("Step missing session must fail")
	}
	if err := manager.Step("missing", "explode", 1); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("unsupported action = %v", err)
	}
	if err := manager.Step("missing", "pause", 1); err == nil {
		t.Fatal("pause missing session must fail")
	}
	if _, err := manager.Threads("missing"); err == nil {
		t.Fatal("Threads missing must fail")
	}
	if _, err := manager.Scopes("missing", 1); err == nil {
		t.Fatal("Scopes missing must fail")
	}
	if _, err := manager.Variables("missing", 1); err == nil {
		t.Fatal("Variables missing must fail")
	}
	if _, err := manager.StackTrace("missing", 1); err == nil {
		t.Fatal("StackTrace missing must fail")
	}
	if _, err := manager.Disassemble("missing", "0x1", 1, 1); err == nil {
		t.Fatal("Disassemble missing must fail")
	}
	if _, err := manager.BuildDirectory("missing"); err == nil {
		t.Fatal("BuildDirectory missing must fail")
	}
	if _, err := manager.Evaluate("missing", "x", 0, "watch"); err == nil {
		t.Fatal("Evaluate missing must fail")
	}

	session := &debugger{info: DebugSessionInfo{ID: "d", SessionID: "s"}, exited: make(chan struct{})}
	manager.sessions["d"] = session
	if err := manager.Step("d", "continue", 1); err == nil || !strings.Contains(err.Error(), "still starting") {
		t.Fatalf("Step without client = %v", err)
	}
	if _, err := manager.Evaluate("d", "   ", 0, "watch"); err == nil || !strings.Contains(err.Error(), "empty expression") {
		t.Fatalf("empty expression = %v", err)
	}
	if _, err := manager.Disassemble("d", "  ", 1, 1); err == nil || !strings.Contains(err.Error(), "address missing") {
		t.Fatalf("empty disassemble address = %v", err)
	}
	if dir, err := manager.BuildDirectory("d"); err != nil || dir != "" {
		t.Fatalf("BuildDirectory = %q %v", dir, err)
	}
	if err := manager.Step("d", "pause", 1); err == nil {
		t.Fatal("pause without client must error through call")
	}

	// activeClient / connections with a child connection.
	mainClient := &Client{done: make(chan struct{})}
	childClient := &Client{done: make(chan struct{})}
	child := &childSession{client: childClient}
	otherChild := &childSession{client: &Client{done: make(chan struct{})}}
	session.client = mainClient
	session.children = []*childSession{child, otherChild}
	if got := session.activeClient(); got != mainClient {
		t.Fatal("activeClient without active child should use main")
	}
	session.active = child
	if got := session.activeClient(); got != childClient {
		t.Fatal("activeClient should use active child")
	}
	conns := session.connections()
	if len(conns) != 3 || conns[0] != childClient || conns[2] != mainClient {
		t.Fatalf("connections order = %v", conns)
	}
	if !manager.isActiveChild(session, child) || manager.isActiveChild(session, otherChild) {
		t.Fatal("isActiveChild mismatch")
	}
	// Step state transitions: running published, then restored on call error.
	if err := manager.Step("d", "next", 1); err == nil {
		t.Fatal("next without client must fail")
	}
	// output with empty text is a no-op.
	manager.output(session, "stdout", "")
}
