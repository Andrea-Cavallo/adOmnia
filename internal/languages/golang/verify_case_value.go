package golang

import (
	"cmp"
	"fmt"
	"go/ast"
	"slices"
)

// verifyValue is an accepted expression with what the generated test needs to use it.
type verifyValue struct {
	text string // "" when the value is unknown
	// simulated is the text as given, also for an expected value that was not accepted.
	simulated string
	imports   map[string]string
	// typeText is the type of the parameter or result, "" when the test cannot write it.
	typeText string
	guards   []verifyGuard
	// evaluated is false for constants and nil, which have no type of their own and cannot panic.
	evaluated bool
}

// declare writes the value as a variable, or nothing for a constant.
func (v verifyValue) declare(name string) string {
	switch {
	case !v.evaluated:
		return ""
	case v.typeText == "":
		return fmt.Sprintf("%s := %s\n", name, v.text)
	}
	return fmt.Sprintf("var %s %s = %s\n", name, v.typeText, v.text)
}

// verifyGuard makes the compiler prove what the syntax cannot tell: that name is a constant, a type or an
// error, never a function that the code under test could call.
type verifyGuard struct {
	name, code string
	isError    bool
}

func (v *verifyValue) guard(name, pattern string, isError bool) {
	guard := verifyGuard{name: name, code: fmt.Sprintf(pattern, name), isError: isError}
	if !slices.Contains(v.guards, guard) {
		v.guards = append(v.guards, guard)
	}
}

func (v *verifyValue) guardConstant(name string) { v.guard(name, "const _ = %s", false) }

func (v *verifyValue) guardType(name string) { v.guard(name, "type _ = %s", false) }

// guardError accepts variables of type error exactly: an assignment to error would also accept a function type
// that has an Error method. The test checks the value behind the interface before the call.
func (v *verifyValue) guardError(name string) {
	v.guard(name, "var _ *error = &%s", true)
	v.evaluated = true
}

// checkType accepts type expressions made of real types, so that no call hides where a type is expected.
func (s *packageScope) checkType(expr ast.Expr) error {
	switch expr := expr.(type) {
	case *ast.Ident:
		return s.checkTypeName(expr)
	case *ast.SelectorExpr:
		if err := s.checkQualified(expr); err != nil {
			return err
		}
		if programPackages[s.importPath(expr.X.(*ast.Ident).Name)] {
			return startsProgram(expr)
		}
		s.current.guardType(nodeText(expr)) // new(pkg.Name) also compiles with a variable or a function
		return nil
	case *ast.ParenExpr:
		return s.checkType(expr.X)
	case *ast.StarExpr:
		return s.checkType(expr.X)
	case *ast.ArrayType:
		if !s.isArrayLength(expr.Len) {
			return refused(expr)
		}
		return s.checkType(expr.Elt)
	case *ast.MapType:
		return cmp.Or(s.checkType(expr.Key), s.checkType(expr.Value))
	case *ast.InterfaceType:
		if len(expr.Methods.List) == 0 {
			return nil
		}
	case *ast.StructType:
		for _, field := range expr.Fields.List {
			if err := s.checkType(field.Type); err != nil {
				return err
			}
		}
		return nil
	}
	return refused(expr)
}

func (s *packageScope) isArrayLength(length ast.Expr) bool {
	switch length := length.(type) {
	case nil, *ast.BasicLit, *ast.Ellipsis:
		return true
	case *ast.Ident:
		return s.checkName(length) == nil
	}
	return false
}
