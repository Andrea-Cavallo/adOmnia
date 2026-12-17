package plugins

import (
	"context"
	"encoding/base64"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func installJSPlugin(t *testing.T, manager *PluginManager, manifestJSON, source string) {
	t.Helper()
	if _, err := manager.InstallPluginPackage(manifestJSON, map[string]string{
		"manifest.json": base64.StdEncoding.EncodeToString([]byte(manifestJSON)),
		"main.js":       base64.StdEncoding.EncodeToString([]byte(source)),
	}); err != nil {
		t.Fatalf("InstallPluginPackage() error = %v", err)
	}
}

func decodeHostResult(t *testing.T, raw jsonv1.RawMessage) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode host result %s: %v", raw, err)
	}
	return out
}

func TestSandboxLifecycle(t *testing.T) {
	runtime := NewWasmRuntime()
	if err := runtime.Init(); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if err := runtime.SetMemoryLimit("ghost", 10); err == nil {
		t.Fatal("SetMemoryLimit on a missing sandbox succeeded")
	}
	if err := runtime.SetTimeLimit("ghost", 10); err == nil {
		t.Fatal("SetTimeLimit on a missing sandbox succeeded")
	}
	if err := runtime.DestroySandbox("ghost"); err == nil {
		t.Fatal("DestroySandbox on a missing sandbox succeeded")
	}
	if err := runtime.CreateSandbox("p1"); err != nil {
		t.Fatalf("CreateSandbox() error = %v", err)
	}
	if err := runtime.CreateSandbox("p1"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate CreateSandbox() error = %v", err)
	}
	for _, bad := range []int64{0, -1} {
		if err := runtime.SetMemoryLimit("p1", bad); err == nil {
			t.Fatalf("SetMemoryLimit(%d) accepted", bad)
		}
		if err := runtime.SetTimeLimit("p1", bad); err == nil {
			t.Fatalf("SetTimeLimit(%d) accepted", bad)
		}
	}
	if err := runtime.SetMemoryLimit("p1", 2048); err != nil {
		t.Fatal(err)
	}
	if err := runtime.SetTimeLimit("p1", 1500); err != nil {
		t.Fatal(err)
	}
	status, err := runtime.GetSandboxStatus("p1")
	if err != nil {
		t.Fatal(err)
	}
	if status.MaxMemory != 2048 || status.Timeout != 1500*time.Millisecond || status.Running || status.HostFuncs != nil {
		t.Fatalf("status = %+v", status)
	}

	runtime.mu.Lock()
	runtime.sandboxes["p1"].Running = true
	runtime.mu.Unlock()
	if err := runtime.DestroySandbox("p1"); err == nil || !strings.Contains(err.Error(), "while running") {
		t.Fatalf("DestroySandbox() of running sandbox error = %v", err)
	}
	if result := runtime.Execute(ExecRequest{PluginID: "p1", Function: "x"}); result.Success || !strings.Contains(result.Error, "already running") {
		t.Fatalf("Execute() on a running sandbox = %+v", result)
	}
	runtime.mu.Lock()
	runtime.sandboxes["p1"].Running = false
	runtime.mu.Unlock()
	if err := runtime.DestroySandbox("p1"); err != nil {
		t.Fatalf("DestroySandbox() error = %v", err)
	}

	// Without a manager no plugin can be resolved.
	if result := runtime.Execute(ExecRequest{PluginID: "p2", Function: "x"}); result.Success || !strings.Contains(result.Error, "not attached") {
		t.Fatalf("Execute() without manager = %+v", result)
	}
	// GetSandboxStatus creates the sandbox on demand with the runtime defaults.
	fresh, err := runtime.GetSandboxStatus("p3")
	if err != nil || fresh.MaxMemory != 64*1024*1024 || fresh.Timeout != 10*time.Second {
		t.Fatalf("fresh status = %+v, %v", fresh, err)
	}
}

func TestRuntimeDescriptors(t *testing.T) {
	runtime := NewWasmRuntime()
	mode := runtime.GetRuntimeMode()
	if mode["mode"] != "javascript+wasm" || mode["jsReady"] != true || mode["wasmReady"] != true {
		t.Fatalf("mode = %+v", mode)
	}
	names := runtime.GetHostFunctions()
	slices.Sort(names)
	want := []string{"env.get", "http.fetch", "log.error", "log.info", "storage.delete", "storage.get", "storage.set", "ui.notify"}
	if !slices.Equal(names, want) {
		t.Fatalf("host functions = %v, want %v", names, want)
	}
}

func TestHostEnvGet(t *testing.T) {
	t.Setenv("TEMP", "/tmp/adomnia-test")
	tests := []struct {
		name    string
		args    string
		wantErr string
		want    string
	}{
		{name: "allowed lowercase", args: `{"name":"temp"}`, want: "/tmp/adomnia-test"},
		{name: "denied", args: `{"name":"AWS_SECRET_ACCESS_KEY"}`, wantErr: "access denied"},
		{name: "missing", args: `{}`, wantErr: "name is required"},
		{name: "invalid json", args: `{`, wantErr: "invalid args"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := hostEnvGet(context.Background(), jsonv1.RawMessage(tt.args))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			out := decodeHostResult(t, raw)
			if out["name"] != "TEMP" || out["value"] != tt.want {
				t.Fatalf("result = %+v", out)
			}
		})
	}
}

func TestHostLogFunctionsAppendToPluginLog(t *testing.T) {
	manager := NewPluginManager()
	manager.ClearPluginLogs("logger")
	t.Cleanup(func() { manager.ClearPluginLogs("logger") })
	if _, err := hostLogInfo(context.Background(), jsonv1.RawMessage(`{"message":"hello","pluginId":"logger"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := hostLogError(context.Background(), jsonv1.RawMessage(`{"message":"broken","pluginId":"logger"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := hostLogError(context.Background(), jsonv1.RawMessage(`[`)); err == nil {
		t.Fatal("hostLogError accepted invalid JSON")
	}
	if _, err := hostLogInfo(context.Background(), jsonv1.RawMessage(`[`)); err == nil {
		t.Fatal("hostLogInfo accepted invalid JSON")
	}
	logs := manager.GetPluginLogs("logger")
	if len(logs) != 2 || logs[0].Level != "info" || logs[0].Message != "hello" || logs[1].Level != "error" || logs[1].Message != "broken" {
		t.Fatalf("logs = %+v", logs)
	}
	manager.ClearPluginLogs("logger")
	if logs := manager.GetPluginLogs("logger"); len(logs) != 0 {
		t.Fatalf("logs after clear = %+v", logs)
	}
}

func TestHostUINotifyValidation(t *testing.T) {
	ConfigureNotifier(nil)
	t.Cleanup(func() { ConfigureNotifier(nil) })
	tests := []struct {
		args    string
		wantErr string
	}{
		{`{"message":"x","type":"loud"}`, "invalid notification type"},
		{`{"message":"  "}`, "message is required"},
		{`{"message":"x"}`, "not available"},
		{`nope`, "invalid args"},
	}
	for _, tt := range tests {
		if _, err := hostUINotify(context.Background(), jsonv1.RawMessage(tt.args)); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Fatalf("hostUINotify(%s) error = %v, want %q", tt.args, err, tt.wantErr)
		}
	}
	var got PluginNotification
	ConfigureNotifier(func(n PluginNotification) { got = n })
	if _, err := hostUINotify(context.Background(), jsonv1.RawMessage(`{"message":"done","pluginId":"p"}`)); err != nil {
		t.Fatal(err)
	}
	if got.Type != "info" || got.Message != "done" || got.PluginID != "p" {
		t.Fatalf("notification = %+v", got)
	}
}

func TestCheckPrivateIP(t *testing.T) {
	tests := []struct {
		url     string
		blocked bool
	}{
		{"http://127.0.0.1:8080/x", true},
		{"https://10.1.2.3/path", true},
		{"http://192.168.0.10", true},
		{"http://169.254.1.1/", true},
		{"http://localhost:9000/", true},
		{"http://93.184.216.34/", false},
		{"http://8.8.8.8:53", false},
	}
	for _, tt := range tests {
		err := checkPrivateIP(tt.url)
		if (err != nil) != tt.blocked {
			t.Fatalf("checkPrivateIP(%q) = %v, blocked want %v", tt.url, err, tt.blocked)
		}
	}
}

func TestHostHTTPFetchGuards(t *testing.T) {
	ctx := context.Background()
	if _, err := hostHTTPFetch(ctx, jsonv1.RawMessage(`{`)); err == nil || !strings.Contains(err.Error(), "invalid args") {
		t.Fatalf("invalid JSON error = %v", err)
	}
	if _, err := hostHTTPFetch(ctx, jsonv1.RawMessage(`{"method":"GET"}`)); err == nil || !strings.Contains(err.Error(), "url is required") {
		t.Fatalf("missing URL error = %v", err)
	}
	if _, err := hostHTTPFetch(ctx, jsonv1.RawMessage(`{"url":"http://127.0.0.1:1/"}`)); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("loopback error = %v", err)
	}
	if _, err := hostHTTPFetch(ctx, jsonv1.RawMessage(`{"url":"http://93.184.216.34/","method":"BAD METHOD"}`)); err == nil || !strings.Contains(err.Error(), "failed to create request") {
		t.Fatalf("bad method error = %v", err)
	}
	// A cancelled context fails before any byte leaves the machine.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	args := `{"url":"http://93.184.216.34/","method":"POST","headers":{"X-Test":"1"},"body":"payload"}`
	if _, err := hostHTTPFetch(cancelled, jsonv1.RawMessage(args)); err == nil || !strings.Contains(err.Error(), "request failed") {
		t.Fatalf("cancelled fetch error = %v", err)
	}
}

func TestHostStorageRoundTrip(t *testing.T) {
	newTestPluginManager(t)
	ctx := context.Background()
	raw, err := hostStorageGet(ctx, jsonv1.RawMessage(`{"key":"token","pluginId":"a"}`))
	if err != nil {
		t.Fatal(err)
	}
	if out := decodeHostResult(t, raw); out["value"] != nil {
		t.Fatalf("missing key value = %+v", out)
	}
	if _, err := hostStorageSet(ctx, jsonv1.RawMessage(`{"key":"token","value":"secret","pluginId":"a"}`)); err != nil {
		t.Fatal(err)
	}
	raw, err = hostStorageGet(ctx, jsonv1.RawMessage(`{"key":"token","pluginId":"a"}`))
	if err != nil {
		t.Fatal(err)
	}
	if out := decodeHostResult(t, raw); out["value"] != "secret" || out["key"] != "token" {
		t.Fatalf("stored value = %+v", out)
	}
	// Namespaces are per plugin.
	raw, _ = hostStorageGet(ctx, jsonv1.RawMessage(`{"key":"token","pluginId":"b"}`))
	if out := decodeHostResult(t, raw); out["value"] != nil {
		t.Fatalf("other plugin sees value: %+v", out)
	}
	if _, err := hostStorageDelete(ctx, jsonv1.RawMessage(`{"key":"token","pluginId":"a"}`)); err != nil {
		t.Fatal(err)
	}
	raw, _ = hostStorageGet(ctx, jsonv1.RawMessage(`{"key":"token","pluginId":"a"}`))
	if out := decodeHostResult(t, raw); out["value"] != nil {
		t.Fatalf("deleted value = %+v", out)
	}

	for name, fn := range map[string]HostFunction{"get": hostStorageGet, "set": hostStorageSet, "delete": hostStorageDelete} {
		if _, err := fn(ctx, jsonv1.RawMessage(`{"pluginId":"a"}`)); err == nil || !strings.Contains(err.Error(), "key is required") {
			t.Fatalf("%s without key error = %v", name, err)
		}
		if _, err := fn(ctx, jsonv1.RawMessage(`[`)); err == nil || !strings.Contains(err.Error(), "invalid args") {
			t.Fatalf("%s invalid args error = %v", name, err)
		}
	}
}

func TestPluginManagerLifecycleOperations(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	manifestJSON := `{
		"id":"lifecycle","name":"Lifecycle","runtime":"js","entryPoint":"main.js",
		"hooks":[{"event":"onSave","handler":"onSave"},{"event":"onExport","handler":"broken"}],
		"settings":[{"key":"mode","label":"Mode","type":"string","default":"fast","description":""}],
		"actions":[{"id":"run","name":"Run"}]
	}`
	installJSPlugin(t, manager, manifestJSON, `
		export function onSave(input) { adomnia.log.info("saved " + input.payload.name); return { modified: true, data: { name: input.payload.name + "!" } }; }
		export function broken() { throw new Error("explode"); }
		export function run() { return { mode: adomnia.settings.mode }; }
	`)

	if plugins := manager.GetPlugins(); len(plugins) != 1 || plugins[0].Manifest.ID != "lifecycle" || plugins[0].Enabled {
		t.Fatalf("GetPlugins() = %+v", plugins)
	}
	if hooks := manager.GetRegisteredHooks(); len(hooks) != 0 {
		t.Fatalf("hooks before enable = %+v", hooks)
	}
	if err := manager.EnablePlugin("lifecycle"); err != nil {
		t.Fatal(err)
	}
	if err := manager.EnablePlugin("lifecycle"); err != nil {
		t.Fatalf("second EnablePlugin() error = %v", err)
	}
	hooks := manager.GetRegisteredHooks()
	if !slices.Equal(hooks["onSave"], []string{"lifecycle"}) || !slices.Equal(hooks["onExport"], []string{"lifecycle"}) {
		t.Fatalf("registered hooks = %+v", hooks)
	}

	settings, err := manager.GetPluginSettings("lifecycle")
	if err != nil || settings["mode"] != "fast" {
		t.Fatalf("GetPluginSettings() = %+v, %v", settings, err)
	}
	settings["mode"] = "mutated"
	if again, _ := manager.GetPluginSettings("lifecycle"); again["mode"] != "fast" {
		t.Fatal("GetPluginSettings returned the live map")
	}
	if err := manager.SetPluginSetting("lifecycle", "unknown", "x"); err == nil {
		t.Fatal("SetPluginSetting accepted an undeclared key")
	}
	if err := manager.SetPluginSetting("lifecycle", "mode", "slow"); err != nil {
		t.Fatal(err)
	}
	if result := manager.ExecuteAction("lifecycle", "run", nil); !result.Success || result.Data.(map[string]any)["mode"] != "slow" {
		t.Fatalf("action after setting change = %+v", result)
	}

	results := manager.EmitEvent(PluginEvent{Type: "onSave", Payload: map[string]any{"name": "doc"}})
	if len(results) != 1 || results[0].Error != "" || !results[0].Modified || results[0].Data["name"] != "doc!" {
		t.Fatalf("EmitEvent(onSave) = %+v", results)
	}
	failed := manager.EmitEvent(PluginEvent{Type: "onExport"})
	if len(failed) != 1 || !strings.Contains(failed[0].Error, "explode") {
		t.Fatalf("EmitEvent(onExport) = %+v", failed)
	}
	if _, err := manager.ApplyEventJSON("onExport", `{}`); err == nil {
		t.Fatal("ApplyEventJSON ignored a failing hook")
	}
	if _, err := manager.ApplyEventJSON("onExport", `not json`); err == nil {
		t.Fatal("ApplyEventJSON accepted invalid JSON")
	}
	if results := manager.EmitEvent(PluginEvent{Type: "onTabOpen"}); results != nil {
		t.Fatalf("event without hooks = %+v", results)
	}

	// Async delivery through the event bus reaches the same hook.
	manager.ClearPluginLogs("lifecycle")
	if !manager.FireEvent(PluginEvent{Type: "onSave", Payload: map[string]any{"name": "async"}}) {
		t.Fatal("FireEvent dropped the event")
	}
	manager.FireEvent(PluginEvent{Type: "onExport"})
	waitFor(t, func() bool {
		for _, entry := range manager.GetPluginLogs("lifecycle") {
			if entry.Message == "saved async" {
				return true
			}
		}
		return false
	})

	if err := manager.DisablePlugin("lifecycle"); err != nil {
		t.Fatal(err)
	}
	if err := manager.DisablePlugin("lifecycle"); err != nil {
		t.Fatalf("second DisablePlugin() error = %v", err)
	}
	if hooks := manager.GetRegisteredHooks(); len(hooks) != 0 {
		t.Fatalf("hooks after disable = %+v", hooks)
	}

	inst, _ := manager.GetPlugin("lifecycle")
	installDir := inst.InstallDir
	if err := manager.UninstallPlugin("lifecycle"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(installDir); !os.IsNotExist(err) {
		t.Fatalf("install dir still present: %v", err)
	}
	if _, err := manager.GetPlugin("lifecycle"); err == nil {
		t.Fatal("uninstalled plugin still listed")
	}

	for name, op := range map[string]func() error{
		"uninstall":  func() error { return manager.UninstallPlugin("missing") },
		"enable":     func() error { return manager.EnablePlugin("missing") },
		"disable":    func() error { return manager.DisablePlugin("missing") },
		"setSetting": func() error { return manager.SetPluginSetting("missing", "k", "v") },
		"getSettings": func() error {
			_, err := manager.GetPluginSettings("missing")
			return err
		},
	} {
		if err := op(); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("%s on missing plugin error = %v", name, err)
		}
	}
}

func TestUninstallRefusesDirectoryOutsidePluginDir(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	outside := t.TempDir()
	manager.mu.Lock()
	manager.plugins["rogue"] = &PluginInstance{Manifest: PluginManifest{ID: "rogue"}, InstallDir: outside}
	manager.mu.Unlock()
	if err := manager.UninstallPlugin("rogue"); err == nil || !strings.Contains(err.Error(), "outside plugin dir") {
		t.Fatalf("UninstallPlugin() error = %v", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside directory removed: %v", err)
	}
}

func TestPluginStatePersistsAndKeepsOrphans(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	installJSPlugin(t, manager, `{"id":"stateful","name":"Stateful","runtime":"js","entryPoint":"main.js",
		"settings":[{"key":"level","label":"Level","type":"number","default":1,"description":""}]}`, `export function x() {}`)
	if err := manager.EnablePlugin("stateful"); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetPluginSetting("stateful", "level", "7"); err != nil {
		t.Fatal(err)
	}
	manager.mu.Lock()
	manager.plugins["orphan"] = &PluginInstance{Manifest: PluginManifest{ID: "orphan"}, Enabled: true, Settings: map[string]string{"a": "b"}}
	manager.mu.Unlock()
	if err := manager.SavePluginState(); err != nil {
		t.Fatal(err)
	}

	// Reset the in-memory state and reload it from bbolt.
	manager.mu.Lock()
	manager.plugins["stateful"].Enabled = false
	manager.plugins["stateful"].Settings = map[string]string{}
	delete(manager.plugins, "orphan")
	manager.mu.Unlock()
	if err := manager.LoadPluginState(); err != nil {
		t.Fatal(err)
	}
	stateful, _ := manager.GetPlugin("stateful")
	if !stateful.Enabled || stateful.Settings["level"] != "7" {
		t.Fatalf("restored plugin = %+v", stateful)
	}
	orphan, err := manager.GetPlugin("orphan")
	if err != nil || orphan.Error != "plugin directory not found" || !orphan.Enabled || orphan.Settings["a"] != "b" {
		t.Fatalf("orphan placeholder = %+v, %v", orphan, err)
	}
}

func TestRegisterHookEventsAddsOnlyNewEvents(t *testing.T) {
	saved := append([]string(nil), AvailableHookEvents...)
	t.Cleanup(func() { AvailableHookEvents = saved })
	RegisterHookEvents("onGoStudioTestEvent", "onSave", "onGoStudioTestEvent")
	manager := NewPluginManager()
	events := manager.GetAvailableEvents()
	if len(events) != len(saved)+1 || events[len(events)-1] != "onGoStudioTestEvent" {
		t.Fatalf("events = %v", events)
	}
	events[0] = "mutated"
	if AvailableHookEvents[0] == "mutated" {
		t.Fatal("GetAvailableEvents returned the live slice")
	}
}

func TestTrustedKeysListAndUntrust(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	if keys := manager.GetTrustedPluginKeys(); len(keys) != 0 {
		t.Fatalf("initial keys = %v", keys)
	}
	first, err := manager.GeneratePluginSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.GeneratePluginSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.TrustPluginKey("not-a-key"); err == nil {
		t.Fatal("TrustPluginKey accepted garbage")
	}
	for _, key := range []string{first.PublicKey, second.PublicKey, first.PublicKey} {
		if err := manager.TrustPluginKey(key); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{first.PublicKey, second.PublicKey}
	slices.Sort(want)
	if got := manager.GetTrustedPluginKeys(); !slices.Equal(got, want) {
		t.Fatalf("trusted keys = %v, want %v", got, want)
	}
	if err := manager.UntrustPluginKey(" " + first.PublicKey + " "); err != nil {
		t.Fatal(err)
	}
	if got := manager.GetTrustedPluginKeys(); !slices.Equal(got, []string{second.PublicKey}) {
		t.Fatalf("keys after untrust = %v", got)
	}
}

func TestResolveIDETemplateFS(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	source := writePluginDir(t, map[string]string{
		"manifest.json": `{"id":"tpl","name":"Templates","runtime":"js","entryPoint":"main.js",
			"contributes":{"templates":[{"id":"starter","name":"Starter","directory":"templates/starter"},{"id":"gone","name":"Gone","directory":"templates/missing"}]}}`,
		"main.js":                     "export function x() {}\n",
		"templates/starter/README.md": "hello template",
	})
	if _, err := manager.InstallPluginDirectory(source); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveIDETemplateFS(manager, "tpl", "starter"); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("disabled plugin error = %v", err)
	}
	if err := manager.EnablePlugin("tpl"); err != nil {
		t.Fatal(err)
	}
	fsys, err := ResolveIDETemplateFS(manager, "tpl", "starter")
	if err != nil {
		t.Fatal(err)
	}
	data, err := fs.ReadFile(fsys, "README.md")
	if err != nil || string(data) != "hello template" {
		t.Fatalf("template file = %q, %v", data, err)
	}
	if _, err := ResolveIDETemplateFS(manager, "tpl", "undeclared"); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Fatalf("undeclared template error = %v", err)
	}
	if _, err := ResolveIDETemplateFS(manager, "tpl", "gone"); err == nil {
		t.Fatal("missing template directory resolved")
	}
	if _, err := ResolveIDETemplateFS(manager, "nope", "starter"); err == nil {
		t.Fatal("unknown plugin resolved")
	}
}

func TestContributesValidationErrors(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*PluginManifest)
		wantErr string
	}{
		{"code action without action", func(m *PluginManifest) {
			m.Contributes.CodeActions = []ContributedCodeAction{{ID: "fix", Action: "nope"}}
		}, "not declared"},
		{"analyzer invalid id", func(m *PluginManifest) {
			m.Contributes.Analyzers = []ContributedAnalyzer{{ID: "Bad Id!", Action: "run"}}
		}, "invalid id"},
		{"duplicate command", func(m *PluginManifest) {
			m.Contributes.Commands = []ContributedCommand{{ID: "c", Action: "run"}, {ID: "c", Action: "run"}}
		}, "duplicate"},
		{"template escapes", func(m *PluginManifest) {
			m.Contributes.Templates = []ContributedTemplate{{ID: "t", Name: "T", Directory: "../x"}}
		}, "relative path"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			manifest := PluginManifest{ID: "x", Actions: []PluginAction{{ID: "run"}}}
			tt.mutate(&manifest)
			if err := validateContributes(&manifest); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("validateContributes() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
	manifest := PluginManifest{ID: "x", Actions: []PluginAction{{ID: "run"}}, Contributes: PluginContributes{
		CodeActions: []ContributedCodeAction{{ID: "fix", Action: "run"}},
		Analyzers:   []ContributedAnalyzer{{ID: "lint", Action: "run"}},
	}}
	if err := validateContributes(&manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Contributes.CodeActions[0].Title != "fix" || manifest.Contributes.Analyzers[0].Name != "lint" {
		t.Fatalf("defaults not applied: %+v", manifest.Contributes)
	}
}

func TestWasmLogLineHelpers(t *testing.T) {
	if got := splitLogLines("  first \n\n second\r\n"); !slices.Equal(got, []string{"first", "second"}) {
		t.Fatalf("splitLogLines = %q", got)
	}
	if got := lastLine("a\nb\n  "); got != "b" {
		t.Fatalf("lastLine = %q", got)
	}
	if got := lastLine(""); got != "" {
		t.Fatalf("lastLine(empty) = %q", got)
	}
}

func TestResumeDevLinksReportsMissingSource(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	missing := filepath.Join(t.TempDir(), "gone")
	manager.ClearPluginLogs("linked")
	manager.mu.Lock()
	manager.plugins["linked"] = &PluginInstance{Manifest: PluginManifest{ID: "linked"}, DevSource: missing}
	manager.mu.Unlock()
	manager.resumeDevLinks()
	logs := manager.GetPluginLogs("linked")
	if len(logs) != 1 || logs[0].Level != "error" || !strings.Contains(logs[0].Message, "gone") {
		t.Fatalf("logs = %+v", logs)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not met before deadline")
}
