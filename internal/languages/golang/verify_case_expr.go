package golang

import (
	"cmp"
	"errors"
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

// verifyVariables are the only imported variables accepted besides errors.
var verifyVariables = map[string]bool{"time.UTC": true, "time.Local": true}

// verifyErrors are well known errors whose name does not start with Err.
var verifyErrors = map[string]bool{"io.EOF": true, "context.Canceled": true, "context.DeadlineExceeded": true}

// checkExpression accepts only values that cannot run code of their own, nor hand a function to the code under
// test. Names whose kind is not certain are accepted with a guard.
func (s *packageScope) checkExpression(text string) (verifyValue, error) {
	if len(text) > maxVerifyExpressionBytes {
		return verifyValue{}, fmt.Errorf("the value exceeds %d bytes", maxVerifyExpressionBytes)
	}
	expr, err := parser.ParseExpr(text)
	if err != nil {
		return verifyValue{}, fmt.Errorf("%q is not a Go expression", clipText(text))
	}
	expr = ast.Unparen(expr)
	s.current = &verifyValue{text: nodeText(expr), simulated: strings.TrimSpace(text), imports: map[string]string{}}
	if err := s.checkValue(expr); err != nil {
		return verifyValue{}, err
	}
	return *s.current, nil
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
		return s.checkQualifiedValue(expr)
	case *ast.UnaryExpr:
		return s.checkUnary(expr)
	case *ast.BinaryExpr:
		return s.checkBinary(expr)
	case *ast.CompositeLit:
		return s.checkComposite(expr, nil)
	case *ast.CallExpr:
		return s.checkCall(expr)
	}
	return refused(expr)
}

func (s *packageScope) checkName(name *ast.Ident) error {
	if strings.HasPrefix(name.Name, verifyPrefix) {
		return refused(name)
	}
	mayBeError, variable := s.variables[name.Name]
	switch {
	case s.functions[name.Name] || s.types[name.Name] != nil:
		return refused(name)
	case s.constants[name.Name]:
		s.current.guardConstant(name.Name)
		return nil
	case variable && mayBeError && !s.declares("error"):
		s.current.guardError(name.Name)
		return nil
	case variable:
		return fmt.Errorf("%s is a variable: write its value", name.Name)
	}
	switch name.Name {
	case "nil", "true", "false":
		return nil
	}
	return fmt.Errorf("%s is not a constant or an error of the package", name.Name)
}

// checkQualified accepts only the form pkg.Name, never a field or a method of a value.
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
	s.current.imports[qualifier.Name] = path
	return nil
}

func (s *packageScope) checkQualifiedValue(selector *ast.SelectorExpr) error {
	if err := s.checkQualified(selector); err != nil {
		return err
	}
	name := nodeText(selector)
	switch known := s.qualifiedName(selector); {
	case verifyVariables[known]:
		s.current.evaluated = true
	case verifyErrors[known] || strings.HasPrefix(selector.Sel.Name, "Err"):
		if s.declares("error") {
			return refused(selector)
		}
		s.current.guardError(name)
	default:
		s.current.guardConstant(name)
	}
	return nil
}

// qualifiedName is the import path and the name of a selector accepted by checkQualified.
func (s *packageScope) qualifiedName(selector *ast.SelectorExpr) string {
	return s.importPath(selector.X.(*ast.Ident).Name) + "." + selector.Sel.Name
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
			return s.checkComposite(literal, nil)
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

// checkComposite checks a literal. elided is the type an outer literal gives to an element without its own.
func (s *packageScope) checkComposite(literal *ast.CompositeLit, elided ast.Expr) error {
	s.current.evaluated = true
	literalType := elided
	if literal.Type != nil {
		if err := s.checkType(literal.Type); err != nil {
			return err
		}
		literalType = literal.Type
	}
	var keyType, elementType ast.Expr
	underlying := s.underlying(literalType)
	switch typed := underlying.(type) {
	case *ast.MapType:
		keyType, elementType = typed.Key, typed.Value
	case *ast.ArrayType:
		elementType = typed.Elt
	}
	_, isStruct := underlying.(*ast.StructType)
	for _, element := range literal.Elts {
		if pair, ok := element.(*ast.KeyValueExpr); ok {
			name, plain := pair.Key.(*ast.Ident)
			if !plain || !s.isFieldName(name, isStruct) {
				if err := s.checkElement(pair.Key, keyType); err != nil {
					return err
				}
			}
			element = pair.Value
		}
		if err := s.checkElement(element, elementType); err != nil {
			return err
		}
	}
	return nil
}

// isFieldName tells a field from a map key: a name the package does not declare cannot be a value.
func (s *packageScope) isFieldName(name *ast.Ident, isStruct bool) bool {
	return !strings.HasPrefix(name.Name, verifyPrefix) && (isStruct || !s.declares(name.Name))
}

func (s *packageScope) checkElement(element, elided ast.Expr) error {
	literal, ok := element.(*ast.CompositeLit)
	if !ok {
		return s.checkValue(element)
	}
	if pointer, ok := elided.(*ast.StarExpr); ok {
		elided = pointer.X
	}
	return s.checkComposite(literal, elided)
}

// checkCall accepts the calls in verifyCalls, new, and conversions.
func (s *packageScope) checkCall(call *ast.CallExpr) error {
	s.current.evaluated = true
	if call.Ellipsis.IsValid() {
		return refused(call)
	}
	allowed := false
	switch callee := ast.Unparen(call.Fun).(type) {
	case *ast.SelectorExpr:
		if err := s.checkQualified(callee); err != nil {
			return refused(call)
		}
		allowed = verifyCalls[s.qualifiedName(callee)]
	case *ast.Ident:
		if callee.Name == "new" && !s.declares("new") {
			return s.checkNew(call)
		}
		if err := s.checkTypeName(callee); errors.Is(err, errStartsProgram) {
			return err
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
	if err := s.checkType(call.Args[0]); err == nil || errors.Is(err, errStartsProgram) {
		return err
	}
	return s.checkValue(call.Args[0])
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
