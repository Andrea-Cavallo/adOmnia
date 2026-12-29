package codestudio

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func writeTree(t *testing.T, root string, files []string) {
	t.Helper()
	for _, file := range files {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("package x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestQuickOpenRanksNamesFirstAndMatchesSubsequences(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, []string{"internal/server/handler.go", "cmd/server/main.go", "server.go", "pkg/p250/file7.go", "pkg/p025/file7.go", "node_modules/server.go"})
	manager := NewDocumentManager()
	project := Project{RealPath: root}
	results, err := manager.QuickOpen(project, "server", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 || results[0].RelativePath != "server.go" {
		t.Fatalf("il nome deve battere il percorso e le cartelle ignorate restano fuori: %+v", results)
	}
	results, _ = manager.QuickOpen(project, "p250file7", 10)
	if len(results) != 1 || results[0].RelativePath != "pkg/p250/file7.go" {
		t.Fatalf("sottosequenza non trovata: %+v", results)
	}
	results, _ = manager.QuickOpen(project, "p250/file7", 10)
	if len(results) != 1 || results[0].RelativePath != "pkg/p250/file7.go" {
		t.Fatalf("percorso non trovato: %+v", results)
	}
}

func TestQuickOpenIndexIsRebuiltAfterInvalidation(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, []string{"a.go"})
	manager := NewDocumentManager()
	project := Project{RealPath: root}
	if results, _ := manager.QuickOpen(project, "b.go", 10); len(results) != 0 {
		t.Fatal("b.go non esiste ancora")
	}
	writeTree(t, root, []string{"b.go"})
	if results, _ := manager.QuickOpen(project, "b.go", 10); len(results) != 0 {
		t.Fatal("senza invalidazione l'indice resta quello costruito")
	}
	manager.InvalidateFileIndex(root)
	if results, _ := manager.QuickOpen(project, "b.go", 10); len(results) != 1 {
		t.Fatal("dopo l'invalidazione il nuovo file deve comparire")
	}
}

func TestQuickOpenStaysFastOnLargeProjects(t *testing.T) {
	root := t.TempDir()
	files := make([]string, 0, 3200)
	for pkg := range 400 {
		for file := range 8 {
			files = append(files, fmt.Sprintf("pkg/p%03d/file%d.go", pkg, file))
		}
	}
	writeTree(t, root, files)
	manager := NewDocumentManager()
	project := Project{RealPath: root}
	if _, err := manager.QuickOpen(project, "", 10); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	for _, query := range []string{"p", "p2", "p25", "p250", "p250/", "p250/f", "p250/file7"} {
		if _, err := manager.QuickOpen(project, query, 100); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("7 ricerche su 3.200 file in %s: troppo lente", elapsed)
	}
}

func TestQuickOpenNamesWithAccentsAndDuplicates(t *testing.T) {
	manager := NewDocumentManager()
	project := Project{RealPath: "root"}
	var files []indexedFile
	// "İ" minuscola occupa un byte in più: il nome non inizia più nello stesso punto.
	for _, path := range []string{"İstanbul/deep/Caffè.go", "b/main.go", "a/main.go", "deep/er/main.go", "main.go"} {
		files = append(files, newIndexedFile(path))
	}
	manager.files.byRoot["root"] = files
	paths := func(query string, limit int) []string {
		results, err := manager.QuickOpen(project, query, limit)
		if err != nil {
			t.Fatal(err)
		}
		found := []string{}
		for _, result := range results {
			found = append(found, result.RelativePath)
		}
		return found
	}
	if got := paths("CAFFÈ", 10); !slices.Equal(got, []string{"İstanbul/deep/Caffè.go"}) {
		t.Fatalf("accenti: %v", got)
	}
	want := []string{"main.go", "b/main.go", "a/main.go", "deep/er/main.go"} // il più corto, poi l'ordine del progetto
	if got := paths("main.go", 10); !slices.Equal(got, want) {
		t.Fatalf("duplicati: %v", got)
	}
	if got := paths("main.go", 2); !slices.Equal(got, want[:2]) {
		t.Fatalf("limite: %v", got)
	}
}
