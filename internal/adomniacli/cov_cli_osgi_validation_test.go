package adomniacli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/eclipsepde"
)

func TestCovCLIOsgiToolsRejectMissingWorkspaceBeforeArguments(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	missing := filepath.Join(root, "missing")
	raw, err := json.Marshal(map[string]string{"workspace": missing})
	if err != nil {
		t.Fatal(err)
	}
	server := osgiMCPServer(t, root, true)
	for _, name := range []string{
		"osgi_bundles", "osgi_bundle", "osgi_search", "osgi_impact", "osgi_diagnose",
		"osgi_resolve", "osgi_target", "osgi_set_target", "osgi_manifest_set",
		"osgi_manifest_requirement", "osgi_import_plugins", "osgi_add_target_jars",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := server.callWorkspaceTool(name, raw); err == nil || !strings.Contains(err.Error(), "is not a folder") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestCovCLIOsgiBundleQueryCanReturnAnEmptyPage(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server := osgiMCPServer(t, root, false)
	text, err := server.osgiBundles(mcpWorkspaceArgs{Query: "zzzz-no-such-bundle-123456"})
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Total int `json:"total"`
	}
	if err := json.Unmarshal([]byte(text), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 0 {
		t.Fatalf("empty query page = %s", text)
	}
}

func TestCovCLIOsgiDiagnoseNormalizesSeverityAndFilters(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server := osgiMCPServer(t, root, false)
	report, _, err := server.osgiReport("")
	if err != nil {
		t.Fatal(err)
	}
	report.Diagnostics = []eclipsepde.Diagnostic{
		{Bundle: "a", Severity: "error", Title: "match"},
		{Bundle: "b", Severity: "warning", Title: "other"},
	}
	report.RuntimeDiagnostics = []eclipsepde.Diagnostic{{Bundle: "a", Severity: "info", Title: "runtime"}}
	text, err := server.osgiDiagnose(mcpWorkspaceArgs{Severity: " ERROR "})
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Total       int                     `json:"total"`
		Diagnostics []eclipsepde.Diagnostic `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Total != 1 || len(payload.Diagnostics) != 1 || payload.Diagnostics[0].Title != "match" {
		t.Fatalf("diagnostics = %s", text)
	}
}

func TestCovCLIOsgiResolveRejectsMalformedManifest(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server := osgiMCPServer(t, root, false)
	if _, err := server.osgiResolve(mcpWorkspaceArgs{Manifest: "Malformed"}); err == nil || !strings.Contains(err.Error(), "malformed manifest line") {
		t.Fatalf("malformed manifest error = %v", err)
	}
}

func TestCovCLIOsgiManifestReadsAndImportSetupErrors(t *testing.T) {
	t.Run("manifest set read", func(t *testing.T) {
		root := mcpOsgiWorkspace(t)
		if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
			t.Fatal(err)
		}
		server := osgiMCPServer(t, root, true)
		if _, err := server.osgiManifestSet(mcpWorkspaceArgs{Bundle: "empty", Header: "X-Test", Value: "value"}); err == nil {
			t.Fatal("a bundle without MANIFEST.MF must fail")
		}
	})
	t.Run("manifest requirement read", func(t *testing.T) {
		root := mcpOsgiWorkspace(t)
		if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
			t.Fatal(err)
		}
		server := osgiMCPServer(t, root, true)
		if _, err := server.osgiManifestRequirement(mcpWorkspaceArgs{Bundle: "empty", Kind: "import-package", Name: "example.api"}); err == nil {
			t.Fatal("a bundle without MANIFEST.MF must fail")
		}
	})
	t.Run("plugin destination setup", func(t *testing.T) {
		root := mcpOsgiWorkspace(t)
		sourceParent := t.TempDir()
		source := filepath.Join(sourceParent, "com.acme.imported")
		writeMCPBundle(t, sourceParent, "com.acme.imported", "Manifest-Version: 1.0\nBundle-SymbolicName: com.acme.imported\nBundle-Version: 1.0.0\n", nil)
		if err := os.WriteFile(filepath.Join(root, "plugins"), []byte("not a directory"), 0o644); err != nil {
			t.Fatal(err)
		}
		server := osgiMCPServer(t, root, true)
		if _, err := server.osgiImportPlugins(mcpWorkspaceArgs{Sources: []string{source}}); err == nil || !strings.Contains(err.Error(), "create plugins folder") {
			t.Fatalf("plugin setup error = %v", err)
		}
	})
	t.Run("jar target settings", func(t *testing.T) {
		root := t.TempDir()
		writeMCPFile(t, filepath.Join(root, ".adomnia", "eclipse-target.json"), "{")
		server := osgiMCPServer(t, root, true)
		if _, err := server.osgiAddTargetJars(mcpWorkspaceArgs{Files: []string{"unused.jar"}}); err == nil {
			t.Fatal("invalid target settings must fail")
		}
	})
}
