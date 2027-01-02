package rust

import (
	"crypto/sha256"
	"encoding/json/v2"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lint"
)

// capturedSource is the library that testdata/clippy/report.jsonl is about, beside a crate that does not compile.
const capturedSource = `use std::fs;
pub fn è(ß: Option<i32>) -> bool {
    return !(ß == None); // 😀
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn all() {
        assert!(fs::read("x").is_err());
        return;
    }
}
`

func captured(t *testing.T, name, root, output string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "clippy", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer("$ROOT", filepath.ToSlash(root), "$OUTPUT", filepath.ToSlash(output)).Replace(string(data))
}

func TestClippyFixReadsACapturedReport(t *testing.T) {
	const fixed = `use std::fs;
pub fn è(ß: Option<i32>) -> bool {
    !(ß == None)// 😀
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn all() {
        assert!(fs::read("x").is_err());
    }
}
`
	root := realRoot(t)
	source, outputs := writeFile(t, root, "app/src/lib.rs", capturedSource), t.TempDir()
	library := []cargoTarget{{Kind: []string{"lib"}, Name: "app"}, {Kind: []string{"lib"}, Name: "bad"}}
	run := clippyRun{directory: root, workspace: root, metadata: cargoMetadata{WorkspaceRoot: root}}
	for _, target := range library {
		run.metadata.Packages = append(run.metadata.Packages, metadataPackage{
			ID: "path+file://" + filepath.ToSlash(root) + "/" + target.Name + "#0.1.0", Name: target.Name,
			Targets: []metadataTarget{{cargoTarget: target, SourcePath: filepath.Join(root, target.Name, "src", "lib.rs"), Test: true}},
		})
	}
	writeFile(t, root, "bad/src/lib.rs", "pub fn bad() {}\n")
	sources, err := readRustSources(t.Context(), root, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"without the lists of the files", "with them"} {
		report, err := run.readReport(lint.Output{ExitCode: 101, Stdout: []byte(captured(t, "report.jsonl", root, outputs))})
		if err != nil {
			t.Fatal(err)
		}
		fix := newFixPlan(report, sources).fix()
		if !slices.Equal(fix.Files, []lint.FixedFile{{Path: source, Original: capturedSource, Fixed: fixed}}) {
			t.Fatalf("%s: files = %+v", name, fix.Files)
		}
		notes := strings.Join(fix.Notes, "\n")
		if len(fix.Notes) != 3 || !strings.Contains(notes, "No fixes for bad:") || !strings.Contains(notes, "1 fix is left out: ") || !strings.Contains(notes, "1 fix is left out because of an overlap") {
			t.Fatalf("%s: notes = %q", name, notes)
		}
		for _, file := range []string{"app-plain.d", "app-tests.d"} {
			writeFile(t, outputs, file, captured(t, file, root, outputs))
		}
	}
}

// proposal is one message about src/lib.rs, whose lines are ASCII.
type proposal struct {
	old, new      string
	applicability string
	macro         bool
}

func (p proposal) message(t *testing.T, source string) string {
	t.Helper()
	start := strings.Index(source, p.old)
	if start < 0 {
		t.Fatalf("%q is not in the source", p.old)
	}
	position := func(offset int) (line, column int) {
		before := source[:offset]
		return strings.Count(before, "\n") + 1, offset - strings.LastIndex(before, "\n")
	}
	line, column := position(start)
	endLine, endColumn := position(start + len(p.old))
	span := map[string]any{
		"file_name": "src/lib.rs", "byte_start": start, "byte_end": start + len(p.old), "suggested_replacement": p.new,
		"line_start": line, "column_start": column, "line_end": endLine, "column_end": endColumn,
		"suggestion_applicability": p.applicability, "text": []map[string]any{{"text": strings.Split(source, "\n")[line-1]}},
	}
	if p.macro {
		span["expansion"] = map[string]any{"macro_decl_name": "make!"}
	}
	data, err := json.Marshal(map[string]any{
		"reason": "compiler-message", "package_id": "app", "target": map[string]any{"kind": []string{"lib"}, "name": "app"},
		"message": map[string]any{"level": "warning", "message": p.old, "children": []map[string]any{{"level": "help", "spans": []any{span}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const (
	appArtifact   = `{"reason":"compiler-artifact","package_id":"app","target":{"kind":["lib"],"name":"app"},"filenames":[]}`
	buildFinished = `{"reason":"build-finished","success":true}`
)

// fakeCargo answers `cargo metadata` for the package app, and runs clippy, a shell script, in the project.
func fakeCargo(t *testing.T, clippy string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake cargo is a shell script")
	}
	path := writeFile(t, t.TempDir(), "cargo", `#!/bin/sh
if [ "$1" = metadata ]; then
  printf '{"workspace_root":"%s","packages":[{"id":"app","name":"app","manifest_path":"%s/Cargo.toml"}]}' "$PWD" "$PWD"
  exit
fi
`+clippy+"\n")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	previous := pathCargo
	pathCargo = func() string { return path }
	t.Cleanup(func() { pathCargo = previous })
}

// printing is a Clippy that says lines.
func printing(lines ...string) string {
	return "cat <<'END'\n" + strings.Join(append(lines, appArtifact, buildFinished), "\n") + "\nEND"
}

func previewFake(t *testing.T, root string, environment ...string) lint.Fix {
	t.Helper()
	environment = append(environment, "PATH="+os.Getenv("PATH"))
	fix, err := New().ProjectLinter(root, environment).(lint.PartialFixer).PreviewPartialFix(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	return fix
}

func clippyProject(t *testing.T, source string) (root, path string) {
	t.Helper()
	root = realRoot(t)
	writeFile(t, root, "Cargo.toml", "[package]\nname = \"app\"\n")
	return root, writeFile(t, root, "src/lib.rs", source)
}

func TestClippyFixChoosesItsSuggestions(t *testing.T) {
	const source = "let a = one + 1;\nlet b = two;\n"
	sure := func(old, new string) proposal { return proposal{old: old, new: new, applicability: machineApplicable} }
	for name, test := range map[string]struct {
		proposals  []proposal
		want, note string
	}{
		"same change from two lints": {proposals: []proposal{sure("one", "1"), sure("one", "1")}, want: "let a = 1 + 1;\nlet b = two;\n"},
		"not for a machine":          {proposals: []proposal{{old: "one", new: "1", applicability: "MaybeIncorrect"}}, want: source},
		"in a macro": {
			proposals: []proposal{{old: "one", new: "1", applicability: machineApplicable, macro: true}, sure("two", "2")},
			want:      "let a = one + 1;\nlet b = 2;\n", note: "1 fix is left out: in a macro",
		},
		"overlap": {
			proposals: []proposal{sure("one + 1", "2"), sure("one", "1"), sure("+ 1", ""), sure("two", "2")},
			want:      "let a = 1 ;\nlet b = 2;\n", note: "1 fix is left out because of an overlap",
		},
		"side by side": {proposals: []proposal{sure("let a", "let c"), sure(" = one", " = 1")}, want: "let c = 1 + 1;\nlet b = two;\n"},
	} {
		t.Run(name, func(t *testing.T) {
			lines := make([]string, 0, len(test.proposals))
			for _, item := range test.proposals {
				lines = append(lines, item.message(t, source))
			}
			fakeCargo(t, printing(lines...))
			root, path := clippyProject(t, source)
			fix := previewFake(t, root)
			got := source
			if len(fix.Files) == 1 && fix.Files[0].Path == path && fix.Files[0].Original == source {
				got = fix.Files[0].Fixed
			}
			notes := strings.Join(fix.Notes, "\n")
			if got != test.want || !strings.Contains(notes, test.note) || (test.note == "" && notes != "") {
				t.Fatalf("fix = %+v", fix)
			}
		})
	}
}

func TestClippyFixRefusesAFileThatClippyDidNotReadAsItIs(t *testing.T) {
	const source = "let a = one;\n"
	message := proposal{old: "one", new: "1", applicability: machineApplicable}.message(t, source)
	for name, test := range map[string]struct{ clippy, source string }{
		"changed during the run": {clippy: printing(message) + "\nprintf '\\n' >> src/lib.rs", source: source},
		"an old report":          {clippy: printing(message), source: "let a = two;\n"},
		"a shorter file":         {clippy: printing(message), source: "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			fakeCargo(t, test.clippy)
			root, _ := clippyProject(t, test.source)
			if fix := previewFake(t, root); len(fix.Files) != 0 || len(fix.Notes) != 1 || !strings.Contains(fix.Notes[0], "No fixes for src/lib.rs: the content is not what Clippy read") {
				t.Fatalf("fix = %+v", fix)
			}
		})
	}
}

func TestClippyFixRunsTheToolchainOfTheProject(t *testing.T) {
	const source = "let a = one;\n"
	message := proposal{old: "one", new: "1", applicability: machineApplicable}.message(t, source)
	fakeCargo(t, `printf '%s|' "$RUSTUP_TOOLCHAIN" "$FROM_IDE" "$@" > said`+"\n"+printing(message))
	root, _ := clippyProject(t, source)
	writeFile(t, root, "rust-toolchain", "1.90.0")
	previewFake(t, root, "FROM_IDE=yes")
	said, err := os.ReadFile(filepath.Join(root, "said"))
	if want := "1.90.0|yes|clippy|--message-format=json|--keep-going|--workspace|--all-targets|"; err != nil || string(said) != want {
		t.Fatalf("said %q, %v", said, err)
	}
}

func TestParseDependencyFile(t *testing.T) {
	text := "C:\\out\\app.d: src\\lib.rs src/a\\ b.rs\r\n\r\nsrc\\lib.rs:\r\nsrc/a\\ b.rs:\r\n\r\n# env-dep:NAME=x:\r\n"
	if got := parseDependencyFile(text); !slices.Equal(got, []string{`src\lib.rs`, "src/a b.rs"}) {
		t.Fatalf("files = %q", got)
	}
}

func TestTestItems(t *testing.T) {
	const marker = "#[cfg(test)]"
	for source, want := range map[string]string{
		marker + " mod t { fn f() { '}'; \"}\\\"}\"; r#\"}\"}\"#; /* } /* } */ } */ // }\n } } fn g() {}": marker + " mod t { fn f() { '}'; \"}\\\"}\"; r#\"}\"}\"#; /* } /* } */ } */ // }\n } }",
		marker + " #[allow(x)] fn f<'a>(x: &'a [u8; 3]) {} fn g() {}":                                     marker + " #[allow(x)] fn f<'a>(x: &'a [u8; 3]) {}",
		marker + " use a::{b, c}; use d;":                                                                 marker + " use a::{b, c}",
		"enum E { A, " + marker + " B }":                                                                  marker + " B ",
		"// " + marker + " mod t {}\n":                                                                    "",
		"let s = \"" + marker + " {}\";":                                                                  "",
		"#[cfg(not(test))] mod t {}":                                                                      "",
		marker + " mod t { '\\'' ":                                                                        marker + " mod t { '\\'' ",
	} {
		got := ""
		if items := testItems(source); len(items) > 0 {
			got = source[items[0].start:items[0].end]
		}
		if got != want {
			t.Errorf("items of %q = %q", source, got)
		}
	}
}

func TestReadRustSourcesSkipsBuildOutput(t *testing.T) {
	root := realRoot(t)
	for _, name := range []string{"Cargo.toml", "src/lib.rs", "src/notes.txt", "src/target/mod.rs", "target/debug/gen.rs", "my output/gen.rs", ".git/x.rs"} {
		writeFile(t, root, name, name)
	}
	sources, err := readRustSources(t.Context(), root, filepath.Join(root, "my output"))
	want := map[string][sha256.Size]byte{}
	for _, name := range []string{"src/lib.rs", "src/target/mod.rs"} {
		want[filepath.Join(root, filepath.FromSlash(name))] = sha256.Sum256([]byte(name))
	}
	if err != nil || len(sources.digests) != len(want) {
		t.Fatalf("sources = %v, %v", sources.digests, err)
	}
	for path, digest := range want {
		if sources.digests[path] != digest {
			t.Errorf("no %s", path)
		}
	}
}

func TestReachModules(t *testing.T) {
	root := realRoot(t)
	sources := make([]string, 0, 8)
	for _, name := range []string{"src/lib.rs", "src/shared.rs", "src/net/mod.rs", "src/net/tcp.rs", "other/shared.rs", "other/gen.rs", "src/only.rs"} {
		sources = append(sources, writeFile(t, root, name, ""))
	}
	writeFile(t, root, "src/net/mod.rs", "pub mod tcp;")
	for name, test := range map[string]struct {
		source string
		all    bool
		want   []string
	}{
		"alone":              {source: "// mod shared;\nuse demo::only;\nfn main() { let s = \"mod only;\"; println!(\"{}\", only); }"},
		"modules":            {source: "mod shared; pub(crate) mod r#net;", want: []string{"src/shared.rs", "src/net/mod.rs", "src/net/tcp.rs"}},
		"inline modules":     {source: "mod a { mod only; }", want: []string{"src/only.rs"}},
		"path and include":   {source: "#[path = \"../other/shared.rs\"] mod x; include!(concat!(env!(\"DIR\"), \"/gen.rs\"));", want: []string{"src/shared.rs", "other/shared.rs", "other/gen.rs"}},
		"modules of a macro": {source: "declare! { shared, only }", want: []string{"src/shared.rs", "src/only.rs"}},
		"unnamed include":    {source: "include!(env!(\"TABLE\"));", all: true},
		"whole folder":       {source: "automod::dir!(\"src\");", all: true},
	} {
		t.Run(name, func(t *testing.T) {
			main := writeFile(t, root, "src/main.rs", test.source)
			reached := reachModules([]string{main}, sources)
			want := map[string]bool{main: true}
			for _, name := range test.want {
				want[filepath.Join(root, filepath.FromSlash(name))] = true
			}
			if reached.all != test.all || (!test.all && !maps.Equal(reached.paths, want)) {
				t.Fatalf("reached = %+v, want %v", reached, want)
			}
		})
	}
	if reached := reachModules([]string{filepath.Join(root, "gone.rs")}, sources); !reached.all {
		t.Fatalf("missing file = %+v", reached)
	}
	if reached := reachModules(nil, sources); reached.has(sources[0]) {
		t.Fatal("no target, but a file")
	}
}
