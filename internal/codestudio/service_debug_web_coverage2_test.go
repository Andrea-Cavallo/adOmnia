package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/web"
)

func csc2InstallJSDebug(t *testing.T, toolsRoot string) {
	t.Helper()
	report := `{"tool":"js-debug","version":"v1.140.0","artifacts":[{"name":"js-debug-dap-v1.140.0.tar.gz","version":"v1.140.0","url":"https://github.com/microsoft/vscode-js-debug/releases/download/v1.140.0/js-debug-dap-v1.140.0.tar.gz","sha256":"27dab92937ec1ab35821ae955aac867544fe06a1b6307229049f2d789af10968"}]}`
	base := filepath.Join(toolsRoot, "js-debug-v1.140.0")
	csc2Write(t, base, "install-report.json", report)
	csc2Write(t, base, filepath.Join("js-debug", "src", "dapDebugServer.js"), "// js-debug\n")
}

func csc2BreakManagedCodeLLDB(t *testing.T, toolsRoot string) {
	t.Helper()
	base := filepath.Join(toolsRoot, "codelldb-v1.12.3", "extract", "extension", "adapter")
	csc2Write(t, base, sdk.ExecutableName("codelldb"), "placeholder")
}

func TestCsc2WebDebugServicePaths(t *testing.T) {
	root := t.TempDir()
	csc2Write(t, root, "index.html", "<p>hi</p>")
	csc2Write(t, root, "app.js", "console.log(1)\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.StartWebDebug(WebDebugRequest{SessionID: "missing", Kind: "script", Program: "app.js"}); err == nil {
		t.Fatal("missing session must fail")
	}
	if _, err := service.StartWebDebug(WebDebugRequest{SessionID: session.ID, Kind: "script", Program: "app.js"}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartWebDebug(WebDebugRequest{SessionID: session.ID, Kind: "script", Program: "app.js", WorkingDirectory: "../outside"}); err == nil {
		t.Fatalf("outside working directory must fail")
	}
	service.toolsRoot = t.TempDir()
	if _, err := service.StartWebDebug(WebDebugRequest{SessionID: session.ID, Kind: "script", Program: "app.js"}); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("without adapter = %v", err)
	}
	// A server file without a verification report is refused with a warning.
	csc2Write(t, service.toolsRoot, filepath.Join("js-debug-v1.140.0", "js-debug", "src", "dapDebugServer.js"), "// js-debug\n")
	if _, err := service.StartWebDebug(WebDebugRequest{SessionID: session.ID, Kind: "script", Program: "app.js"}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "report") {
		t.Fatalf("unverified adapter = %v", err)
	}
	// Valid verified install: a program outside the project is rejected by the adapter.
	csc2InstallJSDebug(t, service.toolsRoot)
	if _, err := service.StartWebDebug(WebDebugRequest{SessionID: session.ID, Kind: "script", Program: "../outside.js"}); err == nil {
		t.Fatal("program outside the project must fail")
	}

	if _, err := service.PreviewWebDebuggerInstall("missing"); err == nil {
		t.Fatal("PreviewWebDebuggerInstall missing session")
	}
	plan, err := service.PreviewWebDebuggerInstall(id)
	if err != nil || !strings.Contains(plan.Command, "js-debug-dap-v1.140.0.tar.gz") {
		t.Fatalf("preview = %+v, %v", plan, err)
	}
	emptyTools := t.TempDir()
	service.toolsRoot = ""
	if _, err := service.PreviewWebDebuggerInstall(id); err == nil || !strings.Contains(err.Error(), "tools folder") {
		t.Fatalf("preview without tools root = %v", err)
	}
	service.toolsRoot = emptyTools

	if _, err := service.InstallWebDebugger(id, false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("unconfirmed install = %v", err)
	}
	if _, err := service.InstallWebDebugger("missing", true); err == nil {
		t.Fatal("InstallWebDebugger missing session")
	}
	untrusted := NewService(&memoryStore{}, nil)
	t.Cleanup(untrusted.Shutdown)
	untrustedRoot := t.TempDir()
	untrustedSession, err := untrusted.OpenProject(untrustedRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := untrusted.InstallWebDebugger(string(untrustedSession.ID), true); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("untrusted install = %v", err)
	}
	service.toolsRoot = ""
	if _, err := service.InstallWebDebugger(id, true); err == nil || !strings.Contains(err.Error(), "tools folder") {
		t.Fatalf("install without tools root = %v", err)
	}
}

func TestCsc2DebuggerInstallServicePaths(t *testing.T) {
	root := t.TempDir()
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	service.toolsRoot = t.TempDir()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.PreviewDebuggerInstall("missing", "cpp"); err == nil {
		t.Fatal("PreviewDebuggerInstall missing session")
	}
	if plan, err := service.PreviewDebuggerInstall(id, "cpp"); err != nil || plan.Task != "install-rust-debugger" {
		t.Fatalf("preview cpp = %+v, %v", plan, err)
	}
	if _, err := service.InstallDebugger(id, "cpp", false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("unconfirmed = %v", err)
	}
	if _, err := service.InstallDebugger("missing", "cpp", true); err == nil {
		t.Fatal("missing session install")
	}
	if _, err := service.InstallDebugger(id, "cpp", true); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("untrusted install = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.InstallDebugger(id, "no-such-language", true); err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("unknown language = %v", err)
	}
	if _, err := service.InstallDebugger(id, "go", true); err == nil || !strings.Contains(err.Error(), "no installable debugger") {
		t.Fatalf("go debugger = %v", err)
	}
	// PHP declares its own installer: without a tools folder its plan error is surfaced.
	service.toolsRoot = ""
	if _, err := service.InstallDebugger(id, "php", true); err == nil {
		t.Fatal("php without tools folder must fail")
	}
}

func TestCsc2PythonDebugServicePaths(t *testing.T) {
	root := t.TempDir()
	csc2Write(t, root, "app.py", "print('hi')\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.StartPythonDebug(PythonDebugRequest{SessionID: "missing", Kind: "script", Script: "app.py"}); err == nil {
		t.Fatal("missing session must fail")
	}
	if _, err := service.StartPythonDebug(PythonDebugRequest{SessionID: session.ID, Kind: "script", Script: "app.py"}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartPythonDebug(PythonDebugRequest{SessionID: session.ID, Kind: "script", Script: "app.py", WorkingDirectory: "../outside"}); err == nil {
		t.Fatal("outside working directory must fail")
	}
	if _, err := service.StartPythonDebug(PythonDebugRequest{SessionID: session.ID, Kind: "script", Script: "../outside.py"}); err == nil {
		t.Fatal("outside script must fail")
	}
}

func TestCsc2NativeAndRustDebugServicePaths(t *testing.T) {
	root := t.TempDir()
	csc2Write(t, root, "app.txt", "x")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	service.toolsRoot = t.TempDir()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.StartNativeDebug(NativeDebugRequest{SessionID: "missing", Language: "cpp", Program: "app"}); err == nil {
		t.Fatal("missing session must fail")
	}
	if _, err := service.StartNativeDebug(NativeDebugRequest{SessionID: session.ID, Language: "cpp", Program: "app"}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartNativeDebug(NativeDebugRequest{SessionID: session.ID, Language: "no-such", Program: "app"}); err == nil || !strings.Contains(err.Error(), "cannot be debugged") {
		t.Fatalf("unknown language = %v", err)
	}
	if _, err := service.StartNativeDebug(NativeDebugRequest{SessionID: session.ID, Language: "yaml", Program: "app"}); err == nil || !strings.Contains(err.Error(), "cannot be debugged") {
		t.Fatalf("non debug language = %v", err)
	}
	if _, err := service.StartNativeDebug(NativeDebugRequest{SessionID: session.ID, Language: "cpp", Program: "app", WorkingDirectory: "../outside"}); err == nil {
		t.Fatal("outside dir must fail")
	}
	if _, err := service.StartNativeDebug(NativeDebugRequest{SessionID: session.ID, Language: "cpp", Program: "app"}); err == nil {
		t.Fatal("missing program must fail")
	}

	// A broken managed CodeLLDB install surfaces its verification warning.
	csc2BreakManagedCodeLLDB(t, service.toolsRoot)
	if _, err := service.StartNativeDebug(NativeDebugRequest{SessionID: session.ID, Language: "cpp", Program: "app"}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "reinstall") {
		t.Fatalf("broken codelldb native = %v", err)
	}
	if _, err := service.StartRustDebug(RustDebugRequest{SessionID: session.ID, Bin: "app"}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "reinstall") {
		t.Fatalf("broken codelldb rust = %v", err)
	}
}

func TestCsc2PreviewStoreAndDefaultPackageManager(t *testing.T) {
	var store previewConfigStore
	if store.snapshot() != nil {
		t.Fatal("empty snapshot must be nil")
	}
	if _, ok := store.get("missing"); ok {
		t.Fatal("missing config must not exist")
	}
	store.set("/a", PreviewConfig{Mode: PreviewModeStatic, Dir: "."})
	if config, ok := store.get(filepath.Clean("/a")); !ok || config.Mode != PreviewModeStatic {
		t.Fatalf("get = %+v, %v", config, ok)
	}
	snapshot := store.snapshot()
	if len(snapshot) != 1 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	store.replace(map[string]PreviewConfig{configKey("/b"): {Mode: PreviewModeDevServer}})
	if _, ok := store.get("/a"); ok {
		t.Fatal("replace must drop old configs")
	}
	if config, ok := store.get("/b"); !ok || config.Mode != PreviewModeDevServer {
		t.Fatalf("replaced = %+v, %v", config, ok)
	}
	store.replace(nil)
	if store.snapshot() != nil {
		t.Fatal("replace(nil) must clear")
	}

	targets := []web.Info{
		{Relative: "web", PackageManager: "yarn", DevScript: "dev"},
		{Relative: "app", PackageManager: "pnpm", DevScript: "dev"},
	}
	if got := defaultPackageManager(targets, &PreviewConfig{Dir: "app"}); got != "pnpm" {
		t.Fatalf("configured dir manager = %q", got)
	}
	if got := defaultPackageManager(targets, &PreviewConfig{Dir: "none"}); got != "yarn" {
		t.Fatalf("dev script manager = %q", got)
	}
	if got := defaultPackageManager(nil, nil); got != web.NPM {
		t.Fatalf("default manager = %q", got)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCsc2WebPreviewServiceEdgeCases(t *testing.T) {
	root := t.TempDir()
	csc2Write(t, root, "index.html", "<p>hi</p>")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.DetectWebProject("missing"); err == nil {
		t.Fatal("DetectWebProject missing session")
	}
	if _, err := service.StartPreview("missing", PreviewRequest{Mode: PreviewModeStatic, Dir: "."}); err == nil {
		t.Fatal("StartPreview missing session")
	}
	if _, err := service.GetPreviewConfig("missing"); err == nil {
		t.Fatal("GetPreviewConfig missing session")
	}
	if err := service.SavePreviewConfig("missing", PreviewConfig{}); err == nil {
		t.Fatal("SavePreviewConfig missing session")
	}
	if err := service.StopPreview("missing", "x"); err == nil {
		t.Fatal("StopPreview missing session")
	}
	if _, err := service.ListPreviews("missing"); err == nil {
		t.Fatal("ListPreviews missing session")
	}
	if err := service.DismissPreviews("missing"); err == nil {
		t.Fatal("DismissPreviews missing session")
	}
	if _, err := service.ReadyPreviewURL("missing", "x"); err == nil {
		t.Fatal("ReadyPreviewURL missing session")
	}

	// GetPreviewConfig returns nil when nothing was saved yet.
	if config, err := service.GetPreviewConfig(id); err != nil || config != nil {
		t.Fatalf("initial config = %+v, %v", config, err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReadyPreviewURL(id, "not-running"); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("not running preview = %v", err)
	}
	if _, err := service.StartPreview(id, PreviewRequest{Mode: "bogus", Dir: "."}); err == nil || !strings.Contains(err.Error(), "unknown preview mode") {
		t.Fatalf("unknown mode = %v", err)
	}
	if _, err := service.StartPreview(id, PreviewRequest{Mode: PreviewModeStatic, Dir: "missing"}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing dir = %v", err)
	}
	if _, err := service.StartPreview(id, PreviewRequest{Mode: PreviewModeStatic, Dir: ".", Entry: "missing.html"}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing entry = %v", err)
	}

	// Dev server on a static folder reports no script.
	failed, err := service.StartPreview(id, PreviewRequest{Mode: PreviewModeDevServer, Dir: "."})
	if err != nil || failed.State != "failed" || failed.FailureKind != "no-script" {
		t.Fatalf("no-script = %+v, %v", failed, err)
	}

	// Save presentation and read it back.
	if err := service.SavePreviewConfig(id, PreviewConfig{Placement: "split", Device: "mobile", Width: -5, Height: 200}); err != nil {
		t.Fatal(err)
	}
	config, err := service.GetPreviewConfig(id)
	if err != nil || config == nil || config.Placement != "split" || config.Device != "mobile" || config.Width != 0 || config.Height != 200 {
		t.Fatalf("saved config = %+v, %v", config, err)
	}
	// DetectWebProject includes the saved config.
	report, err := service.DetectWebProject(id)
	if err != nil {
		t.Fatal(err)
	}
	if report.Config == nil || !report.Trusted || len(report.Targets) == 0 {
		t.Fatalf("detect = %+v", report)
	}

	// Static preview without entry uses the bridge URL as fallback.
	started, err := service.StartPreview(id, PreviewRequest{Mode: PreviewModeStatic, Dir: "."})
	if err != nil {
		t.Fatal(err)
	}
	address, err := service.ReadyPreviewURL(id, started.ID)
	if err != nil || !strings.HasPrefix(address, "http") {
		t.Fatalf("ready url = %q, %v", address, err)
	}
	previews, err := service.ListPreviews(id)
	if err != nil || len(previews) == 0 {
		t.Fatalf("list previews = %+v, %v", previews, err)
	}
	if err := service.StopPreview(id, started.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.DismissPreviews(id); err != nil {
		t.Fatal(err)
	}

	// notifyPreviews and previewChanged forward without panicking.
	var events []EventEnvelope
	service.eventMu.Lock()
	service.eventSink = func(event EventEnvelope) { events = append(events, event) }
	service.eventMu.Unlock()
	service.previewChanged(Preview{ID: "p", SessionID: id})
	service.notifyPreviews(SessionID(id), FilesChanged{Overflow: true})
	service.notifyPreviews(SessionID(id), FilesChanged{Changes: []DiskChange{{Path: filepath.Join(root, "index.html"), RelativePath: "index.html", Kind: FileChanged}}})
	if len(events) == 0 || events[0].Type != "preview.status" {
		t.Fatalf("events = %+v", events)
	}

	// InstallWebDependencies guards.
	if _, err := service.InstallWebDependencies("missing", ".", true); err == nil {
		t.Fatal("install missing session")
	}
	if _, err := service.InstallWebDependencies(id, "../outside", true); err == nil {
		t.Fatal("install outside dir")
	}
	if _, err := service.InstallWebDependencies(id, ".", true); err == nil || !strings.Contains(err.Error(), "no package.json") {
		t.Fatalf("install static folder = %v", err)
	}
	csc2Write(t, root, "broken/package.json", "{not json")
	if _, err := service.InstallWebDependencies(id, "broken", true); err == nil {
		t.Fatal("install malformed package.json must fail")
	}
	// Runtime not ready when Node/npm are missing from PATH.
	t.Setenv("PATH", t.TempDir())
	csc2Write(t, root, "web/package.json", `{"name":"web","scripts":{"dev":"vite"}}`)
	failed, err = service.StartPreview(id, PreviewRequest{Mode: PreviewModeDevServer, Dir: "web"})
	if err != nil || failed.State != "failed" || failed.FailureKind != "runtime" {
		t.Fatalf("runtime failure = %+v, %v", failed, err)
	}
	if _, err := service.InstallWebDependencies(id, "web", true); err == nil || !strings.Contains(err.Error(), "Node.js") {
		t.Fatalf("install without runtime = %v", err)
	}
}

func TestCsc2TerminalServiceCoverage(t *testing.T) {
	root := t.TempDir()
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.OpenTerminal(TerminalRequest{SessionID: "missing"}); err == nil {
		t.Fatal("OpenTerminal missing session")
	}
	if _, err := service.OpenTerminal(TerminalRequest{SessionID: session.ID}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted terminal = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.OpenTerminal(TerminalRequest{SessionID: session.ID, WorkingDirectory: "../outside"}); err == nil {
		t.Fatal("outside working directory must fail")
	}
	if _, err := service.OpenTerminal(TerminalRequest{SessionID: session.ID, Profile: "no-such-profile"}); err == nil {
		t.Fatal("unknown profile must fail")
	}

	merged := mergeEnvironment([]string{"PATH=/bin", "term=xterm"}, []string{"TERM=screen", "NEW=value", "Path=/usr/bin"})
	joined := strings.Join(merged, "\n")
	if !strings.Contains(joined, "TERM=screen") || !strings.Contains(joined, "NEW=value") || !strings.Contains(joined, "Path=/usr/bin") {
		t.Fatalf("merged = %v", merged)
	}
	if strings.Contains(joined, "term=xterm") {
		t.Fatalf("case-insensitive replacement failed: %v", merged)
	}

	env, err := service.terminalEnvironment(session.ID, map[string]string{"CSC2_TEST_VAR": "1"})
	if err != nil {
		t.Fatalf("terminalEnvironment = %v", err)
	}
	joinedEnv := strings.Join(env, "\n")
	if !strings.Contains(joinedEnv, "CSC2_TEST_VAR=1") || !strings.Contains(joinedEnv, "TERM=xterm-256color") {
		t.Fatalf("terminal env missing entries")
	}

	if err := service.WriteTerminal("missing", "x"); err == nil {
		t.Fatal("WriteTerminal missing")
	}
	if err := service.ResizeTerminal("missing", 80, 24); err == nil {
		t.Fatal("ResizeTerminal missing")
	}
	if _, err := service.RenameTerminal("missing", "name"); err == nil {
		t.Fatal("RenameTerminal missing")
	}
	_ = service.CloseTerminal("missing")
	if _, err := service.ListTerminals("missing"); err == nil {
		t.Fatal("ListTerminals missing session")
	}
	if list, err := service.ListTerminals(id); err != nil || len(list) != 0 {
		t.Fatalf("ListTerminals = %+v, %v", list, err)
	}
	if service.HasActiveTerminals(id) {
		t.Fatal("a fresh session has no active terminals")
	}
	_ = os.Getenv
}
