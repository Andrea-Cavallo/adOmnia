package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

const mainSource = "package main\n\nfunc main() {\n\tmain()\n}\n"

func TestCompletionAcceptsListAndArrayAnswers(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, _ := h.open(t, "main.go", mainSource)
	edit := lsp.TextEdit{Range: lspRange(3, 1, 3, 3), NewText: "fmt.Println"}
	h.server.answer("textDocument/completion", lsp.CompletionList{IsIncomplete: true, Items: []lsp.CompletionItem{
		{Label: "Println", Kind: 3, Documentation: jsonv1.RawMessage(`{"kind":"markdown","value":"prints"}`), InsertTextFormat: 2, TextEdit: &edit, Tags: []int{1}},
		{Label: "plain", Documentation: jsonv1.RawMessage(`"text doc"`)},
	}})
	result, err := h.manager.Completion(context.Background(), h.session.ID, id, 4, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Incomplete || len(result.Items) != 2 || result.Version != 1 {
		t.Fatalf("result = %+v", result)
	}
	first, second := result.Items[0], result.Items[1]
	if first.InsertText != "fmt.Println" || !first.Snippet || !first.Deprecated || first.Documentation != "prints" || first.Range == nil || first.Range.StartLine != 4 {
		t.Fatalf("first = %+v", first)
	}
	if second.InsertText != "plain" || second.Documentation != "text doc" {
		t.Fatalf("second = %+v", second)
	}

	// The array form, capped at maxCompletionItems.
	items := make([]lsp.CompletionItem, maxCompletionItems+5)
	for index := range items {
		items[index] = lsp.CompletionItem{Label: fmt.Sprintf("item%d", index)}
	}
	h.server.answer("textDocument/completion", items)
	result, err = h.manager.Completion(context.Background(), h.session.ID, id, 4, 2)
	if err != nil || len(result.Items) != maxCompletionItems || !result.Incomplete {
		t.Fatalf("capped = %d items, incomplete %v, %v", len(result.Items), result.Incomplete, err)
	}
}

func TestHoverAndSignatureHelp(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, _ := h.open(t, "main.go", mainSource)

	hover, err := h.manager.Hover(context.Background(), h.session.ID, id, 3, 6)
	if err != nil || hover.Markdown != "" || hover.Range != nil {
		t.Fatalf("empty hover = %+v, %v", hover, err)
	}
	hoverRange := lspRange(2, 5, 2, 9)
	h.server.answer("textDocument/hover", lsp.Hover{Contents: lsp.MarkupContent{Kind: "markdown", Value: "func main()"}, Range: &hoverRange})
	hover, err = h.manager.Hover(context.Background(), h.session.ID, id, 3, 6)
	if err != nil || hover.Markdown != "func main()" || hover.Range == nil || hover.Range.StartColumn != 6 {
		t.Fatalf("hover = %+v, %v", hover, err)
	}

	signature, err := h.manager.SignatureHelp(context.Background(), h.session.ID, id, 4, 6)
	if err != nil || len(signature.Signatures) != 0 {
		t.Fatalf("empty signature = %+v, %v", signature, err)
	}
	h.server.answer("textDocument/signatureHelp", lsp.SignatureHelp{ActiveParameter: 1, Signatures: []lsp.SignatureInformation{{
		Label: "Add(a int, bé int)", Documentation: jsonv1.RawMessage(`"adds"`),
		Parameters: []lsp.ParameterInformation{
			{Label: jsonv1.RawMessage(`"a int"`), Documentation: jsonv1.RawMessage(`{"kind":"plaintext","value":"first"}`)},
			{Label: jsonv1.RawMessage(`[11,17]`)},
			{Label: jsonv1.RawMessage(`[20,2]`)},
			{Label: jsonv1.RawMessage(`{}`)},
		},
	}}})
	signature, err = h.manager.SignatureHelp(context.Background(), h.session.ID, id, 4, 6)
	if err != nil || signature.ActiveParameter != 1 || len(signature.Signatures) != 1 {
		t.Fatalf("signature = %+v, %v", signature, err)
	}
	parameters := signature.Signatures[0].Parameters
	if signature.Signatures[0].Documentation != "adds" || parameters[0].Label != "a int" || parameters[0].Documentation != "first" ||
		parameters[1].Label != "bé int" || parameters[2].Label != "" || parameters[3].Label != "" {
		t.Fatalf("parameters = %+v", parameters)
	}
}

func TestLocationsDecodeEveryShapeAndClassifyUsages(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, path := h.open(t, "main.go", mainSource)
	uri := lsp.FileURI(path)
	other := filepath.Join(h.root, "other.go")
	writeFixtureFile(t, h.root, "other.go", "package main\n\nvar x = 1\n")

	if _, err := h.manager.Locations(context.Background(), h.session.ID, id, "nowhere", 1, 1); err == nil {
		t.Fatal("unsupported kind accepted")
	}
	h.server.answer("textDocument/definition", lsp.Location{URI: uri, Range: lspRange(2, 5, 2, 9)})
	locations, err := h.manager.Locations(context.Background(), h.session.ID, id, "definition", 4, 2)
	if err != nil || len(locations) != 1 || locations[0].Preview != "func main() {" || locations[0].RelativePath != "main.go" {
		t.Fatalf("definition = %+v, %v", locations, err)
	}

	var referenceParams struct {
		Context struct {
			IncludeDeclaration bool `json:"includeDeclaration"`
		} `json:"context"`
	}
	h.server.handle("textDocument/references", func(params jsonv1.RawMessage) (any, error) {
		_ = json.Unmarshal(params, &referenceParams) // checked below
		return []any{
			lsp.LocationLink{TargetURI: lsp.FileURI(other), TargetSelectionRange: lspRange(2, 4, 2, 5)},
			lsp.Location{URI: uri, Range: lspRange(3, 1, 3, 5)},
			map[string]any{"bogus": true},
		}, nil
	})
	locations, err = h.manager.Locations(context.Background(), h.session.ID, id, "references", 4, 2)
	if err != nil || len(locations) != 2 {
		t.Fatalf("references = %+v, %v", locations, err)
	}
	if !referenceParams.Context.IncludeDeclaration {
		t.Fatal("references did not include the declaration")
	}
	if locations[0].Path != path || locations[0].Usage != "read@3:1" || locations[1].Preview != "var x = 1" {
		t.Fatalf("classified = %+v", locations)
	}

	h.server.answer("textDocument/implementation", nil)
	if locations, err = h.manager.Locations(context.Background(), h.session.ID, id, "implementation", 1, 1); err != nil || len(locations) != 0 {
		t.Fatalf("null answer = %+v, %v", locations, err)
	}
}

func TestDecodeLocationsRejectsMalformedAnswers(t *testing.T) {
	for _, raw := range []string{"", "null", `{"uri":1}`, `"text"`} {
		if got := decodeLocations(jsonv1.RawMessage(raw)); len(got) != 0 {
			t.Fatalf("decodeLocations(%q) = %+v", raw, got)
		}
	}
}

func TestDocumentSymbolsAndRecursiveCalls(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, path := h.open(t, "main.go", mainSource)
	uri := lsp.FileURI(path)
	h.server.answer("textDocument/documentSymbol", []lsp.DocumentSymbol{
		{Name: "main", Kind: lspSymbolFunction, Range: lspRange(2, 0, 4, 1), SelectionRange: lspRange(2, 5, 2, 9)},
		{Name: "T", Kind: 23, Children: []lsp.DocumentSymbol{{Name: "Walk", Kind: lspSymbolMethod, SelectionRange: lspRange(7, 1, 7, 5)}}},
	})
	self := callHierarchyItem{Name: "main", Kind: lspSymbolFunction, URI: uri, SelectionRange: lspRange(2, 5, 2, 9)}
	h.server.handle("textDocument/prepareCallHierarchy", func(params jsonv1.RawMessage) (any, error) {
		var request lsp.TextDocumentPositionParams
		if err := json.Unmarshal(params, &request); err != nil {
			return nil, err
		}
		if request.Position.Line == 2 {
			return []callHierarchyItem{self}, nil
		}
		return []callHierarchyItem{}, nil
	})
	h.server.answer("callHierarchy/outgoingCalls", []map[string]any{
		{"to": self, "fromRanges": []lsp.Range{lspRange(3, 1, 3, 5)}},
		{"to": callHierarchyItem{Name: "other", URI: uri}, "fromRanges": []lsp.Range{lspRange(9, 0, 9, 1)}},
	})
	symbols, version, err := h.manager.DocumentSymbols(context.Background(), h.session.ID, id)
	if err != nil || version != 1 || len(symbols) != 2 || symbols[1].Children[0].Name != "Walk" {
		t.Fatalf("symbols = %+v, %v", symbols, err)
	}
	calls, err := h.manager.RecursiveCalls(context.Background(), h.session.ID, id)
	if err != nil || len(calls.Calls) != 1 || calls.Calls[0].Function != "main" || calls.Calls[0].Range.StartLine != 4 {
		t.Fatalf("recursive calls = %+v, %v", calls, err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.manager.RecursiveCalls(cancelled, h.session.ID, id); err == nil {
		t.Fatal("a cancelled request returned calls")
	}
}

func TestRenameAndFormatProduceAPreview(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, path := h.open(t, "main.go", mainSource)
	uri := lsp.FileURI(path)

	if _, err := h.manager.PrepareRename(context.Background(), h.session.ID, id, 3, 6); err == nil {
		t.Fatal("a null prepareRename was accepted")
	}
	h.server.handle("textDocument/prepareRename", func(jsonv1.RawMessage) (any, error) {
		return nil, &lsp.ResponseError{Code: -32600, Message: "Renaming this element is not supported."}
	})
	if _, err := h.manager.PrepareRename(context.Background(), h.session.ID, id, 3, 6); err == nil || !strings.Contains(err.Error(), "place the cursor") {
		t.Fatalf("a refused prepareRename must say what to do: %v", err)
	}
	h.server.answer("textDocument/prepareRename", lsp.PrepareRenameResult{Range: lspRange(2, 5, 2, 9), Placeholder: "main"})
	target, err := h.manager.PrepareRename(context.Background(), h.session.ID, id, 3, 6)
	if err != nil || target.Placeholder != "main" || target.Range.StartColumn != 6 {
		t.Fatalf("target = %+v, %v", target, err)
	}

	h.server.answer("textDocument/prepareRename", lspRange(2, 5, 2, 9)) // JDT LS answers with a plain range
	target, err = h.manager.PrepareRename(context.Background(), h.session.ID, id, 3, 6)
	if err != nil || target.Placeholder != "main" || target.Range.StartColumn != 6 {
		t.Fatalf("plain range target = %+v, %v", target, err)
	}

	if _, err := h.manager.Rename(context.Background(), h.session.ID, id, 3, 6, "  "); err == nil {
		t.Fatal("an empty name was accepted")
	}
	change, err := h.manager.Rename(context.Background(), h.session.ID, id, 3, 6, "start")
	if err != nil || len(change.Files) != 0 {
		t.Fatalf("null rename = %+v, %v", change, err)
	}
	h.server.answer("textDocument/rename", lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{uri: {
		{Range: lspRange(2, 5, 2, 9), NewText: "start"}, {Range: lspRange(3, 1, 3, 5), NewText: "start"},
	}}})
	change, err = h.manager.Rename(context.Background(), h.session.ID, id, 3, 6, "start")
	if err != nil || change.Label != "Rename to start" || len(change.Files) != 1 {
		t.Fatalf("rename = %+v, %v", change, err)
	}
	if file := change.Files[0]; file.DocumentID != id || !strings.Contains(file.NewContent, "func start() {\n\tstart()") || file.OriginalContent != mainSource {
		t.Fatalf("file change = %+v", file)
	}

	h.server.answer("textDocument/formatting", []lsp.TextEdit{{Range: lspRange(0, 0, 0, 0), NewText: "// formatted\n"}})
	edits, version, err := h.manager.Format(context.Background(), h.session.ID, id)
	if err != nil || version != 1 || len(edits) != 1 || edits[0].Text != "// formatted\n" {
		t.Fatalf("format = %+v, %v", edits, err)
	}
}

func TestWorkspaceChangeRejectsUnsafeEdits(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	outside := filepath.Join(t.TempDir(), "x.go")
	if _, err := h.manager.workspaceChange(h.state, "x", lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{lsp.FileURI(outside): {{NewText: "x"}}}}); err == nil {
		t.Fatal("an edit outside the project was accepted")
	}
	writeFixtureFile(t, h.root, "exists.go", "package main\n")
	create := jsonv1.RawMessage(`{"kind":"create","uri":"` + lsp.FileURI(filepath.Join(h.root, "exists.go")) + `"}`)
	if _, err := h.manager.workspaceChange(h.state, "x", lsp.WorkspaceEdit{DocumentChanges: []jsonv1.RawMessage{create}}); err == nil {
		t.Fatal("a create over an existing file was accepted")
	}
	rename := jsonv1.RawMessage(`{"kind":"rename","oldUri":"a","newUri":"b"}`)
	if _, err := h.manager.workspaceChange(h.state, "x", lsp.WorkspaceEdit{DocumentChanges: []jsonv1.RawMessage{rename}}); err == nil {
		t.Fatal("a rename outside the project was accepted")
	}
	writeFixtureFile(t, h.root, "old.go", "package old\n")
	oldURI, takenURI := lsp.FileURI(filepath.Join(h.root, "old.go")), lsp.FileURI(filepath.Join(h.root, "exists.go"))
	moveTo := func(uri string) (WorkspaceChange, error) {
		return h.manager.workspaceChange(h.state, "move", lsp.WorkspaceEdit{DocumentChanges: []jsonv1.RawMessage{
			jsonv1.RawMessage(`{"kind":"rename","oldUri":"` + oldURI + `","newUri":"` + uri + `"}`),
			jsonv1.RawMessage(`{"textDocument":{"uri":"` + uri + `"},"edits":[{"range":{"start":{"line":0,"character":8},"end":{"line":0,"character":11}},"newText":"new"}]}`),
		}})
	}
	if _, err := moveTo(takenURI); err == nil {
		t.Fatal("a rename over an existing file was accepted")
	}
	moved, err := moveTo(lsp.FileURI(filepath.Join(h.root, "new.go")))
	if err != nil || len(moved.Files) != 1 || moved.Files[0].RelativePath != "old.go" || moved.Files[0].RenamedTo != "new.go" || moved.Files[0].NewContent != "package new\n" {
		t.Fatalf("file rename = %+v, %v", moved, err)
	}
	fresh := lsp.FileURI(filepath.Join(h.root, "fresh.go"))
	created := jsonv1.RawMessage(`{"kind":"create","uri":"` + fresh + `"}`)
	change, err := h.manager.workspaceChange(h.state, "new", lsp.WorkspaceEdit{
		DocumentChanges: []jsonv1.RawMessage{created},
		Changes:         map[string][]lsp.TextEdit{fresh: {{NewText: "package main\n"}}},
	})
	if err != nil || len(change.Files) != 1 || !change.Files[0].Created || change.Files[0].NewContent != "package main\n" {
		t.Fatalf("create = %+v, %v", change, err)
	}
}

func TestCodeActionsResolveThroughEditDataAndCommand(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{HiddenCodeActionKinds: []string{"source.doc"}})
	id, path := h.open(t, "main.go", mainSource)
	uri := lsp.FileURI(path)
	edit := lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{uri: {{Range: lspRange(0, 0, 0, 0), NewText: "// fixed\n"}}}}
	// A diagnostic on the requested lines travels with the request.
	h.state.mu.Lock()
	h.state.diagnostics[uri] = []lsp.Diagnostic{{Range: lspRange(3, 0, 3, 4), Message: "here"}, {Range: lspRange(40, 0, 40, 1), Message: "far"}}
	h.state.mu.Unlock()
	var sentDiagnostics int
	h.server.handle("textDocument/codeAction", func(params jsonv1.RawMessage) (any, error) {
		var request struct {
			Context struct {
				Diagnostics []lsp.Diagnostic `json:"diagnostics"`
				Only        []string         `json:"only"`
			} `json:"context"`
		}
		if err := json.Unmarshal(params, &request); err != nil {
			return nil, err
		}
		sentDiagnostics = len(request.Context.Diagnostics)
		return []any{
			lsp.CodeAction{Title: "Fix with edit", Kind: "quickfix", IsPreferred: true, Edit: &edit},
			lsp.CodeAction{Title: "Resolve later", Kind: "refactor", Data: jsonv1.RawMessage(`{"id":1}`)},
			lsp.CodeAction{Title: "Run command", Kind: "source", Command: &lsp.Command{Command: "fix.all"}},
			lsp.Command{Title: "Bare command", Command: "bare"},
			lsp.CodeAction{Title: "Browse docs", Kind: "source.doc.open"},
			lsp.CodeAction{Title: "", Kind: "quickfix"},
			lsp.CodeAction{Title: "Nothing to run", Kind: "quickfix"},
			map[string]any{"title": "Disabled", "kind": "refactor", "edit": edit, "disabled": map[string]string{"reason": "not here"}},
		}, nil
	})
	entries, err := h.manager.CodeActions(context.Background(), h.session.ID, id, EditorRange{StartLine: 4, StartColumn: 1, EndLine: 4, EndColumn: 3}, []string{"quickfix"})
	if err != nil {
		t.Fatal(err)
	}
	if sentDiagnostics != 1 {
		t.Fatalf("diagnostics sent = %d, want 1", sentDiagnostics)
	}
	byTitle := map[string]CodeActionEntry{}
	for _, entry := range entries {
		byTitle[entry.Title] = entry
	}
	// "Disabled" is offered too (its reason is decoded by the lsp package).
	if len(entries) != 5 || !byTitle["Fix with edit"].Preferred || byTitle["Bare command"].ID == "" {
		t.Fatalf("entries = %+v", entries)
	}
	if _, hidden := byTitle["Browse docs"]; hidden {
		t.Fatal("a hidden kind was offered")
	}

	change, err := h.manager.ResolveCodeAction(context.Background(), h.session.ID, byTitle["Fix with edit"].ID)
	if err != nil || len(change.Files) != 1 || !strings.HasPrefix(change.Files[0].NewContent, "// fixed\n") {
		t.Fatalf("edit action = %+v, %v", change, err)
	}
	if _, err := h.manager.ResolveCodeAction(context.Background(), h.session.ID, byTitle["Fix with edit"].ID); err == nil {
		t.Fatal("a resolved action stayed in the cache")
	}

	h.server.answer("codeAction/resolve", lsp.CodeAction{Title: "Resolve later", Edit: &edit})
	if change, err = h.manager.ResolveCodeAction(context.Background(), h.session.ID, byTitle["Resolve later"].ID); err != nil || len(change.Files) != 1 {
		t.Fatalf("resolved action = %+v, %v", change, err)
	}

	// The command asks the client to apply an edit while it runs: that edit is the preview.
	h.server.handle("workspace/executeCommand", func(jsonv1.RawMessage) (any, error) {
		var applied map[string]any
		if err := h.server.conn.Call(context.Background(), "workspace/applyEdit", lsp.ApplyWorkspaceEditParams{Edit: edit}, &applied); err != nil {
			return nil, err
		}
		if applied["applied"] != true {
			return nil, fmt.Errorf("edit not applied: %v", applied)
		}
		return nil, nil
	})
	if change, err = h.manager.ResolveCodeAction(context.Background(), h.session.ID, byTitle["Run command"].ID); err != nil || change.Label != "Run command" || len(change.Files) != 1 {
		t.Fatalf("command action = %+v, %v", change, err)
	}
	if change, err = h.manager.ResolveCodeAction(context.Background(), h.session.ID, byTitle["Bare command"].ID); err != nil || len(change.Files) != 1 {
		t.Fatalf("bare command = %+v, %v", change, err)
	}
}

func TestResolveCodeActionWithoutEditOrCommand(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	h.state.mu.Lock()
	h.state.codeActions["noop"] = lsp.CodeAction{Title: "Nothing"}
	h.state.mu.Unlock()
	change, err := h.manager.ResolveCodeAction(context.Background(), h.session.ID, "noop")
	if err != nil || change.Label != "Nothing" || len(change.Files) != 0 {
		t.Fatalf("change = %+v, %v", change, err)
	}
}

func TestChangeSignatureValidatesAndRunsTheServerCommand(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, path := h.open(t, "main.go", mainSource)
	caret := EditorRange{StartLine: 3, StartColumn: 6, EndLine: 3, EndColumn: 6}
	if _, err := h.manager.ChangeSignature(context.Background(), h.session.ID, id, caret, []int{-1}, nil); err == nil {
		t.Fatal("a negative index was accepted")
	}
	if _, err := h.manager.ChangeSignature(context.Background(), h.session.ID, id, caret, nil, make([]int, maxSignatureItems+1)); err == nil {
		t.Fatal("too many results were accepted")
	}
	if _, err := h.manager.ChangeSignature(context.Background(), h.session.ID, id, caret, []int{0}, nil); err == nil {
		t.Fatal("a server without the command changed a signature")
	}
	h.state.mu.Lock()
	h.state.options.ChangeSignatureCommand = "gopls.change_signature"
	h.state.mu.Unlock()
	var command string
	h.server.handle("workspace/executeCommand", func(params jsonv1.RawMessage) (any, error) {
		var request struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(params, &request); err != nil {
			return nil, err
		}
		command = request.Command
		edit := lsp.WorkspaceEdit{DocumentChanges: []jsonv1.RawMessage{jsonv1.RawMessage(`{"textDocument":{"uri":"` + lsp.FileURI(path) + `","version":1},"edits":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"newText":"// sig\n"}]}`)}}
		return nil, h.server.conn.Call(context.Background(), "workspace/applyEdit", lsp.ApplyWorkspaceEditParams{Edit: edit}, nil)
	})
	change, err := h.manager.ChangeSignature(context.Background(), h.session.ID, id, caret, []int{1, 0}, []int{0})
	if err != nil || command != "gopls.change_signature" || len(change.Files) != 1 || !strings.HasPrefix(change.Files[0].NewContent, "// sig\n") {
		t.Fatalf("change = %+v, command %q, %v", change, command, err)
	}
}

func TestEditorDecorationsFromTheServer(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, _ := h.open(t, "main.go", mainSource)

	tokens, err := h.manager.SemanticTokens(context.Background(), h.session.ID, id)
	if err != nil || len(tokens.Data) != 0 {
		t.Fatalf("empty tokens = %+v, %v", tokens, err)
	}
	h.server.answer("textDocument/semanticTokens/full", map[string]any{"data": []uint32{2, 5, 4, 12, 0}})
	if tokens, err = h.manager.SemanticTokens(context.Background(), h.session.ID, id); err != nil || len(tokens.Data) != 5 {
		t.Fatalf("tokens = %+v, %v", tokens, err)
	}

	if _, err := h.manager.InlayHints(context.Background(), h.session.ID, id, EditorRange{StartLine: 5, EndLine: 2}); err == nil {
		t.Fatal("an inverted range was accepted")
	}
	h.server.answer("textDocument/inlayHint", []map[string]any{
		{"position": lsp.Position{Line: 3, Character: 6}, "label": "n:", "kind": 2, "paddingRight": true},
		{"position": lsp.Position{Line: 3, Character: 1}, "label": []map[string]string{{"value": "int"}, {"value": "64"}}, "kind": 1},
	})
	hints, err := h.manager.InlayHints(context.Background(), h.session.ID, id, EditorRange{StartLine: 1, StartColumn: 1, EndLine: 6, EndColumn: 1})
	if err != nil || len(hints.Hints) != 2 || hints.Hints[0].Label != "n:" || !hints.Hints[0].PaddingRight || hints.Hints[1].Label != "int64" || hints.Hints[1].Line != 4 {
		t.Fatalf("hints = %+v, %v", hints, err)
	}

	h.server.answer("textDocument/documentHighlight", []map[string]any{
		{"range": lspRange(2, 5, 2, 9), "kind": 1}, {"range": lspRange(3, 1, 3, 5), "kind": 2}, {"range": lspRange(3, 1, 3, 5), "kind": 3},
	})
	highlights, err := h.manager.DocumentHighlights(context.Background(), h.session.ID, id, 3, 6)
	if err != nil || len(highlights.Highlights) != 3 {
		t.Fatalf("highlights = %+v, %v", highlights, err)
	}
	for index, want := range []string{"text", "read", "write"} {
		if highlights.Highlights[index].Kind != want {
			t.Fatalf("highlight %d = %q, want %q", index, highlights.Highlights[index].Kind, want)
		}
	}
}

func TestFeaturesFailCleanlyWhenTheServerIsNotReady(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{Name: "fake-ls"})
	id, _ := h.open(t, "main.go", mainSource)
	h.state.mu.Lock()
	h.state.status.State = LanguageServerStarting
	h.state.mu.Unlock()
	ctx := context.Background()
	checks := map[string]error{}
	_, checks["completion"] = h.manager.Completion(ctx, h.session.ID, id, 1, 1)
	_, checks["hover"] = h.manager.Hover(ctx, h.session.ID, id, 1, 1)
	_, checks["signature"] = h.manager.SignatureHelp(ctx, h.session.ID, id, 1, 1)
	_, checks["locations"] = h.manager.Locations(ctx, h.session.ID, id, "definition", 1, 1)
	_, _, checks["symbols"] = h.manager.DocumentSymbols(ctx, h.session.ID, id)
	_, checks["prepareRename"] = h.manager.PrepareRename(ctx, h.session.ID, id, 1, 1)
	_, checks["rename"] = h.manager.Rename(ctx, h.session.ID, id, 1, 1, "x")
	_, _, checks["format"] = h.manager.Format(ctx, h.session.ID, id)
	_, checks["codeActions"] = h.manager.CodeActions(ctx, h.session.ID, id, EditorRange{StartLine: 1, EndLine: 1}, nil)
	_, checks["changeSignature"] = h.manager.ChangeSignature(ctx, h.session.ID, id, EditorRange{}, nil, nil)
	_, checks["tokens"] = h.manager.SemanticTokens(ctx, h.session.ID, id)
	_, checks["hints"] = h.manager.InlayHints(ctx, h.session.ID, id, EditorRange{StartLine: 1, EndLine: 1})
	_, checks["highlights"] = h.manager.DocumentHighlights(ctx, h.session.ID, id, 1, 1)
	_, checks["recursive"] = h.manager.RecursiveCalls(ctx, h.session.ID, id)
	_, checks["hierarchy"] = h.manager.PrepareHierarchy(ctx, h.session.ID, id, "call", 1, 1)
	_, checks["command"] = h.manager.ExecuteCommand(ctx, h.session.ID, goID, "x")
	_, checks["quick"] = h.manager.QuickDefinition(ctx, h.session.ID, id, 1, 1)
	_, checks["markers"] = h.manager.ImplementationMarkers(ctx, h.session.ID, id, "main.go", nil)
	for name, err := range checks {
		if err == nil || !strings.Contains(err.Error(), "fake-ls is not ready") {
			t.Errorf("%s: err = %v, want not ready", name, err)
		}
	}
	if _, _, _, _, ok := h.manager.DocumentSnapshot(h.session.ID, id); ok {
		t.Fatal("snapshot of a server not ready")
	}
	if _, err := h.manager.Hover(ctx, h.session.ID, "unknown", 1, 1); err == nil {
		t.Fatal("hover on an untracked document")
	}
}

// A rename right after an edit waits for the server to report the edited file, and sends the text again when
// that report never comes.
func TestRenameWaitsForTheServerToReadTheLatestEdit(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{SettleBeforeRename: true})
	id, path := h.open(t, "main.go", mainSource)
	uri := lsp.FileURI(path)
	if err := h.manager.UpdateDocument(h.session.ID, id, 2, "// edited\n"+mainSource); err != nil {
		t.Fatal(err)
	}
	h.server.waitNotification(t, "textDocument/didChange")

	short, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := h.manager.Rename(short, h.session.ID, id, 4, 6, "start"); err == nil || !strings.Contains(err.Error(), "latest edits") {
		t.Fatalf("a rename on text the server has not read was accepted: %v", err)
	}

	go func() {
		for len(h.server.received("textDocument/didChange")) < 2 && t.Context().Err() == nil {
			time.Sleep(5 * time.Millisecond)
		}
		_ = h.server.conn.Notify("textDocument/publishDiagnostics", lsp.PublishDiagnosticsParams{URI: uri})
	}()
	if _, err := h.manager.Rename(t.Context(), h.session.ID, id, 4, 6, "start"); err != nil {
		t.Fatal(err)
	}
	if changes := h.server.received("textDocument/didChange"); len(changes) != 2 || !strings.Contains(string(changes[1]), "// edited") {
		t.Fatalf("the current text was not sent again: %s", changes)
	}
}

func TestConcurrentDocumentSymbolsAllGetAnAnswer(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, _ := h.open(t, "main.go", mainSource)
	const readers = 3
	arrived, release := make(chan struct{}, readers), make(chan struct{})
	h.server.handle("textDocument/documentSymbol", func(jsonv1.RawMessage) (any, error) {
		arrived <- struct{}{}
		<-release
		return []lsp.DocumentSymbol{{Name: "main", Kind: 12}}, nil
	})
	failures := make(chan error, readers)
	for range readers {
		go func() {
			symbols, _, err := h.manager.DocumentSymbols(context.Background(), h.session.ID, id)
			if err == nil && len(symbols) != 1 {
				err = fmt.Errorf("symbols = %+v", symbols)
			}
			failures <- err
		}()
		select {
		case <-arrived:
		case <-time.After(5 * time.Second):
			t.Fatal("the request never reached the server")
		}
	}
	close(release)
	for range readers {
		if err := <-failures; err != nil {
			t.Error(err)
		}
	}
}
