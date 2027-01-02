package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

func TestReferencesFallbackAnswersWhenTheServerHasNone(t *testing.T) {
	var got lsp.ReferencesRequest
	var path string
	h := newServerHarness(t, lsp.ServerSpec{ReferencesFallback: func(ctx context.Context, request lsp.ReferencesRequest) ([]lsp.Location, error) {
		got = request
		if _, limited := ctx.Deadline(); limited {
			t.Error("the fallback starts a compiler: the time limit of a server request is too short for it")
		}
		at := lsp.Range{Start: lsp.Position{Line: 1, Character: 2}, End: lsp.Position{Line: 1, Character: 3}}
		return []lsp.Location{{URI: lsp.FileURI(path), Range: at}}, nil
	}})
	asked := atomic.Bool{}
	h.server.handle("textDocument/references", func(jsonv1.RawMessage) (any, error) {
		asked.Store(true)
		return nil, errors.New("method not found")
	})
	h.announce(t, `{"hoverProvider":true}`)
	id, file := h.open(t, "main.go", "a\n  b\n")
	path = file
	if err := os.WriteFile(path, []byte("a\r\n  b\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := h.manager.Locations(t.Context(), h.session.ID, id, "references", 1, 2)
	if err != nil || len(result) != 1 || result[0].RelativePath != "main.go" || result[0].Preview != "b" || result[0].Range.StartLine != 2 || result[0].Range.StartColumn != 3 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if asked.Load() {
		t.Error("the server was asked for references it does not offer")
	}
	if got.Path != path || got.Text != "a\n  b\n" || got.Position != (lsp.Position{Line: 0, Character: 1}) || got.UnsavedFiles {
		t.Errorf("request = %+v", got)
	}
	_, other := h.open(t, "other.go", "x\n")
	if err := os.WriteFile(other, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.manager.UpdateDocument(h.session.ID, "doc-other.go", 2, "unsaved\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.manager.Locations(t.Context(), h.session.ID, id, "references", 1, 2); err != nil || !got.UnsavedFiles {
		t.Errorf("an unsaved file was not reported: %+v, %v", got, err)
	}
}

func TestReferencesFallbackErrorReachesTheCaller(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{ReferencesFallback: func(context.Context, lsp.ReferencesRequest) ([]lsp.Location, error) {
		return nil, errors.New("src/main.go:1:1: unknown name")
	}})
	id, _ := h.open(t, "main.go", "a\n")
	if result, err := h.manager.Locations(t.Context(), h.session.ID, id, "references", 1, 1); err == nil || err.Error() != "src/main.go:1:1: unknown name" {
		t.Fatalf("result = %+v, %v", result, err)
	}
}

func TestReferencesFallbackLeavesOtherRequestsToTheServer(t *testing.T) {
	fallback := func(context.Context, lsp.ReferencesRequest) ([]lsp.Location, error) {
		t.Error("the fallback ran")
		return nil, nil
	}
	for name, test := range map[string]struct {
		spec               lsp.ServerSpec
		capabilities, kind string
	}{
		"announced":  {lsp.ServerSpec{ReferencesFallback: fallback}, `{"referencesProvider":true}`, "references"},
		"definition": {lsp.ServerSpec{ReferencesFallback: fallback}, `{}`, "definition"},
		"none":       {lsp.ServerSpec{}, `{}`, "references"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newServerHarness(t, test.spec)
			h.announce(t, test.capabilities)
			id, path := h.open(t, "main.go", "a\n")
			var params string
			h.server.handle(locationMethods[test.kind], func(raw jsonv1.RawMessage) (any, error) {
				params = string(raw)
				return []lsp.Location{{URI: lsp.FileURI(path)}}, nil
			})
			result, err := h.manager.Locations(t.Context(), h.session.ID, id, test.kind, 1, 1)
			if err != nil || len(result) != 1 {
				t.Fatalf("result = %+v, %v", result, err)
			}
			if strings.Contains(params, `"includeDeclaration":true`) != (test.kind == "references") {
				t.Errorf("params = %s", params)
			}
		})
	}
}
