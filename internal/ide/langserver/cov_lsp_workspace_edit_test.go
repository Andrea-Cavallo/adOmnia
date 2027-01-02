package langserver

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

func covLSPWorkspaceRaw(t *testing.T, value any) jsonv1.RawMessage {
	t.Helper()
	raw, err := jsonv1.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCovLSPWorkspaceChangeRejectsUnsupportedOperations(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	_, path := h.open(t, "main.go", mainSource)
	uri := lsp.FileURI(path)
	tests := []struct {
		name string
		raw  jsonv1.RawMessage
	}{
		{name: "delete", raw: covLSPWorkspaceRaw(t, map[string]any{"kind": "delete", "uri": uri})},
		{name: "overwrite", raw: covLSPWorkspaceRaw(t, map[string]any{"kind": "create", "uri": uri, "options": map[string]bool{"overwrite": true}})},
		{name: "incomplete rename", raw: covLSPWorkspaceRaw(t, map[string]any{"kind": "rename", "oldUri": uri})},
		{name: "malformed document change", raw: jsonv1.RawMessage(`not json`)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			change, err := h.manager.workspaceChange(h.state, "unsafe", lsp.WorkspaceEdit{DocumentChanges: []jsonv1.RawMessage{test.raw}})
			if err == nil || !strings.Contains(err.Error(), "unsupported file operations") {
				t.Fatalf("change = %+v, error = %v", change, err)
			}
		})
	}
}

func TestCovLSPWorkspaceChangeRejectsInvalidTextEdits(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	_, path := h.open(t, "main.go", mainSource)
	uri := lsp.FileURI(path)
	tests := []struct {
		name  string
		edits []lsp.TextEdit
		want  string
	}{
		{
			name:  "negative position",
			edits: []lsp.TextEdit{{Range: lspRange(-1, 0, 0, 1), NewText: "x"}},
			want:  "invalid negative position",
		},
		{
			name:  "inverted range",
			edits: []lsp.TextEdit{{Range: lspRange(0, 5, 0, 1), NewText: "x"}},
			want:  "intervallo di modifica invertito",
		},
		{
			name: "overlapping ranges",
			edits: []lsp.TextEdit{
				{Range: lspRange(0, 0, 0, 5), NewText: "first"},
				{Range: lspRange(0, 3, 0, 7), NewText: "second"},
			},
			want: "overlapping edits",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			change, err := h.manager.workspaceChange(h.state, "invalid", lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{uri: test.edits}})
			if err == nil || !strings.Contains(err.Error(), "main.go:") || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("change = %+v, error = %v", change, err)
			}
			if len(change.Files) != 0 {
				t.Fatalf("invalid edit returned files: %+v", change.Files)
			}
		})
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != mainSource {
		t.Fatalf("invalid previews changed the disk file: %q", content)
	}
}

func TestCovLSPResolveCommandMergesResourceOperationsWithoutWriting(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	oldID, oldPath := h.open(t, "old.go", "package old\n")
	oldURI := lsp.FileURI(oldPath)
	createdPath := filepath.Join(h.root, "created.go")
	createdURI := lsp.FileURI(createdPath)
	movedPath := filepath.Join(h.root, "moved.go")
	movedURI := lsp.FileURI(movedPath)
	edit := lsp.WorkspaceEdit{DocumentChanges: []jsonv1.RawMessage{
		covLSPWorkspaceRaw(t, map[string]any{"kind": "create", "uri": createdURI}),
		covLSPWorkspaceRaw(t, map[string]any{"kind": "rename", "oldUri": oldURI, "newUri": movedURI}),
		covLSPWorkspaceRaw(t, lsp.TextDocumentEdit{
			TextDocument: lsp.VersionedTextDocumentIdentifier{URI: createdURI},
			Edits:        []lsp.TextEdit{{Range: lspRange(0, 0, 0, 0), NewText: "package created\n"}},
		}),
		covLSPWorkspaceRaw(t, lsp.TextDocumentEdit{
			TextDocument: lsp.VersionedTextDocumentIdentifier{URI: movedURI},
			Edits:        []lsp.TextEdit{{Range: lspRange(0, 8, 0, 11), NewText: "new"}},
		}),
	}}
	h.server.handle("workspace/executeCommand", func(params jsonv1.RawMessage) (any, error) {
		var request struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(params, &request); err != nil {
			return nil, err
		}
		if request.Command != "project.refactor" {
			return nil, fmt.Errorf("unexpected command %q", request.Command)
		}
		var applied map[string]any
		if err := h.server.conn.Call(t.Context(), "workspace/applyEdit", lsp.ApplyWorkspaceEditParams{Edit: edit}, &applied); err != nil {
			return nil, err
		}
		if applied["applied"] != true {
			return nil, errors.New("edit not applied")
		}
		return nil, nil
	})
	h.state.mu.Lock()
	h.state.codeActions["cov-command"] = lsp.CodeAction{Title: "Project refactor", Command: &lsp.Command{Command: "project.refactor"}}
	h.state.mu.Unlock()

	change, err := h.manager.ResolveCodeAction(t.Context(), h.session.ID, "cov-command")
	if err != nil {
		t.Fatal(err)
	}
	if change.Label != "Project refactor" || len(change.Files) != 2 {
		t.Fatalf("change = %+v", change)
	}
	created, moved := change.Files[0], change.Files[1]
	if created.RelativePath != "created.go" || !created.Created || created.NewContent != "package created\n" || created.OriginalContent != "" || created.DocumentID != "" {
		t.Fatalf("created file = %+v", created)
	}
	if moved.RelativePath != "old.go" || moved.RenamedTo != "moved.go" || moved.NewContent != "package new\n" || moved.OriginalContent != "package old\n" || moved.DocumentID != oldID {
		t.Fatalf("moved file = %+v", moved)
	}
	if _, err := os.Stat(createdPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview created %s: %v", createdPath, err)
	}
	if _, err := os.Stat(movedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview renamed to %s: %v", movedPath, err)
	}
	content, err := os.ReadFile(oldPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "package old\n" {
		t.Fatalf("preview changed the source file: %q", content)
	}
}

func TestCovLSPWorkspaceChangePrefersSynchronizedBuffer(t *testing.T) {
	h := newServerHarness(t, lsp.ServerSpec{})
	path := filepath.Join(h.root, "buffer.go")
	writeFixtureFile(t, h.root, "buffer.go", "package disk\n")
	id := DocumentID("buffer")
	uri := lsp.FileURI(path)
	h.manager.TrackDocument(h.session, Document{ID: id, URI: uri, Path: path}, "package buffer\n", false)
	h.server.waitNotification(t, "textDocument/didOpen")

	change, err := h.manager.workspaceChange(h.state, "preview", lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{
		uri: {{Range: lspRange(0, 0, 0, 0), NewText: "// preview\n"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(change.Files) != 1 {
		t.Fatalf("files = %+v", change.Files)
	}
	file := change.Files[0]
	if file.DocumentID != id || file.OriginalContent != "package buffer\n" || file.NewContent != "// preview\npackage buffer\n" {
		t.Fatalf("file = %+v", file)
	}
	if len(file.Edits) != 1 || file.Edits[0].Range != (EditorRange{StartLine: 1, StartColumn: 1, EndLine: 1, EndColumn: 1}) {
		t.Fatalf("edits = %+v", file.Edits)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "package disk\n" {
		t.Fatalf("preview changed the disk file: %q", content)
	}
}

func TestCovLSPResolveCommandValidatesTransportAndAppliedEdits(t *testing.T) {
	t.Run("command transport failure", func(t *testing.T) {
		h := newServerHarness(t, lsp.ServerSpec{})
		h.server.handle("workspace/executeCommand", func(jsonv1.RawMessage) (any, error) {
			return nil, errors.New("command failed")
		})
		h.state.mu.Lock()
		h.state.codeActions["command"] = lsp.CodeAction{Title: "Command", Command: &lsp.Command{Command: "project.refactor"}}
		h.state.mu.Unlock()
		if _, err := h.manager.ResolveCodeAction(t.Context(), h.session.ID, "command"); err == nil || !strings.Contains(err.Error(), "command failed") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("unsupported edit applied during command", func(t *testing.T) {
		h := newServerHarness(t, lsp.ServerSpec{})
		edit := lsp.WorkspaceEdit{DocumentChanges: []jsonv1.RawMessage{
			covLSPWorkspaceRaw(t, map[string]any{"kind": "delete", "uri": lsp.FileURI(filepath.Join(h.root, "main.go"))}),
		}}
		h.server.handle("workspace/executeCommand", func(jsonv1.RawMessage) (any, error) {
			var applied map[string]any
			if err := h.server.conn.Call(t.Context(), "workspace/applyEdit", lsp.ApplyWorkspaceEditParams{Edit: edit}, &applied); err != nil {
				return nil, err
			}
			if applied["applied"] != true {
				return nil, errors.New("edit not applied")
			}
			return nil, nil
		})
		h.state.mu.Lock()
		h.state.codeActions["command"] = lsp.CodeAction{Title: "Command", Command: &lsp.Command{Command: "project.refactor"}}
		h.state.mu.Unlock()
		if _, err := h.manager.ResolveCodeAction(t.Context(), h.session.ID, "command"); err == nil || !strings.Contains(err.Error(), "unsupported file operations") {
			t.Fatalf("error = %v", err)
		}
	})
}
