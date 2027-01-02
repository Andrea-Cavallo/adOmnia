package golang

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

// Verification runs one function of the project with given values and compares what it returns with
// what a simulation predicted. The values come from an AI answer: verify_case_expr.go decides what may
// reach the generated test, verify_case_source.go writes it and verify_case_run.go runs it.

const maxVerifySourceBytes = 2 << 20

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
	// Expected holds the simulated results as Go expressions: empty means unknown, as does a blank entry.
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
	directory   string // real package directory
	fileName    string // test file name, free in directory
	testName    string
	overlay     map[string]string // absolute path to unsaved text
	scope       *packageScope
	packageName string
	function    *ast.FuncDecl
	receiver    verifyValue
	arguments   []verifyValue
	expected    []verifyValue
	panics      bool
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
	source, err := readVerifySource(path, overlay)
	if err != nil {
		return nil, "", err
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
	scope, err := loadPackageScope(filepath.Dir(path), file, overlay)
	if err != nil {
		return nil, "", err
	}
	plan = &verifyPlan{
		directory: filepath.Dir(path), overlay: overlay, scope: scope, function: function,
		packageName: file.Name.Name, panics: request.ExpectedPanic,
	}
	if blocked := plan.unsupported(); blocked != "" {
		return plan, blocked, nil
	}
	if err := plan.checkValues(request); err != nil {
		return plan, err.Error(), nil
	}
	plan.nameTest(request)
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
		text, err := p.scope.checkExpression(request.Arguments[index])
		if err != nil {
			return fmt.Errorf("%s: %w", parameter.label("parameter"), err)
		}
		p.arguments = append(p.arguments, text)
	}
	return p.checkExpected(request.Expected)
}

func (p *verifyPlan) checkExpected(expected []string) error {
	results := signatureFields(p.function.Type.Results)
	if len(expected) == 0 {
		return nil
	}
	if len(expected) != len(results) {
		return fmt.Errorf("%s returns %d values, %d are expected", p.function.Name.Name, len(results), len(expected))
	}
	for index, value := range expected {
		if strings.TrimSpace(value) == "" {
			p.expected = append(p.expected, verifyValue{})
			continue
		}
		text, err := p.scope.checkExpression(value)
		if err != nil {
			return fmt.Errorf("expected %s: %w", results[index].label("result"), err)
		}
		p.expected = append(p.expected, text)
	}
	return nil
}

// nameTest derives the names from the request, so that the preview and the run produce the same source.
func (p *verifyPlan) nameTest(request VerifyRequest) {
	parts := []string{request.RelativePath, p.function.Name.Name, p.receiver.text}
	for _, value := range slices.Concat(p.arguments, p.expected) {
		parts = append(parts, value.text)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	id := hex.EncodeToString(sum[:6])
	p.testName = "TestAdomniaVerify" + id
	for suffix := ""; ; suffix += "x" {
		p.fileName = "adomnia_verify_" + id + suffix + "_test.go"
		path := filepath.Join(p.directory, p.fileName)
		_, unsaved := p.overlay[path]
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) && !unsaved {
			return
		}
	}
}

// projectFilePath is the absolute path of relative as the go command sees it: the real folder, then the
// file name as written. Folders and links that lead outside the project are refused.
func projectFilePath(root, relative string) (string, error) {
	local := filepath.FromSlash(relative)
	if !filepath.IsLocal(local) {
		return "", fmt.Errorf("%q is not a path inside the project", relative)
	}
	path := filepath.Join(root, local)
	directory, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", fmt.Errorf("could not resolve %s: %w", relative, err)
	}
	if err := project.EnsureWithin(root, directory); err != nil {
		return "", err
	}
	path = filepath.Join(directory, filepath.Base(path))
	if target, err := filepath.EvalSymlinks(path); err == nil {
		if err := project.EnsureWithin(root, target); err != nil {
			return "", err
		}
	}
	return path, nil
}

func verifyOverlay(root string, buffers map[string]string) (map[string]string, error) {
	overlay := make(map[string]string, len(buffers))
	for relative, text := range buffers {
		path, err := projectFilePath(root, relative)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(filepath.Ext(path), ".go") {
			return nil, fmt.Errorf("unsaved file %s is not a Go file", relative)
		}
		if len(text) > maxVerifySourceBytes {
			return nil, fmt.Errorf("%s exceeds 2 MiB", relative)
		}
		overlay[path] = text
	}
	return overlay, nil
}

func readVerifySource(path string, overlay map[string]string) (string, error) {
	if text, unsaved := overlay[path]; unsaved {
		return text, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("could not read %s: %w", filepath.Base(path), err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxVerifySourceBytes {
		return "", fmt.Errorf("%s is not a source file under 2 MiB", filepath.Base(path))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("could not read %s: %w", filepath.Base(path), err)
	}
	return string(data), nil
}
