package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHelloExamplePlugin installs the bundled example plugin the way a user
// would (Install Plugin Directory) and exercises the whole contribution chain:
// skin + view listing, asset serving, the JS action, notify and storage.
// It keeps the example honest: if the example rots, this test fails.
func TestHelloExamplePlugin(t *testing.T) {
	exampleDir := filepath.Join("..", "..", "examples", "plugins", "hello-adomnia")
	if _, err := os.Stat(filepath.Join(exampleDir, "manifest.json")); err != nil {
		t.Skipf("example plugin not available: %v", err)
	}

	manager, _ := newTestPluginManager(t)
	if _, err := manager.InstallPluginDirectory(exampleDir); err != nil {
		t.Fatalf("install example: %v", err)
	}
	if err := manager.EnablePlugin("hello-adomnia"); err != nil {
		t.Fatalf("enable example: %v", err)
	}

	kinds := map[string][]Contribution{}
	for _, c := range manager.GetContributions() {
		kinds[c.Kind] = append(kinds[c.Kind], c)
	}
	skin := firstContribution(kinds["skin"])
	if skin == nil || skin.ID != "neon" || skin.Theme != "skins/neon.json" || skin.Styles != "skins/neon.css" {
		t.Fatalf("skin contribution = %+v", skin)
	}
	var view, dialogView *Contribution
	for i := range kinds["view"] {
		switch kinds["view"][i].Location {
		case "panel":
			view = &kinds["view"][i]
		case "dialog":
			dialogView = &kinds["view"][i]
		}
	}
	if view == nil || view.ID != "hello" || view.Web != "web/index.html" {
		t.Fatalf("panel view = %+v", view)
	}
	if dialogView == nil || dialogView.Web != "web/about.html" {
		t.Fatalf("dialog view = %+v", dialogView)
	}
	status := firstContribution(kinds["statusBar"])
	if status == nil || status.Action != "greet" || status.Title != "Hello" {
		t.Fatalf("statusBar contribution = %+v", status)
	}

	// The web view pages and the skin files are served through ReadPluginAsset.
	for _, path := range []string{"web/index.html", "web/about.html", "web/style.css", "skins/neon.json", "skins/neon.css"} {
		if _, err := manager.ReadPluginAsset("hello-adomnia", path); err != nil {
			t.Errorf("read asset %s: %v", path, err)
		}
	}

	// The JS action runs through the sandbox.
	result := manager.ExecuteAction("hello-adomnia", "greet", map[string]any{"name": "test"})
	if !result.Success {
		t.Fatalf("greet failed: %s", result.Error)
	}
	data, ok := result.Data.(map[string]any)
	if !ok || !strings.Contains(stringResult(data["message"]), "Hello, test!") {
		t.Fatalf("greet result = %+v", result.Data)
	}

	// Notify and storage work with the declared permissions.
	var notified *PluginNotification
	ConfigureNotifier(func(n PluginNotification) { notified = &n })
	t.Cleanup(func() { ConfigureNotifier(nil) })
	if err := manager.NotifyPlugin("hello-adomnia", "t", "m", "info"); err != nil {
		t.Fatalf("notify: %v", err)
	}
	if notified == nil {
		t.Fatal("notification not delivered")
	}
	if err := manager.PluginStorageSet("hello-adomnia", "k", "v"); err != nil {
		t.Fatalf("storage set: %v", err)
	}
	if value, err := manager.PluginStorageGet("hello-adomnia", "k"); err != nil || value != "v" {
		t.Fatalf("storage get = %q, %v", value, err)
	}
}

func stringResult(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

func firstContribution(items []Contribution) *Contribution {
	if len(items) == 0 {
		return nil
	}
	return &items[0]
}
