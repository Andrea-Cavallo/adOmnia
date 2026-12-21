package adomniacli

import (
	"archive/zip"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/eclipsepde"
)

func covCLIWorkspaceTool(t *testing.T, server *mcpServer, name string, arguments any) (string, error) {
	t.Helper()
	var raw []byte
	if arguments != nil {
		data, err := json.Marshal(arguments)
		if err != nil {
			t.Fatal(err)
		}
		raw = data
	}
	return server.callWorkspaceTool(name, raw)
}

func covCLIJar(t *testing.T, dir, name, manifest string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entry, err := archive.Create("META-INF/MANIFEST.MF")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCovCLIOsgiReadTools(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server := osgiMCPServer(t, root, false)
	if _, err := server.callWorkspaceTool("osgi_bundles", []byte(`{`)); err == nil {
		t.Fatal("invalid arguments must fail")
	}
	if _, err := server.callWorkspaceTool("no_such_tool", []byte(`{}`)); err == nil {
		t.Fatal("unknown workspace tool must fail")
	}
	if _, err := covCLIWorkspaceTool(t, server, "osgi_search", map[string]any{"query": " "}); err == nil || !strings.Contains(err.Error(), "query is required") {
		t.Fatalf("empty search = %v", err)
	}
	text, err := covCLIWorkspaceTool(t, server, "osgi_search", map[string]any{"query": "core", "limit": 2})
	if err != nil || !strings.Contains(text, "com.acme.core") || !strings.Contains(text, "hits") {
		t.Fatalf("search = %s %v", text, err)
	}
	// Impact by class and error paths.
	if _, err := covCLIWorkspaceTool(t, server, "osgi_impact", map[string]any{}); err == nil || !strings.Contains(err.Error(), "symbolicName or class is required") {
		t.Fatalf("empty impact = %v", err)
	}
	if _, err := covCLIWorkspaceTool(t, server, "osgi_impact", map[string]any{"class": "com.acme.NoSuch"}); err == nil {
		t.Fatal("impact for an unknown class must fail")
	}
	text, err = covCLIWorkspaceTool(t, server, "osgi_impact", map[string]any{"class": "com.acme.core.Activator"})
	if err != nil || !strings.Contains(text, "matchedClass") && !strings.Contains(text, "com.acme.core") {
		t.Fatalf("class impact = %s %v", text, err)
	}
	if _, err := covCLIWorkspaceTool(t, server, "osgi_impact", map[string]any{"symbolicName": "missing.bundle"}); err == nil {
		t.Fatal("impact for an unknown bundle must fail")
	}
	// Diagnose filters and includes runtime diagnostics.
	if _, err := covCLIWorkspaceTool(t, server, "osgi_diagnose", map[string]any{"symbolicName": "com.acme.ui", "severity": "error"}); err != nil {
		t.Fatal(err)
	}
	report, _, err := server.osgiReport(root)
	if err != nil {
		t.Fatal(err)
	}
	report.RuntimeDiagnostics = []eclipsepde.Diagnostic{{Bundle: "com.acme.core", Severity: "warning", Title: "runtime issue"}}
	text, err = covCLIWorkspaceTool(t, server, "osgi_diagnose", map[string]any{"symbolicName": "com.acme.core", "severity": "warning"})
	if err != nil || !strings.Contains(text, "runtime issue") {
		t.Fatalf("diagnose runtime = %s %v", text, err)
	}
	text, err = covCLIWorkspaceTool(t, server, "osgi_diagnose", map[string]any{"symbolicName": "no.such.bundle"})
	if err != nil || (!strings.Contains(text, `"total": 0`) && !strings.Contains(text, `"total":0`)) {
		t.Fatalf("diagnose empty = %s %v", text, err)
	}
	// Resolve errors.
	if _, err := covCLIWorkspaceTool(t, server, "osgi_resolve", map[string]any{}); err == nil || !strings.Contains(err.Error(), "manifest or bundle is required") {
		t.Fatalf("resolve empty = %v", err)
	}
	if _, err := covCLIWorkspaceTool(t, server, "osgi_resolve", map[string]any{"bundle": "nonexistent"}); err == nil {
		t.Fatal("resolve missing bundle must fail")
	}
	// Target compare: a relative folder comparison and an invalid path.
	other := filepath.Join(root, "vendor", "other-target")
	writeMCPBundle(t, other, "com.acme.other", "Manifest-Version: 1.0\nBundle-SymbolicName: com.acme.other\nBundle-Version: 9.0.0\n", nil)
	text, err = covCLIWorkspaceTool(t, server, "osgi_target", map[string]any{"compare": "vendor/other-target"})
	if err != nil || !strings.Contains(text, "comparison") {
		t.Fatalf("target compare = %s %v", text, err)
	}
	if _, err := covCLIWorkspaceTool(t, server, "osgi_target", map[string]any{"compare": "vendor/does-not-exist"}); err == nil {
		t.Fatal("invalid compare path must fail")
	}
	// Missing workspace.
	if _, err := server.workspaceRoot(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing workspace must fail")
	}
	if _, err := covCLIWorkspaceTool(t, server, "osgi_workspace", map[string]any{"workspace": filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("osgi_workspace with missing workspace must fail")
	}
}

func TestCovCLIOsgiSetTargetAndManifestEdits(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	if _, err := covCLIWorkspaceTool(t, osgiMCPServer(t, root, false), "osgi_set_target", map[string]any{"path": "vendor/target"}); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Fatalf("set target without write = %v", err)
	}
	server := osgiMCPServer(t, root, true)
	if _, err := covCLIWorkspaceTool(t, server, "osgi_set_target", map[string]any{}); err == nil || !strings.Contains(err.Error(), "path is required") {
		t.Fatalf("set target empty path = %v", err)
	}
	newTarget := filepath.Join(root, "vendor", "target2")
	writeMCPBundle(t, newTarget, "com.acme.extra", "Manifest-Version: 1.0\nBundle-SymbolicName: com.acme.extra\nBundle-Version: 1.0.0\n", nil)
	text, err := covCLIWorkspaceTool(t, server, "osgi_set_target", map[string]any{"path": "vendor/target2"})
	if err != nil || !strings.Contains(text, "target2") || !strings.Contains(text, "hasTarget") {
		t.Fatalf("set target = %s %v", text, err)
	}
	if _, err := covCLIWorkspaceTool(t, server, "osgi_set_target", map[string]any{"path": filepath.Join(t.TempDir(), "missing-target")}); err == nil {
		t.Fatal("set target to a missing path must fail")
	}

	// Manifest set errors.
	if _, err := covCLIWorkspaceTool(t, osgiMCPServer(t, root, false), "osgi_manifest_set", map[string]any{"bundle": "com.acme.core", "header": "Bundle-Vendor", "value": "ACME"}); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Fatalf("manifest set without write = %v", err)
	}
	cases := []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"header": "A", "value": "B"}, "bundle is required"},
		{map[string]any{"bundle": "missing-bundle", "header": "A", "value": "B"}, "not found"},
		{map[string]any{"bundle": "com.acme.core", "header": "A", "value": "B", "expectedSha256": "deadbeef"}, "changed meanwhile"},
		{map[string]any{"bundle": "com.acme.core", "header": " ", "value": "B"}, "header is required"},
		{map[string]any{"bundle": "com.acme.core", "header": "Bad", "value": "a\nb"}, "single line"},
	}
	for _, tc := range cases {
		if _, err := covCLIWorkspaceTool(t, server, "osgi_manifest_set", tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("manifest set %v = %v, want %q", tc.args, err, tc.want)
		}
	}
	jarPath := covCLIJar(t, root, "com.acme.bundle.jar", "Manifest-Version: 1.0\nBundle-SymbolicName: com.acme.bundle\nBundle-Version: 1.0.0\n")
	if _, err := covCLIWorkspaceTool(t, server, "osgi_manifest_set", map[string]any{"bundle": filepath.Base(jarPath), "header": "X", "value": "Y"}); err == nil || !strings.Contains(err.Error(), "inside a jar") {
		t.Fatalf("manifest set on jar = %v", err)
	}
	// Set, repeat (no change) and remove a header.
	text, err = covCLIWorkspaceTool(t, server, "osgi_manifest_set", map[string]any{"bundle": "com.acme.core", "header": "Bundle-Vendor", "value": "ACME"})
	if err != nil || !strings.Contains(text, `"changed": true`) && !strings.Contains(text, `"changed":true`) {
		t.Fatalf("manifest set = %s %v", text, err)
	}
	text, err = covCLIWorkspaceTool(t, server, "osgi_manifest_set", map[string]any{"bundle": "com.acme.core", "header": "Bundle-Vendor", "value": "ACME"})
	if err != nil || !strings.Contains(text, `"changed": false`) && !strings.Contains(text, `"changed":false`) {
		t.Fatalf("manifest set no-op = %s %v", text, err)
	}
	text, err = covCLIWorkspaceTool(t, server, "osgi_manifest_set", map[string]any{"bundle": "com.acme.core/META-INF/MANIFEST.MF", "header": "Bundle-Vendor", "value": ""})
	if err != nil || !strings.Contains(text, `"changed": true`) && !strings.Contains(text, `"changed":true`) {
		t.Fatalf("manifest remove = %s %v", text, err)
	}
	manifest, _ := os.ReadFile(filepath.Join(root, "com.acme.core", "META-INF", "MANIFEST.MF"))
	if strings.Contains(string(manifest), "Bundle-Vendor") {
		t.Fatalf("removed header still present: %s", manifest)
	}

	// Manifest requirement errors and require-bundle path.
	if _, err := covCLIWorkspaceTool(t, osgiMCPServer(t, root, false), "osgi_manifest_requirement", map[string]any{"bundle": "com.acme.ui", "kind": "import-package", "name": "x"}); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Fatalf("requirement without write = %v", err)
	}
	if _, err := covCLIWorkspaceTool(t, server, "osgi_manifest_requirement", map[string]any{"bundle": "missing", "kind": "import-package", "name": "x"}); err == nil {
		t.Fatal("requirement on missing bundle must fail")
	}
	if _, err := covCLIWorkspaceTool(t, server, "osgi_manifest_requirement", map[string]any{"bundle": "com.acme.ui", "kind": "weird", "name": "x"}); err == nil || !strings.Contains(err.Error(), "unknown requirement kind") {
		t.Fatalf("requirement bad kind = %v", err)
	}
	if _, err := covCLIWorkspaceTool(t, server, "osgi_manifest_requirement", map[string]any{"bundle": "com.acme.ui", "kind": "import-package", "name": " "}); err == nil || !strings.Contains(err.Error(), "needs a package or bundle name") {
		t.Fatalf("requirement empty name = %v", err)
	}
	text, err = covCLIWorkspaceTool(t, server, "osgi_manifest_requirement", map[string]any{"bundle": "com.acme.ui", "kind": "require-bundle", "name": "org.example.lib", "versionRange": "[1.0.0,2.0.0)"})
	if err != nil || !strings.Contains(text, "Require-Bundle") || (!strings.Contains(text, `"added": true`) && !strings.Contains(text, `"added":true`)) {
		t.Fatalf("require-bundle = %s %v", text, err)
	}
	text, err = covCLIWorkspaceTool(t, server, "osgi_manifest_requirement", map[string]any{"bundle": "com.acme.ui", "kind": "require-bundle", "name": "org.example.lib", "versionRange": "[1.0.0,2.0.0)"})

	covCLIOsgiSetTargetAndManifestEditsPart2(t, err, text, server)
}

// covCLIOsgiSetTargetAndManifestEditsPart2 continues TestCovCLIOsgiSetTargetAndManifestEdits with the same fixtures.
func covCLIOsgiSetTargetAndManifestEditsPart2(t *testing.T, err error, text string, server *mcpServer) {
	t.Helper()
	if err != nil || (!strings.Contains(text, `"added": false`) && !strings.Contains(text, `"added":false`)) {
		t.Fatalf("require-bundle duplicate = %s %v", text, err)
	}
	text, err = covCLIWorkspaceTool(t, server, "osgi_manifest_requirement", map[string]any{"bundle": "com.acme.ui", "kind": "import-package", "name": "com.acme.missing"})
	if err != nil || (!strings.Contains(text, `"added": false`) && !strings.Contains(text, `"added":false`)) {
		t.Fatalf("import-package duplicate = %s %v", text, err)
	}
}

func TestCovCLIOsgiImportPluginsAndJars(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	if _, err := covCLIWorkspaceTool(t, osgiMCPServer(t, root, false), "osgi_import_plugins", map[string]any{"sources": []string{}}); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Fatalf("import without write = %v", err)
	}
	server := osgiMCPServer(t, root, true)
	if _, err := covCLIWorkspaceTool(t, server, "osgi_import_plugins", map[string]any{}); err == nil || !strings.Contains(err.Error(), "sources is required") {
		t.Fatalf("import no sources = %v", err)
	}
	// A valid external plugin folder is copied into plugins/<name>.
	sourceParent := t.TempDir()
	source := filepath.Join(sourceParent, "com.acme.imported")
	writeMCPBundle(t, sourceParent, "com.acme.imported", "Manifest-Version: 1.0\nBundle-SymbolicName: com.acme.imported\nBundle-Version: 1.0.0\n", map[string]string{"readme.txt": "hello"})
	text, err := covCLIWorkspaceTool(t, server, "osgi_import_plugins", map[string]any{"sources": []string{source}})
	if err != nil || !strings.Contains(text, "plugins/com.acme.imported") {
		t.Fatalf("import = %s %v", text, err)
	}
	if _, err := os.Stat(filepath.Join(root, "plugins", "com.acme.imported", "readme.txt")); err != nil {
		t.Fatalf("imported file missing: %v", err)
	}
	// Importing the same folder again is skipped, not an error.
	text, err = covCLIWorkspaceTool(t, server, "osgi_import_plugins", map[string]any{"sources": []string{source}})
	if err != nil || !strings.Contains(text, "already exists") {
		t.Fatalf("second import = %s %v", text, err)
	}
	// A folder without .project is skipped.
	plain := t.TempDir()
	text, err = covCLIWorkspaceTool(t, server, "osgi_import_plugins", map[string]any{"sources": []string{plain}})
	if err != nil || !strings.Contains(text, ".project missing") {
		t.Fatalf("plain import = %s %v", text, err)
	}

	// Add JARs to the active target folder.
	if _, err := covCLIWorkspaceTool(t, osgiMCPServer(t, root, false), "osgi_add_target_jars", map[string]any{"files": []string{}}); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Fatalf("jars without write = %v", err)
	}
	if _, err := covCLIWorkspaceTool(t, server, "osgi_add_target_jars", map[string]any{}); err == nil || !strings.Contains(err.Error(), "files is required") {
		t.Fatalf("jars without files = %v", err)
	}
	jarsDir := t.TempDir()
	validJar := covCLIJar(t, jarsDir, "com.acme.loose.jar", "Manifest-Version: 1.0\nBundle-SymbolicName: com.acme.loose\nBundle-Version: 1.0.0\n")
	textFile := filepath.Join(jarsDir, "notes.txt")
	if err := os.WriteFile(textFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	brokenJar := filepath.Join(jarsDir, "broken.jar")
	if err := os.WriteFile(brokenJar, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	text, err = covCLIWorkspaceTool(t, server, "osgi_add_target_jars", map[string]any{"files": []string{validJar, textFile, brokenJar}})
	if err != nil || !strings.Contains(text, "com.acme.loose.jar") || !strings.Contains(text, "not a JAR") || !strings.Contains(text, "broken.jar") {
		t.Fatalf("add jars = %s %v", text, err)
	}
	if _, err := os.Stat(filepath.Join(root, "vendor", "target", "com.acme.loose.jar")); err != nil {
		t.Fatalf("jar not copied into target: %v", err)
	}
	text, err = covCLIWorkspaceTool(t, server, "osgi_add_target_jars", map[string]any{"files": []string{validJar}})
	if err != nil || !strings.Contains(text, "already in the target folder") {
		t.Fatalf("duplicate jar = %s %v", text, err)
	}
	// A workspace with no target platform reports a clear error.
	noTarget := osgiMCPServer(t, t.TempDir(), true)
	if _, err := covCLIWorkspaceTool(t, noTarget, "osgi_add_target_jars", map[string]any{"files": []string{validJar}}); err == nil || !strings.Contains(err.Error(), "choose a target platform first") {
		t.Fatalf("add jars without target = %v", err)
	}
	_ = fmt.Sprintf
}
