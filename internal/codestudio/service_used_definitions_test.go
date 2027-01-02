package codestudio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const usedShop = `package shop

import (
	"errors"
	"strings"
)

// Order is what a customer asks for.
type Order struct {
	Cans int
}

var ErrEmpty = errors.New("empty")

const maxCans = 24

func quote(o Order) (int, error) {
	if o.Cans == 0 {
		return 0, ErrEmpty
	}
	_ = strings.ToUpper("x")
	return min(o.Cans, maxCans), nil
}
`

// The types and values of a function are found also when its file is not open, and only project code comes back.
func TestUsedDefinitionsWithRealGopls(t *testing.T) {
	gopls := findGoplsForTest(t)
	root := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module shop\n\ngo 1.22\n", "shop.go": usedShop, "main.go": "package shop\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	recorder := &eventRecorder{}
	service := NewService(&memoryStore{}, recorder.record)
	t.Cleanup(service.Shutdown)
	session := startLanguageServerForTest(t, service, recorder, root, gopls)
	at := func(word string) EditorRange {
		offset := strings.LastIndex(usedShop, word)
		line := strings.Count(usedShop[:offset], "\n") + 1
		column := offset - strings.LastIndex(usedShop[:offset], "\n")
		return EditorRange{StartLine: line, StartColumn: column, EndLine: line, EndColumn: column + len(word)}
	}
	found, err := service.UsedDefinitions(context.Background(), string(session.ID), "shop.go", []EditorRange{at("Order)"), at("ErrEmpty"), at("maxCans"), at("ToUpper"), at("Cans, "), {StartLine: 1, StartColumn: 1}})
	if err != nil || len(found) != 6 {
		t.Fatalf("found = %+v, %v", found, err)
	}
	for index, want := range []string{"// Order is", "var ErrEmpty", "const maxCans", "", "// Order is", ""} {
		if got := found[index]; !strings.HasPrefix(got.Code, want) || got.Found != (want != "") || (want == "" && got.Code != "") {
			t.Errorf("definition %d = %+v, want %q", index, got, want)
		}
	}
	if library := found[3].Location.Path; !strings.HasSuffix(filepath.ToSlash(library), "strings/strings.go") {
		t.Errorf("library path = %q", library)
	}
	if _, err := service.UsedDefinitions(context.Background(), string(session.ID), "../shop.go", nil); err == nil {
		t.Error("a file outside the project was accepted")
	}
}

func TestUsedDefinitionsNeedsALanguageServer(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.UsedDefinitions(context.Background(), string(session.ID), "a.go", []EditorRange{{StartLine: 1, StartColumn: 1}}); err == nil {
		t.Fatal("definitions without a language server")
	}
}
