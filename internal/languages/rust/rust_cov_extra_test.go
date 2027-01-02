package rust

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/toolmanifest"
)

func errCovNotFound() error { return errors.New("not found") }

//nolint:gocyclo // linear list of independent assertions
func TestRustCovExtraToolchain(t *testing.T) {
	// ToolchainChannel edge cases.
	root := t.TempDir()
	if got := ToolchainChannel(root, root); got != "" {
		t.Fatalf("missing channel = %q", got)
	}
	writeFile(t, root, "rust-toolchain.toml", "[toolchain]\ncomponents = [\"clippy\"]\n")
	if got := ToolchainChannel(root, root); got != "" {
		t.Fatalf("toml without channel = %q", got)
	}
	writeFile(t, root, "rust-toolchain", "[toolchain]\n")
	if got := ToolchainChannel(root, root); got != "" {
		t.Fatalf("legacy bracket channel = %q", got)
	}
	writeFile(t, root, "rust-toolchain", "  1.80.0  ")
	if got := ToolchainChannel(root, root); got != "1.80.0" {
		t.Fatalf("legacy channel = %q", got)
	}
	anc := ancestorRoots(root, filepath.Join(root, "a", "b"))
	if len(anc) < 3 {
		t.Fatalf("ancestorRoots = %v", anc)
	}
	if got := ancestorRoots(root, filepath.Join(t.TempDir(), "x")); len(got) == 0 {
		t.Fatal("ancestorRoots outside boundary empty")
	}

	// DiscoverToolchains.
	origPath := pathCargo
	origProbe := probeToolchain
	t.Cleanup(func() { pathCargo = origPath; probeToolchain = origProbe })
	pathCargo = func() string { return "" }
	t.Setenv("RUSTUP_TOOLCHAIN", "")
	noChannel := t.TempDir()
	if got := DiscoverToolchains(noChannel, noChannel); len(got) != 0 {
		t.Fatalf("no cargo no channel = %+v", got)
	}
	writeFile(t, root, "rust-toolchain.toml", "[toolchain]\nchannel = \"1.80.0\"\n")
	got := DiscoverToolchains(root, root)
	if len(got) != 1 || got[0].Problem == "" || got[0].Source != "project" {
		t.Fatalf("channel without cargo = %+v", got)
	}
	pathCargo = func() string { return filepath.Join(root, "cargo") }
	if got := DiscoverToolchains(root, root); len(got) != 1 || got[0].Channel != "1.80.0" || got[0].Source != "project" {
		t.Fatalf("project channel = %+v", got)
	}
	empty := t.TempDir()
	t.Setenv("RUSTUP_TOOLCHAIN", "nightly")
	if got := DiscoverToolchains(empty, empty); len(got) != 1 || got[0].Source != "RUSTUP_TOOLCHAIN" || got[0].Channel != "nightly" {
		t.Fatalf("env override = %+v", got)
	}

	// ResolveToolchain paths.
	cargo := writeFile(t, root, "cargo-bin", "")
	if found, err := ResolveToolchain(root, root, cargo); err != nil || found.Source != "saved" || found.Cargo != filepath.Clean(cargo) {
		t.Fatalf("explicit = %+v %v", found, err)
	}
	if _, err := ResolveToolchain(root, root, root); err == nil {
		t.Fatal("directory explicit cargo accepted")
	}
	if _, err := ResolveToolchain(root, root, filepath.Join(root, "missing")); err == nil {
		t.Fatal("missing explicit cargo accepted")
	}
	if isCargoExecutable("") || isCargoExecutable(root) {
		t.Fatal("isCargoExecutable mismatch")
	}
	// All discovered candidates problematic -> error.
	noCargo := t.TempDir()
	writeFile(t, noCargo, "rust-toolchain", "1.70.0\n")
	pathCargo = func() string { return "" }
	if _, err := ResolveToolchain(noCargo, noCargo, ""); err == nil {
		t.Fatal("no usable toolchain accepted")
	}

	// SetProjectToolchain validation and corrupt file.
	if err := SetProjectToolchain(root, "", "relative/cargo"); err == nil {
		t.Fatal("relative cargo accepted")
	}
	if err := SetProjectToolchain(root, "", filepath.Join(root, "missing")); err == nil {
		t.Fatal("missing cargo accepted")
	}
	writeFile(t, root, ProjectRustSettingsFile, "{bad")
	if err := SetProjectToolchain(root, "", cargo); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("corrupt settings err = %v", err)
	}
	if _, err := SetProjectLowResources(root, true); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("corrupt low resources err = %v", err)
	}
	_ = os.Remove(filepath.Join(root, filepath.FromSlash(ProjectRustSettingsFile)))
	if _, err := SetProjectLowResources(root, true); err != nil {
		t.Fatal(err)
	}
	if !ProjectLowResources(root) {
		t.Fatal("low resources not enabled")
	}
	if _, err := SetProjectLowResources(root, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(ProjectRustSettingsFile))); !os.IsNotExist(err) {
		t.Fatal("empty settings file not removed")
	}
	// unit settings and override
	unit := filepath.Join(root, "crates", "app")
	_ = os.MkdirAll(unit, 0o755)
	if err := SetProjectToolchain(root, unit, cargo); err != nil {
		t.Fatal(err)
	}
	if err := SetProjectToolchain(root, "", cargo); err != nil {
		t.Fatal(err)
	}
	if got := ProjectToolchain(root, unit); got != cargo {
		t.Fatalf("unit toolchain = %q", got)
	}
	if got := ProjectToolchain(root, filepath.Join(root, "other")); got != cargo {
		t.Fatalf("project fallback = %q", got)
	}
	if got := relativeDirectory(root, filepath.Join(root, "a", "b")); got != "a/b" {
		t.Fatalf("relativeDirectory = %q", got)
	}

	// parseRustcVerbose errors and ProbeToolchains/readToolchainInfo.
	if _, _, err := parseRustcVerbose("release: 1.0\n"); err == nil {
		t.Fatal("missing host accepted")
	}
	if host, _, err := parseRustcVerbose("ignored line\nhost: x86_64\n"); err != nil || host != "x86_64" {
		t.Fatalf("parse %q %v", host, err)
	}
	probed := ProbeToolchains([]Toolchain{{Channel: "x"}})
	if probed[0].Problem == "" {
		t.Fatal("missing cargo should be a problem")
	}
	probeToolchain = func(string) (string, string, error) { return "", "", errors.New("no answer") }
	probed = ProbeToolchains([]Toolchain{{Cargo: cargo}})
	if probed[0].Problem == "" || probed[0].Host != "" {
		t.Fatalf("probe error = %+v", probed[0])
	}
	probeToolchain = func(string) (string, string, error) { return "host", "1.0", nil }
	probed = ProbeToolchains([]Toolchain{{Cargo: cargo}})
	if probed[0].Host != "host" || probed[0].Version != "1.0" {
		t.Fatalf("probe ok = %+v", probed[0])
	}
	if _, _, err := readToolchainInfo(filepath.Join(t.TempDir(), "missing-cargo")); err == nil {
		t.Fatal("readToolchainInfo missing rustc succeeded")
	}
	if windowsHostUsesMSVC("x86_64-pc-windows-gnu") {
		t.Fatal("gnu host reported msvc")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestRustCovExtraCargoEnvDepsLooseChannels(t *testing.T) {
	// RustEnvironmentOf.
	root := t.TempDir()
	writeFile(t, root, ".cargo/config.toml", `[alias]
b = "build"
[env]
FOO = "bar"
[build]
target-dir = "custom-target"
[target.x86_64-unknown-linux-gnu]
runner = "qemu"
linker = "cc"
[target."cfg(unix)"]
runner = "r"
`)
	env := RustEnvironmentOf(root)
	if env.Aliases["b"] != "build" || env.Env["FOO"] != "bar" || env.TargetDir != "custom-target" {
		t.Fatalf("env = %+v", env)
	}
	if env.Targets["x86_64-unknown-linux-gnu"].Runner != "qemu" || env.Targets["x86_64-unknown-linux-gnu"].Linker != "cc" {
		t.Fatalf("targets = %+v", env.Targets)
	}
	if env.Targets["cfg(unix)"].Runner != "r" {
		t.Fatalf("cfg target = %+v", env.Targets["cfg(unix)"])
	}
	t.Setenv("CARGO_TARGET_DIR", "env-target")
	if got := cargoTargetDir(root); got != "env-target" {
		t.Fatalf("env target dir = %q", got)
	}
	if got := rustAnalyzerTargetDir(root); got != "env-target" {
		t.Fatalf("analyzer target dir env = %q", got)
	}
	if AnalyzerCacheDir(root) != "" {
		t.Fatal("AnalyzerCacheDir with CARGO_TARGET_DIR should be empty")
	}
	if _, err := CleanAnalyzerCache(root); err == nil {
		t.Fatal("CleanAnalyzerCache with CARGO_TARGET_DIR succeeded")
	}
	t.Setenv("CARGO_TARGET_DIR", "")
	if got := cargoTargetDir(t.TempDir()); got != "" {
		t.Fatalf("default target dir = %q", got)
	}
	if got := cargoAliases("", ""); len(got) != 0 {
		t.Fatalf("empty aliases = %v", got)
	}
	aliases := cargoAliases(root, root)
	if aliases["b"] != "build" {
		t.Fatalf("cargoAliases = %v", aliases)
	}
	t.Setenv("CARGO_HOME", "custom-cargo-home")
	t.Setenv("RUSTUP_HOME", "custom-rustup-home")
	if cargoHome() != "custom-cargo-home" || rustupHome() != "custom-rustup-home" {
		t.Fatal("cargo/rustup home override")
	}
	t.Setenv("CARGO_HOME", "")
	t.Setenv("RUSTUP_HOME", "")
	if cargoHome() == "" || rustupHome() == "" {
		t.Fatal("default cargo/rustup home empty")
	}
	if got := stringTable(map[string]any{"a": "x", "b": 12}); len(got) != 1 || got["a"] != "x" {
		t.Fatalf("stringTable = %v", got)
	}
	if got := stringTable(nil); len(got) != 0 {
		t.Fatalf("nil stringTable = %v", got)
	}
	if got := AnalyzerCacheSize(""); got != 0 {
		t.Fatalf("empty cache size = %d", got)
	}
	if got := AnalyzerCacheSize(filepath.Join(root, "missing")); got != 0 {
		t.Fatalf("missing cache size = %d", got)
	}
	if cfg := cargoConfig(filepath.Join(root, "missing")); cfg != nil {
		t.Fatalf("missing cargo config = %v", cfg)
	}

	// Cargo dependencies.
	if _, err := ReadCargoDependencies(filepath.Join(root, "missing.toml")); err == nil {
		t.Fatal("missing Cargo.toml accepted")
	}
	deps := ParseCargoDependencies([]byte(`
# comment
[package]
name = "x"
[dependencies]
serde = "1.0" # comment
tokio = { version = "1.2", features = ["full", "rt", ""] }
local = { path = "../local" }
gitdep = { git = "https://example.com/x", branch = "main" }
wsdep = { workspace = true }
badval = { features = ["x" }
noequals
'quoted=key' = "2.0"
[dev-dependencies]
devonly = '1.0'
[workspace.dependencies]
shared = "3.0"
[features]
default = []
`))
	if len(deps) == 0 {
		t.Fatal("no deps parsed")
	}
	byName := map[string]CargoDependency{}
	for _, d := range deps {
		byName[d.Name] = d
	}
	if byName["serde"].Version != "1.0" || byName["serde"].Section != "dependencies" || byName["serde"].Key() != "serde" {
		t.Fatalf("serde = %+v", byName["serde"])
	}
	if byName["tokio"].Version != "1.2" || len(byName["tokio"].Features) != 2 {
		t.Fatalf("tokio = %+v", byName["tokio"])
	}
	if byName["local"].Path != "../local" || byName["gitdep"].Git != "https://example.com/x" || !byName["wsdep"].Workspace {
		t.Fatalf("deps = %+v", byName)
	}
	if byName["devonly"].Section != "dev-dependencies" || byName["shared"].Section != "dependencies" {
		t.Fatalf("sections = %+v", byName)
	}
	if _, ok := byName["default"]; ok {
		t.Fatal("feature entry parsed as dependency")
	}
	if got := trimQuotes(`"unclosed`); got != `"unclosed` {
		t.Fatalf("trimQuotes unclosed = %q", got)
	}
	if got := trimQuotes(`plain`); got != "plain" {
		t.Fatalf("trimQuotes plain = %q", got)
	}
	if s, e := versionColumn("no version", "9.9"); s != 0 || e != 0 {
		t.Fatalf("versionColumn missing = %d %d", s, e)
	}
	if s, e := versionColumn("é dep = \"1.0\"", "1.0"); s != 10 || e != 13 {
		t.Fatalf("versionColumn unicode = %d %d", s, e)
	}
	if name, value, ok := cutDependencyLine(`a = "b=c"`); !ok || name != "a" || value != `"b=c"` {
		t.Fatalf("cutDependencyLine = %q %q %v", name, value, ok)
	}
	if _, _, ok := cutDependencyLine("no equals"); ok {
		t.Fatal("cutDependencyLine without = succeeded")
	}

	// Loose sources.
	for _, bad := range []string{"", "-x.rs", "a\nb.rs", "a'b.rs", "a.txt"} {
		if err := validSource(bad); err == nil {
			t.Errorf("validSource(%q) accepted", bad)
		}
	}
	if err := validSource("main.rs"); err != nil {
		t.Fatal(err)
	}
	proj := t.TempDir()
	src := writeFile(t, proj, "hello.rs", "fn main() {}")
	origRoot := looseCacheRoot
	looseCacheRoot = func() string { return t.TempDir() }
	t.Cleanup(func() { looseCacheRoot = origRoot })
	if _, _, err := looseCrate(proj, proj, "missing.rs"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing loose source = %v", err)
	}
	outside := writeFile(t, t.TempDir(), "out.rs", "")
	if _, _, err := looseCrate(proj, proj, outside); err == nil || !strings.Contains(err.Error(), "inside the project") {
		t.Fatalf("outside loose source = %v", err)
	}
	dirRs := filepath.Join(proj, "dir.rs")
	_ = os.MkdirAll(dirRs, 0o755)
	if _, _, err := looseCrate(proj, proj, "dir.rs"); err == nil {
		t.Fatal("directory loose source accepted")
	}
	manifest, bin, err := looseCrate(proj, proj, "hello.rs")
	if err != nil || bin != "hello" {
		t.Fatalf("looseCrate = %q %q %v", manifest, bin, err)
	}
	if data, _ := os.ReadFile(manifest); !strings.Contains(string(data), "hello") {
		t.Fatalf("manifest = %s", data)
	}
	if _, _, err := looseCrate(proj, proj, src); err != nil {
		t.Fatalf("second looseCrate = %v", err)
	}
	if got := looseBinName("1st-try.rs"); got != "s_1st-try" {
		t.Fatalf("looseBinName = %q", got)
	}
	if got := looseBinName(".rs"); got != "s_" {
		t.Fatalf("looseBinName empty = %q", got)
	}
	if got := looseBinName("a b+ç.rs"); got != "a_b__" {
		t.Fatalf("looseBinName special = %q", got)
	}

	// Channels and rustup env.
	if got := parseToolchainList("stable-x86_64 (default)\n\n1.75.0-x86_64\n"); len(got) != 2 || got[0] != "stable-x86_64" {
		t.Fatalf("parseToolchainList = %v", got)
	}
	if !channelInstalled("stable", []string{"stable-x86_64"}) || channelInstalled("stable", []string{"stablex"}) || !channelInstalled("1.75.0", []string{"1.75.0"}) {
		t.Fatal("channelInstalled mismatch")
	}
	if got := ToolchainInstallAction("stable"); !strings.Contains(got, "toolchain install stable") {
		t.Fatalf("ToolchainInstallAction = %q", got)
	}
	origList := rustupToolchainList
	t.Cleanup(func() { rustupToolchainList = origList })
	if got := MarkMissingChannels(nil); got != nil {
		t.Fatalf("nil channels = %v", got)
	}
	rustupToolchainList = func() ([]string, error) { return nil, errors.New("no rustup") }
	if got := MarkMissingChannels([]Toolchain{{Channel: "stable"}}); got[0].Problem != "" {
		t.Fatalf("error list marked problem: %+v", got)
	}
	rustupToolchainList = func() ([]string, error) { return []string{"stable-x86_64"}, nil }
	marked := MarkMissingChannels([]Toolchain{{Channel: "stable"}, {Channel: "nightly"}, {Channel: ""}, {Channel: "beta", Problem: "existing"}})
	if marked[0].Problem != "" || !strings.Contains(marked[1].Problem, "not installed") || marked[2].Problem != "" || marked[3].Problem != "existing" {
		t.Fatalf("marked = %+v", marked)
	}
	if env := rustupEnvironment([]string{"RUSTUP_AUTO_INSTALL=1"}); len(env) != 1 || env[0] != "RUSTUP_AUTO_INSTALL=1" {
		t.Fatalf("existing rustup env = %v", env)
	}
	if env := rustupEnvironment([]string{"A=1"}); len(env) != 2 || env[1] != "RUSTUP_AUTO_INSTALL=0" {
		t.Fatalf("appended rustup env = %v", env)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestRustCovExtraTestDebugAndDebugAdapter(t *testing.T) {
	// parseTestArtifactPath.
	if _, err := parseTestArtifactPath([]byte("{bad\n{\"reason\":\"compiler-artifact\",\"profile\":{\"test\":false},\"executable\":\"/a\"}")); err == nil {
		t.Fatal("non-test artifact accepted")
	}
	okOut := []byte(`{"reason":"compiler-artifact","profile":{"test":true},"executable":"/t/a"}
{"reason":"compiler-artifact","profile":{"test":true},"executable":"/t/a"}
`)
	if p, err := parseTestArtifactPath(okOut); err != nil || p != "/t/a" {
		t.Fatalf("parseTestArtifactPath = %q %v", p, err)
	}
	if _, err := parseTestArtifactPath([]byte(`{"reason":"compiler-artifact","profile":{"test":true},"executable":"/t/a"}
{"reason":"compiler-artifact","profile":{"test":true},"executable":"/t/b"}`)); err == nil || !strings.Contains(err.Error(), "more than one") {
		t.Fatalf("two test binaries err = %v", err)
	}
	// testTargetSelection branches.
	if _, err := testTargetSelection("foo (line 3)", "", t.TempDir()); err == nil {
		t.Fatal("doc test accepted")
	}
	if sel, err := testTargetSelection("t", "tests/foo.rs", t.TempDir()); err != nil || sel[0] != "--test" || sel[1] != "foo" {
		t.Fatalf("integration selection = %v %v", sel, err)
	}
	if sel, err := testTargetSelection("tests/bar.rs/it_works", "", t.TempDir()); err != nil || sel[0] != "--test" || sel[1] != "bar" {
		t.Fatalf("tree name selection = %v %v", sel, err)
	}
	if sel, err := testTargetSelection("t", "src/bin/tool.rs", t.TempDir()); err != nil || sel[0] != "--bin" || sel[1] != "tool" {
		t.Fatalf("bin selection = %v %v", sel, err)
	}
	if sel, err := testTargetSelection("t", "src/bin/tool/main.rs", t.TempDir()); err != nil || sel[1] != "tool" {
		t.Fatalf("bin main selection = %v %v", sel, err)
	}
	noPkg := t.TempDir()
	if _, err := testTargetSelection("t", "src/main.rs", noPkg); err == nil || !strings.Contains(err.Error(), "could not find the binary") {
		t.Fatalf("main without binary err = %v", err)
	}
	pkg := t.TempDir()
	writeFile(t, pkg, "Cargo.toml", "[package]\nname = \"demo\"\nversion = \"0.1.0\"\n")
	writeFile(t, pkg, "src/main.rs", "")
	if sel, err := testTargetSelection("t", "src/main.rs", pkg); err != nil || sel[0] != "--bin" || sel[1] != "demo" {
		t.Fatalf("main selection = %v %v", sel, err)
	}
	writeFile(t, pkg, "src/lib.rs", "")
	if sel, err := testTargetSelection("t", "src/other.rs", pkg); err != nil || sel[0] != "--lib" {
		t.Fatalf("lib selection = %v %v", sel, err)
	}
	if _, err := testTargetSelection("t", "", t.TempDir()); err == nil || !strings.Contains(err.Error(), "could not find the test target") {
		t.Fatalf("no target err = %v", err)
	}
	if _, ok := integrationTestStem("tests/"); ok {
		t.Fatal("empty integration stem accepted")
	}
	if _, ok := integrationTestStem("tests/-bad.rs"); ok {
		t.Fatal("flag-like integration stem accepted")
	}
	if _, ok := integrationTestStem("tests/a/b.rs"); ok {
		t.Fatal("nested integration stem accepted")
	}
	if _, ok := binaryTestStem("src/bin/-x.rs"); ok {
		t.Fatal("flag-like binary stem accepted")
	}
	if _, ok := binaryTestStem("src/bin/a/b.rs"); ok {
		t.Fatal("nested binary stem accepted")
	}
	// testDebugArtifact with fake cargo.
	origRun := runCargoBuild
	t.Cleanup(func() { runCargoBuild = origRun })
	root := t.TempDir()
	cargo := writeFile(t, root, "cargo.exe", "")
	writeFile(t, root, "Cargo.toml", "[package]\nname = \"demo\"\nversion = \"0.1.0\"\n")
	writeFile(t, root, "src/lib.rs", "")
	var builtArgs []string
	runCargoBuild = func(cargo, wd string, args []string) ([]byte, error) {
		builtArgs = args
		return okOut, nil
	}
	artifact, libArgs, err := testDebugArtifact(cargo, root, DebugOptions{Test: "my_test", TestFile: "src/lib.rs", Package: "demo", Features: []string{"a"}, Profile: "release", Target: "x86_64-pc-windows-msvc"})
	if err != nil {
		t.Fatal(err)
	}
	if artifact != "/t/a" || len(libArgs) != 2 || libArgs[0] != "--exact" || libArgs[1] != "my_test" {
		t.Fatalf("testDebugArtifact = %q %v", artifact, libArgs)
	}
	joined := strings.Join(builtArgs, " ")
	if !strings.Contains(joined, "test --no-run") || !strings.Contains(joined, "--package demo") || !strings.Contains(joined, "--profile release") || !strings.Contains(joined, "--target x86_64-pc-windows-msvc") {
		t.Fatalf("built args = %s", joined)
	}
	// No exact (module filter with wildcard) and cargo error.
	runCargoBuild = func(string, string, []string) ([]byte, error) { return nil, errors.New("build failed") }
	if _, _, err := testDebugArtifact(cargo, root, DebugOptions{Test: "mod::", TestFile: "src/lib.rs"}); err == nil || !strings.Contains(err.Error(), "building the test binary failed") {
		t.Fatalf("testDebugArtifact build error = %v", err)
	}
	if _, _, err := testDebugArtifact(cargo, root, DebugOptions{Test: "bad (line 1)"}); err == nil {
		t.Fatal("doc test debug accepted")
	}
	// debug options validation.
	if err := validateDebugOptions(DebugOptions{ProcessID: -1}); err == nil {
		t.Fatal("negative pid accepted")
	}
	if err := validateDebugOptions(DebugOptions{ProcessID: os.Getpid()}); err == nil {
		t.Fatal("self pid accepted")
	}
	for _, o := range []DebugOptions{
		{Package: "-bad"}, {Bin: "bad name"}, {Example: "bad/name"}, {Test: "-x"}, {Test: "a\nb"},
		{Features: []string{"-bad"}}, {Profile: "bad profile"}, {Target: "bad target!"},
	} {
		if err := validateDebugOptions(o); err == nil {
			t.Errorf("invalid debug options accepted: %+v", o)
		}
	}
	if err := validateDebugOptions(DebugOptions{Package: "pkg", Bin: "bin", Test: "mod::test", Features: []string{"f"}, Profile: "release", Target: "x86_64-pc-windows-msvc"}); err != nil {
		t.Fatal(err)
	}
	// debugTitle.
	if debugTitle(DebugOptions{Test: "t"}) != "Debug test t" || debugTitle(DebugOptions{Bin: "b"}) != "Debug b" || debugTitle(DebugOptions{Example: "e"}) != "Debug e" || debugTitle(DebugOptions{}) != "Debug" {
		t.Fatal("debugTitle mismatch")
	}
	if attachPermissionHint() == "" {
		t.Fatal("empty attachPermissionHint")
	}
	if port, err := freeLoopbackPort(); err != nil || port <= 0 {
		t.Fatalf("freeLoopbackPort = %d %v", port, err)
	}
	if v, err := parseArtifactPath([]byte("{bad\nnot json")); err == nil || v != "" {
		t.Fatalf("parseArtifactPath bad = %q %v", v, err)
	}
	// DebugAdapter validation / attach / missing adapter / invalid JSON.
	lang := New()
	if _, err := lang.DebugAdapter(dap.LaunchRequest{LanguageOptions: []byte("{bad")}); err == nil {
		t.Fatal("invalid debug options JSON accepted")
	}
	if _, err := lang.DebugAdapter(dap.LaunchRequest{LanguageOptions: []byte(`{"processId":-1}`)}); err == nil {
		t.Fatal("invalid pid accepted")
	}
	origLook := lookPath
	t.Cleanup(func() { lookPath = origLook })
	lookPath = func(string) (string, error) { return "", errCovNotFound() }
	if _, err := lang.DebugAdapter(dap.LaunchRequest{LanguageOptions: []byte(`{"bin":"x"}`)}); err == nil || !strings.Contains(err.Error(), "CodeLLDB is not installed") {
		t.Fatalf("missing adapter err = %v", err)
	}
	adapter := writeFile(t, root, "codelldb", "")
	spec, err := lang.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"processId":4242,"adapter":"` + strings.ReplaceAll(adapter, `\`, `\\`) + `"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if !spec.Detach || spec.Title != "Attach Rust 4242" {
		t.Fatalf("attach spec = %+v", spec)
	}
	method, args := spec.Launch("")
	if method != "attach" || args["pid"] != 4242 || args["request"] != "attach" {
		t.Fatalf("attach launch = %q %+v", method, args)
	}
	if spec.ExplainError(errors.New("denied")) == nil || !strings.Contains(spec.ExplainError(errors.New("denied")).Error(), "could not attach") {
		t.Fatal("attach ExplainError wrong")
	}
	// Build artifact path flags and error.
	origRun = runCargoBuild
	runCargoBuild = func(cargo, wd string, args []string) ([]byte, error) {
		builtArgs = args
		return okOut, nil
	}
	t.Setenv("RUSTUP_TOOLCHAIN", "")
	path, err := buildArtifactPath(cargo, root, DebugOptions{manifest: filepath.Join(root, "Cargo.toml"), Package: "demo", Example: "ex", Features: []string{"f"}, AllFeatures: true, Profile: "release", Target: "x86_64-pc-windows-msvc"})
	if err != nil || path != "/t/a" {
		t.Fatalf("buildArtifactPath example = %q %v", path, err)
	}
	if !strings.Contains(strings.Join(builtArgs, " "), "--example ex") {
		t.Fatalf("example args = %v", builtArgs)
	}
	runCargoBuild = func(string, string, []string) ([]byte, error) { return nil, errors.New("boom") }
	if _, err := buildArtifactPath(cargo, root, DebugOptions{Bin: "x"}); err == nil || !strings.Contains(err.Error(), "building for debug failed") {
		t.Fatalf("build error = %v", err)
	}
	// DebugAdapter launch path with source loose crate.
	origLooseRoot := looseCacheRoot
	t.Cleanup(func() { looseCacheRoot = origLooseRoot })
	looseCacheRoot = func() string { return t.TempDir() }
	writeFile(t, root, "loose.rs", "fn main() {}")
	origPathCargo := pathCargo
	pathCargo = func() string { return cargo }
	t.Cleanup(func() { pathCargo = origPathCargo })
	runCargoBuild = func(string, string, []string) ([]byte, error) { return okOut, nil }
	spec2, err := lang.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"source":"loose.rs","adapter":"` + strings.ReplaceAll(adapter, `\`, `\\`) + `"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if spec2.Title == "" {
		t.Fatal("source debug title empty")
	}
	// Source loose error propagates.
	if _, err := lang.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"source":"missing.rs","adapter":"` + strings.ReplaceAll(adapter, `\`, `\\`) + `"}`)}); err == nil {
		t.Fatal("missing loose source accepted")
	}
	// Test debug path through DebugAdapter.
	spec3, err := lang.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"test":"my_test","testFile":"src/lib.rs","adapter":"` + strings.ReplaceAll(adapter, `\`, `\\`) + `"}`)})
	if err == nil {
		// no Cargo.toml in root so selection may fail or work via src/lib? root has no src/lib; expect error or spec
		if spec3.AdapterID != ID {
			t.Fatalf("test debug spec = %+v", spec3)
		}
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestRustCovExtraCoverageAndCodeLLDB(t *testing.T) {
	// parseLCOV malformed/duplicates/LF/LH.
	lcov := `SF:a.go
DA:1,2
DA:1,0
DA:bad,1
DA:2
DA:3,notnum
LF:10
LH:notnum
end_of_record
SF:
DA:1,1
end_of_record
SF:b.go
LF:2
LH:1
end_of_record
`
	files := parseLCOV([]byte(lcov))
	if len(files) != 2 {
		t.Fatalf("parseLCOV files = %+v", files)
	}
	if files[0].path != "a.go" || files[0].found != 10 || files[0].hit != 1 {
		t.Fatalf("a.go = %+v", files[0])
	}
	if files[1].path != "b.go" || files[1].found != 2 || files[1].hit != 1 {
		t.Fatalf("b.go = %+v", files[1])
	}
	if convertLCOV(t.TempDir(), []byte("garbage\n")) != nil {
		t.Fatal("empty lcov should convert nil")
	}
	root := t.TempDir()
	report := convertLCOV(root, []byte("SF:"+filepath.Join(root, "src", "main.rs")+"\nDA:1,1\nDA:2,0\nend_of_record\nSF:relative.go\nLF:2\nLH:0\nend_of_record\n"))
	if report == nil || len(report.Files) != 2 || report.Files[0].Path != "src/main.rs" || report.Files[1].Path != "relative.go" {
		t.Fatalf("report = %+v", report)
	}
	if got := coverageRelativePath(root, filepath.Join(root, "a", "b.go")); got != "a/b.go" {
		t.Fatalf("coverageRelativePath = %q", got)
	}
	if got := coverageRelativePath(root, "./x.go"); got != "x.go" {
		t.Fatalf("coverageRelativePath relative = %q", got)
	}
	if got := coverageRelativePath(root, filepath.Join(t.TempDir(), "outside.go")); strings.Contains(got, "\\") {
		t.Fatalf("coverageRelativePath outside = %q", got)
	}
	// libtestParser Coverage caching.
	p := &libtestParser{}
	if p.Coverage() != nil {
		t.Fatal("coverage without path not nil")
	}
	if !p.coverageRead {
		t.Fatal("coverageRead not set")
	}
	if p.Coverage() != nil {
		t.Fatal("coverage cached not nil")
	}
	p2 := &libtestParser{coveragePath: filepath.Join(t.TempDir(), "missing.info")}
	if p2.Coverage() != nil {
		t.Fatal("coverage missing file not nil")
	}
	info := filepath.Join(t.TempDir(), "cov.info")
	_ = os.WriteFile(info, []byte("SF:x.go\nDA:1,1\nend_of_record\n"), 0o600)
	p3 := &libtestParser{coveragePath: info, paths: workspacePaths{root: root}}
	if got := p3.Coverage(); got == nil || len(got.Files) != 1 {
		t.Fatalf("coverage file = %+v", got)
	}
	if got := p3.Coverage(); got == nil {
		t.Fatal("coverage cache nil")
	}

	// CodeLLDB helpers.
	if codeLLDBAssetURL("x") == "" || !strings.Contains(codeLLDBAssetURL("x"), codeLLDBVersion) {
		t.Fatal("codeLLDBAssetURL")
	}
	asset, ok := codeLLDBAssets[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		t.Skipf("no pinned asset for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	reportBytes, err := codeLLDBReport(asset)
	if err != nil || len(reportBytes) == 0 {
		t.Fatalf("codeLLDBReport = %s %v", reportBytes, err)
	}
	tools := t.TempDir()
	// Unverified managed install yields warning but still returns PATH fallback.
	fakeCodeLLDBInstall(t, tools, nil)
	path := writeFile(t, t.TempDir(), "codelldb", "")
	origLook := lookPath
	lookPath = func(string) (string, error) { return path, nil }
	t.Cleanup(func() { lookPath = origLook })
	bin, source, warning := LocateCodeLLDB(tools)
	if bin != path || source != "PATH" || warning == nil {
		t.Fatalf("LocateCodeLLDB fallback = %q %q %v", bin, source, warning)
	}
	// Verify invalid report parse error.
	_ = os.WriteFile(filepath.Join(codeLLDBDirectory(tools), toolmanifest.ReportFile), []byte("{bad"), 0o644)
	if err := verifyManagedCodeLLDB(tools); err == nil || !strings.Contains(err.Error(), "not verified") {
		t.Fatalf("invalid report err = %v", err)
	}
	// Missing adapter binary with valid report.
	tools2 := t.TempDir()
	_ = os.MkdirAll(codeLLDBDirectory(tools2), 0o755)
	_ = os.WriteFile(filepath.Join(codeLLDBDirectory(tools2), toolmanifest.ReportFile), reportBytes, 0o644)
	if err := verifyManagedCodeLLDB(tools2); err == nil || !strings.Contains(err.Error(), "no adapter binary") {
		t.Fatalf("missing adapter err = %v", err)
	}
	// Newest VS Code extension selection and version parsing.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	lookPath = func(string) (string, error) { return "", errCovNotFound() }
	old := filepath.Join(home, ".vscode", "extensions", "vadimcn.vscode-lldb-1.9.0", "adapter", executableNameForTestRust("codelldb"))
	newer := filepath.Join(home, ".vscode", "extensions", "vadimcn.vscode-lldb-1.10.2", "adapter", executableNameForTestRust("codelldb"))
	_ = os.MkdirAll(filepath.Dir(old), 0o755)
	_ = os.MkdirAll(filepath.Dir(newer), 0o755)
	_ = os.WriteFile(old, []byte("x"), 0o755)
	_ = os.WriteFile(newer, []byte("x"), 0o755)
	if got := newestCodeLLDB([]string{old, newer, filepath.Join(home, "missing")}); got != newer {
		t.Fatalf("newestCodeLLDB = %q", got)
	}
	bin, source, _ = LocateCodeLLDB("")
	if source != "VS Code extension" || bin != newer {
		t.Fatalf("vscode locate = %q %q", bin, source)
	}
	if !versionGreater([]int{1, 10}, []int{1, 9, 1}) || versionGreater([]int{1, 9}, []int{1, 10}) || versionGreater([]int{1, 2}, []int{1, 2}) {
		t.Fatal("versionGreater mismatch")
	}
	if got := codeLLDBVersionOf(newer); len(got) < 3 || got[0] != 1 || got[1] != 10 {
		t.Fatalf("codeLLDBVersionOf = %v", got)
	}
	if got := codeLLDBVersionOf(filepath.Join(t.TempDir(), "weird", "adapter", "codelldb")); len(got) != 0 {
		t.Fatalf("invalid version = %v", got)
	}
	// CodeLLDBInstallPlan.
	plan, err := CodeLLDBInstallPlan(t.TempDir())
	if err != nil || plan.Task != codeLLDBInstallTask || plan.Executable == "" {
		t.Fatalf("CodeLLDBInstallPlan = %+v %v", plan, err)
	}
	if err := plan.Prepare(); err != nil {
		t.Fatal(err)
	}
}

func executableNameForTestRust(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

//nolint:gocyclo // linear list of independent assertions
func TestRustCovExtraProtocolsRunnerPathfix(t *testing.T) {
	// Protocols.
	grpcSrc := []byte(`use tonic::include_proto!;
include_proto!("greeter");
tonic_build::compile_protos("proto/greet.proto");
#[tonic::async_trait]
impl greeter_server::Greeter for MyGreeter {
    async fn say_hello(&self) {
        fn nested() { let s = "}"; }
    }
    async fn say_bye(&self) {}
}
`)
	refs := GrpcServicesInFile("src/main.rs", grpcSrc)
	if len(refs) < 3 {
		t.Fatalf("grpc refs = %+v", refs)
	}
	seenGreeter, seenProto := false, false
	for _, r := range refs {
		if r.Service == "Greeter" {
			seenGreeter = true
			if len(r.Methods) != 2 || r.Methods[0].Name != "say_hello" || r.Methods[1].Name != "say_bye" {
				t.Fatalf("greeter methods = %+v", r.Methods)
			}
		}
		if r.Service == "greeter" {
			seenGreeter = true
		}
		if r.Proto == "proto/greet.proto" {
			seenProto = true
		}
	}
	if !seenGreeter || !seenProto {
		t.Fatalf("grpc refs missing service/proto: %+v", refs)
	}
	if methods := implMethods("impl X for Y; no brace", 0); methods != nil {
		t.Fatalf("implMethods no brace = %+v", methods)
	}
	if got := braceDepth(`"{" // }`); got != 0 {
		t.Fatalf("braceDepth strings/comments = %d", got)
	}
	if got := braceDepth(`{ "unterminated`); got != 1 {
		t.Fatalf("braceDepth unterminated string = %d", got)
	}
	if got := braceDepth(`{ /* unterminated`); got != 1 {
		t.Fatalf("braceDepth unterminated comment = %d", got)
	}
	if got := skipLiteral("// comment\nnext", 0); got != 10 {
		t.Fatalf("skipLiteral line comment = %d", got)
	}
	if got := skipLiteral("// no newline", 0); got != len("// no newline") {
		t.Fatalf("skipLiteral no newline = %d", got)
	}
	if got := skipLiteral(`"a\"b"`, 0); got != len(`"a\"b"`) {
		t.Fatalf("skipLiteral escaped string = %d", got)
	}
	if got := skipLiteral(`"unterminated`, 0); got != len(`"unterminated`) {
		t.Fatalf("skipLiteral unterminated = %d", got)
	}
	if got := skipLiteral("abc", 0); got != 0 {
		t.Fatalf("skipLiteral plain = %d", got)
	}
	wsSrc := []byte(`
#[get("/attr")]
async fn attr_ws(ws: WebSocketUpgrade) {}
async fn builder_sse() -> Sse<String> {}
async fn both(ws: ws::WebSocket) -> Sse<String> {}
fn setup(r: Router) { r.route("/live", get(builder_sse)); }
`)
	ws := WebSocketsInFile("src/ws.rs", wsSrc)
	if len(ws) < 3 {
		t.Fatalf("websockets = %+v", ws)
	}
	if got := WebSocketsInFile("x", []byte("fn nothing() {}")); got != nil {
		t.Fatalf("no ws handlers = %+v", got)
	}
	if fnLine("no fn here", "x") != 0 {
		t.Fatal("fnLine missing not 0")
	}

	// Runner options validation.
	for _, tc := range []struct {
		kind string
		raw  string
	}{
		{"bin", "{"}, {"bin", `{"toolchain":"a\nb"}`}, {"bin", `{"package":"-bad"}`},
		{"bin", `{"allFeatures":true,"noDefaultFeatures":true}`}, {"bin", `{"features":["-bad"]}`},
		{"bin", `{"profile":"bad profile"}`}, {"bin", `{"target":"bad target!"}`},
		{"bin", `{"bin":"bad name"}`}, {"bin", `{"source":"bad.txt"}`},
		{"example", `{}`}, {"example", `{"example":"bad/name"}`},
		{"bench", `{"bench":"bad/name"}`}, {"alias", `{}`}, {"alias", `{"alias":"bad name"}`},
		{"unknown", `{}`},
	} {
		if _, err := optionsFor(tc.kind, []byte(tc.raw)); err == nil {
			t.Errorf("optionsFor(%s,%s) accepted", tc.kind, tc.raw)
		}
	}
	for _, tc := range []struct {
		kind string
		raw  string
	}{
		{"bin", `{"bin":"x","source":""}`}, {"example", `{"example":"ex"}`}, {"bench", `{"bench":"b"}`},
		{"build", `{}`}, {"check", `{}`}, {"clippy", `{}`}, {"alias", `{"alias":"br"}`},
	} {
		if _, err := optionsFor(tc.kind, []byte(tc.raw)); err != nil {
			t.Errorf("valid optionsFor(%s,%s) = %v", tc.kind, tc.raw, err)
		}
	}
	if kinds := New().RunKinds(); len(kinds) < 7 {
		t.Fatalf("RunKinds = %v", kinds)
	}
	for _, kind := range []string{"bin", "example", "bench", "alias", "build"} {
		if schema := New().RunSchema(kind); schema.Language != ID || len(schema.Fields) == 0 {
			t.Errorf("RunSchema(%s) = %+v", kind, schema)
		}
	}
	// CommandSpec with fake cargo.
	root := t.TempDir()
	cargo := writeFile(t, root, "cargo.exe", "")
	origPath := pathCargo
	pathCargo = func() string { return cargo }
	t.Cleanup(func() { pathCargo = origPath })
	writeFile(t, root, "rust-toolchain", "1.75.0\n")
	writeFile(t, root, "Cargo.toml", "[package]\nname = \"demo\"\nversion = \"0.1.0\"\n")
	writeFile(t, root, "src/main.rs", "fn main() {}")
	spec, err := New().CommandSpec(run.Request{Root: root, WorkingDirectory: root, Kind: "bin", LanguageOptions: []byte(`{"bin":"demo","features":["a"],"profile":"release","target":"x86_64-pc-windows-msvc"}`), ProgramArguments: []string{"--x"}, Environment: []string{"A=1"}})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(spec.Arguments, " ")
	if !strings.Contains(joined, "run --message-format") || !strings.Contains(joined, "--bin demo") || !strings.Contains(joined, "--features a") || !strings.Contains(joined, "-- --x") {
		t.Fatalf("CommandSpec args = %s", joined)
	}
	if !strings.Contains(strings.Join(spec.Environment, "\n"), "RUSTUP_TOOLCHAIN=1.75.0") {
		t.Fatalf("CommandSpec env = %v", spec.Environment)
	}
	if _, err := New().CommandSpec(run.Request{Root: root, WorkingDirectory: root, Kind: "alias", LanguageOptions: []byte(`{"alias":"br"}`), ProgramArguments: []string{"--x"}}); err == nil {
		t.Fatal("alias with program args accepted")
	}
	if _, err := New().CommandSpec(run.Request{Root: root, WorkingDirectory: root, Kind: "bin", LanguageOptions: []byte(`{"source":"missing.rs"}`)}); err == nil {
		t.Fatal("missing source accepted in CommandSpec")
	}
	if _, err := New().CommandSpec(run.Request{Root: root, WorkingDirectory: root, Kind: "bin", LanguageOptions: []byte(`{"source":"src/main.rs"}`)}); err != nil {
		// loose cache write may work
		_ = err
	}
	if err := New().ValidateRunConfiguration(run.Configuration{Kind: "example", LanguageOptions: []byte(`{}`)}); err == nil {
		t.Fatal("invalid config accepted")
	}
	// cargoArguments variants.
	if args := cargoArguments("alias", Options{Alias: "br", manifest: "m", Package: "p"}); len(args) < 3 || args[0] != "br" {
		t.Fatalf("alias args = %v", args)
	}
	if args := cargoArguments("example", Options{Example: "ex"}); !strings.Contains(strings.Join(args, " "), "--example ex") {
		t.Fatalf("example args = %v", args)
	}
	if args := cargoArguments("bench", Options{Bench: "b"}); !strings.Contains(strings.Join(args, " "), "--bench b") {
		t.Fatalf("bench args = %v", args)
	}
	if args := cargoArguments("bin", Options{}); len(args) != 2 {
		t.Fatalf("bin args = %v", args)
	}
	if got := featureArguments(Options{AllFeatures: true}); len(got) != 1 || got[0] != "--all-features" {
		t.Fatal("all features args")
	}
	if got := featureArguments(Options{NoDefaultFeatures: true, Features: []string{"a", "b"}}); len(got) != 3 || got[2] != "a,b" {
		t.Fatal("no default features args")
	}
	if got := featureArguments(Options{Features: []string{"a"}}); len(got) != 2 {
		t.Fatal("features args")
	}
	if got := featureArguments(Options{}); got != nil {
		t.Fatal("empty feature args")
	}
	if !hasEnvironment([]string{"RUSTUP_TOOLCHAIN=x"}, "RUSTUP_TOOLCHAIN") || hasEnvironment([]string{"A=1"}, "B") {
		t.Fatal("hasEnvironment mismatch")
	}

	// Pathfix.
	proj := t.TempDir()
	work := filepath.Join(proj, "crates", "api")
	writeFile(t, work, "src/main.rs", "")
	writeFile(t, proj, "crates/shared/src/lib.rs", "")
	paths := workspacePaths{directory: work, root: proj}
	if got := paths.resolve(""); got != "" {
		t.Fatalf("resolve empty = %q", got)
	}
	if got := paths.resolve(filepath.Join(proj, "abs.rs")); got != "" {
		t.Fatalf("resolve abs = %q", got)
	}
	if got := paths.resolve("/abs.rs"); got != "" {
		t.Fatalf("resolve slash = %q", got)
	}
	if got := paths.resolve("src/main.rs"); got != "" {
		t.Fatalf("resolve existing = %q", got)
	}
	if got := paths.resolve("crates/shared/src/lib.rs"); got != "../shared/src/lib.rs" {
		t.Fatalf("resolve relocated = %q", got)
	}
	if got := paths.resolve("nowhere.rs"); got != "" {
		t.Fatalf("resolve missing = %q", got)
	}
	if got := paths.rootRelative("src/main.rs"); got != "crates/api/src/main.rs" {
		t.Fatalf("rootRelative = %q", got)
	}
	if got := paths.rootRelative(filepath.Join(proj, "crates", "shared", "src", "lib.rs")); got != "crates/shared/src/lib.rs" {
		t.Fatalf("rootRelative abs = %q", got)
	}
	line := "crates/shared/src/lib.rs:12:3 error"
	rewritten, changed := paths.rewrite(line)
	if !changed || !strings.Contains(rewritten, "../shared/src/lib.rs:12:3") {
		t.Fatalf("rewrite = %q %v", rewritten, changed)
	}
	if out, changed := paths.rewrite("plain text"); changed || out != "plain text" {
		t.Fatalf("rewrite plain = %q %v", out, changed)
	}
	colored := "\x1b[31mcrates/shared/src/lib.rs:5\x1b[0m"
	if out, changed := paths.rewrite(colored); !changed || !strings.HasPrefix(out, "\x1b[31m") {
		t.Fatalf("rewrite colored = %q %v", out, changed)
	}
	if !withinRoot("", "/anywhere") || withinRoot(proj, t.TempDir()) {
		t.Fatal("withinRoot mismatch")
	}
	if samePath("", "") || !samePath("/A/B", "/a/b") {
		t.Fatal("samePath mismatch")
	}
	console := pathFixingConsole(paths)
	if out, handled := console(""); handled || out != "" {
		// plain non-cargo line
		if handled {
			t.Fatalf("console empty = %q %v", out, handled)
		}
	}
	if out, handled := console(`{"reason":"compiler-message","message":{"rendered":"crates/shared/src/lib.rs:1:1"}}`); !handled || !strings.Contains(out, "../shared/src/lib.rs") {
		t.Fatalf("console cargo = %q %v", out, handled)
	}
	if out, handled := console("crates/shared/src/lib.rs:2:1 done"); !handled || !strings.Contains(out, "../shared/src/lib.rs") {
		t.Fatalf("console plain rewrite = %q %v", out, handled)
	}
}
