package golang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"
	"testing"
)

func covGoObjectNames(objects []types.Object) string {
	names := make([]string, len(objects))
	for index, object := range objects {
		names[index] = object.Name()
	}
	return strings.Join(names, ",")
}

func TestCovGoObjectsDeclaredByCollectsEveryDeclarationName(t *testing.T) {
	const source = `package a

const (
	First = 1
	Second = 2
)

var Left, Right = 1, 2

type (
	One struct{}
	Two struct{}
)

func Function() {}
func (One) Method() {}
`
	fset := token.NewFileSet()
	info := covGoTypeCheckedFile(t, fset, "decls.go", "example.com/m/a", source, nil)
	want := []string{"First,Second", "Left,Right", "One,Two", "Function", "Method"}
	if len(info.file.Decls) != len(want) {
		t.Fatalf("declarations = %d", len(info.file.Decls))
	}
	for index, declaration := range info.file.Decls {
		objects := objectsDeclaredBy(info.pkg.TypesInfo, declaration)
		if got := covGoObjectNames(objects); got != want[index] {
			t.Errorf("declaration %d objects = %q, want %q", index, got, want[index])
		}
	}
	importFile, err := parser.ParseFile(token.NewFileSet(), "import.go", "package a\nimport \"fmt\"\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	if objects := objectsDeclaredBy(&types.Info{}, importFile.Decls[0]); len(objects) != 0 {
		t.Fatalf("import objects = %v", objects)
	}
	if objects := objectsDeclaredBy(&types.Info{}, &ast.BadDecl{}); len(objects) != 0 {
		t.Fatalf("bad declaration objects = %v", objects)
	}
}

func TestCovGoWriteTargetControlAcceptsOnlyRealFileTargets(t *testing.T) {
	root := t.TempDir()
	regular := covGoWriteLayoutFile(t, root, "regular.go", "package p\n")
	if err := writeTargetControl(regular); err != nil {
		t.Fatalf("regular file rejected: %v", err)
	}
	missing := filepath.Join(root, "missing", "child", "new.go")
	if err := writeTargetControl(missing); err != nil {
		t.Fatalf("new file below a real directory rejected: %v", err)
	}
	if err := writeTargetControl(root); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("directory error = %v", err)
	}
	if err := writeTargetControl(filepath.Join(regular, "child.go")); err == nil {
		t.Fatal("file used as a parent directory was accepted")
	}
}
