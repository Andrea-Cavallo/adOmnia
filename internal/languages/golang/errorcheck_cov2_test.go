package golang

import (
	"context"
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

const cov2ErrorFixture = `package store

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

var ErrGlobal = errors.New("global")

type QueryError struct{ Query string }

func (e *QueryError) Error() string  { return e.Query }
func (e *QueryError) Unwrap() error  { return nil }
func (e *QueryError) Is(target error) bool {
	_, ok := target.(*QueryError)
	switch target.(type) {
	case *QueryError:
		return true
	}
	if t, ok := target.(*QueryError); ok {
		_ = t
	}
	return ok
}

type Box[T any] struct{}

func (b *Box[T]) Error() string { return "box" }
func (b Box[T]) Handle(err error) error { return fmt.Errorf("h %v", err) }
func (b Box[T]) unused() {}

func ignoredCall() {
	f, err := os.Create("x")
	if err != nil {
		return
	}
	f.Close()
}

func Wraps(err error) []error {
	const format = "const: %v"
	var out []error
	out = append(out, fmt.Errorf(format, err))
	out = append(out, fmt.Errorf("bad %w", "not an error"))
	out = append(out, fmt.Errorf("stars %*d", 1, 2))
	out = append(out, fmt.Errorf("trailing %", err))
	out = append(out, fmt.Errorf("nil %w", nil))
	out = append(out, fmt.Errorf("text %v", err.Error()))
	out = append(out, fmt.Errorf("raw %s", err))
	out = append(out, fmt.Errorf("rawlit %v", err))
	out = append(out, fmt.Errorf("escaped\n%v", err))
	out = append(out, fmt.Errorf("num %v", 5))
	out = append(out, errors.New(err.Error()))
	out = append(out, errors.New("plain"))
	out = append(out, fmt.Errorf("%v", func() error { return err }()))
	out = append(out, fmt.Errorf("multi %v %w", err, err))
	out = append(out, fmt.Errorf(""))
	return out
}

func AsKinds(err error) bool {
	var target *QueryError
	ok := errors.As(err, &target)
	var e error
	ok = errors.As(err, &e) || ok
	var pp **QueryError
	ok = errors.As(err, &pp) || ok
	var number int
	ok = errors.As(err, &number) || ok
	return ok
}

func AssertKinds(err error, anything any) bool {
	if q, ok := err.(*QueryError); ok {
		_ = q
		return true
	}
	if _, ok := anything.(*QueryError); ok {
		return true
	}
	if _, ok := err.(interface{ Timeout() bool }); ok {
		return true
	}
	return false
}

func SwitchKinds(err error, anything any) int {
	count := 0
	switch err.(type) {
	case nil:
		count++
	case *QueryError:
		count++
	}
	switch v := err.(type) {
	case nil:
		_ = v
	case error:
		count++
	}
	switch err.(type) {
	case interface{ Timeout() bool }:
		count++
	}
	switch anything.(type) {
	case int:
		count++
	}
	switch v := anything.(type) {
	case string:
		_ = v
	}
	return count
}

func ShadowKinds() (err error) {
	global := func() error {
		if true {
			_, err := strconv.Atoi("1")
			if err != nil {
				return nil
			}
		}
		return err
	}
	_ = global
	x := 1
	if true {
		x := 2
		_ = x
	}
	_ = x
	if true {
		_, err := strconv.Atoi("1")
		_ = err
	}
	err = errors.New("later")
	return err
}

func ShadowNoRead() (err error) {
	if true {
		_, err := strconv.Atoi("1")
		if err != nil {
			return err
		}
	}
	return nil
}

func ShadowReassigned() (err error) {
	if true {
		_, err := strconv.Atoi("1")
		if err != nil {
			return nil
		}
	}
	err = errors.New("x")
	return err
}

var cond = true

func UnhandledKinds() error {
	var err error
	err = errors.New("not a call")
	if err != nil {
		err = os.Remove("x")
		if err != nil {
			return err
		}
	}
	escaped := func() error {
		_, err := strconv.Atoi("1")
		go func() { _ = err }()
		return nil
	}
	_ = escaped
	var inner error
	if cond {
		_, inner = strconv.Atoi("1")
	} else {
		_, inner = strconv.Atoi("2")
	}
	if inner != nil {
		return inner
	}
	return nil
}

func UnhandledKinds2() error {
	err := os.Remove("x")
	err = os.Remove("y")
	return err
}

func IgnoreKinds() {
	os.Remove("a")
	var b = make([]byte, 0)
	_ = b
}

func MustDo() { panic("must") }

func init() { panic("init allowed") }

func WithClosure() error {
	fn := func() error { panic("closure") }
	return fn()
}

func (e *QueryError) As(target any) bool {
	_, ok := target.(*QueryError)
	return ok
}

var _ = ErrGlobal
`

func loadCov2GoModule(t *testing.T, files map[string]string) (string, *token.FileSet, []*packages.Package) {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fset := token.NewFileSet()
	config := &packages.Config{
		Context: context.Background(), Dir: root, Tests: true, Fset: fset,
		Env:  append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off"),
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports | packages.NeedModule,
	}
	loaded, err := packages.Load(config, "./...")
	if err != nil {
		t.Skipf("go/packages unavailable: %v", err)
	}
	for _, pkg := range loaded {
		if len(pkg.Errors) > 0 {
			t.Fatalf("fixture does not compile: %v", pkg.Errors)
		}
	}
	return root, fset, loaded
}

func TestCov2ErrorHandlingBranchesFixture(t *testing.T) {
	files := map[string]string{
		"go.mod":   "module example.com/store\n\ngo 1.23\n",
		"store.go": cov2ErrorFixture,
	}
	root, fset, loaded := loadCov2GoModule(t, files)
	read := func(path string) ([]byte, error) {
		if !strings.HasPrefix(filepath.Clean(path), root) {
			return nil, os.ErrNotExist
		}
		return os.ReadFile(path)
	}
	report := AnalyzeErrorHandling(fset, loaded, read)
	counts := map[string]int{}
	for _, finding := range report.Findings {
		counts[finding.Kind]++
		if finding.Offset < 0 || finding.End < finding.Offset || finding.End > len(cov2ErrorFixture)+1 {
			t.Logf("finding offsets: %+v", finding)
		}
	}
	for _, kind := range []string{"wrap-nonerror", "wrap-verb", "lost-chain", "as-target", "type-assert", "ignored", "panic", "unhandled"} {
		if counts[kind] == 0 {
			t.Errorf("expected at least one %s finding, got %v", kind, counts)
		}
	}
	// Must…, init and main functions are allowed to panic; only WithClosure.func is flagged.
	for _, finding := range report.Findings {
		if finding.Kind == "panic" && (finding.Function == "MustDo" || finding.Function == "init" || finding.Function == "WithClosure") {
			t.Errorf("panic must be allowed in %s: %+v", finding.Function, finding)
		}
	}
	// Wrap fixes are only offered when the format literal is editable.
	for _, finding := range report.Findings {
		if finding.Kind == "wrap-verb" && finding.Function == "Wraps" && finding.Fix != nil {
			for _, edit := range finding.Fix.Edits {
				if edit.Original == "" {
					t.Errorf("empty original in fix: %+v", finding)
				}
			}
		}
	}
}

func TestCov2ParseFormatVerbs(t *testing.T) {
	verbs, ok := parseFormatVerbs("plain text")
	if !ok || len(verbs) != 0 {
		t.Fatalf("plain = %v %v", verbs, ok)
	}
	verbs, ok = parseFormatVerbs("100%% %+8.2f %-5s %d %v")
	if !ok || len(verbs) != 4 {
		t.Fatalf("verbs = %+v ok=%v", verbs, ok)
	}
	if verbs[0].verb != 'f' || verbs[1].verb != 's' || verbs[2].verb != 'd' || verbs[3].verb != 'v' {
		t.Fatalf("verbs = %+v", verbs)
	}
	if verbs[0].end-verbs[0].start != len("%+8.2f") {
		t.Fatalf("span = %+v", verbs[0])
	}
	if verbs, ok := parseFormatVerbs("%*d"); ok || verbs != nil {
		t.Fatalf("star = %v %v", verbs, ok)
	}
	if verbs, ok := parseFormatVerbs("%[1]d"); ok || verbs != nil {
		t.Fatalf("indexed = %v %v", verbs, ok)
	}
	if verbs, ok := parseFormatVerbs("trailing %"); !ok || len(verbs) != 0 {
		t.Fatalf("trailing = %v %v", verbs, ok)
	}
	if verbs, ok := parseFormatVerbs("%v %"); !ok || len(verbs) != 1 || verbs[0].verb != 'v' {
		t.Fatalf("trailing after verb = %v %v", verbs, ok)
	}
}

func TestCov2HumanizeNameAndCalleeLabel(t *testing.T) {
	cases := map[string]string{
		"ReadFile":    "read file",
		"HTTPRequest": "http request",
		"simple":      "simple",
		"A":           "a",
		"":            "",
		"XMLParser":   "xml parser",
	}
	for input, want := range cases {
		if got := humanizeName(input); got != want {
			t.Errorf("humanizeName(%q) = %q, want %q", input, got, want)
		}
	}
	emptyInfo := &types.Info{Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	if got := calleeLabel(emptyInfo, &ast.Ident{Name: "x"}); got != "an expression" {
		t.Fatalf("non-call label = %q", got)
	}
	if got := calleeLabel(emptyInfo, &ast.CallExpr{Fun: &ast.Ident{Name: "x"}}); got != "a call" {
		t.Fatalf("unknown call label = %q", got)
	}
}

func parseGoFileForCov2(fset *token.FileSet, src string) (*ast.File, error) {
	return parser.ParseFile(fset, "p.go", src, parser.ParseComments)
}

func TestCov2ErrorAnalysisHelpers(t *testing.T) {
	// funcDeclName covers generic, pointer, value and unusual receivers.
	fset := token.NewFileSet()
	src := `package p
func Plain() {}
type Box[T any] struct{}
type PlainBox struct{}
func (b *Box[T]) Generic() {}
func (b *PlainBox) Ptr() {}
func (b Box[T]) Val() {}
func (s *[]int) Odd() {}
`
	file, err := parseGoFileForCov2(fset, src)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok {
			names[funcDeclName(fn)] = true
		}
	}
	for _, want := range []string{"Plain", "Generic", "(*PlainBox).Ptr", "Box.Val", "Odd"} {
		if !names[want] {
			t.Errorf("funcDeclName missing %q, got %v", want, names)
		}
	}
	// innermostLoop / enclosingBlock / firstFuncLitPos / firstAfter helpers.
	if firstAfter([]token.Pos{5, 2, 9}, 3) != 5 {
		t.Fatal("firstAfter must pick the smallest position after")
	}
	if firstAfter(nil, 1) != token.NoPos {
		t.Fatal("firstAfter empty must be NoPos")
	}
	if readBetween([]token.Pos{5}, 5, 10) || readBetween([]token.Pos{7}, 5, 10) != true {
		t.Fatal("readBetween bounds wrong")
	}
	if innermostLoop(nil, &ast.Ident{}) != nil {
		t.Fatal("innermostLoop with no loops must be nil")
	}
	if enclosingBlock(nil) != nil {
		t.Fatal("enclosingBlock with empty stack must be nil")
	}
	if firstFuncLitPos(nil) != token.NoPos {
		t.Fatal("firstFuncLitPos empty must be NoPos")
	}
	if got := funcDeclName(&ast.FuncDecl{Name: ast.NewIdent("X")}); got != "X" {
		t.Fatalf("nil receiver = %q", got)
	}
}
