package codestudio

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/activity"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
)

// startFakeGoplsSession opens a trusted Go project whose gopls is this test binary acting as the fake
// language server (idetest.Main), and waits for it to be ready.
func startFakeGoplsSession(t *testing.T) (*Service, string, OpenDocument) {
	t.Helper()
	t.Setenv(fakeGoplsEnv, "1")
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.test/wrappers\n\ngo 1.22\n")
	writeFixtureFile(t, root, "main.go", "package main\n\nfunc main() {}\n")
	t.Setenv("ADOMNIA_FAKE_LSP_ROOT", root)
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
	if err := service.ConfigureGopls(id, os.Args[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartLanguageServerFromUser(id, LanguageServerSettings{}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		status, err := service.LanguageServerStatus(id)
		if err != nil {
			t.Fatal(err)
		}
		if status.State == LanguageServerReady {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("fake gopls not ready: %+v", status)
		}
		time.Sleep(20 * time.Millisecond)
	}
	document, err := service.OpenDocument(id, "main.go")
	if err != nil {
		t.Fatal(err)
	}
	return service, id, document
}

func TestLanguageServerWrappersRouteThroughTheRunningServer(t *testing.T) {
	service, id, document := startFakeGoplsSession(t)
	ctx := context.Background()
	doc := string(document.Document.ID)

	checkNavigationQueries(t, service, ctx, id, doc, document.Document.Version)
	checkEditQueries(t, service, ctx, id, doc)
	checkDecorationQueries(t, service, ctx, id, doc)

	logLines, err := service.LanguageServerLog(id)
	if err != nil || !strings.Contains(strings.Join(logLines, "\n"), "OPENED") {
		t.Fatalf("the server log does not show the opened document: %v %v", logLines, err)
	}

	service.EnableMemoryBudget(0)
	service.SetActivityManager(nil)
	service.SetActivityManager(activity.NewManager())

	if err := service.CloseDocument(id, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Completion(ctx, id, doc, 1, 1); err == nil {
		t.Fatal("a closed document still reached the language server")
	}
	if err := service.StopLanguageServer(id); err != nil {
		t.Fatal(err)
	}
	if status, _ := service.LanguageServerStatus(id); status.State == LanguageServerReady {
		t.Fatalf("server still ready after stop: %+v", status)
	}
	if service.lsp.UserPinned(SessionID(id), golang.ID) {
		t.Fatal("an explicit stop must clear the user pin")
	}
}

func TestLanguageServerWrappersRejectUnknownSessionsAndBadSettings(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if err := service.StopLanguageServer("missing"); err == nil {
		t.Fatal("stop accepted an unknown session")
	}
	if _, err := service.LanguageServerStatus("missing"); err == nil {
		t.Fatal("status accepted an unknown session")
	}
	if _, err := service.LanguageServerLog("missing"); err == nil {
		t.Fatal("log accepted an unknown session")
	}
	if _, err := service.HierarchyPreview("missing", "x"); err == nil {
		t.Fatal("hierarchy preview accepted an unknown session")
	}
	if _, err := service.OpenExternalDocument("missing", "x"); err == nil {
		t.Fatal("external document accepted an unknown session")
	}
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.test/bad\n")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.StartLanguageServer(id, LanguageServerSettings{MemoryLimitMiB: 5}); err == nil || !strings.Contains(err.Error(), "128") {
		t.Fatalf("memory limit out of range accepted: %v", err)
	}
	if _, err := service.RestartLanguageServer(id, LanguageServerSettings{}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("restart of an untrusted project: %v", err)
	}
	// Without a detected SDK, the Go sources outside the project are not browsable.
	if _, err := service.OpenExternalDocument(id, root+"/elsewhere.go"); err == nil || !strings.Contains(err.Error(), "detect the Go SDK") {
		t.Fatalf("external document without SDK: %v", err)
	}
	if err := service.ProtectLanguageServer("missing", golang.ID); err == nil {
		t.Fatal("protect accepted an unknown session")
	}
}

// checkNavigationQueries: completion, hover, signature, locations, symbols and rename against the fake server.
func checkNavigationQueries(t *testing.T, service *Service, ctx context.Context, id, doc string, version int) {
	t.Helper()
	completion, err := service.Completion(ctx, id, doc, 3, 1)
	if err != nil || len(completion.Items) != 0 || completion.Version != version {
		t.Fatalf("completion = %+v, %v", completion, err)
	}
	if hover, err := service.Hover(ctx, id, doc, 3, 6); err != nil || hover.Markdown != "" {
		t.Fatalf("hover = %+v, %v", hover, err)
	}
	if signature, err := service.SignatureHelp(ctx, id, doc, 3, 6); err != nil || len(signature.Signatures) != 0 {
		t.Fatalf("signature = %+v, %v", signature, err)
	}
	for _, kind := range []string{"definition", "references"} {
		if locations, err := service.Locations(ctx, id, doc, kind, 3, 6); err != nil || len(locations) != 0 {
			t.Fatalf("%s = %+v, %v", kind, locations, err)
		}
	}
	if symbols, err := service.DocumentSymbols(ctx, id, doc); err != nil || len(symbols.Symbols) != 0 {
		t.Fatalf("symbols = %+v, %v", symbols, err)
	}
	// The fake server answers workspace/symbol with one symbol in main.go.
	workspace, err := service.WorkspaceSymbols(ctx, id, "Healthy")
	if err != nil || len(workspace) != 1 || workspace[0].Name != "HealthySymbol" {
		t.Fatalf("workspace symbols = %+v, %v", workspace, err)
	}
	if _, err := service.PrepareRename(ctx, id, doc, 3, 6); err == nil {
		t.Fatal("prepare rename on a null answer must explain that nothing can be renamed")
	}
	if change, err := service.Rename(ctx, id, doc, 3, 6, "start"); err == nil && len(change.Files) != 0 {
		t.Fatalf("rename with no edits produced files: %+v", change)
	}
}

// checkEditQueries: formatting, code actions, organize imports and change signature produce no stray edits.
func checkEditQueries(t *testing.T, service *Service, ctx context.Context, id, doc string) {
	t.Helper()
	if format, err := service.FormatDocument(ctx, id, doc); err != nil || len(format.Edits) != 0 {
		t.Fatalf("format = %+v, %v", format, err)
	}
	selection := EditorRange{StartLine: 1, StartColumn: 1, EndLine: 1, EndColumn: 1}
	if actions, err := service.CodeActions(ctx, id, doc, selection, nil); err != nil || len(actions) != 0 {
		t.Fatalf("code actions = %+v, %v", actions, err)
	}
	organized, err := service.OrganizeImports(ctx, id, doc)
	if err != nil || organized.Label != "Organize imports" || len(organized.Files) != 0 {
		t.Fatalf("organize imports = %+v, %v", organized, err)
	}
	if _, err := service.ResolveCodeAction(ctx, id, "missing-action"); err == nil {
		t.Fatal("an unknown code action was resolved")
	}
	// No change-signature command is offered by the server: the preview is empty, nothing is written.
	if change, err := service.ChangeSignature(ctx, id, doc, selection, []int{0}, nil); err == nil && len(change.Files) != 0 {
		t.Fatalf("change signature without server edits produced files: %+v", change)
	}
}

// checkDecorationQueries: semantic tokens, inlay hints, highlights, hierarchy and markers.
func checkDecorationQueries(t *testing.T, service *Service, ctx context.Context, id, doc string) {
	t.Helper()
	if tokens, err := service.SemanticTokens(ctx, id, doc); err != nil || len(tokens.Data) != 0 {
		t.Fatalf("semantic tokens = %+v, %v", tokens, err)
	}
	if hints, err := service.InlayHints(ctx, id, doc, EditorRange{StartLine: 1, StartColumn: 1, EndLine: 3, EndColumn: 1}); err != nil || len(hints.Hints) != 0 {
		t.Fatalf("inlay hints = %+v, %v", hints, err)
	}
	if highlights, err := service.DocumentHighlights(ctx, id, doc, 3, 6); err != nil || len(highlights.Highlights) != 0 {
		t.Fatalf("highlights = %+v, %v", highlights, err)
	}
	if recursive, err := service.RecursiveCalls(ctx, id, doc); err != nil || len(recursive.Calls) != 0 {
		t.Fatalf("recursive calls = %+v, %v", recursive, err)
	}
	if items, err := service.PrepareHierarchy(ctx, id, doc, "call", 3, 6); err != nil || len(items) != 0 {
		t.Fatalf("hierarchy = %+v, %v", items, err)
	}
	if _, err := service.ExpandHierarchy(ctx, id, "incoming", "not-a-token"); err == nil {
		t.Fatal("an invalid hierarchy token was expanded")
	}
	if _, err := service.HierarchyPreview(id, "not-a-token"); err == nil {
		t.Fatal("an invalid hierarchy token was previewed")
	}
	if quick, err := service.QuickDefinition(ctx, id, doc, 3, 6); err != nil || quick.Found {
		t.Fatalf("quick definition without a definition = %+v, %v", quick, err)
	}
	if markers, err := service.ImplementationMarkers(ctx, id, doc); err != nil || len(markers) != 0 {
		t.Fatalf("implementation markers = %+v, %v", markers, err)
	}
}
