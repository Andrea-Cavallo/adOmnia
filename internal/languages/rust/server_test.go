package rust

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
)

func TestLocateServerFindsRustAnalyzerInPath(t *testing.T) {
	root := t.TempDir()
	binary := writeFile(t, root, "rust-analyzer", "")
	original := lookPath
	lookPath = func(name string) (string, error) { return binary, nil }
	defer func() { lookPath = original }()

	info := New().LocateServer(root, "")
	if !info.Available || info.Source != "PATH" || info.Binary != binary {
		t.Fatalf("info = %+v", info)
	}
}

func TestLocateServerReportsMissing(t *testing.T) {
	original := lookPath
	lookPath = func(string) (string, error) { return "", errNotFound }
	defer func() { lookPath = original }()

	info := New().LocateServer(t.TempDir(), "")
	if info.Available || !strings.Contains(info.Error, "rust-analyzer is not installed") {
		t.Fatalf("info = %+v", info)
	}
}

func TestServersPerUnit(t *testing.T) {
	if !New().ServersPerUnit() {
		t.Fatal("rust-analyzer must run per unit (Cargo workspace)")
	}
}

func TestUnitServerSpecBuildsStdioServer(t *testing.T) {
	root := t.TempDir()
	binary := writeFile(t, root, "rust-analyzer", "")
	original := lookPath
	lookPath = func(name string) (string, error) { return binary, nil }
	defer func() { lookPath = original }()

	spec, err := New().UnitServerSpec(root, root, "")
	if err != nil {
		t.Fatal(err)
	}
	if spec.Language != ID || spec.Name != "rust-analyzer" || spec.Binary != binary {
		t.Fatalf("spec = %+v", spec)
	}
	if spec.Configuration == nil || spec.WatchesFile == nil {
		t.Fatalf("spec missing config or watch: %+v", spec)
	}
	if spec.Configuration() == nil {
		t.Fatal("configuration must not be nil")
	}
}

func TestRustAnalyzerSettings(t *testing.T) {
	settings := rustAnalyzerSettings("/cache/adomnia/rust-analyzer-target/abc", false)
	ra, ok := settings.(map[string]any)["rust-analyzer"].(map[string]any)
	if !ok {
		t.Fatalf("settings = %#v", settings)
	}
	check, _ := ra["check"].(map[string]any)
	if check["command"] != "check" {
		t.Fatalf("check = %#v", ra["check"])
	}
	// RS-9.2: il targetDir dedicato arriva a cargo.targetDir.
	cargo, _ := ra["cargo"].(map[string]any)
	if cargo["targetDir"] != "/cache/adomnia/rust-analyzer-target/abc" {
		t.Fatalf("cargo.targetDir = %#v", cargo["targetDir"])
	}
	// Analisi pesante attiva di default (proc-macro e build script, RS-9.5).
	proc, _ := ra["procMacro"].(map[string]any)
	if proc["enable"] != true {
		t.Fatalf("procMacro = %#v", ra["procMacro"])
	}
	buildScripts, _ := cargo["buildScripts"].(map[string]any)
	if buildScripts["enable"] != true {
		t.Fatalf("buildScripts = %#v", cargo["buildScripts"])
	}
}

func TestRustAnalyzerSettingsLowResourcesDisablesHeavyAnalysis(t *testing.T) {
	// RS-9.5: opzione "Low resources" — proc-macro e build script spengono, il resto resta.
	settings := rustAnalyzerSettings("", true)
	ra, _ := settings.(map[string]any)["rust-analyzer"].(map[string]any)
	proc, _ := ra["procMacro"].(map[string]any)
	if proc["enable"] != false {
		t.Fatalf("procMacro = %#v", ra["procMacro"])
	}
	cargo, _ := ra["cargo"].(map[string]any)
	buildScripts, _ := cargo["buildScripts"].(map[string]any)
	if buildScripts["enable"] != false {
		t.Fatalf("buildScripts = %#v", cargo["buildScripts"])
	}
	if check, _ := ra["check"].(map[string]any); check["command"] != "check" {
		t.Fatalf("check must stay on: %#v", ra["check"])
	}
}

// rust-analyzer's check on save runs Cargo, which builds and runs the project's build scripts and macros.
func TestRustAnalyzerChecksOnSaveOnlyWithNormalResources(t *testing.T) {
	for _, lowResources := range []bool{false, true} {
		if got := rustAnalyzerOptions("", lowResources)["checkOnSave"]; got != !lowResources {
			t.Fatalf("low resources %v: checkOnSave = %#v", lowResources, got)
		}
	}
}

func TestRustAnalyzerSettingsWithoutTargetDir(t *testing.T) {
	settings := rustAnalyzerSettings("", false)
	ra, _ := settings.(map[string]any)["rust-analyzer"].(map[string]any)
	cargo, _ := ra["cargo"].(map[string]any)
	if _, present := cargo["targetDir"]; present {
		t.Fatalf("targetDir must be omitted when empty: %#v", cargo)
	}
}

// An older adOmnia kept the mode in this file, and other tools may keep keys of their own: they stay as they are.
func TestSetProjectToolchainKeepsTheKeysItDoesNotKnow(t *testing.T) {
	root := t.TempDir()
	cargo := writeFile(t, root, sdk.ExecutableName("cargo"), "")
	if err := os.Chmod(cargo, 0o755); err != nil {
		t.Fatal(err)
	}
	path := writeFile(t, root, ProjectRustSettingsFile, `{"lowResources": true, "note": {"by": "hand"}}`)
	keys := func() map[string]any {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var found map[string]any
		if err := json.Unmarshal(data, &found); err != nil {
			t.Fatal(err)
		}
		return found
	}
	for _, chosen := range []string{cargo, ""} {
		if err := SetProjectToolchain(root, "", chosen); err != nil {
			t.Fatal(err)
		}
		if got := ProjectToolchain(root, ""); got != chosen {
			t.Fatalf("toolchain = %q, want %q", got, chosen)
		}
		found := keys()
		note, _ := found["note"].(map[string]any)
		if found["lowResources"] != true || note["by"] != "hand" {
			t.Fatalf("keys after choosing %q = %v", chosen, found)
		}
	}
}

func TestWatchesRustFile(t *testing.T) {
	for _, path := range []string{"src/main.rs", "Cargo.toml", "Cargo.lock", "rust-toolchain.toml", ".cargo/config.toml"} {
		if !watchesRustFile(path) {
			t.Errorf("%s must be watched", path)
		}
	}
	for _, path := range []string{"target/debug/foo", "README.md", "go.mod"} {
		if watchesRustFile(path) {
			t.Errorf("%s must not be watched", path)
		}
	}
}

func TestInstallPlanUsesRustup(t *testing.T) {
	original := lookPath
	lookPath = func(string) (string, error) { return filepath.Join(t.TempDir(), "rustup"), nil }
	defer func() { lookPath = original }()

	plan, err := New().InstallPlan("")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(plan.Arguments, " ") != "component add rust-analyzer" {
		t.Fatalf("arguments = %#v", plan.Arguments)
	}
	if plan.Languages[0] != ID {
		t.Fatalf("languages = %#v", plan.Languages)
	}
}

var errNotFound = &notFoundError{}

type notFoundError struct{}

func (*notFoundError) Error() string { return "not found" }

// rustup puts a rust-analyzer proxy next to itself even when the component is not installed.
func TestLocateServerTreatsRustupProxyWithoutComponentAsMissing(t *testing.T) {
	bin, home := t.TempDir(), t.TempDir()
	proxy := writeFile(t, bin, sdk.ExecutableName("rust-analyzer"), "")
	writeFile(t, bin, sdk.ExecutableName("rustup"), "")
	t.Setenv("RUSTUP_HOME", home)
	writeFile(t, filepath.Join(home, "toolchains", "minimal-x", "bin"), sdk.ExecutableName("cargo"), "")
	original := lookPath
	lookPath = func(string) (string, error) { return proxy, nil }
	defer func() { lookPath = original }()

	if info := New().LocateServer(t.TempDir(), ""); info.Available || !strings.Contains(info.Error, "is not installed") {
		t.Fatalf("proxy without component: %+v", info)
	}
	writeFile(t, filepath.Join(home, "toolchains", "stable-x", "bin"), sdk.ExecutableName("rust-analyzer"), "")
	if info := New().LocateServer(t.TempDir(), ""); !info.Available || info.Binary != proxy {
		t.Fatalf("proxy with component: %+v", info)
	}
}
