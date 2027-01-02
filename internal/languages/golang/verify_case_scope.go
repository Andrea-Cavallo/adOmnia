package golang

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// packageScope is what a value can refer to: the package's own declarations and the imports of the target file.
type packageScope struct {
	types map[string]*ast.TypeSpec
	// retyped are the types declared more than once: build tags decide which one the compiler sees.
	retyped map[string]bool
	// parts are the types a declared type is made of: names of the package, or "" for one of os/exec.
	parts       map[string][]string
	constants   map[string]bool
	variables   map[string]bool // true when the variable may be an error
	functions   map[string]bool
	imports     map[string]string
	hasTestMain bool
	// current is the value being checked.
	current *verifyValue
}

// newPackageScope reads the declarations of every file compiled together with target.
func newPackageScope(target *ast.File, files map[string]string) *packageScope {
	scope := &packageScope{
		types: map[string]*ast.TypeSpec{}, retyped: map[string]bool{}, parts: map[string][]string{}, constants: map[string]bool{},
		variables: map[string]bool{}, functions: map[string]bool{}, imports: handlerImportNames(target),
	}
	for _, path := range sortedMapKeys(files) {
		// A file with syntax errors still yields the declarations before them; the compiler reports the rest.
		file, _ := parser.ParseFile(token.NewFileSet(), path, files[path], parser.SkipObjectResolution)
		if file != nil {
			scope.add(file, strings.HasSuffix(path, "_test.go"), target.Name.Name)
		}
	}
	return scope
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
				s.addSpecs(decl.Tok, decl.Specs, handlerImportNames(file))
			}
		}
	}
}

func (s *packageScope) addSpecs(kind token.Token, specs []ast.Spec, imports map[string]string) {
	for _, spec := range specs {
		switch spec := spec.(type) {
		case *ast.TypeSpec:
			s.retyped[spec.Name.Name] = s.types[spec.Name.Name] != nil
			s.types[spec.Name.Name] = spec
			s.parts[spec.Name.Name] = append(s.parts[spec.Name.Name], typeParts(spec.Type, imports)...)
		case *ast.ValueSpec:
			for _, name := range spec.Names {
				if kind == token.CONST {
					s.constants[name.Name] = true
				} else {
					s.variables[name.Name] = s.variables[name.Name] || mayBeError(spec)
				}
			}
		}
	}
}

// mayBeError tells whether a variable is worth the compiler's check: declared as error, or the result of a call
// such as errors.New. Any other variable is refused at once.
func mayBeError(spec *ast.ValueSpec) bool {
	if spec.Type != nil {
		name, ok := spec.Type.(*ast.Ident)
		return ok && name.Name == "error"
	}
	return slices.ContainsFunc(spec.Values, func(value ast.Expr) bool {
		_, call := value.(*ast.CallExpr)
		return call
	})
}

func (s *packageScope) declares(name string) bool {
	_, variable := s.variables[name]
	return s.types[name] != nil || s.constants[name] || variable || s.functions[name]
}

// isType tells whether name can only mean a type. A name that any file of the package also declares as a
// function or a value is refused: build tags decide which one the compiler sees.
func (s *packageScope) isType(name string) bool {
	if _, variable := s.variables[name]; variable || s.constants[name] || s.functions[name] {
		return false
	}
	return s.types[name] != nil || isBuiltinType(name)
}

func isBuiltinType(name string) bool {
	object, ok := types.Universe.Lookup(name).(*types.TypeName)
	return ok && object.Name() != "comparable"
}

// underlying follows the named types of the package. It returns nil when the meaning of a name is not certain:
// an imported type, or one declared twice.
func (s *packageScope) underlying(expr ast.Expr) ast.Expr {
	for range 16 { // a chain of named types; longer ones are cyclic and do not compile
		name, ok := ast.Unparen(expr).(*ast.Ident)
		if !ok {
			break
		}
		spec := s.types[name.Name]
		if spec == nil || s.retyped[name.Name] {
			return nil
		}
		expr = spec.Type
	}
	if _, imported := ast.Unparen(expr).(*ast.SelectorExpr); imported {
		return nil
	}
	return ast.Unparen(expr)
}

// unverifiableKind names a channel or function type, also behind a named type of the package.
func (s *packageScope) unverifiableKind(expr ast.Expr) string {
	switch s.underlying(expr).(type) {
	case *ast.ChanType:
		return "channel"
	case *ast.FuncType:
		return "function"
	}
	return ""
}

// isSlice tells whether a checked value can only be a slice. An imported named type is left to the compiler.
func (s *packageScope) isSlice(text string) bool {
	expr, err := parser.ParseExpr(text)
	if err != nil {
		return false
	}
	var valueType ast.Expr
	switch expr := expr.(type) {
	case *ast.Ident:
		return expr.Name == "nil"
	case *ast.CompositeLit:
		if _, imported := ast.Unparen(expr.Type).(*ast.SelectorExpr); imported {
			return true
		}
		valueType = expr.Type
	case *ast.CallExpr:
		valueType = expr.Fun
	}
	slice, ok := s.underlying(valueType).(*ast.ArrayType)
	return ok && slice.Len == nil
}
