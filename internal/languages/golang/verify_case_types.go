package golang

import (
	"errors"
	"fmt"
	"go/ast"
	"maps"
)

// errStartsProgram refuses the types of os/exec: a function that receives a command can run it, and the command
// would be the one the AI wrote.
var errStartsProgram = errors.New("can start a program")

var programPackages = map[string]bool{"os/exec": true, "golang.org/x/sys/execabs": true}

func startsProgram(expr ast.Expr) error {
	return fmt.Errorf("%s %w and is not allowed in a value", clipText(nodeText(expr)), errStartsProgram)
}

// typeParts lists what a value of type expr is made of: the names of the package it reaches through pointers,
// elements and embedded fields, and "" for a type of os/exec. Other fields are left out: setting one takes a
// value of its own, which is checked.
func typeParts(expr ast.Expr, imports map[string]string) []string {
	switch expr := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return []string{expr.Name}
	case *ast.SelectorExpr:
		if qualifier, ok := expr.X.(*ast.Ident); ok && programPackages[imports[qualifier.Name]] {
			return []string{""}
		}
	case *ast.StarExpr:
		return typeParts(expr.X, imports)
	case *ast.ArrayType:
		return typeParts(expr.Elt, imports)
	case *ast.MapType:
		return append(typeParts(expr.Key, imports), typeParts(expr.Value, imports)...)
	case *ast.StructType:
		var parts []string
		for _, field := range expr.Fields.List {
			if len(field.Names) == 0 {
				parts = append(parts, typeParts(field.Type, imports)...)
			}
		}
		return parts
	}
	return nil
}

// reachesProgram tells whether a type of the package is, holds or embeds a type of os/exec.
func (s *packageScope) reachesProgram(name string, seen map[string]bool) bool {
	if name == "" {
		return true
	}
	if seen[name] {
		return false
	}
	seen[name] = true
	for _, part := range s.parts[name] {
		if s.reachesProgram(part, seen) {
			return true
		}
	}
	return false
}

// checkTypeName accepts a builtin type or a type of the package.
func (s *packageScope) checkTypeName(name *ast.Ident) error {
	if !s.isType(name.Name) {
		return refused(name)
	}
	if s.reachesProgram(name.Name, map[string]bool{}) {
		return startsProgram(name)
	}
	return nil
}

// withType gives an evaluated value the type of its parameter or result: alone, 1 << uint(3) would be an int.
// A type that the test cannot write leaves the value with its own.
func (s *packageScope) withType(value verifyValue, expr ast.Expr) verifyValue {
	if variadic, ok := expr.(*ast.Ellipsis); ok {
		expr = &ast.ArrayType{Elt: variadic.Elt}
	}
	imports := map[string]string{}
	if value.evaluated && s.isWritable(expr, imports) {
		value.typeText = nodeText(expr)
		value.imports = maps.Clone(value.imports)
		maps.Copy(value.imports, imports)
	}
	return value
}

// isWritable tells whether a type of the signature means the same in the generated file, and collects the
// imports it needs.
func (s *packageScope) isWritable(expr ast.Expr, imports map[string]string) bool {
	switch expr := expr.(type) {
	case *ast.Ident:
		return s.types[expr.Name] != nil || isBuiltinType(expr.Name) && !s.declares(expr.Name)
	case *ast.SelectorExpr:
		qualifier, ok := expr.X.(*ast.Ident)
		if !ok || s.imports[qualifier.Name] == "" {
			return false
		}
		imports[qualifier.Name] = s.imports[qualifier.Name]
		return true
	case *ast.ParenExpr:
		return s.isWritable(expr.X, imports)
	case *ast.StarExpr:
		return s.isWritable(expr.X, imports)
	case *ast.ArrayType:
		_, literal := expr.Len.(*ast.BasicLit)
		return (expr.Len == nil || literal) && s.isWritable(expr.Elt, imports)
	case *ast.MapType:
		return s.isWritable(expr.Key, imports) && s.isWritable(expr.Value, imports)
	case *ast.InterfaceType:
		return len(expr.Methods.List) == 0
	}
	return false
}
