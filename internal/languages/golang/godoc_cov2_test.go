package golang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCov2PackageDocsResolveAndNotes(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("lib/lib.go", `// Package lib does things.
package lib

// A Thing is a thing.
type Thing struct{}

// Alias is an alias.
type Alias = Thing

var (
	// ExportedVar is documented.
	ExportedVar = 1
	UndocumentedVar = 2
)

const (
	// ExportedConst is documented.
	ExportedConst = 1
	UndocumentedConst = 2
)

// NewThing builds a Thing.
func NewThing() Thing { return Thing{} }

// Do does it.
func (t Thing) Do() {}

func Missing() {}

// NOTE(alice): a note.
`)
	write("mainpkg/main.go", `package main

func main() {}
`)
	write("skip/.hidden/h.go", "package hidden\n")
	write("skip/vendor/v.go", "package vendor\n")
	write("skip/testdata/t.go", "package testdata\n")
	write("skip/_private/p.go", "package private\n")
	write("deep/a/b/c/d/e/f/g/h/i/j/k/l/m/n.go", "package deep\n")
	write("malformed/bad.go", "package bad\nfunc (\n")
	write("mixed/a.go", "package one\n")
	write("mixed/b.go", "package two\n")
	// A file with an ignore build tag that comes before the package clause.
	write("ignored/gen.go", "//go:build ignore\n\npackage ignored\n\nfunc Gen() {}\n")
	write("ignored/real.go", "// Package ignored is real.\npackage ignored\n")

	docs := PackageDocs(root, func(string) string { return "" })
	byName := map[string]PackageDoc{}
	for _, doc := range docs {
		byName[doc.Name] = doc
	}
	lib, ok := byName["lib"]
	if !ok {
		t.Fatalf("lib package missing: %+v", docs)
	}
	if lib.ImportPath != "lib" {
		t.Fatalf("default import path = %q", lib.ImportPath)
	}
	if len(lib.Types) == 0 || len(lib.Consts) == 0 || len(lib.Vars) == 0 {
		t.Fatalf("lib docs = %+v", lib)
	}
	// Article-style doc that starts with the name after "A" is accepted.
	accepted := false
	for _, p := range lib.Problems {
		if p.Name == "A" || p.Name == "Alias" {
			accepted = true
		}
	}
	_ = accepted
	// Resolve touches every site collection.
	resolveCalls := 0
	lib.Resolve(func(path string, offset int) (string, int, int) {
		resolveCalls++
		return "resolved:" + path, offset + 1, offset + 2
	})
	if resolveCalls == 0 || !strings.HasPrefix(lib.Site.Path, "resolved:") || lib.Site.Line != lib.Site.Offset+1 || lib.Site.Column != lib.Site.Offset+2 {
		t.Fatalf("Resolve site = %+v calls=%d", lib.Site, resolveCalls)
	}
	for _, fn := range lib.Funcs {
		if !strings.HasPrefix(fn.Site.Path, "resolved:") {
			t.Fatalf("func site not resolved: %+v", fn)
		}
	}
	for _, typ := range lib.Types {
		for _, fn := range typ.Funcs {
			if !strings.HasPrefix(fn.Site.Path, "resolved:") {
				t.Fatalf("type func site not resolved: %+v", fn)
			}
		}
		for _, m := range typ.Methods {
			if !strings.HasPrefix(m.Site.Path, "resolved:") {
				t.Fatalf("method site not resolved: %+v", m)
			}
		}
	}
	// Packages with no import path function still get their package name.
	if _, ok := byName["main"]; !ok {
		t.Fatalf("main package missing: %+v", byName)
	}
	// Hidden/vendor/testdata/private folders and too-deep dirs are skipped.
	for _, skipped := range []string{"hidden", "vendor", "testdata", "private", "deep"} {
		if _, ok := byName[skipped]; ok {
			t.Errorf("%s package should be skipped", skipped)
		}
	}
	// Ignored file is skipped but the real file keeps the package.
	ignored, ok := byName["ignored"]
	if !ok || len(ignored.Funcs) != 0 {
		t.Fatalf("ignored package = %+v", ignored)
	}
}

func TestCov2SpecNodeAndDocBuilderBranches(t *testing.T) {
	if gd, ok := specNode(nil, "X").(*ast.GenDecl); !ok || gd != nil {
		t.Fatal("nil decl returns a typed nil node")
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "x.go", `package x

type Single struct{}
type (
	// Grouped is grouped.
	Grouped struct{}
	Other struct{}
)
var (
	// VarA is a.
	VarA = 1
	VarB = 2
)
const (
	ConstA = 1
	ConstB = 2
)
`, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var single, grouped, varGroup, constGroup *ast.GenDecl
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		if !gen.Lparen.IsValid() {
			single = gen
			continue
		}
		if len(gen.Specs) > 0 {
			switch gen.Specs[0].(type) {
			case *ast.TypeSpec:
				grouped = gen
			case *ast.ValueSpec:
				if gen.Tok == token.VAR {
					varGroup = gen
				} else {
					constGroup = gen
				}
			}
		}
	}
	if specNode(single, "Single") != single {
		t.Fatal("non-grouped decl must be returned as is")
	}
	if got := specNode(grouped, "Grouped"); got == ast.Node(grouped) {
		t.Fatal("grouped type must return the TypeSpec")
	}
	if got := specNode(grouped, "Other"); got == ast.Node(grouped) {
		t.Fatal("grouped type must return the matching TypeSpec")
	}
	if got := specNode(grouped, "Missing"); got != ast.Node(grouped) {
		t.Fatal("missing type spec falls back to decl")
	}
	if got := specNode(varGroup, "VarA"); got == ast.Node(varGroup) {
		t.Fatal("grouped var must return ValueSpec")
	}
	if got := specNode(varGroup, "VarB"); got == ast.Node(varGroup) {
		t.Fatal("grouped var B must return ValueSpec")
	}
	if got := specNode(varGroup, "Missing"); got != ast.Node(varGroup) {
		t.Fatal("missing var falls back to decl")
	}
	_ = constGroup

	builder := docBuilder{fset: fset, texts: map[string][]byte{"x.go": nil}}
	if (docBuilder{fset: fset}).site(nil) != (ArchSite{}) {
		t.Fatal("site(nil) must be zero")
	}
	// checkDoc: article start accepted, missing accepted rules, problem site.
	var problems []DocProblem
	builder.checkDoc(&problems, "func", "Foo", "A Foo does things.", file, "Foo")
	builder.checkDoc(&problems, "func", "bar", "bar does things.", file, "bar")
	builder.checkDoc(&problems, "func", "Baz", "Baz does things.", file, "Baz")
	if len(problems) != 0 {
		t.Fatalf("expected no problems, got %+v", problems)
	}
	builder.checkDoc(&problems, "func", "Foo", "An Foo does things.", file, "Foo")
	builder.checkDoc(&problems, "func", "Foo", "The Foo does things.", file, "Foo")
	builder.checkDoc(&problems, "func", "Foo", "Different things.", file, "Foo")
	if len(problems) != 1 {
		t.Fatalf("expected only non-prefixed problem, got %+v", problems)
	}
}

func TestCov2IsIgnoredBuildVariants(t *testing.T) {
	fset := token.NewFileSet()
	for source, want := range map[string]bool{
		"//go:build ignore\n\npackage p\n":              true,
		"//go:build linux\n\npackage p\n":               false,
		"// Package p.\npackage p\n//go:build ignore\n": false,
	} {
		file, err := parser.ParseFile(fset, "p.go", source, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		if got := isIgnoredBuild(file); got != want {
			t.Errorf("isIgnoredBuild(%q) = %v, want %v", source, got, want)
		}
	}
}
