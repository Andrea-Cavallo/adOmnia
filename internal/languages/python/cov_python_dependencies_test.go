package python

import (
	"reflect"
	"testing"
)

func TestCovPythonRequirementsFilesOrdersBaseFirst(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "requirements-dev.txt", "")
	writeFile(t, root, "requirements.txt", "")
	writeFile(t, root, "requirements-alpha.txt", "")
	want := []string{"requirements.txt", "requirements-alpha.txt", "requirements-dev.txt"}
	if got := requirementsFiles(root); !reflect.DeepEqual(got, want) {
		t.Fatalf("requirements files = %v, want %v", got, want)
	}
	numericRoot := t.TempDir()
	writeFile(t, numericRoot, "requirements2.txt", "")
	writeFile(t, numericRoot, "requirements.txt", "")
	numericWant := []string{"requirements.txt", "requirements2.txt"}
	if got := requirementsFiles(numericRoot); !reflect.DeepEqual(got, numericWant) {
		t.Fatalf("numeric requirements files = %v, want %v", got, numericWant)
	}
	if got := requirementsFiles("["); got != nil {
		t.Fatalf("malformed glob produced files: %v", got)
	}
}

func TestCovPythonDeclaredDependenciesSkipsUnreadableRequirements(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "pyproject.toml", "[project]\ndependencies = [\"demo==1.0\"]\n")
	writeFile(t, root, "requirements.txt", "demo==1.0\ndemo==1.0\n")
	writeFile(t, root, "requirements-broken.txt/placeholder", "")

	dependencies := DeclaredDependencies(root)
	if len(dependencies) != 2 {
		t.Fatalf("dependencies: %+v", dependencies)
	}
	bySource := map[string]DeclaredDependency{}
	for _, dependency := range dependencies {
		bySource[dependency.Source] = dependency
	}
	if bySource["pyproject.toml"].Name != "demo" || bySource["requirements.txt"].Name != "demo" {
		t.Fatalf("dependency sources: %+v", dependencies)
	}
}

func TestCovPythonPyprojectDependenciesIgnoresScalarAndUnrelatedSections(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "pyproject.toml", `[project]
dependencies = "requests>=2"
name = "demo"
[unrelated]
value = "ignored"
[tool.poetry.dependencies]
python = "^3.11"
Demo_Pkg = "1.2.3"
`)
	dependencies := pyprojectDependencies(root)
	if len(dependencies) != 1 {
		t.Fatalf("pyproject dependencies: %+v", dependencies)
	}
	got := dependencies[0]
	if got.Name != "demo-pkg" || got.Spec != "1.2.3" || got.Version != "1.2.3" {
		t.Fatalf("Poetry dependency: %+v", got)
	}
}
