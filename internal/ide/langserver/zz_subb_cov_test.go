package langserver

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/activity"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

func TestSubbCapabilitiesSyncKindAndFeatures(t *testing.T) {
	if got := (serverCapabilities{}).syncKind(); got != 1 {
		t.Fatalf("empty syncKind = %d", got)
	}
	if got := (serverCapabilities{TextDocumentSync: json.RawMessage(`2`)}).syncKind(); got != 2 {
		t.Fatalf("numeric syncKind = %d", got)
	}
	if got := (serverCapabilities{TextDocumentSync: json.RawMessage(`{"change":2,"openClose":true}`)}).syncKind(); got != 2 {
		t.Fatalf("object syncKind = %d", got)
	}
	if got := (serverCapabilities{TextDocumentSync: json.RawMessage(`"bogus"`)}).syncKind(); got != 1 {
		t.Fatalf("invalid syncKind = %d", got)
	}
	if providerEnabled(nil) || providerEnabled(json.RawMessage("false")) || providerEnabled(json.RawMessage("null")) || !providerEnabled(json.RawMessage(`{"workDoneProgress":true}`)) {
		t.Fatal("providerEnabled mismatch")
	}
	features := (serverCapabilities{
		InlayHintProvider:         json.RawMessage(`true`),
		DocumentHighlightProvider: json.RawMessage(`false`),
		CallHierarchyProvider:     json.RawMessage(`{"workDoneProgress":true}`),
	}).features()
	if !features.InlayHints || features.DocumentHighlight || !features.CallHierarchy || features.SemanticTokens || features.TokenTypes == nil || features.TokenModifiers == nil {
		t.Fatalf("features = %+v", features)
	}
	provider := &struct {
		Legend struct {
			TokenTypes     []string `json:"tokenTypes"`
			TokenModifiers []string `json:"tokenModifiers"`
		} `json:"legend"`
		Full json.RawMessage `json:"full"`
	}{}
	provider.Legend.TokenTypes = []string{"keyword"}
	provider.Legend.TokenModifiers = []string{"static"}
	provider.Full = json.RawMessage(`{"delta":true}`)
	semantic := (serverCapabilities{SemanticTokensProvider: provider}).features()
	if !semantic.SemanticTokens || len(semantic.TokenTypes) != 1 || semantic.TokenTypes[0] != "keyword" {
		t.Fatalf("semantic features = %+v", semantic)
	}
	provider.Full = json.RawMessage(`false`)
	if (serverCapabilities{SemanticTokensProvider: provider}).features().SemanticTokens {
		t.Fatal("full=false must disable semantic tokens")
	}
	provider.Full = json.RawMessage(`true`)
	provider.Legend.TokenTypes = nil
	if (serverCapabilities{SemanticTokensProvider: provider}).features().SemanticTokens {
		t.Fatal("empty legend must disable semantic tokens")
	}
}

func TestSubbMarkupParameterAndLabels(t *testing.T) {
	if markupText(nil) != "" {
		t.Fatal("nil markup must be empty")
	}
	if got := markupText(json.RawMessage(`"plain text"`)); got != "plain text" {
		t.Fatalf("string markup = %q", got)
	}
	if got := markupText(json.RawMessage(`{"kind":"markdown","value":"**bold**"}`)); got != "**bold**" {
		t.Fatalf("markup object = %q", got)
	}
	if got := markupText(json.RawMessage(`123`)); got != "" {
		t.Fatalf("invalid markup = %q", got)
	}
	if got := parameterLabel("func(a int, b string)", json.RawMessage(`"a int"`)); got != "a int" {
		t.Fatalf("string parameter = %q", got)
	}
	if got := parameterLabel("func(a int, b string)", json.RawMessage(`[5,10]`)); got != "a int" {
		t.Fatalf("offset parameter = %q", got)
	}
	for _, raw := range []string{`"x"`, `[10,5]`, `[-1,2]`, `[0,999]`} {
		if got := parameterLabel("short", json.RawMessage(raw)); raw != `"x"` && got != "" {
			t.Errorf("invalid parameter %s = %q", raw, got)
		}
	}
}

func TestSubbFoldersSessionRootsAndLogs(t *testing.T) {
	state := &lspSession{rootURI: "file:///project", name: "project", root: t.TempDir()}
	if got := state.serverRootURI(); got != "file:///project" {
		t.Fatalf("default serverRootURI = %q", got)
	}
	folders := state.workspaceFolders()
	if len(folders) != 1 || folders[0]["uri"] != "file:///project" {
		t.Fatalf("default folders = %v", folders)
	}
	override := t.TempDir()
	state.options = LanguageServerOptions{Root: override}
	if got := state.serverRootURI(); got != lsp.FileURI(override) {
		t.Fatalf("override serverRootURI = %q", got)
	}
	if folders := state.workspaceFolders(); len(folders) != 1 || folders[0]["uri"] != lsp.FileURI(override) {
		t.Fatalf("override folders = %v", folders)
	}
	state.options = LanguageServerOptions{}
	unitA, unitB := t.TempDir(), t.TempDir()
	state.folders = []string{unitA, unitB}
	if folders := state.workspaceFolders(); len(folders) != 2 || folders[0]["uri"] != lsp.FileURI(unitA) {
		t.Fatalf("unit folders = %v", folders)
	}

	// unitServerLanguage with nil registry and with a plain language.
	if (&LSPManager{}).unitServerLanguage("go") {
		t.Fatal("nil registry must report false")
	}
	registry := language.NewRegistry()
	_ = registry.Register(subbLang{id: "plain"})
	manager := NewLSPManager(registry)
	t.Cleanup(manager.Shutdown)
	if manager.unitServerLanguage("plain") || manager.unitServerLanguage("missing") {
		t.Fatal("plain/missing language must not be per-unit")
	}
	root := t.TempDir()
	session := Session{ID: "s", Project: Project{RealPath: root, Units: []project.Unit{
		{Language: "plain", Root: root}, {Language: "plain", Root: filepath.Join(root, "a")},
	}}}
	if roots := cleanRoots([]string{"", root, root + string(filepath.Separator), filepath.Join(root, "b")}); len(roots) != 2 || roots[0] > roots[1] {
		t.Fatalf("cleanRoots = %v", roots)
	}
	if roots := manager.serverRoots(session, "plain"); len(roots) != 2 || roots[0] != filepath.Clean(root) {
		t.Fatalf("nil-adapter serverRoots = %v", roots)
	}
	if got := manager.trackedDocuments("s", "plain", ""); got != 0 {
		t.Fatalf("trackedDocuments missing = %d", got)
	}
	manager.sessions[lspKey{session: "s", language: "plain"}] = &lspSession{documents: map[DocumentID]*trackedDocument{"d1": {}}}
	if got := manager.trackedDocuments("s", "plain", ""); got != 1 {
		t.Fatalf("trackedDocuments present = %d", got)
	}

	// appendLog bounds the log tail.
	logState := &lspSession{}
	for range maxLanguageServerLog + 5 {
		manager.appendLog(logState, "line\r\n")
	}
	if len(logState.log) != maxLanguageServerLog {
		t.Fatalf("log length = %d want %d", len(logState.log), maxLanguageServerLog)
	}
	if strings.Contains(logState.log[0], "\r") {
		t.Fatal("log lines must be trimmed")
	}

	// repairDiagnostics ignores empty reports and sessions without a process.
	logState.options = LanguageServerOptions{DiagnosticsRepair: func(string, []lsp.Diagnostic) (lsp.DiagnosticsRepair, bool) {
		t.Fatal("hook must not be called when diagnostics are empty or process is nil")
		return lsp.DiagnosticsRepair{}, false
	}}
	manager.repairDiagnostics(logState, lsp.PublishDiagnosticsParams{URI: "file:///a.go"})
	manager.repairDiagnostics(logState, lsp.PublishDiagnosticsParams{URI: "file:///a.go", Diagnostics: []lsp.Diagnostic{{Message: "err"}}})

	// EnableMemoryBudget(0) is a no-op; SetActivityManager can be called repeatedly.
	manager.EnableMemoryBudget(0)
	if manager.memoryBudget != nil {
		t.Fatal("zero memory budget must not install a monitor")
	}
	manager.SetActivityManager(activity.NewManager())
	if manager.unsubscribeActivity == nil {
		t.Fatal("replacing the activity manager must keep a subscription")
	}

	// Virtual document paths fall back to "document" for traversal-like relative paths.
	cache := t.TempDir()
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("XDG_CACHE_HOME", cache)
	virtualRoot := VirtualDocumentsRoot()
	if !strings.Contains(virtualRoot, "adomnia") {
		t.Fatalf("VirtualDocumentsRoot = %q", virtualRoot)
	}
	if strings.HasPrefix(virtualRoot, filepath.Clean(cache)) {
		path, err := writeVirtualDocument("go", "file:///x/y.go", &lsp.VirtualDocuments{
			Method:       "custom",
			RelativePath: func(string) string { return "../escape/file.go" },
		}, "package x")
		if err != nil || !strings.Contains(filepath.ToSlash(path), "/document") {
			t.Fatalf("writeVirtualDocument = %q %v", path, err)
		}
	}
}

type subbLang struct{ id string }

func (l subbLang) ID() string   { return l.id }
func (l subbLang) Name() string { return l.id }
