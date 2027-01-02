package codestudio

import (
	"go/ast"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/git"
)

func TestCovPureGoDeclarationsKinds(t *testing.T) {
	lines := []string{
		"package sample",                // 1
		"",                              // 2
		`import "fmt"`,                  // 3
		"",                              // 4
		"// Doc for Answer.",            // 5
		"const Answer = 42",             // 6
		"",                              // 7
		"const (",                       // 8
		"\tFirst  = 1",                  // 9
		"\tSecond = 2",                  // 10
		")",                             // 11
		"",                              // 12
		"var (",                         // 13
		"\tAlpha, Beta int",             // 14
		"\t_ = 0",                       // 15
		"\tgamma string",                // 16
		")",                             // 17
		"",                              // 18
		"type Exported struct{}",        // 19
		"type hidden int",               // 20
		"",                              // 21
		"func Plain() {}",               // 22
		"",                              // 23
		"func (s *Server) Pointer() {}", // 24
		"func (s Server) Value() {}",    // 25
		"",                              // 26
		"func Generic[T any](t T) T { return t }", // 27
		"",                                 // 28
		"func TestSomething() {}",          // 29
		"func BenchmarkSomething() {}",     // 30
		"func FuzzSomething() {}",          // 31
		"func ExampleSomething() {}",       // 32
		"func Helper() {}",                 // 33
		"func (s *Server) TestMethod() {}", // 34
	}
	decls := goDeclarations(strings.Join(lines, "\n"), true)
	byKey := map[string]goDeclaration{}
	for _, d := range decls {
		byKey[d.kind+" "+d.name] = d
	}
	// The import declaration produces no symbol.
	for key := range byKey {
		if strings.HasSuffix(key, " fmt") {
			t.Errorf("import produced a declaration: %q", key)
		}
	}
	// A single-spec GenDecl spans its doc comment; block specs span their own lines.
	if d := byKey["const Answer"]; d.start != 5 || d.end != 6 || !d.exported {
		t.Errorf("Answer = %+v", d)
	}
	if d := byKey["const First"]; d.start != 9 || d.end != 9 {
		t.Errorf("First = %+v", d)
	}
	if d := byKey["const Second"]; d.start != 10 || d.end != 10 {
		t.Errorf("Second = %+v", d)
	}
	// Multi-name ValueSpecs share the spec lines; the blank identifier is skipped.
	if d := byKey["var Alpha"]; d.start != 14 || d.end != 14 || !d.exported {
		t.Errorf("Alpha = %+v", d)
	}
	if d := byKey["var Beta"]; d.start != 14 || d.end != 14 {
		t.Errorf("Beta = %+v", d)
	}
	if _, ok := byKey["var _"]; ok {
		t.Error("blank identifier produced a declaration")
	}
	if d := byKey["var gamma"]; d.start != 16 || d.exported {
		t.Errorf("gamma = %+v", d)
	}
	// Types.
	if d := byKey["type Exported"]; d.start != 19 || !d.exported {
		t.Errorf("Exported = %+v", d)
	}
	if d := byKey["type hidden"]; d.exported {
		t.Errorf("hidden = %+v", d)
	}
	// Functions and methods, with the receiver forms in the name.
	if d := byKey["func Plain"]; d.kind != "func" || d.start != 22 || !d.exported || d.test || len(d.touches) != 0 {
		t.Errorf("Plain = %+v", d)
	}
	if d := byKey["method (*Server).Pointer"]; d.kind != "method" || d.start != 24 {
		t.Errorf("Pointer = %+v", d)
	}
	if d := byKey["method Server.Value"]; d.kind != "method" || d.start != 25 {
		t.Errorf("Value = %+v", d)
	}
	if d := byKey["func Generic"]; d.signature != "(any)(T)(T)" {
		t.Errorf("Generic signature = %q", d.signature)
	}
	// Test prefixes count only for plain functions in a _test.go file.
	for _, name := range []string{"TestSomething", "BenchmarkSomething", "FuzzSomething", "ExampleSomething"} {
		if d := byKey["func "+name]; !d.test {
			t.Errorf("%s not marked as test: %+v", name, d)
		}
	}
	if d := byKey["func Helper"]; d.test {
		t.Errorf("Helper marked as test: %+v", d)
	}
	if d := byKey["method (*Server).TestMethod"]; d.test {
		t.Errorf("method with a test prefix marked as test: %+v", d)
	}
	// The same source outside a test file marks nothing as a test.
	for _, d := range goDeclarations(strings.Join(lines, "\n"), false) {
		if d.test {
			t.Errorf("non-test file marked %q as test", d.name)
		}
	}
}

func TestCovPureGoDeclarationsParseError(t *testing.T) {
	if decls := goDeclarations("package broken\nfunc nope( {", false); len(decls) != 0 {
		t.Errorf("unparseable source gave declarations: %+v", decls)
	}
}

func TestCovPureFunctionSignatures(t *testing.T) {
	src := strings.Join([]string{
		"package p",
		"func F() {}",
		"func G(a int) {}",
		"func H(a, b int) (int, error) { return 0, nil }",
		"func V(prefix string, values ...string) {}",
		"func Map[T any](t T) T { return t }",
		"func Pair[K comparable, V any](k K, v V) {}",
		"type Server struct{}",
		"func (s *Server) Stop() {}",
		"func (s Server) Value() int { return 0 }",
		"func Rename(a int) int { return a }",
		"func RenameParam(b int) int { return b }",
	}, "\n")
	sigs := map[string]string{}
	for _, d := range goDeclarations(src, false) {
		sigs[d.name] = d.signature
	}
	want := map[string]string{
		"F":              "()()()",
		"G":              "()(int)()",
		"H":              "()(int, int)(int, error)",
		"V":              "()(string, ...string)()",
		"Map":            "(any)(T)(T)",
		"Pair":           "(comparable, any)(K, V)()",
		"(*Server).Stop": "*Server ()()()",
		"Server.Value":   "Server ()()(int)",
		"Rename":         "()(int)(int)",
		"RenameParam":    "()(int)(int)",
	}
	for name, wantSig := range want {
		if got := sigs[name]; got != wantSig {
			t.Errorf("%s signature = %q, want %q", name, got, wantSig)
		}
	}
	// Renaming a parameter does not change the signature: callers are unaffected.
	if sigs["Rename"] != sigs["RenameParam"] {
		t.Errorf("parameter rename changed the signature: %q vs %q", sigs["Rename"], sigs["RenameParam"])
	}
}

func TestCovPureSpecNames(t *testing.T) {
	if names := specNames(&ast.TypeSpec{Name: ast.NewIdent("Thing")}); len(names) != 1 || names[0] != "Thing" {
		t.Errorf("TypeSpec = %v", names)
	}
	if names := specNames(&ast.ValueSpec{Names: []*ast.Ident{ast.NewIdent("a"), ast.NewIdent("_"), ast.NewIdent("b")}}); len(names) != 2 || names[0] != "a" || names[1] != "b" {
		t.Errorf("ValueSpec with blank = %v", names)
	}
	if names := specNames(&ast.ValueSpec{}); len(names) != 0 {
		t.Errorf("empty ValueSpec = %v", names)
	}
	if names := specNames(&ast.ImportSpec{}); names != nil {
		t.Errorf("ImportSpec = %v, want nil", names)
	}
}

func TestCovPureTouchesRanges(t *testing.T) {
	declaration := goDeclaration{start: 10, end: 20}
	cases := []struct {
		name   string
		ranges []git.LineRange
		want   bool
	}{
		{"no ranges", nil, false},
		{"change inside", []git.LineRange{{Start: 12, End: 15}}, true},
		{"change covering the start", []git.LineRange{{Start: 5, End: 10}}, true},
		{"change covering the end", []git.LineRange{{Start: 20, End: 25}}, true},
		{"change before", []git.LineRange{{Start: 1, End: 9}}, false},
		{"change after", []git.LineRange{{Start: 21, End: 30}}, false},
		{"deletion strictly inside", []git.LineRange{{Start: 11, End: 19, Deletion: true}}, true},
		{"deletion at the start boundary", []git.LineRange{{Start: 10, End: 12, Deletion: true}}, true},
		{"deletion at the end boundary", []git.LineRange{{Start: 18, End: 20, Deletion: true}}, true},
		{"deletion of the whole declaration", []git.LineRange{{Start: 10, End: 20, Deletion: true}}, true},
		{"deletion spilling before", []git.LineRange{{Start: 9, End: 12, Deletion: true}}, false},
		{"deletion spilling after", []git.LineRange{{Start: 18, End: 21, Deletion: true}}, false},
	}
	for _, tc := range cases {
		if got := touches(declaration, tc.ranges); got != tc.want {
			t.Errorf("%s: touches = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCovPureDiffDeclarations(t *testing.T) {
	before := goDeclarations(strings.Join([]string{
		"package p",                      // 1
		"func Kept() {}",                 // 2
		"func Changed(a int) {}",         // 3
		"func helper(a int) {}",          // 4
		"func Removed() {}",              // 5
		"func removed() {}",              // 6
		"func TestGone(t *testing.T) {}", // 7
	}, "\n"), true)
	after := goDeclarations(strings.Join([]string{
		"package p",                // 1
		"func Kept() {}",           // 2
		"func Changed(a int64) {}", // 3
		"func helper(a int64) {}",  // 4
		"func Added() {}",          // 5
		"type Changed int",         // 6
	}, "\n"), true)
	// Only lines 3-4 of the new file changed.
	symbols := diffDeclarations("p.go", before, after, []git.LineRange{{Start: 3, End: 4}})
	byKey := map[string]VCSChangedSymbol{}
	for _, s := range symbols {
		byKey[s.Kind+" "+s.Name] = s
	}
	if _, ok := byKey["func Kept"]; ok {
		t.Errorf("Kept should not appear: %+v", symbols)
	}
	// Modified with a changed signature: breaking only when exported.
	if s := byKey["func Changed"]; s.Change != SymbolModified || !s.Breaking || s.Line != 3 || !s.Exported {
		t.Errorf("Changed = %+v", s)
	}
	if s := byKey["func helper"]; s.Change != SymbolModified || s.Breaking || s.Line != 4 {
		t.Errorf("helper = %+v", s)
	}
	// Added symbols report their line in the new file.
	if s := byKey["func Added"]; s.Change != SymbolAdded || s.Line != 5 {
		t.Errorf("Added = %+v", s)
	}
	// The same name in a different kind is an independent symbol.
	if s := byKey["type Changed"]; s.Change != SymbolAdded || s.Line != 6 {
		t.Errorf("type Changed = %+v", s)
	}
	// Removed symbols point at HEAD (line 0); breaking only for exported non-test symbols.
	if s := byKey["func Removed"]; s.Change != SymbolRemoved || !s.Breaking || s.Line != 0 {
		t.Errorf("Removed = %+v", s)
	}
	if s := byKey["func removed"]; s.Change != SymbolRemoved || s.Breaking {
		t.Errorf("removed = %+v", s)
	}
	if s := byKey["func TestGone"]; s.Change != SymbolRemoved || s.Breaking || !s.Test {
		t.Errorf("TestGone = %+v", s)
	}
	if len(symbols) != 7 {
		t.Errorf("symbols = %+v", symbols)
	}
}

func TestCovPureTouchesOf(t *testing.T) {
	cases := []struct {
		name, source string
		want         []string
	}{
		{"none", "package p\n\nfunc F() {}", []string{}},
		{"http handler", "func F(w http.ResponseWriter) {}", []string{"http"}},
		{"http handle func", `func F() { http.HandleFunc("/x", F) }`, []string{"http"}},
		{"http method route", `func F() { r.GET("/x", F) }`, []string{"http"}},
		{"grpc client", "func F() { grpc.NewServer() }", []string{"grpc"}},
		{"grpc unimplemented", "type S struct { UnimplementedFooServer }", []string{"grpc"}},
		{"grpc register", "func F() { s.RegisterFooServer(x) }", []string{"grpc"}},
		{"db query row", "func F() { db.QueryRow() }", []string{"db"}},
		{"db exec context", "func F() { tx.ExecContext(ctx) }", []string{"db"}},
		{"broker client", "func F() { kgo.Produce() }", []string{"broker"}},
		{"broker publish", "func F() { ch.Publish(ctx) }", []string{"broker"}},
		{"ordered multi", "func F(w http.ResponseWriter) { grpc.NewServer(); db.Query(); kgo.Produce() }", []string{"http", "grpc", "db", "broker"}},
	}
	for _, tc := range cases {
		got := touchesOf(tc.source)
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%s: touchesOf = %v, want %v", tc.name, got, tc.want)
		}
	}
}
