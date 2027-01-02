package golang

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"strings"
)

// Verification runs one function of the project with given values and compares what it returns with
// what a simulation predicted. The values come from an AI answer: verify_case_expr.go decides what may
// reach the generated test, verify_case_source.go writes it and verify_case_run.go runs it.

// VerifyRequest names the function, the values to call it with and the simulated results.
type VerifyRequest struct {
	RelativePath string `json:"relativePath"`
	// Line is any line of the declaration.
	Line int `json:"line"`
	// Buffers are the unsaved Go files, project-relative path to text.
	Buffers map[string]string `json:"buffers"`
	// Receiver is a Go expression, "" for a plain function.
	Receiver string `json:"receiver"`
	// Arguments holds one Go expression per parameter; a variadic parameter takes one slice.
	Arguments []string `json:"arguments"`
	// Expected holds the simulated results as Go expressions: empty means unknown.
	// An entry that is blank, or that is not a plain value, is unknown too.
	Expected      []string `json:"expected"`
	ExpectedPanic bool     `json:"expectedPanic"`
}

// VerifyPreview is what the user confirms before anything runs.
type VerifyPreview struct {
	// Source is the generated test.
	Source string `json:"source"`
	// Blocked is "" when the function can run, else the reason, naming the parameter.
	Blocked     string `json:"blocked"`
	HasTestMain bool   `json:"hasTestMain"`
}

// verifyPlan is a checked request, ready to be rendered and run.
type verifyPlan struct {
	directory  string // real package directory
	targetFile string
	// files is the one reading of the package's Go files: the checks, the fingerprint and the run all use it.
	files map[string]string
	// overlay adds the unsaved files of other packages to files, by absolute path.
	overlay     map[string]string
	scope       *packageScope
	function    *ast.FuncDecl
	packageName string
	receiver    verifyValue
	arguments   []verifyValue
	expected    []verifyValue
	panics      bool
	fingerprint string
	fileName    string // test file name, free in directory
	testName    string
}

// PreviewVerification renders the test for request without running anything. root is the real path of the project.
func PreviewVerification(root string, request VerifyRequest) (VerifyPreview, error) {
	plan, blocked, err := planVerification(root, request)
	if err != nil {
		return VerifyPreview{}, err
	}
	preview := VerifyPreview{Blocked: blocked}
	if plan == nil {
		return preview, nil
	}
	preview.HasTestMain = plan.scope.hasTestMain
	if blocked == "" {
		preview.Source, err = plan.render(true)
	}
	return preview, err
}

// planVerification checks request. The error is for a malformed request; blocked explains a function or a
// value that cannot be verified.
func planVerification(root string, request VerifyRequest) (plan *verifyPlan, blocked string, err error) {
	path, err := projectFilePath(root, request.RelativePath)
	if err != nil {
		return nil, "", err
	}
	if !strings.EqualFold(filepath.Ext(path), ".go") {
		return nil, "only Go functions can be verified", nil
	}
	overlay, err := verifyOverlay(root, request.Buffers)
	if err != nil {
		return nil, "", err
	}
	files, err := snapshotPackage(filepath.Dir(path), overlay)
	if err != nil {
		return nil, "", err
	}
	source, found := files[path]
	if !found {
		return nil, "", fmt.Errorf("could not read %s", request.RelativePath)
	}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, filepath.Base(path), source, parser.SkipObjectResolution)
	if err != nil {
		return nil, "", fmt.Errorf("the file has a syntax error: %w", err)
	}
	function := findEnclosingFunc(fs, file, request.Line)
	if function == nil {
		return nil, "", errors.New("select a function declaration")
	}
	plan = &verifyPlan{
		directory: filepath.Dir(path), targetFile: filepath.Base(path), files: files, overlay: maps.Clone(files),
		scope: newPackageScope(file, files), function: function,
		packageName: file.Name.Name, panics: request.ExpectedPanic,
	}
	if blocked := plan.unsupported(); blocked != "" {
		return plan, blocked, nil
	}
	if err := plan.checkValues(request); err != nil {
		return plan, err.Error(), nil
	}
	maps.Copy(plan.overlay, overlay)
	plan.identify(request)
	return plan, "", nil
}

// unsupported explains why no value can make this function run in a test.
func (p *verifyPlan) unsupported() string {
	name := p.function.Name.Name
	receiver, _ := receiverType(p.function)
	_, plainReceiver := receiver.(*ast.Ident)
	switch {
	case p.scope.imports["C"] == "C":
		return "files that use cgo cannot be verified"
	case name == "_" || name == "init" && receiver == nil:
		return fmt.Sprintf("%s cannot be called from a test", name)
	case p.function.Type.TypeParams != nil || receiver != nil && !plainReceiver:
		return "generic functions cannot be verified"
	}
	if kind := p.scope.unverifiableKind(receiver); kind != "" {
		return fmt.Sprintf("the receiver is a %s: it cannot be written as a value", kind)
	}
	for _, parameter := range signatureFields(p.function.Type.Params) {
		if kind := p.scope.unverifiableKind(parameter.typ); kind != "" {
			return fmt.Sprintf("%s is a %s: it cannot be written as a value", parameter.label("parameter"), kind)
		}
	}
	return ""
}

// checkValues keeps the canonical text of every expression, or returns the first refusal.
func (p *verifyPlan) checkValues(request VerifyRequest) error {
	isMethod := p.function.Recv != nil
	if isMethod != (strings.TrimSpace(request.Receiver) != "") {
		if isMethod {
			return errors.New("the receiver has no value")
		}
		return fmt.Errorf("%s has no receiver, but a value was given for it", p.function.Name.Name)
	}
	var err error
	if isMethod {
		if p.receiver, err = p.scope.checkExpression(request.Receiver); err != nil {
			return fmt.Errorf("receiver: %w", err)
		}
	}
	parameters := signatureFields(p.function.Type.Params)
	if len(request.Arguments) > len(parameters) {
		return fmt.Errorf("%s takes %d values, %d were given", p.function.Name.Name, len(parameters), len(request.Arguments))
	}
	for index, parameter := range parameters {
		if index >= len(request.Arguments) || strings.TrimSpace(request.Arguments[index]) == "" {
			return fmt.Errorf("%s has no value", parameter.label("parameter"))
		}
		value, err := p.scope.checkExpression(request.Arguments[index])
		if err != nil {
			return fmt.Errorf("%s: %w", parameter.label("parameter"), err)
		}
		if variadic, ok := parameter.typ.(*ast.Ellipsis); ok && !p.scope.isSlice(value.text) {
			return fmt.Errorf("%s is variadic: write one slice, for example []%s{%s}", parameter.label("parameter"), nodeText(variadic.Elt), value.text)
		}
		p.arguments = append(p.arguments, p.scope.withType(value, parameter.typ))
	}
	return p.checkExpected(request.Expected)
}

// checkExpected keeps the expected values that can be compared. One outside the allowlist is never compiled: it
// stays unknown and the user sees its text next to the real value.
func (p *verifyPlan) checkExpected(expected []string) error {
	results := signatureFields(p.function.Type.Results)
	if len(expected) > 0 && len(expected) != len(results) {
		return fmt.Errorf("%s returns %d values, %d are expected", p.function.Name.Name, len(results), len(expected))
	}
	for index, text := range expected {
		value, err := p.scope.checkExpression(text)
		if err != nil {
			value = verifyValue{simulated: strings.TrimSpace(text)}
		}
		p.expected = append(p.expected, p.scope.withType(value, results[index].typ))
	}
	return nil
}
