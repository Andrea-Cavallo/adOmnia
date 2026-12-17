package golang

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/langserver"
)

// moveTestModule writes a throwaway Go module and returns its directory, the go binary and an offline environment.
func moveTestModule(t *testing.T, files map[string]string) (string, string, []string) {
	t.Helper()
	goBinary, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not installed")
	}
	dir := t.TempDir()
	all := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n"}
	for name, content := range files {
		all[name] = content
	}
	for name, content := range all {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	environment := append(os.Environ(), "GOTOOLCHAIN=local", "GOFLAGS=-mod=mod", "GOWORK=off", "GOPROXY=off", "CGO_ENABLED=0")
	return dir, goBinary, environment
}

// lineOf returns the 1-based line holding needle.
func lineOf(t *testing.T, content, needle string) int {
	t.Helper()
	index := strings.Index(content, needle)
	if index < 0 {
		t.Fatalf("%q not found", needle)
	}
	return strings.Count(content[:index], "\n") + 1
}

func changeFile(t *testing.T, change langserver.WorkspaceChange, relative string) langserver.FileChange {
	t.Helper()
	for _, file := range change.Files {
		if file.RelativePath == relative {
			return file
		}
	}
	t.Fatalf("no change for %s in %+v", relative, change.Files)
	return langserver.FileChange{}
}

const moveSourceA = `package a

// Limit is used by the moved code.
const Limit = 3

// Helper is moved to another package.
func Helper(value int) int {
	return value * Limit
}

// Keep stays here.
func Keep() int { return 1 }
`

func TestMoveSymbolMovesFunctionToNewPackageAndRewritesUsers(t *testing.T) {
	dir, goBinary, environment := moveTestModule(t, map[string]string{
		"a/a.go": moveSourceA,
		"c/c.go": "package c\n\nimport \"example.com/m/a\"\n\nfunc Use() int { return a.Helper(2) + a.Keep() }\n",
	})
	change, err := MoveSymbol(MoveRequest{
		Root: dir, ModuleDir: dir, SourcePath: filepath.Join(dir, "a", "a.go"),
		Line: lineOf(t, moveSourceA, "func Helper"), Column: 6,
		TargetDirectory: filepath.Join(dir, "b"), GoBinary: goBinary, Environment: environment,
	})
	if err != nil {
		t.Fatalf("MoveSymbol: %v", err)
	}
	if change.Label != "Move Helper to example.com/m/b" {
		t.Fatalf("label = %q", change.Label)
	}
	created := changeFile(t, change, "b/helper.go")
	if !created.Created || len(created.Edits) != 0 {
		t.Fatalf("destination must be a new file without edits: %+v", created)
	}
	for _, want := range []string{"package b", "\"example.com/m/a\"", "// Helper is moved", "func Helper(value int) int", "a.Limit"} {
		if !strings.Contains(created.NewContent, want) {
			t.Fatalf("destination misses %q:\n%s", want, created.NewContent)
		}
	}
	source := changeFile(t, change, "a/a.go")
	if strings.Contains(source.NewContent, "func Helper") || !strings.Contains(source.NewContent, "func Keep") {
		t.Fatalf("source not rewritten:\n%s", source.NewContent)
	}
	if source.OriginalContent != moveSourceA || len(source.Edits) != 1 || source.Edits[0].Text != source.NewContent {
		t.Fatalf("source edit must replace the whole file: %+v", source.Edits)
	}
	user := changeFile(t, change, "c/c.go")
	for _, want := range []string{"b.Helper(2)", "a.Keep()", "\"example.com/m/b\""} {
		if !strings.Contains(user.NewContent, want) {
			t.Fatalf("user misses %q:\n%s", want, user.NewContent)
		}
	}
	// Nothing is written to disk.
	if data, _ := os.ReadFile(filepath.Join(dir, "a", "a.go")); string(data) != moveSourceA {
		t.Fatal("MoveSymbol must not write files")
	}
}

func TestMoveSymbolMovesTypeWithMethodsIntoExistingPackage(t *testing.T) {
	source := `package a

import (
	"example.com/m/b"
	str "strings"
)

type Point struct{ X, Y, z int }

func (p *Point) Sum() int { return p.X + p.Y + p.z + b.Base + len(str.Repeat("x", 1)) }

func Origin() Point { return Point{} }
`
	dir, goBinary, environment := moveTestModule(t, map[string]string{
		"a/a.go": source,
		"b/b.go": "package b\n\n// Base is a constant.\nconst Base = 1\n",
	})
	change, err := MoveSymbol(MoveRequest{
		Root: dir, ModuleDir: dir, SourcePath: filepath.Join(dir, "a", "a.go"),
		Line: lineOf(t, source, "type Point"), Column: 6,
		TargetDirectory: filepath.Join(dir, "b"), GoBinary: goBinary, Environment: environment,
	})
	if err != nil {
		t.Fatalf("MoveSymbol: %v", err)
	}
	// The method moves with its type (unexported field included), the b. qualifier disappears in b and the
	// renamed import keeps its local name.
	created := changeFile(t, change, "b/point.go")
	for _, want := range []string{"func (p *Point) Sum() int", "p.z", "str \"strings\""} {
		if !strings.Contains(created.NewContent, want) {
			t.Fatalf("destination misses %q:\n%s", want, created.NewContent)
		}
	}
	if strings.Contains(created.NewContent, "b.Base") {
		t.Fatalf("target qualifier not stripped:\n%s", created.NewContent)
	}
	rewritten := changeFile(t, change, "a/a.go")
	if !strings.Contains(rewritten.NewContent, "func Origin() b.Point { return b.Point{} }") || strings.Contains(rewritten.NewContent, "strings") {
		t.Fatalf("references not qualified or stale import kept:\n%s", rewritten.NewContent)
	}
}

func TestMoveSymbolRejectsInvalidMoves(t *testing.T) {
	source := `package a

import "fmt"

var (
	First  = 1
	Second = 2
)

var One, Two = 1, 2

func unexported() int { return 1 }

// Uses calls an unexported helper.
func Uses() int { return unexported() }

func hidden() int { return 2 }

func Caller() int { return hidden() }

type T struct{}

func (T) Method() {}

func Print() { fmt.Println(Caller()) }
`
	dir, goBinary, environment := moveTestModule(t, map[string]string{
		"a/a.go":        source,
		"b/b.go":        "package b\n\nfunc Print() {}\n",
		"main/main.go":  "package main\n\nfunc Main() {}\n\nfunc main() {}\n",
		"nested/go.mod": "module example.com/nested\n\ngo 1.22\n",
	})
	sourcePath := filepath.Join(dir, "a", "a.go")
	cases := []struct {
		name, needle, target, want string
		path                       string
	}{
		{"not a declaration", "import \"fmt\"", "c", "top-level declaration", ""},
		{"grouped", "First", "c", "part of a group", ""},
		{"several names", "var One", "c", "several names", ""},
		{"unexported use", "func Uses", "c", "not exported", ""},
		{"unexported still used", "func hidden", "c", "still used", ""},
		{"method", "func (T) Method", "c", "top-level declaration", ""},
		{"same package", "func Print", "a", "source package", ""},
		{"outside module", "func Print", "..", "same Go module", ""},
		{"nested module", "func Print", "nested", "same Go module", ""},
		{"already exists", "func Print", "b", "already exists", ""},
		{"into main", "func Print", "main", "main package cannot", ""},
		{"out of main", "func Main", "c", "Move to New File", filepath.Join(dir, "main", "main.go")},
		{"unknown file", "", "c", "not part of a package", filepath.Join(dir, "missing.go")},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			path, line := sourcePath, 1
			if test.path != "" {
				path = test.path
			}
			if test.needle != "" {
				content, _ := os.ReadFile(path)
				line = lineOf(t, string(content), test.needle)
			}
			target := filepath.Join(dir, test.target)
			if test.target == ".." {
				target = filepath.Dir(dir)
			}
			_, err := planMove(context.Background(), environment, dir, path, line, 2, target)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("err = %v, want %q", err, test.want)
			}
		})
	}
	_ = goBinary
}

func TestMoveSymbolRejectsImportCycleAndBrokenModule(t *testing.T) {
	source := "package a\n\nfunc Helper() int { return 1 }\n"
	dir, _, environment := moveTestModule(t, map[string]string{
		"a/a.go": source,
		"b/b.go": "package b\n\nimport \"example.com/m/c\"\n\nvar V = c.W\n",
		"c/c.go": "package c\n\nimport \"example.com/m/a\"\n\nvar W = a.Helper()\n",
	})
	_, err := planMove(context.Background(), environment, dir, filepath.Join(dir, "a", "a.go"), 3, 6, filepath.Join(dir, "b"))
	if err == nil || !strings.Contains(err.Error(), "import cycle") {
		t.Fatalf("err = %v, want import cycle", err)
	}

	broken, _, brokenEnv := moveTestModule(t, map[string]string{"a/a.go": "package a\n\nfunc F() { undefined() }\n"})
	if _, err := planMove(context.Background(), brokenEnv, broken, filepath.Join(broken, "a", "a.go"), 3, 6, filepath.Join(broken, "b")); err == nil || !strings.Contains(err.Error(), "does not compile") {
		t.Fatalf("err = %v, want compile error", err)
	}
}

func TestVerifyMoveReportsBrokenBuild(t *testing.T) {
	dir, goBinary, environment := moveTestModule(t, map[string]string{"a/a.go": "package a\n\nfunc F() int { return 1 }\n", "root.go": "package m\n"})
	// The root package is passed as ".", a directory outside the module is ignored.
	good := movePlan{files: []movedFile{{path: filepath.Join(dir, "a", "a.go"), content: "package a\n\nfunc F() int { return 2 }\n"}}, packages: []string{filepath.Join(dir, "a"), dir, filepath.Dir(dir)}}
	if err := verifyMove(context.Background(), goBinary, environment, dir, good); err != nil {
		t.Fatalf("valid overlay rejected: %v", err)
	}
	bad := movePlan{files: []movedFile{{path: filepath.Join(dir, "a", "a.go"), content: "package a\n\nfunc F() int { return missing }\n"}}, packages: []string{filepath.Join(dir, "a")}}
	if err := verifyMove(context.Background(), goBinary, environment, dir, bad); err == nil || !strings.Contains(err.Error(), "break the build") {
		t.Fatalf("err = %v, want build failure", err)
	}
}

func TestFixImportsAddsRenamesAndPrunes(t *testing.T) {
	source := "package p\n\nimport (\n\t\"strings\"\n\t_ \"embed\"\n)\n\nvar X = fmt.Sprint(y.Z)\n"
	got, err := fixImports(source, map[string]string{"fmt": "", "example.com/x": "y", "example.com/same": "same"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\"fmt\"", "y \"example.com/x\"", "_ \"embed\""} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\"strings\"") || strings.Contains(got, "example.com/same") {
		t.Fatalf("unused imports kept:\n%s", got)
	}
	if _, err := fixImports("not go", nil); err == nil {
		t.Fatal("invalid source must fail")
	}
}

func TestMoveTextHelpers(t *testing.T) {
	text := "ab\nçd€x\n"
	offsets := []struct{ line, column, want int }{{1, 1, 0}, {1, 3, 2}, {2, 1, 3}, {2, 2, 5}, {2, 4, 9}, {2, 99, 10}}
	for _, test := range offsets {
		got, err := byteOffsetAt(text, test.line, test.column)
		if err != nil || got != test.want {
			t.Fatalf("byteOffsetAt(%d,%d) = %d, %v; want %d", test.line, test.column, got, err, test.want)
		}
	}
	if _, err := byteOffsetAt(text, 0, 1); err == nil {
		t.Fatal("line 0 must fail")
	}
	if _, err := byteOffsetAt(text, 5, 1); err == nil {
		t.Fatal("line past the end must fail")
	}

	names := map[string]string{"HTTPServer": "http_server", "parseURL": "parse_url", "Simple": "simple", "x": "x"}
	for input, want := range names {
		if got := snakeCase(input); got != want {
			t.Fatalf("snakeCase(%q) = %q, want %q", input, got, want)
		}
	}
	dirs := map[string]string{"/p/My-Pkg": "mypkg", "/p/9lives": "pkg9lives", "/p/---": "pkg"}
	for input, want := range dirs {
		if got := packageNameForDir(input); got != want {
			t.Fatalf("packageNameForDir(%q) = %q, want %q", input, got, want)
		}
	}

	if got, err := applyByteEdits("hello world", []byteEdit{{0, 5, "bye"}, {6, 11, "all"}}); err != nil || got != "bye all" {
		t.Fatalf("applyByteEdits = %q, %v", got, err)
	}
	if _, err := applyByteEdits("abc", []byteEdit{{0, 2, ""}, {1, 3, ""}}); err == nil {
		t.Fatal("overlapping edits must fail")
	}
	if _, err := applyByteEdits("abc", []byteEdit{{2, 9, ""}}); err == nil {
		t.Fatal("out of range edit must fail")
	}
	if got := extendOverNewlines([]byte("x\r\n\ny"), 1); got != 4 {
		t.Fatalf("extendOverNewlines = %d", got)
	}
	if got := firstN([]string{"a", "b", "c"}, 2); len(got) != 2 {
		t.Fatalf("firstN = %v", got)
	}
	if got := appendUnique([]string{"a"}, "a"); len(got) != 1 {
		t.Fatalf("appendUnique duplicated: %v", got)
	}

	env := WithGoFirstInPath([]string{"HOME=/h", "Path=/usr/bin"}, filepath.Join("sdk", "bin", "go"))
	if env[1] != "Path="+filepath.Join("sdk", "bin")+string(os.PathListSeparator)+"/usr/bin" {
		t.Fatalf("PATH not prefixed: %v", env)
	}
	if env := WithGoFirstInPath(nil, filepath.Join("sdk", "go")); len(env) != 1 || env[0] != "PATH=sdk" {
		t.Fatalf("PATH not added: %v", env)
	}

	dir := t.TempDir()
	if HasGoFiles(dir) || HasGoFiles(filepath.Join(dir, "missing")) {
		t.Fatal("empty or missing directory has no Go files")
	}
	nested := filepath.Join(dir, "inner", "deep")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if hasNestedModule(dir, nested) {
		t.Fatal("no nested module yet")
	}
	if err := os.WriteFile(filepath.Join(dir, "inner", "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasNestedModule(dir, nested) {
		t.Fatal("nested module not detected")
	}
}

func TestMoveSymbolAppendsToExistingDestinationFile(t *testing.T) {
	dir, _, environment := moveTestModule(t, map[string]string{
		"a/a.go":      "package a\n\nimport \"strings\"\n\n// Helper is moved.\nfunc Helper() string { return strings.ToUpper(\"x\") }\n",
		"b/helper.go": "package b\n\n// Other already lives here.\nfunc Other() int { return 1 }\n",
	})
	plan, err := planMove(context.Background(), environment, dir, filepath.Join(dir, "a", "a.go"), 6, 6, filepath.Join(dir, "b"))
	if err != nil {
		t.Fatalf("planMove: %v", err)
	}
	destination := filepath.Join(dir, "b", "helper.go")
	for _, file := range plan.files {
		if file.path != destination {
			continue
		}
		if file.created || !strings.Contains(file.content, "func Other() int") || !strings.Contains(file.content, "func Helper() string") || !strings.Contains(file.content, "\"strings\"") {
			t.Fatalf("destination not extended:\n%s", file.content)
		}
		return
	}
	t.Fatalf("destination missing from plan: %+v", plan.files)
}
