package client

// Behavioral round-trip tests of the session surface (OpenFolder, Invoke, Browse, reconnect)
// against a manager connected through the fake ssh of fakeshell_test.go. The helper is the
// real remotessh.Serve running in a child process, so documents, breakpoints, trust and run
// configurations make a real round trip; only the ssh transport is faked.

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

// writeTestFile creates one file of the fake project.
func writeTestFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeTestProject creates a minimal Go project in a fresh temp dir.
func writeTestProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.23\n")
	writeTestFile(t, root, "main.go", "package main\n\nfunc main() {}\n")
	return root
}

// eventLog collects emitted event names, safe for the helper's goroutines.
type eventLog struct {
	mu    sync.Mutex
	names []string
}

func (l *eventLog) emit(name string, _ any) {
	l.mu.Lock()
	l.names = append(l.names, name)
	l.mu.Unlock()
}

func (l *eventLog) contains(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.names, name)
}

// sessionField reads one field of a connection's session under the manager lock.
func sessionField(m *Manager, id, sid string, read func(*remoteSession) any) any {
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.conns[id]; current != nil {
		if s := current.sessions[sid]; s != nil {
			return read(s)
		}
	}
	return nil
}

func TestOpenFolderInvokeAndSaveRoundTrip(t *testing.T) {
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	m.Store = NewStore(t.TempDir())
	emitted := &eventLog{}
	m.emit = emitted.emit
	result := fakeConnect(t, m, fakeProfile())
	id := result.Status.ConnectionID
	ctx := t.Context()
	root := writeTestProject(t)

	opened, err := m.OpenFolder(ctx, id, root)
	if err != nil {
		t.Fatalf("OpenFolder: %v\nlogs:\n%s", err, m.Logs(id))
	}
	sid, _ := opened["id"].(string)
	if !strings.HasPrefix(sid, SessionPrefix+id+"~") {
		t.Fatalf("session id = %q, want the desktop prefix", sid)
	}
	project, _ := opened["project"].(map[string]any)
	realPath, _ := project["realPath"].(string)
	if realPath == "" {
		t.Fatalf("project = %v", project)
	}

	// The open is recorded in the recents and published as a state event.
	recents, err := m.Store.Recents()
	if err != nil || len(recents) != 1 || recents[0].ProfileID != "p1" || recents[0].Root != realPath {
		t.Fatalf("recents = %+v, %v", recents, err)
	}
	if !emitted.contains("remote-ssh:state") {
		t.Fatal("no state event emitted for the open folder")
	}

	// The same root reopens the same desktop session; another root gets its own.
	again, err := m.OpenFolder(ctx, id, root)
	if err != nil || again["id"] != sid {
		t.Fatalf("reopen = %v, %v", again["id"], err)
	}
	other, err := m.OpenFolder(ctx, id, t.TempDir())
	if err != nil || other["id"] == sid {
		t.Fatalf("other root = %v, %v", other["id"], err)
	}

	f := invokeFixture{m: m, id: id, sid: sid, root: root, realPath: realPath, ctx: ctx}
	checkInvokeBrowse(t, f)
	checkInvokeDocumentRoundTrip(t, f)
	checkInvokeTrust(t, f)
	checkInvokeDesktopStores(t, f)
	// CloseSession closes the session; later calls are refused.
	if _, err := m.Invoke(ctx, "CloseSession", []any{sid}); err != nil {
		t.Fatalf("CloseSession: %v", err)
	}
	if _, err := m.Invoke(ctx, "OpenDocument", []any{sid, "main.go"}); err == nil {
		t.Fatal("call on a closed session succeeded")
	} else {
		apiErr := requireCode(t, err, CodeDisconnected)
		if !strings.Contains(apiErr.Message, "Reopen the folder") {
			t.Fatalf("message = %q", apiErr.Message)
		}
	}

	// The log report names the client, the platform and the helper.
	report := m.LogReport(id)
	for _, want := range []string{"adOmnia Remote SSH log", "ssh: OpenSSH_9.6p1", "server: Linux amd64", "helper: " + fakeHelperVersion, "state: ready"} {
		if !strings.Contains(report, want) {
			t.Errorf("report misses %q:\n%s", want, report)
		}
	}
}

// invokeFixture is one open remote folder shared by the round-trip checks below.
type invokeFixture struct {
	m                       *Manager
	id, sid, root, realPath string
	ctx                     context.Context
}

// checkInvokeBrowse lists the project and refuses unknown connections and missing paths.
func checkInvokeBrowse(t *testing.T, f invokeFixture) {
	t.Helper()
	m, id, root, ctx := f.m, f.id, f.root, f.ctx
	// Browse lists the project; an unknown connection is refused.
	listing, err := m.Browse(ctx, id, root, 0, 10)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	found := false
	for _, entry := range listing.Entries {
		if entry.Name == "main.go" {
			found = true
		}
	}
	if !found {
		t.Fatalf("listing = %+v, want main.go", listing)
	}
	if _, err := m.Browse(ctx, "missing", root, 0, 10); err == nil {
		t.Fatal("Browse on an unknown connection succeeded")
	} else {
		requireCode(t, err, CodeDisconnected)
	}
	if _, err := m.OpenFolder(ctx, "missing", root); err == nil {
		t.Fatal("OpenFolder on an unknown connection succeeded")
	} else {
		requireCode(t, err, CodeDisconnected)
	}
	if _, err := m.OpenFolder(ctx, id, filepath.Join(root, "no-such-dir")); err == nil {
		t.Fatal("OpenFolder on a missing path succeeded")
	}
}

// checkInvokeDocumentRoundTrip opens, saves, checks and closes a document through the helper.
func checkInvokeDocumentRoundTrip(t *testing.T, f invokeFixture) {
	t.Helper()
	m, id, sid, root, ctx := f.m, f.id, f.sid, f.root, f.ctx
	// OpenDocument returns the content with desktop ids and a file:// URI rewritten.
	doc, err := m.Invoke(ctx, "OpenDocument", []any{sid, "main.go"})
	if err != nil {
		t.Fatalf("OpenDocument: %v", err)
	}
	d := doc.(map[string]any)
	document := d["document"].(map[string]any)
	docID := document["id"].(string)
	if !strings.HasPrefix(document["uri"].(string), URIScheme+id) {
		t.Fatalf("uri = %q", document["uri"])
	}
	if d["content"] != "package main\n\nfunc main() {}\n" {
		t.Fatalf("content = %q", d["content"])
	}
	token := d["diskToken"].(string)

	// Opening the same file again keeps the known document id.
	doc2, err := m.Invoke(ctx, "OpenDocument", []any{sid, "main.go"})
	if err != nil {
		t.Fatal(err)
	}
	if doc2.(map[string]any)["document"].(map[string]any)["id"] != docID {
		t.Fatal("reopening a document changed its desktop id")
	}

	// SaveDocument: the helper answers contentAsSent, the desktop puts the sent content back.
	saved, err := m.Invoke(ctx, "SaveDocument", []any{sid, docID, "package main\n\n// edited\n", token, false})
	if err != nil {
		t.Fatalf("SaveDocument: %v", err)
	}
	s := saved.(map[string]any)
	if _, ok := s["contentAsSent"]; ok {
		t.Fatal("contentAsSent leaked to the caller")
	}
	if s["content"] != "package main\n\n// edited\n" {
		t.Fatalf("saved content = %q", s["content"])
	}
	if data, _ := os.ReadFile(filepath.Join(root, "main.go")); string(data) != "package main\n\n// edited\n" {
		t.Fatalf("file on disk = %q", data)
	}
	newToken := s["diskToken"].(string)

	// An external change makes the old token stale: the save is refused, never overwritten.
	writeTestFile(t, root, "main.go", "package main\n\n// external\n")
	if _, err := m.Invoke(ctx, "SaveDocument", []any{sid, docID, "lost", newToken, false}); err == nil {
		t.Fatal("stale save accepted")
	} else if !strings.Contains(err.Error(), "modified externally") {
		t.Fatalf("stale save err = %v", err)
	}
	state, err := m.Invoke(ctx, "CheckDocument", []any{sid, docID, newToken})
	if err != nil {
		t.Fatal(err)
	}
	if state.(map[string]any)["changed"] != true {
		t.Fatalf("CheckDocument = %v", state)
	}

	// CloseDocument forgets the document on the desktop.
	if _, err := m.Invoke(ctx, "CloseDocument", []any{sid, docID}); err != nil {
		t.Fatal(err)
	}
	if remaining := sessionField(m, id, sid, func(s *remoteSession) any { return len(s.docs) }); remaining != 0 {
		t.Fatalf("docs after close = %v", remaining)
	}
}

// checkInvokeTrust persists the trust and pushes it to a reopened session.
func checkInvokeTrust(t *testing.T, f invokeFixture) {
	t.Helper()
	m, id, sid, root, realPath, ctx := f.m, f.id, f.sid, f.root, f.realPath, f.ctx
	// SetToolAuthorization persists the trust on the desktop and marks the session.
	if _, err := m.Invoke(ctx, "SetToolAuthorization", []any{sid, true}); err != nil {
		t.Fatalf("SetToolAuthorization: %v", err)
	}
	if !m.Store.Trusted(id, realPath) {
		t.Fatal("trust not persisted")
	}
	if trusted := sessionField(m, id, sid, func(s *remoteSession) any { return s.trusted }); trusted != true {
		t.Fatal("session not marked trusted")
	}

	// Reopening the trusted root pushes the authorization to the helper session.
	reopened, err := m.OpenFolder(ctx, id, root)
	if err != nil {
		t.Fatal(err)
	}
	authorization, _ := reopened["project"].(map[string]any)["authorization"].(string)
	if authorization != "tooling-permitted" {
		t.Fatalf("authorization = %q, want tooling-permitted", authorization)
	}
}

// checkInvokeDesktopStores saves breakpoints and run configurations on the desktop, secrets redacted.
func checkInvokeDesktopStores(t *testing.T, f invokeFixture) {
	t.Helper()
	m, id, sid, realPath, ctx := f.m, f.id, f.sid, f.realPath, f.ctx
	// Breakpoints are saved on the desktop for the next helper.
	if _, err := m.Invoke(ctx, "SetBreakpoints", []any{sid, "main.go", []any{1}}); err != nil {
		t.Fatalf("SetBreakpoints: %v", err)
	}
	breakpoints, err := m.Store.Breakpoints(id, realPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := breakpoints.Files["main.go"]; !ok {
		t.Fatalf("breakpoints = %+v", breakpoints)
	}

	// Run configurations round trip through the desktop store, secrets redacted.
	config := map[string]any{
		"name": "my-run", "kind": "package", "target": ".",
		"environment": []any{
			map[string]any{"key": "VISIBLE", "value": "yes"},
			map[string]any{"key": "TOKEN", "value": "secret-value", "secret": true},
		},
	}
	if _, err := m.Invoke(ctx, "SaveRunConfiguration", []any{sid, config}); err != nil {
		t.Fatalf("SaveRunConfiguration: %v", err)
	}
	stored, err := m.Store.RunConfigurations(id, realPath)
	if err != nil || len(stored) != 1 || stored[0]["name"] != "my-run" {
		t.Fatalf("stored configurations = %v, %v", stored, err)
	}
	raw, err := os.ReadFile(filepath.Join(m.Store.dir, "run-configurations.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret-value") {
		t.Fatalf("secret value reached the desktop store: %s", raw)
	}
	listed, err := m.Invoke(ctx, "ListRunConfigurations", []any{sid})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.([]any)) != 1 {
		t.Fatalf("listed configurations = %v", listed)
	}
}

func TestInvokeRefusesDeadResourcesAndUnknownSessions(t *testing.T) {
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	result := fakeConnect(t, m, fakeProfile())
	id := result.Status.ConnectionID
	ctx := t.Context()
	opened, err := m.OpenFolder(ctx, id, writeTestProject(t))
	if err != nil {
		t.Fatal(err)
	}
	sid := opened["id"].(string)

	// A terminal or run id that ended with its connection answers per method.
	dead := sid + "~term9"
	for _, test := range []struct {
		method   string
		wantCode string
		wantPart string
	}{
		{"CloseTerminal", "", ""},
		{"ForgetRun", "", ""},
		{"StopRun", "", ""},
		{"StopDebug", "", ""},
		{"RestartRun", CodeDisconnected, "run ended"},
		{"WriteRunInput", CodeDisconnected, "run ended"},
		{"GetTestRun", CodeDisconnected, "run ended"},
		{"GetTestOutput", CodeDisconnected, "run ended"},
		{"DebugEvaluate", CodeDisconnected, "debug session ended"},
		{"DebugStep", CodeDisconnected, "debug session ended"},
		{"ListDirectory", CodeDisconnected, "terminal ended"},
	} {
		_, err := m.Invoke(ctx, test.method, []any{dead})
		if test.wantCode == "" {
			if err != nil {
				t.Errorf("%s on a dead resource: %v, want no error (already gone)", test.method, err)
			}
			continue
		}
		apiErr := requireCode(t, err, test.wantCode)
		if !strings.Contains(apiErr.Message, test.wantPart) {
			t.Errorf("%s message = %q, want it to contain %q", test.method, apiErr.Message, test.wantPart)
		}
	}

	// An unknown session id is refused before anything reaches the wire.
	_, err = m.Invoke(ctx, "ListDirectory", []any{SessionPrefix + id + "~nope", "", false})
	apiErr := requireCode(t, err, CodeDisconnected)
	if !strings.Contains(apiErr.Message, "Reopen the folder") {
		t.Fatalf("message = %q", apiErr.Message)
	}

	// The session can travel in a request map, and no args means not a remote session.
	job, err := m.Invoke(ctx, "StartProjectSearch", []any{map[string]any{"sessionId": sid, "pattern": "main", "regex": false, "include": []any{}, "exclude": []any{}}})
	if err != nil {
		t.Fatalf("StartProjectSearch with a request map: %v", err)
	}
	if job.(map[string]any)["id"] == nil {
		t.Fatalf("search job = %v", job)
	}
	active, err := m.Invoke(ctx, "HasActiveRuns", []any{sid})
	if err != nil || active != false {
		t.Fatalf("HasActiveRuns = %v, %v", active, err)
	}
	if _, err := m.Invoke(ctx, "ListSessions", []any{}); err == nil {
		t.Fatal("call without a session argument succeeded")
	} else {
		requireCode(t, err, CodeUnsupported)
	}

	// RepoGit operations are allowlisted before the wire.
	if _, err := m.Invoke(ctx, "RepoGit", []any{sid, "repo", "NotAnOperation"}); err == nil {
		t.Fatal("unlisted RepoGit operation succeeded")
	} else {
		apiErr := requireCode(t, err, CodeUnsupported)
		if !strings.Contains(apiErr.Message, "NotAnOperation") {
			t.Fatalf("message = %q", apiErr.Message)
		}
	}
	if _, err := m.Invoke(ctx, "RepoGit", []any{sid, "repo"}); err == nil {
		t.Fatal("RepoGit without an operation succeeded")
	} else {
		apiErr := requireCode(t, err, CodeUnsupported)
		if !strings.Contains(apiErr.Message, "This Git operation") {
			t.Fatalf("message = %q", apiErr.Message)
		}
	}
}

// TestForwardEventTracksRunsTerminalsAndWork feeds helper events through the manager's event
// path and checks the desktop-side bookkeeping and id rewriting.
func TestForwardEventTracksRunsTerminalsAndWork(t *testing.T) {
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	result := fakeConnect(t, m, fakeProfile())
	id := result.Status.ConnectionID
	ctx := t.Context()
	opened, err := m.OpenFolder(ctx, id, writeTestProject(t))
	if err != nil {
		t.Fatal(err)
	}
	sid := opened["id"].(string)

	m.mu.Lock()
	session := m.conns[id].sessions[sid]
	remoteID := session.remoteID
	generation := m.conns[id].conn.generation
	m.mu.Unlock()

	events := make(chan map[string]any, 256)
	m.emit = func(name string, payload any) {
		if name != "code-studio:event" {
			return
		}
		if event, ok := payload.(map[string]any); ok {
			events <- event
		}
	}
	send := func(payload string) {
		m.forwardEvent(id, generation, protocol.Frame{Payload: jsontext.Value(payload)})
	}
	next := func(wantType string) map[string]any {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case event := <-events:
				if event["type"] == wantType {
					return event
				}
			default:
				time.Sleep(5 * time.Millisecond)
			}
		}
		t.Fatalf("event %s not emitted", wantType)
		return nil
	}

	// run.started gives the run its desktop id and rewrites the event ids.
	send(`{"type":"run.started","sessionId":"` + remoteID + `","resourceId":"run1","payload":{"id":"run1","status":"running"}}`)
	event := next("run.started")
	if event["sessionId"] != sid || event["resourceId"] != sid+"~run1" {
		t.Fatalf("event ids = %v %v", event["sessionId"], event["resourceId"])
	}
	if mapped := sessionField(m, id, sid, func(s *remoteSession) any { return s.runs[sid+"~run1"] }); mapped != "run1" {
		t.Fatalf("run mapping = %v", mapped)
	}
	if kind := sessionField(m, id, sid, func(s *remoteSession) any { return s.work["run1"].kind }); kind != "run.started" {
		t.Fatalf("work kind = %v", kind)
	}

	// Terminal opens and exits are tracked; an exit of an unknown terminal is ignored.
	send(`{"type":"terminal.opened","sessionId":"` + remoteID + `","resourceId":"term1","payload":{"id":"term1"}}`)
	if event := next("terminal.opened"); event["resourceId"] != sid+"~term1" {
		t.Fatalf("terminal event resourceId = %v", event["resourceId"])
	}
	send(`{"type":"terminal.exited","sessionId":"` + remoteID + `","resourceId":"term1","payload":{"id":"term1","status":"exited"}}`)
	next("terminal.exited")
	if exited := sessionField(m, id, sid, func(s *remoteSession) any { return s.terminals[sid+"~term1"].exited }); exited != true {
		t.Fatal("terminal exit not recorded")
	}
	send(`{"type":"terminal.exited","sessionId":"` + remoteID + `","resourceId":"termX","payload":{"id":"termX"}}`)
	next("terminal.exited")
	if unknown := sessionField(m, id, sid, func(s *remoteSession) any {
		_, ok := s.terminals[sid+"~termX"]
		return ok
	}); unknown == true {
		t.Fatal("exit of an unknown terminal was recorded")
	}

	// A running test run keeps partial results; a terminated debug session ends its work.
	send(`{"type":"tests.updated","sessionId":"` + remoteID + `","resourceId":"tr1","payload":{"status":"running","results":[1,2]}}`)
	next("tests.updated")
	if partial := sessionField(m, id, sid, func(s *remoteSession) any { return s.work["tests:tr1"].state["partial"] }); partial != true {
		t.Fatalf("tests work = %v", partial)
	}
	send(`{"type":"debug.state","sessionId":"` + remoteID + `","resourceId":"dbg1","payload":{"state":"started"}}`)
	next("debug.state")
	send(`{"type":"debug.state","sessionId":"` + remoteID + `","resourceId":"dbg1","payload":{"state":"terminated"}}`)
	next("debug.state")
	if alive := sessionField(m, id, sid, func(s *remoteSession) any {
		_, ok := s.work["dbg1"]
		return ok
	}); alive == true {
		t.Fatal("terminated debug session still tracked")
	}

	// run.finished ends the run's work.
	send(`{"type":"run.finished","sessionId":"` + remoteID + `","resourceId":"run1","payload":{"id":"run1","status":"finished"}}`)
	next("run.finished")
	if alive := sessionField(m, id, sid, func(s *remoteSession) any {
		_, ok := s.work["run1"]
		return ok
	}); alive == true {
		t.Fatal("finished run still tracked as work")
	}

	// An lsp.status without a language is ignored.
	send(`{"type":"lsp.status","sessionId":"` + remoteID + `","resourceId":"","payload":{"state":"running"}}`)
	next("lsp.status")
	if servers := sessionField(m, id, sid, func(s *remoteSession) any { return len(s.servers) }); servers != 0 {
		t.Fatalf("servers = %v", servers)
	}

	// Lists are rewritten element by element; scalars pass through untouched.
	send(`{"type":"custom.event","sessionId":"` + remoteID + `","resourceId":"","payload":{"items":["` + remoteID + `",42],"flag":true}}`)
	event = next("custom.event")
	payload := event["payload"].(map[string]any)
	items := payload["items"].([]any)
	if items[0] != sid || items[1] != float64(42) || payload["flag"] != true {
		t.Fatalf("payload = %v", payload)
	}
}

// TestReconnectRemapsDocumentsAndRestoresState kills the helper and checks that the desktop
// session, its documents, breakpoints and run configurations survive onto the new helper.
func TestReconnectRemapsDocumentsAndRestoresState(t *testing.T) {
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	m.Store = NewStore(t.TempDir())
	result := fakeConnect(t, m, fakeProfile())
	id := result.Status.ConnectionID
	ctx := t.Context()
	root := writeTestProject(t)

	opened, err := m.OpenFolder(ctx, id, root)
	if err != nil {
		t.Fatal(err)
	}
	sid := opened["id"].(string)
	realPath := opened["project"].(map[string]any)["realPath"].(string)

	doc, err := m.Invoke(ctx, "OpenDocument", []any{sid, "main.go"})
	if err != nil {
		t.Fatal(err)
	}
	d := doc.(map[string]any)
	docID := d["document"].(map[string]any)["id"].(string)
	token := d["diskToken"].(string)

	// State that must survive the reconnect: a run configuration and breakpoints.
	if _, err := m.Invoke(ctx, "SaveRunConfiguration", []any{sid, map[string]any{"name": "my-run", "kind": "package", "target": "."}}); err != nil {
		t.Fatalf("SaveRunConfiguration: %v", err)
	}
	if _, err := m.Invoke(ctx, "SetBreakpoints", []any{sid, "main.go", []any{1}}); err != nil {
		t.Fatalf("SetBreakpoints: %v", err)
	}

	// Documents the event flow would have registered: an external one and one whose file is
	// gone. The helper refuses both on reopen (an arbitrary path is not an SDK or module
	// cache root, and the file is missing), so both keep their old mapping; the successful
	// remap of main.go above proves the update branch.
	outside := t.TempDir()
	writeTestFile(t, outside, "ext.go", "package ext\n")
	m.mu.Lock()
	session := m.conns[id].sessions[sid]
	session.docs["desktop-ext"] = remoteDocument{path: filepath.Join(outside, "ext.go"), remoteID: "ext-remote", external: true}
	session.docs["desktop-gone"] = remoteDocument{path: "gone/missing.go", remoteID: "gone-remote"}
	conn := m.conns[id].conn
	m.mu.Unlock()

	conn.kill()
	<-conn.Done()
	deadline := time.Now().Add(5 * time.Second)
	for m.status(id).State != StateFailed && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if m.status(id).State != StateFailed {
		t.Fatal("connection did not fail after the helper died")
	}

	reconnected, err := m.Reconnect(ctx, id)
	if err != nil {
		t.Fatalf("Reconnect: %v\nlogs:\n%s", err, m.Logs(id))
	}
	if reconnected.Status.State != StateReady || reconnected.Status.ConnectionID != id {
		t.Fatalf("reconnected = %+v", reconnected)
	}

	// The same desktop session and document ids still work against the new helper.
	if got := m.SessionRoot(sid); got != realPath {
		t.Fatalf("SessionRoot = %q, want %q", got, realPath)
	}
	saved, err := m.Invoke(ctx, "SaveDocument", []any{sid, docID, "package main\n\n// after reconnect\n", token, false})
	if err != nil {
		t.Fatalf("save after reconnect: %v", err)
	}
	if saved.(map[string]any)["document"].(map[string]any)["id"] != docID {
		t.Fatal("document id changed across the reconnect")
	}
	if data, _ := os.ReadFile(filepath.Join(root, "main.go")); !strings.Contains(string(data), "after reconnect") {
		t.Fatalf("file = %q", data)
	}

	// The refused reopens keep their old mappings; main.go's successful remap is proven by
	// the save above, which used the pre-reconnect document id.
	ext := sessionField(m, id, sid, func(s *remoteSession) any { return s.docs["desktop-ext"] })
	if extDoc, ok := ext.(remoteDocument); !ok || extDoc.remoteID != "ext-remote" || !extDoc.external {
		t.Fatalf("external document = %+v", ext)
	}
	gone := sessionField(m, id, sid, func(s *remoteSession) any { return s.docs["desktop-gone"] })
	if goneDoc, ok := gone.(remoteDocument); !ok || goneDoc.remoteID != "gone-remote" {
		t.Fatalf("gone document = %+v", gone)
	}
	// main.go's document was remapped to the new helper's id under the same desktop id.
	remapped := sessionField(m, id, sid, func(s *remoteSession) any { return s.docs[docID] })
	if doc, ok := remapped.(remoteDocument); !ok || doc.remoteID == "" || doc.path != "main.go" {
		t.Fatalf("remapped document = %+v", remapped)
	}

	// The run configuration and the breakpoints were restored onto the new helper.
	listed, err := m.Invoke(ctx, "ListRunConfigurations", []any{sid})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range listed.([]any) {
		if item.(map[string]any)["name"] == "my-run" {
			found = true
		}
	}
	if !found {
		t.Fatalf("run configurations after reconnect = %v", listed)
	}
	breakpoints, err := m.Invoke(ctx, "ListBreakpoints", []any{sid})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mustJSON(t, breakpoints)), "main.go") {
		t.Fatalf("breakpoints after reconnect = %v", breakpoints)
	}
}

func TestStoreFailuresAreLoggedAndReturned(t *testing.T) {
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	storeDir := t.TempDir()
	m.Store = NewStore(storeDir)
	result := fakeConnect(t, m, fakeProfile())
	id := result.Status.ConnectionID
	ctx := t.Context()
	root := writeTestProject(t)

	// Corrupt stores: every read fails with a JSON error.
	writeTestFile(t, storeDir, "run-configurations.json", "{not json")
	writeTestFile(t, storeDir, "breakpoints.json", "{not json")

	// Opening still succeeds; the restore failures are logged, not returned.
	opened, err := m.OpenFolder(ctx, id, root)
	if err != nil {
		t.Fatalf("OpenFolder: %v", err)
	}
	sid := opened["id"].(string)
	logs := m.Logs(id)
	if !strings.Contains(logs, "run configurations not restored") {
		t.Fatalf("logs miss the run configurations failure:\n%s", logs)
	}
	if !strings.Contains(logs, "breakpoints not restored") {
		t.Fatalf("logs miss the breakpoints failure:\n%s", logs)
	}

	// Saving breakpoints logs the store failure but answers the call.
	if _, err := m.Invoke(ctx, "SetBreakpoints", []any{sid, "main.go", []any{1}}); err != nil {
		t.Fatalf("SetBreakpoints: %v", err)
	}
	if !strings.Contains(m.Logs(id), "breakpoints not saved") {
		t.Fatalf("logs miss the breakpoint save failure:\n%s", m.Logs(id))
	}

	// Saving a run configuration returns the store error to the caller.
	if _, err := m.Invoke(ctx, "SaveRunConfiguration", []any{sid, map[string]any{"name": "x", "kind": "package", "target": "."}}); err == nil {
		t.Fatal("store error not returned")
	}
}

func TestRedactSecretsEmptiesOnlySecretValues(t *testing.T) {
	entries := []any{
		map[string]any{"key": "A", "value": "visible"},
		map[string]any{"key": "B", "value": "hidden", "secret": true},
		"not-an-entry",
		42,
	}
	redactSecrets(entries)
	if entries[0].(map[string]any)["value"] != "visible" {
		t.Fatal("plain value redacted")
	}
	if entries[1].(map[string]any)["value"] != "" {
		t.Fatal("secret value kept")
	}
	// Odd shapes never panic.
	redactSecrets(nil)
	redactSecrets("nope")
	redactSecrets([]any{nil})
}

func TestNoteStartedMapsRunIdsPerMethod(t *testing.T) {
	s := &remoteSession{runs: map[string]string{}}
	s.noteStarted("sess", "StartRun", map[string]any{"id": "r1"})
	s.noteStarted("sess", "StartTests", map[string]any{"runId": "t1"})
	s.noteStarted("sess", "StartDebug", map[string]any{"id": "d1"})
	if s.runs["sess~r1"] != "r1" || s.runs["sess~t1"] != "t1" || s.runs["sess~d1"] != "d1" {
		t.Fatalf("runs = %v", s.runs)
	}
	// Methods that start nothing, answers without the id, and non-map answers record nothing.
	s.noteStarted("sess", "ListDirectory", map[string]any{"id": "x"})
	s.noteStarted("sess", "StartRun", map[string]any{})
	s.noteStarted("sess", "StartRun", "not-a-map")
	s.noteRun("sess", "")
	if len(s.runs) != 3 {
		t.Fatalf("runs = %v", s.runs)
	}
}

func TestRewriteContainersAndURIs(t *testing.T) {
	ids := map[string]string{"remote-1": "ssh~c1~s1"}
	// Lists are rewritten element by element; scalars pass through.
	out := rewrite([]any{"remote-1", 42, true, nil}, "c1", ids, true).([]any)
	if out[0] != "ssh~c1~s1" || out[1] != 42 || out[2] != true || out[3] != nil {
		t.Fatalf("rewrite list = %v", out)
	}
	// URI fields without a known prefix are left alone in both directions; content and
	// data keys are never touched.
	in := map[string]any{"uri": "https://example.test/x", "data": "file:///untouched", "content": "remote-1"}
	outMap := rewrite(in, "c1", ids, true).(map[string]any)
	if outMap["uri"] != "https://example.test/x" || outMap["data"] != "file:///untouched" || outMap["content"] != "remote-1" {
		t.Fatalf("rewrite map = %v", outMap)
	}
	if back := rewrite(map[string]any{"uri": "file:///x"}, "c1", ids, false).(map[string]any); back["uri"] != "file:///x" {
		t.Fatalf("toRemote uri = %v", back["uri"])
	}
	if back := rewrite(map[string]any{"uri": URIScheme + "c1/x"}, "c1", ids, false).(map[string]any); back["uri"] != "file:///x" {
		t.Fatalf("toRemote desktop uri = %v", back["uri"])
	}
}

// mustJSON marshals a value for string assertions.
func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
