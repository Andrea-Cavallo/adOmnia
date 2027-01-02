package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// announce sets the capabilities of the harness server, as an initialize answer would.
func (h *serverHarness) announce(t *testing.T, capabilities string) {
	t.Helper()
	var initialized initializeResult
	if err := json.Unmarshal([]byte(`{"capabilities":`+capabilities+`}`), &initialized); err != nil {
		t.Fatal(err)
	}
	h.process.capabilities = initialized.Capabilities
}

func TestCompletionFallbackAnswersWhenTheServerHasNoCompletion(t *testing.T) {
	var got lsp.CompletionRequest
	spec := lsp.ServerSpec{CompletionFallback: func(_ context.Context, request lsp.CompletionRequest) []lsp.CompletionItem {
		got = request
		return []lsp.CompletionItem{{Label: "area", Kind: 3, Detail: "fn area()"}}
	}}
	h := newServerHarness(t, spec)
	asked := atomic.Bool{}
	h.server.handle("textDocument/completion", func(jsonv1.RawMessage) (any, error) {
		asked.Store(true)
		return nil, errors.New("method not found")
	})
	h.announce(t, `{"hoverProvider":true}`)
	id, path := h.open(t, "main.go", "a\n")
	_, other := h.open(t, "other.go", "b\n")
	if err := h.manager.UpdateDocument(h.session.ID, "doc-other.go", 2, "unsaved\n"); err != nil {
		t.Fatal(err)
	}

	result, err := h.manager.Completion(t.Context(), h.session.ID, id, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 || result.Items[0].InsertText != "area" || result.Items[0].Detail != "fn area()" || result.Version != 1 {
		t.Fatalf("result = %+v", result)
	}
	if asked.Load() {
		t.Error("the server was asked for a completion it does not offer")
	}
	if got.Path != path || got.Text != "a\n" || got.Position != (lsp.Position{Line: 0, Character: 1}) {
		t.Errorf("request = %+v", got)
	}
	if len(got.OpenTexts) != 2 || got.OpenTexts[other] != "unsaved\n" || got.OpenTexts[path] != "a\n" {
		t.Errorf("open texts = %+v", got.OpenTexts)
	}
}

// A language with one server per unit keeps the documents of each unit apart: completion sees them all.
func TestCompletionFallbackSeesTheOpenDocumentsOfEveryUnit(t *testing.T) {
	var got lsp.CompletionRequest
	h := newServerHarness(t, lsp.ServerSpec{CompletionFallback: func(_ context.Context, request lsp.CompletionRequest) []lsp.CompletionItem {
		got = request
		return nil
	}})
	id, _ := h.open(t, "main.go", "a\n")
	unit := h.manager.ensureUnit(h.session, goID, filepath.Join(h.root, "unit"))
	path := filepath.Join(h.root, "unit", "b.go")
	unit.mu.Lock()
	unit.documents["b"] = &trackedDocument{id: "b", uri: lsp.FileURI(path), path: path, text: "unit\n"}
	unit.mu.Unlock()
	result, err := h.manager.Completion(t.Context(), h.session.ID, id, 1, 1)
	if err != nil || result.Items == nil || len(result.Items) != 0 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if got.OpenTexts[path] != "unit\n" {
		t.Errorf("open texts = %+v", got.OpenTexts)
	}
}

func TestCompletionFallbackLeavesAnnouncedCompletionToTheServer(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{CompletionFallback: func(context.Context, lsp.CompletionRequest) []lsp.CompletionItem {
		t.Error("the fallback ran although the server offers completion")
		return nil
	}})
	h.announce(t, `{"completionProvider":{}}`)
	id, _ := h.open(t, "main.go", "a\n")
	h.server.answer("textDocument/completion", []lsp.CompletionItem{})
	result, err := h.manager.Completion(t.Context(), h.session.ID, id, 1, 1)
	if err != nil || len(result.Items) != 0 {
		t.Fatalf("result = %+v, %v", result, err)
	}
}

// Without a fallback nothing changes: the server is asked whatever it announced, and its error is returned.
func TestCompletionWithoutFallbackStillAsksTheServer(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	id, _ := h.open(t, "main.go", "a\n")
	var params jsonv1.RawMessage
	h.server.handle("textDocument/completion", func(raw jsonv1.RawMessage) (any, error) {
		params = append(params, raw...)
		return nil, errors.New("no completion here")
	})
	_, err := h.manager.Completion(t.Context(), h.session.ID, id, 1, 2)
	if err == nil || !strings.Contains(err.Error(), "no completion here") {
		t.Fatalf("error = %v", err)
	}
	if !strings.Contains(string(params), `"position":{"line":0,"character":1}`) {
		t.Errorf("params = %s", params)
	}
}

func TestCancelledCompletionFallbackReturnsTheCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	h := newServerHarness(t, lsp.ServerSpec{CompletionFallback: func(context.Context, lsp.CompletionRequest) []lsp.CompletionItem {
		cancel()
		return []lsp.CompletionItem{{Label: "late"}}
	}})
	id, _ := h.open(t, "main.go", "a\n")
	if _, err := h.manager.Completion(ctx, h.session.ID, id, 1, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
}

func TestServerCapabilitiesReadCompletionAndReferences(t *testing.T) {
	for raw, want := range map[string]bool{`{}`: false, `{"completionProvider":null,"referencesProvider":false}`: false,
		`{"completionProvider":{},"referencesProvider":{}}`: true, `{"completionProvider":{"triggerCharacters":["."]},"referencesProvider":true}`: true} {
		var capabilities serverCapabilities
		if err := json.Unmarshal([]byte(raw), &capabilities); err != nil {
			t.Fatal(err)
		}
		if providerEnabled(capabilities.CompletionProvider) != want || providerEnabled(capabilities.ReferencesProvider) != want {
			t.Errorf("%s: completion %s, references %s", raw, capabilities.CompletionProvider, capabilities.ReferencesProvider)
		}
	}
}
