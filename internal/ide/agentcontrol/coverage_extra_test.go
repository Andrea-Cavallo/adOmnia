package agentcontrol

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

type covACArgs struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func TestCovACDecodeTypedAndRouter(t *testing.T) {
	decoded, err := Decode[covACArgs](map[string]any{"name": "demo", "count": 3})
	if err != nil || decoded.Name != "demo" || decoded.Count != 3 {
		t.Fatalf("Decode = %+v %v", decoded, err)
	}
	if _, err := Decode[covACArgs](map[string]any{"count": "not-a-number"}); err == nil {
		t.Fatal("Decode must fail on a type mismatch")
	}
	operation := Typed(func(_ context.Context, session string, args covACArgs) (any, error) {
		return session + ":" + args.Name, nil
	})
	result, err := operation(context.Background(), "sess", map[string]any{"name": "ok"})
	if err != nil || result != "sess:ok" {
		t.Fatalf("Typed = %v %v", result, err)
	}
	if _, err := operation(context.Background(), "sess", map[string]any{"count": "bad"}); err == nil {
		t.Fatal("Typed must surface decode errors")
	}

	root := t.TempDir()
	authorized := workspace.AuthorizationPermitted
	var sessionErr error
	router := &Router{
		Sessions: func() ([]workspace.Session, error) {
			if sessionErr != nil {
				return nil, sessionErr
			}
			return []workspace.Session{{ID: "s1", Project: workspace.Project{RealPath: root, Authorization: authorized}}}, nil
		},
		Operations: map[string]Operation{
			"echo": func(_ context.Context, session string, args map[string]any) (any, error) {
				return map[string]any{"session": session, "value": args["value"]}, nil
			},
		},
	}
	if status, err := router.Handle(context.Background(), Request{Operation: AppStatus}); err != nil || status.(map[string]any)["ok"] != true {
		t.Fatalf("app status = %v %v", status, err)
	}
	if _, err := router.Handle(context.Background(), Request{Operation: "echo"}); err == nil || !strings.Contains(err.Error(), "project is required") {
		t.Fatalf("missing project = %v", err)
	}
	sessionErr = errors.New("listing failed")
	if _, err := router.Handle(context.Background(), Request{Project: root, Operation: "echo"}); err == nil || !strings.Contains(err.Error(), "listing failed") {
		t.Fatalf("session error = %v", err)
	}
	sessionErr = nil
	if _, err := router.Handle(context.Background(), Request{Project: t.TempDir(), Operation: "echo"}); err == nil || !strings.Contains(err.Error(), "not open") {
		t.Fatalf("unknown project = %v", err)
	}
	// Multiple sessions for the same project are refused.
	normalSessions := router.Sessions
	router.Sessions = func() ([]workspace.Session, error) {
		return []workspace.Session{
			{ID: "s1", Project: workspace.Project{RealPath: root, Authorization: authorized}},
			{ID: "s2", Project: workspace.Project{RealPath: root, Authorization: authorized}},
		}, nil
	}
	request := Request{Project: root, Operation: "echo", Arguments: map[string]any{"value": 1}}
	if _, err := router.Handle(context.Background(), request); err == nil || !strings.Contains(err.Error(), "multiple IDE sessions") {
		t.Fatalf("multiple sessions = %v", err)
	}
	router.Sessions = normalSessions
	// Operation requiring authorization is refused when opened only.
	authorized = workspace.AuthorizationOpened
	if _, err := router.Handle(context.Background(), request); err == nil || !strings.Contains(err.Error(), "authorize project tooling") {
		t.Fatalf("unauthorized operation = %v", err)
	}
	// ide_status is available as soon as the session is found.
	if found, err := router.Handle(context.Background(), Request{Project: root, Operation: "ide_status"}); err != nil || found == nil {
		t.Fatalf("ide_status = %v %v", found, err)
	}
	// ide_logs with no rows returns an empty array.
	logs, err := router.Handle(context.Background(), Request{Project: root, Operation: "ide_logs"})
	if err != nil || len(logs.([]any)) != 0 {
		t.Fatalf("empty logs = %v %v", logs, err)
	}
	// Unsupported operation after authorization.
	authorized = workspace.AuthorizationPermitted
	if _, err := router.Handle(context.Background(), Request{Project: root, Operation: "unknown"}); err == nil || !strings.Contains(err.Error(), "unsupported IDE operation") {
		t.Fatalf("unsupported operation = %v", err)
	}
	// Successful operation receives the session id, overriding any caller value.
	request.Arguments["sessionId"] = "foreign"
	echoed, err := router.Handle(context.Background(), request)
	if err != nil || echoed.(map[string]any)["session"] != "s1" {
		t.Fatalf("echo = %v %v", echoed, err)
	}

	// Record ignores events that cannot be marshalled and truncates huge ones.
	router.Record("s1", make(chan int))
	if rows := router.logs["s1"]; len(rows) != 0 {
		t.Fatalf("unmarshalable event recorded: %v", rows)
	}
	router.Record("s1", strings.Repeat("x", 20000))
	router.mu.Lock()
	rows := router.logs["s1"]
	router.mu.Unlock()
	if len(rows) != 1 {
		t.Fatalf("truncated event rows = %d", len(rows))
	}
	if entry, ok := rows[0].(map[string]any); !ok || entry["truncated"] != true {
		t.Fatalf("large event was not truncated: %#v", rows[0])
	}
}

type covACDocIDE struct {
	root     string
	rootErr  error
	openErr  error
	opened   workspace.OpenDocument
	lastRel  string
	openCall int
}

func (ide *covACDocIDE) SessionRoot(string) (string, error) {
	if ide.rootErr != nil {
		return "", ide.rootErr
	}
	return ide.root, nil
}

func (ide *covACDocIDE) OpenDocument(_ string, relative string) (workspace.OpenDocument, error) {
	ide.openCall++
	ide.lastRel = relative
	if ide.openErr != nil {
		return workspace.OpenDocument{}, ide.openErr
	}
	return ide.opened, nil
}

func TestCovACOpenFile(t *testing.T) {
	root := t.TempDir()
	ide := &covACDocIDE{root: root, opened: workspace.OpenDocument{Document: workspace.Document{ID: workspace.DocumentID("doc-1")}}}
	var emitted []any
	result, err := OpenFile(context.Background(), ide, "sess", OpenFileRequest{Path: "sub/file.go"}, func(event any) { emitted = append(emitted, event) })
	if err != nil {
		t.Fatal(err)
	}
	payload := result.(map[string]any)
	if payload["path"] != "sub/file.go" || payload["line"] != 1 || payload["column"] != 1 || payload["dispatched"] != true || ide.lastRel != "sub/file.go" {
		t.Fatalf("OpenFile = %#v rel=%q", payload, ide.lastRel)
	}
	if len(emitted) != 1 {
		t.Fatalf("emitted = %v", emitted)
	}
	event := emitted[0].(map[string]any)
	if event["kind"] != "symbol" || event["id"] != "doc-1" || event["label"] != "sub/file.go" {
		t.Fatalf("event = %#v", event)
	}
	// An absolute path inside the project is converted back to a relative path.
	absolute := filepath.Join(root, "nested", "main.go")
	result, err = OpenFile(context.Background(), ide, "sess", OpenFileRequest{Path: absolute, Line: 7, Column: 4}, func(any) {})
	if err != nil || result.(map[string]any)["line"] != 7 || result.(map[string]any)["path"] != "nested/main.go" {
		t.Fatalf("absolute OpenFile = %#v %v", result, err)
	}
	// Errors.
	ide.rootErr = errors.New("no session")
	if _, err := OpenFile(context.Background(), ide, "sess", OpenFileRequest{Path: "a.go"}, nil); err == nil {
		t.Fatal("SessionRoot error must be returned")
	}
	ide.rootErr = nil
	if _, err := OpenFile(context.Background(), ide, "sess", OpenFileRequest{}, nil); err == nil || !strings.Contains(err.Error(), "path is required") {
		t.Fatalf("empty path = %v", err)
	}
	if _, err := OpenFile(context.Background(), ide, "sess", OpenFileRequest{Path: "../outside.go"}, nil); err == nil || !strings.Contains(err.Error(), "outside this project") {
		t.Fatalf("outside path = %v", err)
	}
	if _, err := OpenFile(context.Background(), ide, "sess", OpenFileRequest{Path: filepath.Join(filepath.Dir(root), "outside.go")}, nil); err == nil {
		t.Fatal("absolute outside path must fail")
	}
	ide.openErr = errors.New("cannot open")
	if _, err := OpenFile(context.Background(), ide, "sess", OpenFileRequest{Path: "a.go"}, nil); err == nil || err.Error() != "cannot open" {
		t.Fatalf("OpenDocument error = %v", err)
	}
}

type covACDebugger struct {
	listErr   error
	sessions  []dap.DebugSessionInfo
	threads   []dap.DebugThread
	frames    []dap.DebugFrame
	scopes    []dap.DebugScope
	variables []dap.DebugVariable
	eval      dap.EvaluateResult
	states    []dap.BreakpointState

	lastDebugID, lastPath, lastExpr, lastStep string
	lastThread, lastFrame, lastRef            int
	lastBreakpoints                           []dap.Breakpoint
	stopped                                   string
}

func (dbg *covACDebugger) ListDebugSessions(string) ([]dap.DebugSessionInfo, error) {
	if dbg.listErr != nil {
		return nil, dbg.listErr
	}
	return dbg.sessions, nil
}
func (dbg *covACDebugger) DebugThreads(id string) ([]dap.DebugThread, error) {
	dbg.lastDebugID = id
	return dbg.threads, nil
}
func (dbg *covACDebugger) DebugStackTrace(id string, thread int) ([]dap.DebugFrame, error) {
	dbg.lastDebugID, dbg.lastThread = id, thread
	return dbg.frames, nil
}
func (dbg *covACDebugger) DebugScopes(id string, frame int) ([]dap.DebugScope, error) {
	dbg.lastDebugID, dbg.lastFrame = id, frame
	return dbg.scopes, nil
}
func (dbg *covACDebugger) DebugVariables(id string, ref int) ([]dap.DebugVariable, error) {
	dbg.lastDebugID, dbg.lastRef = id, ref
	return dbg.variables, nil
}
func (dbg *covACDebugger) DebugEvaluate(id, expression string, frame int, _ string) (dap.EvaluateResult, error) {
	dbg.lastDebugID, dbg.lastExpr, dbg.lastFrame = id, expression, frame
	return dbg.eval, nil
}
func (dbg *covACDebugger) DebugStep(id, action string, thread int) error {
	dbg.lastDebugID, dbg.lastStep, dbg.lastThread = id, action, thread
	return nil
}
func (dbg *covACDebugger) StopDebug(id string) error {
	dbg.stopped = id
	return nil
}
func (dbg *covACDebugger) SetBreakpoints(_ string, path string, breakpoints []dap.Breakpoint) ([]dap.BreakpointState, error) {
	dbg.lastPath, dbg.lastBreakpoints = path, breakpoints
	return dbg.states, nil
}

func TestCovACDebug(t *testing.T) {
	ctx := context.Background()
	dbg := &covACDebugger{
		sessions:  []dap.DebugSessionInfo{{ID: "dbg-1"}},
		threads:   []dap.DebugThread{{ID: 1, Name: "main"}},
		frames:    []dap.DebugFrame{{ID: 2, Name: "main.main"}},
		scopes:    []dap.DebugScope{{Name: "Locals", VariablesReference: 3}},
		variables: []dap.DebugVariable{{Name: "x", Value: "1"}},
		eval:      dap.EvaluateResult{Result: "42"},
		states:    []dap.BreakpointState{{Line: 5, Verified: true}},
	}
	list, err := Debug(ctx, dbg, "sess", DebugRequest{Action: "list"})
	if err != nil || len(list.([]dap.DebugSessionInfo)) != 1 {
		t.Fatalf("list = %v %v", list, err)
	}
	breakpoints, err := Debug(ctx, dbg, "sess", DebugRequest{Action: "breakpoints", Path: "main.go", Breakpoints: []dap.Breakpoint{{Line: 5}}})
	if err != nil || len(breakpoints.([]dap.BreakpointState)) != 1 || dbg.lastPath != "main.go" {
		t.Fatalf("breakpoints = %v %v path=%q", breakpoints, err, dbg.lastPath)
	}
	if _, err := Debug(ctx, dbg, "sess", DebugRequest{Action: "threads", DebugID: "other"}); err == nil || !strings.Contains(err.Error(), "outside this project") {
		t.Fatalf("foreign debug session = %v", err)
	}
	threads, err := Debug(ctx, dbg, "sess", DebugRequest{Action: "threads", DebugID: "dbg-1"})
	if err != nil || len(threads.([]dap.DebugThread)) != 1 {
		t.Fatalf("threads = %v %v", threads, err)
	}
	if _, err := Debug(ctx, dbg, "sess", DebugRequest{Action: "stack", DebugID: "dbg-1", ThreadID: 7}); err != nil || dbg.lastThread != 7 {
		t.Fatalf("stack thread = %d err=%v", dbg.lastThread, err)
	}
	if _, err := Debug(ctx, dbg, "sess", DebugRequest{Action: "scopes", DebugID: "dbg-1", FrameID: 8}); err != nil || dbg.lastFrame != 8 {
		t.Fatalf("scopes frame = %d err=%v", dbg.lastFrame, err)
	}
	if _, err := Debug(ctx, dbg, "sess", DebugRequest{Action: "variables", DebugID: "dbg-1", Reference: 9}); err != nil || dbg.lastRef != 9 {
		t.Fatalf("variables ref = %d err=%v", dbg.lastRef, err)
	}
	evaluated, err := Debug(ctx, dbg, "sess", DebugRequest{Action: "evaluate", DebugID: "dbg-1", Expression: "x+1", FrameID: 4})
	if err != nil || evaluated.(dap.EvaluateResult).Result != "42" || dbg.lastExpr != "x+1" || dbg.lastFrame != 4 {
		t.Fatalf("evaluate = %v %v expr=%q", evaluated, err, dbg.lastExpr)
	}
	stopped, err := Debug(ctx, dbg, "sess", DebugRequest{Action: "stop", DebugID: "dbg-1"})
	if err != nil || stopped.(map[string]bool)["ok"] != true || dbg.stopped != "dbg-1" {
		t.Fatalf("stop = %v %v stopped=%q", stopped, err, dbg.stopped)
	}
	for _, action := range []string{"continue", "pause", "next", "stepIn", "stepOut"} {
		result, err := Debug(ctx, dbg, "sess", DebugRequest{Action: action, DebugID: "dbg-1", ThreadID: 3})
		if err != nil || result.(map[string]bool)["ok"] != true || dbg.lastStep != action || dbg.lastThread != 3 {
			t.Fatalf("step %s = %v %v step=%q", action, result, err, dbg.lastStep)
		}
	}
	if _, err := Debug(ctx, dbg, "sess", DebugRequest{Action: "explode", DebugID: "dbg-1"}); err == nil || !strings.Contains(err.Error(), "unsupported debug action") {
		t.Fatalf("unknown action = %v", err)
	}
	dbg.listErr = errors.New("no debugger")
	if _, err := Debug(ctx, dbg, "sess", DebugRequest{Action: "list"}); err == nil || !strings.Contains(err.Error(), "no debugger") {
		t.Fatalf("list error = %v", err)
	}
	// Directory resolves the per-user agent-control folder.
	dir, err := Directory()
	if err != nil || !strings.Contains(dir, "agent-control") {
		t.Fatalf("Directory = %q %v", dir, err)
	}
}
