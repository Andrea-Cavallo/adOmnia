package langserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

func TestHierarchyPreviewUsesBufferWithoutOpeningDocuments(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "order.go")
	disk := "package order\nfunc Save() { println(1) }\n"
	buffer := "package order\nfunc Save() { println(2) }\n"
	if err := os.WriteFile(path, []byte(disk), 0600); err != nil {
		t.Fatal(err)
	}
	uri := lsp.FileURI(path)
	manager := NewLSPManager(newLanguageRegistry())
	state := &lspSession{id: "s", language: "go", root: root, documents: map[DocumentID]*trackedDocument{"d": {id: "d", uri: uri, path: path, text: buffer}}, byURI: map[string]DocumentID{uri: "d"}}
	manager.sessions[lspKey{session: "s", language: "go"}] = state
	token, _ := jsonutil.Marshal(hierarchyItem{Name: "Save", URI: uri, SelectionRange: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 9}}})
	result, err := manager.HierarchyPreview("s", string(token))
	if err != nil || !result.Found || !strings.Contains(result.Code, "println(2)") {
		t.Fatalf("preview = %+v, %v", result, err)
	}
	if len(state.documents) != 1 || state.process != nil {
		t.Fatal("preview changed document/server lifecycle")
	}
	delete(state.documents, "d")
	delete(state.byURI, uri)
	result, err = manager.HierarchyPreview("s", string(token))
	if err != nil || !strings.Contains(result.Code, "println(1)") || len(state.documents) != 0 {
		t.Fatalf("disk preview = %+v, %v", result, err)
	}
	if _, err = manager.HierarchyPreview("s", "{}"); err == nil {
		t.Fatal("accepted invalid token")
	}
}

// A JDK or library node keeps the server's jdt:// URI: its preview and its file are the virtual copy.
func TestHierarchyNodeInVirtualDocument(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "virtual", "Xid.java")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package javax.transaction.xa;\npublic interface Xid {\n  int getFormatId();\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const uri = "jdt://contents/java.transaction.xa/javax.transaction.xa/Xid.class"
	manager := NewLSPManager(newLanguageRegistry())
	manager.sessions[lspKey{session: "s", language: "go"}] = &lspSession{id: "s", language: "go", root: root, documents: map[DocumentID]*trackedDocument{}, byURI: map[string]DocumentID{}, virtualURIs: map[string]string{path: uri}}
	token, _ := jsonutil.Marshal(hierarchyItem{Name: "getFormatId", URI: uri, SelectionRange: lsp.Range{Start: lsp.Position{Line: 2, Character: 6}, End: lsp.Position{Line: 2, Character: 17}}})
	got, err := manager.HierarchyTokenPath("s", string(token))
	if err != nil || got != path {
		t.Fatalf("path = %q, %v", got, err)
	}
	result, err := manager.HierarchyPreview("s", string(token))
	if err != nil || !strings.Contains(result.Code, "getFormatId") {
		t.Fatalf("preview = %+v, %v", result, err)
	}
	unknown, _ := jsonutil.Marshal(hierarchyItem{Name: "x", URI: "jdt://contents/unknown.class"})
	if _, err := manager.HierarchyTokenPath("s", string(unknown)); err == nil {
		t.Fatal("an URI no server knows must not resolve")
	}
}
