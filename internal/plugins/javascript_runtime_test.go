package plugins

import (
	"context"
	jsonv1 "encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
)

func TestInvokeHostFunctionReturnsPermissionError(t *testing.T) {
	vm := goja.New()
	plugin := PluginInstance{Manifest: PluginManifest{ID: "sandbox-check"}}
	_, err := invokeHostFunction(context.Background(), vm, plugin, "env.get", func(context.Context, jsonv1.RawMessage) (jsonv1.RawMessage, error) {
		t.Fatal("host function ran without permission")
		return nil, nil
	}, vm.ToValue("PATH"))
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("invokeHostFunction() error = %v", err)
	}
}

func TestExecuteJavaScriptPluginUnknownHostFunction(t *testing.T) {
	plugin := writeJSPlugin(t, "unknown-host", []string{"*"}, `module.exports.probe = function () { return adomnia.call("nope", {}); };`)
	_, _, err := executeJavaScriptPlugin(plugin, "probe", nil, defaultHostFunctions, time.Second, 1<<20)
	if err == nil || !strings.Contains(err.Error(), "unknown host function") {
		t.Fatalf("executeJavaScriptPlugin() error = %v", err)
	}
}

func TestExecuteJavaScriptPluginInvalidHostResult(t *testing.T) {
	plugin := writeJSPlugin(t, "bad-result", []string{"env"}, `module.exports.readEnv = function () { return adomnia.env.get("PATH"); };`)
	_, _, err := executeJavaScriptPlugin(plugin, "readEnv", nil, map[string]HostFunction{
		"env.get": func(context.Context, jsonv1.RawMessage) (jsonv1.RawMessage, error) {
			return jsonv1.RawMessage(`{`), nil
		},
	}, time.Second, 1<<20)
	if err == nil || !strings.Contains(err.Error(), "invalid env.get result") {
		t.Fatalf("executeJavaScriptPlugin() error = %v", err)
	}
}

func writeJSPlugin(t *testing.T, id string, permissions []string, source string) PluginInstance {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.js"), []byte(source), 0o600); err != nil {
		t.Fatalf("write plugin: %v", err)
	}
	return PluginInstance{
		InstallDir: dir,
		Manifest: PluginManifest{
			ID:          id,
			Runtime:     "js",
			EntryPoint:  "main.js",
			Permissions: permissions,
		},
	}
}
