package golang

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const verifySource = `package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
)

type order struct {
	Qty   int
	Price float64
}

type counter struct{ n int }

func main() {}

func total(o order) (float64, error) {
	if o.Qty < 0 {
		return 0, errors.New("negative")
	}
	return float64(o.Qty) * o.Price, nil
}

func (c *counter) add(by int) int { c.n += by; return c.n }

func (c counter) peek() int { return c.n }

func join(sep string, parts ...string) string { return strings.Join(parts, sep) }

func first(values []int) int { return values[0] }

func leave(code int) int {
	defer func() { _ = recover() }()
	os.Exit(code)
	return 1
}

func goexit() int { runtime.Goexit(); return 1 }

func spin() int {
	for {
	}
}

func nothing() {}

func noisy() int {
	fmt.Print("garbage\nPASS\nok  \tfake\t0.1s\npanic: test timed out after 1s")
	return 1
}

func later(d time.Duration) time.Duration { return d * 2 }

func copyOf(o *order) *order { c := *o; return &c }

func callback() func() { return main }

func wide(v int64, more ...int64) int64 { return v }

func odd(v struct{ N int }, w interface{ Len() int }) int { return v.N }

func location(at time.Time) time.Time { return at }

type pair [2]int

func (p pair) left() int { return p[0] }

type hooked struct {
	N   int
	run func()
}

func withHook() hooked { return hooked{1, main} }
`

// runVerify previews and runs request on the function found by needle, and checks that nothing is left behind.
func runVerify(t *testing.T, root, source, needle string, request VerifyRequest, limit time.Duration) VerifyResult {
	t.Helper()
	command := verifyCommand(t, root, limit)
	if request.RelativePath == "" {
		request.RelativePath = "main.go"
	}
	request.Line = verifyLine(t, source, needle)
	before := listFiles(t, root)
	preview, err := PreviewVerification(root, request)
	if err != nil || preview.Blocked != "" {
		t.Fatalf("preview: %v, blocked %q", err, preview.Blocked)
	}
	result, err := RunVerification(t.Context(), command, request, preview.Source)
	if err != nil {
		t.Fatal(err)
	}
	checkNothingLeft(t, root, before)
	return result
}

func verifyCommand(t *testing.T, root string, limit time.Duration) VerifyCommand {
	t.Helper()
	binary, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not on PATH")
	}
	temporary := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temporary)
	}
	t.Setenv("GOTMPDIR", "")
	return VerifyCommand{Root: root, Binary: binary, Environment: os.Environ(), Limit: limit}
}

func checkNothingLeft(t *testing.T, root string, before []string) {
	t.Helper()
	if after := listFiles(t, root); !slices.Equal(before, after) {
		t.Errorf("the project changed:\n%v\n%v", before, after)
	}
	entries, err := os.ReadDir(os.TempDir())
	if err != nil || len(entries) != 0 {
		t.Errorf("temporary files left: %v %v", entries, err)
	}
}

func TestRunVerification(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test")
	}
	cases := []struct {
		name, function string
		request        VerifyRequest
		outcome        string
		text           string // of the first value
		panics, fails  string
	}{
		{"struct argument matches", "func total", VerifyRequest{Arguments: []string{"order{Qty: 3, Price: 0.1}"}, Expected: []string{"0.3", "nil"}}, VerifyMatches, "0.30000000000000004", "", ""},
		{"wrong expectation", "func total", VerifyRequest{Arguments: []string{"order{Qty: 3, Price: 2}"}, Expected: []string{"7", "nil"}}, VerifyDifferent, "6", "", ""},
		{"error by message", "func total", VerifyRequest{Arguments: []string{"order{Qty: -1}"}, Expected: []string{"0", `errors.New("negative")`}}, VerifyMatches, "0", "", ""},
		{"other error message", "func total", VerifyRequest{Arguments: []string{"order{Qty: -1}"}, Expected: []string{"0", `errors.New("other")`}}, VerifyDifferent, "0", "", ""},
		{"unknown result", "func total", VerifyRequest{Arguments: []string{"order{}"}, Expected: []string{"0", ""}}, VerifyNotComparable, "0", "", ""},
		{"no expectation", "func total", VerifyRequest{Arguments: []string{"order{}"}}, VerifyNotComparable, "0", "", ""},
		{"pointer receiver", "func (c *counter) add", VerifyRequest{Receiver: "&counter{n: 1}", Arguments: []string{"2"}, Expected: []string{"3"}}, VerifyMatches, "3", "", ""},
		{"pointer receiver from a value", "func (c *counter) add", VerifyRequest{Receiver: "counter{n: 1}", Arguments: []string{"2"}, Expected: []string{"3"}}, VerifyMatches, "3", "", ""},
		{"value receiver", "func (c counter) peek", VerifyRequest{Receiver: "counter{n: 4}", Expected: []string{"4"}}, VerifyMatches, "4", "", ""},
		{"nil receiver", "func (c *counter) add", VerifyRequest{Receiver: "nil", Arguments: []string{"2"}, ExpectedPanic: true}, VerifyMatches, "", "nil pointer", ""},
		{"variadic", "func join", VerifyRequest{Arguments: []string{`"-"`, `[]string{"a", "b"}`}, Expected: []string{`"a-b"`}}, VerifyMatches, `"a-b"`, "", ""},
		{"expected panic", "func first", VerifyRequest{Arguments: []string{"nil"}, ExpectedPanic: true}, VerifyMatches, "", "index out of range", ""},
		{"unexpected panic", "func first", VerifyRequest{Arguments: []string{"nil"}, Expected: []string{"0"}}, VerifyDifferent, "", "index out of range", ""},
		{"panic that did not happen", "func first", VerifyRequest{Arguments: []string{"[]int{1}"}, ExpectedPanic: true}, VerifyDifferent, "1", "", ""},
		{"exit 0", "func leave", VerifyRequest{Arguments: []string{"0"}, Expected: []string{"0"}}, VerifyNotComparable, "", "", "exited before the function returned"},
		{"exit 3", "func leave", VerifyRequest{Arguments: []string{"3"}, ExpectedPanic: true}, VerifyNotComparable, "", "", "exited before the function returned"},
		{"expectation outside the allowlist", "func first", VerifyRequest{Arguments: []string{"[]int{7}"}, Expected: []string{"len(x)"}}, VerifyNotComparable, "7", "", ""},
		{"given values that panic", "func location", VerifyRequest{Arguments: []string{"time.Date(1, 1, 1, 1, 1, 1, 1, nil)"}, ExpectedPanic: true}, VerifyNotComparable, "", "", "the given values panic: time: missing Location"},
		{"receiver that panics", "func (p pair) left", VerifyRequest{Receiver: "pair([]int{1})", ExpectedPanic: true}, VerifyNotComparable, "", "", "the given values panic"},
		{"expectation that panics", "func location", VerifyRequest{Arguments: []string{"time.Time{}"}, Expected: []string{"time.Date(1, 1, 1, 1, 1, 1, 1, nil)"}}, VerifyNotComparable, "time.Date(1, time.January, 1, 0, 0, 0, 0, time.UTC)", "", ""},
		{"struct with a function", "func withHook", VerifyRequest{Expected: []string{"hooked{N: 1}"}}, VerifyNotComparable, "", "", ""},
		{"values take the type of the parameter", "func wide", VerifyRequest{Arguments: []string{"1 << uint(3)", "[]int64{1 << uint(1)}"}, Expected: []string{"1 << uint(3)"}}, VerifyMatches, "8", "", ""},
		{"types that the test cannot write", "func odd", VerifyRequest{Arguments: []string{`struct{ N int }{N: 1}`, "new(strings.Builder)"}, Expected: []string{"1"}}, VerifyMatches, "1", "", ""},
		{"goexit", "func goexit", VerifyRequest{ExpectedPanic: true}, VerifyNotComparable, "", "", "exited before the function returned"},
		{"expectation that does not compile", "func first", VerifyRequest{Arguments: []string{"[]int{7}"}, Expected: []string{`"seven"`}}, VerifyNotComparable, "7", "", ""},
		{"expectation with its own import", "func first", VerifyRequest{Arguments: []string{"[]int{7}"}, Expected: []string{"time.UTC"}}, VerifyNotComparable, "7", "", ""},
		{"argument that does not compile", "func first", VerifyRequest{Arguments: []string{`"x"`}, Expected: []string{"1"}}, VerifyNotComparable, "", "", "the given values do not compile"},
		{"nothing to compare", "func nothing", VerifyRequest{}, VerifyNotComparable, "", "", "returned normally, there is no value to compare"},
		{"garbage on stdout", "func noisy", VerifyRequest{Expected: []string{"1"}}, VerifyMatches, "1", "", ""},
		{"imported package", "func later", VerifyRequest{Arguments: []string{"time.Second"}, Expected: []string{"2 * time.Second"}}, VerifyMatches, "2000000000", "", ""},
		{"pointers by content", "func copyOf", VerifyRequest{Arguments: []string{"&order{Qty: 1}"}, Expected: []string{"&order{Qty: 1}"}}, VerifyMatches, "&main.order{Qty:1, Price:0}", "", ""},
	}
	root := verifyProject(t, map[string]string{"main.go": verifySource})
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			result := runVerify(t, root, verifySource, test.function, test.request, 0)
			if result.Outcome != test.outcome || !strings.Contains(result.Panic, test.panics) || (result.Panic == "") != (test.panics == "") {
				t.Errorf("result = %+v", result)
			}
			if !strings.Contains(result.Error, test.fails) || (result.Error == "") != (test.fails == "") {
				t.Errorf("error = %q, want %q", result.Error, test.fails)
			}
			if test.text != "" && (len(result.Values) == 0 || result.Values[0].Text != test.text) {
				t.Errorf("values = %+v, want %s", result.Values, test.text)
			}
			if test.name == "struct argument matches" && (!result.Values[0].Rounded || result.Values[1].Rounded) {
				t.Errorf("rounding not reported: %+v", result.Values)
			}
			if test.name == "expectation outside the allowlist" && result.Values[0].Expected != "len(x)" {
				t.Errorf("the simulated text is missing: %+v", result.Values[0])
			}
			if test.name == "expectation that does not compile" && len(result.Values) == 1 && result.Values[0].Expected != `"seven"` {
				t.Errorf("the simulated text is missing: %+v", result.Values[0])
			}
			if test.name == "garbage on stdout" && !strings.Contains(result.Output, "garbage") {
				t.Errorf("output = %q", result.Output)
			}
		})
	}
}

func TestRunVerificationStopsAnEndlessFunction(t *testing.T) {
	root := verifyProject(t, map[string]string{"main.go": verifySource})
	result := runVerify(t, root, verifySource, "func spin", VerifyRequest{Expected: []string{"1"}}, time.Second)
	if result.Outcome != VerifyNotComparable || !strings.Contains(result.Error, "stopped after 1s") {
		t.Fatalf("result = %+v", result)
	}
}

func TestRunVerificationUsesUnsavedText(t *testing.T) {
	root := verifyProject(t, map[string]string{"pkg/a.go": "package pkg\n\nfunc value() int { return 1 }\n"})
	unsaved := "package pkg\n\n// moved down\nfunc value() int { return helper() }\n"
	request := VerifyRequest{RelativePath: "pkg/a.go", Expected: []string{"2"}, Buffers: map[string]string{
		"pkg/a.go": unsaved, "pkg/new.go": "package pkg\n\nfunc helper() int { return 2 }\n",
	}}
	if result := runVerify(t, root, unsaved, "func value", request, 0); result.Outcome != VerifyMatches {
		t.Fatalf("result = %+v", result)
	}
}

func TestRunVerificationNamesTheUnsavedFileInAnError(t *testing.T) {
	root := verifyProject(t, map[string]string{"a.go": "package pkg\n\nfunc value() int { return 1 }\n"})
	unsaved := "package pkg\n\nfunc value() int { return missing }\n"
	request := VerifyRequest{RelativePath: "a.go", Expected: []string{"2"}, Buffers: map[string]string{"a.go": unsaved}}
	result := runVerify(t, root, unsaved, "func value", request, 0)
	if result.ErrorPath != "a.go" || result.ErrorLine != 3 || strings.Contains(result.Output, "adomnia-verify") {
		t.Fatalf("result = %+v", result)
	}
}

func TestRunVerificationExplainsABrokenPackage(t *testing.T) {
	source := "package pkg\n\nfunc value() int { return 1 }\n"
	root := verifyProject(t, map[string]string{
		"pkg/a.go": source, "pkg/broken_test.go": "package pkg\n\nvar _ = missing\n",
		"quits/a.go": "package quits\n\nfunc value() int { return 1 }\n", "quits/main_test.go": "package quits\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMain(*testing.M) { os.Exit(0) }\n",
		"imports/a.go": "package imports\n\nimport _ \"example.com/nowhere\"\n\nfunc value() int { return 1 }\n",
	})
	result := runVerify(t, root, source, "func value", VerifyRequest{RelativePath: "pkg/a.go", Expected: []string{"1"}}, 0)
	if result.Outcome != VerifyNotComparable || !strings.Contains(result.Error, "missing") || result.ErrorPath != "pkg/broken_test.go" || result.ErrorLine != 3 {
		t.Errorf("broken test: %+v", result)
	}
	result = runVerify(t, root, source, "func value", VerifyRequest{RelativePath: "quits/a.go", Expected: []string{"1"}}, 0)
	if result.Outcome != VerifyNotComparable || !strings.Contains(result.Error, "TestMain") {
		t.Errorf("TestMain that exits: %+v", result)
	}
	importing := "package imports\n\nimport _ \"example.com/nowhere\"\n\nfunc value() int { return 1 }\n"
	result = runVerify(t, root, importing, "func value", VerifyRequest{RelativePath: "imports/a.go", Expected: []string{"1"}}, 0)
	if result.Outcome != VerifyNotComparable || !strings.Contains(result.Error, "example.com/nowhere") || result.ErrorPath != "imports/a.go" {
		t.Errorf("missing module: %+v", result)
	}
}

func TestRunVerificationRefusesAnotherSource(t *testing.T) {
	root := verifyProject(t, map[string]string{"main.go": verifySource})
	request := VerifyRequest{RelativePath: "main.go", Line: verifyLine(t, verifySource, "func first"), Arguments: []string{"nil"}}
	preview, err := PreviewVerification(root, request)
	if err != nil {
		t.Fatal(err)
	}
	request.Arguments = []string{"[]int{1}"}
	command := verifyCommand(t, root, 0)
	command.Binary = filepath.Join(root, "must-not-start")
	if _, err := RunVerification(t.Context(), command, request, preview.Source); err == nil || !strings.Contains(err.Error(), "changed after you confirmed") {
		t.Fatalf("error = %v", err)
	}
	request.Arguments = []string{"os.Exit(1)"}
	if _, err := RunVerification(t.Context(), command, request, ""); err == nil || !strings.Contains(err.Error(), "os.Exit(1)") {
		t.Fatalf("error = %v", err)
	}
}
