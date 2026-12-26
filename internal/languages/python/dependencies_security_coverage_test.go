package python

import (
	"path/filepath"
	"testing"
)

func TestSSHLanguagesDeclaredDependenciesSkipsScalarArrayValues(t *testing.T) {
	root := t.TempDir()
	writeDependencyFile(t, filepath.Join(root, "pyproject.toml"), `[project]
name = "shop-api"
dependencies =
"fastapi==0.115.0"

[project.optional-dependencies]
extra = ["pydantic==2.8.0"]
`)
	dependencies := DeclaredDependencies(root)
	if len(dependencies) != 1 || dependencies[0].Name != "pydantic" || dependencies[0].Version != "2.8.0" {
		t.Fatalf("dependencies = %#v", dependencies)
	}
}
