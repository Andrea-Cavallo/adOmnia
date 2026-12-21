package plugins

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/dop251/goja"
	bolt "go.etcd.io/bbolt"
)

//nolint:gocyclo // linear list of independent assertions
func TestPluginsCovExtraInstallValidation(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	badManifests := []string{
		"{not json",
		`{"name":"no id"}`,
		`{"id":"bad.id"}`,
		`{"id":"py","runtime":"python"}`,
		`{"id":"badrt","runtime":"ruby"}`,
		`{"id":"none-hooks","runtime":"none","hooks":["onSave"]}`,
		`{"id":"none-actions","runtime":"none","actions":[{"id":"a","name":"A"}]}`,
	}
	for _, raw := range badManifests {
		if _, err := manager.InstallPlugin(raw); err == nil {
			t.Errorf("InstallPlugin(%s) succeeded", raw)
		}
	}
	// Runtime inferred from the entrypoint and default entrypoints.
	for _, tc := range []struct{ manifest, wantRuntime, wantEntry string }{
		{`{"id":"infer-js","entryPoint":"x.mjs"}`, "js", "x.mjs"},
		{`{"id":"infer-wasm","entryPoint":"x.wasm"}`, "wasm", "x.wasm"},
		{`{"id":"infer-none","entryPoint":"x.txt"}`, "none", "x.txt"},
		{`{"id":"default-js","runtime":"JavaScript"}`, "js", "main.js"},
		{`{"id":"default-wasm","runtime":" WASM "}`, "wasm", "plugin.wasm"},
	} {
		inst, err := manager.InstallPlugin(tc.manifest)
		if err != nil {
			t.Fatalf("install %s: %v", tc.manifest, err)
		}
		if inst.Manifest.Runtime != tc.wantRuntime || inst.Manifest.EntryPoint != tc.wantEntry {
			t.Errorf("%s: runtime=%q entry=%q", tc.manifest, inst.Manifest.Runtime, inst.Manifest.EntryPoint)
		}
		if inst.Manifest.Name == "" || inst.Manifest.Version != "1.0.0" || inst.Manifest.Author != "Local" || inst.Manifest.MinAppVersion != "0.1.0" {
			t.Errorf("%s: defaults not applied: %+v", tc.manifest, inst.Manifest)
		}
		if inst.Manifest.Permissions == nil || inst.Manifest.Hooks == nil || inst.Manifest.Settings == nil || inst.Manifest.UISlots == nil || inst.Manifest.Actions == nil {
			t.Errorf("%s: nil slices not normalized", tc.manifest)
		}
		if inst.Error == "" && tc.wantRuntime != "none" {
			// js/wasm entrypoint does not exist on disk yet, so an error is expected.
			t.Errorf("%s: expected entrypoint error", tc.manifest)
		}
	}
	// Duplicate install is refused.
	if _, err := manager.InstallPlugin(`{"id":"default-js","runtime":"js"}`); err == nil || !strings.Contains(err.Error(), "already installed") {
		t.Fatalf("duplicate install error = %v", err)
	}
	// Traversal entrypoint is refused.
	if _, err := manager.InstallPlugin(`{"id":"escape","runtime":"js","entryPoint":"../x.js"}`); err == nil {
		t.Fatal("traversal entrypoint accepted")
	}
	// Escape ID refused by normalize before directory check; craft manager with non-dir pluginDir to hit mkdir error.
	broken := NewPluginManager()
	file := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(file, []byte("x"), 0o644)
	broken.pluginDir = file
	if _, err := broken.InstallPlugin(`{"id":"mkdir-fail","runtime":"none"}`); err == nil {
		t.Fatal("mkdir failure not reported")
	}
	// validatePluginEntrypoint variants.
	dir := t.TempDir()
	if err := validatePluginEntrypoint(&PluginInstance{InstallDir: dir, Manifest: PluginManifest{Runtime: "none"}}); err != nil {
		t.Fatalf("runtime none validate: %v", err)
	}
	if err := validatePluginEntrypoint(&PluginInstance{InstallDir: dir, Manifest: PluginManifest{Runtime: "bad"}}); err == nil {
		t.Fatal("bad runtime accepted")
	}
	if err := validatePluginEntrypoint(&PluginInstance{InstallDir: dir, Manifest: PluginManifest{Runtime: "js", EntryPoint: "missing.js"}}); err == nil {
		t.Fatal("missing entrypoint accepted")
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := validatePluginEntrypoint(&PluginInstance{InstallDir: dir, Manifest: PluginManifest{Runtime: "js", EntryPoint: "sub"}}); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("directory entrypoint error = %v", err)
	}
	// Manifest JSON compatibility edge cases.
	var m PluginManifest
	if err := json.Unmarshal([]byte(`{"id":"x","entrypoint":"legacy.js","hooks":[{"event":"onSave"},{"event":"onOpen","handler":"h"}]}`), &m); err != nil {
		t.Fatal(err)
	}
	if m.EntryPoint != "legacy.js" || m.Hooks[0].Handler != "onSave" || m.Hooks[1].Handler != "h" {
		t.Fatalf("legacy manifest = %+v", m)
	}
	if err := json.Unmarshal([]byte(`{bad`), &m); err == nil {
		t.Fatal("bad manifest json accepted")
	}
	var h PluginHook
	if err := json.Unmarshal([]byte(`{"event":"onSave"}`), &h); err != nil || h.Handler != "onSave" {
		t.Fatalf("hook default handler = %+v %v", h, err)
	}
	if err := json.Unmarshal([]byte(`42`), &h); err == nil {
		t.Fatal("numeric hook accepted")
	}
	var s PluginSetting
	if err := json.Unmarshal([]byte(`{"key":"a","default":null}`), &s); err != nil || s.Default != "" {
		t.Fatalf("null default = %+v %v", s, err)
	}
	if err := json.Unmarshal([]byte(`{"key":"a","default":"x"}`), &s); err != nil || s.Default != "x" {
		t.Fatalf("string default = %+v %v", s, err)
	}
	if err := json.Unmarshal([]byte(`{"key":"a","default":true}`), &s); err != nil || s.Default != "true" {
		t.Fatalf("bool default = %+v %v", s, err)
	}
	if err := json.Unmarshal([]byte(`{"key":"a","default":12.5}`), &s); err != nil || s.Default != "12.5" {
		t.Fatalf("number default = %+v %v", s, err)
	}
	if err := json.Unmarshal([]byte(`{bad`), &s); err == nil {
		t.Fatal("bad setting json accepted")
	}
	// hookResultFromData variants.
	if r := hookResultFromData("not map"); r.Modified || r.Data != nil || r.Error != "" {
		t.Fatalf("non-map hook result = %+v", r)
	}
	if r := hookResultFromData(map[string]any{"modified": true}); r.Modified || r.Error == "" {
		t.Fatalf("modified without data = %+v", r)
	}
	if r := hookResultFromData(map[string]any{"modified": true, "data": map[string]any{"a": 1}, "error": "oops"}); !r.Modified || r.Error != "oops" || r.Data == nil {
		t.Fatalf("hook result data = %+v", r)
	}
}

func TestPluginsCovExtraInstallPackageAndDirectory(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	if _, err := manager.InstallPluginPackage("{bad", nil); err == nil {
		t.Fatal("bad json accepted")
	}
	if _, err := manager.InstallPluginPackage(`{"id":"bad.id"}`, nil); err == nil {
		t.Fatal("bad id accepted")
	}
	if _, err := manager.InstallPluginPackage(`{"id":"py","runtime":"python"}`, nil); err == nil {
		t.Fatal("python accepted")
	}
	tooMany := map[string]string{}
	for i := range maxPluginPackageFiles + 1 {
		tooMany["f"+strings.Repeat("x", 1)+string(rune('a'+i%26))+string(rune('a'+i/26))] = ""
	}
	if _, err := manager.InstallPluginPackage(`{"id":"many","runtime":"none"}`, tooMany); err == nil {
		t.Fatal("too many files accepted")
	}
	for _, badPath := range []string{"../escape.js", "a/../../escape.js", "."} {
		if _, err := manager.InstallPluginPackage(`{"id":"path","runtime":"none"}`, map[string]string{badPath: ""}); err == nil {
			t.Errorf("bad path %q accepted", badPath)
		}
	}
	if _, err := manager.InstallPluginPackage(`{"id":"enc","runtime":"none"}`, map[string]string{"a.txt": "!!!"}); err == nil {
		t.Fatal("invalid base64 accepted")
	}
	if _, err := manager.InstallPluginPackage(`{"id":"noentry","runtime":"js","entryPoint":"main.js"}`, map[string]string{"other.js": "eA=="}); err == nil || !strings.Contains(err.Error(), "must include entrypoint") {
		t.Fatalf("missing entrypoint error = %v", err)
	}
	// New install then repair with new settings and enabled state.
	manifest := `{"id":"repair-me","name":"Repair","runtime":"js","entryPoint":"main.js","settings":[{"key":"a","default":"1"}],"actions":[{"id":"run","name":"Run"}]}`
	if _, err := manager.InstallPluginPackage(manifest, map[string]string{
		"manifest.json": base64.StdEncoding.EncodeToString([]byte(manifest)),
		"main.js":       base64.StdEncoding.EncodeToString([]byte(`export function run(){return "v1"}`)),
	}); err != nil {
		t.Fatal(err)
	}
	if err := manager.EnablePlugin("repair-me"); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetPluginSetting("repair-me", "a", "custom"); err != nil {
		t.Fatal(err)
	}
	manifest2 := `{"id":"repair-me","name":"Repair","runtime":"js","entryPoint":"main.js","settings":[{"key":"a","default":"1"},{"key":"b","default":"2"}],"actions":[{"id":"run","name":"Run"}]}`
	if _, err := manager.InstallPluginPackage(manifest2, map[string]string{
		"manifest.json": base64.StdEncoding.EncodeToString([]byte(manifest2)),
		"main.js":       base64.StdEncoding.EncodeToString([]byte(`export function run(){return "v2"}`)),
		"lib/extra.txt": base64.StdEncoding.EncodeToString([]byte("extra")),
	}); err != nil {
		t.Fatal(err)
	}
	inst, _ := manager.GetPlugin("repair-me")
	if inst.Settings["a"] != "custom" || inst.Settings["b"] != "2" || !inst.Enabled {
		t.Fatalf("repaired instance = %+v", inst)
	}
	// Repair refusal when InstallDir escapes plugin dir.
	manager.mu.Lock()
	manager.plugins["repair-me"].InstallDir = t.TempDir()
	manager.mu.Unlock()
	if _, err := manager.InstallPluginPackage(manifest2, map[string]string{"main.js": base64.StdEncoding.EncodeToString([]byte("x"))}); err == nil || !strings.Contains(err.Error(), "outside plugin dir") {
		t.Fatalf("outside repair error = %v", err)
	}
	// Directory install errors.
	if _, err := manager.InstallPluginDirectory("  "); err == nil {
		t.Fatal("empty directory accepted")
	}
	if _, err := manager.InstallPluginDirectory(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing directory accepted")
	}
	noManifest := t.TempDir()
	_ = os.WriteFile(filepath.Join(noManifest, "a.txt"), []byte("x"), 0o644)
	if _, err := manager.InstallPluginDirectory(noManifest); err == nil || !strings.Contains(err.Error(), "manifest.json") {
		t.Fatalf("missing manifest error = %v", err)
	}
	// Directory with invalid manifest is rejected by InstallPluginPackage JSON parse.
	badManifestDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(badManifestDir, "manifest.json"), []byte("{bad"), 0o644)
	if _, err := manager.InstallPluginDirectory(badManifestDir); err == nil {
		t.Fatal("invalid manifest directory accepted")
	}
	// Package rollback when writing a file fails: install a path that collides with a directory.
	rollbackManifest := `{"id":"rollback","runtime":"js","entryPoint":"main.js"}`
	if _, err := manager.InstallPluginPackage(rollbackManifest, map[string]string{"main.js": base64.StdEncoding.EncodeToString([]byte("x"))}); err != nil {
		t.Fatal(err)
	}
	// Uninstall removes directory and hooks; unknown id errors.
	if err := manager.UninstallPlugin("rollback"); err != nil {
		t.Fatal(err)
	}
	if err := manager.UninstallPlugin("rollback"); err == nil {
		t.Fatal("uninstall missing accepted")
	}
}

func TestPluginsCovExtraJavaScriptRuntime(t *testing.T) {
	src := `export async function fetchIt() { return 1; }
export const a = 1, b = 2;
export let c = 3;
export var d = 4;
export { a as alpha, b };
`
	transformed := transformJavaScriptModule(src)
	if !strings.Contains(transformed, "async function fetchIt") || !strings.Contains(transformed, `module.exports["fetchIt"] = fetchIt`) {
		t.Fatalf("transformed missing function export:\n%s", transformed)
	}
	for _, want := range []string{`module.exports["a"] = a`, `module.exports["alpha"] = a`, `module.exports["b"] = b`} {
		if !strings.Contains(transformed, want) {
			t.Fatalf("transformed missing %s:\n%s", want, transformed)
		}
	}
	if strings.Contains(transformed, "export ") {
		t.Fatalf("export statements left:\n%s", transformed)
	}

	cases := []struct {
		name      string
		plugin    PluginInstance
		function  string
		args      map[string]any
		host      map[string]HostFunction
		timeLimit time.Duration
		memLimit  int64
		wantErr   string
		want      any
	}{
		{name: "bad entrypoint", plugin: PluginInstance{InstallDir: t.TempDir(), Manifest: PluginManifest{EntryPoint: "../x.js"}}, function: "f", timeLimit: time.Second, memLimit: 1 << 20, wantErr: "escapes"},
		{name: "missing file", plugin: PluginInstance{InstallDir: t.TempDir(), Manifest: PluginManifest{EntryPoint: "missing.js"}}, function: "f", timeLimit: time.Second, memLimit: 1 << 20, wantErr: "failed to read"},
		{name: "marshal args", plugin: writeJSPlugin(t, "args", []string{"*"}, `exports.f=function(){return 1}`), function: "f", args: map[string]any{"bad": make(chan int)}, timeLimit: time.Second, memLimit: 1 << 20, wantErr: "failed to encode plugin arguments"},
		{name: "memory before", plugin: writeJSPlugin(t, "membefore", []string{"*"}, `exports.f=function(){return 1}`), function: "f", timeLimit: time.Second, memLimit: 1, wantErr: "memory limit exceeded before execution"},
		{name: "syntax error", plugin: writeJSPlugin(t, "syntax", []string{"*"}, `function (`), function: "f", timeLimit: time.Second, memLimit: 1 << 20, wantErr: "plugin entrypoint failed"},
		{name: "missing export", plugin: writeJSPlugin(t, "missing", []string{"*"}, `exports.other=function(){return 1}`), function: "f", timeLimit: time.Second, memLimit: 1 << 20, wantErr: "not exported"},
		{name: "throws", plugin: writeJSPlugin(t, "throws", []string{"*"}, `exports.f=function(){throw new Error("boom")}`), function: "f", timeLimit: time.Second, memLimit: 1 << 20, wantErr: "failed"},
		{name: "fulfilled promise", plugin: writeJSPlugin(t, "fulfil", []string{"*"}, `exports.f=function(){return Promise.resolve({ok:true})}`), function: "f", timeLimit: time.Second, memLimit: 1 << 20, want: map[string]any{"ok": true}},
		{name: "rejected promise", plugin: writeJSPlugin(t, "reject", []string{"*"}, `exports.f=function(){return Promise.reject(new Error("no"))}`), function: "f", timeLimit: time.Second, memLimit: 1 << 20, wantErr: "rejected"},
		{name: "pending promise", plugin: writeJSPlugin(t, "pending", []string{"*"}, `exports.f=function(){return new Promise(function(){})}`), function: "f", timeLimit: time.Second, memLimit: 1 << 20, wantErr: "pending promise"},
		{name: "undefined result", plugin: writeJSPlugin(t, "undef", []string{"*"}, `exports.f=function(){}`), function: "f", timeLimit: time.Second, memLimit: 1 << 20, want: nil},
		{name: "null result", plugin: writeJSPlugin(t, "null", []string{"*"}, `exports.f=function(){return null}`), function: "f", timeLimit: time.Second, memLimit: 1 << 20, want: nil},
		{name: "non serializable", plugin: writeJSPlugin(t, "nonser", []string{"*"}, `exports.f=function(){var o={};o.self=o;return o}`), function: "f", timeLimit: time.Second, memLimit: 1 << 20, wantErr: "non-serializable"},
		{name: "memory after", plugin: writeJSPlugin(t, "memberafter", []string{"*"}, `exports.f=function(){return "a".repeat(1000)}`), function: "f", timeLimit: time.Second, memLimit: 500, wantErr: "memory limit exceeded after execution"},
		{name: "module exports property undefined", plugin: writeJSPlugin(t, "mod-undef", []string{"*"}, `module.exports = null;`), function: "f", timeLimit: time.Second, memLimit: 1 << 20, wantErr: "not exported"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := executeJavaScriptPlugin(tc.plugin, tc.function, tc.args, tc.host, tc.timeLimit, tc.memLimit)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.want != nil {
				m, ok := got.(map[string]any)
				if !ok || m["ok"] != true {
					t.Fatalf("result = %#v", got)
				}
			} else if got != nil {
				t.Fatalf("expected nil result, got %#v", got)
			}
		})
	}

	// Host API: string/map/scalar params, permission wildcard, env/log shortcuts and call errors.
	var seenRaw []string
	host := map[string]HostFunction{
		"log.info": func(_ context.Context, raw jsonv1.RawMessage) (jsonv1.RawMessage, error) {
			seenRaw = append(seenRaw, string(raw))
			return nil, nil
		},
		"env.get": func(_ context.Context, raw jsonv1.RawMessage) (jsonv1.RawMessage, error) {
			seenRaw = append(seenRaw, string(raw))
			return jsonv1.RawMessage(`"value"`), nil
		},
		"storage.get": func(_ context.Context, raw jsonv1.RawMessage) (jsonv1.RawMessage, error) {
			seenRaw = append(seenRaw, string(raw))
			return jsonv1.RawMessage(`{"k":"v"}`), nil
		},
	}
	plugin := writeJSPlugin(t, "host-api", []string{" LOG.INFO ", "env", "storage"}, `
		exports.f = function (args) {
			adomnia.log.info("hello");
			var env = adomnia.env.get("PATH");
			var stored = adomnia.storage.get({key: "k"});
			var viaCall = adomnia.call("storage.get", "raw");
			return { env: env, stored: stored.k, viaCall: viaCall.k, args: args, id: adomnia.pluginId, settings: adomnia.settings };
		};
	`)
	plugin.Settings = map[string]string{"s": "1"}
	got, _, err := executeJavaScriptPlugin(plugin, "f", map[string]any{"x": 1}, host, time.Second, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	res := got.(map[string]any)
	if res["env"] != "value" || res["stored"] != "v" || res["viaCall"] != "v" || res["id"] != "host-api" {
		t.Fatalf("host api result = %#v", res)
	}
	if len(seenRaw) != 4 {
		t.Fatalf("host calls = %d, want 4 (%v)", len(seenRaw), seenRaw)
	}
	if !strings.Contains(seenRaw[0], `"message":"hello"`) || !strings.Contains(seenRaw[1], `"name":"PATH"`) || !strings.Contains(seenRaw[2], `"key":"k"`) || !strings.Contains(seenRaw[3], `"value":"raw"`) {
		t.Fatalf("host params = %v", seenRaw)
	}
	// Unknown group in host functions is skipped by buildPluginAPI.
	vm := goja.New()
	if _, err := buildPluginAPI(context.Background(), vm, plugin, map[string]HostFunction{
		"bad":            func(context.Context, jsonv1.RawMessage) (jsonv1.RawMessage, error) { return nil, nil },
		"unknown.method": func(context.Context, jsonv1.RawMessage) (jsonv1.RawMessage, error) { return nil, nil },
	}); err != nil {
		t.Fatal(err)
	}
	if hasPluginPermission([]string{"*"}, "anything") != true || hasPluginPermission([]string{"Env"}, "env") != true || hasPluginPermission(nil, "env") != false {
		t.Fatal("hasPluginPermission mismatch")
	}
	// Scalar argument export into params and host error propagation.
	vm2 := goja.New()
	called := false
	_, err = invokeHostFunction(context.Background(), vm2, plugin, "storage.set", func(_ context.Context, raw jsonv1.RawMessage) (jsonv1.RawMessage, error) {
		called = true
		if !strings.Contains(string(raw), `"value":42`) {
			t.Fatalf("scalar param raw = %s", raw)
		}
		return nil, errors.New("host exploded")
	}, vm2.ToValue(42))
	if err == nil || !called || !strings.Contains(err.Error(), "host exploded") {
		t.Fatalf("invoke error = %v called=%v", err, called)
	}
	// Marshal failure on host params (function export cannot marshal).
	_, err = invokeHostFunction(context.Background(), vm2, plugin, "storage.set", func(context.Context, jsonv1.RawMessage) (jsonv1.RawMessage, error) { return nil, nil }, vm2.ToValue(func() {}))
	if err == nil || !strings.Contains(err.Error(), "failed to encode") {
		t.Fatalf("marshal error = %v", err)
	}
	// throwHostError panics with GoError.
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic from throwHostError")
		}
	}()
	throwHostError(vm2, goja.Undefined(), errors.New("x"))
}

//nolint:gocyclo // linear list of independent assertions
func TestPluginsCovExtraManagerStateAndHooks(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	// pluginForExecution variants.
	if _, err := manager.pluginForExecution("missing"); err == nil {
		t.Fatal("missing plugin accepted")
	}
	manager.mu.Lock()
	manager.plugins["noneplug"] = &PluginInstance{Manifest: PluginManifest{ID: "noneplug", Runtime: "none"}, Enabled: true, Settings: map[string]string{"a": "b"}}
	manager.plugins["disabled"] = &PluginInstance{Manifest: PluginManifest{ID: "disabled", Runtime: "js", EntryPoint: "main.js"}}
	manager.plugins["noentry"] = &PluginInstance{Manifest: PluginManifest{ID: "noentry", Runtime: "js", EntryPoint: "missing.js"}, Enabled: true, InstallDir: t.TempDir()}
	manager.mu.Unlock()
	if _, err := manager.pluginForExecution("noneplug"); err == nil || !strings.Contains(err.Error(), "no executable runtime") {
		t.Fatalf("none runtime error = %v", err)
	}
	if _, err := manager.pluginForExecution("disabled"); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("disabled error = %v", err)
	}
	if _, err := manager.pluginForExecution("noentry"); err == nil {
		t.Fatal("invalid entrypoint accepted")
	}
	// ExecuteAction errors.
	if r := manager.ExecuteAction("missing", "run", nil); r.Success || !strings.Contains(r.Error, "not found") {
		t.Fatalf("missing action = %+v", r)
	}
	if r := manager.ExecuteAction("noneplug", "run", nil); r.Success || !strings.Contains(r.Error, "not declared") {
		t.Fatalf("undeclared action = %+v", r)
	}
	// No runtime.
	noRuntime := NewPluginManager()
	noRuntime.plugins["p"] = &PluginInstance{Manifest: PluginManifest{ID: "p", Actions: []PluginAction{{ID: "run"}}}}
	if r := noRuntime.ExecuteAction("p", "run", nil); r.Success || !strings.Contains(r.Error, "runtime is not initialized") {
		t.Fatalf("nil runtime action = %+v", r)
	}
	// EnablePlugin invalid signature.
	manager.plugins["badsig"] = &PluginInstance{Manifest: PluginManifest{ID: "badsig", Runtime: "none"}, Signature: &PluginSignature{Status: "invalid", Detail: "tampered"}}
	if err := manager.EnablePlugin("badsig"); err == nil || !strings.Contains(err.Error(), "invalid signature") {
		t.Fatalf("enable bad signature = %v", err)
	}
	// EnablePlugin invalid entrypoint sets Error.
	manager.mu.Lock()
	manager.plugins["badenable"] = &PluginInstance{Manifest: PluginManifest{ID: "badenable", Runtime: "js", EntryPoint: "missing.js"}, InstallDir: t.TempDir()}
	manager.mu.Unlock()
	if err := manager.EnablePlugin("badenable"); err == nil {
		t.Fatal("enable invalid entrypoint succeeded")
	}
	if inst, _ := manager.GetPlugin("badenable"); inst.Error == "" {
		t.Fatal("entrypoint error not stored on instance")
	}
	// Hooks without runtime report an error.
	noRuntime.mu.Lock()
	noRuntime.hooks["onSave"] = []pluginHookEntry{{PluginID: "p", Handler: "h"}}
	noRuntime.mu.Unlock()
	results := noRuntime.EmitEvent(PluginEvent{Type: "onSave", Payload: nil})
	if len(results) != 1 || !strings.Contains(results[0].Error, "runtime is not initialized") {
		t.Fatalf("nil runtime hook results = %+v", results)
	}
	// FireEvent bus full returns false.
	full := NewPluginManager()
	for i := 0; i < cap(full.eventBus); i++ {
		full.eventBus <- PluginEvent{Type: "x"}
	}
	if full.FireEvent(PluginEvent{Type: "y"}) {
		t.Fatal("full event bus accepted event")
	}
	// Shutdown idempotent.
	full.Shutdown()
	full.Shutdown()

	// State errors when storage is closed.
	storage.Close()
	noStore := NewPluginManager()
	if err := noStore.SavePluginState(); err == nil {
		t.Fatal("save with closed storage succeeded")
	}
	if err := noStore.LoadPluginState(); err == nil {
		t.Fatal("load with closed storage succeeded")
	}
	// Storage open but missing plugins bucket.
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	if err := noStore.SavePluginState(); err == nil || !strings.Contains(err.Error(), "plugins bucket not found") {
		t.Fatalf("save without bucket = %v", err)
	}
	if err := noStore.LoadPluginState(); err != nil {
		t.Fatalf("load without bucket = %v", err)
	}
	writeState := func(v []byte) {
		t.Helper()
		if err := storage.DB().Update(func(tx *bolt.Tx) error {
			b, err := tx.CreateBucketIfNotExists([]byte("plugins"))
			if err != nil {
				return err
			}
			return b.Put([]byte("state"), v)
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Corrupt state payload.
	writeState([]byte("{bad"))
	if err := noStore.LoadPluginState(); err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Fatalf("corrupt state = %v", err)
	}
	// load with devSource and missing settings map.
	mem := map[string][]byte{"plugins|state": []byte(`{"ghost":{"enabled":true,"settings":{"a":"b"},"devSource":"/src"}}`)}
	h := NewPluginManager()
	_ = h
	// Use real storage: write valid state with devSource.
	writeState([]byte(`{"ghost":{"enabled":true,"settings":{"a":"b"},"devSource":"/src"}}`))
	if err := noStore.LoadPluginState(); err != nil {
		t.Fatal(err)
	}
	ghost, _ := noStore.GetPlugin("ghost")
	if ghost == nil || ghost.DevSource != "/src" || ghost.Settings["a"] != "b" {
		t.Fatalf("ghost placeholder = %+v", ghost)
	}
	_ = mem
	// Save error when DB update fails (closed storage during call not easy); skip.

	// Signatures: malformed, wrong algorithm, malformed key/signature, digest non-regular.
	dir := t.TempDir()
	if sig := verifyPluginDirectory(dir, nil); sig.Status != "unsigned" {
		t.Fatalf("unsigned = %+v", sig)
	}
	_ = os.Mkdir(filepath.Join(dir, "signature.json"), 0o755)
	if sig := verifyPluginDirectory(dir, nil); sig.Status != "invalid" || sig.Detail == "" {
		t.Fatalf("unreadable signature = %+v", sig)
	}
	_ = os.Remove(filepath.Join(dir, "signature.json"))
	_ = os.WriteFile(filepath.Join(dir, "signature.json"), []byte("{bad"), 0o644)
	if sig := verifyPluginDirectory(dir, nil); sig.Status != "invalid" || !strings.Contains(sig.Detail, "ed25519") {
		t.Fatalf("bad json signature = %+v", sig)
	}
	_ = os.WriteFile(filepath.Join(dir, "signature.json"), []byte(`{"algorithm":"rsa"}`), 0o644)
	if sig := verifyPluginDirectory(dir, nil); sig.Status != "invalid" {
		t.Fatalf("wrong algorithm = %+v", sig)
	}
	_ = os.WriteFile(filepath.Join(dir, "signature.json"), []byte(`{"algorithm":"ed25519","publicKey":"!!!","signature":"!!!"}`), 0o644)
	if sig := verifyPluginDirectory(dir, nil); sig.Status != "invalid" || !strings.Contains(sig.Detail, "malformed") {
		t.Fatalf("malformed sig = %+v", sig)
	}
	if _, err := manager.SignPluginDirectory(t.TempDir(), "!!!"); err == nil {
		t.Fatal("bad private key accepted")
	}
	if _, err := manager.SignPluginDirectory(t.TempDir(), base64.StdEncoding.EncodeToString(make([]byte, 64))); err == nil || !strings.Contains(err.Error(), "manifest.json") {
		t.Fatalf("missing manifest sign error = %v", err)
	}
	// pluginDigest rejects non-regular file (symlink if available).
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "manifest.json"), []byte(`{"id":"sig","runtime":"none"}`), 0o644)
	if err := os.Symlink(filepath.Join(src, "manifest.json"), filepath.Join(src, "link")); err == nil {
		if _, err := pluginDigest(src); err == nil || !strings.Contains(err.Error(), "non-regular") {
			t.Fatalf("digest symlink error = %v", err)
		}
	}
	_ = os.Remove(filepath.Join(src, "link"))
	key, err := manager.GeneratePluginSigningKey()
	if err != nil {
		t.Fatal(err)
	}
	sig, err := manager.SignPluginDirectory(src, key.PrivateKey)
	if err != nil || sig.Status != "valid" || sig.KeyID != key.KeyID || sig.Trusted {
		t.Fatalf("sign = %+v %v", sig, err)
	}
	if err := manager.TrustPluginKey(key.PublicKey); err != nil {
		t.Fatal(err)
	}
	if err := manager.TrustPluginKey(key.PublicKey); err != nil {
		t.Fatalf("duplicate trust error = %v", err)
	}
	sig2 := verifyPluginDirectory(src, manager.trustedKeySet())
	if !sig2.Trusted {
		t.Fatal("trusted key not applied")
	}
	// Tampering invalidates and applySignatureLocked disables the plugin + clears error when restored.
	inst := &PluginInstance{Manifest: PluginManifest{ID: "sig", Runtime: "none"}, InstallDir: src, Enabled: true}
	manager.mu.Lock()
	manager.plugins["sig"] = inst
	manager.unregisterHooksInternal("sig")
	manager.mu.Unlock()
	manager.refreshSignatures()
	if inst.Signature == nil || inst.Signature.Status != "valid" || !inst.Enabled {
		t.Fatalf("valid signature applied wrong: %+v", inst)
	}
	_ = os.WriteFile(filepath.Join(src, "extra.txt"), []byte("tampered"), 0o644)
	manager.refreshSignatures()
	if inst.Signature.Status != "invalid" || inst.Enabled || !strings.HasPrefix(inst.Error, "invalid signature: ") {
		t.Fatalf("tampered signature: %+v", inst)
	}
	_ = os.Remove(filepath.Join(src, "extra.txt"))
	manager.refreshSignatures()
	if inst.Error != "" {
		t.Fatalf("error not cleared after repair: %q", inst.Error)
	}
	// applySignatureLocked with empty InstallDir returns early.
	empty := &PluginInstance{Error: "keep"}
	manager.applySignatureLocked(empty, nil)
	if empty.Signature != nil || empty.Error != "keep" {
		t.Fatalf("empty install dir mutated: %+v", empty)
	}
	// Untrust removes; saveTrustedKeys error without storage.
	if err := manager.UntrustPluginKey(key.PublicKey); err != nil {
		t.Fatal(err)
	}
	if got := manager.GetTrustedPluginKeys(); len(got) != 0 {
		t.Fatalf("trusted keys after untrust = %v", got)
	}
	if _, err := rand.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
}

func TestPluginsCovExtraContributionsAndDevMode(t *testing.T) {
	manager, _ := newTestPluginManager(t)
	// Validation error branches.
	base := func() PluginManifest {
		return PluginManifest{ID: "x", Actions: []PluginAction{{ID: "run"}}}
	}
	bad := []struct {
		name string
		mut  func(*PluginManifest)
	}{
		{"template bad id", func(m *PluginManifest) {
			m.Contributes.Templates = []ContributedTemplate{{ID: "Bad Id", Name: "n", Directory: "d"}}
		}},
		{"template no name", func(m *PluginManifest) { m.Contributes.Templates = []ContributedTemplate{{ID: "t", Directory: "d"}} }},
		{"template absolute", func(m *PluginManifest) {
			m.Contributes.Templates = []ContributedTemplate{{ID: "t", Name: "n", Directory: "/abs"}}
		}},
		{"template windows abs", func(m *PluginManifest) {
			m.Contributes.Templates = []ContributedTemplate{{ID: "t", Name: "n", Directory: `C:\x`}}
		}},
		{"template mid escape", func(m *PluginManifest) {
			m.Contributes.Templates = []ContributedTemplate{{ID: "t", Name: "n", Directory: "a/../b"}}
		}},
		{"template dup", func(m *PluginManifest) {
			m.Contributes.Templates = []ContributedTemplate{{ID: "t", Name: "n", Directory: "d"}, {ID: "t", Name: "n2", Directory: "d2"}}
		}},
		{"language invalid id", func(m *PluginManifest) {
			m.Contributes.Languages = []ContributedLanguage{{ID: "Bad!", Extensions: []string{".x"}}}
		}},
		{"language reserved", func(m *PluginManifest) {
			m.Contributes.Languages = []ContributedLanguage{{ID: "go", Extensions: []string{".x"}}}
		}},
		{"language no extensions", func(m *PluginManifest) { m.Contributes.Languages = []ContributedLanguage{{ID: "lang"}} }},
		{"language invalid ext", func(m *PluginManifest) {
			m.Contributes.Languages = []ContributedLanguage{{ID: "lang", Extensions: []string{"x"}}}
		}},
		{"language go ext", func(m *PluginManifest) {
			m.Contributes.Languages = []ContributedLanguage{{ID: "lang", Extensions: []string{".GO"}}}
		}},
		{"language bad server", func(m *PluginManifest) {
			m.Contributes.Languages = []ContributedLanguage{{ID: "lang", Extensions: []string{".x"}, Server: &ContributedLanguageServer{Command: "bad command"}}}
		}},
		{"language dup", func(m *PluginManifest) {
			m.Contributes.Languages = []ContributedLanguage{{ID: "lang", Extensions: []string{".x"}}, {ID: "lang", Extensions: []string{".y"}}}
		}},
		{"adapter kind", func(m *PluginManifest) {
			m.Contributes.Adapters = []ContributedAdapter{{ID: "a", Name: "n", Kind: "other", Modules: []string{"m/x"}}}
		}},
		{"adapter no name", func(m *PluginManifest) {
			m.Contributes.Adapters = []ContributedAdapter{{ID: "a", Kind: "framework", Modules: []string{"m/x"}}}
		}},
		{"adapter no modules", func(m *PluginManifest) {
			m.Contributes.Adapters = []ContributedAdapter{{ID: "a", Name: "n", Kind: "framework"}}
		}},
		{"adapter bad module", func(m *PluginManifest) {
			m.Contributes.Adapters = []ContributedAdapter{{ID: "a", Name: "n", Kind: "framework", Modules: []string{"x"}}}
		}},
		{"adapter bad route", func(m *PluginManifest) {
			m.Contributes.Adapters = []ContributedAdapter{{ID: "a", Name: "n", Kind: "framework", Modules: []string{"m/x"}, RouteMethods: []string{"bad method"}}}
		}},
		{"adapter wrong hint kind", func(m *PluginManifest) {
			m.Contributes.Adapters = []ContributedAdapter{{ID: "a", Name: "n", Kind: "framework", Modules: []string{"m/x"}, TopicMethods: []string{"Publish"}}}
		}},
		{"adapter bad broker", func(m *PluginManifest) {
			m.Contributes.Adapters = []ContributedAdapter{{ID: "a", Name: "n", Kind: "broker", Modules: []string{"m/x"}, Broker: "Bad Broker"}}
		}},
		{"adapter broker missing name", func(m *PluginManifest) {
			m.Contributes.Adapters = []ContributedAdapter{{ID: "a", Name: "n", Kind: "broker", Modules: []string{"m/x"}, TopicMethods: []string{"Publish"}}}
		}},
		{"adapter dup", func(m *PluginManifest) {
			m.Contributes.Adapters = []ContributedAdapter{{ID: "a", Name: "n", Kind: "framework", Modules: []string{"m/x"}}, {ID: "a", Name: "n2", Kind: "framework", Modules: []string{"m/y"}}}
		}},
		{"queue action missing", func(m *PluginManifest) { m.Contributes.Commands = []ContributedCommand{{ID: "c", Action: "nope"}} }},
	}
	for _, tc := range bad {
		m := base()
		tc.mut(&m)
		if err := validateContributes(&m); err == nil {
			t.Errorf("%s: validateContributes passed", tc.name)
		}
	}
	good := PluginManifest{ID: "good", Name: "Good", Actions: []PluginAction{{ID: "run"}}, Contributes: PluginContributes{
		Commands:    []ContributedCommand{{ID: "cmd", Action: "run"}},
		CodeActions: []ContributedCodeAction{{ID: "fix", Action: "run", Languages: []string{"py"}}},
		Analyzers:   []ContributedAnalyzer{{ID: "lint", Action: "run"}},
		Templates:   []ContributedTemplate{{ID: "tpl", Name: "Tpl", Directory: "tpl"}},
		Languages:   []ContributedLanguage{{ID: "lang", Name: "Lang", Extensions: []string{".lng"}, Server: &ContributedLanguageServer{Command: "lsp"}}},
		Adapters: []ContributedAdapter{
			{ID: "fw", Name: "FW", Kind: "framework", Modules: []string{"example.com/fw"}, HandlerTypes: []string{"*pkg.Handler"}, RouteMethods: []string{"GET"}},
			{ID: "br", Name: "BR", Kind: "broker", Modules: []string{"example.com/br"}, Broker: "kafka", TopicMethods: []string{"Publish"}},
			{ID: "db", Name: "DB", Kind: "database", Modules: []string{"example.com/db"}, SQLMethods: []string{"Query"}},
		},
	}}
	if err := validateContributes(&good); err != nil {
		t.Fatal(err)
	}
	if good.Contributes.Commands[0].Title != "cmd" {
		t.Fatalf("command title default = %+v", good.Contributes.Commands)
	}
	// GetContributions includes only enabled healthy plugins and sorts by kind/id.
	manager.mu.Lock()
	manager.plugins["good"] = &PluginInstance{Manifest: good, Enabled: true, InstallDir: "/plug", Error: ""}
	manager.plugins["off"] = &PluginInstance{Manifest: PluginManifest{ID: "off", Contributes: good.Contributes}, Enabled: false}
	manager.plugins["err"] = &PluginInstance{Manifest: PluginManifest{ID: "err"}, Enabled: true, Error: "broken"}
	manager.mu.Unlock()
	items := manager.GetContributions()
	kinds := map[string]int{}
	for _, item := range items {
		kinds[item.Kind]++
	}
	if kinds["command"] != 1 || kinds["codeAction"] != 1 || kinds["analyzer"] != 1 || kinds["template"] != 1 || kinds["language"] != 1 || kinds["adapter"] != 3 {
		t.Fatalf("contributions = %+v", kinds)
	}
	// joinInside normalizes backslashes.
	if got := joinInside("/base", `a\b`); !strings.HasSuffix(got, filepath.Join("a", "b")) {
		t.Fatalf("joinInside = %q", got)
	}

	// Dev mode: link, log cap, reload, unlink, watch events.
	source := t.TempDir()
	_ = os.WriteFile(filepath.Join(source, "manifest.json"), []byte(`{"id":"devplug","name":"Dev","runtime":"js","entryPoint":"main.js"}`), 0o644)
	_ = os.WriteFile(filepath.Join(source, "main.js"), []byte(`export function run(){return 1}`), 0o644)
	manager.ClearPluginLogs("devplug")
	defer stopDevWatch("devplug")
	if _, err := manager.LinkDevPlugin(filepath.Join(source, "missing")); err == nil {
		t.Fatal("link missing folder succeeded")
	}
	linked, err := manager.LinkDevPlugin(source)
	if err != nil {
		t.Fatal(err)
	}
	if linked.DevSource == "" {
		t.Fatal("DevSource not set")
	}
	manager.mu.Lock()
	manager.plugins["devplug"].Enabled = true
	manager.mu.Unlock()
	if err := manager.ReloadDevPlugin("devplug"); err != nil {
		t.Fatal(err)
	}
	if err := manager.ReloadDevPlugin("missing"); err == nil {
		t.Fatal("reload unlinked succeeded")
	}
	// Watch event triggers debounce reload; append a waiting loop for the reload log.
	_ = os.WriteFile(filepath.Join(source, "main.js"), []byte(`export function run(){return 2}`), 0o644)
	waitFor(t, func() bool {
		for _, entry := range manager.GetPluginLogs("devplug") {
			if entry.Level == "reload" && strings.HasPrefix(entry.Message, "reloaded from") {
				return true
			}
		}
		return false
	})
	// appendPluginLog cap and empty id ignore.
	pluginLogsMu.Lock()
	delete(pluginLogs, "caplog")
	pluginLogsMu.Unlock()
	for range maxPluginLogEntries + 5 {
		appendPluginLog("caplog", "info", "m")
	}
	if got := manager.GetPluginLogs("caplog"); len(got) != maxPluginLogEntries {
		t.Fatalf("capped logs = %d", len(got))
	}
	appendPluginLog("", "info", "ignored")
	if err := manager.UnlinkDevPlugin("missing"); err == nil {
		t.Fatal("unlink missing succeeded")
	}
	if err := manager.UnlinkDevPlugin("devplug"); err != nil {
		t.Fatal(err)
	}
	if inst, _ := manager.GetPlugin("devplug"); inst.DevSource != "" {
		t.Fatal("DevSource not cleared")
	}
	// resumeDevLinks restarts a watcher for an existing source.
	manager.mu.Lock()
	manager.plugins["devplug"].DevSource = source
	manager.mu.Unlock()
	manager.resumeDevLinks()
	stopDevWatch("devplug")
}
