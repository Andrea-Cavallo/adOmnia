package python

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func covPythonEnvironmentInterpreter(t *testing.T, directory string) string {
	t.Helper()
	windowsPath := writeFile(t, directory, filepath.Join("Scripts", "python.exe"), "")
	unixPath := writeFile(t, directory, filepath.Join("bin", "python"), "")
	if runtime.GOOS == "windows" {
		return windowsPath
	}
	return unixPath
}

func TestCovPythonParsePythonVersionReadsPrefixAndRejectsOverflow(t *testing.T) {
	parts, ok := parsePythonVersion(" 3.13.0rc1 ")
	if !ok || len(parts) != 3 || parts[0] != 3 || parts[1] != 13 || parts[2] != 0 {
		t.Fatalf("pre-release version = %v, %v", parts, ok)
	}
	if parts, ok := parsePythonVersion("999999999999999999999999.0"); ok || parts != nil {
		t.Fatalf("overflowing version = %v, %v", parts, ok)
	}
}

func TestCovPythonVersionComparePadsMissingComponents(t *testing.T) {
	tests := []struct {
		name        string
		left, right []int
		want        int
	}{
		{name: "zero padding", left: []int{3, 11}, right: []int{3, 11, 0}, want: 0},
		{name: "longer right is newer", left: []int{3, 11}, right: []int{3, 11, 1}, want: -1},
		{name: "left is newer", left: []int{3, 12}, right: []int{3, 11, 9}, want: 1},
		{name: "empty equals zeroes", left: nil, right: []int{0, 0}, want: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := versionCompare(test.left, test.right); got != test.want {
				t.Fatalf("versionCompare(%v, %v) = %d, want %d", test.left, test.right, got, test.want)
			}
		})
	}
}

func TestCovPythonClauseSatisfiedPEP440(t *testing.T) {
	tests := []struct {
		name             string
		version, clause  string
		satisfied, known bool
	}{
		{name: "exact equality uses zero padding", version: "3.11.0", clause: "==3.11", satisfied: true, known: true},
		{name: "exact equality rejects another patch", version: "3.11.1", clause: "==3.11", satisfied: false, known: true},
		{name: "arbitrary equality", version: "3.11.0", clause: "===3.11.0", satisfied: true, known: true},
		{name: "wildcard inequality", version: "3.12.0", clause: "!=3.11.*", satisfied: true, known: true},
		{name: "compatible release lower bound", version: "3.10.0", clause: "~=3.10.1", satisfied: false, known: true},
		{name: "compatible release prefix", version: "3.9.0", clause: "~=3.10", satisfied: false, known: true},
		{name: "compatible release needs two components", version: "3.11.0", clause: "~=3", satisfied: false, known: false},
		{name: "invalid operand is unknown", version: "3.11.0", clause: ">=not-a-version", satisfied: false, known: false},
		{name: "wildcard without version is unknown", version: "3.11.0", clause: "==*", satisfied: false, known: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			version, ok := parsePythonVersion(test.version)
			if !ok {
				t.Fatalf("invalid test version %q", test.version)
			}
			satisfied, known := clauseSatisfied(version, test.clause)
			if satisfied != test.satisfied || known != test.known {
				t.Fatalf("clauseSatisfied(%v, %q) = %v, %v; want %v, %v", version, test.clause, satisfied, known, test.satisfied, test.known)
			}
		})
	}
}

func TestCovPythonCheckRequiresPythonHandlesEmptyClauses(t *testing.T) {
	tests := []struct {
		name        string
		version     string
		requires    string
		wantProblem bool
	}{
		{name: "empty clause is ignored", version: "3.11.2", requires: ">=3.11,,<4"},
		{name: "later clause still applies", version: "3.13.0", requires: ">=3.11,,<3.13", wantProblem: true},
		{name: "exact equality accepts zero padding", version: "3.11.0", requires: "==3.11"},
		{name: "exact equality rejects other version", version: "3.12.0", requires: "==3.11", wantProblem: true},
		{name: "unknown clause does not block", version: "3.11.0", requires: ">=3.11,unknown"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			problem := CheckRequiresPython(test.version, test.requires)
			if (problem != "") != test.wantProblem {
				t.Fatalf("CheckRequiresPython(%q, %q) = %q", test.version, test.requires, problem)
			}
			if problem != "" && !strings.Contains(problem, strings.TrimSpace(test.requires)) {
				t.Fatalf("problem does not contain the constraint: %q", problem)
			}
		})
	}
}

func TestCovPythonDiscoversOnlyTempEnvironmentLayouts(t *testing.T) {
	root := t.TempDir()
	projectPython := covPythonEnvironmentInterpreter(t, filepath.Join(root, ".venv"))
	uvPython := covPythonEnvironmentInterpreter(t, filepath.Join(root, "uv-env"))
	t.Setenv("VIRTUAL_ENV", "")
	t.Setenv("UV_PROJECT_ENVIRONMENT", "uv-env")
	t.Setenv("POETRY_VIRTUALENVS_PATH", t.TempDir())
	originalLookPath := lookPath
	lookPath = func(string) (string, error) { return "", errors.New("not found") }
	t.Cleanup(func() { lookPath = originalLookPath })

	found := DiscoverInterpreters(root, filepath.Join(root, "nested", "work"))
	if len(found) != 2 {
		t.Fatalf("discovered interpreters: %+v", found)
	}
	bySource := map[string]Interpreter{}
	for _, candidate := range found {
		bySource[candidate.Source] = candidate
	}
	if bySource["project"].Path != projectPython || bySource["uv"].Path != uvPython {
		t.Fatalf("environment paths: %+v", found)
	}
	if bySource["uv"].Problem == "" {
		t.Fatal("uv environment was not kept explicit")
	}
	t.Setenv("UV_PROJECT_ENVIRONMENT", "missing-env")
	if managed := managedEnvironments(root); len(managed) != 0 {
		t.Fatalf("missing managed environment produced candidates: %+v", managed)
	}
}

func TestCovPythonPoetryVirtualenvsPathUsesTempDefaults(t *testing.T) {
	root := t.TempDir()
	local := t.TempDir()
	cache := t.TempDir()
	home := t.TempDir()
	t.Setenv("POETRY_VIRTUALENVS_PATH", "")
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", home)

	var configuredDefault, homeDefault string
	switch runtime.GOOS {
	case "windows":
		configuredDefault = filepath.Join(local, "pypoetry", "Cache", "virtualenvs")
	case "darwin":
		configuredDefault = filepath.Join(home, "Library", "Caches", "pypoetry", "virtualenvs")
		homeDefault = configuredDefault
	default:
		configuredDefault = filepath.Join(cache, "pypoetry", "virtualenvs")
		homeDefault = filepath.Join(home, ".cache", "pypoetry", "virtualenvs")
	}
	if got := poetryVirtualenvsPath(root); got != configuredDefault {
		t.Fatalf("configured default = %q, want %q", got, configuredDefault)
	}
	t.Setenv("LOCALAPPDATA", "")
	t.Setenv("XDG_CACHE_HOME", "")
	if got := poetryVirtualenvsPath(root); got != homeDefault {
		t.Fatalf("home default = %q, want %q", got, homeDefault)
	}
}

func TestCovPythonPathInterpreterNamesMatchPlatform(t *testing.T) {
	names := pathInterpreterNames()
	wantFirst := "python3"
	wantSecond := "python"
	if runtime.GOOS == "windows" {
		wantFirst, wantSecond = wantSecond, wantFirst
	}
	if len(names) != 2 || names[0] != wantFirst || names[1] != wantSecond {
		t.Fatalf("PATH interpreter order = %v", names)
	}
}
