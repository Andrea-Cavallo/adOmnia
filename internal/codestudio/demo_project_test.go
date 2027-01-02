package codestudio

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/devcontext"
)

// The Hub demo must open on the second click too, and every route must point at a named
// handler: Debug Request puts its breakpoint on that declaration.
func TestOpenDemoProjectCreatesOnceAndLinksEveryRoute(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not available")
	}
	stubCustomTemplatesRoot(t, t.TempDir())
	parent := t.TempDir()
	service := NewService(&memoryStore{}, nil)
	first, err := service.openDemoProjectIn(parent)
	if err != nil {
		t.Fatal(err)
	}
	again, err := service.openDemoProjectIn(parent)
	if err != nil {
		t.Fatal(err)
	}
	if first.Session.Project.RootPath != again.Session.Project.RootPath {
		t.Fatalf("reopened %q, created %q", again.Session.Project.RootPath, first.Session.Project.RootPath)
	}

	snapshot, err := devcontext.NewManager(nil, nil).ScanRoutes(filepath.Join(parent, demoName))
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Entities) != 5 {
		t.Fatalf("want 5 routes, got %d: %+v", len(snapshot.Entities), snapshot.Entities)
	}
	for _, route := range snapshot.Entities {
		if route.Attrs["declFile"] != "internal/api/api.go" || route.Attrs["declName"] == "(closure)" || route.Attrs["declLine"] == "" {
			t.Errorf("%s %s is not linked to a named handler: %v", route.Attrs["method"], route.Attrs["path"], route.Attrs)
		}
	}
}
