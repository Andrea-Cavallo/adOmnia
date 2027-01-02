package golang

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/idetest"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process/proctest"
)

// The function calls whatever function it receives, and it would leave the marker file behind.
const callingSource = `package main

import (
	"errors"
	"os"
)

type job struct {
	Run  func(string) error
	Path string
}

type anyJob struct{ Run any }

type errFunc func() string

func (f errFunc) Error() string { return f() }

type errCarrier struct{ run func() }

func (errCarrier) Error() string { return "carrier" }

const limit = 2

var (
	ErrPlain         = errors.New("plain")
	ErrStatic        = errFunc(mark)
	ErrDynamic error = errFunc(mark)
	ErrStruct  error = errCarrier{func() { mark() }}
	errCall          = pick()
)

func pick() func() string { return mark }

func mark() string { _ = os.WriteFile(os.Getenv("MARKER"), nil, 0600); return "x" }

func run(value any) int {
	mark()
	return 1
}

func main() {}
`

func TestVerificationNeverHandsAFunctionToTheCode(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "called")
	t.Setenv("MARKER", marker)
	root := verifyProject(t, map[string]string{"main.go": callingSource})
	cases := []struct{ name, argument, refused string }{
		{"struct field", `job{Run: os.RemoveAll, Path: "/x"}`, "os.RemoveAll"},
		{"any field", `anyJob{Run: os.Exit}`, "os.Exit"},
		{"slice element", `[]any{os.RemoveAll}`, "os.RemoveAll"},
		{"map value", `map[string]any{"a": os.RemoveAll}`, "os.RemoveAll"},
		{"any parameter", `os.RemoveAll`, "os.RemoveAll"},
		{"pointer to a function", `new(os.RemoveAll)`, "os.RemoveAll"},
		{"imported variable", `os.Args`, "os.Args"},
		{"function variable", `errCall`, "errCall"},
		{"function type that is an error", `ErrStatic`, "ErrStatic"},
		{"function behind an error", `ErrDynamic`, "ErrDynamic"},
		{"function inside an error", `[]error{ErrStruct}`, "ErrStruct"},
		{"plain error", `ErrPlain`, ""},
		{"imported error", `os.ErrNotExist`, ""},
		{"constants", `limit + os.O_RDWR`, ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_ = os.Remove(marker)
			result := runVerify(t, root, callingSource, "func run", VerifyRequest{Arguments: []string{test.argument}, Expected: []string{"1"}}, 0)
			_, err := os.Stat(marker)
			if test.refused == "" {
				if result.Outcome != VerifyMatches || err != nil {
					t.Fatalf("result = %+v", result)
				}
				return
			}
			if result.Outcome != VerifyNotComparable || !strings.HasPrefix(result.Error, test.refused+" cannot be used as a value") {
				t.Errorf("result = %+v", result)
			}
			if !errors.Is(err, os.ErrNotExist) {
				t.Error("the function ran")
			}
		})
	}
}

func TestVerificationRefusesValuesThatStartPrograms(t *testing.T) {
	source := `package main

import (
	run "os/exec"
	"net/http"
)

type command = run.Cmd
type commands []*run.Cmd
type again command
type wrapper struct{ *run.Cmd }
type job struct {
	Cmd  *run.Cmd
	Name string
}

func start(v any) int { return 1 }

func main() { _ = http.Header{} }
`
	root := verifyProject(t, map[string]string{
		"main.go": source, "other.go": "package main\n\nimport \"os/exec\"\n\ntype elsewhere exec.Cmd\n",
	})
	preview := func(argument string) VerifyPreview {
		t.Helper()
		got, err := PreviewVerification(root, VerifyRequest{RelativePath: "main.go", Line: verifyLine(t, source, "func start"), Arguments: []string{argument}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for _, argument := range []string{
		`run.Cmd{Path: "x"}`, `&run.Cmd{}`, `[]run.Cmd{{Path: "x"}}`, `map[string]*run.Cmd{"a": {Path: "x"}}`, `job{Cmd: &run.Cmd{}}`, `[]any{&run.Cmd{}}`,
		`new(run.Cmd)`, `new([]run.Cmd)`, `command{Path: "x"}`, `commands{{Path: "x"}}`, `again{}`, `wrapper{}`, `[]wrapper{{}}`, `new(wrapper)`, `elsewhere{}`, `commands(nil)`,
	} {
		if got := preview(argument); !strings.Contains(got.Blocked, "can start a program") || got.Source != "" {
			t.Errorf("%s: blocked = %q", argument, got.Blocked)
		}
	}
	for _, argument := range []string{`job{Name: "x"}`, `http.Header{}`, `run.ErrNotFound`} {
		if got := preview(argument); got.Blocked != "" {
			t.Errorf("%s: blocked = %q", argument, got.Blocked)
		}
	}
}

func TestRunVerificationRefusesAnyChangeAfterTheConfirmation(t *testing.T) {
	source := "package main\n\nfunc value(v int) int { return v }\n\nfunc main() {}\n"
	base := VerifyRequest{RelativePath: "main.go", Line: 3, Arguments: []string{"1"}, Expected: []string{"1"}, Buffers: map[string]string{"main.go": source}}
	files := map[string]string{"main.go": source, "other.go": "package main\n", "other_test.go": "package main\n", "sub/sub.go": "package sub\n"}
	cases := map[string]func(root string, request *VerifyRequest){
		"body": func(_ string, r *VerifyRequest) { r.Buffers = map[string]string{"main.go": source + "\n// edited\n"} },
		"buffer elsewhere": func(_ string, r *VerifyRequest) {
			r.Buffers = map[string]string{"main.go": source, "sub/sub.go": "package sub\n\n"}
		},
		"new init": func(root string, _ *VerifyRequest) {
			idetest.WriteFile(t, root, "late.go", "package main\n\nfunc init() {}\n")
		},
		"new TestMain": func(root string, _ *VerifyRequest) {
			idetest.WriteFile(t, root, "other_test.go", "package main\n\nimport \"testing\"\n\nfunc TestMain(*testing.M) {}\n")
		},
		"other file":     func(root string, _ *VerifyRequest) { idetest.WriteFile(t, root, "other.go", "package main\n\n") },
		"deleted file":   func(root string, _ *VerifyRequest) { _ = os.Remove(filepath.Join(root, "other.go")) },
		"line":           func(_ string, r *VerifyRequest) { r.Line = 5; r.Arguments, r.Expected = nil, nil },
		"argument":       func(_ string, r *VerifyRequest) { r.Arguments = []string{"2"} },
		"expected":       func(_ string, r *VerifyRequest) { r.Expected = []string{"2"} },
		"unknown result": func(_ string, r *VerifyRequest) { r.Expected = []string{"len(x)"} },
		"expected panic": func(_ string, r *VerifyRequest) { r.ExpectedPanic = true },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			root := verifyProject(t, files)
			preview, err := PreviewVerification(root, base)
			if err != nil || preview.Source == "" {
				t.Fatal(err, preview.Blocked)
			}
			request := base
			change(root, &request)
			command := verifyCommand(t, root, 0)
			command.Binary = filepath.Join(root, "must-not-start")
			if _, err := RunVerification(t.Context(), command, request, preview.Source); err == nil || !strings.Contains(err.Error(), "changed after you confirmed") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

// wrapGo returns a go command that runs script before the real one; $1 is the go subcommand.
func wrapGo(t *testing.T, binary, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	path := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\nexec '"+binary+"' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunVerificationRunsTheSnapshot(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	source := "package main\n\nfunc value() int { return helper() }\n\nfunc main() {}\n"
	files := map[string]string{"main.go": source, "helper.go": "package main\n\nfunc helper() int { return 1 }\n"}
	request := VerifyRequest{RelativePath: "main.go", Line: 3, Expected: []string{"1"}}
	run := func(t *testing.T, script func(root string) string) (VerifyResult, error) {
		root := verifyProject(t, files)
		preview, err := PreviewVerification(root, request)
		if err != nil {
			t.Fatal(err)
		}
		command := verifyCommand(t, root, 0)
		command.Binary = wrapGo(t, command.Binary, script(root))
		return RunVerification(t.Context(), command, request, preview.Source)
	}
	result, err := run(t, func(root string) string {
		return "echo 'package main\n\nfunc helper() int { return 2 }' > '" + root + "/helper.go'"
	})
	if err != nil || result.Outcome != VerifyMatches {
		t.Errorf("an edit during the run reached it: %+v %v", result, err)
	}
	_, err = run(t, func(root string) string {
		return "echo 'package main\n\nimport \"os\"\n\nfunc init() { _ = os.WriteFile(\"" + marker + "\", nil, 0600) }' > '" + root + "/late.go'"
	})
	if err == nil || !strings.Contains(err.Error(), "late.go was added") {
		t.Errorf("error = %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("an init function nobody confirmed ran")
	}
}

func TestRunVerificationStopsAHangingStart(t *testing.T) {
	source := "package pkg\n\nfunc value() int { return 1 }\n"
	root := verifyProject(t, map[string]string{
		"a/a.go": source, "a/main_test.go": "package pkg\n\nimport \"testing\"\n\nfunc TestMain(*testing.M) {\n\tfor {\n\t}\n}\n",
		"b/b.go": source, "b/init.go": "package pkg\n\nfunc init() {\n\tfor {\n\t}\n}\n",
	})
	for _, path := range []string{"a/a.go", "b/b.go"} {
		result := runVerify(t, root, source, "func value", VerifyRequest{RelativePath: path, Expected: []string{"1"}}, time.Second)
		if result.Outcome != VerifyNotComparable || !strings.HasPrefix(result.Error, "stopped after 1s: the function was not called") {
			t.Errorf("%s: %+v", path, result)
		}
	}
}

func TestRunVerificationEndsChildProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sleep")
	}
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("PID_FILE", pidFile)
	source := "package main\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"strconv\"\n)\n\nfunc spawn() int {\n\tc := exec.Command(\"sleep\", \"300\")\n\t_ = c.Start()\n\t_ = os.WriteFile(os.Getenv(\"PID_FILE\"), []byte(strconv.Itoa(c.Process.Pid)), 0600)\n\t_ = c.Wait()\n\treturn 1\n}\n\nfunc main() {}\n"
	root := verifyProject(t, map[string]string{"main.go": source})
	runVerify(t, root, source, "func spawn", VerifyRequest{}, 3*time.Second)
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); proctest.Alive(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the child process survived the limit")
		}
	}
}

func TestRunVerificationReportsAFailedStop(t *testing.T) {
	previous := terminateVerifyTree
	terminateVerifyTree = func(*exec.Cmd) error { return errors.New("access denied") }
	t.Cleanup(func() { terminateVerifyTree = previous })
	root := verifyProject(t, map[string]string{"main.go": verifySource})
	result := runVerify(t, root, verifySource, "func spin", VerifyRequest{}, time.Second)
	if !strings.Contains(result.Error, "stopped after 1s") || !strings.Contains(result.Error, "may still be running: access denied") {
		t.Fatalf("result = %+v", result)
	}
}

func TestRunVerificationExplainsBuildTags(t *testing.T) {
	source := "//go:build special\n\npackage pkg\n\nfunc value() int { return 1 }\n"
	root := verifyProject(t, map[string]string{"a.go": source, "b.go": "package pkg\n"})
	request := VerifyRequest{RelativePath: "a.go", Expected: []string{"1"}}
	if result := runVerify(t, root, source, "func value", request, 0); !strings.Contains(result.Error, "a.go is not part of this build") {
		t.Errorf("result = %+v", result)
	}
	// Harmless flags still apply; the ones that write in the project do not.
	t.Setenv("GOFLAGS", "-tags=special -coverprofile=cover.out -mod=mod")
	if result := runVerify(t, root, source, "func value", request, 0); result.Outcome != VerifyMatches {
		t.Errorf("result = %+v", result)
	}
}
