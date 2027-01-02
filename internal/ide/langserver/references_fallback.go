package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

// referencesFallback is the adapter's own Find Usages, nil when the server offers one: the server wins.
func (s *lspSession) referencesFallback(process *serverProcess) func(context.Context, lsp.ReferencesRequest) ([]lsp.Location, error) {
	if s == nil || providerEnabled(process.capabilities.ReferencesProvider) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.options.ReferencesFallback
}

func (m *LSPManager) referencesRequest(state *lspSession, document trackedDocument, position lsp.Position) lsp.ReferencesRequest {
	return lsp.ReferencesRequest{Path: document.path, Text: document.text, Position: position, UnsavedFiles: m.hasUnsavedFiles(state)}
}

// hasUnsavedFiles compares the open documents of the language with their files. Line endings do not count:
// the editor may hold them in another form. A file that cannot be read counts as unsaved.
func (m *LSPManager) hasUnsavedFiles(state *lspSession) bool {
	for path, text := range m.openTexts(state) {
		saved, _, _, err := workspace.ReadTextFile(path)
		if err != nil || sameLineEndings(saved) != sameLineEndings(text) {
			return true
		}
	}
	return false
}

func sameLineEndings(text string) string { return strings.ReplaceAll(text, "\r\n", "\n") }

// locations asks the server itself for a definition, an implementation or the references at a position.
func (p *serverProcess) locations(ctx context.Context, method string, document trackedDocument, position lsp.Position) ([]lsp.Location, error) {
	ctx, cancel := withRequestTimeout(ctx)
	defer cancel()
	params := map[string]any{"textDocument": lsp.TextDocumentIdentifier{URI: document.uri}, "position": position}
	if method == locationMethods["references"] {
		params["context"] = map[string]bool{"includeDeclaration": true}
	}
	var raw jsonv1.RawMessage
	if err := p.conn.Call(ctx, method, params, &raw); err != nil {
		return nil, err
	}
	return decodeLocations(raw), nil
}
