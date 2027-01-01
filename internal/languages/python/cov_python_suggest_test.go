package python

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

func TestCovPythonSuggestRejectsForeignUnit(t *testing.T) {
	root := t.TempDir()
	unit := project.Unit{Language: "go", Root: root}
	if got := New().Suggest(t.Context(), root, unit); got != nil {
		t.Fatalf("foreign unit produced suggestions: %+v", got)
	}
}

func TestCovPythonScriptEntriesUseLooseManifest(t *testing.T) {
	t.Run("loose script", func(t *testing.T) {
		root := t.TempDir()
		manifest := writeFile(t, root, "tool.py", "raise SystemExit\n")
		entries := scriptEntries(project.Unit{Root: root, Manifest: manifest})
		if len(entries) != 1 || entries[0].options.Script != "tool.py" || entries[0].title != "Python · tool.py" {
			t.Fatalf("loose script entries: %+v", entries)
		}
	})
	t.Run("Django manifest is not duplicated", func(t *testing.T) {
		root := t.TempDir()
		manifest := writeFile(t, root, "manage.py", "raise SystemExit\n")
		if entries := scriptEntries(project.Unit{Root: root, Manifest: manifest}); len(entries) != 0 {
			t.Fatalf("manage.py produced a generic script entry: %+v", entries)
		}
	})
}

func TestCovPythonEntryPointEntriesValidateModules(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "pkg/__main__.py", "")
	writeFile(t, root, "unguarded.py", "def main():\n    pass\n")
	manifest := Manifest{Scripts: map[string]string{
		"pkg":           "pkg:main",
		"bad-name":      "not-valid:main",
		"missing-colon": "pkg",
		"unguarded":     "unguarded:main",
	}}
	entries := entryPointEntries(project.Unit{Root: root}, manifest)
	if len(entries) != 1 || entries[0].name != "pkg" || entries[0].options.Module != "pkg" {
		t.Fatalf("entry points: %+v", entries)
	}
	writeFile(t, root, "huge.py", strings.Repeat("x", (64<<10)+1))
	if hasModuleMain(root, "huge") {
		t.Fatal("an unreadable oversized module was accepted as an entry point")
	}
}

func TestCovPythonFrameworkEntriesFindFlask(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "service/app.py", "application = Flask(__name__)\n")
	entries := frameworkEntries(
		project.Unit{Root: root},
		Manifest{Dependencies: []string{"Flask>=3"}},
	)
	if len(entries) != 1 {
		t.Fatalf("Flask entries: %+v", entries)
	}
	options := entries[0].options
	if options.Module != "flask" || options.App != "service.app:application" {
		t.Fatalf("Flask options: %+v", options)
	}
}

func TestCovPythonFindAppAssignmentRejectsAmbiguousAndOversizedSources(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "00huge.py", strings.Repeat("x", (64<<10)+1))
	writeFile(t, root, "a.py", "app = Flask(__name__)\n")
	writeFile(t, root, "b.py", "app = Flask(__name__)\n")
	module, attribute := findAppAssignment(root, `Flask\s*\(`)
	if module != "" || attribute != "" {
		t.Fatalf("ambiguous assignment resolved to %q %q", module, attribute)
	}
}

func TestCovPythonCandidateSourcesWalkLayout(t *testing.T) {
	root := t.TempDir()
	if got := candidateSources(filepath.Join(root, "missing")); len(got) != 0 {
		t.Fatalf("missing root produced sources: %v", got)
	}
	for index := 0; index < 33; index++ {
		writeFile(t, root, fmt.Sprintf("module%02d.py", index), "")
	}
	writeFile(t, root, ".venv/hidden.py", "")
	writeFile(t, root, "one/two/three/deep.py", "")
	files := candidateSources(root)
	if len(files) != 32 {
		t.Fatalf("candidate source cap = %d, want 32: %v", len(files), files)
	}
	for _, path := range files {
		if strings.Contains(filepath.ToSlash(path), "/.venv/") || strings.HasSuffix(path, "deep.py") {
			t.Fatalf("ignored source returned: %s", path)
		}
	}
	if depthOf(root, root) != 0 || depthOf(root, filepath.Join(root, "one", "two")) != 2 {
		t.Fatal("source depth was not calculated from the project root")
	}
}

func TestCovPythonHasTestFilesHandlesWalkLayout(t *testing.T) {
	root := t.TempDir()
	if hasTestFiles(filepath.Join(root, "missing")) {
		t.Fatal("missing root contains tests")
	}
	writeFile(t, root, ".venv/test_hidden.py", "")
	writeFile(t, root, "one/two/three/four/test_deep.py", "")
	if hasTestFiles(root) {
		t.Fatal("ignored or excessively deep test file was accepted")
	}
	writeFile(t, root, "one/two/three/conftest.py", "")
	if !hasTestFiles(root) {
		t.Fatal("conftest.py at the supported depth was not found")
	}
}
