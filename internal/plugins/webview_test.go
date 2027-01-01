package plugins

import (
	"strings"
	"testing"
)

const viewPluginManifest = `{"id":"view-pack","name":"View pack","runtime":"none",
	"permissions":["notifications","storage"],
	"contributes":{"views":[{"id":"dash","title":"Dashboard","location":"panel","web":"web/index.html"}]}}`

func installViewPlugin(t *testing.T, manager *PluginManager, pluginID, manifest string) {
	t.Helper()
	dir := writePluginDir(t, map[string]string{
		"manifest.json":  manifest,
		"web/index.html": "<html><body>hi</body></html>",
	})
	if _, err := manager.InstallPluginDirectory(dir); err != nil {
		t.Fatal(err)
	}
	if err := manager.EnablePlugin(pluginID); err != nil {
		t.Fatal(err)
	}
}

func TestViewContributionValidation(t *testing.T) {
	cases := map[string]string{
		"bad location":   `{"id":"view-pack","runtime":"none","contributes":{"views":[{"id":"v","location":"space","web":"w.html"}]}}`,
		"web escapes":    `{"id":"view-pack","runtime":"none","contributes":{"views":[{"id":"v","location":"panel","web":"../w.html"}]}}`,
		"web not html":   `{"id":"view-pack","runtime":"none","contributes":{"views":[{"id":"v","location":"panel","web":"w.js"}]}}`,
		"missing web":    `{"id":"view-pack","runtime":"none","contributes":{"views":[{"id":"v","location":"panel"}]}}`,
		"duplicate view": `{"id":"view-pack","runtime":"none","contributes":{"views":[{"id":"v","location":"panel","web":"a.html"},{"id":"v","location":"panel","web":"b.html"}]}}`,
	}
	manager, _ := newTestPluginManager(t)
	for name, manifest := range cases {
		if _, err := manager.InstallPlugin(manifest); err == nil {
			t.Errorf("%s: expected manifest rejection", name)
		}
	}
}

func TestViewContributionListed(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	installViewPlugin(t, manager, "view-pack", viewPluginManifest)
	var found *Contribution
	for _, c := range manager.GetContributions() {
		if c.Kind == "view" {
			copy := c
			found = &copy
		}
	}
	if found == nil {
		t.Fatal("view contribution not listed")
	}
	if found.ID != "dash" || found.Title != "Dashboard" || found.Web != "web/index.html" || found.Location != "panel" {
		t.Fatalf("view contribution = %+v", found)
	}
}

func TestNotifyPluginPermission(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	installViewPlugin(t, manager, "view-pack", viewPluginManifest)

	var got *PluginNotification
	ConfigureNotifier(func(n PluginNotification) { got = &n })
	t.Cleanup(func() { ConfigureNotifier(nil) })

	if err := manager.NotifyPlugin("view-pack", "Title", "Body", "info"); err != nil {
		t.Fatal(err)
	}
	if got == nil || got.PluginID != "view-pack" || got.Message != "Body" {
		t.Fatalf("notification = %+v", got)
	}
	if err := manager.NotifyPlugin("view-pack", "Title", "Body", "bogus"); err == nil {
		t.Error("invalid notification type: expected error")
	}

	// Without the notifications permission the call is refused.
	installViewPlugin(t, manager, "view-pack-noperm", `{"id":"view-pack-noperm","name":"View pack","runtime":"none",
		"contributes":{"views":[{"id":"dash","location":"panel","web":"web/index.html"}]}}`)
	if err := manager.NotifyPlugin("view-pack-noperm", "Title", "Body", "info"); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("expected permission denial, got %v", err)
	}
}

func TestPluginStorageRoundtrip(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	installViewPlugin(t, manager, "view-pack", viewPluginManifest)

	if err := manager.PluginStorageSet("view-pack", "k", "v"); err != nil {
		t.Fatal(err)
	}
	value, err := manager.PluginStorageGet("view-pack", "k")
	if err != nil {
		t.Fatal(err)
	}
	if value != "v" {
		t.Fatalf("storage value = %q", value)
	}
	if err := manager.PluginStorageDelete("view-pack", "k"); err != nil {
		t.Fatal(err)
	}
	if value, err := manager.PluginStorageGet("view-pack", "k"); err != nil || value != "" {
		t.Fatalf("after delete: value=%q err=%v", value, err)
	}

	// Without the storage permission the calls are refused.
	installViewPlugin(t, manager, "view-pack-noperm", `{"id":"view-pack-noperm","name":"View pack","runtime":"none",
		"contributes":{"views":[{"id":"dash","location":"panel","web":"web/index.html"}]}}`)
	if err := manager.PluginStorageSet("view-pack-noperm", "k", "v"); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("expected permission denial, got %v", err)
	}
	if _, err := manager.PluginStorageGet("view-pack-noperm", "k"); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("expected permission denial, got %v", err)
	}
	if err := manager.PluginStorageDelete("view-pack-noperm", "k"); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("expected delete permission denial, got %v", err)
	}
}

func TestPluginStorageIsolatesPluginNamespaces(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	installViewPlugin(t, manager, "view-pack", viewPluginManifest)
	installViewPlugin(t, manager, "view-pack-2", `{"id":"view-pack-2","name":"View pack 2","runtime":"none",
		"permissions":["storage"],
		"contributes":{"views":[{"id":"dash","title":"Dashboard","location":"panel","web":"web/index.html"}]}}`)

	if err := manager.PluginStorageSet("view-pack", "shared", "first"); err != nil {
		t.Fatal(err)
	}
	if err := manager.PluginStorageSet("view-pack-2", "shared", "second"); err != nil {
		t.Fatal(err)
	}
	first, err := manager.PluginStorageGet("view-pack", "shared")
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.PluginStorageGet("view-pack-2", "shared")
	if err != nil {
		t.Fatal(err)
	}
	if first != "first" || second != "second" {
		t.Fatalf("storage namespaces leaked: first=%q second=%q", first, second)
	}
}

func TestPluginStorageSetEnforcesValueSizeLimit(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	installViewPlugin(t, manager, "view-pack", viewPluginManifest)
	if err := manager.PluginStorageSet("view-pack", "key", "before"); err != nil {
		t.Fatal(err)
	}

	err := manager.PluginStorageSet("view-pack", "key", strings.Repeat("x", MaxPluginStorageValueBytes+1))
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized value: expected size refusal, got %v", err)
	}
	value, getErr := manager.PluginStorageGet("view-pack", "key")
	if getErr != nil {
		t.Fatal(getErr)
	}
	if value != "before" {
		t.Fatalf("rejected write changed the stored value to %q", value)
	}
}

func TestPluginStorageRejectsEmptyKeysAndDisabledPlugins(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	installViewPlugin(t, manager, "view-pack", viewPluginManifest)

	if err := manager.PluginStorageSet("view-pack", "", "value"); err == nil {
		t.Error("set with empty key: expected refusal")
	}
	if _, err := manager.PluginStorageGet("view-pack", ""); err == nil {
		t.Error("get with empty key: expected refusal")
	}
	if err := manager.PluginStorageDelete("view-pack", ""); err == nil {
		t.Error("delete with empty key: expected refusal")
	}
	if err := manager.DisablePlugin("view-pack"); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.PluginStorageGet("view-pack", "key"); err == nil {
		t.Error("disabled plugin: expected refusal")
	}
}
