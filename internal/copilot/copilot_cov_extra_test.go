package copilot

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	jsonv1 "encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

//nolint:gocyclo // linear list of independent assertions
func TestCopilotCovExtraSettingsProfileNetwork(t *testing.T) {
	// Settings.ProfileForWorkspace fallbacks.
	s := DefaultSettings()
	if p := s.ProfileForWorkspace("/unknown"); p.ID != "personal" {
		t.Fatalf("fallback active = %+v", p)
	}
	s.ActiveProfileID = "missing"
	if p := s.ProfileForWorkspace(""); p.ID != "personal" {
		t.Fatalf("fallback first = %+v", p)
	}
	empty := Settings{}
	if p := empty.ProfileForWorkspace(""); p.ID != "personal" {
		t.Fatalf("empty profiles fallback = %+v", p)
	}
	if p := (Settings{WorkspaceProfiles: map[string]string{"/p": "nope"}}).ProfileForWorkspace("/p"); p.ID != "personal" {
		t.Fatalf("unknown binding = %+v", p)
	}

	base := DefaultSettings()
	base.BinaryPath = "relative/bin"
	if _, err := base.Validate(); err == nil {
		t.Fatal("relative binary accepted")
	}
	noProfiles := base
	noProfiles.BinaryPath = ""
	noProfiles.Profiles = nil
	if _, err := noProfiles.Validate(); err == nil {
		t.Fatal("no profiles accepted")
	}
	dupe := noProfiles
	dupe.Profiles = []GitHubProfile{DefaultProfile(), DefaultProfile()}
	if _, err := dupe.Validate(); err == nil {
		t.Fatal("duplicate ids accepted")
	}
	badProfile := noProfiles
	badProfile.Profiles = []GitHubProfile{{ID: "x", Name: "", Host: "github.com"}}
	if _, err := badProfile.Validate(); err == nil {
		t.Fatal("empty profile name accepted")
	}
	activeFallback := base
	activeFallback.BinaryPath = ""
	activeFallback.ActiveProfileID = "bogus"
	activeFallback.WorkspaceProfiles = map[string]string{"/p": "bogus", "": "personal", "/ok": "personal"}
	valid, err := activeFallback.Validate()
	if err != nil || valid.ActiveProfileID != "personal" || len(valid.WorkspaceProfiles) != 1 || valid.WorkspaceProfiles["/ok"] != "personal" {
		t.Fatalf("active/workspace normalization = %+v %v", valid, err)
	}
	proxyBad := base
	proxyBad.BinaryPath = ""
	proxyBad.Proxy.URL = "ftp://proxy"
	if _, err := proxyBad.Validate(); err == nil {
		t.Fatal("ftp proxy accepted")
	}
	caBad := base
	caBad.BinaryPath = ""
	caBad.CABundlePath = "relative"
	if _, err := caBad.Validate(); err == nil {
		t.Fatal("relative CA accepted")
	}
	for _, raw := range []string{"", "   ", "http://proxy.local:8080", "https://proxy.local"} {
		if err := validateProxy(raw); err != nil {
			t.Errorf("validateProxy(%q) = %v", raw, err)
		}
	}
	for _, raw := range []string{"not a url", "://bad", "socks5://proxy", "http://"} {
		if err := validateProxy(raw); err == nil {
			t.Errorf("validateProxy(%q) accepted", raw)
		}
	}

	// SettingsStore load/save errors.
	dir := t.TempDir()
	store := NewSettingsStore(dir)
	if got := store.Load(); got.Enabled || len(got.Profiles) != 1 {
		t.Fatalf("default load = %+v", got)
	}
	if _, err := store.Save(Settings{}); err == nil {
		t.Fatal("invalid save accepted")
	}
	if _, err := store.Save(DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, settingsFileName), []byte("{bad"), 0o600)
	if got := store.Load(); got.ActiveProfileID != "personal" {
		t.Fatalf("corrupt load = %+v", got)
	}
	_ = os.WriteFile(filepath.Join(dir, settingsFileName), []byte(`{"profiles":[]}`), 0o600)
	if got := store.Load(); got.ActiveProfileID != "personal" {
		t.Fatalf("invalid load = %+v", got)
	}
	blocked := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(blocked, []byte("x"), 0o644)
	if _, err := NewSettingsStore(filepath.Join(blocked, "sub")).Save(DefaultSettings()); err == nil {
		t.Fatal("save under file succeeded")
	}
	renameDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(renameDir, settingsFileName), 0o755)
	if _, err := NewSettingsStore(renameDir).Save(DefaultSettings()); err == nil {
		t.Fatal("save over directory succeeded")
	}

	// Profile validation errors.
	if _, err := NewProfile("id", "", "github.com"); err == nil {
		t.Fatal("empty name accepted")
	}
	if _, err := NewProfile("id", strings.Repeat("n", 65), "github.com"); err == nil {
		t.Fatal("long name accepted")
	}
	if _, err := NewProfile("id", "Name", "http://github.com"); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("http host err = %v", err)
	}
	if _, err := NewProfile("", "Name", "github.com"); err == nil {
		t.Fatal("empty id accepted")
	}
	if _, err := NewProfile(" id ", "Name", "https://Company.GHE.com:8443/"); err != nil {
		t.Fatal(err)
	}

	// Network functions.
	if pool, err := certificatePool(filepath.Join(t.TempDir(), "missing.pem")); err == nil || pool != nil {
		t.Fatalf("missing CA = %v %v", pool, err)
	}
	badPEM := filepath.Join(t.TempDir(), "bad.pem")
	_ = os.WriteFile(badPEM, []byte("not pem"), 0o600)
	if _, err := certificatePool(badPEM); err == nil || !strings.Contains(err.Error(), "no PEM") {
		t.Fatalf("bad CA err = %v", err)
	}
	if _, err := httpClient(Settings{Proxy: ProxySettings{URL: "://bad"}}); err == nil || !strings.Contains(err.Error(), "invalid proxy") {
		t.Fatalf("bad proxy err = %v", err)
	}
	if _, err := httpClient(Settings{CABundlePath: badPEM}); err == nil {
		t.Fatal("bad CA accepted")
	}
	tsrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer tsrv.Close()
	validCA := filepath.Join(t.TempDir(), "ca.pem")
	_ = os.WriteFile(validCA, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tsrv.Certificate().Raw}), 0o600)
	if _, err := httpClient(Settings{CABundlePath: validCA, Proxy: ProxySettings{URL: "http://proxy.local:8080"}}); err != nil {
		t.Fatalf("valid httpClient: %v", err)
	}
	// serverEnvironment includes CA from settings.
	env := serverEnvironment(Settings{CABundlePath: validCA})
	foundCA := false
	for _, entry := range env {
		if entry == "NODE_EXTRA_CA_CERTS="+validCA {
			foundCA = true
		}
	}
	if !foundCA {
		t.Fatalf("CA env missing: %v", env)
	}
	// serverConfiguration proxy and enterprise.
	cfg := serverConfiguration(Settings{Proxy: ProxySettings{URL: "http://p:1", StrictSSL: true}}, DefaultProfile())
	if cfg["github-enterprise"] != nil || cfg["http"].(map[string]any)["proxy"] != "http://p:1" {
		t.Fatalf("default config = %+v", cfg)
	}
	work, _ := NewProfile("work", "Work", "company.ghe.com")
	cfg = serverConfiguration(DefaultSettings(), work)
	if cfg["github-enterprise"].(map[string]any)["uri"] != "https://company.ghe.com" {
		t.Fatalf("enterprise config = %+v", cfg)
	}
	// initializeParams shape.
	params := initializeParams([]map[string]string{{"uri": "file:///x"}})
	if params["processId"] == nil || params["capabilities"] == nil || params["initializationOptions"] == nil {
		t.Fatalf("initializeParams = %+v", params)
	}

	// ContextFilter: blocked policy and relative path match.
	blockedRoot := t.TempDir()
	_ = os.MkdirAll(filepath.Join(blockedRoot, ".adomnia"), 0o700)
	_ = os.WriteFile(filepath.Join(blockedRoot, ".adomnia", "ai-policy.json"), []byte(`{"mode":"off"}`), 0o600)
	if !LoadContextFilter(blockedRoot).Excluded("main.go") {
		t.Fatal("off policy did not block")
	}
	filter := ContextFilter{patterns: []string{"src/gen/**", "exact/path.go"}}
	if !filter.Excluded("./exact/path.go") || filter.Excluded("other.go") {
		t.Fatalf("relative pattern matching wrong: %v %v", filter.Excluded("./exact/path.go"), filter.Excluded("other.go"))
	}
	excluded := ExcludedPaths(t.TempDir(), []string{".env", "b.txt"}, false)
	if len(excluded) != 1 || excluded[0] != ".env" {
		t.Fatalf("ExcludedPaths = %v", excluded)
	}
}

func TestCopilotCovExtraRulesAndDocuments(t *testing.T) {
	// Rules: nonexistent root, whitespace-only, bad UTF-8 skipped, root path excluded.
	if rules := ProjectRules(filepath.Join(t.TempDir(), "missing")); len(rules) != 0 {
		t.Fatalf("missing root rules = %+v", rules)
	}
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("   \n\t"), 0o600)
	_ = os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte{0xff, 0xfe, 0xfd}, 0o600)
	_ = os.WriteFile(filepath.Join(root, ".cursorrules"), []byte("ok"), 0o600)
	if rules := ProjectRules(root); len(rules) != 1 || rules[0].Path != ".cursorrules" {
		t.Fatalf("rules filtering = %+v", rules)
	}
	// Truncation at UTF-8 boundary.
	big := strings.Repeat("a", maxProjectRuleBytes-1) + "é"
	_ = os.WriteFile(filepath.Join(root, ".rules"), []byte(big), 0o600)
	rules := ProjectRules(root)
	if len(rules) != 2 || !rules[0].Truncated || !strings.HasSuffix(rules[0].Text, "a") {
		t.Fatalf("truncated rules = %+v", rules)
	}

	// Documents edge cases on a not-ready manager.
	m := NewManager(NewSettingsStore(t.TempDir()), NewInstaller(t.TempDir()))
	uri := lsp.FileURI(filepath.Join(root, "a.go"))
	m.DocumentOpened(OpenedDocument{ID: "a", URI: uri, Root: root, RootName: "r", RelativePath: "a.go", LanguageID: "go", Text: "x"})
	m.DocumentOpened(OpenedDocument{ID: "a2", URI: uri, Root: root, RootName: "r", RelativePath: "a.go", LanguageID: "go", Text: "duplicate"})
	m.DocumentOpened(OpenedDocument{ID: "big", URI: lsp.FileURI(filepath.Join(root, "big.go")), Root: root, RelativePath: "big.go", Text: strings.Repeat("x", maxDocumentBytes+1)})
	m.DocumentOpened(OpenedDocument{ID: "env", URI: lsp.FileURI(filepath.Join(root, ".env")), Root: root, RelativePath: ".env", Text: "SECRET=1"})
	if _, ok := m.byID["a2"]; ok {
		t.Fatal("duplicate document id tracked")
	}
	if _, ok := m.documents[lsp.FileURI(filepath.Join(root, ".env"))]; ok {
		t.Fatal("excluded document tracked")
	}
	// DocumentChanged unknown, older version, too large, valid.
	m.DocumentChanged("missing", 2, "text")
	m.DocumentChanged("a", 1, "same version")
	m.DocumentChanged("a", 2, strings.Repeat("x", maxDocumentBytes+1))
	m.DocumentChanged("a", 2, "new")
	m.mu.Lock()
	ver, text := m.documents[uri].version, m.documents[uri].text
	m.mu.Unlock()
	if ver != 2 || text != "new" {
		t.Fatalf("document after change = %d %q", ver, text)
	}
	// Focus/close unknown; focus known.
	m.root = root
	m.DocumentFocused("unknown")
	m.DocumentClosed("unknown")
	m.DocumentFocused("a")
	if m.focusedURI != uri {
		t.Fatalf("focusedURI = %q", m.focusedURI)
	}
	// InlineCompletion disabled manager returns empty even for unknown doc.
	items, err := m.InlineCompletion(context.Background(), InlineCompletionRequest{DocumentID: "missing"})
	if err != nil || len(items) != 0 {
		t.Fatalf("disabled inline = %v %v", items, err)
	}
	// DidAccept with no connection / invalid json; DidShow/partial no conn.
	m.DidShowCompletion(jsonv1.RawMessage(`{}`))
	m.DidPartiallyAcceptCompletion(jsonv1.RawMessage(`{}`), 1)
	m.DidAcceptCompletion(jsonv1.RawMessage(`{bad`))
	m.DidAcceptCompletion(jsonv1.RawMessage(`{"command":{"command":"x"}}`))
	m.DestroyChat("conversation")
	// DocumentOpened too large / excluded checks.
	if len(m.documents) != 1 {
		t.Fatalf("documents = %+v", m.documents)
	}
	// workspaceFoldersLocked fallback name from root.
	m.root = filepath.Join(t.TempDir(), "proj")
	m.mu.Lock()
	folders := m.workspaceFoldersLocked()
	m.mu.Unlock()
	if len(folders) != 1 || folders[0]["name"] != "proj" {
		t.Fatalf("workspace folders = %+v", folders)
	}
	// currentEditorContext returns the focused doc after focus.
	if ctx := m.currentEditorContext(); ctx == nil {
		t.Fatal("currentEditorContext nil with focused doc")
	}
}

func TestCopilotCovExtraChatValidationAndProgress(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()), NewInstaller(t.TempDir()))
	if _, err := m.Chat(context.Background(), ChatRequest{Token: "", Message: "hi"}); err == nil {
		t.Fatal("empty token accepted")
	}
	if _, err := m.Chat(context.Background(), ChatRequest{Token: "t", Message: "  "}); err == nil {
		t.Fatal("empty message accepted")
	}
	if _, err := m.Chat(context.Background(), ChatRequest{Token: "t", Message: strings.Repeat("x", maxChatMessageBytes+1)}); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("too long message err = %v", err)
	}
	if _, err := m.Chat(context.Background(), ChatRequest{Token: "t", Message: "hi"}); err == nil || !strings.Contains(err.Error(), "not ready") {
		t.Fatalf("not ready err = %v", err)
	}
	if _, err := m.ChatModels(); err == nil || !strings.Contains(err.Error(), "not ready") {
		t.Fatalf("models not ready err = %v", err)
	}
	if _, err := m.SignIn(context.Background()); err == nil {
		t.Fatal("sign in without connection succeeded")
	}
	if err := m.SignOut(context.Background()); err == nil {
		t.Fatal("sign out without connection succeeded")
	}
	// ChatContext errors: selection without open doc, invalid selection.
	m.status.State = StateReady
	m.mu.Lock()
	m.current = &process{conn: lsp.NewConn(strings.NewReader(""), io.Discard, nil)}
	m.mu.Unlock()
	if _, err := m.Chat(context.Background(), ChatRequest{Token: "t1", Message: "hi", Selection: &ChatSelection{}}); err == nil || !strings.Contains(err.Error(), "no longer open") {
		t.Fatalf("selection without doc err = %v", err)
	}
	// Create a tracked doc with invalid selection range.
	root := t.TempDir()
	duri := lsp.FileURI(filepath.Join(root, "a.go"))
	m.DocumentOpened(OpenedDocument{ID: "doc", URI: duri, Root: root, RelativePath: "a.go", LanguageID: "go", Text: "line1\nline2"})
	if _, err := m.Chat(context.Background(), ChatRequest{Token: "t2", Message: "hi", DocumentID: "doc", Selection: &ChatSelection{StartLine: 0, StartCharacter: 0, EndLine: 99, EndCharacter: 0}}); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("invalid selection err = %v", err)
	}
	// Duplicate token active.
	op := &chatOperation{cancel: func() {}, done: make(chan struct{})}
	m.mu.Lock()
	m.chatOperations["dup"] = op
	m.mu.Unlock()
	if _, err := m.Chat(context.Background(), ChatRequest{Token: "dup", Message: "hi"}); err == nil || !strings.Contains(err.Error(), "already active") {
		t.Fatalf("duplicate token err = %v", err)
	}
	delete(m.chatOperations, "dup")

	// handleChatProgress branches.
	var events []ChatEvent
	m.SetEmitter(func(name string, payload any) {
		if name == "copilot.chat" {
			events = append(events, payload.(ChatEvent))
		}
	})
	op = &chatOperation{cancel: func() {}, done: make(chan struct{})}
	m.mu.Lock()
	m.chatOperations["tok"] = op
	m.mu.Unlock()
	m.handleChatProgress(jsonv1.RawMessage(`{bad`))
	m.handleChatProgress(jsonv1.RawMessage(`{"token":""}`))
	m.handleChatProgress(jsonv1.RawMessage(`{"token":"unknown","value":{}}`))
	m.handleChatProgress(jsonv1.RawMessage(`{"token":"tok","value":{bad`))
	m.handleChatProgress(jsonv1.RawMessage(`{"token":"tok","value":{"kind":"report","reply":"hello"}}`))
	m.handleChatProgress(jsonv1.RawMessage(`{"token":"tok","value":{"kind":"report","editAgentRounds":[{"reply":"first"},{"reply":"last"}]}}`))
	m.handleChatProgress(jsonv1.RawMessage(`{"token":"tok","value":{"kind":"report","result":{"error":"plain failure"}}}`))
	m.handleChatProgress(jsonv1.RawMessage(`{"token":"tok","value":{"kind":"report","result":{"error":{"message":"structured failure"}}}}`))
	m.handleChatProgress(jsonv1.RawMessage(`{"token":"tok","value":{"kind":"report","result":{"error":null}}}`))
	m.handleChatProgress(jsonv1.RawMessage(`{"token":"tok","value":{"kind":"end","conversationId":"c1","suggestedTitle":"Title"}}`))
	m.handleChatProgress(jsonv1.RawMessage(`{"token":"tok","value":{"kind":"end"}}`))
	if len(events) != 6 {
		t.Fatalf("events = %+v", events)
	}
	if events[0].Reply != "hello" || events[1].Reply != "last" || events[2].Error != "plain failure" || events[3].Error != "structured failure" || events[4].Error != "" {
		t.Fatalf("events = %+v", events)
	}
	if events[5].Kind != "end" || events[5].Title != "Title" || events[5].ConversationID != "c1" {
		t.Fatalf("end event = %+v", events[5])
	}
	if !op.ended {
		t.Fatal("end event did not finish operation")
	}
	if op.active() {
		t.Fatal("finished operation still active")
	}
	if op.finish() {
		t.Fatal("finish returned true twice")
	}
	// CancelChat when operation already finished.
	if m.CancelChat("tok") {
		t.Fatal("CancelChat on finished operation returned true")
	}
	// CancelChat publishes end event.
	op2 := &chatOperation{cancel: func() {}, done: make(chan struct{})}
	m.mu.Lock()
	m.chatOperations["tok2"] = op2
	m.mu.Unlock()
	if !m.CancelChat("tok2") {
		t.Fatal("CancelChat returned false")
	}
	if events[len(events)-1].Error != "Cancelled" || events[len(events)-1].Token != "tok2" {
		t.Fatalf("cancel event = %+v", events[len(events)-1])
	}
	// m.connection after clearing current returns error.
	m.mu.Lock()
	m.current = nil
	m.mu.Unlock()
	if _, err := m.connection(); err == nil {
		t.Fatal("connection without current succeeded")
	}
	if _, err := m.Chat(context.Background(), ChatRequest{Token: "tok3", Message: "hi"}); err == nil {
		t.Fatal("chat without connection succeeded")
	}
	// DestroyChat without connection returns silently.
	m.DestroyChat("conv")
}

func TestCopilotCovExtraSelectionManifestAndBoundedText(t *testing.T) {
	line := "A😀BC"
	for _, tc := range []struct {
		units, want int
	}{{-1, -1}, {0, 0}, {1, 1}, {2, -1}, {3, 5}, {5, 7}, {6, -1}} {
		if got := byteOffsetForUTF16(line, tc.units); got != tc.want {
			t.Errorf("byteOffsetForUTF16(%q,%d) = %d want %d", line, tc.units, got, tc.want)
		}
	}
	if _, ok := selectionText("a\nb", ChatSelection{StartLine: -1, EndLine: 0}); ok {
		t.Fatal("negative start accepted")
	}
	if _, ok := selectionText("a\nb", ChatSelection{StartLine: 1, EndLine: 0}); ok {
		t.Fatal("end before start accepted")
	}
	if _, ok := selectionText("a\nb", ChatSelection{StartLine: 0, EndLine: 5}); ok {
		t.Fatal("end past text accepted")
	}
	if _, ok := selectionText("abc", ChatSelection{StartLine: 0, StartCharacter: 2, EndCharacter: 1}); ok {
		t.Fatal("reversed single-line selection accepted")
	}
	if got, ok := selectionText("first\nsecond\nthird", ChatSelection{StartLine: 0, StartCharacter: 2, EndLine: 2, EndCharacter: 2}); !ok || got != "rst\nsecond\nth" {
		t.Fatalf("multiline selection = %q %v", got, ok)
	}
	if got := boundedText("short", 10); got != "short" {
		t.Fatalf("boundedText short = %q", got)
	}
	text := strings.Repeat("é", 10) // 20 bytes, cut at 3 splits the second rune
	truncated := boundedText(text, 3)
	if !strings.Contains(truncated, "truncated by adOmnia") || strings.ContainsRune(truncated, '\ufffd') {
		t.Fatalf("boundedText multibyte = %q", truncated)
	}

	// chatContext with document, selection and workspace.
	root := t.TempDir()
	m := NewManager(NewSettingsStore(t.TempDir()), NewInstaller(t.TempDir()))
	doc := &document{uri: lsp.FileURI(filepath.Join(root, "a.go")), root: root, path: filepath.Join(root, "a.go"), relativePath: "a.go", languageID: "go", version: 3, text: "line1\nline2\nline3"}
	m.documents[doc.uri] = doc
	m.byID["d"] = doc.uri
	m.root = root
	m.focusedURI = doc.uri
	message, docMap, folders, err := m.chatContext(ChatRequest{Message: "explain", DocumentID: "d", IncludeDocument: true, IncludeWorkspace: true, Selection: &ChatSelection{StartLine: 1, StartCharacter: 0, EndLine: 1, EndCharacter: 5}})
	if err != nil || !strings.Contains(message, "line2") || docMap == nil || len(folders) != 1 {
		t.Fatalf("chatContext = %q %+v %v %v", message, docMap, folders, err)
	}
	if docMap["position"].(map[string]int)["line"] != 1 {
		t.Fatalf("contextDoc position = %+v", docMap["position"])
	}
	if ctx := m.currentEditorContext(); ctx == nil {
		t.Fatal("currentEditorContext nil with focused doc")
	}
	// buildWorkspaceManifest: skipped dirs, unavailable root and limit.
	ws := t.TempDir()
	for _, name := range []string{"node_modules/x.js", ".git/HEAD", "vendor/v.go", "src/main.go", ".env"} {
		p := filepath.Join(ws, filepath.FromSlash(name))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("x"), 0o644)
	}
	manifest := buildWorkspaceManifest(ws)
	if !strings.Contains(manifest, "src/main.go") || strings.Contains(manifest, "node_modules") || strings.Contains(manifest, ".env") {
		t.Fatalf("manifest = %s", manifest)
	}
	if got := buildWorkspaceManifest(filepath.Join(ws, "missing")); !strings.Contains(got, "adomnia_workspace_manifest") {
		t.Fatalf("missing root manifest = %q", got)
	}
	many := t.TempDir()
	for i := range maxWorkspaceFiles + 2 {
		name := filepath.Join(many, "f"+strings.Repeat("x", i/100)+string(rune('a'+i%26))+string(rune('a'+(i/26)%26))+string(rune('a'+(i/676)%26))+".txt")
		if err := os.WriteFile(name, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	manifest = buildWorkspaceManifest(many)
	if !strings.Contains(manifest, "adomnia_workspace_manifest") || strings.Count(manifest, "\n") < 2 {
		t.Fatalf("limit manifest weird: %.80s", manifest)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCopilotCovExtraInstallerBranches(t *testing.T) {
	if (&Installer{goos: "windows", goarch: "amd64"}).binaryName() != "copilot-language-server.exe" {
		t.Fatal("windows binary name")
	}
	if (&Installer{goos: "linux", goarch: "amd64"}).binaryName() != "copilot-language-server" {
		t.Fatal("linux binary name")
	}
	if isExecutableFile(filepath.Join(t.TempDir(), "x")) {
		t.Fatal("missing file executable")
	}
	for version, want := range map[string]bool{"": false, "1.0.0": true, "1.0.0-beta": true, "1..0": false, "BAD": false, "a/b": false, strings.Repeat("1", 33): false} {
		if got := isValidVersion(version); got != want {
			t.Errorf("isValidVersion(%q) = %v want %v", version, got, want)
		}
	}
	installer := NewInstaller(t.TempDir())
	// Resolve custom missing.
	if _, err := installer.Resolve(Settings{BinaryPath: filepath.Join(t.TempDir(), "missing")}); err == nil || !strings.Contains(err.Error(), "custom") {
		t.Fatalf("missing custom binary err = %v", err)
	}
	// Resolve managed invalid current version falls through.
	_ = os.MkdirAll(installer.directory, 0o755)
	_ = os.WriteFile(filepath.Join(installer.directory, currentVersionFile), []byte("BAD/VERSION"), 0o644)
	if _, err := installer.Resolve(DefaultSettings()); !errors.Is(err, ErrServerNotInstalled) {
		t.Fatalf("managed invalid version err = %v", err)
	}
	// Resolve managed valid version.
	binDir := filepath.Join(installer.directory, "1.2.3")
	_ = os.MkdirAll(binDir, 0o755)
	binPath := filepath.Join(binDir, installer.binaryName())
	_ = os.WriteFile(binPath, []byte("x"), 0o755)
	_ = os.WriteFile(filepath.Join(installer.directory, currentVersionFile), []byte("1.2.3\n"), 0o644)
	if got, err := installer.Resolve(DefaultSettings()); err != nil || got.Path != binPath || got.Source != "managed" {
		t.Fatalf("managed resolve = %+v %v", got, err)
	}
	// Custom existing directory is rejected (not regular).
	dirCustom := t.TempDir()
	if _, err := installer.Resolve(Settings{BinaryPath: dirCustom}); err == nil {
		t.Fatal("directory as custom binary accepted")
	}
	// Custom existing file accepted.
	custom := filepath.Join(t.TempDir(), "server")
	_ = os.WriteFile(custom, []byte("x"), 0o755)
	if got, err := installer.Resolve(Settings{BinaryPath: custom}); err != nil || got.Source != "custom" {
		t.Fatalf("custom resolve = %+v %v", got, err)
	}
	// Install unsupported platform.
	badPlatform := &Installer{goos: "plan9", goarch: "mips", registry: "http://x/"}
	if _, err := badPlatform.Install(context.Background(), DefaultSettings(), nil); err == nil || !strings.Contains(err.Error(), "does not ship") {
		t.Fatalf("unsupported install err = %v", err)
	}
	// Install bad CA before any network.
	if _, err := installer.Install(context.Background(), Settings{CABundlePath: filepath.Join(t.TempDir(), "missing")}, nil); err == nil {
		t.Fatal("install with missing CA succeeded")
	}

	// latestRelease / download against local TLS server.
	makeServer := func(handler http.HandlerFunc) (*httptest.Server, Settings) {
		srv := httptest.NewTLSServer(handler)
		t.Cleanup(srv.Close)
		ca := filepath.Join(t.TempDir(), "ca.pem")
		_ = os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600)
		settings := DefaultSettings()
		settings.CABundlePath = ca
		return srv, settings
	}
	// Bad registry URL.
	if _, err := latestRelease(context.Background(), http.DefaultClient, "://bad", "pkg"); err == nil {
		t.Fatal("bad registry accepted")
	}
	// HTTP errors and malformed answers.
	tarball := fakeTarball(t, "package/copilot-language-server", []byte("binary"))
	var srv *httptest.Server
	var settings Settings
	srv, settings = makeServer(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasSuffix(p, "/latest") {
			switch {
			case strings.HasPrefix(p, "/status/"):
				w.WriteHeader(http.StatusInternalServerError)
			case strings.HasPrefix(p, "/badjson/"):
				_, _ = w.Write([]byte("{bad"))
			case strings.HasPrefix(p, "/nointegrity/"):
				_ = jsonutil.MarshalWrite(w, map[string]any{"version": "1.0.0", "dist": map[string]string{"tarball": "https://example.test/x.tgz"}})
			case strings.HasPrefix(p, "/badversion/"):
				_ = jsonutil.MarshalWrite(w, map[string]any{"version": "../evil", "dist": map[string]string{"tarball": "https://example.test/x.tgz", "integrity": "sha512-x"}})
			case strings.HasPrefix(p, "/badhost/"):
				_ = jsonutil.MarshalWrite(w, map[string]any{"version": "1.0.0", "dist": map[string]string{"tarball": "https://evil.test/x.tgz", "integrity": "sha512-x"}})
			case strings.HasPrefix(p, "/dl500/"):
				_ = jsonutil.MarshalWrite(w, map[string]any{"version": "1.0.0", "dist": map[string]string{"tarball": srv.URL + "/file500", "integrity": integrityPrefix + base64.StdEncoding.EncodeToString(make([]byte, 64))}})
			case strings.HasPrefix(p, "/dlok/"):
				_ = jsonutil.MarshalWrite(w, map[string]any{"version": "1.0.0", "dist": map[string]string{"tarball": srv.URL + "/file", "integrity": integrityPrefix + base64.StdEncoding.EncodeToString(sha512Sum(tarball))}})
			}
			return
		}
		switch p {
		case "/file500":
			w.WriteHeader(http.StatusBadGateway)
		case "/file":
			_, _ = w.Write(tarball)
		}
	})
	client, err := httpClient(settings)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/status/", "/badjson/", "/nointegrity/", "/badversion/", "/badhost/"} {
		if _, err := latestRelease(context.Background(), client, srv.URL+path, "@scope/pkg"); err == nil {
			t.Errorf("latestRelease %s succeeded", path)
		}
	}
	release, err := latestRelease(context.Background(), client, srv.URL+"/dl500/", "@scope/pkg")
	if err != nil {
		t.Fatal(err)
	}
	if err := download(context.Background(), client, release, io.Discard, nil); err == nil || !strings.Contains(err.Error(), "download failed") {
		t.Fatalf("download 500 err = %v", err)
	}
	release, err = latestRelease(context.Background(), client, srv.URL+"/dlok/", "@scope/pkg")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	var progress []InstallProgress
	if err := download(context.Background(), client, release, &buf, func(p InstallProgress) { progress = append(progress, p) }); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != len(tarball) {
		t.Fatalf("downloaded %d want %d", buf.Len(), len(tarball))
	}
	// Wrong integrity decode and mismatch.
	badIntegrity := release
	badIntegrity.Dist.Integrity = integrityPrefix + "!!!"
	if err := download(context.Background(), client, badIntegrity, io.Discard, nil); err == nil {
		t.Fatal("bad integrity base64 accepted")
	}
	wrongHash := release
	wrongHash.Dist.Integrity = integrityPrefix + base64.StdEncoding.EncodeToString(make([]byte, 64))
	if err := download(context.Background(), client, wrongHash, io.Discard, nil); err == nil {
		t.Fatal("wrong hash accepted")
	}
	// progressWriter with bytes.
	var pwProgress []InstallProgress
	pw := &progressWriter{total: 10, version: "v1", report: func(p InstallProgress) { pwProgress = append(pwProgress, p) }}
	_, _ = pw.Write([]byte("12345"))
	_, _ = pw.Write([]byte("67890"))
	if len(pwProgress) != 2 || pwProgress[1].Downloaded != 10 {
		t.Fatalf("progressWriter = %+v", pwProgress)
	}
	noReport := &progressWriter{total: 10}
	_, _ = noReport.Write([]byte("123"))

	// extractBinary errors and success.
	if err := extractBinary(filepath.Join(t.TempDir(), "missing.tgz"), "package/x", filepath.Join(t.TempDir(), "out")); err == nil {
		t.Fatal("missing archive accepted")
	}
	badGzip := filepath.Join(t.TempDir(), "bad.tgz")
	_ = os.WriteFile(badGzip, []byte("not gzip"), 0o600)
	if err := extractBinary(badGzip, "package/x", filepath.Join(t.TempDir(), "out")); err == nil || !strings.Contains(err.Error(), "invalid archive") {
		t.Fatalf("bad gzip err = %v", err)
	}
	// Valid gzip tar without the expected entry.
	var without bytes.Buffer
	gz := gzip.NewWriter(&without)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "other.txt", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	_ = gz.Close()
	noEntry := filepath.Join(t.TempDir(), "noentry.tgz")
	_ = os.WriteFile(noEntry, without.Bytes(), 0o600)
	if err := extractBinary(noEntry, "package/x", filepath.Join(t.TempDir(), "out")); err == nil || !strings.Contains(err.Error(), "does not contain") {
		t.Fatalf("missing entry err = %v", err)
	}
	// Corrupt tar after gzip.
	var corrupt bytes.Buffer
	gz = gzip.NewWriter(&corrupt)
	_, _ = gz.Write([]byte("# not a tar"))
	_ = gz.Close()
	corruptPath := filepath.Join(t.TempDir(), "corrupt.tgz")
	_ = os.WriteFile(corruptPath, corrupt.Bytes(), 0o600)
	if err := extractBinary(corruptPath, "package/x", filepath.Join(t.TempDir(), "out")); err == nil || !strings.Contains(err.Error(), "invalid archive") {
		t.Fatalf("corrupt tar err = %v", err)
	}
	// Destination unwritable (parent missing).
	good := filepath.Join(t.TempDir(), "good.tgz")
	_ = os.WriteFile(good, fakeTarball(t, "package/copilot-language-server", []byte("binary")), 0o600)
	if err := extractBinary(good, "package/copilot-language-server", filepath.Join(t.TempDir(), "missing", "out")); err == nil {
		t.Fatal("extract into missing directory succeeded")
	}
	destFile := filepath.Join(t.TempDir(), "out")
	if err := extractBinary(good, "package/copilot-language-server", destFile); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(destFile); string(data) != "binary" {
		t.Fatalf("extracted = %q", data)
	}
	// Install failure when current version file cannot be written: make current a directory.
	installer2, settings2 := fakeRegistry(t, tarball, integrityOf(tarball))
	_ = os.MkdirAll(filepath.Join(installer2.directory, currentVersionFile), 0o755)
	if _, err := installer2.Install(context.Background(), settings2, nil); err == nil {
		t.Fatal("install with current dir succeeded")
	}
}

func sha512Sum(data []byte) []byte {
	sum := sha512.Sum512(data)
	return sum[:]
}

func TestCopilotCovExtraManagerAndChatFlow(t *testing.T) {
	// Manager Start with blank root returns nil without launching.
	manager := newFakeManager(t, DefaultProfile())
	manager.mu.Lock()
	manager.root = "   "
	manager.mu.Unlock()
	if err := manager.Start(); err != nil {
		t.Fatalf("Start blank root = %v", err)
	}
	// SetActiveWorkspace starts when enabled and root is set.
	root := t.TempDir()
	manager.SetActiveWorkspace(root)
	waitFor(t, func() bool { return manager.Status().State == StateReady }, "ready after workspace")
	// Start again while running returns nil.
	if err := manager.Start(); err != nil {
		t.Fatal(err)
	}
	// SetActiveWorkspace changed profile stops and restarts.
	otherRoot := t.TempDir()
	settings := manager.Settings()
	work, _ := NewProfile("work", "Work", "company.ghe.com")
	settings.Profiles = append(settings.Profiles, work)
	settings.WorkspaceProfiles[otherRoot] = "work"
	if _, err := manager.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	manager.SetActiveWorkspace(otherRoot)
	waitFor(t, func() bool {
		return manager.Status().Profile.Host == "company.ghe.com" && manager.Status().State == StateReady
	}, "restarted on work profile")
	// SaveSettings disabling stops and sets disabled.
	settings = manager.Settings()
	settings.Enabled = false
	if _, err := manager.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	if manager.Status().State != StateDisabled {
		t.Fatalf("state after disable = %v", manager.Status().State)
	}
	// Log cap.
	for range maxLogLines + 5 {
		manager.appendLog("line")
	}
	if got := len(manager.Log()); got != maxLogLines {
		t.Fatalf("log lines = %d", got)
	}
	manager.Shutdown()
	manager.Shutdown()

	// Chat flow with fake server: create, follow-up (conversationId/turnId), default model cached.
	manager = startFakeManager(t, DefaultProfile(), t.TempDir())
	var events []ChatEvent
	manager.SetEmitter(func(name string, payload any) {
		if name == "copilot.chat" {
			events = append(events, payload.(ChatEvent))
		}
	})
	first, err := manager.Chat(context.Background(), ChatRequest{Token: "flow-1", Message: "hello"})
	if err != nil || first.ConversationID != "conversation-1" || first.Model != "auto" {
		t.Fatalf("first chat = %+v %v", first, err)
	}
	waitFor(t, func() bool { return len(events) >= 4 }, "first chat events")
	second, err := manager.Chat(context.Background(), ChatRequest{Token: "flow-2", Message: "follow", ConversationID: "conversation-1", TurnID: "turn-1"})
	if err != nil || second.TurnID != "turn-2" || second.Model != "auto" {
		t.Fatalf("follow-up chat = %+v %v", second, err)
	}
	waitFor(t, func() bool { return len(events) >= 6 }, "follow-up events")
	// Chat context with doc + selection + workspace on live server.
	docRoot := t.TempDir()
	uri := lsp.FileURI(filepath.Join(docRoot, "a.go"))
	manager.root = docRoot
	manager.DocumentOpened(OpenedDocument{ID: "live", URI: uri, Root: docRoot, RootName: "demo", RelativePath: "a.go", LanguageID: "go", Text: "package main\nfunc main() {}\n"})
	// DocumentChanged invalid version and oversized/valid.
	manager.DocumentChanged("live", 1, "ignored")
	manager.DocumentChanged("live", 2, "package main\nfunc main() { /* changed */ }\n")
	resp, err := manager.Chat(context.Background(), ChatRequest{Token: "flow-3", Message: "explain", DocumentID: "live", IncludeDocument: true, IncludeWorkspace: true, Selection: &ChatSelection{StartLine: 1, StartCharacter: 0, EndLine: 1, EndCharacter: 12}})
	if err != nil || resp.ConversationID != "conversation-1" {
		t.Fatalf("context chat = %+v %v", resp, err)
	}
	// InlineCompletion with stale version returns empty and with valid version works.
	if items, err := manager.InlineCompletion(context.Background(), InlineCompletionRequest{DocumentID: "live", Version: 99, Line: 1, Column: 1}); err != nil || len(items) != 0 {
		t.Fatalf("stale inline = %v %v", items, err)
	}
	if items, err := manager.InlineCompletion(context.Background(), InlineCompletionRequest{DocumentID: "live", Line: 1, Column: 1}); err != nil || len(items) != 1 {
		t.Fatalf("inline = %v %v", items, err)
	}
	// InlineCompletion for excluded/unknown doc.
	if _, err := manager.InlineCompletion(context.Background(), InlineCompletionRequest{DocumentID: "ghost"}); !errors.Is(err, ErrExcluded) {
		t.Fatalf("unknown doc inline err = %v", err)
	}
	// ChatModels empty not possible with fake; check ready path.
	if models, err := manager.ChatModels(); err != nil || len(models) != 2 {
		t.Fatalf("models = %+v %v", models, err)
	}
	// checkStatus direct call.
	manager.checkStatus()
	// applyAuthStatus transitions.
	status := Status{Profile: DefaultProfile()}
	applyAuthStatus(&status, "Weird", "")
	if status.State != StateError || status.Message != "Weird" {
		t.Fatalf("unknown auth status = %+v", status)
	}
	_ = time.Second
}
