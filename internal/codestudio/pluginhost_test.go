package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/plugins"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

// pluginHostFixture sets up a Code Studio service with a plugin manager and a
// plugin carrying the given permissions.
func pluginHostFixture(t *testing.T, pluginID string, permissions string) (*Service, *plugins.PluginManager) {
	t.Helper()
	dir := t.TempDir()
	if err := storage.Open(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	plugins.Configure(dir)
	manager := plugins.NewPluginManager()
	plugins.AttachRuntime(manager, plugins.NewWasmRuntime())
	if err := manager.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Shutdown)
	manifest := `{"id":"` + pluginID + `","name":"Host test","runtime":"none","permissions":` + permissions + `}`
	pluginDir := filepath.Join(dir, "src-"+pluginID)
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.InstallPluginDirectory(pluginDir); err != nil {
		t.Fatal(err)
	}
	if err := manager.EnablePlugin(pluginID); err != nil {
		t.Fatal(err)
	}
	service := NewService(&memoryStore{}, nil)
	service.SetExtensionManager(manager)
	t.Cleanup(service.Shutdown)
	return service, manager
}

func TestPluginHostProjectsAndReadFile(t *testing.T) {
	service, _ := pluginHostFixture(t, "host-test", `["project.read"]`)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "note.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	sessionID := string(session.ID)

	// Untrusted project: no projects listed, reads refused.
	if projects, err := service.PluginHostProjects("host-test"); err != nil || len(projects) != 0 {
		t.Fatalf("untrusted projects = %+v, %v", projects, err)
	}
	if _, err := service.PluginHostReadFile("host-test", sessionID, "main.go"); err == nil {
		t.Fatal("untrusted project read allowed")
	}

	if _, err := service.SetToolAuthorization(sessionID, true); err != nil {
		t.Fatal(err)
	}
	projects, err := service.PluginHostProjects("host-test")
	if err != nil || len(projects) != 1 || projects[0].SessionID != sessionID {
		t.Fatalf("projects = %+v, %v", projects, err)
	}
	content, err := service.PluginHostReadFile("host-test", sessionID, "sub/note.txt")
	if err != nil || content != "hello" {
		t.Fatalf("read = %q, %v", content, err)
	}

	// Path escapes are refused.
	for _, path := range []string{"../outside.txt", "sub/../../outside.txt", "/etc/passwd", "C:\\windows\\win.ini"} {
		if _, err := service.PluginHostReadFile("host-test", sessionID, path); err == nil {
			t.Errorf("escape path %q allowed", path)
		}
	}
	if _, err := service.PluginHostReadFile("host-test", sessionID, "missing.txt"); err == nil {
		t.Error("missing file read allowed")
	}
	if _, err := service.PluginHostReadFile("host-test", sessionID, "sub"); err == nil {
		t.Error("directory read allowed")
	}
}

func TestPluginHostCapabilityEnforcement(t *testing.T) {
	service, manager := pluginHostFixture(t, "host-test", `["project.read"]`)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	sessionID := string(session.ID)
	if _, err := service.SetToolAuthorization(sessionID, true); err != nil {
		t.Fatal(err)
	}

	// A plugin without the capability is refused.
	pluginHostFixtureInstall(t, manager, "no-caps", `[]`)
	if _, err := service.PluginHostProjects("no-caps"); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("missing capability: expected denial, got %v", err)
	}
	if _, err := service.PluginHostReadFile("no-caps", sessionID, "main.go"); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("missing capability: expected denial, got %v", err)
	}

	// A disabled plugin is refused.
	if err := manager.DisablePlugin("host-test"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PluginHostProjects("host-test"); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("disabled plugin: expected denial, got %v", err)
	}
}

// pluginHostFixtureInstall installs and enables an additional runtime-none plugin.
func pluginHostFixtureInstall(t *testing.T, manager *plugins.PluginManager, pluginID, permissions string) {
	t.Helper()
	dir := t.TempDir()
	manifest := `{"id":"` + pluginID + `","name":"No caps","runtime":"none","permissions":` + permissions + `}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.InstallPluginDirectory(dir); err != nil {
		t.Fatal(err)
	}
	if err := manager.EnablePlugin(pluginID); err != nil {
		t.Fatal(err)
	}
}

func openTrustedPluginHostProject(t *testing.T, service *Service, root string) string {
	t.Helper()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetToolAuthorization(string(session.ID), true); err != nil {
		t.Fatal(err)
	}
	return string(session.ID)
}

func TestPluginHostReadFileEnforcesSizeLimit(t *testing.T) {
	service, _ := pluginHostFixture(t, "host-test", `["project.read"]`)
	root := t.TempDir()
	sessionID := openTrustedPluginHostProject(t, service, root)
	path := filepath.Join(root, "large.txt")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(maxPluginHostFileBytes + 1); err != nil {
		_ = file.Close() // best-effort cleanup after the failed truncate
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := service.PluginHostReadFile("host-test", sessionID, "large.txt"); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized project file: expected size refusal, got %v", err)
	}
}

func TestPluginHostReadFileRefusesSymlinkEscape(t *testing.T) {
	service, _ := pluginHostFixture(t, "host-test", `["project.read"]`)
	root := t.TempDir()
	sessionID := openTrustedPluginHostProject(t, service, root)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.txt")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	if _, err := service.PluginHostReadFile("host-test", sessionID, "link.txt"); err == nil {
		t.Fatal("symlink escape: expected refusal")
	}
}

func TestPluginHostRequiresAttachedPluginManager(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.PluginHostProjects("host-test"); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("missing plugin manager: expected denial, got %v", err)
	}
}
