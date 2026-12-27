package cookiesync

import (
	"context"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readExtensionManifest(t *testing.T, dir string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	manifest := make(map[string]any)
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	return manifest
}

func TestExtensionVersionFollowsApplicationVersion(t *testing.T) {
	for input, want := range map[string]string{
		"2.2.5": "2.2.5", "v2.3.0": "2.3.0", "2.3.0-beta.1": "2.3.0", "dev": "0.0.0", "": "0.0.0",
	} {
		if got := extensionVersion(input); got != want {
			t.Errorf("extensionVersion(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestInstallerWritesVersionedAdOmniaCopies(t *testing.T) {
	root := t.TempDir()
	installer := NewExtensionInstaller(root, "v2.4.1-beta.1")
	var revealed string
	installer.Reveal = func(dir string) error {
		revealed = dir
		return nil
	}
	chromium := installer.Install(t.Context(), "chromium")
	if chromium.Error != "" || chromium.Version != "2.4.1" || revealed != chromium.Path {
		t.Fatalf("chromium install = %+v, revealed = %q", chromium, revealed)
	}
	manifest := readExtensionManifest(t, chromium.Path)
	if manifest["version"] != "2.4.1" || manifest["name"] != "adOmnia Cookie Sync" {
		t.Fatalf("chromium manifest = %v", manifest)
	}
	background, ok := manifest["background"].(map[string]any)
	if !ok || background["service_worker"] == nil {
		t.Fatalf("chromium background = %v", manifest["background"])
	}
	for _, name := range []string{"background.js", "popup.html", "popup.js", "icons/icon-128.png"} {
		if _, err := os.Stat(filepath.Join(chromium.Path, filepath.FromSlash(name))); err != nil {
			t.Errorf("%s is missing: %v", name, err)
		}
	}
	for _, name := range []string{"embed.go", "manifest.firefox.json", "README.md"} {
		if _, err := os.Stat(filepath.Join(chromium.Path, name)); !os.IsNotExist(err) {
			t.Errorf("%s should not be in the browser copy", name)
		}
	}
	rawBackground, err := os.ReadFile(filepath.Join(chromium.Path, "background.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawBackground), "adomnia:state") {
		t.Fatalf("background lost the adOmnia state marker: %s", rawBackground)
	}

	firefox := installer.Install(t.Context(), "firefox")
	if firefox.Error != "" || firefox.Path == chromium.Path {
		t.Fatalf("firefox install = %+v", firefox)
	}
	firefoxManifest := readExtensionManifest(t, firefox.Path)
	firefoxBackground, ok := firefoxManifest["background"].(map[string]any)
	if !ok || firefoxBackground["scripts"] == nil {
		t.Fatalf("firefox background = %v", firefoxManifest["background"])
	}
	settings, ok := firefoxManifest["browser_specific_settings"].(map[string]any)
	gecko, geckoOK := settings["gecko"].(map[string]any)
	if !ok || !geckoOK || gecko["id"] != "cookie-sync@adomnia-dev.com" {
		t.Fatalf("firefox settings = %v", firefoxManifest["browser_specific_settings"])
	}
	if result := installer.Install(t.Context(), "safari"); result.Error == "" {
		t.Fatal("an unknown browser must be refused")
	}
}

func TestRefreshInstalledOnlyRewritesExistingCopies(t *testing.T) {
	root := t.TempDir()
	installer := NewExtensionInstaller(root, "2.4.1")
	installed := installer.Install(t.Context(), "chromium")
	if installed.Error != "" {
		t.Fatalf("install: %s", installed.Error)
	}
	stale := filepath.Join(installed.Path, "removed-in-this-version.js")
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	installer.Version = "2.5.0"
	if err := installer.RefreshInstalled(t.Context()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if got := readExtensionManifest(t, installed.Path)["version"]; got != "2.5.0" {
		t.Fatalf("refreshed version = %v", got)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("stale asset survived refresh")
	}
	if _, err := os.Stat(filepath.Join(root, "browser-extension", "firefox")); !os.IsNotExist(err) {
		t.Fatal("refresh created an uninstalled Firefox copy")
	}
}

func TestInstallerValidatesRootAndContext(t *testing.T) {
	installer := NewExtensionInstaller("", "1.0.0")
	if result := installer.Install(t.Context(), "chromium"); result.Error == "" {
		t.Fatal("an empty data root must be refused")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	installer = NewExtensionInstaller(t.TempDir(), "1.0.0")
	if result := installer.Install(ctx, "chromium"); result.Error == "" {
		t.Fatal("a cancelled installation must be refused")
	}
}
