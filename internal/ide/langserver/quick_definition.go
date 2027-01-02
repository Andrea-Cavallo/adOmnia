package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

const maxQuickDefinitionLines = 120

// QuickDefinitionResult è il sorgente della dichiarazione da mostrare in popup, senza lasciare il file corrente.
type QuickDefinitionResult struct {
	Found     bool           `json:"found"`
	Location  EditorLocation `json:"location"`
	Code      string         `json:"code"`
	StartLine int            `json:"startLine"`
	Truncated bool           `json:"truncated"`
}

// QuickDefinition risolve la definizione con gopls e ne estrae la dichiarazione completa tramite AST.
func (m *LSPManager) QuickDefinition(ctx context.Context, sessionID SessionID, documentID DocumentID, line, column int) (QuickDefinitionResult, error) {
	locations, err := m.Locations(ctx, sessionID, documentID, "definition", line, column)
	if err != nil || len(locations) == 0 {
		return QuickDefinitionResult{}, err
	}
	state, ok := m.forDocument(sessionID, documentID)
	if !ok {
		return QuickDefinitionResult{}, fmt.Errorf("document not synchronized with a language server")
	}
	return m.definitionAt(state, locations[0]), nil
}

func clipLines(code string, startLine int) (string, int, bool) {
	lines := strings.Split(code, "\n")
	if len(lines) <= maxQuickDefinitionLines {
		return code, startLine, false
	}
	return strings.Join(lines[:maxQuickDefinitionLines], "\n"), startLine, true
}

// maxUsedDefinitions bounds one DefinitionsIn request.
const maxUsedDefinitions = 300

// DefinitionsIn resolves many symbols of one file, open or not, and returns one result for each position.
// A symbol without a definition has Found false; its Location is set when only the source is unknown.
func (m *LSPManager) DefinitionsIn(ctx context.Context, sessionID SessionID, path string, positions []EditorRange) ([]QuickDefinitionResult, error) {
	if len(positions) > maxUsedDefinitions {
		return nil, fmt.Errorf("too many symbols: %d", len(positions))
	}
	state, ok := m.forPath(sessionID, path)
	if !ok {
		return nil, fmt.Errorf("no language server started for %s", filepath.Base(path))
	}
	state.mu.Lock()
	process, ready, name := state.process, state.status.State == LanguageServerReady, state.options.DisplayName()
	state.mu.Unlock()
	if process == nil || !ready {
		return nil, fmt.Errorf("%s is not ready", name)
	}
	ctx, cancel := withRequestTimeout(ctx)
	defer cancel()
	results := make([]QuickDefinitionResult, len(positions))
	document := lsp.TextDocumentIdentifier{URI: lsp.FileURI(path)}
	for index, at := range positions {
		var raw jsonv1.RawMessage
		params := lsp.TextDocumentPositionParams{TextDocument: document, Position: lspPosition(at.StartLine, at.StartColumn)}
		if err := process.conn.Call(ctx, locationMethods["definition"], params, &raw); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue // Not a symbol: a position the server refuses does not spoil the others.
		}
		if locations := m.editorLocations(state, decodeLocations(raw)); len(locations) > 0 {
			results[index] = m.definitionAt(state, locations[0])
		}
	}
	return results, nil
}

func (m *LSPManager) definitionAt(state *lspSession, location EditorLocation) QuickDefinitionResult {
	code, startLine, truncated := declarationSource(m.languages, location.Path, m.documentText(state, location.URI, location.Path), location.Range)
	return QuickDefinitionResult{Found: code != "", Location: location, Code: code, StartLine: startLine, Truncated: truncated}
}
