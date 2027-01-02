package golang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

func TestCovGoDocumentLanguageIDRecognizesOnlySupportedFiles(t *testing.T) {
	tests := []struct {
		path string
		want string
		ok   bool
	}{
		{"src/main.go", "go", true},
		{"src/MAIN.GO", "go", true},
		{"go.mod", "go.mod", true},
		{"nested/GO.MOD", "go.mod", true},
		{"go.work", "go.work", true},
		{"nested/Go.Work", "go.work", true},
		{"go.mod.backup", "", false},
		{"main.go.txt", "", false},
		{"dir.go/file", "", false},
		{"", "", false},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			got, ok := New().DocumentLanguageID(test.path)
			if got != test.want || ok != test.ok {
				t.Fatalf("DocumentLanguageID(%q) = %q, %v; want %q, %v", test.path, got, ok, test.want, test.ok)
			}
		})
	}
}

func TestCovGoDeclarationSourceIncludesGeneralDeclarationDocs(t *testing.T) {
	const source = "package p\n\n// Answer docs.\nconst Answer = 42  \n\nvar Other = 1\n"
	code, line, found := New().DeclarationSource(source, positionAt(t, source, "Answer =", 0))
	if !found || line != 3 || code != "// Answer docs.\nconst Answer = 42" {
		t.Fatalf("DeclarationSource = %q, line %d, %v", code, line, found)
	}
	if _, _, found := New().DeclarationSource(source, positionAt(t, source, "\nvar Other", 0)); found {
		t.Fatal("position between declarations resolved to a declaration")
	}
	if _, _, found := New().DeclarationSource(source, positionAt(t, source, "package", 0)); found {
		t.Fatal("package clause resolved to a declaration")
	}
}

func TestCovGoDeclarationSourceRejectsInvalidPositions(t *testing.T) {
	const source = "package p\n\nvar Value = 1\n"
	for _, position := range []lsp.Position{{Line: 99}, {Line: -1}, {Character: -1}} {
		if _, _, found := New().DeclarationSource(source, position); found {
			t.Fatalf("invalid position %+v resolved to a declaration", position)
		}
	}
	if doc := declarationDoc(&ast.BadDecl{}); doc != nil {
		t.Fatalf("bad declaration doc = %v", doc)
	}
}

func TestCovGoClassifyUsagesCoversDeclarationAndWriteForms(t *testing.T) {
	const source = `package p

type Thing struct{ Field int }

var Text = "hello"

func Function() {
	var Local int
	Local++
	Short := 1
	Short++
label:
	for Local = range []int{1} {
		break label
	}
	for _, Value := range []int{2} {
		_ = Value
	}
}
`
	positions := []lsp.Position{
		positionAt(t, source, "Thing struct", 0),
		positionAt(t, source, "Field int", 0),
		positionAt(t, source, "Function()", 0),
		positionAt(t, source, "Local int", 0),
		positionAt(t, source, "Local++", 0),
		positionAt(t, source, "Short :=", 0),
		positionAt(t, source, "Short++", 0),
		positionAt(t, source, "label:", 0),
		positionAt(t, source, "Local = range", 0),
		positionAt(t, source, "break label", 7),
		positionAt(t, source, "Value :=", 0),
		positionAt(t, source, "_ = Value", 6),
		positionAt(t, source, `"hello"`, 1),
		{Line: 99, Character: 0},
	}
	got := New().ClassifyUsages(source, positions)
	want := []string{
		UsageDeclaration,
		UsageDeclaration,
		UsageDeclaration,
		UsageDeclaration,
		UsageWrite,
		UsageDeclaration,
		UsageWrite,
		UsageDeclaration,
		UsageWrite,
		UsageRead,
		UsageDeclaration,
		UsageRead,
		"",
		"",
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("usages = %v, want %v", got, want)
	}
}

func TestCovGoUsageParsingHandlesEmptyAndOutOfRangeInputs(t *testing.T) {
	if got := New().ClassifyUsages("", []lsp.Position{{}}); len(got) != 1 || got[0] != "" {
		t.Fatalf("empty source usages = %v", got)
	}
	if got := (&usageFile{}).usageAt(lsp.Position{}); got != "" {
		t.Fatalf("zero usage file = %q", got)
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", "package p\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	if path := enclosingPath(file, nil, 0); path != nil {
		t.Fatalf("path without token file = %v", path)
	}
	if path := enclosingPath(file, fset.File(file.Pos()), 1000); path != nil {
		t.Fatalf("out-of-range path = %v", path)
	}
	ident := ast.NewIdent("value")
	if node := nodeAt([]ast.Node{ident}, -1); node != nil {
		t.Fatalf("negative node index = %T", node)
	}
	if got := usageOf([]ast.Node{ident}); got != UsageRead {
		t.Fatalf("isolated identifier usage = %q", got)
	}
	if got := usageOf([]ast.Node{&ast.BasicLit{}}); got != "" {
		t.Fatalf("literal usage = %q", got)
	}
}
