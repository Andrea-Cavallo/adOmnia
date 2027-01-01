package langserver

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

func TestCovLSPUpdateDocumentValidatesSizeStateAndReadOnly(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, _ := h.open(t, "main.go", mainSource)
	if err := h.manager.UpdateDocument("missing", id, 2, "x"); err != nil {
		t.Fatalf("unknown session returned %v", err)
	}
	if err := h.manager.UpdateDocument(h.session.ID, "missing", 2, "x"); err != nil {
		t.Fatalf("unknown document returned %v", err)
	}

	tooLarge := strings.Repeat("x", int(workspace.MaxDocumentBytes)+1)
	if err := h.manager.UpdateDocument(h.session.ID, id, 2, tooLarge); err == nil || !strings.Contains(err.Error(), "document too large") {
		t.Fatalf("oversized update error = %v", err)
	}
	if _, _, text, version, ok := h.manager.DocumentSnapshot(h.session.ID, id); !ok || text != mainSource || version != 1 {
		t.Fatalf("oversized update changed the snapshot: %q, %d, %v", text, version, ok)
	}

	readOnlyID := DocumentID("readonly")
	readOnlyPath := filepath.Join(h.root, "readonly.go")
	writeFixtureFile(t, h.root, "readonly.go", "package readonly\n")
	readOnlyURI := lsp.FileURI(readOnlyPath)
	h.manager.TrackDocument(h.session, Document{ID: readOnlyID, URI: readOnlyURI, Path: readOnlyPath}, "package readonly\n", true)
	if err := h.manager.UpdateDocument(h.session.ID, readOnlyID, 2, "changed"); err == nil || !strings.Contains(err.Error(), "sola lettura") {
		t.Fatalf("read-only update error = %v", err)
	}
	if _, _, text, version, ok := h.manager.DocumentSnapshot(h.session.ID, readOnlyID); !ok || text != "package readonly\n" || version != 1 {
		t.Fatalf("read-only update changed the snapshot: %q, %d, %v", text, version, ok)
	}
}

func TestCovLSPTrackDocumentKeepsOriginalBufferOnDuplicate(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, path := h.open(t, "main.go", mainSource)
	h.manager.TrackDocument(h.session, Document{ID: id, URI: lsp.FileURI(path), Path: path}, "replacement", false)
	if _, _, text, version, ok := h.manager.DocumentSnapshot(h.session.ID, id); !ok || text != mainSource || version != 1 {
		t.Fatalf("duplicate tracking replaced the buffer: %q, %d, %v", text, version, ok)
	}
}

func TestCovLSPTrackDocumentRestoresVirtualURI(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	path := filepath.Join(h.root, "virtual.go")
	uri := lsp.FileURI(path)
	original := "jdt://String"
	id := DocumentID("virtual")
	h.state.mu.Lock()
	h.state.virtualURIs = map[string]string{path: original}
	h.state.mu.Unlock()
	h.manager.TrackDocument(h.session, Document{ID: id, URI: uri, Path: path}, "class String {}", true)
	notification := h.server.waitNotification(t, "textDocument/didOpen")
	var opened struct {
		TextDocument lsp.TextDocumentItem `json:"textDocument"`
	}
	if err := json.Unmarshal(notification, &opened); err != nil {
		t.Fatal(err)
	}
	if opened.TextDocument.URI != original || opened.TextDocument.LanguageID != goID || opened.TextDocument.Version != 1 || opened.TextDocument.Text != "class String {}" {
		t.Fatalf("didOpen = %+v", opened.TextDocument)
	}
	h.state.mu.Lock()
	defer h.state.mu.Unlock()
	if tracked := h.state.documents[id]; tracked == nil || tracked.uri != original || h.state.byURI[original] != id {
		t.Fatalf("virtual document state = %+v", tracked)
	}
	if _, exists := h.state.byURI[uri]; exists {
		t.Fatal("the temporary file URI replaced the virtual URI")
	}
}

func TestCovLSPDocumentCleanupIgnoresUnknownAndInactiveServers(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{WatchesFile: func(string) bool { return true }})
	h.manager.UntrackDocument("missing", "missing")
	h.manager.UntrackDocument(h.session.ID, "missing")
	h.state.mu.Lock()
	h.state.process = nil
	h.state.mu.Unlock()
	h.manager.NotifyWatchedFiles(h.session.ID, []DiskChange{{Path: filepath.Join(h.root, "go.mod"), Kind: 1}})
	if notifications := h.server.received("workspace/didChangeWatchedFiles"); len(notifications) != 0 {
		t.Fatalf("inactive server received notifications: %s", notifications)
	}
}

func TestCovLSPEditorPositionAtHandlesCRLFAndUTF16(t *testing.T) {
	text := "a\r\nb😀c"
	for _, test := range []struct {
		offset       int
		line, column int
	}{
		{offset: 0, line: 1, column: 1},
		{offset: len("a"), line: 1, column: 2},
		{offset: len("a\r\n"), line: 2, column: 1},
		{offset: len("a\r\nb"), line: 2, column: 2},
		{offset: len("a\r\nb😀"), line: 2, column: 4},
		{offset: len(text), line: 2, column: 5},
	} {
		if line, column := EditorPositionAt(text, test.offset); line != test.line || column != test.column {
			t.Errorf("EditorPositionAt(%d) = %d:%d, want %d:%d", test.offset, line, column, test.line, test.column)
		}
	}
}

func TestCovLSPPositionConversionsClampAndRoundTrip(t *testing.T) {
	for _, test := range []struct{ line, column int }{{1, 1}, {3, 6}, {10, 20}} {
		position := lspPosition(test.line, test.column)
		if position.Line != test.line-1 || position.Character != test.column-1 {
			t.Errorf("lspPosition(%d, %d) = %+v", test.line, test.column, position)
		}
		converted := editorRange(lsp.Range{Start: position, End: position})
		want := EditorRange{StartLine: test.line, StartColumn: test.column, EndLine: test.line, EndColumn: test.column}
		if converted != want {
			t.Errorf("round trip = %+v, want %+v", converted, want)
		}
	}
	for _, test := range []struct{ line, column int }{{0, 0}, {-4, -2}} {
		if position := lspPosition(test.line, test.column); position != (lsp.Position{}) {
			t.Errorf("lspPosition(%d, %d) = %+v, want zero position", test.line, test.column, position)
		}
	}
	params := positionParams(trackedDocument{uri: "file:///main.go"}, 3, 6)
	if params.TextDocument.URI != "file:///main.go" || params.Position != (lsp.Position{Line: 2, Character: 5}) {
		t.Fatalf("position params = %+v", params)
	}
	edits := editorEdits([]lsp.TextEdit{
		{Range: lspRange(0, 1, 0, 2), NewText: "first"},
		{Range: lspRange(1, 0, 1, 1), NewText: "second"},
	})
	if len(edits) != 2 || edits[0].Text != "first" || edits[1].Text != "second" || edits[0].Range.StartColumn != 2 {
		t.Fatalf("editor edits = %+v", edits)
	}
	if empty := editorEdits(nil); len(empty) != 0 {
		t.Fatalf("empty editor edits = %+v", empty)
	}
}

func TestCovLSPNormalizeDriveURIOnlyChangesFileDriveLetter(t *testing.T) {
	for _, test := range []struct{ uri, want string }{
		{uri: "file:///C:/proj/main.go", want: "file:///c:/proj/main.go"},
		{uri: "file:///c:/proj/main.go", want: "file:///c:/proj/main.go"},
		{uri: "file:///C:", want: "file:///C:"},
		{uri: "file:///ab:/main.go", want: "file:///ab:/main.go"},
		{uri: "https://example.invalid/C:/main.go", want: "https://example.invalid/C:/main.go"},
	} {
		if got := normalizeDriveURI(test.uri); got != test.want {
			t.Errorf("normalizeDriveURI(%q) = %q, want %q", test.uri, got, test.want)
		}
	}
}

func covLSPProtocolObject(t *testing.T, value any) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("protocol value has type %T, want object", value)
	}
	return object
}

func covLSPAdvertisedResourceOperations(t *testing.T, params map[string]any) []string {
	t.Helper()
	capabilities := covLSPProtocolObject(t, params["capabilities"])
	workspaceCapabilities := covLSPProtocolObject(t, capabilities["workspace"])
	workspaceEdit := covLSPProtocolObject(t, workspaceCapabilities["workspaceEdit"])
	operations, ok := workspaceEdit["resourceOperations"].([]string)
	if !ok {
		t.Fatalf("resourceOperations has type %T", workspaceEdit["resourceOperations"])
	}
	return operations
}

func TestCovLSPInitializeParamsDeclaresProtocolCapabilities(t *testing.T) {
	state := &lspSession{
		rootURI: "file:///workspace",
		name:    "workspace",
		options: LanguageServerOptions{
			FileOperations:        true,
			InitializationOptions: map[string]any{"check": true},
		},
	}
	params := initializeParams(state)
	if params["rootUri"] != "file:///workspace" {
		t.Fatalf("rootUri = %v", params["rootUri"])
	}
	initializationOptions := covLSPProtocolObject(t, params["initializationOptions"])
	if initializationOptions["check"] != true {
		t.Fatalf("initializationOptions = %v", initializationOptions)
	}
	if operations := covLSPAdvertisedResourceOperations(t, params); !slices.Equal(operations, []string{"create", "rename", "delete"}) {
		t.Fatalf("resourceOperations = %v", operations)
	}
	capabilities := covLSPProtocolObject(t, params["capabilities"])
	general := covLSPProtocolObject(t, capabilities["general"])
	if encodings, ok := general["positionEncodings"].([]string); !ok || !slices.Equal(encodings, []string{"utf-16"}) {
		t.Fatalf("positionEncodings = %v", general["positionEncodings"])
	}
	textDocument := covLSPProtocolObject(t, capabilities["textDocument"])
	rename := covLSPProtocolObject(t, textDocument["rename"])
	if rename["prepareSupport"] != true {
		t.Fatalf("rename capabilities = %v", rename)
	}
	definition := covLSPProtocolObject(t, textDocument["definition"])
	if definition["linkSupport"] != true {
		t.Fatalf("definition capabilities = %v", definition)
	}
	semanticTokens := covLSPProtocolObject(t, textDocument["semanticTokens"])
	requests := covLSPProtocolObject(t, semanticTokens["requests"])
	if requests["full"] != true || requests["range"] != false {
		t.Fatalf("semantic token requests = %v", requests)
	}

	state.options.FileOperations = false
	withoutFileOperations := initializeParams(state)
	if operations := covLSPAdvertisedResourceOperations(t, withoutFileOperations); operations == nil || len(operations) != 0 {
		t.Fatalf("disabled resourceOperations = %#v, want an empty array", operations)
	}
}

func TestCovLSPValidateEditorRangeRejectsInvalidLinesBeforeSnapshot(t *testing.T) {
	manager := NewLSPManager(newLanguageRegistry())
	for _, value := range []EditorRange{
		{StartLine: 0, EndLine: 1},
		{StartLine: -1, EndLine: 1},
		{StartLine: 3, EndLine: 2},
	} {
		if _, err := manager.InlayHints(t.Context(), "missing", "missing", value); err == nil || !strings.Contains(err.Error(), "invalid range") {
			t.Errorf("InlayHints(%+v) error = %v", value, err)
		}
	}
	for _, value := range []EditorRange{{StartLine: 1, EndLine: 1}, {StartLine: 2, EndLine: 3}} {
		if err := validateEditorRange(value); err != nil {
			t.Errorf("validateEditorRange(%+v) = %v", value, err)
		}
	}
}

func TestCovLSPHandlerRejectsMalformedWindowMessage(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	handler := &lspHandler{manager: h.manager, session: h.state, process: h.process}
	handler.HandleNotification("window/logMessage", jsonv1.RawMessage(`"not an object"`))
	h.state.mu.Lock()
	logLines := len(h.state.log)
	h.state.mu.Unlock()
	if logLines != 0 {
		t.Fatalf("malformed message produced %d log lines", logLines)
	}
}

func TestCovLSPRelatedDiagnosticsSkipsVirtualDocuments(t *testing.T) {
	root := t.TempDir()
	related := []lsp.DiagnosticRelatedInformation{
		{Location: lsp.Location{URI: "jdt://String"}, Message: "virtual"},
		{Location: lsp.Location{URI: lsp.FileURI(filepath.Join(root, "main.go")), Range: lspRange(0, 0, 0, 1)}, Message: "disk"},
	}
	got := relatedDiagnostics(root, related)
	if len(got) != 1 || got[0].Message != "disk" || got[0].Location.RelativePath != "main.go" || got[0].Location.External {
		t.Fatalf("related diagnostics = %+v", got)
	}
}
