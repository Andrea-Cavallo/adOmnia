package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

const (
	referencesMethod = "textDocument/references"
	highlightMethod  = "textDocument/documentHighlight"
)

// onLine is a five-character name at the start of a 0-based line.
func onLine(line int) lsp.Range {
	return lsp.Range{Start: lsp.Position{Line: line}, End: lsp.Position{Line: line, Character: 5}}
}

func highlightOn(line, kind int) map[string]any {
	highlight := map[string]any{"range": onLine(line)}
	if kind != 0 {
		highlight["kind"] = kind
	}
	return highlight
}

// usagesServer answers references with the given ones, leaving the declaration out when the request says so.
func usagesServer(t *testing.T, declaration lsp.Location, others ...lsp.Location) *serverHarness {
	t.Helper()
	h := newServerHarness(t, lsp.ServerSpec{ClassifyUsagesByHighlight: true})
	h.server.handle(referencesMethod, func(params jsonv1.RawMessage) (any, error) {
		var request struct {
			Context struct {
				IncludeDeclaration bool `json:"includeDeclaration"`
			} `json:"context"`
		}
		if err := jsonv1.Unmarshal(params, &request); err != nil {
			return nil, err
		}
		if request.Context.IncludeDeclaration {
			return append([]lsp.Location{declaration}, others...), nil
		}
		return others, nil
	})
	return h
}

// fileURI names a file that no language of the test registry classifies by itself.
func fileURI(t *testing.T, name string) string {
	t.Helper()
	return lsp.FileURI(filepath.Join(t.TempDir(), name))
}

func highlightedURI(params jsonv1.RawMessage) (string, lsp.Position, error) {
	var request lsp.TextDocumentPositionParams
	err := jsonv1.Unmarshal(params, &request)
	return request.TextDocument.URI, request.Position, err
}

func usagesOf(t *testing.T, ctx context.Context, h *serverHarness) map[string]string {
	t.Helper()
	return usagesOfKind(t, ctx, h, "references")
}

func usagesOfKind(t *testing.T, ctx context.Context, h *serverHarness, kind string) map[string]string {
	t.Helper()
	id, _ := h.open(t, "open.go", "field\n")
	locations, err := h.manager.Locations(ctx, h.session.ID, id, kind, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	usages := map[string]string{}
	for _, location := range locations {
		usages[fmt.Sprintf("%s:%d", filepath.Base(location.Path), location.Range.StartLine-1)] = location.Usage
	}
	return usages
}

func requireUsages(t *testing.T, got, want map[string]string) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Fatalf("usages = %v, want %v", got, want)
	}
}

func TestUsagesByHighlightTellWritesReadsAndTheDeclaration(t *testing.T) {
	first, second := fileURI(t, "a.rs"), fileURI(t, "b.rs")
	h := usagesServer(t, lsp.Location{URI: first, Range: onLine(1)},
		lsp.Location{URI: first, Range: onLine(7)}, lsp.Location{URI: first, Range: onLine(3)}, lsp.Location{URI: first, Range: onLine(5)},
		lsp.Location{URI: second, Range: onLine(2)}, lsp.Location{URI: second, Range: onLine(4)})
	var mu sync.Mutex
	asked := map[string][]lsp.Position{}
	h.server.handle(highlightMethod, func(params jsonv1.RawMessage) (any, error) {
		uri, position, err := highlightedURI(params)
		mu.Lock()
		asked[uri] = append(asked[uri], position)
		mu.Unlock()
		if uri == second {
			// Same line, other range: the match must be exact.
			near := map[string]any{"range": lsp.Range{Start: lsp.Position{Line: 4}, End: lsp.Position{Line: 4, Character: 9}}, "kind": 3}
			return []any{highlightOn(2, 2), near}, err
		}
		return []any{highlightOn(1, 0), highlightOn(3, 3), highlightOn(5, 2), highlightOn(7, 0)}, err
	})

	requireUsages(t, usagesOf(t, t.Context(), h), map[string]string{
		"a.rs:1": language.UsageDeclaration, "a.rs:3": language.UsageWrite, "a.rs:5": language.UsageRead,
		"a.rs:7": "", // no kind and not the declaration: nothing is known
		"b.rs:2": language.UsageRead, "b.rs:4": "",
	})
	if len(asked) != 2 || len(asked[first]) != 1 || asked[first][0].Line != 1 || len(asked[second]) != 1 || asked[second][0].Line != 2 {
		t.Fatalf("one request per file, at its first reference: %v", asked)
	}
}

// rust-analyzer marks `let mut count = 0` as a write: it is still the declaration.
func TestUsagesByHighlightKeepTheDeclarationThatIsAlsoAWrite(t *testing.T) {
	uri := fileURI(t, "a.rs")
	h := usagesServer(t, lsp.Location{URI: uri, Range: onLine(1)}, lsp.Location{URI: uri, Range: onLine(2)})
	h.server.answer(highlightMethod, []any{highlightOn(1, 3), highlightOn(2, 3)})
	requireUsages(t, usagesOf(t, t.Context(), h), map[string]string{"a.rs:1": language.UsageDeclaration, "a.rs:2": language.UsageWrite})
}

func TestUsagesByHighlightLoseNothingWhenOneFileFails(t *testing.T) {
	broken, good := fileURI(t, "a.rs"), fileURI(t, "b.rs")
	h := usagesServer(t, lsp.Location{URI: good, Range: onLine(1)}, lsp.Location{URI: broken, Range: onLine(1)}, lsp.Location{URI: good, Range: onLine(2)})
	h.server.handle(highlightMethod, func(params jsonv1.RawMessage) (any, error) {
		uri, _, err := highlightedURI(params)
		if uri == broken {
			return nil, errors.New("file not found")
		}
		return []any{highlightOn(1, 0), highlightOn(2, 3)}, err
	})
	requireUsages(t, usagesOf(t, t.Context(), h), map[string]string{"a.rs:1": "", "b.rs:1": language.UsageDeclaration, "b.rs:2": language.UsageWrite})
}

func TestUsagesByHighlightGuessNoDeclarationWhenTheServerDoesNotSay(t *testing.T) {
	uri := fileURI(t, "a.rs")
	h := newServerHarness(t, lsp.ServerSpec{ClassifyUsagesByHighlight: true})
	requests := 0
	h.server.handle(referencesMethod, func(jsonv1.RawMessage) (any, error) {
		if requests++; requests > 1 {
			return nil, errors.New("content modified")
		}
		return []lsp.Location{{URI: uri, Range: onLine(1)}, {URI: uri, Range: onLine(2)}}, nil
	})
	h.server.answer(highlightMethod, []any{highlightOn(1, 0), highlightOn(2, 2)})
	requireUsages(t, usagesOf(t, t.Context(), h), map[string]string{"a.rs:1": "", "a.rs:2": language.UsageRead})
}

// Code Vision counts usages and the AI actions list them: neither shows the kind, so neither pays for it.
func TestPlainReferencesSendNoHighlight(t *testing.T) {
	first, second := fileURI(t, "a.rs"), fileURI(t, "b.rs")
	h := usagesServer(t, lsp.Location{URI: first, Range: onLine(1)}, lsp.Location{URI: second, Range: onLine(2)})
	h.server.handle(highlightMethod, func(jsonv1.RawMessage) (any, error) {
		t.Error("no highlight request expected")
		return nil, nil
	})
	requireUsages(t, usagesOfKind(t, t.Context(), h, "plainReferences"), map[string]string{"a.rs:1": "", "b.rs:2": ""})
}

// referencesThen answers the first references request with two results and the second one with again.
func referencesThen(h *serverHarness, uri string, again func(*serverHarness) any) {
	var requests atomic.Int32
	h.server.handle(referencesMethod, func(jsonv1.RawMessage) (any, error) {
		if requests.Add(1) > 1 {
			return again(h), nil
		}
		return []lsp.Location{{URI: uri, Range: onLine(1)}, {URI: uri, Range: onLine(2)}}, nil
	})
	h.server.answer(highlightMethod, []any{highlightOn(1, 0), highlightOn(2, 2)})
}

func TestUsagesByHighlightGuessNoDeclarationFromANullAnswerOrAfterAnEdit(t *testing.T) {
	uri := fileURI(t, "a.rs")
	cases := map[string]func(*serverHarness) any{
		"null answer": func(*serverHarness) any { return nil },
		"edited meanwhile": func(h *serverHarness) any {
			if err := h.manager.UpdateDocument(h.session.ID, "doc-open.go", 2, "\nfield\n"); err != nil {
				t.Error(err)
			}
			return []lsp.Location{{URI: uri, Range: onLine(3)}}
		},
	}
	for name, again := range cases {
		t.Run(name, func(t *testing.T) {
			h := newServerHarness(t, lsp.ServerSpec{ClassifyUsagesByHighlight: true})
			referencesThen(h, uri, again)
			requireUsages(t, usagesOf(t, t.Context(), h), map[string]string{"a.rs:1": "", "a.rs:2": language.UsageRead})
		})
	}
}

func TestUsagesByHighlightAskAtMostFiftyFilesFourAtATime(t *testing.T) {
	const files = maxHighlightFiles + 7
	locations := make([]lsp.Location, files)
	for index := range locations {
		locations[index] = lsp.Location{URI: fileURI(t, fmt.Sprintf("f%03d.rs", index)), Range: onLine(1)}
	}
	h := usagesServer(t, locations[0], locations[1:]...)
	var mu sync.Mutex
	asked, running, peak := 0, 0, 0
	h.server.handle(highlightMethod, func(jsonv1.RawMessage) (any, error) {
		mu.Lock()
		asked, running = asked+1, running+1
		peak = max(peak, running)
		mu.Unlock()
		time.Sleep(2 * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
		return []any{highlightOn(1, 2)}, nil
	})
	usages := usagesOf(t, t.Context(), h)
	classified := 0
	for _, usage := range usages {
		if usage != "" {
			classified++
		}
	}
	if len(usages) != files || asked != maxHighlightFiles || classified != maxHighlightFiles || peak > maxHighlightRequests {
		t.Fatalf("%d results, %d files asked, %d classified, %d at a time", len(usages), asked, classified, peak)
	}
}

func TestUsagesByHighlightKeepTheResultsWhenCancelled(t *testing.T) {
	slow, quick := fileURI(t, "slow.rs"), fileURI(t, "quick.rs")
	h := usagesServer(t, lsp.Location{URI: quick, Range: onLine(1)}, lsp.Location{URI: slow, Range: onLine(1)})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	release := make(chan struct{})
	defer close(release)
	h.server.handle(highlightMethod, func(params jsonv1.RawMessage) (any, error) {
		if uri, _, err := highlightedURI(params); uri == quick {
			return []any{highlightOn(1, 2)}, err
		}
		cancel()
		<-release
		return nil, nil
	})
	usages := usagesOf(t, ctx, h)
	if slowUsage, found := usages["slow.rs:1"]; len(usages) != 2 || !found || slowUsage != "" {
		t.Fatalf("usages after a cancel = %v", usages)
	}
}

func TestUsagesAreNotAskedToServersThatDoNotClassifyByHighlight(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	h.server.answer(referencesMethod, []lsp.Location{{URI: fileURI(t, "a.rs"), Range: onLine(1)}})
	h.server.handle(highlightMethod, func(jsonv1.RawMessage) (any, error) {
		t.Error("no highlight request expected")
		return nil, nil
	})
	requireUsages(t, usagesOf(t, t.Context(), h), map[string]string{"a.rs:1": ""})
}
