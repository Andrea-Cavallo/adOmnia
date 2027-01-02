package rust

import (
	"os"
	"path/filepath"
	"runtime"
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

func TestPatchPaths(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "Cargo.toml", `[patch.crates-io]
serde = { path = "../serde" }
log = { git = "https://example.com/log" }
[patch."https://example.com/x".nested]
path = "vendor/x"
[replace]
"old:0.1.0" = { path = "/abs/old" }
`)
	got := patchPaths(root)
	slices.Sort(got)
	want := []string{filepath.Join(filepath.Dir(root), "serde"), filepath.Join(root, "vendor", "x"), filepath.FromSlash("/abs/old")}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("paths = %q, want %q", got, want)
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

func TestCopiedPaths(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(root, filepath.FromSlash(name)) }
	writeFile(t, root, "repo/app/Cargo.toml", "")
	writeFile(t, root, "repo/clippy.toml", "")
	paths := copiedPaths(nil).with(at("repo/app")).with(at("repo/app/crates/a")).with(at("shared")).with(at("repo/clippy.toml"))
	if len(paths) != 3 || paths.base() != root {
		t.Fatalf("paths = %q, base %q", paths, paths.base())
	}
	for path, skipped := range map[string]bool{
		"repo": false, "repo/app": false, "repo/app/src": false, "shared": false, "other": true, "repo/web": true,
		"repo/app/target": true, "repo/app/src/target": false, "repo/app/node_modules": true,
	} {
		if got := paths.skipDirectory(filepath.Dir(at(path)), filepath.Base(at(path))); got != skipped {
			t.Errorf("directory %s skipped = %v", path, got)
		}
	}
	for path, skipped := range map[string]bool{"repo/clippy.toml": false, "repo/app/Cargo.toml": false, "repo/secret.txt": true, "shared/a.rs": false} {
		if got := paths.skipFile(at(path)); got != skipped {
			t.Errorf("file %s skipped = %v", path, got)
		}
	}
}

// fakeCargo answers `cargo metadata` for a package alone, and runs fix in place of `cargo clippy --fix`. The
// script starts in the project, with the manifest to fix in $manifest.
func fakeCargo(t *testing.T, fix string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake cargo is a shell script")
	}
	path := writeFile(t, t.TempDir(), "cargo", `#!/bin/sh
command=$1; previous=; manifest=; fixing=
for argument in "$@"; do
  [ "$previous" = --manifest-path ] && manifest=$argument
  [ "$argument" = --fix ] && fixing=1
  previous=$argument
done
if [ "$command" = metadata ]; then
  printf '{"workspace_root":"%s","packages":[]}' "$(dirname "$manifest")"
elif [ -n "$fixing" ]; then
  source=$(dirname "$manifest")/src/lib.rs
  `+fix+`
fi
`)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	previous := pathCargo
	pathCargo = func() string { return path }
	t.Cleanup(func() { pathCargo = previous })
}

func clippyProject(t *testing.T) (opened, crate string) {
	t.Helper()
	opened, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	crate = filepath.Join(opened, "app")
	writeFile(t, crate, "Cargo.toml", "[package]\nname = \"app\"\n")
	writeFile(t, crate, "src/lib.rs", "old")
	return opened, crate
}

func TestClippyFixLeavesOutAnOpenedFolderTooLargeToCopy(t *testing.T) {
	fakeCargo(t, `if [ -e "$(dirname "$manifest")/../notes.txt" ]; then printf 'with notes' > "$source"; else printf alone > "$source"; fi`)
	opened, crate := clippyProject(t)
	writeFile(t, opened, "notes.txt", "")
	preview := func(want string) {
		t.Helper()
		files, err := New().ProjectLinter(opened, os.Environ()).PreviewFix(t.Context(), crate)
		if err != nil || len(files) != 1 || files[0] != (lint.FixedFile{Path: filepath.Join(crate, "src", "lib.rs"), Original: "old", Fixed: want}) {
			t.Fatalf("files = %+v, %v", files, err)
		}
	}
	preview("with notes")
	large := writeFile(t, opened, "data/large.bin", "")
	if err := os.Truncate(large, 1<<30); err != nil {
		t.Fatal(err)
	}
	preview("alone")
}

func TestClippyFixUsesTheToolchainOfTheProject(t *testing.T) {
	fakeCargo(t, `printf '%s %s %s' "$RUSTUP_TOOLCHAIN" "$RUSTUP_AUTO_INSTALL" "$FROM_IDE" > "$source"`)
	opened, crate := clippyProject(t)
	writeFile(t, opened, "rust-toolchain", "1.90.0")
	files, err := New().ProjectLinter(opened, []string{"PATH=" + os.Getenv("PATH"), "FROM_IDE=yes"}).PreviewFix(t.Context(), crate)
	if err != nil || len(files) != 1 || files[0].Fixed != "1.90.0 0 yes" {
		t.Fatalf("files = %+v, %v", files, err)
	}
}

func TestClippyFixSaysWhenCargoTookTheFixesBack(t *testing.T) {
	fakeCargo(t, `printf 'warning: errors present after applying fixes to crate app\noriginal diagnostics will follow:\n' >&2`)
	opened, crate := clippyProject(t)
	files, err := New().ProjectLinter(opened, os.Environ()).PreviewFix(t.Context(), crate)
	if err == nil || !strings.Contains(err.Error(), "took them back") {
		t.Fatalf("files = %+v, %v", files, err)
	}
}
