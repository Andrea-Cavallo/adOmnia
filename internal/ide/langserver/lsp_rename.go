package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

const (
	codeInvalidRequest = -32600 // how JDT LS says that the element cannot be renamed
	settlePoll         = 25 * time.Millisecond
	settleResend       = 2 * time.Second // longer than the delay JDT LS puts before reading an edit
)

var errNotRenameable = errors.New("this element cannot be renamed: place the cursor on a name declared in this project")

// PrepareRename verifica che il simbolo sia rinominabile e restituisce il nome corrente.
func (m *LSPManager) PrepareRename(ctx context.Context, sessionID SessionID, documentID DocumentID, line, column int) (RenameTarget, error) {
	document, process, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return RenameTarget{}, err
	}
	ctx, cancel := withRequestTimeout(ctx)
	defer cancel()
	if state, ok := m.forDocument(sessionID, documentID); ok && state.options.SettleBeforeRename {
		if err := waitSettled(ctx, state); err != nil {
			return RenameTarget{}, err
		}
	}
	var result *lsp.PrepareRenameResult
	if err := process.conn.Call(ctx, "textDocument/prepareRename", positionParams(document, line, column), &result); err != nil {
		var refused *lsp.ResponseError
		if errors.As(err, &refused) && refused.Code == codeInvalidRequest {
			return RenameTarget{}, errNotRenameable
		}
		return RenameTarget{}, err
	}
	if result == nil {
		return RenameTarget{}, errNotRenameable
	}
	target, name := result.Range, result.Placeholder
	if result.Start != nil && result.End != nil {
		target = lsp.Range{Start: *result.Start, End: *result.End}
	}
	if name == "" {
		name = textInRange(document.text, target)
	}
	if name == "" {
		return RenameTarget{}, errNotRenameable
	}
	return RenameTarget{Version: document.version, Range: editorRange(target), Placeholder: name}, nil
}

// Rename calcola il rename semantico come anteprima; nessun file viene scritto.
func (m *LSPManager) Rename(ctx context.Context, sessionID SessionID, documentID DocumentID, line, column int, newName string) (WorkspaceChange, error) {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return WorkspaceChange{}, fmt.Errorf("the new name cannot be empty")
	}
	document, process, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return WorkspaceChange{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*defaultRequestTimeout)
	defer cancel()
	state, _ := m.forDocument(sessionID, documentID)
	if state.options.SettleBeforeRename {
		if err := waitSettled(ctx, state); err != nil {
			return WorkspaceChange{}, err
		}
	}
	if state.options.UncheckedRename {
		if err := renameConflict(ctx, process, positionParams(document, line, column), newName); err != nil {
			return WorkspaceChange{}, err
		}
	}
	params := map[string]any{"textDocument": lsp.TextDocumentIdentifier{URI: document.uri}, "position": lspPosition(line, column), "newName": newName}
	var edit *lsp.WorkspaceEdit
	if err := process.conn.Call(ctx, "textDocument/rename", params, &edit); err != nil {
		return WorkspaceChange{}, err
	}
	if edit == nil {
		return WorkspaceChange{Label: "Rename", Files: []FileChange{}}, nil
	}
	return m.workspaceChange(state, "Rename to "+newName, *edit)
}

// waitSettled waits until the server has published diagnostics for every edited document: it then knows their
// current text. JDT LS sometimes drops that report when edits overlap, so the text is sent again after a while.
// Refusing is the safe outcome, because an edit computed on old text corrupts the source.
func waitSettled(ctx context.Context, state *lspSession) error {
	ticker := time.NewTicker(settlePoll)
	defer ticker.Stop()
	nextSend := time.Now().Add(settleResend)
	for len(unsettledDocuments(state)) > 0 {
		if time.Now().After(nextSend) {
			if err := resendUnsettled(state); err != nil {
				return err
			}
			nextSend = time.Now().Add(settleResend)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the language server is still reading the latest edits: try the rename again")
		case <-ticker.C:
		}
	}
	return nil
}

func unsettledDocuments(state *lspSession) []trackedDocument {
	state.mu.Lock()
	defer state.mu.Unlock()
	var documents []trackedDocument
	for _, document := range state.documents {
		if document.unsettled {
			documents = append(documents, *document)
		}
	}
	return documents
}

// resendUnsettled sends the current text again, unchanged, to make the server read and report it.
func resendUnsettled(state *lspSession) error {
	state.documentsMu.Lock() // no other change may get in between: the text would go back in time
	defer state.documentsMu.Unlock()
	state.mu.Lock()
	process := state.synced
	state.mu.Unlock()
	if process == nil {
		return fmt.Errorf("the language server is not ready: try the rename again")
	}
	for _, document := range unsettledDocuments(state) {
		if err := process.conn.Notify("textDocument/didChange", map[string]any{
			"textDocument":   lsp.VersionedTextDocumentIdentifier{URI: document.uri, Version: document.version},
			"contentChanges": []lsp.ContentChange{{Text: document.text}},
		}); err != nil {
			return err
		}
	}
	return nil
}

func textInRange(text string, target lsp.Range) string {
	start, startErr := lsp.OffsetForPosition(text, target.Start)
	end, endErr := lsp.OffsetForPosition(text, target.End)
	if startErr != nil || endErr != nil || start >= end {
		return ""
	}
	return text[start:end]
}

// renameTarget validates the new path of a renamed file: inside the project, and never over an existing file.
func renameTarget(root, from, uri string) (string, error) {
	if uri == "" {
		return "", nil
	}
	to := PathFromURI(uri)
	relative := relativeWithin(root, to)
	if relative == "" {
		return "", fmt.Errorf("change outside the project rejected: %s", to)
	}
	if info, err := os.Stat(from); err != nil || info.IsDir() {
		return "", fmt.Errorf("only files can be renamed by a refactoring: %s", from)
	}
	if _, err := os.Lstat(to); err == nil {
		return "", fmt.Errorf("%s already exists: the change does not overwrite it", relative)
	}
	return relative, nil
}

// LSP symbol kinds grouped by the names they compete with: a field and a method may share one.
const symbolConstructor = 9

var symbolNamespaces = [][]int{
	{5, 10, 11, 23}, // class, enum, interface, struct (records)
	{6},             // methods, compared with their parameters
	{7, 8, 14, 22},  // property, field, constant, enum member
}

func sameNamespace(left, right int) bool {
	return slices.ContainsFunc(symbolNamespaces, func(kinds []int) bool {
		return slices.Contains(kinds, left) && slices.Contains(kinds, right)
	})
}

// renameConflict finds the declaration at the position and reports a declaration that already has the new name
// in the same scope: a sibling, an enclosing type, or a type of the same folder (package).
// ponytail: locals and parameters are not in documentSymbol, so a clash there is left to the diagnostics.
func renameConflict(ctx context.Context, process *serverProcess, position lsp.TextDocumentPositionParams, newName string) error {
	var definition jsonv1.RawMessage
	if err := process.conn.Call(ctx, "textDocument/definition", position, &definition); err != nil {
		return fmt.Errorf("could not check the new name: %w", err)
	}
	locations := decodeLocations(definition)
	if len(locations) == 0 {
		return nil
	}
	declaration := locations[0]
	var symbols []lsp.DocumentSymbol
	params := map[string]any{"textDocument": lsp.TextDocumentIdentifier{URI: declaration.URI}}
	if err := process.conn.Call(ctx, "textDocument/documentSymbol", params, &symbols); err != nil {
		return fmt.Errorf("could not check the new name: %w", err)
	}
	path := symbolPath(symbols, declaration.Range.Start)
	if count := len(path); count > 1 && path[count-1].Kind == symbolConstructor {
		path = path[:count-1] // renaming a constructor renames its class
	}
	if len(path) == 0 {
		return nil
	}
	target, parents := path[len(path)-1], path[:len(path)-1]
	siblings := symbols
	if len(parents) > 0 {
		siblings = parents[len(parents)-1].Children
	}
	_, parameters, isMethod := strings.Cut(target.Name, "(")
	wanted := newName
	if isMethod {
		wanted += "(" + parameters
	}
	for _, symbol := range slices.Concat(siblings, parents) {
		if symbol.Name == wanted && symbol.SelectionRange != target.SelectionRange && sameNamespace(symbol.Kind, target.Kind) {
			return fmt.Errorf("%s already exists in this scope: choose another name", wanted)
		}
	}
	if len(parents) > 0 || !sameNamespace(target.Kind, 5) {
		return nil
	}
	return packageTypeConflict(ctx, process, declaration.URI, newName)
}

// packageTypeConflict looks for a top-level type with the new name in another file of the same folder.
func packageTypeConflict(ctx context.Context, process *serverProcess, uri, newName string) error {
	var found []lsp.SymbolInformation
	if err := process.conn.Call(ctx, "workspace/symbol", map[string]string{"query": newName}, &found); err != nil {
		return fmt.Errorf("could not check the new name: %w", err)
	}
	folder := filepath.Dir(PathFromURI(uri))
	for _, symbol := range found {
		file := PathFromURI(symbol.Location.URI)
		if symbol.Name != newName || !sameNamespace(symbol.Kind, 5) || file == "" || filepath.Dir(file) != folder {
			continue
		}
		var symbols []lsp.DocumentSymbol
		params := map[string]any{"textDocument": lsp.TextDocumentIdentifier{URI: symbol.Location.URI}}
		if err := process.conn.Call(ctx, "textDocument/documentSymbol", params, &symbols); err != nil {
			return fmt.Errorf("could not check the new name: %w", err)
		}
		// workspace/symbol also returns nested types, which do not clash with a top-level one.
		if slices.ContainsFunc(symbols, func(item lsp.DocumentSymbol) bool { return item.Name == newName && sameNamespace(item.Kind, 5) }) {
			return fmt.Errorf("%s already exists in %s: choose another name", newName, filepath.Base(file))
		}
	}
	return nil
}

// symbolPath is the chain of declarations down to the one whose name is at the position.
func symbolPath(symbols []lsp.DocumentSymbol, position lsp.Position) []lsp.DocumentSymbol {
	for _, symbol := range symbols {
		if symbol.SelectionRange.Start == position {
			return []lsp.DocumentSymbol{symbol}
		}
		if path := symbolPath(symbol.Children, position); path != nil {
			return append([]lsp.DocumentSymbol{symbol}, path...)
		}
	}
	return nil
}
