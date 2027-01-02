package golang

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func covGoCodeLine(t *testing.T, text, needle string) int {
	t.Helper()
	for index, line := range strings.Split(text, "\n") {
		if strings.Contains(line, needle) {
			return index + 1
		}
	}
	t.Fatalf("%q not found in source", needle)
	return 0
}

func TestCovGoGenerateGoCodeValidatesSizeAndKind(t *testing.T) {
	if _, err := GenerateGoCode(CodeGenRequest{Kind: "constructor", Text: strings.Repeat(" ", maxCodeGenSource+1), Line: 1}); err == nil || !strings.Contains(err.Error(), "file too large") {
		t.Fatalf("large source error = %v", err)
	}
	valid := "package p\n\ntype T struct{ value int }\n"
	if _, err := GenerateGoCode(CodeGenRequest{Kind: "constructor", Text: valid, TestText: strings.Repeat(" ", maxCodeGenSource+1), Line: 3}); err == nil || !strings.Contains(err.Error(), "file too large") {
		t.Fatalf("large test source error = %v", err)
	}
	if _, err := GenerateGoCode(CodeGenRequest{Kind: "unknown", Text: valid, Line: 3}); err == nil || !strings.Contains(err.Error(), "generatore sconosciuto") {
		t.Fatalf("unknown kind error = %v", err)
	}
}

func TestCovGoGenerateGoCodeHandlesEmbeddedFieldsAndDuplicateConstructor(t *testing.T) {
	const source = `package shop

import "time"

type Order struct {
	*time.Time
	_ int
	ID string
}
`
	result, err := GenerateGoCode(CodeGenRequest{Kind: "constructor", Text: source, Line: covGoCodeLine(t, source, "type Order")})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"func NewOrder(time *time.Time, id string) *Order", "Time: time", "ID:   id"} {
		if !strings.Contains(result.Text, want) {
			t.Errorf("constructor misses %q:\n%s", want, result.Text)
		}
	}
	if strings.Contains(result.Text, "func NewOrder(time *time.Time, _ int") {
		t.Fatalf("blank field became a constructor parameter:\n%s", result.Text)
	}

	duplicate := source + "\nfunc NewOrder() {}\n"
	if _, err := GenerateGoCode(CodeGenRequest{Kind: "constructor", Text: duplicate, Line: covGoCodeLine(t, duplicate, "type Order")}); err == nil || !strings.Contains(err.Error(), "NewOrder already exists") {
		t.Fatalf("duplicate constructor error = %v", err)
	}
}

func TestCovGoMethodsOfMatchesGenericReceivers(t *testing.T) {
	const source = `package p

type Box[T any] struct{}
type Pair[A, B any] struct{}
type Other[T any] struct{}

func (b *Box[T]) Value() T { return b.value }
func (p Pair[A, B]) First() A { return p.first }
func (o *Other[T]) Skip() {}
func Function() {}
`
	file, err := parser.ParseFile(token.NewFileSet(), "", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	boxMethods := methodsOf(file, "Box")
	if len(boxMethods) != 1 || boxMethods[0].Name.Name != "Value" {
		t.Fatalf("Box methods = %v", boxMethods)
	}
	pairMethods := methodsOf(file, "Pair")
	if len(pairMethods) != 1 || pairMethods[0].Name.Name != "First" {
		t.Fatalf("Pair methods = %v", pairMethods)
	}
}

func TestCovGoGenerateGoCodeRejectsUnsupportedStructsAndAccessors(t *testing.T) {
	tests := []struct {
		name      string
		kind      string
		source    string
		needle    string
		wantError string
	}{
		{
			"generic struct",
			"getters",
			"package p\ntype Box[T any] struct{ value T }\n",
			"type Box",
			"generic structs are not supported",
		},
		{
			"exported fields only",
			"getters",
			"package p\ntype Public struct{ Name string }\n",
			"type Public",
			"no unexported field without an accessor",
		},
		{
			"no exported methods",
			"interface",
			"package p\ntype Hidden struct{}\nfunc (Hidden) hidden() {}\n",
			"type Hidden",
			"has no exported methods",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := GenerateGoCode(CodeGenRequest{Kind: test.kind, Text: test.source, Line: covGoCodeLine(t, test.source, test.needle)})
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("error = %v, want %q", err, test.wantError)
			}
		})
	}
}

func TestCovGoGenerateGoCodeSkipsExistingAccessors(t *testing.T) {
	const source = `package p

type Item struct {
	first int
	second int
}

func (*Item) First() int { return 0 }
`
	result, err := GenerateGoCode(CodeGenRequest{Kind: "getters", Text: source, Line: covGoCodeLine(t, source, "type Item")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Text, "func (i *Item) Second() int") {
		t.Fatalf("missing accessor not generated:\n%s", result.Text)
	}
	if strings.Contains(result.Text, "func (i *Item) First() int") {
		t.Fatalf("existing accessor generated twice:\n%s", result.Text)
	}
}

func TestCovGoGenerateGoCodeSelectsStructWithinGroup(t *testing.T) {
	const source = `package p

type (
	A struct{ valueA int }
	B struct{ valueB int }
)
`
	result, err := GenerateGoCode(CodeGenRequest{Kind: "getters", Text: source, Line: covGoCodeLine(t, source, "B struct")})
	if err != nil {
		t.Fatal(err)
	}
	if result.Symbol != "ValueB" || !strings.Contains(result.Text, "func (b *B) ValueB() int") {
		t.Fatalf("grouped struct result = %+v\n%s", result, result.Text)
	}
	if _, err := GenerateGoCode(CodeGenRequest{Kind: "getters", Text: source, Line: covGoCodeLine(t, source, "type (")}); err == nil || !strings.Contains(err.Error(), "place the cursor on a struct") {
		t.Fatalf("group header error = %v", err)
	}
}

func TestCovGoGenerateGoCodeHandlesUnnamedParametersAndFuzzLiterals(t *testing.T) {
	const source = `package p

func Convert(string, int, ...string) {}
func Blank(_ int) {}
func Probe(data []byte, flag bool, count int16) {}
func NoParams() {}
func Generic[T any](value T) {}
`
	benchmark, err := GenerateGoCode(CodeGenRequest{Kind: "benchmark", Text: source, Line: covGoCodeLine(t, source, "func Convert")})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"var arg0 string", "var arg1 int", "var arg2 []string", "Convert(arg0, arg1, arg2...)"} {
		if !strings.Contains(benchmark.TestText, want) {
			t.Errorf("benchmark misses %q:\n%s", want, benchmark.TestText)
		}
	}
	blank, err := GenerateGoCode(CodeGenRequest{Kind: "benchmark", Text: source, Line: covGoCodeLine(t, source, "func Blank")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(blank.TestText, "var arg0 int") || !strings.Contains(blank.TestText, "Blank(arg0)") {
		t.Fatalf("blank parameter not renamed:\n%s", blank.TestText)
	}
	fuzz, err := GenerateGoCode(CodeGenRequest{Kind: "fuzz", Text: source, Line: covGoCodeLine(t, source, "func Probe")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fuzz.TestText, "f.Add([]byte{}, false, int16(0))") {
		t.Fatalf("fuzz seeds =:\n%s", fuzz.TestText)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "", fuzz.TestText, 0); err != nil {
		t.Fatalf("generated fuzz test does not parse: %v\n%s", err, fuzz.TestText)
	}
	if _, err := GenerateGoCode(CodeGenRequest{Kind: "fuzz", Text: source, Line: covGoCodeLine(t, source, "func NoParams")}); err == nil || !strings.Contains(err.Error(), "needs a function with parameters") {
		t.Fatalf("parameterless fuzz error = %v", err)
	}
	if _, err := GenerateGoCode(CodeGenRequest{Kind: "benchmark", Text: source, Line: covGoCodeLine(t, source, "func Generic")}); err == nil || !strings.Contains(err.Error(), "generic functions are not supported") {
		t.Fatalf("generic function error = %v", err)
	}
}

func TestCovGoGenerateGoCodeFuzzesMethodWithReceiver(t *testing.T) {
	const source = `package p

type Box struct{}
func (Box) Parse(text string) {}
`
	result, err := GenerateGoCode(CodeGenRequest{Kind: "fuzz", Text: source, Line: covGoCodeLine(t, source, "func (Box) Parse")})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"func FuzzBox_Parse", "var receiver Box", "receiver.Parse(text)"} {
		if !strings.Contains(result.TestText, want) {
			t.Errorf("method fuzz test misses %q:\n%s", want, result.TestText)
		}
	}
}

func TestCovGoGenerateGoCodeAddsTestingImportToEachLayout(t *testing.T) {
	const source = "package p\n\nfunc Work(value string) {}\n"
	tests := []struct {
		name     string
		testText string
		want     string
	}{
		{
			"grouped import",
			"package p\n\nimport (\n\t\"fmt\"\n)\n\nvar _ = fmt.Sprint\n",
			"import (\n\t\"testing\"\n\t\"fmt\"",
		},
		{
			"no import",
			"package p\n\nvar Value = 1\n",
			"package p\n\nimport \"testing\"\n\nvar Value",
		},
		{
			"raw testing import",
			"package p\n\nimport `testing`\n",
			"import `testing`",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := GenerateGoCode(CodeGenRequest{Kind: "benchmark", Text: source, Line: covGoCodeLine(t, source, "func Work"), TestText: test.testText})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(result.TestText, test.want) {
				t.Fatalf("testing import not inserted as expected:\n%s", result.TestText)
			}
			if test.name == "raw testing import" && strings.Contains(result.TestText, "import \"testing\"") {
				t.Fatalf("raw testing import duplicated:\n%s", result.TestText)
			}
			if _, err := parser.ParseFile(token.NewFileSet(), "", result.TestText, 0); err != nil {
				t.Fatalf("generated test file does not parse: %v\n%s", err, result.TestText)
			}
		})
	}
}

func TestCovGoAddImportSkipsNonImportDeclarations(t *testing.T) {
	const text = "package p\n\nvar Value = 1\n"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", text, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := "package p\n\nimport \"testing\"\n\nvar Value = 1\n"
	if got := addImport(fset, file, text, "testing"); got != want {
		t.Fatalf("addImport = %q, want %q", got, want)
	}
}

func TestCovGoGenerateGoCodeRejectsInvalidTestFilesAndSnippets(t *testing.T) {
	const source = "package p\n\nfunc Work(value string) {}\n"
	if _, err := GenerateGoCode(CodeGenRequest{Kind: "benchmark", Text: source, Line: 3, TestText: "package p\nimport (\n"}); err == nil || !strings.Contains(err.Error(), "test file could not be parsed") {
		t.Fatalf("invalid test file error = %v", err)
	}
	if _, err := appendToTestFile("", "p", "func ("); err == nil || !strings.Contains(err.Error(), "invalid generated code") {
		t.Fatalf("invalid snippet error = %v", err)
	}
	if _, err := insertAfter("package p", 0, "func (", "X"); err == nil || !strings.Contains(err.Error(), "invalid generated code") {
		t.Fatalf("invalid insertion error = %v", err)
	}
}
