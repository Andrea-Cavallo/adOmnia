package eclipsepde

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func covPDEWriteProjectNamed(t *testing.T, root, directory, name, manifest string) string {
	t.Helper()
	dir := filepath.Join(root, directory)
	project := "<projectDescription><name>" + name + "</name>" +
		"<natures><nature>org.eclipse.pde.PluginNature</nature></natures></projectDescription>"
	writeText(t, filepath.Join(dir, ".project"), project)
	if manifest != "" {
		writeText(t, filepath.Join(dir, "META-INF", "MANIFEST.MF"), manifest)
	}
	return dir
}

func TestCovPDELoadTargetSettingsRejectsUnreadableFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(TargetSettingsFile))
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTargetSettings(root); err == nil {
		t.Fatal("a directory in place of the settings file must fail")
	}
}

func TestCovPDESaveTargetSettingsRenameFailureCleansTemporaryFile(t *testing.T) {
	root := t.TempDir()
	destination := filepath.Join(root, filepath.FromSlash(TargetSettingsFile))
	if err := os.MkdirAll(destination, 0o755); err != nil {
		t.Fatal(err)
	}
	writeText(t, filepath.Join(destination, "child"), "keep")
	if err := SaveTargetSettings(root, TargetSettings{}); err == nil {
		t.Fatal("renaming over a non-empty directory must fail")
	}
	entries, err := os.ReadDir(filepath.Dir(destination))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(destination) || !entries[0].IsDir() {
		t.Fatalf("rename failure left temporary files: %v", entries)
	}
}

func TestCovPDEImportWorkspaceValidatesRootAndReportsProjectProblems(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := ImportWorkspace(missing); !os.IsNotExist(err) {
		t.Fatalf("missing workspace error = %v", err)
	}
	file := filepath.Join(t.TempDir(), "workspace")
	writeText(t, file, "not a directory")
	if _, err := ImportWorkspace(file); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("file workspace error = %v", err)
	}

	root := t.TempDir()
	writeText(t, filepath.Join(root, "bad", ".project"), "<projectDescription>")
	workspace, err := ImportWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(workspace.Projects) != 0 || len(workspace.Problems) != 1 || !strings.Contains(workspace.Problems[0].Message, "project cannot be imported") {
		t.Fatalf("workspace = %+v problems = %+v", workspace.Projects, workspace.Problems)
	}
}

func TestCovPDEImportWorkspaceFlagsDuplicateNamesAndMissingManifests(t *testing.T) {
	root := t.TempDir()
	covPDEWriteProjectNamed(t, root, "one", "duplicate", "")
	covPDEWriteProjectNamed(t, root, "two", "duplicate", "")
	workspace, err := ImportWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(workspace.Projects) != 2 || len(workspace.Bundles()) != 0 {
		t.Fatalf("projects = %+v bundles = %+v", workspace.Projects, workspace.Bundles())
	}
	var duplicates, missingManifests int
	for _, problem := range workspace.Problems {
		switch {
		case strings.Contains(problem.Message, "duplicate project name"):
			duplicates++
		case strings.Contains(problem.Message, "plug-in nature but no META-INF/MANIFEST.MF"):
			missingManifests++
		}
	}
	if duplicates != 1 || missingManifests != 2 {
		t.Fatalf("problems = %+v", workspace.Problems)
	}
	if workspace.ProjectByName("duplicate") == nil || workspace.ProjectByName("missing") != nil {
		t.Fatal("ProjectByName must find existing projects and return nil for unknown names")
	}
}

func TestCovPDEProjectDirectoriesSkipsHiddenIgnoredAndDeepFolders(t *testing.T) {
	root := t.TempDir()
	covPDEWriteProjectNamed(t, root, "visible", "visible", "")
	covPDEWriteProjectNamed(t, root, ".hidden/hidden", "hidden", "")
	covPDEWriteProjectNamed(t, root, "bin/ignored", "ignored", "")
	covPDEWriteProjectNamed(t, root, "a/b/c/d/e/deep", "deep", "")
	covPDEWriteProjectNamed(t, root, "a/b/c/d", "boundary", "")

	directories := projectDirectories(root)
	relative := make([]string, 0, len(directories))
	for _, directory := range directories {
		rel, err := filepath.Rel(root, directory)
		if err != nil {
			t.Fatal(err)
		}
		relative = append(relative, filepath.ToSlash(rel))
	}
	sort.Strings(relative)
	if strings.Join(relative, ",") != "a/b/c/d,visible" {
		t.Fatalf("projectDirectories = %v", relative)
	}
}

func TestCovPDEAddManifestRequirementRejectsMultilineRanges(t *testing.T) {
	existing := []byte("Manifest-Version: 1.0\nImport-Package: a.b\n")
	if _, _, err := AddManifestRequirement(existing, "import", "a.b", "[1,2)\nInjected: value"); err == nil || !strings.Contains(err.Error(), "single line") {
		t.Fatalf("existing clause error = %v", err)
	}
	if _, _, err := AddManifestRequirement(existing, "import", "new.package", "[1,2)\r\nInjected: value"); err == nil || !strings.Contains(err.Error(), "single line") {
		t.Fatalf("new clause error = %v", err)
	}
}

func TestCovPDESetManifestHeaderValidatesRoundTripAndSections(t *testing.T) {
	t.Run("entry section without a name", func(t *testing.T) {
		data := []byte("Manifest-Version: 1.0\n\nContent-Type: text/plain\n")
		if _, _, err := SetManifestHeader(data, "Bundle-Vendor", "ACME"); err == nil || !strings.Contains(err.Error(), "invalid manifest") {
			t.Fatalf("invalid section error = %v", err)
		}
	})

	t.Run("value must survive manifest whitespace normalization", func(t *testing.T) {
		data := []byte("Manifest-Version: 1.0\n")
		if _, _, err := SetManifestHeader(data, "Bundle-Vendor", " ACME "); err == nil || !strings.Contains(err.Error(), "could not be written") {
			t.Fatalf("whitespace value error = %v", err)
		}
	})

	t.Run("header names remain case insensitive", func(t *testing.T) {
		data := []byte("Manifest-Version: 1.0\nImport-Package: a.b\n")
		edited, changed, err := SetManifestHeader(data, "import-package", "c.d")
		if err != nil || !changed {
			t.Fatalf("case-insensitive edit = %q %v %v", edited, changed, err)
		}
		manifest, err := ParseManifest(edited)
		if err != nil {
			t.Fatal(err)
		}
		if manifest.Main["import-package"] != "c.d" {
			t.Fatalf("main headers = %+v", manifest.Main)
		}
	})
}
