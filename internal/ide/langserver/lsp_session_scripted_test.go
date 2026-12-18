package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/resources"
)

// eventRecorder collects the events the manager publishes.
type eventRecorder struct {
	mu     sync.Mutex
	events map[string][]any
}

func recordEvents(manager *LSPManager) *eventRecorder {
	recorder := &eventRecorder{events: map[string][]any{}}
	manager.SetEmitter(func(eventType string, _ SessionID, _ string, payload any) {
		recorder.mu.Lock()
		recorder.events[eventType] = append(recorder.events[eventType], payload)
		recorder.mu.Unlock()
	})
	return recorder
}

func (r *eventRecorder) wait(t *testing.T, eventType string) any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		events := r.events[eventType]
		r.mu.Unlock()
		if len(events) > 0 {
			return events[len(events)-1]
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("event %s never published", eventType)
	return nil
}

func TestServerNotificationsReachTheUI(t *testing.T) {
	repaired := make(chan string, 4)
	h := newServerHarness(t, lsp.ServerSpec{DiagnosticsRepair: func(uri string, diagnostics []lsp.Diagnostic) (lsp.DiagnosticsRepair, bool) {
		return lsp.DiagnosticsRepair{Key: "project", Command: "java.project.repair", Arguments: []any{uri}}, len(diagnostics) > 0
	}})
	events := recordEvents(h.manager)
	_, path := h.open(t, "main.go", mainSource)
	uri := lsp.FileURI(path)
	h.server.handle("workspace/executeCommand", func(params jsonv1.RawMessage) (any, error) {
		var request struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal(params, &request) // an empty command fails the check below
		repaired <- request.Command
		return nil, nil
	})

	notify := func(method string, params any) {
		if err := h.server.conn.Notify(method, params); err != nil {
			t.Fatal(err)
		}
	}
	notify("textDocument/publishDiagnostics", lsp.PublishDiagnosticsParams{URI: uri, Diagnostics: []lsp.Diagnostic{
		{Range: lspRange(3, 1, 3, 5), Severity: 1, Message: "boom", Code: jsonv1.RawMessage(`"E1"`)},
	}})
	report, ok := events.wait(t, "lsp.diagnostics").(DiagnosticsReport)
	if !ok || report.RelativePath != "main.go" || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "E1" {
		t.Fatalf("report = %+v", report)
	}
	select {
	case command := <-repaired:
		if command != "java.project.repair" {
			t.Fatalf("repair command = %q", command)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the diagnostics repair never ran")
	}

	notify("window/showMessage", LanguageServerMessage{Type: 1, Message: "fatal config"})
	if message, ok := events.wait(t, "lsp.message").(LanguageServerMessage); !ok || message.Message != "fatal config" {
		t.Fatalf("message = %+v", message)
	}
	notify("window/logMessage", LanguageServerMessage{Type: 4, Message: "just a log line"})
	notify("$/progress", map[string]any{"token": "load", "value": map[string]any{"kind": "begin", "title": "Loading", "percentage": 10}})
	progress, ok := events.wait(t, "lsp.progress").(LanguageServerProgress)
	if !ok || progress.Token != "load" || progress.Title != "Loading" || progress.Percentage == nil || *progress.Percentage != 10 {
		t.Fatalf("progress = %+v", progress)
	}
	notify("$/progress", map[string]any{"token": "x", "value": map[string]any{}})
	notify("textDocument/publishDiagnostics", "not an object")
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(strings.Join(h.manager.Log(h.session.ID, goID), "\n"), "just a log line") {
		if time.Now().After(deadline) {
			t.Fatalf("log message missing: %v", h.manager.Log(h.session.ID, goID))
		}
		time.Sleep(5 * time.Millisecond)
	}

	// A process that is no longer current is ignored.
	stale := &lspHandler{manager: h.manager, session: h.state, process: &serverProcess{}}
	stale.HandleNotification("window/showMessage", jsonv1.RawMessage(`{"type":1,"message":"stale"}`))
	events.mu.Lock()
	defer events.mu.Unlock()
	for _, event := range events.events["lsp.message"] {
		if event.(LanguageServerMessage).Message == "stale" {
			t.Fatal("a stale process reached the UI")
		}
	}
}

func TestServerRequestsAnsweredByTheClient(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{Configuration: func() any {
		return map[string]any{"java": map[string]any{"home": "/jdk"}, "gopls": map[string]any{"staticcheck": true}}
	}})
	call := func(method string, params, result any) error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return h.server.conn.Call(ctx, method, params, result)
	}
	var settings []any
	if err := call("workspace/configuration", map[string]any{"items": []map[string]string{{"section": "java"}, {"section": "missing.part"}, {}}}, &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings) != 3 || settings[0].(map[string]any)["home"] != "/jdk" {
		t.Fatalf("settings = %+v", settings)
	}
	if whole, ok := settings[1].(map[string]any); !ok || whole["gopls"] == nil {
		t.Fatalf("unknown section = %+v, want the whole tree", settings[1])
	}
	var folders []map[string]string
	if err := call("workspace/workspaceFolders", nil, &folders); err != nil {
		t.Fatal(err)
	}
	var shown map[string]bool
	if err := call("window/showDocument", map[string]string{"uri": "https://example.invalid"}, &shown); err != nil || shown["success"] {
		t.Fatalf("showDocument = %+v, %v", shown, err)
	}
	if err := call("client/registerCapability", map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	var applied map[string]any
	if err := call("workspace/applyEdit", "bad", &applied); err != nil || applied["applied"] != false {
		t.Fatalf("invalid applyEdit = %+v, %v", applied, err)
	}
	if err := call("custom/unknown", nil, nil); err == nil {
		t.Fatal("an unknown request was answered")
	}
}

func TestSectionSettingsWithoutAnObjectTree(t *testing.T) {
	if got := sectionSettings("flat", "java.home"); got != "flat" {
		t.Fatalf("got %v", got)
	}
	if got := sectionSettings(map[string]any{"a": map[string]any{"b": 1}}, "a..b"); got != 1 {
		t.Fatalf("got %v", got)
	}
}

func TestHierarchyPrepareAndExpand(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, path := h.open(t, "main.go", mainSource)
	uri := lsp.FileURI(path)
	root := hierarchyItem{Name: "main", Kind: 12, Detail: " pkg ", URI: uri, SelectionRange: lspRange(2, 5, 2, 9)}
	caller := hierarchyItem{Name: "caller", Kind: 12, URI: uri, SelectionRange: lspRange(3, 1, 3, 5)}
	h.server.answer("textDocument/prepareCallHierarchy", []hierarchyItem{root})
	h.server.answer("callHierarchy/incomingCalls", []map[string]any{{"from": caller, "fromRanges": []lsp.Range{lspRange(3, 1, 3, 5)}}, {"fromRanges": []lsp.Range{}}})
	h.server.answer("callHierarchy/outgoingCalls", []map[string]any{{"to": caller, "fromRanges": []lsp.Range{}}})
	h.server.answer("typeHierarchy/supertypes", []hierarchyItem{caller, root})

	if _, err := h.manager.PrepareHierarchy(context.Background(), h.session.ID, id, "sideways", 1, 1); err == nil {
		t.Fatal("an unknown hierarchy was accepted")
	}
	items, err := h.manager.PrepareHierarchy(context.Background(), h.session.ID, id, "call", 3, 6)
	if err != nil || len(items) != 1 || items[0].Detail != "pkg" || items[0].Location.Preview != "func main() {" {
		t.Fatalf("prepared = %+v, %v", items, err)
	}
	token := items[0].Token

	incoming, err := h.manager.ExpandHierarchy(context.Background(), h.session.ID, "incoming", token)
	if err != nil || len(incoming) != 1 || incoming[0].Name != "caller" || len(incoming[0].CallSites) != 1 {
		t.Fatalf("incoming = %+v, %v", incoming, err)
	}
	outgoing, err := h.manager.ExpandHierarchy(context.Background(), h.session.ID, "outgoing", token)
	if err != nil || len(outgoing) != 1 || len(outgoing[0].CallSites) != 0 {
		t.Fatalf("outgoing = %+v, %v", outgoing, err)
	}
	supertypes, err := h.manager.ExpandHierarchy(context.Background(), h.session.ID, "supertypes", token)
	if err != nil || len(supertypes) != 2 {
		t.Fatalf("supertypes = %+v, %v", supertypes, err)
	}

	if _, err := h.manager.ExpandHierarchy(context.Background(), h.session.ID, "diagonal", token); err == nil {
		t.Fatal("an unknown direction was accepted")
	}
	if _, err := h.manager.ExpandHierarchy(context.Background(), h.session.ID, "incoming", "{"); err == nil {
		t.Fatal("an invalid token was accepted")
	}
	foreign, _ := jsonutil.Marshal(hierarchyItem{Name: "x", URI: lsp.FileURI(filepath.Join(h.root, "notes.txt"))})
	if _, err := h.manager.ExpandHierarchy(context.Background(), h.session.ID, "incoming", string(foreign)); err == nil {
		t.Fatal("a node without a language server was expanded")
	}
	if got, err := h.manager.HierarchyTokenPath(h.session.ID, token); err != nil || got != path {
		t.Fatalf("token path = %q, %v", got, err)
	}
	h.state.mu.Lock()
	h.state.status.State = LanguageServerCrashed
	h.state.mu.Unlock()
	if _, err := h.manager.ExpandHierarchy(context.Background(), h.session.ID, "incoming", token); err == nil {
		t.Fatal("a crashed server expanded a node")
	}
}

func TestVirtualDocumentsAreSavedReadOnly(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", cache)
	h := newServerHarness(t, lsp.ServerSpec{VirtualDocuments: &lsp.VirtualDocuments{
		Method:       "java/classFileContents",
		RelativePath: func(uri string) string { return "java/lang/" + strings.TrimPrefix(uri, "jdt://") + ".java" },
	}})
	id, _ := h.open(t, "main.go", mainSource)
	h.server.handle("java/classFileContents", func(params jsonv1.RawMessage) (any, error) {
		var request map[string]string
		if err := json.Unmarshal(params, &request); err != nil {
			return nil, err
		}
		if request["uri"] == "jdt://Empty" {
			return "", nil
		}
		return "package java.lang;\npublic final class String {}\n", nil
	})
	h.server.answer("textDocument/definition", []lsp.Location{{URI: "jdt://String", Range: lspRange(1, 20, 1, 26)}})
	locations, err := h.manager.Locations(context.Background(), h.session.ID, id, "definition", 4, 2)
	if err != nil || len(locations) != 1 {
		t.Fatalf("locations = %+v, %v", locations, err)
	}
	saved := locations[0]
	if !strings.HasPrefix(saved.Path, VirtualDocumentsRoot()) || !saved.External || saved.Preview != "public final class String {}" {
		t.Fatalf("virtual location = %+v (root %s)", saved, VirtualDocumentsRoot())
	}
	if info, err := os.Stat(saved.Path); err != nil || info.Mode().Perm()&0o200 != 0 {
		t.Fatalf("saved copy = %v, %v", info, err)
	}
	// The second lookup reuses the saved copy; the token path finds it through the server.
	if again := h.manager.virtualDocumentPath(h.state, "jdt://String"); again != saved.Path {
		t.Fatalf("second lookup = %q", again)
	}
	token, _ := jsonutil.Marshal(hierarchyItem{Name: "String", URI: "jdt://String"})
	if got, err := h.manager.HierarchyTokenPath(h.session.ID, string(token)); err != nil || got != saved.Path {
		t.Fatalf("token path = %q, %v", got, err)
	}
	if empty := h.manager.virtualDocumentPath(h.state, "jdt://Empty"); empty != "" {
		t.Fatalf("an empty document was saved: %q", empty)
	}
	missing, _ := jsonutil.Marshal(hierarchyItem{Name: "x", URI: "jdt://Empty"})
	if _, err := h.manager.HierarchyTokenPath(h.session.ID, string(missing)); err == nil {
		t.Fatal("an unreadable virtual node has a path")
	}
	// A relative path escaping the cache folder falls back to a fixed name.
	escaped, err := writeVirtualDocument("java", "jdt://x", &lsp.VirtualDocuments{RelativePath: func(string) string { return "../../evil" }}, "x")
	if err != nil || filepath.Base(escaped) != "document" || !strings.HasPrefix(escaped, VirtualDocumentsRoot()) {
		t.Fatalf("escaped = %q, %v", escaped, err)
	}
}

func TestQuickDefinitionAndImplementationMarkers(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, path := h.open(t, "main.go", "package main\n\ntype Shape interface{ Area() }\n")
	uri := lsp.FileURI(path)
	implementation := filepath.Join(h.root, "circle.go")
	writeFixtureFile(t, h.root, "circle.go", "package main\n\ntype Circle struct{}\n")
	h.server.answer("textDocument/definition", []lsp.Location{{URI: uri, Range: lspRange(2, 5, 2, 10)}})
	result, err := h.manager.QuickDefinition(context.Background(), h.session.ID, id, 3, 6)
	if err != nil || !result.Found || !strings.Contains(result.Code, "type Shape") || result.StartLine != 1 {
		t.Fatalf("quick definition = %+v, %v", result, err)
	}
	h.server.answer("textDocument/definition", nil)
	if result, err = h.manager.QuickDefinition(context.Background(), h.session.ID, id, 3, 6); err != nil || result.Found {
		t.Fatalf("no definition = %+v, %v", result, err)
	}

	h.server.answer("textDocument/documentSymbol", []lsp.DocumentSymbol{
		{Name: "Shape", Kind: symbolKindInterface, SelectionRange: lspRange(2, 5, 2, 10)},
		{Name: "Lonely", Kind: symbolKindStruct, SelectionRange: lspRange(5, 5, 5, 11)},
	})
	h.server.handle("textDocument/implementation", func(params jsonv1.RawMessage) (any, error) {
		var request lsp.TextDocumentPositionParams
		if err := json.Unmarshal(params, &request); err != nil {
			return nil, err
		}
		if request.Position.Line == 2 {
			return []lsp.Location{{URI: uri, Range: lspRange(2, 5, 2, 10)}, {URI: lsp.FileURI(implementation), Range: lspRange(2, 5, 2, 11)}}, nil
		}
		// Only itself: no marker.
		return []lsp.Location{{URI: uri, Range: lspRange(5, 5, 5, 11)}}, nil
	})
	markers, err := h.manager.ImplementationMarkers(context.Background(), h.session.ID, id, "main.go", nil)
	if err != nil || len(markers) != 1 || markers[0].Name != "Shape" || markers[0].Direction != language.MarkerImplementedBy || len(markers[0].Locations) != 1 {
		t.Fatalf("markers = %+v, %v", markers, err)
	}
}

func TestDocumentLifecycleNotifications(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{
		WatchesFile:   func(path string) bool { return strings.HasSuffix(path, "go.mod") },
		Configuration: func() any { return map[string]any{"gopls": true} },
	})
	id, path := h.open(t, "main.go", mainSource)
	if gotPath, languageID, text, version, ok := h.manager.DocumentSnapshot(h.session.ID, id); !ok || gotPath != path || languageID != goID || text != mainSource || version != 1 {
		t.Fatalf("snapshot = %q %q %q %d %v", gotPath, languageID, text, version, ok)
	}

	h.manager.DocumentSaved(h.session.ID, id)
	h.server.waitNotification(t, "textDocument/didSave")
	h.manager.DocumentSaved(h.session.ID, "unknown")

	h.process.syncKind = 2
	if err := h.manager.UpdateDocument(h.session.ID, id, 2, mainSource+"// more\n"); err != nil {
		t.Fatal(err)
	}
	change := h.server.waitNotification(t, "textDocument/didChange")
	if !strings.Contains(string(change), `"range"`) {
		t.Fatalf("incremental change without a range: %s", change)
	}
	if err := h.manager.UpdateDocument(h.session.ID, id, 2, "x"); !errors.Is(err, ErrStaleDocumentVersion) {
		t.Fatalf("stale version err = %v", err)
	}

	h.manager.NotifyWatchedFiles(h.session.ID, []DiskChange{
		{Path: filepath.Join(h.root, "go.mod"), Kind: 2}, {Path: path, Kind: 2}, {Path: filepath.Join(h.root, "README.md"), Kind: 1},
	})
	watched := h.server.waitNotification(t, "workspace/didChangeWatchedFiles")
	if !strings.Contains(string(watched), "go.mod") || strings.Contains(string(watched), "main.go") || strings.Contains(string(watched), "README") {
		t.Fatalf("watched files = %s", watched)
	}

	if err := h.manager.RefreshConfiguration(h.session.ID, goID); err != nil {
		t.Fatal(err)
	}
	h.server.waitNotification(t, "workspace/didChangeConfiguration")
}

func TestExecuteCommandReturnsTheRawResult(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	if _, err := h.manager.ExecuteCommand(context.Background(), h.session.ID, "java", "x"); err == nil {
		t.Fatal("a command ran without a server")
	}
	var arguments []any
	h.server.handle("workspace/executeCommand", func(params jsonv1.RawMessage) (any, error) {
		var request struct {
			Arguments []any `json:"arguments"`
		}
		if err := json.Unmarshal(params, &request); err != nil {
			return nil, err
		}
		arguments = request.Arguments
		return map[string]int{"port": 5005}, nil
	})
	result, err := h.manager.ExecuteCommand(context.Background(), h.session.ID, goID, "vscode.java.startDebugSession")
	if err != nil || string(result) != `{"port":5005}` || arguments == nil || len(arguments) != 0 {
		t.Fatalf("result = %s, arguments %v, %v", result, arguments, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := h.manager.ExecuteCommand(ctx, h.session.ID, goID, "x", 1, "two"); err != nil || len(arguments) != 2 {
		t.Fatalf("arguments = %v, %v", arguments, err)
	}
}

func TestManagerPinsResourcesAndStopsSessions(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{Name: "fake-ls", Environment: []string{"PATH=x", "gomemlimit=512MiB"}})
	if err := h.manager.Protect(h.session, "cobol"); err == nil {
		t.Fatal("an unknown language was pinned")
	}
	if h.manager.UserPinned(h.session.ID, goID) || h.manager.UserPinned("other", goID) {
		t.Fatal("pinned before Protect")
	}
	if err := h.manager.Protect(h.session, goID); err != nil || !h.manager.UserPinned(h.session.ID, goID) {
		t.Fatalf("protect = %v", err)
	}

	if targets := h.manager.ResourceTargets(h.session.ID); len(targets) != 0 {
		t.Fatalf("targets without a PID = %+v", targets)
	}
	h.state.mu.Lock()
	h.state.status.PID = 4242
	h.state.mu.Unlock()
	targets := h.manager.ResourceTargets(h.session.ID)
	if len(targets) != 1 || targets[0].PID != 4242 || targets[0].MemoryLimit != "512MiB" || targets[0].Role != "language-server" {
		t.Fatalf("targets = %+v", targets)
	}

	if status := h.manager.ObserveMemoryBudget(resources.Snapshot{}); status != nil {
		t.Fatalf("budget without EnableMemoryBudget = %+v", status)
	}
	h.manager.EnableMemoryBudget(1 << 30)
	t.Cleanup(h.manager.stopMemoryBudget)
	if status := h.manager.ObserveMemoryBudget(resources.Snapshot{RAM: 1 << 20, Processes: []resources.Usage{{RAM: 1 << 20}}}); status == nil {
		t.Fatal("no budget status")
	}

	var observed time.Duration
	h.manager.SetReadyObserver(func(elapsed time.Duration) { observed = elapsed })
	h.manager.noteReady(3 * time.Second)
	if observed != 3*time.Second {
		t.Fatalf("observer got %s", observed)
	}

	// StopSession sends shutdown/exit: the scripted server exits on exit.
	h.manager.StopSession(h.session.ID)
	select {
	case <-h.server.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the server never received exit")
	}
	// The final state is set by the process watcher, absent here: only the pin is checked.
	if h.manager.UserPinned(h.session.ID, goID) {
		t.Fatal("an explicit stop kept the pin")
	}
}

func TestAbandonDetachesTheProcess(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	h.manager.abandon(h.state, h.process)
	h.state.mu.Lock()
	defer h.state.mu.Unlock()
	if h.state.process != nil || h.state.synced != nil || h.state.status.PID != 0 {
		t.Fatalf("abandoned state = %+v", h.state.status)
	}
}

func TestEditorPositionAtCountsUTF16Columns(t *testing.T) {
	text := "first\nsé😀x\n"
	for _, test := range []struct {
		offset, line, column int
	}{
		{0, 1, 1}, {5, 1, 6}, {6, 2, 1}, {len("first\nsé"), 2, 3}, {len("first\nsé😀"), 2, 5},
	} {
		if line, column := EditorPositionAt(text, test.offset); line != test.line || column != test.column {
			t.Errorf("EditorPositionAt(%d) = %d:%d, want %d:%d", test.offset, line, column, test.line, test.column)
		}
	}
}

func TestParseProgressRejectsIncompleteEnvelopes(t *testing.T) {
	for _, raw := range []string{`{}`, `not json`, `{"token":"x","value":{"title":"no kind"}}`} {
		if _, _, ok := parseProgress(jsonv1.RawMessage(raw)); ok {
			t.Errorf("parseProgress(%s) accepted", raw)
		}
	}
	token, value, ok := parseProgress(jsonv1.RawMessage(`{"token":7,"value":{"kind":"end"}}`))
	if !ok || token != "7" || value.Kind != "end" {
		t.Fatalf("numeric token = %q %+v %v", token, value, ok)
	}
}
