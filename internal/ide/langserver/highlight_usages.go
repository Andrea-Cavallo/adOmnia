package langserver

import (
	"context"
	"maps"

	"golang.org/x/sync/errgroup"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// A symbol used everywhere must not flood the server: the files after the first ones keep an unknown usage.
const (
	maxHighlightFiles    = 50
	maxHighlightRequests = 4
)

// Kinds of an LSP DocumentHighlight.
const (
	highlightRead  = 2
	highlightWrite = 3
)

// usagePlace is a reference as the server reported it, which is how highlights are matched to it.
type usagePlace struct {
	uri string
	at  EditorRange
}

// referencesRequest is the request that found the references, to be asked again in another form.
type referencesRequest struct {
	conn   *lsp.Conn
	params map[string]any
	// edited reports whether the document changed after the request.
	edited func() bool
}

// classifyUsagesByHighlight fills the usage of the references with what the server itself says: the kind of its
// highlights, asked once per file, and the declaration, which is the reference that goes away when the request
// leaves it out. A request that fails or runs out of time leaves the usages it would have filled unknown, and an
// edit made meanwhile the declaration: the second answer would speak of another text.
func classifyUsagesByHighlight(ctx context.Context, request referencesRequest, references []EditorLocation) {
	files := map[string][]int{}
	var order []string
	for index, reference := range references {
		if _, seen := files[reference.URI]; !seen {
			order = append(order, reference.URI)
		}
		files[reference.URI] = append(files[reference.URI], index)
	}
	var requests errgroup.Group
	requests.SetLimit(maxHighlightRequests)
	var uses map[usagePlace]bool
	requests.Go(func() error {
		uses = usesWithoutDeclaration(ctx, request.conn, request.params)
		return nil
	})
	for _, uri := range order[:min(len(order), maxHighlightFiles)] {
		requests.Go(func() error {
			// Each file writes only its own references.
			classifyFileByHighlight(ctx, request.conn, references, files[uri])
			return nil
		})
	}
	_ = requests.Wait() // the functions above never fail: what they miss stays unknown
	if uses == nil || request.edited() {
		return
	}
	// Last, because a declaration with a value can also be highlighted as a write.
	for index, reference := range references {
		if !uses[usagePlace{reference.URI, reference.Range}] {
			references[index].Usage = language.UsageDeclaration
		}
	}
}

// classifyFileByHighlight asks for the highlights at the first of the references of one file, given by index.
func classifyFileByHighlight(ctx context.Context, conn *lsp.Conn, references []EditorLocation, indexes []int) {
	first := references[indexes[0]]
	params := lsp.TextDocumentPositionParams{
		TextDocument: lsp.TextDocumentIdentifier{URI: first.URI},
		Position:     lspPosition(first.Range.StartLine, first.Range.StartColumn),
	}
	var highlights []struct {
		Range lsp.Range `json:"range"`
		Kind  int       `json:"kind"`
	}
	if err := conn.Call(ctx, "textDocument/documentHighlight", params, &highlights); err != nil {
		return
	}
	usages := make(map[EditorRange]string, len(highlights))
	for _, highlight := range highlights {
		switch highlight.Kind {
		case highlightWrite:
			usages[editorRange(highlight.Range)] = language.UsageWrite
		case highlightRead:
			usages[editorRange(highlight.Range)] = language.UsageRead
		}
	}
	for _, index := range indexes {
		references[index].Usage = usages[references[index].Range]
	}
}

// usesWithoutDeclaration repeats the references request without the declaration; nil when the server gave no list.
func usesWithoutDeclaration(ctx context.Context, conn *lsp.Conn, referenceParams map[string]any) map[usagePlace]bool {
	params := maps.Clone(referenceParams)
	params["context"] = map[string]bool{"includeDeclaration": false}
	var locations []lsp.Location
	if err := conn.Call(ctx, locationMethods["references"], params, &locations); err != nil || locations == nil {
		return nil
	}
	uses := make(map[usagePlace]bool, len(locations))
	for _, location := range locations {
		uses[usagePlace{location.URI, editorRange(location.Range)}] = true
	}
	return uses
}

// documentVersion is the version of a synchronized document, -1 when it was closed.
func (s *lspSession) documentVersion(id DocumentID) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	document, ok := s.documents[id]
	if !ok {
		return -1
	}
	return document.version
}
