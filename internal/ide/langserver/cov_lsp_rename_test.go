package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

func TestCovLSPPrepareRenameValidatesResponses(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{SettleBeforeRename: true})
	id, path := h.open(t, "main.go", mainSource)
	uri := lsp.FileURI(path)

	t.Run("server error is not reported as an invalid target", func(t *testing.T) {
		h.server.handle("textDocument/prepareRename", func(jsonv1.RawMessage) (any, error) {
			return nil, errors.New("prepare failed")
		})
		_, err := h.manager.PrepareRename(t.Context(), h.session.ID, id, 3, 6)
		if err == nil || !strings.Contains(err.Error(), "prepare failed") || errors.Is(err, errNotRenameable) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("empty placeholder and range are rejected", func(t *testing.T) {
		h.server.answer("textDocument/prepareRename", lsp.PrepareRenameResult{Range: lspRange(0, 4, 0, 4)})
		if _, err := h.manager.PrepareRename(t.Context(), h.session.ID, id, 1, 5); !errors.Is(err, errNotRenameable) {
			t.Fatalf("error = %v, want errNotRenameable", err)
		}
	})

	t.Run("plain range supplies the placeholder and request uses UTF16 positions", func(t *testing.T) {
		start := lsp.Position{Line: 2, Character: 5}
		end := lsp.Position{Line: 2, Character: 9}
		requests := make(chan lsp.TextDocumentPositionParams, 1)
		h.server.handle("textDocument/prepareRename", func(params jsonv1.RawMessage) (any, error) {
			var request lsp.TextDocumentPositionParams
			if err := json.Unmarshal(params, &request); err != nil {
				return nil, err
			}
			requests <- request
			return lsp.PrepareRenameResult{Range: lspRange(0, 0, 0, 1), Start: &start, End: &end}, nil
		})
		target, err := h.manager.PrepareRename(t.Context(), h.session.ID, id, 3, 6)
		if err != nil {
			t.Fatal(err)
		}
		wantRange := EditorRange{StartLine: 3, StartColumn: 6, EndLine: 3, EndColumn: 10}
		if target.Version != 1 || target.Placeholder != "main" || target.Range != wantRange {
			t.Fatalf("target = %+v", target)
		}
		request := <-requests
		if request.TextDocument.URI != uri || request.Position != start {
			t.Fatalf("request = %+v", request)
		}
	})

	t.Run("unsettled document refuses preparation before calling the server", func(t *testing.T) {
		h.state.mu.Lock()
		h.state.documents[id].unsettled = true
		h.state.mu.Unlock()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := h.manager.PrepareRename(ctx, h.session.ID, id, 3, 6)
		if err == nil || !strings.Contains(err.Error(), "latest edits") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestCovLSPRenameValidatesInputAndPropagatesFailures(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, path := h.open(t, "main.go", mainSource)
	uri := lsp.FileURI(path)

	if _, err := h.manager.Rename(t.Context(), "missing", "missing", 1, 1, " \t "); err == nil || !strings.Contains(err.Error(), "new name cannot be empty") {
		t.Fatalf("empty name error = %v", err)
	}

	type renameRequest struct {
		TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
		Position     lsp.Position               `json:"position"`
		NewName      string                     `json:"newName"`
	}
	requests := make(chan renameRequest, 1)
	h.server.handle("textDocument/rename", func(params jsonv1.RawMessage) (any, error) {
		var request renameRequest
		if err := json.Unmarshal(params, &request); err != nil {
			return nil, err
		}
		requests <- request
		return nil, nil
	})
	change, err := h.manager.Rename(t.Context(), h.session.ID, id, 3, 6, "  start  ")
	if err != nil || change.Label != "Rename" || change.Files == nil || len(change.Files) != 0 {
		t.Fatalf("change = %+v, error = %v", change, err)
	}
	request := <-requests
	if request.TextDocument.URI != uri || request.Position != (lsp.Position{Line: 2, Character: 5}) || request.NewName != "start" {
		t.Fatalf("request = %+v", request)
	}

	h.server.handle("textDocument/rename", func(jsonv1.RawMessage) (any, error) {
		return nil, errors.New("rename failed")
	})
	if _, err := h.manager.Rename(t.Context(), h.session.ID, id, 3, 6, "start"); err == nil || !strings.Contains(err.Error(), "rename failed") {
		t.Fatalf("rename error = %v", err)
	}

	h.state.mu.Lock()
	h.state.options.UncheckedRename = true
	h.state.mu.Unlock()
	h.server.handle("textDocument/definition", func(jsonv1.RawMessage) (any, error) {
		return nil, errors.New("definition unavailable")
	})
	if _, err := h.manager.Rename(t.Context(), h.session.ID, id, 3, 6, "start"); err == nil || !strings.Contains(err.Error(), "could not check the new name") {
		t.Fatalf("conflict error = %v", err)
	}
}

func TestCovLSPTextInRangeHandlesUTF16AndInvalidRanges(t *testing.T) {
	tests := []struct {
		name   string
		text   string
		target lsp.Range
		want   string
	}{
		{name: "ASCII", text: "package main\n", target: lspRange(0, 8, 0, 12), want: "main"},
		{name: "UTF16 surrogate pair", text: "a😀b\n", target: lspRange(0, 1, 0, 3), want: "😀"},
		{name: "CRLF second line", text: "a\r\nbc", target: lspRange(1, 0, 1, 2), want: "bc"},
		{name: "negative start", text: "abc", target: lspRange(-1, 0, 0, 1)},
		{name: "negative end", text: "abc", target: lspRange(0, 0, 0, -1)},
		{name: "past document", text: "abc", target: lspRange(0, 0, 4, 1)},
		{name: "empty", text: "abc", target: lspRange(0, 1, 0, 1)},
		{name: "inverted", text: "abc", target: lspRange(0, 2, 0, 1)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := textInRange(test.text, test.target); got != test.want {
				t.Fatalf("textInRange() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCovLSPRenameTargetValidatesFilesAndConfinement(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "old.go")
	writeFixtureFile(t, root, "old.go", "package old\n")
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	if got, err := renameTarget(root, filepath.Join(root, "missing.go"), ""); err != nil || got != "" {
		t.Fatalf("empty destination = %q, %v", got, err)
	}
	outside := lsp.FileURI(filepath.Join(t.TempDir(), "new.go"))
	if _, err := renameTarget(root, from, outside); err == nil || !strings.Contains(err.Error(), "outside the project") {
		t.Fatalf("outside error = %v", err)
	}
	if _, err := renameTarget(root, filepath.Join(root, "missing.go"), lsp.FileURI(filepath.Join(root, "new.go"))); err == nil || !strings.Contains(err.Error(), "only files") {
		t.Fatalf("missing source error = %v", err)
	}
	if _, err := renameTarget(root, filepath.Join(root, "sub"), lsp.FileURI(filepath.Join(root, "new.go"))); err == nil || !strings.Contains(err.Error(), "only files") {
		t.Fatalf("directory source error = %v", err)
	}
	writeFixtureFile(t, root, "existing.go", "package existing\n")
	if _, err := renameTarget(root, from, lsp.FileURI(filepath.Join(root, "existing.go"))); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing destination error = %v", err)
	}
	got, err := renameTarget(root, from, lsp.FileURI(filepath.Join(root, "sub", "new.go")))
	if err != nil || got != "sub/new.go" {
		t.Fatalf("valid destination = %q, %v", got, err)
	}
}

func TestCovLSPSymbolNamespacesAndPaths(t *testing.T) {
	for _, test := range []struct {
		left, right int
		want        bool
	}{
		{left: 5, right: 23, want: true},
		{left: 10, right: 11, want: true},
		{left: 6, right: 6, want: true},
		{left: 7, right: 22, want: true},
		{left: 8, right: 14, want: true},
		{left: 5, right: 6},
		{left: 6, right: 8},
		{left: 5, right: 8},
		{left: 99, right: 99},
	} {
		if got := sameNamespace(test.left, test.right); got != test.want {
			t.Errorf("sameNamespace(%d, %d) = %v, want %v", test.left, test.right, got, test.want)
		}
	}

	grandchild := lsp.DocumentSymbol{Name: "Grandchild", Kind: 12, SelectionRange: lspRange(2, 2, 2, 11)}
	child := lsp.DocumentSymbol{Name: "Child", Kind: 6, SelectionRange: lspRange(1, 1, 1, 6), Children: []lsp.DocumentSymbol{grandchild}}
	parent := lsp.DocumentSymbol{Name: "Parent", Kind: 5, SelectionRange: lspRange(0, 0, 0, 6), Children: []lsp.DocumentSymbol{child}}
	if path := symbolPath([]lsp.DocumentSymbol{parent}, grandchild.SelectionRange.Start); !slices.Equal(covLSPSymbolNames(path), []string{"Parent", "Child", "Grandchild"}) {
		t.Fatalf("nested path = %v", covLSPSymbolNames(path))
	}
	if path := symbolPath([]lsp.DocumentSymbol{parent}, parent.SelectionRange.Start); !slices.Equal(covLSPSymbolNames(path), []string{"Parent"}) {
		t.Fatalf("direct path = %v", covLSPSymbolNames(path))
	}
	if path := symbolPath([]lsp.DocumentSymbol{parent}, lsp.Position{Line: 8, Character: 1}); path != nil {
		t.Fatalf("missing path = %v", covLSPSymbolNames(path))
	}
	rangeOnly := lsp.DocumentSymbol{Name: "RangeOnly", Range: lspRange(4, 0, 4, 5), SelectionRange: lspRange(4, 2, 4, 5)}
	if path := symbolPath([]lsp.DocumentSymbol{rangeOnly}, rangeOnly.Range.Start); path != nil {
		t.Fatalf("range start must not select a symbol: %v", covLSPSymbolNames(path))
	}
}

func covLSPSymbolNames(symbols []lsp.DocumentSymbol) []string {
	names := make([]string, len(symbols))
	for index, symbol := range symbols {
		names[index] = symbol.Name
	}
	return names
}

func covLSPNewSymbolFixture(t *testing.T) (*serverHarness, string) {
	t.Helper()
	h := newServerHarness(t, lsp.ServerSpec{})
	_, path := h.open(t, "main.go", mainSource)
	return h, lsp.FileURI(path)
}

func covLSPNewConflictFixture(t *testing.T) (*serverHarness, lsp.TextDocumentPositionParams, lsp.Position, string) {
	t.Helper()
	h, uri := covLSPNewSymbolFixture(t)
	position := lsp.Position{Line: 2, Character: 5}
	params := lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: position}
	h.server.answer("textDocument/definition", []lsp.Location{{URI: uri, Range: lspRange(2, 5, 2, 9)}})
	return h, params, position, uri
}

func TestCovLSPRenameConflictValidatesDefinitionsAndSymbols(t *testing.T) {
	t.Run("definition failure", func(t *testing.T) {
		h, params, _, _ := covLSPNewConflictFixture(t)
		h.server.handle("textDocument/definition", func(jsonv1.RawMessage) (any, error) {
			return nil, errors.New("definition unavailable")
		})
		if err := renameConflict(t.Context(), h.process, params, "Run"); err == nil || !strings.Contains(err.Error(), "could not check the new name") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("no definition skips symbol requests", func(t *testing.T) {
		h, params, _, _ := covLSPNewConflictFixture(t)
		h.server.answer("textDocument/definition", nil)
		h.server.handle("textDocument/documentSymbol", func(jsonv1.RawMessage) (any, error) {
			return nil, errors.New("must not be called")
		})
		if err := renameConflict(t.Context(), h.process, params, "Run"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("document symbol failure", func(t *testing.T) {
		h, params, _, _ := covLSPNewConflictFixture(t)
		h.server.handle("textDocument/documentSymbol", func(jsonv1.RawMessage) (any, error) {
			return nil, errors.New("symbols unavailable")
		})
		if err := renameConflict(t.Context(), h.process, params, "Run"); err == nil || !strings.Contains(err.Error(), "could not check the new name") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("declaration absent from symbols", func(t *testing.T) {
		h, params, _, _ := covLSPNewConflictFixture(t)
		h.server.answer("textDocument/documentSymbol", []lsp.DocumentSymbol{{Name: "Other", Kind: 5, SelectionRange: lspRange(8, 1, 8, 6)}})
		h.server.handle("workspace/symbol", func(jsonv1.RawMessage) (any, error) {
			return nil, errors.New("must not be called")
		})
		if err := renameConflict(t.Context(), h.process, params, "Run"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestCovLSPRenameConflictFindsScopeConflicts(t *testing.T) {
	t.Run("method sibling keeps its parameter list", func(t *testing.T) {
		h, params, position, _ := covLSPNewConflictFixture(t)
		target := lsp.DocumentSymbol{Name: "Work(int)", Kind: 6, SelectionRange: lsp.Range{Start: position, End: lsp.Position{Line: 2, Character: 13}}}
		sibling := lsp.DocumentSymbol{Name: "Run(int)", Kind: 6, SelectionRange: lspRange(3, 5, 3, 13)}
		parent := lsp.DocumentSymbol{Name: "Worker", Kind: 5, SelectionRange: lspRange(0, 5, 0, 11), Children: []lsp.DocumentSymbol{target, sibling}}
		h.server.answer("textDocument/documentSymbol", []lsp.DocumentSymbol{parent})
		if err := renameConflict(t.Context(), h.process, params, "Run"); err == nil || !strings.Contains(err.Error(), "Run(int) already exists") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("enclosing type conflicts with a nested type", func(t *testing.T) {
		h, params, position, _ := covLSPNewConflictFixture(t)
		target := lsp.DocumentSymbol{Name: "Inner", Kind: 5, SelectionRange: lsp.Range{Start: position, End: lsp.Position{Line: 2, Character: 10}}}
		parent := lsp.DocumentSymbol{Name: "Outer", Kind: 5, SelectionRange: lspRange(0, 5, 0, 10), Children: []lsp.DocumentSymbol{target}}
		h.server.answer("textDocument/documentSymbol", []lsp.DocumentSymbol{parent})
		if err := renameConflict(t.Context(), h.process, params, "Outer"); err == nil || !strings.Contains(err.Error(), "Outer already exists") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("constructor conflict is checked against its class", func(t *testing.T) {
		h, params, position, _ := covLSPNewConflictFixture(t)
		constructor := lsp.DocumentSymbol{Name: "Old", Kind: symbolConstructor, SelectionRange: lsp.Range{Start: position, End: lsp.Position{Line: 2, Character: 8}}}
		class := lsp.DocumentSymbol{Name: "Old", Kind: 5, SelectionRange: lspRange(0, 5, 0, 8), Children: []lsp.DocumentSymbol{constructor}}
		sibling := lsp.DocumentSymbol{Name: "New", Kind: 5, SelectionRange: lspRange(4, 5, 4, 8)}
		h.server.answer("textDocument/documentSymbol", []lsp.DocumentSymbol{class, sibling})
		if err := renameConflict(t.Context(), h.process, params, "New"); err == nil || !strings.Contains(err.Error(), "New already exists") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("top level type delegates to the package symbol search", func(t *testing.T) {
		h, params, position, uri := covLSPNewConflictFixture(t)
		target := lsp.DocumentSymbol{Name: "Old", Kind: 5, SelectionRange: lsp.Range{Start: position, End: lsp.Position{Line: 2, Character: 8}}}
		candidate := lsp.FileURI(filepath.Join(h.root, "other.go"))
		h.server.answer("workspace/symbol", []lsp.SymbolInformation{{Name: "New", Kind: 5, Location: lsp.Location{URI: candidate}}})
		h.server.handle("textDocument/documentSymbol", func(params jsonv1.RawMessage) (any, error) {
			var request struct {
				TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
			}
			if err := json.Unmarshal(params, &request); err != nil {
				return nil, err
			}
			switch request.TextDocument.URI {
			case uri:
				return []lsp.DocumentSymbol{target}, nil
			case candidate:
				return []lsp.DocumentSymbol{{Name: "New", Kind: 5}}, nil
			default:
				return nil, errors.New("unexpected document URI")
			}
		})
		if err := renameConflict(t.Context(), h.process, params, "New"); err == nil || !strings.Contains(err.Error(), "New already exists in other.go") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestCovLSPRenameConflictAllowsDistinctNamespacesAndItself(t *testing.T) {
	t.Run("field and method may share a name", func(t *testing.T) {
		h, params, position, _ := covLSPNewConflictFixture(t)
		target := lsp.DocumentSymbol{Name: "Value", Kind: 8, SelectionRange: lsp.Range{Start: position, End: lsp.Position{Line: 2, Character: 10}}}
		sibling := lsp.DocumentSymbol{Name: "Run", Kind: 6, SelectionRange: lspRange(3, 5, 3, 8)}
		parent := lsp.DocumentSymbol{Name: "Container", Kind: 5, SelectionRange: lspRange(0, 5, 0, 14), Children: []lsp.DocumentSymbol{target, sibling}}
		h.server.answer("textDocument/documentSymbol", []lsp.DocumentSymbol{parent})
		if err := renameConflict(t.Context(), h.process, params, "Run"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("declaration does not conflict with itself", func(t *testing.T) {
		h, params, position, _ := covLSPNewConflictFixture(t)
		target := lsp.DocumentSymbol{Name: "Value", Kind: 8, SelectionRange: lsp.Range{Start: position, End: lsp.Position{Line: 2, Character: 10}}}
		parent := lsp.DocumentSymbol{Name: "Container", Kind: 5, SelectionRange: lspRange(0, 5, 0, 14), Children: []lsp.DocumentSymbol{target}}
		h.server.answer("textDocument/documentSymbol", []lsp.DocumentSymbol{parent})
		if err := renameConflict(t.Context(), h.process, params, "Value"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("top level function does not request package symbols", func(t *testing.T) {
		h, params, position, _ := covLSPNewConflictFixture(t)
		target := lsp.DocumentSymbol{Name: "Work", Kind: 12, SelectionRange: lsp.Range{Start: position, End: lsp.Position{Line: 2, Character: 9}}}
		h.server.answer("textDocument/documentSymbol", []lsp.DocumentSymbol{target})
		h.server.handle("workspace/symbol", func(jsonv1.RawMessage) (any, error) {
			return nil, errors.New("must not be called")
		})
		if err := renameConflict(t.Context(), h.process, params, "Run"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestCovLSPPackageTypeConflictValidatesWorkspaceSymbols(t *testing.T) {
	t.Run("workspace request failure", func(t *testing.T) {
		h, uri := covLSPNewSymbolFixture(t)
		h.server.handle("workspace/symbol", func(jsonv1.RawMessage) (any, error) {
			return nil, errors.New("workspace unavailable")
		})
		if err := packageTypeConflict(t.Context(), h.process, uri, "Wanted"); err == nil || !strings.Contains(err.Error(), "could not check the new name") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("irrelevant workspace symbols are ignored", func(t *testing.T) {
		h, uri := covLSPNewSymbolFixture(t)
		sameFolder := lsp.FileURI(filepath.Join(h.root, "other.go"))
		otherFolder := lsp.FileURI(filepath.Join(h.root, "nested", "other.go"))
		h.server.answer("workspace/symbol", []lsp.SymbolInformation{
			{Name: "Other", Kind: 5, Location: lsp.Location{URI: sameFolder}},
			{Name: "Wanted", Kind: 12, Location: lsp.Location{URI: sameFolder}},
			{Name: "Wanted", Kind: 5, Location: lsp.Location{URI: "https://example.invalid/Wanted.go"}},
			{Name: "Wanted", Kind: 5, Location: lsp.Location{URI: otherFolder}},
		})
		h.server.handle("textDocument/documentSymbol", func(jsonv1.RawMessage) (any, error) {
			return nil, errors.New("must not be called")
		})
		if err := packageTypeConflict(t.Context(), h.process, uri, "Wanted"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("nested and non type matches do not conflict", func(t *testing.T) {
		h, uri := covLSPNewSymbolFixture(t)
		candidate := lsp.FileURI(filepath.Join(h.root, "nested.go"))
		h.server.answer("workspace/symbol", []lsp.SymbolInformation{{Name: "Wanted", Kind: 5, Location: lsp.Location{URI: candidate}}})
		h.server.answer("textDocument/documentSymbol", []lsp.DocumentSymbol{
			{Name: "Wanted", Kind: 12},
			{Name: "Container", Kind: 5, Children: []lsp.DocumentSymbol{{Name: "Wanted", Kind: 5}}},
		})
		if err := packageTypeConflict(t.Context(), h.process, uri, "Wanted"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("candidate document symbol failure", func(t *testing.T) {
		h, uri := covLSPNewSymbolFixture(t)
		candidate := lsp.FileURI(filepath.Join(h.root, "broken.go"))
		h.server.answer("workspace/symbol", []lsp.SymbolInformation{{Name: "Wanted", Kind: 5, Location: lsp.Location{URI: candidate}}})
		h.server.handle("textDocument/documentSymbol", func(jsonv1.RawMessage) (any, error) {
			return nil, errors.New("candidate unavailable")
		})
		if err := packageTypeConflict(t.Context(), h.process, uri, "Wanted"); err == nil || !strings.Contains(err.Error(), "could not check the new name") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("top level type in the same folder conflicts", func(t *testing.T) {
		h, uri := covLSPNewSymbolFixture(t)
		nestedURI := lsp.FileURI(filepath.Join(h.root, "nested.go"))
		conflictURI := lsp.FileURI(filepath.Join(h.root, "conflict.go"))
		h.server.answer("workspace/symbol", []lsp.SymbolInformation{
			{Name: "Wanted", Kind: 5, Location: lsp.Location{URI: nestedURI}},
			{Name: "Wanted", Kind: 5, Location: lsp.Location{URI: conflictURI}},
		})
		h.server.handle("textDocument/documentSymbol", func(params jsonv1.RawMessage) (any, error) {
			var request struct {
				TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
			}
			if err := json.Unmarshal(params, &request); err != nil {
				return nil, err
			}
			if request.TextDocument.URI == nestedURI {
				return []lsp.DocumentSymbol{{Name: "Container", Kind: 5, Children: []lsp.DocumentSymbol{{Name: "Wanted", Kind: 5}}}}, nil
			}
			return []lsp.DocumentSymbol{{Name: "Wanted", Kind: 5}}, nil
		})
		if err := packageTypeConflict(t.Context(), h.process, uri, "Wanted"); err == nil || !strings.Contains(err.Error(), "Wanted already exists in conflict.go") {
			t.Fatalf("error = %v", err)
		}
	})
}

type covLSPBrokenWriter struct{}

func (covLSPBrokenWriter) Write([]byte) (int, error) { return 0, lsp.ErrClosed }

func TestCovLSPResendUnsettledValidatesStateAndTransport(t *testing.T) {
	t.Run("server not ready", func(t *testing.T) {
		if err := resendUnsettled(&lspSession{}); err == nil || !strings.Contains(err.Error(), "not ready") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("notification failure", func(t *testing.T) {
		process := &serverProcess{conn: lsp.NewConn(strings.NewReader(""), covLSPBrokenWriter{}, nil)}
		state := &lspSession{
			synced: process,
			documents: map[DocumentID]*trackedDocument{
				"doc": {id: "doc", uri: "file:///main.go", version: 7, text: "package main\n", unsettled: true},
			},
		}
		if err := resendUnsettled(state); !errors.Is(err, lsp.ErrClosed) {
			t.Fatalf("error = %v, want lsp.ErrClosed", err)
		}
	})

	t.Run("unsettled snapshots are copies", func(t *testing.T) {
		state := &lspSession{documents: map[DocumentID]*trackedDocument{
			"settled":   {id: "settled", text: "old"},
			"unsettled": {id: "unsettled", text: "current", unsettled: true},
		}}
		documents := unsettledDocuments(state)
		if len(documents) != 1 || documents[0].id != "unsettled" {
			t.Fatalf("documents = %+v", documents)
		}
		documents[0].text = "changed"
		if state.documents["unsettled"].text != "current" {
			t.Fatal("mutating a snapshot changed the tracked document")
		}
	})
}
