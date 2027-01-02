package golang

import (
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

func covGoErrorTuple(pkg *types.Package, fieldTypes ...types.Type) *types.Tuple {
	fields := make([]*types.Var, len(fieldTypes))
	for index, fieldType := range fieldTypes {
		fields[index] = types.NewVar(token.NoPos, pkg, "", fieldType)
	}
	return types.NewTuple(fields...)
}

func covGoErrorFunc(pkg *types.Package, name string, parameters, results []types.Type, variadic bool) {
	signature := types.NewSignatureType(nil, nil, nil, covGoErrorTuple(pkg, parameters...), covGoErrorTuple(pkg, results...), variadic)
	pkg.Scope().Insert(types.NewFunc(token.NoPos, pkg, name, signature))
}

func covGoErrorImporter() covGoImporter {
	errorType := types.Universe.Lookup("error").Type()
	anyType := types.Universe.Lookup("any").Type()
	stringType := types.Typ[types.String]
	boolType := types.Typ[types.Bool]
	intType := types.Typ[types.Int]

	errorsPackage := types.NewPackage("errors", "errors")
	covGoErrorFunc(errorsPackage, "New", []types.Type{stringType}, []types.Type{errorType}, false)
	covGoErrorFunc(errorsPackage, "Join", []types.Type{types.NewSlice(errorType)}, []types.Type{errorType}, true)
	covGoErrorFunc(errorsPackage, "Is", []types.Type{errorType, errorType}, []types.Type{boolType}, false)
	covGoErrorFunc(errorsPackage, "As", []types.Type{errorType, anyType}, []types.Type{boolType}, false)

	fmtPackage := types.NewPackage("fmt", "fmt")
	covGoErrorFunc(fmtPackage, "Errorf", []types.Type{stringType, types.NewSlice(anyType)}, []types.Type{errorType}, true)

	osPackage := types.NewPackage("os", "os")
	fileName := types.NewTypeName(token.NoPos, osPackage, "File", nil)
	types.NewNamed(fileName, types.NewStruct(nil, nil), nil)
	osPackage.Scope().Insert(fileName)
	covGoErrorFunc(osPackage, "Remove", []types.Type{stringType}, []types.Type{errorType}, false)
	covGoErrorFunc(osPackage, "Open", []types.Type{stringType}, []types.Type{types.NewPointer(fileName.Type()), errorType}, false)

	strconvPackage := types.NewPackage("strconv", "strconv")
	covGoErrorFunc(strconvPackage, "Atoi", []types.Type{stringType}, []types.Type{intType, errorType}, false)

	unsafePackage := types.NewPackage("unsafe", "unsafe")
	pointerName := types.NewTypeName(token.NoPos, unsafePackage, "Pointer", nil)
	types.NewNamed(pointerName, types.Typ[types.UnsafePointer], nil)
	unsafePackage.Scope().Insert(pointerName)

	importer := covGoImporter{
		"errors":  errorsPackage,
		"fmt":     fmtPackage,
		"os":      osPackage,
		"strconv": strconvPackage,
		"unsafe":  unsafePackage,
	}
	for _, pkg := range importer {
		pkg.MarkComplete()
	}
	return importer
}

func covGoAnalyzeErrorSource(t *testing.T, source string) (ErrorReport, string, *token.FileSet, *fileInfo) {
	t.Helper()
	root := t.TempDir()
	covGoWriteLayoutFile(t, root, "go.mod", "module example.com/store\n\ngo 1.23\n")
	path := covGoWriteLayoutFile(t, root, "store.go", source)
	fset := token.NewFileSet()
	info := covGoTypeCheckedFile(t, fset, path, "example.com/store", source, covGoErrorImporter())
	report := AnalyzeErrorHandling(fset, []*packages.Package{info.pkg}, os.ReadFile)
	return report, source, fset, info
}

func TestCovGoErrorFixtureRunsWithSyntheticStandardPackages(t *testing.T) {
	report, source, _, _ := covGoAnalyzeErrorSource(t, errorFixture)
	got := findingsByKind(report, source)
	want := map[string][]string{
		"ignored":         {`Ignored:os.Remove("x")`},
		"discarded":       {"Discarded:_"},
		"unhandled":       {"Unhandled:err"},
		"wrap-verb":       {"Verbs:err"},
		"compare":         {"Compare:err == ErrNotFound"},
		"as-target":       {"As:target"},
		"nil-nil":         {"Lookup:return nil, nil"},
		"lost-context":    {"Loop:err", "Open:err", "Unhandled:err"},
		"panic":           {`Explode:panic("boom")`},
		"recover-swallow": {"Recovers.func:recover()"},
		"recover-noop":    {"Recovers.func:recover()"},
	}
	for kind, expected := range want {
		if strings.Join(got[kind], "|") != strings.Join(expected, "|") {
			t.Errorf("%s: got %q, want %q", kind, got[kind], expected)
		}
	}
	paths := covGoErrorPaths(report)
	if got := strings.Join(paths["Open"], "|"); got != "propagate from os.Open|typed &QueryError{…}" {
		t.Errorf("Open paths = %q", got)
	}
	if got := strings.Join(paths["Verbs"], "|"); got != "new fmt.Errorf(…) without %w" {
		t.Errorf("Verbs paths = %q", got)
	}
	if len(report.Sentinels) != 1 || report.Sentinels[0].Name != "ErrNotFound" || report.Sentinels[0].Message != "not found" {
		t.Fatalf("sentinels = %+v", report.Sentinels)
	}
	if len(report.Types) != 1 || report.Types[0].Name != "QueryError" || !report.Types[0].Unwrap {
		t.Fatalf("error types = %+v", report.Types)
	}
}

func covGoErrorPaths(report ErrorReport) map[string][]string {
	paths := map[string][]string{}
	for _, path := range report.Paths {
		for _, result := range path.Returns {
			paths[path.Function] = append(paths[path.Function], result.Kind+" "+result.Detail)
		}
	}
	return paths
}

func TestCovGoReturnClassificationCoversOriginatingExpressions(t *testing.T) {
	source := errorFixture + `
type ConstantError string
func (e ConstantError) Error() string { return string(e) }
const ErrConstant ConstantError = "constant"

type ValueError struct{}
func (ValueError) Error() string { return "value" }

func Constant() error { return ErrConstant }
func Conversion() error { return ConstantError("conversion") }
func Sentinel() error { return ErrNotFound }
func Named() (err error) { err = ErrNotFound; return }
func Tuple() (int, error) { return strconv.Atoi("1") }
func AssignedNil() error { var err error; err = nil; return err }
func localError() error { return nil }
func SamePackage() error { err := localError(); return err }
func Joined(err error) error { return errors.Join(err, ErrNotFound) }
func Wrapped(err error) error { return fmt.Errorf("load: %w", err) }
func DirectComposite() error { return ValueError{} }
func NewType() *QueryError { return new(QueryError) }
`
	report, _, _, _ := covGoAnalyzeErrorSource(t, source)
	paths := covGoErrorPaths(report)
	want := map[string]string{
		"Constant":        "other ErrConstant",
		"Conversion":      "propagate result of a call",
		"Sentinel":        "sentinel ErrNotFound",
		"Named":           "named named result err",
		"Tuple":           "propagate result of strconv.Atoi",
		"AssignedNil":     "propagate err",
		"SamePackage":     "propagate from store.localError",
		"Joined":          "wrap errors.Join(…)",
		"Wrapped":         "wrap fmt.Errorf(… %w …)",
		"DirectComposite": "typed ValueError{…}",
	}
	for function, expected := range want {
		if got := strings.Join(paths[function], "|"); got != expected {
			t.Errorf("%s paths = %q, want %q", function, got, expected)
		}
	}
	for _, errorType := range report.Types {
		if errorType.Name != "QueryError" {
			continue
		}
		roles := map[string]bool{}
		for _, ref := range errorType.Refs {
			roles[ref.Kind] = true
		}
		if !roles["use"] {
			t.Errorf("QueryError refs do not include a plain use: %+v", errorType.Refs)
		}
	}
}

func TestCovGoCheckNilNilHonorsResultKinds(t *testing.T) {
	const source = `package store

import "unsafe"

func One() error { return nil }
func Any() (any, error) { return nil, nil }
func NonEmpty() (error, error) { return nil, nil }
func Pointer() (*int, error) { return nil, nil }
func NonNil() (*int, error) { value := 1; return &value, nil }
func Unsafe() (unsafe.Pointer, error) { return nil, nil }
`
	report, _, _, _ := covGoAnalyzeErrorSource(t, source)
	got := findingsByKind(report, source)["nil-nil"]
	want := []string{"NonEmpty:return nil, nil", "Pointer:return nil, nil"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("nil-nil findings = %q, want %q", got, want)
	}
}

func TestCovGoSentinelRolesCoverCallsStatementsAndReturns(t *testing.T) {
	source := errorFixture + `
func SentinelReturn() error { return ErrNotFound }
func SentinelIs(err error) bool { return errors.Is(err, ErrNotFound) }
func SentinelJoin(err error) error { return errors.Join(err, ErrNotFound) }
func SentinelCase(err error) int {
	switch err {
	case ErrNotFound:
		return 1
	}
	return 0
}
func SentinelAssigned() error { err := ErrNotFound; return err }
func SentinelUnknown() error { return errors.New(ErrNotFound.Error()) }
`
	report, _, _, _ := covGoAnalyzeErrorSource(t, source)
	if len(report.Sentinels) != 1 {
		t.Fatalf("sentinels = %+v", report.Sentinels)
	}
	roles := map[string]bool{}
	for _, ref := range report.Sentinels[0].Refs {
		roles[ref.Kind] = true
	}
	for _, role := range []string{"is", "wrap", "compare", "case", "return", "use"} {
		if !roles[role] {
			t.Errorf("sentinel role %q missing from %+v", role, report.Sentinels[0].Refs)
		}
	}
	if got := sentinelRole(&types.Info{}, nil); got != "use" {
		t.Fatalf("empty sentinel role = %q", got)
	}
}

func TestCovGoSuggestContextAddsImportAndIgnoresUnknownCallee(t *testing.T) {
	const source = `package store

import "os"

func Open(name string) error {
	_, err := os.Open(name)
	if err != nil {
		return err
	}
	return nil
}
`
	report, _, _, _ := covGoAnalyzeErrorSource(t, source)
	found := false
	for _, finding := range report.Findings {
		if finding.Kind != "lost-context" || finding.Function != "Open" {
			continue
		}
		found = true
		if finding.Fix == nil || len(finding.Fix.Edits) != 2 || !strings.Contains(finding.Fix.Edits[1].Text, "import \"fmt\"") {
			t.Errorf("context fix = %+v", finding.Fix)
		}
	}
	if !found {
		t.Fatal("lost-context finding missing")
	}

	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	fn := &errorFunc{file: typedFile{pkg: &packages.Package{TypesInfo: info}}}
	analysis := &errorAnalysis{}
	analysis.suggestContext(fn, &ast.Ident{}, &ast.CallExpr{Fun: &ast.Ident{Name: "unknown"}})
	if len(analysis.findings) != 0 {
		t.Fatalf("unknown callee produced findings: %+v", analysis.findings)
	}
}
