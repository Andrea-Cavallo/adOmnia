package golang

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

type covGoImporter map[string]*types.Package

func (i covGoImporter) Import(path string) (*types.Package, error) {
	pkg := i[path]
	if pkg == nil {
		return nil, fmt.Errorf("no fixture package for %s", path)
	}
	return pkg, nil
}

func covGoTypeCheckedFile(t *testing.T, fset *token.FileSet, path, packagePath, source string, importer types.Importer) *fileInfo {
	t.Helper()
	syntax, err := parser.ParseFile(fset, path, source, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Instances:  map[*ast.Ident]types.Instance{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Implicits:  map[ast.Node]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
		Scopes:     map[ast.Node]*types.Scope{},
	}
	config := types.Config{Importer: importer}
	typed, err := config.Check(packagePath, fset, []*ast.File{syntax}, info)
	if err != nil {
		t.Fatalf("type-check fixture: %v", err)
	}
	pkg := &packages.Package{
		ID:              packagePath,
		Name:            typed.Name(),
		PkgPath:         packagePath,
		Types:           typed,
		TypesInfo:       info,
		Syntax:          []*ast.File{syntax},
		GoFiles:         []string{path},
		CompiledGoFiles: []string{path},
		Imports:         map[string]*packages.Package{},
	}
	return &fileInfo{pkg: pkg, file: syntax, text: []byte(source)}
}

func covGoFunctionDecl(t *testing.T, file *ast.File, name string) *ast.FuncDecl {
	t.Helper()
	for _, declaration := range file.Decls {
		if function, ok := declaration.(*ast.FuncDecl); ok && function.Name.Name == name {
			return function
		}
	}
	t.Fatalf("function %s not found", name)
	return nil
}

func TestCovGoASTReceiverTypeNameHandlesPointersAndGenerics(t *testing.T) {
	tests := []struct {
		expression string
		want       string
	}{
		{"Point", "Point"},
		{"*Point", "Point"},
		{"Box[T]", "Box"},
		{"*Pair[A, B]", "Pair"},
		{"pkg.Point", ""},
		{"[]Point", ""},
	}
	for _, test := range tests {
		t.Run(test.expression, func(t *testing.T) {
			expression, err := parser.ParseExpr(test.expression)
			if err != nil {
				t.Fatal(err)
			}
			if got := astReceiverTypeName(expression); got != test.want {
				t.Fatalf("astReceiverTypeName(%s) = %q, want %q", test.expression, got, test.want)
			}
		})
	}
}

func TestCovGoDeclaredObjectSupportsSingleValuesAndRejectsImports(t *testing.T) {
	fset := token.NewFileSet()
	info := covGoTypeCheckedFile(t, fset, "values.go", "example.com/m/a", "package a\n\nvar Value = 1\nconst Answer = 2\n", nil)
	for index, want := range []string{"Value", "Answer"} {
		object, err := declaredObject(info.pkg.TypesInfo, info.file.Decls[index])
		if err != nil || object == nil || object.Name() != want {
			t.Fatalf("declaration %d object = %v, %v; want %s", index, object, err, want)
		}
	}

	importFset := token.NewFileSet()
	importFile, err := parser.ParseFile(importFset, "import.go", "package a\nimport \"fmt\"\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := declaredObject(&types.Info{}, importFile.Decls[0]); err == nil || !strings.Contains(err.Error(), "unsupported declaration") {
		t.Fatalf("import declaration error = %v", err)
	}
}

func TestCovGoTopLevelDeclAtObservesBoundariesAndExcludesMethods(t *testing.T) {
	const source = "package a\n\ntype T struct{}\n\nvar Value = 1\n\nfunc (T) Method() {}\n"
	fset := token.NewFileSet()
	info := covGoTypeCheckedFile(t, fset, "decl.go", "example.com/m/a", source, nil)
	value := info.file.Decls[1]
	start := fset.Position(value.Pos()).Offset
	end := fset.Position(value.End()).Offset
	if got := topLevelDeclAt(fset, info.file, start); got != value {
		t.Fatalf("declaration at start = %T %v, want %T", got, got, value)
	}
	if got := topLevelDeclAt(fset, info.file, end); got != value {
		t.Fatalf("declaration at end = %T %v, want %T", got, got, value)
	}
	method := covGoFunctionDecl(t, info.file, "Method")
	if got := topLevelDeclAt(fset, info.file, fset.Position(method.Name.Pos()).Offset); got != nil {
		t.Fatalf("method returned as movable declaration: %T", got)
	}
	if got := topLevelDeclAt(fset, info.file, len(source)+10); got != nil {
		t.Fatalf("outside declaration = %T", got)
	}
	if got := topLevelDeclAt(token.NewFileSet(), &ast.File{}, 0); got != nil {
		t.Fatalf("file without token base = %T", got)
	}
}

func TestCovGoApplyByteEditsSortsCopyAndValidatesSpans(t *testing.T) {
	edits := []byteEdit{{start: 6, end: 11, text: "all"}, {start: 0, end: 5, text: "bye"}}
	got, err := applyByteEdits("hello world", edits)
	if err != nil || got != "bye all" {
		t.Fatalf("applyByteEdits = %q, %v", got, err)
	}
	if edits[0].start != 6 {
		t.Fatal("applyByteEdits mutated the caller's edit order")
	}
	for _, test := range []struct {
		name  string
		edits []byteEdit
	}{
		{"negative start", []byteEdit{{start: -1, end: 1}}},
		{"reversed span", []byteEdit{{start: 2, end: 1}}},
		{"overlap", []byteEdit{{start: 0, end: 2, text: "X"}, {start: 1, end: 3, text: "Y"}}},
		{"past end", []byteEdit{{start: 2, end: 4}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := applyByteEdits("abc", test.edits); err == nil {
				t.Fatal("invalid edit accepted")
			}
		})
	}
}

func TestCovGoByteOffsetAtCountsUTF16SurrogatePairs(t *testing.T) {
	const text = "a😀b\nç"
	for _, test := range []struct {
		line, column int
		want         int
	}{
		{1, 1, 0},
		{1, 2, 1},
		{1, 3, 5},
		{1, 5, 6},
		{2, 1, 7},
		{2, 2, 9},
	} {
		got, err := byteOffsetAt(text, test.line, test.column)
		if err != nil || got != test.want {
			t.Errorf("byteOffsetAt(%d, %d) = %d, %v; want %d", test.line, test.column, got, err, test.want)
		}
	}
}

func TestCovGoLocalImportNamePreservesOnlyAliases(t *testing.T) {
	imported := types.NewPackage("example.com/m/strings", "strings")
	local := types.NewPackage("example.com/m/a", "a")
	same := types.NewPkgName(token.NoPos, local, "strings", imported)
	alias := types.NewPkgName(token.NoPos, local, "str", imported)
	if got := localImportName(same); got != "" {
		t.Fatalf("default import name = %q", got)
	}
	if got := localImportName(alias); got != "str" {
		t.Fatalf("alias = %q", got)
	}
}

func TestCovGoMoveTextFilesystemHelpers(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if hasNestedModule(root, root) {
		t.Fatal("the module root is not a nested module")
	}
	nested := filepath.Join(root, "inner", "deep")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "inner", "go.mod"), []byte("module example.com/nested\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasNestedModule(root, nested) {
		t.Fatal("nested module not detected from a descendant")
	}

	plain := t.TempDir()
	if err := os.Mkdir(filepath.Join(plain, "directory.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plain, "upper.GO"), []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if HasGoFiles(plain) {
		t.Fatal("directories and case-varied extensions are not Go source files")
	}
	if err := os.WriteFile(filepath.Join(plain, "real.go"), []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !HasGoFiles(plain) {
		t.Fatal("real Go source not detected")
	}
}

func TestCovGoFixImportsPreservesBlankDotAndUsedAliases(t *testing.T) {
	const source = `package p

import (
	. "example.com/dot"
	_ "example.com/blank"
	"strings"
)

var _ = alias.Value
var _ = same.Value
`
	got, err := fixImports(source, map[string]string{
		"example.com/extra": "alias",
		"example.com/same":  "same",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{". \"example.com/dot\"", "_ \"example.com/blank\"", "alias \"example.com/extra\"", "\"example.com/same\""} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\"strings\"") || strings.Contains(got, "same \"example.com/same\"") {
		t.Fatalf("unused or redundant import kept:\n%s", got)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "", got, 0); err != nil {
		t.Fatalf("formatted imports do not parse: %v\n%s", err, got)
	}
}

func TestCovGoMoveBuilderRejectsUnexportedFieldUse(t *testing.T) {
	const source = "package a\n\ntype Holder struct{ secret int }\n\nfunc Move() int { return Holder{}.secret }\n"
	fset := token.NewFileSet()
	path := filepath.Join(t.TempDir(), "a", "a.go")
	info := covGoTypeCheckedFile(t, fset, path, "example.com/m/a", source, nil)
	function := covGoFunctionDecl(t, info.file, "Move")
	primary := info.pkg.TypesInfo.Defs[function.Name]
	module := &moveContext{fset: fset, files: map[string]*fileInfo{path: info}}
	builder := newMoveBuilder(module, info.pkg.Types, primary, map[types.Object]bool{primary: true}, "example.com/m/b", "b")
	err := builder.analyseMovedCode([]movedDecl{{info: info, path: path, decl: function}})
	if err == nil || !strings.Contains(err.Error(), "Move uses secret") || !strings.Contains(err.Error(), "not exported") {
		t.Fatalf("error = %v, want unexported field diagnostic", err)
	}
}

func TestCovGoMoveBuilderQualifiesExportedSourceDependency(t *testing.T) {
	const source = "package a\n\nconst Limit = 3\n\n// Helper uses Limit.\nfunc Helper() int { return Limit }\n"
	root := t.TempDir()
	fset := token.NewFileSet()
	path := filepath.Join(root, "a", "a.go")
	info := covGoTypeCheckedFile(t, fset, path, "example.com/m/a", source, nil)
	function := covGoFunctionDecl(t, info.file, "Helper")
	primary := info.pkg.TypesInfo.Defs[function.Name]
	module := &moveContext{fset: fset, files: map[string]*fileInfo{path: info}, moduleDir: root, modulePath: "example.com/m"}
	builder := newMoveBuilder(module, info.pkg.Types, primary, map[types.Object]bool{primary: true}, "example.com/m/b", "b")
	moved := []movedDecl{{info: info, path: path, decl: function}}
	if err := builder.analyseMovedCode(moved); err != nil {
		t.Fatal(err)
	}
	if !builder.targetImportsSource {
		t.Fatal("exported source dependency did not mark the reverse import")
	}
	files, err := builder.render(moved, filepath.Join(root, "b"))
	if err != nil {
		t.Fatal(err)
	}
	var destination, remaining string
	for _, file := range files {
		switch file.path {
		case filepath.Join(root, "b", "helper.go"):
			destination = file.content
		case path:
			remaining = file.content
		}
	}
	if !strings.Contains(destination, "\"example.com/m/a\"") || !strings.Contains(destination, "a.Limit") {
		t.Fatalf("destination dependency not rewritten:\n%s", destination)
	}
	if strings.Contains(remaining, "func Helper") || !strings.Contains(remaining, "const Limit = 3") {
		t.Fatalf("source remainder is wrong:\n%s", remaining)
	}
}

func covGoTargetMoveFixture(t *testing.T) (*moveBuilder, []movedDecl, string, string) {
	t.Helper()
	root := t.TempDir()
	fset := token.NewFileSet()
	sourcePath := filepath.Join(root, "a", "a.go")
	targetPath := filepath.Join(root, "b", "existing.go")
	sourceInfo := covGoTypeCheckedFile(t, fset, sourcePath, "example.com/m/a", "package a\n\nfunc Helper() int { return 1 }\n", nil)
	targetInfo := covGoTypeCheckedFile(t, fset, targetPath, "example.com/m/b", "package b\n\nimport \"example.com/m/a\"\n\nvar Value = a.Helper()\n", covGoImporter{"example.com/m/a": sourceInfo.pkg.Types})
	module := &moveContext{
		fset:       fset,
		files:      map[string]*fileInfo{sourcePath: sourceInfo, targetPath: targetInfo},
		moduleDir:  root,
		modulePath: "example.com/m",
	}
	function := covGoFunctionDecl(t, sourceInfo.file, "Helper")
	primary := sourceInfo.pkg.TypesInfo.Defs[function.Name]
	builder := newMoveBuilder(module, sourceInfo.pkg.Types, primary, map[types.Object]bool{primary: true}, "example.com/m/b", "b")
	moved := []movedDecl{{info: sourceInfo, path: sourcePath, decl: function}}
	return builder, moved, filepath.Join(root, "b"), targetPath
}

func TestCovGoMoveBuilderRewritesReferenceInsideTarget(t *testing.T) {
	builder, moved, targetDirectory, targetPath := covGoTargetMoveFixture(t)
	if err := builder.rewriteReferences(moved); err != nil {
		t.Fatal(err)
	}
	edits := builder.edits[targetPath]
	if len(edits) != 1 || edits[0].text != "" {
		t.Fatalf("target edits = %+v, want qualifier removal", edits)
	}
	if len(builder.addImports[targetPath]) != 0 {
		t.Fatal("target must not import its own package")
	}
	files, err := builder.render(moved, targetDirectory)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.path != targetPath {
			continue
		}
		if strings.Contains(file.content, "example.com/m/a") || !strings.Contains(file.content, "var Value = Helper()") {
			t.Fatalf("target reference not rewritten and pruned:\n%s", file.content)
		}
		return
	}
	t.Fatal("target file missing from render result")
}

func TestCovGoMoveBuilderRejectsDestinationAlsoModified(t *testing.T) {
	builder, moved, targetDirectory, targetPath := covGoTargetMoveFixture(t)
	if err := builder.rewriteReferences(moved); err != nil {
		t.Fatal(err)
	}
	_, err := builder.renderTo(moved, targetDirectory, filepath.Base(targetPath))
	if err == nil || !strings.Contains(err.Error(), "destination file is also a file to be modified") {
		t.Fatalf("error = %v, want destination conflict", err)
	}
}

func TestCovGoMoveBuilderCheckCyclesHandlesDuplicatesAndTestVariants(t *testing.T) {
	sourcePackage := types.NewPackage("example.com/m/a", "a")
	primary := types.NewVar(token.NoPos, sourcePackage, "Helper", types.Typ[types.Int])
	t.Run("direct cycle", func(t *testing.T) {
		module := &moveContext{importers: map[string][]string{"example.com/m/c": {"example.com/m/b"}}}
		builder := newMoveBuilder(module, sourcePackage, primary, map[types.Object]bool{primary: true}, "example.com/m/b", "b")
		builder.referencingPkgs = []string{"example.com/m/c"}
		if err := builder.checkCycles(); err == nil || !strings.Contains(err.Error(), "import cycle") {
			t.Fatalf("error = %v, want import cycle", err)
		}
	})
	t.Run("duplicate edges and target test variant", func(t *testing.T) {
		module := &moveContext{importers: map[string][]string{
			"example.com/m/d": {"example.com/m/b", "example.com/m/b"},
			"example.com/m/e": {"example.com/m/d"},
			"example.com/m/a": {"example.com/m/e"},
		}}
		builder := newMoveBuilder(module, sourcePackage, primary, map[types.Object]bool{primary: true}, "example.com/m/b", "b")
		builder.movedImports["example.com/m/x"] = ""
		builder.referencingPkgs = []string{"example.com/m/c", "example.com/m/c_test", "example.com/m/b"}
		if err := builder.checkCycles(); err != nil {
			t.Fatalf("acyclic graph rejected: %v", err)
		}
	})
}

func TestCovGoMoveBuilderIsMovedMatchesTestVariantIdentity(t *testing.T) {
	position := token.Pos(42)
	original := types.NewVar(position, types.NewPackage("example.com/m/a", "a"), "Helper", types.Typ[types.Int])
	variant := types.NewVar(position, types.NewPackage("example.com/m/a_test", "a_test"), "Helper", types.Typ[types.Int])
	different := types.NewVar(position+1, types.NewPackage("example.com/m/a", "a"), "Helper", types.Typ[types.Int])
	builder := &moveBuilder{moved: map[types.Object]bool{original: true}}
	if builder.isMoved(nil) {
		t.Fatal("nil object marked as moved")
	}
	if !builder.isMoved(variant) {
		t.Fatal("test variant with the same name and position not matched")
	}
	if builder.isMoved(different) {
		t.Fatal("different declaration matched as moved")
	}
}

func TestCovGoMoveBuilderOwnsFieldsAndMethodsOfMovedType(t *testing.T) {
	pkg := types.NewPackage("example.com/m/a", "a")
	field := types.NewField(token.NoPos, pkg, "hidden", types.Typ[types.Int], false)
	typeName := types.NewTypeName(token.NoPos, pkg, "Point", nil)
	named := types.NewNamed(typeName, types.NewStruct([]*types.Var{field}, nil), nil)
	receiver := types.NewVar(token.NoPos, pkg, "p", types.NewPointer(named))
	signature := types.NewSignatureType(receiver, nil, nil, types.NewTuple(), types.NewTuple(), false)
	method := types.NewFunc(token.NoPos, pkg, "Method", signature)
	named.AddMethod(method)
	other := types.NewField(token.NoPos, pkg, "other", types.Typ[types.Int], false)
	builder := &moveBuilder{moved: map[types.Object]bool{typeName: true}}
	if !builder.ownedByMovedType(method) {
		t.Fatal("method of the moved type is not owned by it")
	}
	if !builder.ownedByMovedType(field) {
		t.Fatal("field of the moved type is not owned by it")
	}
	if builder.ownedByMovedType(other) {
		t.Fatal("unrelated field is owned by the moved type")
	}
}
