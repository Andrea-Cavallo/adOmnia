package adomniacli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/eclipsepde"
)

func TestCovCLIOsgiWorkspaceRootStaysWithinConfiguredRoot(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "child")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	server := &mcpServer{workspace: root}
	for _, requested := range []string{"", child} {
		got, err := server.workspaceRoot(requested)
		want := root
		if requested != "" {
			want = child
		}
		if err != nil || got != want {
			t.Errorf("workspaceRoot(%q) = %q, %v; want %q", requested, got, err, want)
		}
	}
	outside := t.TempDir()
	sibling := root + "-outside"
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, requested := range []string{outside, sibling} {
		if _, err := server.workspaceRoot(requested); err == nil || !strings.Contains(err.Error(), "outside the configured workspace") {
			t.Errorf("workspaceRoot(%q) error = %v", requested, err)
		}
	}
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := server.workspaceRoot(file); err == nil || !strings.Contains(err.Error(), "is not a folder") {
		t.Fatalf("file workspace error = %v", err)
	}
	if got, err := (&mcpServer{}).workspaceRoot(root); err != nil || got != root {
		t.Fatalf("unconfined explicit root = %q, %v", got, err)
	}
}

func TestCovCLIOsgiReportSurfacesInvalidTargetSettings(t *testing.T) {
	root := t.TempDir()
	writeMCPFile(t, filepath.Join(root, ".adomnia", "eclipse-target.json"), "{")
	server := osgiMCPServer(t, root, false)
	if _, _, err := server.osgiReport(""); err == nil {
		t.Fatal("malformed target settings must fail")
	}
}

func TestCovCLIOsgiBundleFiltersAndPagination(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server := osgiMCPServer(t, root, false)
	report, _, err := server.osgiReport("")
	if err != nil {
		t.Fatal(err)
	}
	report.Bundles = []eclipsepde.BundleRow{
		{SymbolicName: "a", Source: "workspace", State: "RESOLVED", RuntimeState: "ACTIVE", Issues: 1, Missing: []eclipsepde.MissingDependency{{Name: "missing"}}},
		{SymbolicName: "b", Source: "target", State: "INSTALLED"},
		{SymbolicName: "c", Source: "workspace", State: "RESOLVED", Issues: 2},
	}
	for _, test := range []struct {
		name       string
		args       mcpWorkspaceArgs
		wantTotal  int
		wantOffset int
		wantLimit  int
		wantIDs    string
	}{
		{name: "negative paging uses defaults", args: mcpWorkspaceArgs{Offset: -4, Limit: -2}, wantTotal: 3, wantLimit: 100, wantIDs: "a,b,c"},
		{name: "source filter", args: mcpWorkspaceArgs{Source: "workspace"}, wantTotal: 2, wantLimit: 100, wantIDs: "a,c"},
		{name: "runtime state filter", args: mcpWorkspaceArgs{State: "active"}, wantTotal: 1, wantLimit: 100, wantIDs: "a"},
		{name: "issues only", args: mcpWorkspaceArgs{IssuesOnly: true}, wantTotal: 2, wantLimit: 100, wantIDs: "a,c"},
		{name: "middle page", args: mcpWorkspaceArgs{Offset: 1, Limit: 1}, wantTotal: 3, wantOffset: 1, wantLimit: 1, wantIDs: "b"},
		{name: "offset clamps to total", args: mcpWorkspaceArgs{Offset: 99, Limit: 2}, wantTotal: 3, wantOffset: 3, wantLimit: 2},
		{name: "excessive limit uses default", args: mcpWorkspaceArgs{Limit: mcpMaxBundleRows + 1}, wantTotal: 3, wantLimit: 100, wantIDs: "a,b,c"},
	} {
		t.Run(test.name, func(t *testing.T) {
			text, err := server.osgiBundles(test.args)
			if err != nil {
				t.Fatal(err)
			}
			var page struct {
				Total    int            `json:"total"`
				Offset   int            `json:"offset"`
				Limit    int            `json:"limit"`
				Returned int            `json:"returned"`
				Bundles  []mcpBundleRow `json:"bundles"`
			}
			if err := json.Unmarshal([]byte(text), &page); err != nil {
				t.Fatal(err)
			}
			ids := make([]string, 0, len(page.Bundles))
			for _, row := range page.Bundles {
				ids = append(ids, row.SymbolicName)
			}
			if page.Total != test.wantTotal || page.Offset != test.wantOffset || page.Limit != test.wantLimit || page.Returned != len(page.Bundles) || strings.Join(ids, ",") != test.wantIDs {
				t.Fatalf("page = %+v, IDs = %v", page, ids)
			}
		})
	}
}

func TestCovCLIOsgiBundleValidatesNameAndDefaultsDepth(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server := osgiMCPServer(t, root, false)
	if _, err := server.osgiBundle(mcpWorkspaceArgs{}); err == nil || !strings.Contains(err.Error(), "symbolicName is required") {
		t.Fatalf("empty name error = %v", err)
	}
	if _, err := server.osgiBundle(mcpWorkspaceArgs{SymbolicName: "missing"}); err == nil {
		t.Fatal("unknown bundle must fail")
	}
	text, err := server.osgiBundle(mcpWorkspaceArgs{SymbolicName: "com.acme.core", Depth: 99})
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Graph *eclipsepde.FocusGraph `json:"graph"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Graph == nil || payload.Graph.Depth != 1 {
		t.Fatalf("graph = %+v", payload.Graph)
	}
}

func TestCovCLIOsgiTruncateImpactCopiesAndCapsEveryList(t *testing.T) {
	impact := &eclipsepde.Impact{
		SymbolicName:    "com.acme.core",
		DirectConsumers: make([]eclipsepde.Consumer, mcpMaxDetailItems+1),
		Transitive:      make([]eclipsepde.Consumer, mcpMaxDetailItems+1),
		Tests:           make([]eclipsepde.TestImpact, mcpMaxDetailItems+1),
	}
	got := truncateImpact(impact)
	if got == impact || got.SymbolicName != impact.SymbolicName {
		t.Fatalf("truncated impact = %+v", got)
	}
	if len(got.DirectConsumers) != mcpMaxDetailItems || len(got.Transitive) != mcpMaxDetailItems || len(got.Tests) != mcpMaxDetailItems {
		t.Fatalf("truncated lengths = %d, %d, %d", len(got.DirectConsumers), len(got.Transitive), len(got.Tests))
	}
	if len(impact.DirectConsumers) != mcpMaxDetailItems+1 || len(impact.Transitive) != mcpMaxDetailItems+1 || len(impact.Tests) != mcpMaxDetailItems+1 {
		t.Fatal("truncateImpact mutated its input")
	}
}

func TestCovCLIOsgiBundleCapsLargeImpactAndGraph(t *testing.T) {
	root := t.TempDir()
	writeMCPBundle(t, root, "com.acme.core", "Manifest-Version: 1.0\nBundle-SymbolicName: com.acme.core\nBundle-Version: 1.0.0\n", nil)
	for index := 0; index < mcpMaxDetailItems+2; index++ {
		name := fmt.Sprintf("com.acme.consumer%02d", index)
		manifest := fmt.Sprintf("Manifest-Version: 1.0\nBundle-SymbolicName: %s\nBundle-Version: 1.0.0\nRequire-Bundle: com.acme.core\n", name)
		writeMCPBundle(t, root, name, manifest, nil)
	}
	server := osgiMCPServer(t, root, false)
	text, err := server.osgiBundle(mcpWorkspaceArgs{SymbolicName: "com.acme.core", Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Impact *eclipsepde.Impact     `json:"impact"`
		Graph  *eclipsepde.FocusGraph `json:"graph"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Impact == nil || len(payload.Impact.DirectConsumers) != mcpMaxDetailItems {
		t.Fatalf("impact = %+v", payload.Impact)
	}
	if payload.Graph == nil || len(payload.Graph.Nodes) != mcpMaxDetailItems || !payload.Graph.Truncated {
		t.Fatalf("graph = %+v", payload.Graph)
	}
	for _, limit := range []int{0, 201} {
		text, err = server.osgiSearch(mcpWorkspaceArgs{Query: "com.acme.consumer", Limit: limit})
		if err != nil {
			t.Fatal(err)
		}
		var search struct {
			Hits []json.RawMessage `json:"hits"`
		}
		if err := json.Unmarshal([]byte(text), &search); err != nil {
			t.Fatal(err)
		}
		if len(search.Hits) != 40 {
			t.Fatalf("search limit %d returned %d hits, want 40", limit, len(search.Hits))
		}
	}
}

func TestCovCLIOsgiPathsRejectEscapesAndAcceptAbsoluteCompare(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server := osgiMCPServer(t, root, false)
	outside := filepath.Join(t.TempDir(), "outside")
	for _, bundle := range []string{"../outside", outside} {
		if _, err := server.bundleManifestPath(root, bundle); err == nil {
			t.Errorf("bundleManifestPath(%q) accepted an escape", bundle)
		}
	}
	other := filepath.Join(root, "vendor", "other-target")
	writeMCPBundle(t, other, "com.acme.other", "Manifest-Version: 1.0\nBundle-SymbolicName: com.acme.other\nBundle-Version: 1.0.0\n", nil)
	text, err := server.osgiTarget(mcpWorkspaceArgs{Compare: other})
	if err != nil || !strings.Contains(text, "comparison") {
		t.Fatalf("absolute target comparison = %q, %v", text, err)
	}
}
