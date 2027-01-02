package rust

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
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

// readTree is every file and folder below root, to prove that nothing in it changed.
func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			files[path] = "folder"
			return err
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

// realClippy returns Clippy for the folder opened below all, and checks at the end that nothing in all changed
// and that no private copy stayed.
func realClippy(t *testing.T, all, opened string) lint.ProjectLinter {
	t.Helper()
	requireRealCargo(t)
	temporary := t.TempDir()
	t.Setenv("TMPDIR", temporary)
	t.Setenv("TMP", temporary)
	before := readTree(t, all)
	t.Cleanup(func() {
		if after := readTree(t, all); !maps.Equal(before, after) {
			t.Error("the preview changed the project")
		}
		if left, err := filepath.Glob(filepath.Join(temporary, "adomnia-*")); err != nil || len(left) > 0 {
			t.Errorf("the preview left %q, %v", left, err)
		}
	})
	return New().ProjectLinter(filepath.Join(all, filepath.FromSlash(opened)), os.Environ())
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

func TestRealClippyFixChangesOnlyTheCopy(t *testing.T) {
	root := realRoot(t)
	userTarget := filepath.ToSlash(filepath.Join(root, "user target"))
	writeFile(t, root, "Cargo.toml", cargoToml("demo", ""))
	writeFile(t, root, ".cargo/config.toml", "[build]\ntarget-dir = \""+userTarget+"\"\nbuild-dir = \""+userTarget+"\"\nrustflags = [\"--cfg\", \"from_config\"]\n")
	// Denied warnings without a fix are not a reason to refuse the others.
	writeFile(t, root, "src/lib.rs", "#![deny(warnings)]\n#![allow(unexpected_cfgs)]\n#[cfg(not(from_config))]\ncompile_error!(\"no configuration\");\nfn unused() {}\n"+needlessReturn)
	writeFile(t, root, "tests/all.rs", "#[test]\nfn all() {\n    let one = demo::one();\n    let same = one.clone();\n    assert_eq!(one, same);\n}\n")
	// Cargo brings the lockfile up to date in the copy: it is not a fix.
	writeFile(t, root, "Cargo.lock", "version = 4\n\n[[package]]\nname = \"demo\"\nversion = \"0.0.9\"\n")
	writeFile(t, root, "target/debug/old", "a build")
	files, err := realClippy(t, root, "").PreviewFix(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	fixed := fixedPaths(t, root, files)
	if len(fixed) != 2 || strings.Contains(fixed["src/lib.rs"], "return") || strings.Contains(fixed["tests/all.rs"], "clone") {
		t.Fatalf("fixed = %q", fixed)
	}
	if files[0].Original == files[0].Fixed || !strings.Contains(files[0].Original+files[1].Original, "return 1;") {
		t.Fatalf("files = %+v", files)
	}
}

func TestRealClippyFixFindsWhatTheWorkspaceTakesFromOtherFolders(t *testing.T) {
	all := realRoot(t)
	writeFile(t, all, "repo/clippy.toml", "disallowed-names = []\n")
	writeFile(t, all, "repo/.cargo/config.toml", "[env]\nFROM_CONFIG = \"yes\"\n")
	writeFile(t, all, "repo/proto/hello.txt", "hello")
	writeFile(t, all, "repo/private.txt", "not needed")
	writeFile(t, all, "repo/app/Cargo.toml", "[workspace]\nmembers = [\"crates/*\"]\nresolver = \"2\"\n[workspace.dependencies]\nshared = { path = \"../../libs/shared\" }\n[patch.crates-io]\npatched = { path = \"../patched\" }\n")
	writeFile(t, all, "repo/app/crates/inner/Cargo.toml", cargoToml("inner", ""))
	writeFile(t, all, "repo/app/crates/inner/src/lib.rs", needlessReturn)
	writeFile(t, all, "repo/app/crates/main/Cargo.toml", cargoToml("main", "[dependencies]\nshared.workspace = true\ninner = { path = \"../inner\" }\npatched = \"1\"\n"))
	writeFile(t, all, "repo/app/crates/main/build.rs", "fn main() {\n    std::fs::write(\"generated.h\", \"1\").unwrap();\n    println!(\"cargo:rerun-if-changed=../../../proto/hello.txt\");\n}\n")
	writeFile(t, all, "repo/app/crates/main/src/main.rs", `const HELLO: &str = include_str!("../../../../proto/hello.txt");
fn total() -> i32 {
    return shared::one() + inner::one() + patched::one();
}
fn main() {
    println!("{HELLO} {} {}", env!("FROM_CONFIG"), total());
}
`)
	writeFile(t, all, "repo/patched/Cargo.toml", strings.Replace(cargoToml("patched", ""), "0.1.0", "1.2.0", 1))
	writeFile(t, all, "repo/patched/src/lib.rs", needlessReturn)
	// A package of another workspace, which inherits from it and has a path dependency of its own.
	writeFile(t, all, "libs/Cargo.toml", "[workspace]\nmembers = [\"shared\"]\n[workspace.package]\nversion = \"2.0.0\"\n")
	writeFile(t, all, "libs/shared/Cargo.toml", "[package]\nname = \"shared\"\nversion.workspace = true\nedition = \"2021\"\n[dependencies]\ndeep = { path = \"../../deep\" }\n")
	writeFile(t, all, "libs/shared/src/lib.rs", "pub use deep::one;\n")
	writeFile(t, all, "deep/Cargo.toml", cargoToml("deep", ""))
	writeFile(t, all, "deep/src/lib.rs", needlessReturn)
	app := filepath.Join(all, "repo", "app")

	files, err := realClippy(t, all, "repo").PreviewFix(t.Context(), app)
	if err != nil {
		t.Fatal(err)
	}
	fixed := fixedPaths(t, app, files)
	if len(fixed) != 2 || strings.Contains(fixed["crates/main/src/main.rs"], "return") || strings.Contains(fixed["crates/inner/src/lib.rs"], "return") {
		t.Fatalf("fixed = %q", fixed)
	}
}

// Cargo itself refuses such a member, which would be fixed in its real folder.
func TestRealClippyFixRefusesAMemberNamedByItsAbsolutePath(t *testing.T) {
	root := realRoot(t)
	member := filepath.Join(root, "other")
	writeFile(t, root, "app/Cargo.toml", "[workspace]\nmembers = [\""+filepath.ToSlash(member)+"\"]\nresolver = \"2\"\n")
	writeFile(t, root, "other/Cargo.toml", strings.Replace(cargoToml("other", ""), "[package]", "[package]\nworkspace = \"../app\"", 1))
	writeFile(t, root, "other/src/lib.rs", needlessReturn)
	files, err := realClippy(t, root, "").PreviewFix(t.Context(), filepath.Join(root, "app"))
	if err == nil || !strings.Contains(err.Error(), "wrong workspace") {
		t.Fatalf("files = %+v, %v", files, err)
	}
}

func TestRealClippyFixFollowsALinkedDependency(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege on Windows")
	}
	all := realRoot(t)
	writeFile(t, all, "my app/Cargo.toml", cargoToml("app", "[dependencies]\nshared = { path = \"deps/shared\" }\n"))
	writeFile(t, all, "my app/deps/README", "")
	source := writeFile(t, all, "my app/src/lib.rs", "pub fn two() -> i32 {\n    return shared::one() + 1;\n}\n")
	writeFile(t, all, "elsewhere/shared/Cargo.toml", cargoToml("shared", ""))
	writeFile(t, all, "elsewhere/shared/src/lib.rs", needlessReturn)
	if err := os.Symlink(filepath.Join("..", "..", "elsewhere", "shared"), filepath.Join(all, "my app", "deps", "shared")); err != nil {
		t.Fatal(err)
	}
	files, err := realClippy(t, all, "my app").PreviewFix(t.Context(), filepath.Join(all, "my app"))
	if err != nil || len(files) != 1 || files[0].Path != source {
		t.Fatalf("files = %+v, %v", files, err)
	}
}

func TestRealClippyFixCoversOnlyTheOpenedMember(t *testing.T) {
	root := realRoot(t)
	writeFile(t, root, "Cargo.toml", "[workspace]\nmembers = [\"a\", \"b\"]\nresolver = \"2\"\n")
	for _, name := range []string{"a", "b"} {
		writeFile(t, root, name+"/Cargo.toml", cargoToml(name, ""))
		writeFile(t, root, name+"/src/lib.rs", needlessReturn)
	}
	member := filepath.Join(root, "a")
	files, err := realClippy(t, root, "a").PreviewFix(t.Context(), member)
	if err != nil || len(files) != 1 || files[0].Path != filepath.Join(member, "src", "lib.rs") {
		t.Fatalf("files = %+v, %v", files, err)
	}
}

func TestRealClippyFixFailsClearly(t *testing.T) {
	const afterFixes = "does not compile after the automatic fixes"
	for name, test := range map[string]struct{ manifest, source, want string }{
		"code that does not compile": {source: "pub fn bad() -> i32 {\n    \"text\"\n}\n", want: "error[E0308]: mismatched types"},
		"missing path dependency":    {manifest: "[dependencies]\ngone = { path = \"../gone\" }\n", want: "gone"},
		"broken manifest":            {manifest: "[dependencies\n", want: "error: "},
		// The test target does not use the import and Cargo removes it: the binary needs it.
		"fixes of one target that break another": {
			source: "use std::fs;\n#[cfg(not(test))]\npub fn read() {\n    let _ = fs::read(\"x\");\n}\n", want: afterFixes,
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := realRoot(t)
			writeFile(t, root, "app/Cargo.toml", cargoToml("app", test.manifest))
			writeFile(t, root, "app/src/lib.rs", test.source)
			files, err := realClippy(t, root, "app").PreviewFix(t.Context(), filepath.Join(root, "app"))
			if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "adomnia-lint") {
				t.Fatalf("files = %+v, error = %v", files, err)
			}
			if test.want != afterFixes && strings.Contains(err.Error(), afterFixes) {
				t.Errorf("the code was broken before: %v", err)
			}
		})
	}
}

func TestRealClippyFixWithNothingToFix(t *testing.T) {
	root := realRoot(t)
	writeFile(t, root, "Cargo.toml", cargoToml("demo", ""))
	writeFile(t, root, "src/lib.rs", "pub fn one() -> i32 {\n    1\n}\n")
	files, err := realClippy(t, root, "").PreviewFix(t.Context(), root)
	if err != nil || len(files) != 0 {
		t.Fatalf("files = %+v, %v", files, err)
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
		_, err := linter.PreviewFix(ctx, root)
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
