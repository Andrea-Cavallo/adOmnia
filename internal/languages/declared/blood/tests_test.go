package blood

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

func bloodResults(t *testing.T, line string) []idetesting.TestResult {
	t.Helper()
	parser := &bloodParser{}
	parser.Parse([]byte(line))
	return treeFromEvents(t, parser.Finish())
}

func TestBloodReportBecomesTheTestTree(t *testing.T) {
	results := bloodResults(t, `{"ok":false,"choices":[`+
		`{"name":"hello.greets","refusal":"","cached":true,"observation":{"stop":"Complete"}},`+
		`{"name":"hello.fails","refusal":"","observation":{"stop":"Failed","detail":"blood failure: assert failed in hello:hello.fails (main.blood:17)\n2 != 3\n"}},`+
		`{"name":"hello.broken","refusal":"[check] rejected untyped_literal\n  --> src/a.blood:16:12","observation":null},`+
		`{"name":"hello.not run","refusal":"","observation":null}],`+
		`"refusals":[{"name":"hello.broken","why":"same"}]}`)
	for name, want := range map[string]string{"hello.greets": "pass", "hello.fails": "fail", "hello.broken": "fail", "hello.not run": "skip"} {
		if got := findTest(results, "blood", name); got == nil || got.Status != want {
			t.Errorf("%s = %+v, want %s", name, got, want)
		}
	}
	for name, want := range map[string]idetesting.TestLocation{"hello.fails": {File: "main.blood", Line: 17}, "hello.broken": {File: "src/a.blood", Line: 16}} {
		if got := findTest(results, "blood", name); got.Failure == nil || got.Failure.File != want.File || got.Failure.Line != want.Line {
			t.Errorf("%s location = %+v", name, got.Failure)
		}
	}
}

// A project that does not load must fail visibly, never show an empty green run.
func TestBloodLoadErrorsAreFailures(t *testing.T) {
	for name, line := range map[string]string{
		"request":    `{"ok":false,"choices":[],"refusals":[{"name":"request","why":"[load] rejected syntax_error"}]}`,
		"no_project": `{"ok":false,"error":"no_project","message":"no Blood workspace or package found"}`,
	} {
		if got := findTest(bloodResults(t, line), "blood", name); got == nil || got.Status != "fail" || got.Output == "" {
			t.Errorf("%s = %+v", name, got)
		}
	}
}

func TestBloodRerunUsesTheFullName(t *testing.T) {
	if got := rerunBlood("shop.adds 1∕2", []string{"--json", "test"}); !slices.Equal(got, []string{"--json", "test", "shop.adds 1/2"}) {
		t.Fatalf("rerun = %v", got)
	}
}

// Runs the real toolchain when it is installed: the JSON report is not a documented contract.
func TestRealBloodTestReport(t *testing.T) {
	if _, err := exec.LookPath("blood"); err != nil {
		t.Skip("blood is not on PATH")
	}
	root := t.TempDir()
	for name, content := range map[string]string{
		"package.blood": "Package {\n    name: \"demo\"\n}\n",
		"main.blood":    "namespace demo\n\nfn two() -> u64 { 2 }\n\ntest \"passes\" {\n    assert two() == 2\n}\n\ntest \"fails here\" {\n    assert two() == 3\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(options string) []idetesting.TestResult {
		spec, parser, err := New().(language.TestRunner).TestCommand(idetesting.Request{Root: root, WorkingDirectory: root, LanguageOptions: []byte(options)})
		if err != nil {
			t.Fatal(err)
		}
		command := exec.Command(spec.Executable, spec.Arguments...)
		command.Dir, command.WaitDelay = root, time.Minute
		output, _ := command.Output() // a failing test exits 1
		parser.Parse(output)
		return treeFromEvents(t, parser.(idetesting.Finisher).Finish())
	}
	results := run(`{}`)
	if got := findTest(results, "blood", "demo.passes"); got == nil || got.Status != "pass" {
		t.Fatalf("passes = %+v", results)
	}
	if got := findTest(results, "blood", "demo.fails here"); got == nil || got.Status != "fail" || got.Failure == nil || got.Failure.Line != 10 {
		t.Fatalf("fails = %+v", got)
	}
	if again := run(`{"run":"demo.fails here"}`); findTest(again, "blood", "demo.passes") != nil || findTest(again, "blood", "demo.fails here") == nil {
		t.Fatalf("single rerun = %+v", again)
	}
}
