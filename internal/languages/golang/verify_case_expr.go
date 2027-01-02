package golang

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"strings"
)

const (
	maxVerifyExpressionBytes = 4096
	// verifyPrefix starts every name of the generated test: an expression may not refer to them.
	verifyPrefix = "adomniaVerify"
)

// verifyStandardImports are the packages a value may use even when the file does not import them.
var verifyStandardImports = map[string]string{"errors": "errors", "context": "context", "time": "time"}

// verifyCalls are the only functions a value may call, by import path and name.
var verifyCalls = map[string]bool{"errors.New": true, "context.Background": true, "context.TODO": true, "time.Date": true}

// checkExpression accepts only values that cannot run code of their own and returns their canonical text.
func (s *packageScope) checkExpression(text string) (verifyValue, error) {
	if len(text) > maxVerifyExpressionBytes {
		return verifyValue{}, fmt.Errorf("the value exceeds %d bytes", maxVerifyExpressionBytes)
	}
	expr, err := parser.ParseExpr(text)
	if err != nil {
		return verifyValue{}, fmt.Errorf("%q is not a Go expression", clipText(text))
	}
	s.used = map[string]string{}
	if err := s.checkValue(expr); err != nil {
		return verifyValue{}, err
	}
	return verifyValue{text: nodeText(expr), imports: s.used}, nil
}

func (s *packageScope) checkValue(expr ast.Expr) error {
	switch expr := expr.(type) {
	case *ast.BasicLit:
		return nil
	case *ast.ParenExpr:
		return s.checkValue(expr.X)
	case *ast.Ident:
		return s.checkName(expr)
	case *ast.SelectorExpr:
		return s.checkQualified(expr)
	case *ast.UnaryExpr:
		return s.checkUnary(expr)
	case *ast.BinaryExpr:
		return s.checkBinary(expr)
	case *ast.CompositeLit:
		return s.checkComposite(expr)
	case *ast.CallExpr:
		return s.checkCall(expr)
	}
	return refused(expr)
}

func (s *packageScope) checkName(name *ast.Ident) error {
	if strings.HasPrefix(name.Name, verifyPrefix) {
		return refused(name)
	}
	if s.declares(name.Name) {
		if s.values[name.Name] && !s.functions[name.Name] {
			return nil
		}
		return refused(name)
	}
	switch name.Name {
	case "nil", "true", "false":
		return nil
	}
	return fmt.Errorf("%s is not a constant or variable of the package", name.Name)
}

// checkQualified accepts pkg.Name, never a field or a method of a value.
func (s *packageScope) checkQualified(selector *ast.SelectorExpr) error {
	qualifier, ok := selector.X.(*ast.Ident)
	if !ok || !selector.Sel.IsExported() {
		return refused(selector)
	}
	if s.declares(qualifier.Name) {
		return refused(selector)
	}
	path := s.importPath(qualifier.Name)
	if path == "" {
		return fmt.Errorf("%s: %s is not a package imported by this file", clipText(nodeText(selector)), qualifier.Name)
	}
	s.used[qualifier.Name] = path
	return nil
}

func (s *packageScope) importPath(name string) string {
	if path := s.imports[name]; path != "" {
		return path
	}
	return verifyStandardImports[name]
}

func (s *packageScope) checkUnary(expr *ast.UnaryExpr) error {
	switch expr.Op {
	case token.ADD, token.SUB, token.NOT, token.XOR:
		return s.checkValue(expr.X)
	case token.AND:
		if literal, ok := ast.Unparen(expr.X).(*ast.CompositeLit); ok {
			return s.checkComposite(literal)
		}
	}
	return refused(expr)
}

func (s *packageScope) checkBinary(expr *ast.BinaryExpr) error {
	switch expr.Op {
	case token.ADD, token.SUB, token.MUL, token.QUO, token.REM, token.AND, token.OR, token.XOR, token.SHL, token.SHR, token.AND_NOT:
		return cmp.Or(s.checkValue(expr.X), s.checkValue(expr.Y))
	}
	return refused(expr)
}

func (s *packageScope) checkComposite(literal *ast.CompositeLit) error {
	// An element of an outer literal may leave its type out; parser.ParseExpr refuses that at the top.
	if literal.Type != nil {
		if err := s.checkType(literal.Type); err != nil {
			return err
		}
	}
	for _, element := range literal.Elts {
		if pair, ok := element.(*ast.KeyValueExpr); ok {
			if err := s.checkKey(pair.Key); err != nil {
				return err
			}
			element = pair.Value
		}
		if err := s.checkValue(element); err != nil {
			return err
		}
	}
	return nil
}

// checkKey lets any plain name through: it is a struct field, and a name alone runs nothing.
func (s *packageScope) checkKey(key ast.Expr) error {
	if name, ok := key.(*ast.Ident); ok && !strings.HasPrefix(name.Name, verifyPrefix) {
		return nil
	}
	return s.checkValue(key)
}

// checkCall accepts the calls in verifyCalls, new, and conversions.
func (s *packageScope) checkCall(call *ast.CallExpr) error {
	if call.Ellipsis.IsValid() {
		return refused(call)
	}
	allowed := false
	switch callee := ast.Unparen(call.Fun).(type) {
	case *ast.SelectorExpr:
		if err := s.checkQualified(callee); err != nil {
			return refused(call)
		}
		allowed = verifyCalls[s.importPath(callee.X.(*ast.Ident).Name)+"."+callee.Sel.Name]
	case *ast.Ident:
		if callee.Name == "new" && !s.declares("new") {
			return s.checkNew(call)
		}
		allowed = s.isType(callee.Name) && len(call.Args) == 1
	case *ast.ArrayType:
		element, ok := callee.Elt.(*ast.Ident)
		allowed = callee.Len == nil && ok && isBuiltinType(element.Name) && s.isType(element.Name) && len(call.Args) == 1
	}
	if !allowed {
		return refused(call)
	}
	for _, argument := range call.Args {
		if err := s.checkValue(argument); err != nil {
			return err
		}
	}
	return nil
}

// checkNew accepts new(T) and, since Go 1.26, new(value).
func (s *packageScope) checkNew(call *ast.CallExpr) error {
	if len(call.Args) != 1 {
		return refused(call)
	}
	if s.checkType(call.Args[0]) == nil {
		return nil
	}
	return s.checkValue(call.Args[0])
}

// checkType accepts type expressions made of real types, so that no call hides where a type is expected.
func (s *packageScope) checkType(expr ast.Expr) error {
	switch expr := expr.(type) {
	case *ast.Ident:
		if s.isType(expr.Name) {
			return nil
		}
	case *ast.SelectorExpr:
		return s.checkQualified(expr)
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

func refused(expr ast.Expr) error {
	return fmt.Errorf("%s is not allowed in a value", clipText(nodeText(expr)))
}

func nodeText(node ast.Node) string {
	var text strings.Builder
	if err := format.Node(&text, token.NewFileSet(), node); err != nil {
		return "this expression"
	}
	return text.String()
}

func clipText(text string) string {
	if runes := []rune(text); len(runes) > 80 {
		return string(runes[:80]) + "…"
	}
	return text
}
