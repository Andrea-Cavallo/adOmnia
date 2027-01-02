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
)

// packageScope is what a value can refer to: the package's own declarations and the imports of the target
// file. used collects the imports of the expression being checked.
type packageScope struct {
	types       map[string]*ast.TypeSpec
	values      map[string]bool
	functions   map[string]bool
	imports     map[string]string
	used        map[string]string
	hasTestMain bool
}

// verifyValue is an accepted expression with the imports it needs, by name.
type verifyValue struct {
	text    string
	imports map[string]string
}

// loadPackageScope reads the declarations of every file compiled together with target, unsaved text first.
func loadPackageScope(directory string, target *ast.File, overlay map[string]string) (*packageScope, error) {
	scope := &packageScope{
		types: map[string]*ast.TypeSpec{}, values: map[string]bool{}, functions: map[string]bool{},
		imports: handlerImportNames(target),
	}
	paths := map[string]bool{}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, fmt.Errorf("could not read the package: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			paths[filepath.Join(directory, entry.Name())] = true
		}
	}
	for path := range overlay {
		if filepath.Dir(path) == directory {
			paths[path] = true
		}
	}
	for path := range paths {
		if !strings.HasSuffix(path, ".go") {
			continue
		}
		source, err := readVerifySource(path, overlay)
		if err != nil {
			return nil, err
		}
		// A file with syntax errors still yields the declarations before them; the compiler reports the rest.
		file, _ := parser.ParseFile(token.NewFileSet(), path, source, parser.SkipObjectResolution)
		if file != nil {
			scope.add(file, strings.HasSuffix(path, "_test.go"), target.Name.Name)
		}
	}
	return scope, nil
}

func (s *packageScope) add(file *ast.File, isTest bool, packageName string) {
	samePackage := file.Name.Name == packageName
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if decl.Recv != nil {
				continue
			}
			// The external test package runs in the same binary: its TestMain counts too.
			s.hasTestMain = s.hasTestMain || isTest && decl.Name.Name == "TestMain"
			if samePackage {
				s.functions[decl.Name.Name] = true
			}
		case *ast.GenDecl:
			if samePackage {
				s.addSpecs(decl.Specs)
			}
		}
	}
}

func (s *packageScope) addSpecs(specs []ast.Spec) {
	for _, spec := range specs {
		switch spec := spec.(type) {
		case *ast.TypeSpec:
			s.types[spec.Name.Name] = spec
		case *ast.ValueSpec:
			for _, name := range spec.Names {
				s.values[name.Name] = true
			}
		}
	}
}

func (s *packageScope) declares(name string) bool {
	return s.types[name] != nil || s.values[name] || s.functions[name]
}

// isType tells whether name can only mean a type. A name that any file of the package also declares as a
// function or a value is refused: build tags decide which one the compiler sees.
func (s *packageScope) isType(name string) bool {
	if s.values[name] || s.functions[name] {
		return false
	}
	return s.types[name] != nil || isBuiltinType(name)
}

func isBuiltinType(name string) bool {
	object, ok := types.Universe.Lookup(name).(*types.TypeName)
	return ok && object.Name() != "comparable"
}

// unverifiableKind names a channel or function type, also behind a named type of the package.
func (s *packageScope) unverifiableKind(expr ast.Expr) string {
	for range 16 { // a chain of named types; longer ones are cyclic and do not compile
		switch typed := ast.Unparen(expr).(type) {
		case *ast.ChanType:
			return "channel"
		case *ast.FuncType:
			return "function"
		case *ast.Ident:
			spec := s.types[typed.Name]
			if spec == nil {
				return ""
			}
			expr = spec.Type
		default:
			return ""
		}
	}
	return ""
}
