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
}
