package web

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

// fakeVersionTool scrive in dir uno strumento finto che risponde a --version con version.
func fakeVersionTool(t *testing.T, dir, name, version string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	body := "#!/bin/sh\necho " + version + "\n"
	if runtime.GOOS == "windows" {
		path += ".cmd"
		body = "@echo " + version + "\r\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// fakeBinary scrive un eseguibile vuoto: basta a exec.LookPath, non viene mai avviato.
func fakeBinary(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	if err := os.WriteFile(path, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAdaptersDetectUnitsDirectly(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "package.json"), `{"name":"root"}`)
	writeFile(t, filepath.Join(root, "b", "package.json"), `not json`)
	writeFile(t, filepath.Join(root, "a", "package.json"), `{"name":"a"}`)
	writeFile(t, filepath.Join(root, "1", "2", "3", "4", "5", "package.json"), `{"name":"too deep"}`)
	units, err := scriptAdapter{adapter{kindFor(ScriptID)}}.DetectUnits(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, unit := range units {
		names = append(names, unit.Name)
	}
	if !reflect.DeepEqual(names, []string{"root", "a", ""}) {
		t.Fatalf("units = %q (a broken manifest has no name, the deep one is skipped)", names)
	}

	site := t.TempDir()
	writeFile(t, filepath.Join(site, "index.html"), "<p>hi</p>")
	html := htmlAdapter{adapter{kindFor(HTMLID)}}
	if units, err := html.DetectUnits(context.Background(), site); err != nil || len(units) != 1 || units[0].Kind != UnitStatic {
		t.Fatalf("static site = %+v err=%v", units, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := html.DetectUnits(ctx, site); err == nil {
		t.Fatal("a cancelled scan must report the cancellation")
	}
}

func TestManifestsVisitorStopsAtTheDirectoryBudget(t *testing.T) {
	visitor := &manifestsVisitor{root: "r", visited: maxScanDirectories}
	if visitor.VisitDirectory(dirVisit("r", 1, "package.json")) || !visitor.done {
		t.Fatal("past the budget the visitor must stop")
	}
	if visitor.VisitDirectory(dirVisit("r", 1, "package.json")) {
		t.Fatal("a finished visitor must not descend")
	}
	if units, _ := visitor.Units(); len(units) != 0 {
		t.Fatalf("no manifest must be collected past the budget: %+v", units)
	}
}

func TestTargetsListsProjectsRootFirst(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "package.json"), `{"name":"root","scripts":{"dev":"vite"}}`)
	writeFile(t, filepath.Join(root, "packages", "ui", "package.json"), `{"name":"ui"}`)
	writeFile(t, filepath.Join(root, "apps", "web", "package.json"), `{"name":"web"}`)
	writeFile(t, filepath.Join(root, "broken", "package.json"), `{`)
	writeFile(t, filepath.Join(root, "node_modules", "dep", "package.json"), `{"name":"dep"}`)
	infos, err := Targets(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	var relatives []string
	for _, info := range infos {
		relatives = append(relatives, info.Relative)
	}
	if !reflect.DeepEqual(relatives, []string{".", "apps/web", "packages/ui"}) {
		t.Fatalf("targets = %q", relatives)
	}

	site := t.TempDir()
	writeFile(t, filepath.Join(site, "index.html"), "<p>hi</p>")
	infos, err = Targets(context.Background(), site)
	if err != nil || len(infos) != 1 || infos[0].Kind != UnitStatic || infos[0].EntryHTML != "index.html" {
		t.Fatalf("static target = %+v err=%v", infos, err)
	}
	if infos, err := Targets(context.Background(), t.TempDir()); err != nil || len(infos) != 0 {
		t.Fatalf("an empty folder has no targets: %+v err=%v", infos, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Targets(ctx, root); err == nil {
		t.Fatal("a cancelled scan must fail")
	}
}

func TestAdapterNamesAreUserFacing(t *testing.T) {
	names := map[string]string{}
	for _, language := range Languages() {
		names[language.ID()] = language.Name()
	}
	want := map[string]string{ScriptID: "TypeScript", HTMLID: "HTML", CSSID: "CSS", JSONID: "JSON"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("names = %v", names)
	}
}

func TestManifestErrorWrapsTheParseError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "package.json"), `{"name":`)
	_, err := Inspect(dir, dir)
	var manifestErr *ManifestError
	if !errors.As(err, &manifestErr) || !strings.HasPrefix(err.Error(), "invalid package.json: ") || errors.Unwrap(err) == nil {
		t.Fatalf("err = %v", err)
	}
}

func TestDefaultPortAndDevServerEnvironment(t *testing.T) {
	for tool, want := range map[string]int{
		ToolVite: 5173, ToolNext: 3000, ToolCRA: 3000, ToolNuxt: 3000, ToolNest: 3000,
		ToolAngular: 4200, ToolAstro: 4321, ToolWebpack: 8080, ToolUnknown: 3000,
	} {
		if got := DefaultPort(tool); got != want {
			t.Errorf("DefaultPort(%q) = %d, want %d", tool, got, want)
		}
	}
	environment := DevServerEnvironment(Info{Tool: ToolNext}, 3100)
	if environment["PORT"] != "3100" || environment["HOST"] != "127.0.0.1" || environment["BROWSER"] != "none" {
		t.Fatalf("next environment = %v", environment)
	}
	if _, ok := DevServerEnvironment(Info{Tool: ToolVite}, 5174)["PORT"]; ok {
		t.Fatal("vite takes the port as a flag, never PORT")
	}
	if _, ok := DevServerEnvironment(Info{Tool: ToolNext}, 0)["PORT"]; ok {
		t.Fatal("no port means no PORT variable")
	}
}

func TestSortInfosPutsTheRootFirst(t *testing.T) {
	infos := []Info{{Relative: "b"}, {Relative: "."}, {Relative: "a"}}
	SortInfos(infos)
	if infos[0].Relative != "." || infos[1].Relative != "a" || infos[2].Relative != "b" {
		t.Fatalf("sorted = %+v", infos)
	}
	if got := relativeTo("", "/x"); got != "." {
		t.Fatalf("relativeTo without root = %q", got)
	}
}

func TestNodeMajor(t *testing.T) {
	for version, want := range map[string]int{"22.14.0": 22, "v18.1.0": 18, "20": 20, "": 0, "lts": 0} {
		if got := NodeMajor(version); got != want {
			t.Errorf("NodeMajor(%q) = %d, want %d", version, got, want)
		}
	}
}

func TestDetectRuntimeExplainsWhatIsMissing(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)

	missing := DetectRuntime("")
	if missing.Ready() || !strings.Contains(missing.Problem, "Node.js was not found") || len(missing.Remedies) != 2 {
		t.Fatalf("without node: %+v", missing)
	}

	fakeVersionTool(t, bin, "node", "v22.3.0")
	withoutPNPM := DetectRuntime(PNPM)
	if !withoutPNPM.NodeAvailable || withoutPNPM.NodeVersion != "22.3.0" || withoutPNPM.Ready() {
		t.Fatalf("node only: %+v", withoutPNPM)
	}
	if withoutPNPM.Problem != "pnpm was not found on this machine" || !strings.Contains(withoutPNPM.Remedies[0], "corepack") {
		t.Fatalf("pnpm diagnosis: %+v", withoutPNPM)
	}

	fakeVersionTool(t, bin, "npm", "10.8.1")
	ready := DetectRuntime(NPM)
	if !ready.Ready() || ready.PackageManagerVersion != "10.8.1" || ready.Problem != "" {
		t.Fatalf("node + npm: %+v", ready)
	}
}

func TestDetectRuntimeBunDoesNotNeedNode(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	fakeVersionTool(t, bin, "bun", "1.1.30")
	runtimeInfo := DetectRuntime(Bun)
	if !runtimeInfo.Ready() || runtimeInfo.Problem != "" {
		t.Fatalf("bun alone must be enough: %+v", runtimeInfo)
	}
}

func TestPackageManagerRemediesNameTheManager(t *testing.T) {
	for manager, want := range map[string]string{PNPM: "pnpm", Yarn: "yarn", Bun: "bun.sh", NPM: "nodejs.org"} {
		remedies := packageManagerRemedies(manager)
		if len(remedies) == 0 || !strings.Contains(strings.Join(remedies, " "), want) {
			t.Errorf("%s remedies = %v", manager, remedies)
		}
	}
	if _, err := toolVersion(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("a missing binary has no version")
	}
}

func TestProviderInstallPlanNeedsToolsFolderAndNPM(t *testing.T) {
	provider := Languages()[1].(lsp.ServerProvider)
	if _, err := provider.InstallPlan(""); err == nil || !strings.Contains(err.Error(), "tools folder") {
		t.Fatalf("no tools folder: %v", err)
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if _, err := provider.InstallPlan(t.TempDir()); err == nil || !strings.Contains(err.Error(), "npm is needed") {
		t.Fatalf("no npm: %v", err)
	}
	fakeVersionTool(t, bin, "node", "v22.3.0")
	npm := fakeVersionTool(t, bin, "npm", "10.8.1")
	tools := t.TempDir()
	plan, err := provider.InstallPlan(tools)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Executable != npm || plan.Directory != ManagedPrefix(tools) || !reflect.DeepEqual(plan.Languages, ServerLanguages()) {
		t.Fatalf("plan = %+v", plan)
	}
	if !strings.Contains(strings.Join(plan.Arguments, " "), "--prefix "+ManagedPrefix(tools)+" typescript-language-server "+TypeScriptSpec) {
		t.Fatalf("arguments = %v", plan.Arguments)
	}
	if err := plan.Prepare(); err != nil || !isDir(plan.Directory) {
		t.Fatalf("prepare must create the prefix: %v", err)
	}
}

func TestProviderLocatesManagedAndPathServers(t *testing.T) {
	lookPath = func(name string) (string, error) {
		if name == "vscode-css-language-server" {
			return "/usr/bin/" + name, nil
		}
		return "", os.ErrNotExist
	}
	t.Cleanup(func() { lookPath = defaultLookPath })
	root, tools := t.TempDir(), t.TempDir()

	css := Languages()[2].(lsp.ServerProvider)
	if info := css.LocateServer(root, tools); !info.Available || info.Source != "PATH" {
		t.Fatalf("css from PATH: %+v", info)
	}
	name := "vscode-json-language-server"
	if isWindows() {
		name += ".cmd"
	}
	writeFile(t, filepath.Join(lsp.ManagedBinDirectory(tools), name), "")
	jsonProvider := Languages()[3].(lsp.ServerProvider)
	if info := jsonProvider.LocateServer(root, tools); !info.Available || info.Source != "managed" {
		t.Fatalf("json from the managed folder: %+v", info)
	}
	spec, err := jsonProvider.ServerSpec(root, tools)
	if err != nil || spec.Language != JSONID || spec.Arguments[0] != "--stdio" || spec.InitializationOptions != nil {
		t.Fatalf("json spec = %+v err=%v", spec, err)
	}
	if !spec.WatchesFile(filepath.Join(root, "tsconfig.json")) || spec.Configuration() == nil {
		t.Fatal("the spec must carry configuration and file watching")
	}
	if _, err := Languages()[1].(lsp.ServerProvider).ServerSpec(root, tools); err == nil {
		t.Fatal("a missing html server cannot produce a spec")
	}
}

func TestLocateServerCustomAndUnknownLanguages(t *testing.T) {
	if info := LocateServer("rust", "", "", ""); info.Error == "" || info.Available {
		t.Fatalf("unknown language: %+v", info)
	}
	if info := LocateServer(CSSID, "", filepath.Join(t.TempDir(), "missing"), ""); info.Available || !strings.Contains(info.Error, "does not exist") {
		t.Fatalf("missing custom binary: %+v", info)
	}
	root := t.TempDir()
	custom := filepath.Join(root, "custom-ts")
	writeFile(t, custom, "")
	writeFile(t, filepath.Join(root, "node_modules", "typescript", "lib", "tsserver.js"), "")
	info := LocateServer(ScriptID, root, custom, "")
	if !info.Available || info.Source != "custom" || info.TypeScriptLib != filepath.Join(root, "node_modules", "typescript", "lib") {
		t.Fatalf("custom server: %+v", info)
	}
	spec, err := ServerSpec(info)
	if err != nil {
		t.Fatal(err)
	}
	tsserver := spec.InitializationOptions.(map[string]any)["tsserver"].(map[string]any)["path"]
	if tsserver != filepath.Join(info.TypeScriptLib, "tsserver.js") {
		t.Fatalf("tsserver path = %v", tsserver)
	}
	// Senza TypeScript nel progetto né nella cartella gestita il messaggio dice come installarlo.
	bare := t.TempDir()
	if info := LocateServer(ScriptID, bare, custom, ""); info.Available || !strings.Contains(info.Error, "not installed") {
		t.Fatalf("no TypeScript: %+v", info)
	}
}

func TestServerConfigurationAndWatchedFiles(t *testing.T) {
	html := serverConfiguration(HTMLID).(map[string]any)
	if html["autoClosingTags"] != true {
		t.Fatalf("html configuration = %v", html)
	}
	if css := serverConfiguration(CSSID).(map[string]any); css["validate"] != true {
		t.Fatalf("css configuration = %v", css)
	}
	if other := serverConfiguration("rust").(map[string]any); len(other) != 0 {
		t.Fatalf("unknown configuration = %v", other)
	}
	cases := []struct {
		language, path string
		want           bool
	}{
		{ScriptID, filepath.Join("app", "package.json"), true},
		{CSSID, filepath.Join("app", "jsconfig.json"), true},
		{ScriptID, filepath.Join("app", "src", "main.ts"), true},
		{ScriptID, filepath.Join("app", "node_modules", "x.ts"), false},
		{ScriptID, filepath.Join("app", "style.css"), false},
		{CSSID, filepath.Join("app", "style.css"), true},
	}
	for _, tc := range cases {
		if got := watchesFile(tc.language, tc.path); got != tc.want {
			t.Errorf("watchesFile(%s, %s) = %v, want %v", tc.language, tc.path, got, tc.want)
		}
	}
}

// testProject scrive un package.json con le dipendenze e, se installed, la cartella node_modules.
func testProject(t *testing.T, manifest string, installed bool) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "package.json"), manifest)
	if installed {
		if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestTestCommandRefusesInvalidRequests(t *testing.T) {
	jest := `{"name":"app","devDependencies":{"jest":"^29.0.0"}}`
	installed := testProject(t, jest, true)
	manyFiles := `{"packages":[` + strings.TrimSuffix(strings.Repeat(`"a.test.js",`, maxTestFiles+1), ",") + `]}`
	cases := []struct {
		name, root, options, want string
	}{
		{"bad options", installed, `{`, "invalid test options"},
		{"not installed", testProject(t, jest, false), ``, "not installed"},
		{"too many files", installed, manyFiles, "too many test files"},
		{"outside the project", installed, `{"packages":["../outside.test.js"]}`, "outside"},
		{"bad filter", installed, `{"run":"("}`, "invalid filter expression"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := scriptAdapter{}.TestCommand(idetesting.Request{Root: tc.root, WorkingDirectory: tc.root, LanguageOptions: []byte(tc.options)})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
	broken := testProject(t, `{`, true)
	if _, _, err := (scriptAdapter{}).TestCommand(idetesting.Request{Root: broken, WorkingDirectory: broken}); err == nil {
		t.Fatal("a broken manifest must fail")
	}
}

func TestTestCommandBuildsThePackageManagerCommand(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	root := testProject(t, `{"name":"app","devDependencies":{"vitest":"^2.0.0"}}`, true)
	request := idetesting.Request{Root: root, WorkingDirectory: root, Environment: []string{"A=1"}, LanguageOptions: []byte(`{"run":"adds"}`)}
	if _, _, err := (scriptAdapter{}).TestCommand(request); err == nil || !strings.Contains(err.Error(), "npm was not found") {
		t.Fatalf("missing package manager: %v", err)
	}
	npm := fakeBinary(t, bin, "npm")
	spec, parser, err := scriptAdapter{}.TestCommand(request)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Executable != npm || !reflect.DeepEqual(spec.Environment, []string{"A=1", "CI=1"}) || !spec.QuietStdout {
		t.Fatalf("spec = %+v", spec)
	}
	joined := strings.Join(spec.Arguments, " ")
	if !strings.HasPrefix(joined, "exec -- vitest run --reporter=json --outputFile=node_modules/.adomnia-") || !strings.HasSuffix(joined, "-t adds") {
		t.Fatalf("arguments = %q", joined)
	}
	report := parser.(*reportParser)
	if report.file == "" || filepath.Dir(report.file) != filepath.Join(root, "node_modules") {
		t.Fatalf("the vitest report must live in node_modules: %q", report.file)
	}
	if _, ok := report.Parse(nil); ok {
		t.Fatal("the report parser works on whole batches only")
	}
}

func TestTestArgumentsForEveryPackageManager(t *testing.T) {
	cases := []struct {
		manager, framework, want string
	}{
		{Bun, "vitest", "x vitest run --reporter=json -t name"},
		{Yarn, "jest", "exec jest --json --ci -t name"},
	}
	for _, tc := range cases {
		got := strings.Join(testArguments(Info{PackageManager: tc.manager, TestFramework: tc.framework}, TestOptions{Run: "name"}, ""), " ")
		if got != tc.want {
			t.Errorf("%s %s = %q, want %q", tc.manager, tc.framework, got, tc.want)
		}
	}
}

func TestReportParserFileAndBufferEdgeCases(t *testing.T) {
	root := t.TempDir()
	missing := &reportParser{root: root, file: filepath.Join(root, "missing.json")}
	if events := missing.ParseAll([]byte("JSON report written to x")); events != nil || missing.done {
		t.Fatal("a missing report file produces nothing")
	}
	invalid := filepath.Join(root, "invalid.json")
	writeFile(t, invalid, "{not json")
	if events := (&reportParser{root: root, file: invalid}).ParseAll([]byte("JSON report written to x")); events != nil {
		t.Fatal("an invalid report file produces nothing")
	}
	// Una riga oltre il limite chiude il parser senza eventi.
	huge := &reportParser{root: root}
	huge.buffer = make([]byte, maxReportBytes)
	if events := huge.ParseAll([]byte("{")); events != nil || !huge.done {
		t.Fatal("an oversized report must stop the parser")
	}
	if events := huge.ParseAll([]byte("{}")); events != nil {
		t.Fatal("a finished parser ignores further lines")
	}
}

func TestFailureLocationSkipsDependencies(t *testing.T) {
	root := t.TempDir()
	stack := "at x (" + filepath.ToSlash(filepath.Join(root, "node_modules", "lib", "a.js")) + ":3:1)\n" +
		"at y (" + filepath.ToSlash(filepath.Join(root, "src", "sum.test.ts")) + ":12:5)"
	location, ok := failureLocation(root, stack)
	if !ok || location.Line != 12 || location.RelativePath != "src/sum.test.ts" {
		t.Fatalf("location = %+v %v", location, ok)
	}
	if _, ok := failureLocation(root, "no stack here"); ok {
		t.Fatal("text without a location has none")
	}
	outside := filepath.Join(filepath.Dir(root), "elsewhere.js")
	if got := relativeSlash(root, outside); got != filepath.ToSlash(outside) {
		t.Fatalf("a path outside the root stays absolute: %q", got)
	}
}

func TestNodeTestCommandEdgeCases(t *testing.T) {
	root := testProject(t, `{"name":"app","scripts":{"test":"node --test"}}`, false)
	t.Setenv("PATH", t.TempDir())
	if _, _, err := (scriptAdapter{}).TestCommand(idetesting.Request{Root: root, WorkingDirectory: root}); err == nil || !strings.Contains(err.Error(), "node was not found") {
		t.Fatalf("missing node: %v", err)
	}
	got := nodeTestArguments(TestOptions{Run: "adds", Packages: []string{"a.test.js"}}, "file:///r.mjs")
	if strings.Join(got, " ") != "--test --test-reporter=file:///r.mjs --test-name-pattern=adds a.test.js" {
		t.Fatalf("arguments = %q", got)
	}
	if _, ok := (&nodeReportParser{}).Parse(nil); ok {
		t.Fatal("the node parser works on whole batches only")
	}
	parser := &nodeReportParser{root: root}
	for _, line := range []string{"noise", nodeRecordPrefix + "{", nodeRecordPrefix + `{"file":""}`, nodeRecordPrefix + `{"file":"a.js","status":"pass"}`} {
		if events := parser.ParseAll([]byte(line)); events != nil {
			t.Errorf("%q produced %v", line, events)
		}
	}
	if events := parser.Finish(); len(events) != 1 || events[0].Action != "pass" {
		t.Fatalf("finish = %+v", events)
	}
	if events := parser.Finish(); events != nil {
		t.Fatal("finish runs once")
	}
}

func TestNodeReporterURLNeedsACacheFolder(t *testing.T) {
	for _, name := range []string{"XDG_CACHE_HOME", "HOME", "LocalAppData", "LOCALAPPDATA"} {
		t.Setenv(name, "")
	}
	if _, err := nodeReporterURL(); err == nil || !strings.Contains(err.Error(), "cache folder") {
		t.Fatalf("err = %v", err)
	}
}

func TestDebugAdapterRefusesIncompleteOptions(t *testing.T) {
	root, node, adapter := debugFixture(t)
	missingNode := filepath.Join(root, "no-node")
	cases := []struct {
		name, options, want string
	}{
		{"bad json", `{`, "valid JavaScript debug options"},
		{"missing adapter file", `{"kind":"script","adapter":` + quoteJSON(t, filepath.Join(root, "gone.js")) + `}`, "does not exist"},
		{"missing node", `{"kind":"script","node":` + quoteJSON(t, missingNode) + `,"adapter":` + quoteJSON(t, adapter) + `}`, "Node.js runtime does not exist"},
		{"no program", `{"kind":"script","node":` + quoteJSON(t, node) + `,"adapter":` + quoteJSON(t, adapter) + `}`, "choose the JavaScript"},
		{"no command", `{"kind":"command","node":` + quoteJSON(t, node) + `,"adapter":` + quoteJSON(t, adapter) + `}`, "choose the command"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ScriptLanguage().(dap.DebugAdapterProvider).DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte(tc.options)})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestDebugAdapterChildSessionAndErrors(t *testing.T) {
	root, node, adapter := debugFixture(t)
	lookPath = func(string) (string, error) { return node, nil }
	t.Cleanup(func() { lookPath = defaultLookPath })
	spec, err := ScriptLanguage().(dap.DebugAdapterProvider).DebugAdapter(dap.LaunchRequest{
		Root: root, WorkingDirectory: root,
		LanguageOptions: []byte(`{"kind":"command","runtimeExecutable":"node","adapter":` + quoteJSON(t, adapter) + `}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Executable != node || spec.Title != "Debug node" {
		t.Fatalf("spec = %+v", spec)
	}
	child, err := spec.ChildSession("attach", map[string]any{"__pendingTargetId": "1"})
	if err != nil {
		t.Fatal(err)
	}
	command, configuration := child.Launch("")
	if command != "attach" || configuration["type"] != "pwa-node" || configuration["__pendingTargetId"] != "1" || child.Address != spec.Address {
		t.Fatalf("child = %s %+v", command, configuration)
	}
	typed, _ := spec.ChildSession("launch", map[string]any{"type": "node"})
	if _, configuration := typed.Launch(""); configuration["type"] != "node" {
		t.Fatal("an explicit child type is kept")
	}
	if explained := spec.ExplainError(errors.New("could not connect")); !strings.Contains(explained.Error(), "js-debug did not accept") {
		t.Fatalf("connect error = %v", explained)
	}
	other := errors.New("boom")
	if !errors.Is(spec.ExplainError(other), other) {
		t.Fatal("other errors pass through")
	}
}

func dirVisit(path string, depth int, files ...string) project.DirectoryVisit {
	return project.DirectoryVisit{Path: path, Depth: depth, Files: files}
}
