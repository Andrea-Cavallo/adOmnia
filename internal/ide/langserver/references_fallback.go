package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

type referencesFinder = func(context.Context, lsp.ReferencesRequest) ([]lsp.Location, error)

// referencesFallback is the adapter's own Find Usages, nil when the server offers one: the server wins.
func (s *lspSession) referencesFallback(process *serverProcess) referencesFinder {
	if s == nil || providerEnabled(process.capabilities.ReferencesProvider) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.options.ReferencesFallback
}

var errSearchStopped = errors.New("the search was stopped with the language server")

// untilStopped is ctx, cancelled also when the server is stopped on purpose: the project is closed, or no longer
// trusted. A search that runs its own process must not outlive that.
func (s *lspSession) untilStopped(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.stopping {
		cancel(errSearchStopped)
		return ctx, func() { cancel(nil) }
	}
	if s.searches == nil {
		s.searches = map[int]context.CancelCauseFunc{}
	}
	s.searchID++
	id := s.searchID
	s.searches[id] = cancel
	return ctx, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.searches, id)
		cancel(nil)
	}
}

// stopSearches needs s.mu.
func (s *lspSession) stopSearches() {
	for _, cancel := range s.searches {
		cancel(errSearchStopped)
	}
}

// fallbackReferences runs the adapter's Find Usages for as long as the session may run processes.
func (s *lspSession) fallbackReferences(ctx context.Context, request lsp.ReferencesRequest, find referencesFinder) ([]lsp.Location, error) {
	ctx, cancel := s.untilStopped(ctx)
	defer cancel()
	locations, err := find(ctx, request)
	if errors.Is(context.Cause(ctx), errSearchStopped) {
		return nil, errSearchStopped
	}
	return locations, err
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

// locationParams asks for the declaration among the references.
func locationParams(kind string, document trackedDocument, position lsp.Position) map[string]any {
	params := map[string]any{"textDocument": lsp.TextDocumentIdentifier{URI: document.uri}, "position": position}
	if kind == "references" || kind == plainReferences {
		params["context"] = map[string]bool{"includeDeclaration": true}
	}
	return params
}

// locations asks the server itself for a definition, an implementation or the references at a position.
func (p *serverProcess) locations(ctx context.Context, method string, params map[string]any) ([]lsp.Location, error) {
	var raw jsonv1.RawMessage
	if err := p.conn.Call(ctx, method, params, &raw); err != nil {
		return nil, err
	}
	return decodeLocations(raw), nil
}
