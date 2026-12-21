package python

import (
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

func covWriteFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func covFakeInterpreter(t *testing.T, dir string) string {
	t.Helper()
	name := "python"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return covWriteFile(t, filepath.Join(dir, "bin", name), "fake")
}

//nolint:gocyclo // linear list of independent assertions
func TestPythonCovExtraInterpreter(t *testing.T) {
	root := t.TempDir()
	if isInterpreter("") || isInterpreter(filepath.Join(root, "missing")) || isInterpreter(root) {
		t.Fatal("isInterpreter accepted empty/missing/dir")
	}
	// WindowsApps alias rejected on Windows.
	alias := covWriteFile(t, filepath.Join(t.TempDir(), "WindowsApps", "python.exe"), "x")
	if runtime.GOOS == "windows" && isInterpreter(alias) {
		t.Fatal("WindowsApps alias accepted")
	}
	if environmentInterpreter(root) != "" {
		t.Fatal("environmentInterpreter in empty dir")
	}
	venv := filepath.Join(root, ".venv")
	py := covFakeInterpreter(t, venv)
	if runtime.GOOS == "windows" {
		// fake interpreter wrote under bin; environmentInterpreter uses Scripts on Windows
		covWriteFile(t, filepath.Join(venv, "Scripts", "python.exe"), "fake")
		py = filepath.Join(venv, "Scripts", "python.exe")
	}
	if got := environmentInterpreter(venv); got != py {
		t.Fatalf("environmentInterpreter = %q want %q", got, py)
	}

	// DiscoverInterpreters.
	origLook := lookPath
	origProbe := probeInterpreter
	t.Cleanup(func() { lookPath = origLook; probeInterpreter = origProbe })
	lookPath = func(name string) (string, error) {
		if name == pathInterpreterNames()[0] {
			return "/nonexistent/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
	t.Setenv("VIRTUAL_ENV", "")
	t.Setenv("UV_PROJECT_ENVIRONMENT", "")
	t.Setenv("POETRY_VIRTUALENVS_PATH", "")
	if got := DiscoverInterpreters(root, root); len(got) != 1 || got[0].Source != "project" {
		t.Fatalf("discover project = %+v", got)
	}
	outside := t.TempDir()
	if runtime.GOOS == "windows" {
		covWriteFile(t, filepath.Join(outside, "Scripts", "python.exe"), "fake")
	} else {
		covFakeInterpreter(t, outside)
	}
	t.Setenv("VIRTUAL_ENV", outside)
	got := DiscoverInterpreters(root, root)
	foundVirtual := false
	for _, candidate := range got {
		if candidate.Source == "VIRTUAL_ENV" {
			foundVirtual = true
			if candidate.Problem == "" {
				t.Fatal("outside VIRTUAL_ENV has no problem")
			}
		}
	}
	if !foundVirtual {
		t.Fatalf("VIRTUAL_ENV candidate missing: %+v", got)
	}
	t.Setenv("VIRTUAL_ENV", venv)
	for _, candidate := range DiscoverInterpreters(root, root) {
		if candidate.Source == "VIRTUAL_ENV" && candidate.Problem != "" {
			t.Fatalf("inside VIRTUAL_ENV flagged: %+v", candidate)
		}
	}
	// uv managed environment relative to project.
	uvEnv := filepath.Join(root, "uv-env")
	if runtime.GOOS == "windows" {
		covWriteFile(t, filepath.Join(uvEnv, "Scripts", "python.exe"), "fake")
	} else {
		covFakeInterpreter(t, uvEnv)
	}
	t.Setenv("UV_PROJECT_ENVIRONMENT", "uv-env")
	foundUV := false
	for _, candidate := range DiscoverInterpreters(root, root) {
		if candidate.Source == "uv" && candidate.Problem != "" {
			foundUV = true
		}
	}
	if !foundUV {
		t.Fatalf("uv managed env missing: %+v", DiscoverInterpreters(root, root))
	}
	t.Setenv("UV_PROJECT_ENVIRONMENT", "")
	// Poetry environments.
	poetryBase := filepath.Join(t.TempDir(), "pv")
	poetryDir := filepath.Join(poetryBase, "myproj-abc-py3.11")
	if runtime.GOOS == "windows" {
		covWriteFile(t, filepath.Join(poetryDir, "Scripts", "python.exe"), "fake")
	} else {
		covFakeInterpreter(t, poetryDir)
	}
	_ = os.MkdirAll(filepath.Join(poetryBase, "other-123"), 0o755)
	covWriteFile(t, filepath.Join(poetryBase, "file.txt"), "x")
	projDir := filepath.Join(t.TempDir(), "myproj")
	_ = os.MkdirAll(projDir, 0o755)
	t.Setenv("POETRY_VIRTUALENVS_PATH", poetryBase)
	if dirs := poetryEnvironments(projDir); len(dirs) != 1 || dirs[0] != poetryDir {
		t.Fatalf("poetryEnvironments = %v", dirs)
	}
	// poetry.toml path relative and absolute, and missing base.
	poetryProj := filepath.Join(t.TempDir(), "My_Proj")
	relBase := filepath.Join(poetryProj, "venvs")
	if runtime.GOOS == "windows" {
		covWriteFile(t, filepath.Join(relBase, "my-proj-1", "Scripts", "python.exe"), "fake")
	} else {
		covFakeInterpreter(t, filepath.Join(relBase, "my-proj-1"))
	}
	covWriteFile(t, filepath.Join(poetryProj, "poetry.toml"), "[virtualenvs]\npath = \"venvs\"\n")
	t.Setenv("POETRY_VIRTUALENVS_PATH", "")
	if base := poetryVirtualenvsPath(poetryProj); base != relBase {
		t.Fatalf("poetryVirtualenvsPath relative = %q want %q", base, relBase)
	}
	if dirs := poetryEnvironments(poetryProj); len(dirs) != 1 {
		t.Fatalf("poetry environments relative = %v", dirs)
	}
	covWriteFile(t, filepath.Join(poetryProj, "poetry.toml"), "[virtualenvs]\npath = \""+strings.ReplaceAll(poetryBase, `\`, `\\`)+"\"\n")
	if base := poetryVirtualenvsPath(poetryProj); base != poetryBase {
		t.Fatalf("poetryVirtualenvsPath abs = %q", base)
	}
	if got := poetryEnvironments(t.TempDir()); got != nil {
		t.Fatalf("poetry environments no base = %v", got)
	}
	if got := poetryProjectPrefix(projDir); got != "myproj" {
		t.Fatalf("poetryProjectPrefix = %q", got)
	}
	if got := poetryProjectPrefix(filepath.Join(t.TempDir(), "My_Proj 1")); got != "my-proj-1" {
		t.Fatalf("poetryProjectPrefix special = %q", got)
	}
	// environmentRoots walks ancestors.
	if roots := environmentRoots(root, filepath.Join(root, "a", "b")); len(roots) != 1 {
		t.Fatalf("environmentRoots = %v", roots)
	}

	// ResolveInterpreter.
	if _, err := ResolveInterpreter(root, root, "relative/python"); err == nil {
		t.Fatal("relative explicit accepted")
	}
	if _, err := ResolveInterpreter(root, root, root+"\nbin"); err == nil {
		t.Fatal("newline explicit accepted")
	}
	if _, err := ResolveInterpreter(root, root, filepath.Join(root, "missing")); err == nil {
		t.Fatal("missing explicit accepted")
	}
	if found, err := ResolveInterpreter(root, root, py); err != nil || found.Source != "saved" || found.Path != filepath.Clean(py) {
		t.Fatalf("explicit resolve = %+v %v", found, err)
	}
	if workingDirectoryOr("", root) != root || workingDirectoryOr(root, "/x") != root {
		t.Fatal("workingDirectoryOr mismatch")
	}
	// No candidates when PATH lookPath fails and no environment.
	emptyRoot := t.TempDir()
	lookPath = func(string) (string, error) { return "", errors.New("not found") }
	if _, err := ResolveInterpreter(emptyRoot, emptyRoot, ""); err == nil {
		t.Fatal("no interpreter should fail")
	}
	// Project settings.
	if err := SetProjectInterpreter(root, "", "missing"); err == nil {
		t.Fatal("invalid project interpreter accepted")
	}
	unit := filepath.Join(root, "unit")
	_ = os.MkdirAll(unit, 0o755)
	if err := SetProjectInterpreter(root, unit, py); err != nil {
		t.Fatal(err)
	}
	if err := SetProjectInterpreter(root, "", py); err != nil {
		t.Fatal(err)
	}
	if got := ProjectInterpreter(root, unit); got != py {
		t.Fatalf("unit interpreter = %q", got)
	}
	if got := ProjectInterpreter(root, filepath.Join(root, "other")); got != py {
		t.Fatalf("project interpreter = %q", got)
	}
	if err := SetProjectInterpreter(root, unit, ""); err != nil {
		t.Fatal(err)
	}
	if err := SetProjectInterpreter(root, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(ProjectPythonSettingsFile))); !os.IsNotExist(err) {
		t.Fatal("empty project settings not removed")
	}
	covWriteFile(t, filepath.Join(root, filepath.FromSlash(ProjectPythonSettingsFile)), "{bad")
	if got := ProjectInterpreter(root, ""); got != "" {
		t.Fatalf("corrupt settings = %q", got)
	}
	// relativeDirectory/within/isDirectory/isFile.
	if got := relativeDirectory(root, unit); got != "unit" {
		t.Fatalf("relativeDirectory = %q", got)
	}
	if got := relativeDirectory(root, t.TempDir()); filepath.IsAbs(filepath.FromSlash(got)) == false && runtime.GOOS != "windows" {
		t.Fatalf("outside relativeDirectory = %q", got)
	}
	if !within(root, unit) || within(root, filepath.Join(root, "..", "x")) {
		t.Fatal("within mismatch")
	}
	if !isDirectory(root) || isDirectory(py) || !isFile(py) || isFile(root) {
		t.Fatal("isDirectory/isFile mismatch")
	}

	// ProbeInterpreters and CheckRequiresPython.
	probed := ProbeInterpreters([]Interpreter{{Path: py}})
	if probed[0].Problem == "" {
		t.Fatal("missing probe should mark problem")
	}
	probeInterpreter = func(path string) (InterpreterInfo, error) {
		if path == "bad" {
			return InterpreterInfo{}, errors.New("no answer")
		}
		return InterpreterInfo{Version: "3.12.1", Architecture: "x86_64 64-bit", Packages: map[string]bool{"pytest": true}}, nil
	}
	probed = ProbeInterpreters([]Interpreter{{Path: "bad"}, {Path: "ok"}})
	if probed[0].Problem == "" || probed[1].Version != "3.12.1" || !probed[1].Packages["pytest"] || probed[1].Architecture == "" {
		t.Fatalf("probed = %+v", probed)
	}
	if _, err := readInterpreterInfo(filepath.Join(t.TempDir(), "missing-python")); err == nil {
		t.Fatal("readInterpreterInfo missing succeeded")
	}
	// Python version constraints.
	cases := []struct {
		version, requires string
		wantProblem       bool
	}{
		{"3.11.2", "", false},
		{"", ">=3.8", false},
		{"3.11.2", ">=3.8,<4", false},
		{"3.7.0", ">=3.8", true},
		{"3.11.2", "==3.11.*", false},
		{"3.12.0", "==3.11.*", true},
		{"3.12.0", "!=3.11.*", false},
		{"3.11.5", "!=3.11.*", true},
		{"3.11.0", "~=3.10", false},
		{"3.9.0", "~=3.10", true},
		{"3.10.5", "~=3.10.1", false},
		{"3.11.0", "~=3.10.1", true},
		{"3.10.1", "~=3.10.1", false},
		{"3.11.0", "~=3", false},
		{"3.11.0", "unknown", false},
		{"3.11.0", ">=abc", false},
		{"3.11.0", "===3.11.0", false},
		{"3.10.0", ">3.11,<3.12", true},
		{"3.11.0", "<=3.11", false},
		{"3.11.0", "<3.11", true},
	}
	for _, tc := range cases {
		got := CheckRequiresPython(tc.version, tc.requires)
		if (got != "") != tc.wantProblem {
			t.Errorf("CheckRequiresPython(%q,%q) = %q", tc.version, tc.requires, got)
		}
	}
	// FlagIncompatible appends to existing problem and skips empty version.
	flagged := FlagIncompatible([]Interpreter{{Version: "", Problem: "keep"}, {Version: "3.7.0", Problem: "existing"}}, ">=3.8")
	if flagged[0].Problem != "keep" || !strings.HasPrefix(flagged[1].Problem, "existing; Python 3.7.0") {
		t.Fatalf("flagged = %+v", flagged)
	}
	if flagged := FlagIncompatible([]Interpreter{{Version: "3.7.0"}}, ""); flagged[0].Problem != "" {
		t.Fatal("empty requires flagged")
	}
	// parsePythonVersion/versionCompare/prefixMatch edges.
	for _, bad := range []string{"", "   ", "a.b", ".3"} {
		if _, ok := parsePythonVersion(bad); ok {
			t.Errorf("parsePythonVersion(%q) accepted", bad)
		}
	}
	if parts, ok := parsePythonVersion("3.13.0rc1"); !ok || len(parts) != 3 || parts[1] != 13 || parts[2] != 0 {
		t.Fatalf("rc version = %v %v", parts, ok)
	}
	if versionCompare([]int{3}, []int{3, 0, 0}) != 0 || versionCompare([]int{3, 1}, []int{3, 2}) != -1 || versionCompare([]int{3, 3}, []int{3, 2}) != 1 {
		t.Fatal("versionCompare mismatch")
	}
	if prefixMatch([]int{3}, []int{3, 1}) || !prefixMatch([]int{3, 1}, []int{3}) {
		t.Fatal("prefixMatch mismatch")
	}
	if _, known := clauseSatisfied([]int{3, 11}, "nonsense"); known {
		t.Fatal("unknown clause known")
	}
	// RequiresPython from pyproject.
	pyproj := t.TempDir()
	covWriteFile(t, filepath.Join(pyproj, "pyproject.toml"), "[project]\nrequires-python = \">=3.9\"\n")
	if got := RequiresPython(pyproj); got != ">=3.9" {
		t.Fatalf("RequiresPython = %q", got)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestPythonCovExtraDependenciesPyproject(t *testing.T) {
	root := t.TempDir()
	covWriteFile(t, filepath.Join(root, "pyproject.toml"), `[project]
name = "Demo"
requires-python = ">=3.10"
dependencies = [
  "Requests>=2.0", # comment
  "validators==0.22",
  "flask ; python_version >= '3.8'",
]
[project.optional-dependencies]
dev = ["pytest==8.1.0", "black>=24"]
[tool.poetry.dependencies]
python = "^3.11"
Django = "^4.2"
localdep = { version = "1.2.3" }
gitdep = { git = "https://example.com/x" }
[tool.poetry.dev-dependencies]
pytest = "^8.0"
[tool.poetry.group.test.dependencies]
mock = "5.0"
[tool.poetry.group.docs.dependencies]
mkdocs = "1.5"
[dependency-groups]
test = ["coverage==7.4"]
custom = ["ruff>=0.5"]
`)
	covWriteFile(t, filepath.Join(root, "requirements.txt"), "# comment\n-r other.txt\nrequests[socks]==2.31.0 # inline\nhttps://example.com/pkg.whl\nsome @ https://example.com/a.whl\ndjango==4.2 ; python_version > '3'\nnaked\n")
	covWriteFile(t, filepath.Join(root, "requirements-dev.txt"), "pytest==8.1.0\n")
	covWriteFile(t, filepath.Join(root, "poetry.lock"), `[[package]]
name = "requests"
version = "2.32.3"
[package.dependencies]
urllib3 = "*"
[[package]]
name = "editable-pkg"
version = "1.0.0"
source = { editable = "." }
[[package]]
name = "virtual-pkg"
version = "1.0.0"
source = { virtual = "." }
[[package]]
name = "nover"
version = ""
`)
	deps := DeclaredDependencies(root)
	bySourceName := map[string]DeclaredDependency{}
	for _, dep := range deps {
		bySourceName[dep.Source+":"+dep.Name] = dep
	}
	if d := bySourceName["pyproject.toml:requests"]; d.Version == "" && d.Spec == "" {
		t.Fatalf("pyproject requests = %+v", d)
	}
	if _, ok := bySourceName["pyproject.toml:flask"]; !ok {
		t.Fatalf("flask dep missing: %+v", deps)
	}
	if d := bySourceName["pyproject.toml:pytest"]; d.Version != "8.1.0" && d.Spec != "8.1.0" {
		// from optional or requirements-dev; either way should exist
		t.Fatalf("pytest dep = %+v", d)
	}
	if _, ok := bySourceName["pyproject.toml:python"]; ok {
		t.Fatal("poetry python constraint exposed as dependency")
	}
	if d := bySourceName["pyproject.toml:django"]; d.Spec != "^4.2" || d.Version != "" {
		t.Fatalf("django poetry = %+v", d)
	}
	if d := bySourceName["pyproject.toml:localdep"]; d.Version != "1.2.3" {
		t.Fatalf("localdep = %+v", d)
	}
	if d := bySourceName["pyproject.toml:gitdep"]; d.Spec == "" || d.Version != "" {
		t.Fatalf("gitdep = %+v", d)
	}
	if d := bySourceName["pyproject.toml:mock"]; !d.Dev {
		t.Fatalf("poetry test group not dev: %+v", d)
	}
	if d := bySourceName["pyproject.toml:mkdocs"]; d.Dev {
		t.Fatalf("poetry docs group should not be marked dev: %+v", d)
	}
	if d := bySourceName["pyproject.toml:coverage"]; d.Version != "7.4" || !d.Dev {
		t.Fatalf("dependency group test = %+v", d)
	}
	if d := bySourceName["pyproject.toml:ruff"]; d.Dev {
		t.Fatalf("custom group marked dev: %+v", d)
	}
	if d := bySourceName["requirements.txt:requests"]; d.Version != "2.31.0" || d.Line != 3 || d.Dev {
		t.Fatalf("requirements requests = %+v", d)
	}
	if d := bySourceName["requirements.txt:django"]; d.Version != "4.2" || d.Line != 6 {
		t.Fatalf("requirements django = %+v", d)
	}
	if d := bySourceName["requirements-dev.txt:pytest"]; !d.Dev {
		t.Fatalf("requirements-dev not dev: %+v", d)
	}
	if bySourceName["pyproject.toml:requests"].Resolved != "2.32.3" && bySourceName["requirements.txt:requests"].Resolved != "2.32.3" {
		t.Fatalf("locked version not resolved: %+v", deps)
	}
	if _, ok := bySourceName["poetry.lock:editable-pkg"]; ok {
		t.Fatal("editable package exposed")
	}
	// Lock ordering: poetry.lock wins over uv.lock.
	covWriteFile(t, filepath.Join(root, "uv.lock"), "[[package]]\nname = \"uvonly\"\nversion = \"9.9\"\n")
	if locked := LockedVersions(root); locked["requests"] != "2.32.3" || locked["uvonly"] != "" {
		t.Fatalf("LockedVersions precedence = %v", locked)
	}
	// parseRequirementSpec / exactVersionOf / isDevRequirements / poetryVersion.
	if _, ok := parseRequirementSpec("pkg @ https://x"); ok {
		t.Fatal("direct url accepted")
	}
	if _, ok := parseRequirementSpec("   "); ok {
		t.Fatal("blank name accepted")
	}
	if d, ok := parseRequirementSpec("pkg[extra]==1.2.3"); !ok || d.Name != "pkg" || d.Version != "1.2.3" {
		t.Fatalf("extra req = %+v %v", d, ok)
	}
	if d, ok := parseRequirementSpec("pkg==1.0,<2"); !ok || d.Version != "1.0" || d.Spec != "==1.0,<2" {
		t.Fatalf("multi spec req = %+v %v", d, ok)
	}
	for spec, want := range map[string]string{"==1.2": "1.2", "===1.2": "1.2", "==1.*": "", ">=1": "", "==1,<2": "1", "==": ""} {
		if got := exactVersionOf(spec); got != want {
			t.Errorf("exactVersionOf(%q) = %q want %q", spec, got, want)
		}
	}
	for src, want := range map[string]bool{"requirements-dev.txt": true, "requirements-test.txt": true, "requirements-lint.txt": true, "requirements-docs.txt": true, "requirements.txt": false} {
		if got := isDevRequirements(src); got != want {
			t.Errorf("isDevRequirements(%q) = %v", src, got)
		}
	}
	for value, want := range map[string]string{`"1.2.3"`: "1.2.3", `{ version = "1.2.3" }`: "1.2.3", `{ git = "x" }`: "", `"^1.2"`: "", `{ version = ">=1" }`: "", `unquoted`: ""} {
		if got := poetryVersion(value); got != want {
			t.Errorf("poetryVersion(%q) = %q want %q", value, got, want)
		}
	}
	if got := quotedStrings(`"unclosed`); len(got) != 0 {
		t.Fatalf("quotedStrings unclosed = %v", got)
	}
	if got := quotedStrings(`a "one" b 'two' c`); len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Fatalf("quotedStrings = %v", got)
	}
	for group, want := range map[string]bool{"dev": true, "tests": true, "docs": true, "typecheck": true, "runtime": false, "custom": false} {
		if got := isDevGroup(group); got != want {
			t.Errorf("isDevGroup(%q) = %v", group, got)
		}
	}
	if got := normalizeDependencyName(` "My_Pkg.Name" `); got != "my-pkg-name" {
		t.Fatalf("normalizeDependencyName = %q", got)
	}
	// UnitName and HasManifest.
	if got := UnitName(project.Unit{Name: "name", Root: root}); got != "name" {
		t.Fatalf("UnitName = %q", got)
	}
	if got := UnitName(project.Unit{Root: root}); got != filepath.Base(root) {
		t.Fatalf("UnitName fallback = %q", got)
	}
	if !HasManifest(root) {
		t.Fatal("HasManifest pyproject false")
	}
	if HasManifest(t.TempDir()) {
		t.Fatal("HasManifest empty true")
	}
	// readManifest parses scripts and dev groups; requirementLines edge cases.
	manifestRoot := t.TempDir()
	covWriteFile(t, filepath.Join(manifestRoot, "pyproject.toml"), `[project]
name = "Demo"
dependencies = ["a>=1", "B<2"]
[project.scripts]
cli = "demo:main"
[tool.poetry]
name = "demo"
`)
	covWriteFile(t, filepath.Join(manifestRoot, "requirements.txt"), "pkg==1\n-e .\nhttp://x/y.whl\nhas space\n\n# c\n")
	m := readManifest(manifestRoot)
	if m.Name != "Demo" || m.Scripts["cli"] != "demo:main" || !m.Poetry || !m.hasDependency("a") || !m.hasDependency("b") {
		t.Fatalf("readManifest = %+v", m)
	}
	names := dependencyNames(m.Dependencies)
	if !names["a"] || !names["b"] {
		t.Fatalf("dependencyNames = %v", names)
	}
	if !m.hasDependency("A") {
		t.Fatal("hasDependency case-insensitive")
	}
	if got := requirementLines("pkg==1\n-e .\nhttp://x/y.whl\nhas space\n# c\n"); len(got) != 1 || got[0] != "pkg==1" {
		t.Fatalf("requirementLines = %v", got)
	}
	// DirectDependencies and language methods.
	lang := New()
	if lang.ID() != ID || lang.Name() != "Python" || !lang.ServersPerUnit() {
		t.Fatal("language identity mismatch")
	}
	if id, ok := lang.DocumentLanguageID("x.PY"); !ok || id != ID {
		t.Fatal("DocumentLanguageID py")
	}
	if _, ok := lang.DocumentLanguageID("x.txt"); ok {
		t.Fatal("DocumentLanguageID txt")
	}
	if deps := lang.DirectDependencies(project.Unit{Root: manifestRoot}); len(deps) != 3 || deps[0] != "a" || deps[1] != "b" || deps[2] != "pkg" {
		t.Fatalf("DirectDependencies = %v", deps)
	}
	// readLimited oversized and missing.
	if _, err := readLimited(filepath.Join(manifestRoot, "missing"), 10); err == nil {
		t.Fatal("readLimited missing succeeded")
	}
	big := covWriteFile(t, filepath.Join(manifestRoot, "big.txt"), strings.Repeat("x", 100))
	if _, err := readLimited(big, 10); err == nil {
		t.Fatal("readLimited oversized succeeded")
	}
	// DeclaredDependencies skips unreadable requirements (directory named requirements-extra.txt not glob file?).
	// Missing unit root returns empty.
	if deps := DeclaredDependencies(t.TempDir()); len(deps) != 0 {
		t.Fatalf("empty deps = %v", deps)
	}
	// empty pyproject file? covered.
}

//nolint:gocyclo // linear list of independent assertions
func TestPythonCovExtraTestRunnerAndPytestParser(t *testing.T) {
	// validateNodeID / testTargets.
	if err := validateNodeID(""); err == nil {
		t.Fatal("empty node id accepted")
	}
	if err := validateNodeID(strings.Repeat("a", maxNodeIDLength+1)); err == nil {
		t.Fatal("long node id accepted")
	}
	if err := validateNodeID("-k"); err == nil || validateNodeID("a\nb") == nil || validateNodeID("file.py::t") != nil {
		t.Fatal("validateNodeID mismatch")
	}
	if err := validateNodeID("::test"); err == nil {
		t.Fatal("node id with empty file accepted")
	}
	root := t.TempDir()
	req := idetesting.Request{Root: root, WorkingDirectory: root}
	if _, err := testTargets(req, TestOptions{Packages: make([]string, maxTestTargets+1)}); err == nil {
		t.Fatal("too many targets accepted")
	}
	if _, err := testTargets(req, TestOptions{Run: "-k"}); err == nil {
		t.Fatal("invalid run node id accepted")
	}
	if _, err := testTargets(req, TestOptions{Run: "k:expr"}); err != nil {
		t.Fatal(err)
	}
	covWriteFile(t, filepath.Join(root, "test_a.py"), "")
	if targets, err := testTargets(req, TestOptions{Packages: []string{"test_a.py", "test_a.py::test_one"}}); err != nil || len(targets) != 2 {
		t.Fatalf("targets = %v %v", targets, err)
	}
	if _, err := testTargets(req, TestOptions{Packages: []string{"../outside.py"}}); err == nil {
		t.Fatal("outside target accepted")
	}
	if _, err := testTargets(req, TestOptions{Packages: []string{"-bad.py::x"}}); err == nil {
		t.Fatal("option-like node id accepted")
	}
	// withEventsFile / withPythonPath.
	env := withEventsFile([]string{"A=1", "adomnia_pytest_events=old", "ADOMNIA_PYTEST_EVENTS=old2"}, "/events")
	if len(env) != 2 || env[0] != "A=1" || env[1] != "ADOMNIA_PYTEST_EVENTS=/events" {
		t.Fatalf("withEventsFile replace = %v", env)
	}
	env = withEventsFile([]string{"A=1"}, "/events")
	if len(env) != 2 || env[1] != "ADOMNIA_PYTEST_EVENTS=/events" {
		t.Fatalf("withEventsFile append = %v", env)
	}
	pyEnv := withPythonPath([]string{"PYTHONPATH=old", "pythonpath=older", "A=1"}, "/plugin")
	if len(pyEnv) != 2 || pyEnv[0] != "PYTHONPATH=/plugin"+string(os.PathListSeparator)+"old" || pyEnv[1] != "A=1" {
		t.Fatalf("withPythonPath replace = %v", pyEnv)
	}
	pyEnv = withPythonPath([]string{"A=1"}, "/plugin")
	if len(pyEnv) != 2 || pyEnv[1] != "PYTHONPATH=/plugin" {
		t.Fatalf("withPythonPath append = %v", pyEnv)
	}
	// TestCommand invalid JSON / invalid interpreter / valid.
	lang := New()
	badJSON, _ := json.Marshal("not-an-object")
	_ = badJSON
	if _, _, err := lang.TestCommand(idetesting.Request{Root: root, WorkingDirectory: root, LanguageOptions: []byte("{bad")}); err == nil {
		t.Fatal("invalid test options accepted")
	}
	if _, _, err := lang.TestCommand(idetesting.Request{Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"interpreter":"relative"}`)}); err == nil {
		t.Fatal("relative interpreter accepted")
	}
	py := covFakeInterpreter(t, t.TempDir())
	origLook := lookPath
	lookPath = func(string) (string, error) { return "", errors.New("not found") }
	t.Cleanup(func() { lookPath = origLook })
	opts, _ := json.Marshal(TestOptions{Interpreter: py, Packages: []string{"test_a.py"}, Run: "test_a.py::test_one", Coverage: true})
	spec, parser, err := lang.TestCommand(idetesting.Request{Root: root, WorkingDirectory: root, LanguageOptions: opts})
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(spec.Arguments, " ")
	if !strings.Contains(args, "--cov") || !strings.Contains(args, "test_a.py::test_one") {
		t.Fatalf("test args = %s", args)
	}
	if parser == nil || spec.Executable != py {
		t.Fatalf("parser/spec = %v %+v", parser, spec)
	}
	// -k run variant and no coverage.
	opts2, _ := json.Marshal(TestOptions{Interpreter: py, Run: "k:slow", Packages: []string{"test_a.py"}})
	spec2, _, err := lang.TestCommand(idetesting.Request{Root: root, WorkingDirectory: root, LanguageOptions: opts2})
	if err != nil || !strings.Contains(strings.Join(spec2.Arguments, " "), "-k slow") {
		t.Fatalf("k run = %v %v", spec2.Arguments, err)
	}
	// preparePytestPlugin cached path and existing file overwritten.
	dir, err := preparePytestPlugin()
	if err != nil || dir == "" {
		t.Fatalf("preparePytestPlugin = %q %v", dir, err)
	}
	if _, err := os.Stat(filepath.Join(dir, pytestPluginModule+".py")); err != nil {
		t.Fatal(err)
	}
	// Bad target error path.
	optsBad, _ := json.Marshal(TestOptions{Interpreter: py, Packages: []string{"../outside.py"}})
	if _, _, err := lang.TestCommand(idetesting.Request{Root: root, WorkingDirectory: root, LanguageOptions: optsBad}); err == nil {
		t.Fatal("outside test target accepted")
	}

	// Parser events.
	eventsPath := filepath.Join(t.TempDir(), "events.jsonl")
	parserEv, _ := newPytestParser(t.TempDir(), eventsPath, "").Parse(nil)
	_ = parserEv
	p := newPytestParser(root, eventsPath)
	if ev, _ := p.Parse(nil); ev.Action != "" {
		t.Fatalf("Parse returned an event: %+v", ev)
	}
	if events := p.ParseAll(nil); events != nil {
		t.Fatal("ParseAll missing file should be nil")
	}
	writeEvents := func(content string) {
		if err := os.WriteFile(eventsPath, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p = newPytestParser(root, eventsPath)
	writeEvents("")
	if ev := p.ParseAll(nil); ev != nil {
		t.Fatal("empty file events")
	}
	fileContent := `{"event":"collect","nodeid":"tests/test_a.py::test_a","file":"` + strings.ReplaceAll(filepath.Join(root, "tests", "test_a.py"), `\`, `\\`) + `"}
not json

{"event":"report","nodeid":"tests/test_a.py::test_a","when":"call","outcome":"failed","duration":0.5,"longrepr":"Traceback boom","line":12,"capstdout":"out\n","capstderr":"err\n"}
{"event":"report","nodeid":"tests/test_a.py::test_a","when":"teardown","outcome":"passed","duration":0.2}
{"event":"report","nodeid":"tests/test_b.py::TestC::test_x","file":"` + strings.ReplaceAll(filepath.Join(root, "tests", "test_b.py"), `\`, `\\`) + `","when":"call","outcome":"skipped","skipreason":"not today"}
{"event":"report","nodeid":"tests/test_b.py::TestC::test_x","when":"teardown","outcome":"passed"}
{"event":"report","nodeid":"tests/test_c.py::test_xpass","when":"call","outcome":"passed","xfail":"why not"}
{"event":"report","nodeid":"tests/test_c.py::test_xpass","when":"teardown","outcome":"passed"}
{"event":"report","nodeid":"tests/test_d.py::test_skip_xfail","when":"call","outcome":"skipped","xfail":"expected"}
{"event":"report","nodeid":"tests/test_d.py::test_skip_xfail","when":"teardown","outcome":"passed"}
{"event":"report","nodeid":"tests/test_e.py::test_unfinished","when":"call","outcome":"passed"}
{"event":"collecterror","nodeid":"tests/test_broken.py","file":"` + strings.ReplaceAll(filepath.Join(root, "tests", "test_broken.py"), `\`, `\\`) + `","longrepr":"import failed"}
{"event":"unknown","nodeid":"x"}
{"event":"end"}
`
	writeEvents(fileContent)
	events := p.ParseAll(nil)
	// Second ParseAll reads nothing new.
	if again := p.ParseAll(nil); len(again) != 0 {
		t.Fatalf("second ParseAll = %+v", again)
	}
	// Finish after end should be idempotent/nil.
	if after := p.Finish(); len(after) != 0 {
		t.Fatalf("Finish after end = %+v", after)
	}
	results := map[string]string{}
	var outputs strings.Builder
	for _, ev := range events {
		if ev.Test != "" && ev.Action != "run" && ev.Action != "output" {
			results[ev.Test] = ev.Action
		}
		if ev.Action == "output" {
			outputs.WriteString(ev.Output)
		}
	}
	if results["test_a"] != "fail" || results["TestC/test_x"] != "skip" || results["test_xpass"] != "pass" || results["test_skip_xfail"] != "skip" {
		t.Fatalf("results = %v", results)
	}
	if !strings.Contains(outputs.String(), "--- stdout ---") || !strings.Contains(outputs.String(), "XPASS") || !strings.Contains(outputs.String(), "expected failure") {
		t.Fatalf("outputs = %s", outputs.String())
	}
	// Finish without end marks unfinished test skipped and packages fail/pass.
	eventsPath2 := filepath.Join(t.TempDir(), "events2.jsonl")
	writeEvents2 := `{"event":"report","nodeid":"tests/test_x.py::test_hang","file":"a.py","when":"call","outcome":"passed"}
{"event":"report","nodeid":"tests/test_y.py::test_fail","file":"b.py","when":"call","outcome":"failed","longrepr":"boom"}
`
	p2 := newPytestParser(root, eventsPath2)
	_ = os.WriteFile(eventsPath2, []byte(writeEvents2), 0o600)
	evs2 := p2.ParseAll(nil)
	finished := p2.Finish()
	all := append(evs2, finished...)
	foundSkip := false
	foundPkgFail := false
	for _, ev := range all {
		if ev.Test == "test_hang" && ev.Action == "skip" {
			foundSkip = true
		}
		if ev.Action == "fail" && ev.Package == "b.py" && ev.Test == "test_fail" {
			foundPkgFail = true
		}
	}
	if !foundSkip || !foundPkgFail {
		t.Fatalf("finished events = %+v", all)
	}
	if again := p2.Finish(); again != nil {
		t.Fatalf("second Finish = %+v", again)
	}
	// Partial line handling in ParseAll: line split across reads.
	eventsPath3 := filepath.Join(t.TempDir(), "events3.jsonl")
	p3 := newPytestParser(root, eventsPath3)
	part1 := `{"event":"report","nodeid":"tests/t.py::t","when":"call","outcome":"passed","duration":1.0,"capstdout":"`
	_ = os.WriteFile(eventsPath3, []byte(part1), 0o600)
	if ev := p3.ParseAll(nil); len(ev) != 0 {
		t.Fatalf("partial line produced events: %+v", ev)
	}
	f, _ := os.OpenFile(eventsPath3, os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.WriteString("hi\"}\n")
	_ = f.Close()
	if ev := p3.ParseAll(nil); len(ev) != 0 {
		t.Fatalf("events before teardown: %+v", ev)
	}
	fin := p3.Finish()
	// Finish produces skip for unfinished call test.
	if len(fin) == 0 {
		t.Fatalf("p3 Finish empty")
	}
	// collectError empty pkg ignored.
	// node fallback with no file.
	p4 := newPytestParser(root, eventsPath3)
	pkg, name := p4.node("relative/file.py::test_one::sub", "")
	if pkg != "relative/file.py" || name != "test_one/sub" {
		t.Fatalf("node fallback = %q %q", pkg, name)
	}
	if ev := p4.collectError(pytestEvent{NodeID: "::x"}); ev != nil {
		t.Fatalf("collectError empty pkg = %+v", ev)
	}
	// slash in node segment replaced.
	p4.files["id"] = filepath.Join(root, "src", "test_slash.py")
	pkg, name = p4.node("id::Class::test_a/b", "")
	if pkg == "" || name != "Class/test_a∕b" {
		t.Fatalf("node slash = %q %q", pkg, name)
	}
	// capture truncation.
	test := &pytestTest{}
	big := strings.Repeat("x", maxPytestOutput+100)
	p4.capture(test, pytestEvent{CapStdout: big, CapStderr: big})
	if test.stdout.Len() != maxPytestOutput || test.stderr.Len() != maxPytestOutput {
		t.Fatalf("capture lengths = %d %d", test.stdout.Len(), test.stderr.Len())
	}
	p4.capture(test, pytestEvent{CapStdout: "more", CapStderr: "more"})
	if test.stdout.Len() != maxPytestOutput {
		t.Fatal("capture exceeded max")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestPythonCovExtraEndpoints(t *testing.T) {
	src := `# @app.get("/comment")
"""
@app.get("/docstring")
"""
x = '''@app.get("/single-doc")'''
@app.get("/items/{id}")
async def get_item():
    pass

@router.post("/create")
@decorator
def create_item():
    pass

@bp.route("/multi", methods=["get", "POST", "get"])
def multi():
    pass

@bp.route("/default")
def default_route():
    pass

@app.api_route(path="/api", methods=("PUT",))
def api():
    pass

@app.websocket("/ws")
async def ws_endpoint():
    pass

@app.get('/single')
def single():
    pass

@app.get("/bad\n")
def bad():
    pass

@unknown.verb("/x")
def ignored():
    pass

@app.get(r"/raw\path")
def raw_path():
    pass

@app.get(path="/kw")
def kw_path():
    pass

@app.get("/no handler")
def x(): pass
`
	eps := EndpointsInFile("app/main.py", []byte(src))
	byPath := map[string]HTTPEndpoint{}
	for _, ep := range eps {
		byPath[ep.Path] = ep
	}
	for _, want := range []string{"/items/{id}", "/create", "/multi", "/default", "/api", "/ws", "/single", "/raw\\path", "/kw"} {
		if _, ok := byPath[want]; !ok {
			t.Errorf("endpoint %s missing from %+v", want, eps)
		}
	}
	if byPath["/items/{id}"].Handler != "get_item" || byPath["/multi"].Handler != "multi" {
		t.Fatalf("endpoints = %+v", eps)
	}
	if !byPath["/ws"].WebSocket || byPath["/ws"].Method != "WS" {
		t.Fatalf("ws = %+v", byPath["/ws"])
	}
	if _, ok := byPath["/docstring"]; ok {
		t.Fatal("docstring decorator extracted")
	}
	// Router prefixes and includes.
	routerSrc := `from fastapi import APIRouter
router = APIRouter(prefix="/api")
bp = Blueprint("bp", __name__, url_prefix="/bp")
@router.get("/users")
def users(): pass
@bp.get("/items")
def items(): pass
app.include_router(router, prefix="/v1")
app.register_blueprint(bp, url_prefix="/override")
`
	reps := EndpointsInFile("app/routes.py", []byte(routerSrc))
	paths := map[string]bool{}
	for _, ep := range reps {
		paths[ep.Path] = true
	}
	if !paths["/v1/api/users"] || !paths["/override/items"] {
		t.Fatalf("prefix endpoints = %+v", reps)
	}
	// Multi-line router declaration.
	multi := `router = APIRouter(
    prefix="/multi",
)
@router.get("/x")
def x(): pass
`
	if eps := EndpointsInFile("r.py", []byte(multi)); len(eps) != 1 || eps[0].Path != "/multi/x" {
		t.Fatalf("multiline router = %+v", eps)
	}
	// Django urls.
	django := `from django.urls import path, re_path, include, url
urlpatterns = [
    path("items/<int:pk>/", views.detail, name="detail"),
    path("", views.index),
    path("inc/", include("app.urls")),
    re_path(r"^api/(?P<version>[0-9]{4})/$", views.api),
    url(r"^legacy$", "views.legacy"),
    path("bad", lambda: None),
]
`
	deps := EndpointsInFile("project/urls.py", []byte(django))
	dpaths := map[string]HTTPEndpoint{}
	for _, ep := range deps {
		dpaths[ep.Path] = ep
	}
	if ep, ok := dpaths["/items/{pk}/"]; !ok || ep.Method != "ANY" || ep.Handler != "views.detail" {
		t.Fatalf("django detail = %+v", deps)
	}
	if _, ok := dpaths["/"]; !ok {
		t.Fatalf("django root missing: %+v", deps)
	}
	if _, ok := dpaths["/inc/"]; ok {
		t.Fatal("include() treated as endpoint")
	}
	if ep, ok := dpaths["/api/{version}/"]; !ok || ep.Handler != "views.api" {
		t.Fatalf("django regex = %+v (all %+v)", ep, deps)
	}
	if ep, ok := dpaths["/legacy"]; !ok || ep.Handler != "" {
		t.Fatalf("django url = %+v", ep)
	}
	// readPathLiteral edges.
	if v, ok := readPathLiteral(`r"a\b"`); !ok || v != `a\b` {
		t.Fatalf("raw literal = %q %v", v, ok)
	}
	if v, ok := readPathLiteral(`b"a\"b"`); !ok || v != `a"b` {
		t.Fatalf("escaped literal = %q %v", v, ok)
	}
	if _, ok := readPathLiteral("123"); ok {
		t.Fatal("non-string literal accepted")
	}
	if _, ok := readPathLiteral(`"unclosed`); ok {
		t.Fatal("unclosed literal accepted")
	}
	if got := indexOutsideString(`'a,b', c`); got != 5 {
		t.Fatalf("indexOutsideString = %d", got)
	}
	if got := indexOutsideString(`'a\'b'`); got != -1 {
		t.Fatalf("indexOutsideString escaped = %d", got)
	}
	if got := indexOutsideString(`abc)`); got != -1 {
		t.Fatalf("indexOutsideString close = %d", got)
	}
	// decoratedFunctionName with non-code line / no def.
	lines := scanPythonLines("@app.get(\"/x\")\n\"\"\"doc\"\"\"\ndef f(): pass")
	if got := decoratedFunctionName(lines, 0); got != "" {
		t.Fatalf("decoratedFunctionName across docstring = %q", got)
	}
	lines = scanPythonLines("@app.get(\"/x\")\n\nnot a def")
	if got := decoratedFunctionName(lines, 0); got != "" {
		t.Fatalf("decoratedFunctionName non-def = %q", got)
	}
	// tripleQuoteOpened variants.
	if got := tripleQuoteOpened(`x = """a"""`); got != "" {
		t.Fatalf("closed triple = %q", got)
	}
	if got := tripleQuoteOpened(`x = """open`); got != `"""` {
		t.Fatalf("open triple = %q", got)
	}
	if got := tripleQuoteOpened(`# """comment`); got != "" {
		t.Fatalf("comment triple = %q", got)
	}
	if got := tripleQuoteOpened(`x = '\''escaped'\''`); got != "" {
		t.Fatalf("escaped quote = %q", got)
	}
	// joinPrefix variants.
	if joinPrefix("", "/x") != "/x" || joinPrefix("api", "/x") != "/api/x" || joinPrefix("/api/", "") != "/api" || joinPrefix("/", "/") != "/" || joinPrefix("api/", "x") != "/api/x" {
		t.Fatal("joinPrefix mismatch")
	}
	if got := isDjangoURLs(`C:\proj\urls.py`); !got {
		t.Fatal("isDjangoURLs windows path")
	}
	if isDjangoURLs("views.py") {
		t.Fatal("isDjangoURLs non-urls")
	}
}
