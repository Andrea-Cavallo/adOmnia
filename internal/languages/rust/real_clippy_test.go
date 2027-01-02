package rust

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lint"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process/proctest"
)

const needlessReturn = "pub fn one() -> i32 {\n    return 1;\n}\n"

func cargoToml(name, rest string) string {
	return "[package]\nname = \"" + name + "\"\nversion = \"0.1.0\"\nedition = \"2021\"\n" + rest
}

// readTree is every file and folder below root that Clippy must not change: all but the build and the lockfiles.
func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && hasFile(filepath.Join(path, "CACHEDIR.TAG")) {
			return filepath.SkipDir
		}
		if entry.IsDir() {
			files[path] = "folder"
			return nil
		}
		if entry.Name() == "Cargo.lock" {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			files[path], err = os.Readlink(path)
			return err
		}
		content, err := os.ReadFile(path)
		files[path] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// realClippy returns Clippy for the folder opened below all, and checks at the end that only build output and
// lockfiles changed in all.
func realClippy(t *testing.T, all, opened string) lint.PartialFixer {
	t.Helper()
	requireRealCargo(t)
	before := readTree(t, all)
	t.Cleanup(func() {
		if after := readTree(t, all); !maps.Equal(before, after) {
			t.Error("the preview changed the project")
		}
	})
	return New().ProjectLinter(filepath.Join(all, filepath.FromSlash(opened)), os.Environ()).(lint.PartialFixer)
}

// previewReal returns the fixed files by their path below all.
func previewReal(t *testing.T, all, opened, root string) (fixed map[string]string, notes string) {
	t.Helper()
	fix, err := realClippy(t, all, opened).PreviewPartialFix(t.Context(), filepath.Join(all, filepath.FromSlash(root)))
	if err != nil {
		t.Fatal(err)
	}
	return fixedPaths(t, all, fix.Files), strings.Join(fix.Notes, "\n")
}

func realRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func fixedPaths(t *testing.T, root string, files []lint.FixedFile) map[string]string {
	t.Helper()
	fixed := map[string]string{}
	for _, file := range files {
		relative, err := filepath.Rel(root, file.Path)
		if err != nil {
			t.Fatal(err)
		}
		fixed[filepath.ToSlash(relative)] = file.Fixed
	}
	return fixed
}

func TestRealClippyFixCoversEveryTarget(t *testing.T) {
	root := realRoot(t)
	writeFile(t, root, "Cargo.toml", cargoToml("demo", ""))
	writeFile(t, root, ".cargo/config.toml", "[build]\ntarget-dir = \"my output\"\nrustflags = [\"--cfg\", \"from_config\"]\n")
	writeFile(t, root, "src/lib.rs", "#![allow(unexpected_cfgs)]\n#[cfg(not(from_config))]\ncompile_error!(\"no configuration\");\n"+needlessReturn+
		"#[cfg(test)]\nmod tests {\n    use super::*;\n    use std::fs;\n    #[test]\n    fn one_is_one() {\n        let same = one().clone();\n        assert_eq!(same, 1);\n    }\n}\n")
	writeFile(t, root, "src/main.rs", "fn main() {\n    let one = demo::one();\n    let same = one.clone();\n    println!(\"{}\", same);\n}\n")
	writeFile(t, root, "build.rs", "fn main() {\n    return;\n}\n")
	writeFile(t, root, "examples/show.rs", "fn main() {\n    let same = demo::one().clone();\n    println!(\"{}\", same);\n}\n")
	writeFile(t, root, "tests/common/mod.rs", needlessReturn)
	for _, name := range []string{"a", "b"} {
		writeFile(t, root, "tests/"+name+".rs", "mod common;\n#[test]\nfn all() {\n    let same = common::one().clone();\n    assert_eq!(same, demo::one());\n}\n")
	}
	for _, run := range []string{"first", "from the cache"} {
		fixed, notes := previewReal(t, root, "", "")
		if len(fixed) != 7 || notes != "" {
			t.Fatalf("%s: fixed = %q, notes %q", run, fixed, notes)
		}
		for path, content := range fixed {
			if strings.Contains(content, "return") || strings.Contains(content, "clone") || strings.Contains(content, "std::fs") {
				t.Errorf("%s: %s = %s", run, path, content)
			}
		}
		if !strings.Contains(fixed["src/lib.rs"], "use super::*;") {
			t.Errorf("%s: lib = %s", run, fixed["src/lib.rs"])
		}
	}
}

// Cargo compiles a member twice more when a build script or a procedural macro needs it.
func TestRealClippyFixCoversMembersThatRunInTheBuild(t *testing.T) {
	root := realRoot(t)
	writeFile(t, root, "Cargo.toml", "[workspace]\nmembers = [\"macros\", \"helper\", \"app\"]\nresolver = \"2\"\n")
	writeFile(t, root, "helper/Cargo.toml", cargoToml("helper", ""))
	writeFile(t, root, "helper/src/lib.rs", needlessReturn)
	writeFile(t, root, "macros/Cargo.toml", cargoToml("macros", "[lib]\nproc-macro = true\n[dependencies]\nhelper = { path = \"../helper\" }\n"))
	writeFile(t, root, "macros/src/lib.rs", "#[proc_macro]\npub fn one(_: proc_macro::TokenStream) -> proc_macro::TokenStream {\n    return helper::one().to_string().parse().unwrap();\n}\n")
	writeFile(t, root, "app/Cargo.toml", cargoToml("app", "[dependencies]\nmacros = { path = \"../macros\" }\nhelper = { path = \"../helper\" }\n[build-dependencies]\nhelper = { path = \"../helper\" }\n"))
	writeFile(t, root, "app/build.rs", "fn main() {\n    helper::one();\n}\n")
	writeFile(t, root, "app/src/lib.rs", "pub fn two() -> i32 {\n    return macros::one!() + helper::one();\n}\n")
	fixed, notes := previewReal(t, root, "", "")
	if len(fixed) != 3 || notes != "" || strings.Contains(strings.Join(slices.Collect(maps.Values(fixed)), ""), "return") {
		t.Fatalf("fixed = %q, notes %q", fixed, notes)
	}
}

// With `cargo clippy --fix` in a copy, each of these builds reached a file of the user.
func TestRealClippyFixNeverWritesTheProject(t *testing.T) {
	all := realRoot(t)
	shared := writeFile(t, all, "repo/shared/common.rs", strings.Replace(needlessReturn, "one", "common", 1))
	writeFile(t, all, "repo/app/.cargo/config.toml", "[env]\nGENERATED = { value = \"generated\", relative = true }\n[patch.crates-io]\npatched = { path = \""+filepath.ToSlash(filepath.Join(all, "repo", "patched"))+"\" }\n")
	writeFile(t, all, "repo/app/generated/table.rs", strings.Replace(needlessReturn, "one", "table", 1))
	writeFile(t, all, "repo/app/Cargo.toml", cargoToml("app", "[dependencies]\npatched = \"1\"\n"))
	writeFile(t, all, "repo/app/src/lib.rs", "include!(concat!(env!(\"GENERATED\"), \"/table.rs\"));\n#[path = \""+filepath.ToSlash(shared)+"\"]\npub mod common;\npub fn total() -> i32 {\n    return patched::one() + table();\n}\n")
	writeFile(t, all, "repo/patched/Cargo.toml", strings.Replace(cargoToml("patched", ""), "0.1.0", "1.2.0", 1))
	writeFile(t, all, "repo/patched/src/lib.rs", needlessReturn)

	fixed, notes := previewReal(t, all, "repo", "repo/app")
	if len(fixed) != 3 || notes != "" || fixed["repo/shared/common.rs"] == "" || fixed["repo/app/generated/table.rs"] == "" || fixed["repo/app/src/lib.rs"] == "" {
		t.Fatalf("fixed = %q, notes %q", fixed, notes)
	}
	// Opened alone, the app does not include the shared file.
	fixed, notes = previewReal(t, all, "repo/app", "repo/app")
	if len(fixed) != 2 || !strings.Contains(notes, "1 fix is left out") {
		t.Fatalf("fixed = %q, notes %q", fixed, notes)
	}
}

func TestRealClippyFixFollowsALinkedDependency(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege on Windows")
	}
	all := realRoot(t)
	writeFile(t, all, "my app/Cargo.toml", cargoToml("app", "[dependencies]\nshared = { path = \"deps/shared\" }\n"))
	writeFile(t, all, "my app/deps/README", "")
	writeFile(t, all, "my app/src/lib.rs", "pub fn two() -> i32 {\n    return shared::one() + 1;\n}\n")
	writeFile(t, all, "elsewhere/shared/Cargo.toml", cargoToml("shared", ""))
	writeFile(t, all, "elsewhere/shared/src/lib.rs", needlessReturn)
	if err := os.Symlink(filepath.Join("..", "..", "elsewhere", "shared"), filepath.Join(all, "my app", "deps", "shared")); err != nil {
		t.Fatal(err)
	}
	fixed, notes := previewReal(t, all, "my app", "my app")
	if len(fixed) != 1 || fixed["my app/src/lib.rs"] == "" || notes != "" {
		t.Fatalf("fixed = %q, notes %q", fixed, notes)
	}
}

func TestRealClippyFixCoversOnlyTheOpenedMember(t *testing.T) {
	root := realRoot(t)
	writeFile(t, root, "Cargo.toml", "[workspace]\nmembers = [\"a\", \"b\"]\nresolver = \"2\"\n")
	writeFile(t, root, "a/Cargo.toml", cargoToml("a", "[dependencies]\nb = { path = \"../b\" }\n"))
	writeFile(t, root, "b/Cargo.toml", cargoToml("b", ""))
	for _, name := range []string{"a", "b"} {
		writeFile(t, root, name+"/src/lib.rs", needlessReturn)
	}
	command, err := realClippy(t, root, "a").FixCommand(t.Context(), filepath.Join(root, "a"))
	if err != nil || command != "cargo clippy --message-format=json --keep-going --all-targets" {
		t.Fatalf("command = %q, %v", command, err)
	}
	if command, err = realClippy(t, root, "").FixCommand(t.Context(), root); err != nil || command != "cargo clippy --message-format=json --keep-going --workspace --all-targets" {
		t.Fatalf("command = %q, %v", command, err)
	}
	if fixed, notes := previewReal(t, root, "a", "a"); len(fixed) != 1 || fixed["a/src/lib.rs"] == "" || notes != "" {
		t.Fatalf("fixed = %q, notes %q", fixed, notes)
	}
}

func TestRealClippyFixLeavesOutWhatDoesNotCompile(t *testing.T) {
	root := realRoot(t)
	writeFile(t, root, "Cargo.toml", "[workspace]\nmembers = [\"*\"]\nexclude = [\"target\"]\nresolver = \"2\"\n")
	writeFile(t, root, "good/Cargo.toml", cargoToml("good", ""))
	writeFile(t, root, "good/src/lib.rs", needlessReturn)
	writeFile(t, root, "bad/Cargo.toml", cargoToml("bad", ""))
	writeFile(t, root, "bad/src/lib.rs", needlessReturn+"pub fn bad() -> i32 {\n    \"text\"\n}\n")
	writeFile(t, root, "user/Cargo.toml", cargoToml("user", "[dependencies]\nbad = { path = \"../bad\" }\n"))
	writeFile(t, root, "user/src/lib.rs", needlessReturn)
	writeFile(t, root, "script/Cargo.toml", cargoToml("script", ""))
	writeFile(t, root, "script/src/lib.rs", needlessReturn)
	writeFile(t, root, "script/build.rs", "fn main() {\n    panic!();\n}\n")
	// Denied lints stop the build of a crate that does compile: the targets that use it are not checked.
	writeFile(t, root, "strict/Cargo.toml", cargoToml("strict", ""))
	writeFile(t, root, "strict/src/lib.rs", "#![deny(warnings)]\nuse std::fs;\nuse std::io;\n"+needlessReturn+"#[cfg(test)]\nmod tests {\n    use super::*;\n    #[test]\n    fn all() {\n        assert!(fs::read(\"x\").is_err());\n    }\n}\n")
	writeFile(t, root, "strict/tests/all.rs", "#[test]\nfn all() {\n    return;\n}\n")

	fixed, notes := previewReal(t, root, "", "")
	if len(fixed) != 2 || fixed["good/src/lib.rs"] == "" || !strings.Contains(notes, "No fixes for bad, script, user:") {
		t.Fatalf("fixed = %q, notes %q", fixed, notes)
	}
	strict := fixed["strict/src/lib.rs"]
	if strings.Contains(strict, "return") || strings.Contains(strict, "std::io") || !strings.Contains(strict, "use std::fs;") || !strings.Contains(notes, "1 fix is left out: ") || !strings.Contains(notes, "did not check all (test of strict):") {
		t.Fatalf("strict = %s\nnotes %q", strict, notes)
	}
}

// The library does not use an import that only the binary needs, and a denied lint keeps the binary unchecked.
func TestRealClippyFixLeavesOutAFileSharedWithAnUncheckedTarget(t *testing.T) {
	for name, test := range map[string]struct {
		attributes string
		fixed      int
		unchecked  string
		shared     bool
	}{
		"denied lint":       {attributes: "#![deny(warnings)]\n", fixed: 2, unchecked: "did not check demo (bin of demo), optional (bin of demo):", shared: true},
		"only the warnings": {fixed: 3, unchecked: "did not check optional (bin of demo):"},
	} {
		t.Run(name, func(t *testing.T) {
			root := realRoot(t)
			writeFile(t, root, "Cargo.toml", cargoToml("demo", "[features]\nextra = []\n[[bin]]\nname = \"optional\"\nrequired-features = [\"extra\"]\n"))
			writeFile(t, root, "src/lib.rs", test.attributes+"mod shared;\nmod own;\npub fn two() -> i32 {\n    return shared::one() + own::one();\n}\n")
			writeFile(t, root, "src/own.rs", needlessReturn)
			writeFile(t, root, "src/shared.rs", "pub(crate) use std::collections::HashMap;\n"+needlessReturn)
			writeFile(t, root, "src/main.rs", "mod shared;\nfn main() {\n    let _: shared::HashMap<i32, i32> = Default::default();\n    shared::one();\n}\n")
			writeFile(t, root, "src/bin/optional.rs", "fn main() {}\n")
			fixed, notes := previewReal(t, root, "", "")
			if len(fixed) != test.fixed || fixed["src/lib.rs"] == "" || fixed["src/own.rs"] == "" || !strings.Contains(notes, test.unchecked) {
				t.Fatalf("fixed = %q, notes %q", fixed, notes)
			}
			if shared := fixed["src/shared.rs"]; shared != "" && !strings.Contains(shared, "HashMap") {
				t.Fatalf("shared = %s", shared)
			}
			if strings.Contains(notes, "2 fixes are left out: code that Clippy did not fully check") != test.shared {
				t.Fatalf("notes = %q", notes)
			}
		})
	}
}

func TestRealClippyFixFailsClearly(t *testing.T) {
	for name, test := range map[string]struct{ manifest, build, want string }{
		"missing path dependency": {manifest: "[dependencies]\ngone = { path = \"../gone\" }\n", want: "gone"},
		"broken manifest":         {manifest: "[dependencies\n", want: "error: "},
		"failed build script":     {build: "fn main() {\n    panic!(\"no compiler\");\n}\n", want: "no compiler"},
	} {
		t.Run(name, func(t *testing.T) {
			root := realRoot(t)
			writeFile(t, root, "app/Cargo.toml", cargoToml("app", test.manifest))
			writeFile(t, root, "app/src/lib.rs", needlessReturn)
			if test.build != "" {
				writeFile(t, root, "app/build.rs", test.build)
			}
			fix, err := realClippy(t, root, "app").PreviewPartialFix(t.Context(), filepath.Join(root, "app"))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("fix = %+v, error = %v", fix, err)
			}
		})
	}
}

// Every case is one library, with what is expected of it.
func TestRealClippyFixOfOneFile(t *testing.T) {
	for name, test := range map[string]struct{ source, want, note string }{
		"nothing to fix": {source: "pub fn one() -> i32 {\n    1\n}\n"},
		"import of the tests only": {
			source: "use std::fs;\n" + needlessReturn + "#[cfg(test)]\nmod tests {\n    use super::*;\n    #[test]\n    fn all() {\n        assert!(fs::read(\"x\").is_err());\n    }\n}\n",
			want:   "use std::fs;\npub fn one() -> i32 {\n    1\n}\n#[cfg(test)]\nmod tests {\n    use super::*;\n    #[test]\n    fn all() {\n        assert!(fs::read(\"x\").is_err());\n    }\n}\n",
			note:   "1 fix is left out: ",
		},
		"import that the tests do not use": {
			source: "use std::fs;\n#[cfg(not(test))]\npub fn read() {\n    let _ = fs::read(\"x\");\n}\n", note: "1 fix is left out: ",
		},
		"characters of several bytes": {
			source: "pub fn è(ß: bool) -> &'static str {\n    /* 😀 */ if ß == true { return \"日本\"; }\n    return \"é\";\n}\n",
			want:   "pub fn è(ß: bool) -> &'static str {\n    /* 😀 */ if ß { return \"日本\"; }\n    \"é\"\n}\n",
		},
		"CRLF and a byte order mark": {
			source: "\ufeffuse std::fs;\r\npub fn one(a: bool, b: bool) -> i32 {\r\n    if a {\r\n        if b {\r\n            println!(\"è\");\r\n        }\r\n    }\r\n    return 1;\r\n}\r\n",
			want:   "\ufeffpub fn one(a: bool, b: bool) -> i32 {\r\n    if a\r\n        && b {\r\n            println!(\"è\");\r\n        }\r\n    1\r\n}\r\n",
		},
		"overlapping fixes": {
			source: "pub fn none(x: Option<i32>) -> bool {\n    return !(x == None);\n}\n", note: "1 fix is left out because of an overlap",
			want: "pub fn none(x: Option<i32>) -> bool {\n    !(x == None)\n}\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := realRoot(t)
			writeFile(t, root, "Cargo.toml", strings.Replace(cargoToml("app", ""), "2021", "2024", 1))
			writeFile(t, root, "src/lib.rs", test.source)
			fixed, notes := previewReal(t, root, "", "")
			if fixed["src/lib.rs"] != test.want || !strings.Contains(notes, test.note) || (test.note == "" && notes != "") {
				t.Fatalf("fixed = %q, notes %q", fixed, notes)
			}
		})
	}
}

func TestRealClippyFixStopsWithItsProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the build script of the test starts sleep")
	}
	root, marker := realRoot(t), filepath.Join(t.TempDir(), "pid")
	writeFile(t, root, "Cargo.toml", cargoToml("demo", ""))
	writeFile(t, root, "src/lib.rs", needlessReturn)
	writeFile(t, root, "build.rs", `fn main() {
    let mut child = std::process::Command::new("sleep").arg("600").spawn().unwrap();
    std::fs::write("`+marker+`", child.id().to_string()).unwrap();
    child.wait().unwrap();
}
`)
	linter := realClippy(t, root, "")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := linter.PreviewPartialFix(ctx, root)
		finished <- err
	}()
	var pid int
	waitUntil(t, time.Minute, func() bool {
		data, _ := os.ReadFile(marker)
		pid, _ = strconv.Atoi(string(data))
		return pid > 0
	})
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the preview did not stop")
	}
	waitUntil(t, 10*time.Second, func() bool { return !proctest.Alive(pid) })
}

func TestRealClippyLintsTheProject(t *testing.T) {
	requireRealCargo(t)
	root := realRoot(t)
	writeFile(t, root, "Cargo.toml", "[workspace]\nmembers = [\"a\"]\nresolver = \"2\"\n")
	writeFile(t, root, "a/Cargo.toml", cargoToml("a", ""))
	source := writeFile(t, root, "a/src/lib.rs", "pub fn one() -> i32 {\n    /* 😀 */ return 1;\n}\n")
	linter := New().ProjectLinter(root, os.Environ())
	result, err := linter.Lint(t.Context(), root)
	if err != nil || len(result.Findings) == 0 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	found := result.Findings[0]
	if found.Path != source || found.Line != 2 || found.Column != 14 || found.EndColumn != 22 || found.Code != "clippy::needless_return" || !found.Fixable {
		t.Fatalf("finding = %+v", found)
	}

	writeFile(t, root, "a/src/lib.rs", "pub fn bad() -> i32 {\n    \"text\"\n}\n")
	result, err = linter.Lint(t.Context(), root)
	if err != nil || len(result.Findings) == 0 || result.Findings[0].Code != "E0308" || result.Findings[0].Severity != lint.SeverityError {
		t.Fatalf("result = %+v, %v", result, err)
	}
	writeFile(t, root, "Cargo.toml", "[workspace\n")
	if _, err := linter.Lint(t.Context(), root); err == nil || !strings.Contains(err.Error(), "error") {
		t.Fatalf("broken manifest = %v", err)
	}
}

func waitUntil(t *testing.T, limit time.Duration, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(limit); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it did not happen in time")
		}
	}
}
