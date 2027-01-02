package rust

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lint"
)

const clippyWarning = `{"reason":"compiler-message","message":{"level":"warning","message":"unneeded return","code":{"code":"clippy::needless_return"},` +
	`"spans":[{"file_name":"src/lib.rs","line_start":2,"column_start":11,"line_end":2,"column_end":17,"is_primary":true}],` +
	`"children":[{"level":"help","message":"remove return","spans":[{"suggestion_applicability":"MachineApplicable"}]}]}}`

func TestParseClippy(t *testing.T) {
	root := t.TempDir()
	source := writeFile(t, root, "src/lib.rs", "// comment\n/* 😀 */  return 1;\n")
	const count = `{"reason":"compiler-message","message":{"level":"warning","message":"1 warning emitted","spans":[]}}`
	const end = `{"reason":"build-finished","success":true}`
	result, err := parseClippy(root, lint.Output{Stdout: []byte(strings.Join([]string{"a macro printed this", clippyWarning, count, end}, "\n"))})
	want := lint.Finding{
		Path: source, Line: 2, Column: 12, EndLine: 2, EndColumn: 18, Severity: lint.SeverityWarning,
		Code: "clippy::needless_return", Message: "unneeded return", Help: "remove return", Fixable: true,
	}
	if err != nil || !slices.Equal(result.Findings, []lint.Finding{want}) {
		t.Fatalf("result = %+v, %v", result, err)
	}

	for name, test := range map[string]struct {
		output lint.Output
		want   string
	}{
		"cargo failed":     {lint.Output{ExitCode: 101, Stderr: []byte("    Updating index\nerror: no matching package\n")}, "error: no matching package"},
		"warnings only":    {lint.Output{ExitCode: 101, Stdout: []byte(clippyWarning), Stderr: []byte("error: linker failed")}, "linker failed"},
		"no output at all": {lint.Output{}, "unexpected output"},
		"cut output":       {lint.Output{Stdout: []byte(clippyWarning)}, "unexpected output"},
	} {
		if _, err := parseClippy(root, test.output); err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "Updating") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestClippyRunsOnceForEachWorkspace(t *testing.T) {
	root := t.TempDir()
	const crate = "[package]\nname = \"x\"\n"
	writeFile(t, root, "backend/Cargo.toml", "[workspace]\nmembers = [\"crates/*\", \"tools/kept\"]\nexclude = [\"tools\"]\n")
	for _, name := range []string{"backend/crates/a", "backend/crates/b", "backend/tools/kept", "backend/tools/free", "alone"} {
		writeFile(t, root, name+"/Cargo.toml", crate)
	}
	writeFile(t, root, "backend/fuzz/Cargo.toml", crate+"[workspace]\n")
	units := make([]string, 0, 7)
	for _, name := range []string{"backend", "backend/crates/a", "backend/crates/b", "backend/tools/kept", "backend/tools/free", "backend/fuzz", "alone"} {
		units = append(units, filepath.Join(root, filepath.FromSlash(name)))
	}
	want := []string{units[0], units[4], units[5], units[6]}
	if got := (clippy{}).LintRoots(root, units); !slices.Equal(got, want) {
		t.Fatalf("roots = %q", got)
	}
	// Opened below its workspace, a member stands for itself.
	if got := (clippy{}).LintRoots(units[1], units[1:2]); !slices.Equal(got, units[1:2]) {
		t.Fatalf("member = %q", got)
	}
}

func TestCargoFailureStartsAtTheError(t *testing.T) {
	long := "warning: old\n    Checking x\n\x1b[31merror[E0308]\x1b[0m: mismatched types\n" + strings.Repeat("line\n", 100)
	text := cargoFailure([]byte(long)).Error()
	if !strings.HasPrefix(text, "error[E0308]: mismatched types\n") || strings.Count(text, "\n") != maxCargoErrorLines {
		t.Fatalf("text = %q", text)
	}
	if text := cargoFailure(nil).Error(); text == "" {
		t.Fatal("empty error")
	}
}
