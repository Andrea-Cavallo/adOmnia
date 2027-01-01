package plugins

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const skinPluginManifest = `{"id":"skin-pack","name":"Skin pack","runtime":"none",
	"contributes":{"skins":[{"id":"miami","name":"Miami","theme":"skins/miami.json","styles":"skins/miami.css"}]}}`

func installSkinPlugin(t *testing.T, manager *PluginManager) string {
	t.Helper()
	dir := writePluginDir(t, map[string]string{
		"manifest.json":    skinPluginManifest,
		"skins/miami.json": `{"id":"miami","name":"Miami","colors":{"surface-0":"#15101F"}}`,
		"skins/miami.css":  "html[data-skin='miami'] { color-scheme: dark; }",
	})
	installed, err := manager.InstallPluginDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.EnablePlugin("skin-pack"); err != nil {
		t.Fatal(err)
	}
	return installed.InstallDir
}

func TestSkinContributionValidation(t *testing.T) {
	cases := map[string]string{
		"theme escapes":      `{"id":"p","runtime":"none","contributes":{"skins":[{"id":"s","theme":"../x.json"}]}}`,
		"theme absolute":     `{"id":"p","runtime":"none","contributes":{"skins":[{"id":"s","theme":"/etc/x.json"}]}}`,
		"theme not json":     `{"id":"p","runtime":"none","contributes":{"skins":[{"id":"s","theme":"x.txt"}]}}`,
		"styles not css":     `{"id":"p","runtime":"none","contributes":{"skins":[{"id":"s","theme":"x.json","styles":"x.txt"}]}}`,
		"styles escapes":     `{"id":"p","runtime":"none","contributes":{"skins":[{"id":"s","theme":"x.json","styles":"..\\x.css"}]}}`,
		"duplicate skin id":  `{"id":"p","runtime":"none","contributes":{"skins":[{"id":"s","theme":"a.json"},{"id":"s","theme":"b.json"}]}}`,
		"missing theme file": `{"id":"p","runtime":"none","contributes":{"skins":[{"id":"s"}]}}`,
	}
	manager, _ := newTestPluginManager(t)
	for name, manifest := range cases {
		if _, err := manager.InstallPlugin(manifest); err == nil {
			t.Errorf("%s: expected manifest rejection", name)
		}
	}
	valid := `{"id":"p","runtime":"none","contributes":{"skins":[{"id":"s","theme":"skins/x.json"}]}}`
	if _, err := manager.InstallPlugin(valid); err != nil {
		t.Errorf("valid skin manifest rejected: %v", err)
	}
}

func TestSkinContributionListed(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	installSkinPlugin(t, manager)
	var found *Contribution
	for i, c := range manager.GetContributions() {
		if c.Kind == "skin" {
			found = &manager.GetContributions()[i]
		}
	}
	if found == nil {
		t.Fatal("skin contribution not listed")
	}
	if found.ID != "miami" || found.Title != "Miami" || found.PluginID != "skin-pack" {
		t.Fatalf("skin contribution = %+v", found)
	}
	if found.Theme != "skins/miami.json" || found.Styles != "skins/miami.css" {
		t.Fatalf("skin paths = %+v", found)
	}
}

func TestReadPluginAsset(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	installSkinPlugin(t, manager)

	encoded, err := manager.ReadPluginAsset("skin-pack", "skins/miami.css")
	if err != nil {
		t.Fatal(err)
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("asset is not base64: %v", err)
	}
	if !strings.Contains(string(data), "data-skin='miami'") {
		t.Fatalf("asset content = %q", data)
	}

	// Backslash separators are accepted like manifest paths.
	if _, err := manager.ReadPluginAsset("skin-pack", `skins\miami.json`); err != nil {
		t.Fatalf("backslash path rejected: %v", err)
	}
}

func TestReadPluginAssetRefusesEscapes(t *testing.T) {
	manager, dataDir := newTestPluginManager(t)
	installSkinPlugin(t, manager)
	secret := filepath.Join(dataDir, "secret.txt")
	if err := os.WriteFile(secret, []byte("top secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := map[string]string{
		"traversal":      "../secret.txt",
		"deep traversal": "skins/../../secret.txt",
		"absolute":       secret,
		"missing file":   "skins/nope.json",
		"directory":      "skins",
	}
	for name, path := range cases {
		if _, err := manager.ReadPluginAsset("skin-pack", path); err == nil {
			t.Errorf("%s: expected refusal for %q", name, path)
		}
	}

	if _, err := manager.ReadPluginAsset("unknown-plugin", "skins/miami.json"); err == nil {
		t.Error("unknown plugin: expected refusal")
	}
	if err := manager.DisablePlugin("skin-pack"); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.ReadPluginAsset("skin-pack", "skins/miami.json"); err == nil {
		t.Error("disabled plugin: expected refusal")
	}
}

func TestReadPluginAssetRefusesSymlink(t *testing.T) {
	manager, dataDir := newTestPluginManager(t)
	dir := installSkinPlugin(t, manager)
	outside := filepath.Join(dataDir, "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "skins", "link.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	if _, err := manager.ReadPluginAsset("skin-pack", "skins/link.txt"); err == nil {
		t.Error("symlink escape: expected refusal")
	}
}

func TestReadPluginAssetEnforcesSizeLimit(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	dir := installSkinPlugin(t, manager)
	path := filepath.Join(dir, "skins", "large.css")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(MaxPluginAssetBytes + 1); err != nil {
		_ = file.Close() // best-effort cleanup after the failed truncate
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := manager.ReadPluginAsset("skin-pack", "skins/large.css"); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized asset: expected size refusal, got %v", err)
	}
}

func TestReadPluginAssetRefusesUnhealthyPlugin(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	installSkinPlugin(t, manager)
	manager.mu.Lock()
	manager.plugins["skin-pack"].Error = "broken entrypoint"
	manager.mu.Unlock()

	if _, err := manager.ReadPluginAsset("skin-pack", "skins/miami.json"); err == nil || !strings.Contains(err.Error(), "not healthy") {
		t.Fatalf("unhealthy plugin: expected refusal, got %v", err)
	}
}
