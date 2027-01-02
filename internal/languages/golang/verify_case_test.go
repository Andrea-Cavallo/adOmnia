package golang

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/idetest"
)

func verifyProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if files["go.mod"] == "" {
		idetest.WriteFile(t, root, "go.mod", "module example.com/orders\n\ngo 1.21\n")
	}
	for name, text := range files {
		idetest.WriteFile(t, root, name, text)
	}
	return root
}

func verifyLine(t *testing.T, source, needle string) int {
	t.Helper()
	line, _ := idetest.PositionOf(t, source, needle, 0)
	return line
}

const expressionPackage = `package orders

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
	clock "example.com/time"
)

type order struct { Qty int; Items map[string]int; Next *order }
type money int
type lookup map[any]int
type price float64

const limit = 3

var fallback order

var action = helper

var errStock = errors.New("stock")

var errPlain error

func price(v float64) float64 { return v }
func helper() int { return 1 }

var _ = []any{os.Args, exec.Command, time.Second, clock.Now}
`

func TestVerifyExpressionAllowlist(t *testing.T) {
	root := verifyProject(t, map[string]string{
		"a.go": expressionPackage,
		// The same name is a type in one file and a function in another: build tags pick one.
		"b_windows.go": "package orders\n\ntype level int\n",
		"b_linux.go":   "package orders\n\nfunc level(v int) int { return v }\n",
		"c_test.go":    "package orders\n\nfunc int64(v int) int { return v }\n",
	})
	plan, _, err := planVerification(root, VerifyRequest{RelativePath: "a.go", Line: verifyLine(t, expressionPackage, "func helper")})
	if err != nil {
		t.Fatal(err)
	}
	accepted := []string{
		`5`, `-1`, `"a"`, `'x'`, `nil`, `true`, `limit`, `errStock`, `errPlain`, `io.EOF`, `time.UTC`, `os.ErrNotExist`, `(1 + 2) * 3`, `!true`, `1 << 3`,
		`[]string{"a"}`, `map[string]int{"a": 1}`, `&order{Qty: 5}`, `order{Items: map[string]int{"a": 1}, Next: &order{}}`,
		`[]order{{Qty: 1}, {Qty: 2}}`, `[...]int{1, 2}`, `[limit]int{}`, `[]*order{nil}`, `map[string]struct{}{"a": {}}`, `map[string]interface{}{"a": 1}`,
		`5 * time.Second`, `time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)`, `errors.New("x")`, `context.Background()`, `context.TODO()`,
		`money(5)`, `float64(1)`, `[]byte("a")`, `string("a")`, `new(int)`, `new(order)`, `new(5)`, `clock.Time{}`,
	}
	for _, text := range accepted {
		if _, err := plan.scope.checkExpression(text); err != nil {
			t.Errorf("%s refused: %v", text, err)
		}
	}
	rejected := []string{
		`os.Exit(1)`, `func() int { return 1 }()`, `func() {}`, `exec.Command("x")`, `<-ch`, `panic("x")`, `1); os.Exit(1`, ``, `helper()`, `helper`,
		`price(5)`, `level(5)`, `int64(5)`, `limit(5)`, `unknown(5)`, `clock.Date(1)`, `time.Now()`, `(time.Now)()`, `time.Duration(5)`,
		`[helper()]int{}`, `[len("a")]int{}`, `[]string{os.Getenv("X")}`, `map[string]int{helper(): 1}`, `order{Qty: helper()}`, `&order{Next: &order{Qty: helper()}}`,
		`new(helper())`, `money(helper())`, `[]byte(helper())`, `-helper()`, `1 + helper()`, `errors.New(os.Getenv("X"))`, `[]helper{}`, `[]money(nil)`,
		`fallback`, `action`, `&action`, `new(action)`, `order{Qty: action}`, `map[any]int{action: 1}`, `lookup{action: 1}`, `[]any{action}`, `[]lookup{{action: 1}}`, `&fallback`, `*new(int)`, `fallback.Qty`, `[]int{1}[0]`, `[]int{1}[helper():]`, `any(1).(int)`, `order{}.Next.Run()`, `[]func(){}`, `chan int(nil)`, `make([]int, 5)`,
		`1 == 1`, `struct{ A [1]func() }{}`, `adomniaVerifyGot0`, `order{Qty: adomniaVerifyGot0}`, `map[int]int{adomniaVerifyGot0: 1}`, `[]int{1, 2}...`, "1\nos.Exit(1)",
		`"` + strings.Repeat("a", maxVerifyExpressionBytes) + `"`,
	}
	for _, text := range rejected {
		if value, err := plan.scope.checkExpression(text); err == nil {
			t.Errorf("%s accepted as %s", text, value.text)
		}
	}
	// A comment cannot swallow the code generated after the value.
	if value, err := plan.scope.checkExpression("5 // )"); err == nil && value.text != "5" {
		t.Errorf("comment kept: %q", value.text)
	}
	if _, err := plan.scope.checkExpression(`[]string{os.Getenv("X")}`); !strings.Contains(err.Error(), `os.Getenv("X")`) {
		t.Errorf("the refusal does not show the offending text: %v", err)
	}
}

func TestVerifyPackageMayShadowStandardNames(t *testing.T) {
	source := "package orders\n\nimport \"github.com/pkg/errors\"\n\nvar time, nothing = 1, errors.New(\"\")\n\nfunc new(v int) int { return v }\n\nfunc run() {}\n"
	root := verifyProject(t, map[string]string{"a.go": source})
	plan, _, err := planVerification(root, VerifyRequest{RelativePath: "a.go", Line: 9})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{`errors.New("x")`, `new(5)`, `time.Date(1, 1, 1, 1, 1, 1, 1, nil)`, `time.UTC`} {
		if _, err := plan.scope.checkExpression(text); err == nil {
			t.Errorf("%s accepted although the package gives the name another meaning", text)
		}
	}
}

func TestPreviewVerificationBlocks(t *testing.T) {
	source := `package orders

type callback func()
type box[T any] struct{ v T }

func generic[T any](v T) {}
func (b box[T]) get() T { return b.v }
func wait(done chan int) {}
func each(run callback) {}
func add(qty, _ int) int { return qty }
func init() {}

type ints []int
type point struct{}

func sum(v ...int) int { return len(v) }
`
	root := verifyProject(t, map[string]string{
		"a.go": source, "cgo.go": "package orders\n\nimport \"C\"\n\nfunc native() {}\n", "notes.txt": "x",
		"main_test.go": "package orders_test\n\nimport \"testing\"\n\nfunc TestMain(m *testing.M) {}\n",
	})
	cases := []struct {
		name, path, function, blocked string
		request                       VerifyRequest
	}{
		{"generic function", "a.go", "func generic", "generic", VerifyRequest{Arguments: []string{"1"}}},
		{"generic receiver", "a.go", "func (b box", "generic", VerifyRequest{Receiver: "box[int]{}"}},
		{"channel", "a.go", "func wait", `parameter "done" is a channel`, VerifyRequest{Arguments: []string{"nil"}}},
		{"named function type", "a.go", "func each", `parameter "run" is a function`, VerifyRequest{Arguments: []string{"nil"}}},
		{"missing value", "a.go", "func add", `parameter "qty" has no value`, VerifyRequest{Arguments: []string{" ", "1"}}},
		{"missing unnamed value", "a.go", "func add", "parameter 2 has no value", VerifyRequest{Arguments: []string{"1"}}},
		{"refused value", "a.go", "func add", `parameter "qty": panic("x")`, VerifyRequest{Arguments: []string{`panic("x")`, "1"}}},
		{"refused expectation is only unknown", "a.go", "func add", "", VerifyRequest{Arguments: []string{"1", "1"}, Expected: []string{"add(1, 1)"}}},
		{"variadic value", "a.go", "func sum", `parameter "v" is variadic: write one slice, for example []int{5}`, VerifyRequest{Arguments: []string{"5"}}},
		{"variadic struct", "a.go", "func sum", "is variadic", VerifyRequest{Arguments: []string{"point{}"}}},
		{"variadic slice", "a.go", "func sum", "", VerifyRequest{Arguments: []string{"[]int{5}"}}},
		{"variadic named slice", "a.go", "func sum", "", VerifyRequest{Arguments: []string{"ints{5}"}}},
		{"variadic nil", "a.go", "func sum", "", VerifyRequest{Arguments: []string{"nil"}}},
		{"init", "a.go", "func init", "init cannot be called", VerifyRequest{}},
		{"cgo", "cgo.go", "", "cgo", VerifyRequest{Line: 5}},
		{"not Go", "notes.txt", "", "only Go", VerifyRequest{Line: 1}},
		{"allowed", "a.go", "func add", "", VerifyRequest{Arguments: []string{"1", "2"}}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			test.request.RelativePath = test.path
			if test.function != "" {
				test.request.Line = verifyLine(t, source, test.function)
			}
			preview, err := PreviewVerification(root, test.request)
			if err != nil {
				t.Fatal(err)
			}
			if (test.blocked == "") != (preview.Blocked == "") || !strings.Contains(preview.Blocked, test.blocked) {
				t.Fatalf("blocked = %q, want %q", preview.Blocked, test.blocked)
			}
			if (preview.Source == "") != (test.blocked != "") {
				t.Fatalf("source = %q", preview.Source)
			}
			if test.blocked == "" && !preview.HasTestMain {
				t.Fatal("the TestMain of the external test package was not reported")
			}
		})
	}
}

func TestVerifyPathsStayInsideTheProject(t *testing.T) {
	root := verifyProject(t, map[string]string{"a.go": "package orders\n\nfunc run() {}\n"})
	outside := t.TempDir()
	idetest.WriteFile(t, outside, "b.go", "package b\n\nfunc run() {}\n")
	paths := []string{"../b.go", filepath.Join(outside, "b.go"), ""}
	if os.Symlink(outside, filepath.Join(root, "link")) == nil {
		paths = append(paths, "link/b.go")
	}
	if os.Symlink(filepath.Join(outside, "b.go"), filepath.Join(root, "linked.go")) == nil {
		paths = append(paths, "linked.go")
	}
	for _, path := range paths {
		if _, err := PreviewVerification(root, VerifyRequest{RelativePath: path, Line: 3}); err == nil {
			t.Errorf("target %q accepted", path)
		}
		request := VerifyRequest{RelativePath: "a.go", Line: 3, Buffers: map[string]string{path: "package b\n"}}
		if _, err := PreviewVerification(root, request); err == nil {
			t.Errorf("buffer %q accepted", path)
		}
	}
	request := VerifyRequest{RelativePath: "a.go", Line: 3, Buffers: map[string]string{"go.mod": "module x\n"}}
	if _, err := PreviewVerification(root, request); err == nil {
		t.Error("a buffer that is not Go was accepted")
	}
}

func listFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		files = append(files, path+" "+info.ModTime().String())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	return files
}

func TestSafeBuildFlags(t *testing.T) {
	flags := `-mod=mod -tags=a,b "-ldflags=-s -w" -coverprofile=c.out --o=x '-mod=vendor' -cpuprofile=p -exec=sh go: -trimpath`
	if got, want := safeBuildFlags(flags), `-vet=off -tags=a,b "-ldflags=-s -w" '-mod=vendor' -trimpath`; got != want {
		t.Fatalf("flags = %s, want %s", got, want)
	}
}
