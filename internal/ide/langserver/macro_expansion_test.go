package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

const expandMethod = "demo/expandMacro"

func TestExpandMacroReturnsTheNameAndTheExpansion(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{MacroExpansionMethod: expandMethod})
	var asked lsp.TextDocumentPositionParams
	h.server.handle(expandMethod, func(params jsonv1.RawMessage) (any, error) {
		return map[string]string{"name": "two!", "expansion": "n + n\n"}, jsonv1.Unmarshal(params, &asked)
	})
	id, path := h.open(t, "main.go", "package main\n")

	got, err := h.manager.ExpandMacro(t.Context(), h.session.ID, id, 3, 5)
	if err != nil || got != (MacroExpansion{Name: "two!", Expansion: "n + n\n"}) {
		t.Fatalf("ExpandMacro = %+v, %v", got, err)
	}
	if asked.TextDocument.URI != lsp.FileURI(path) || asked.Position != (lsp.Position{Line: 2, Character: 4}) {
		t.Fatalf("request = %+v", asked)
	}
}

func TestExpandMacroSaysWhyThereIsNoExpansion(t *testing.T) {
	const blocked = "macros are off"
	refuse := func(expansion string) string {
		if expansion == "" || strings.Contains(expansion, "disabled") {
			return blocked
		}
		return ""
	}
	cases := []struct {
		name    string
		answer  any
		err     error
		refuse  func(string) string
		loading bool
		want    string
	}{
		{name: "not on a macro", want: "Place the cursor on a macro call."},
		{name: "not on a macro with the setting off", refuse: refuse, want: "Place the cursor on a macro call. " + blocked},
		{name: "expansion refused by the setting", refuse: refuse, answer: map[string]string{"name": "sql!", "expansion": "expansion is disabled"}, want: blocked},
		{name: "server still loading", loading: true, want: "Place the cursor on a macro call. Demo is still working (Indexing), so the macro may not be known yet: try again when it finishes."},
		{name: "content modified", err: &lsp.ResponseError{Code: -32801, Message: "content modified"}, want: "Demo is still loading the project: try again in a moment"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			h := newServerHarness(t, lsp.ServerSpec{Name: "Demo", MacroExpansionMethod: expandMethod, MacroExpansionRefusal: test.refuse})
			h.server.handle(expandMethod, func(jsonv1.RawMessage) (any, error) { return test.answer, test.err })
			if test.loading {
				h.state.mu.Lock()
				h.state.progress = map[string]progressTrace{"index": {title: "Indexing", started: time.Now()}}
				h.state.mu.Unlock()
			}
			id, _ := h.open(t, "main.go", "package main\n")
			got, err := h.manager.ExpandMacro(t.Context(), h.session.ID, id, 1, 1)
			if err == nil || err.Error() != test.want {
				t.Fatalf("ExpandMacro = %+v, %v; want error %q", got, err, test.want)
			}
		})
	}
}

// A macro that expands to nothing is an answer, not a missing expansion, whatever the project settings are.
func TestExpandMacroKeepsAnEmptyExpansion(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{MacroExpansionMethod: expandMethod, MacroExpansionRefusal: func(string) string { return "off" }})
	h.server.answer(expandMethod, map[string]string{"name": "nothing!", "expansion": ""})
	id, _ := h.open(t, "main.go", "package main\n")
	if got, err := h.manager.ExpandMacro(t.Context(), h.session.ID, id, 1, 1); err != nil || got.Name != "nothing!" || got.Expansion != "" {
		t.Fatalf("ExpandMacro = %+v, %v", got, err)
	}
}

func TestExpandMacroNeedsAServerThatExpands(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{Name: "Demo"})
	id, _ := h.open(t, "main.go", "package main\n")
	if _, err := h.manager.ExpandMacro(t.Context(), h.session.ID, id, 1, 1); err == nil || err.Error() != "Demo cannot expand macros" {
		t.Fatalf("error = %v", err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	h.state.options.MacroExpansionMethod = expandMethod
	if _, err := h.manager.ExpandMacro(cancelled, h.session.ID, id, 1, 1); err == nil {
		t.Fatal("a cancelled request must fail")
	}
}
