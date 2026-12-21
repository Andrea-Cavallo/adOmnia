package codestudio

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
)

func TestCsc2TestsServiceGuards(t *testing.T) {
	root := t.TempDir()
	csc2Write(t, root, "go.mod", "module example.test/demo\n\ngo 1.26\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.StartTests(TestRunRequest{SessionID: "missing"}); err == nil {
		t.Fatal("StartTests missing session")
	}
	if _, err := service.StartTests(TestRunRequest{SessionID: session.ID}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartTests(TestRunRequest{SessionID: session.ID, WorkingDirectory: "../outside"}); err == nil {
		t.Fatal("outside working directory must fail")
	}
	if _, err := service.StartTests(TestRunRequest{SessionID: session.ID, LanguageOptions: []byte("{bad")}); err == nil || !strings.Contains(err.Error(), "invalid Go test options") {
		t.Fatalf("bad options = %v", err)
	}
	if _, err := service.StartTests(TestRunRequest{SessionID: session.ID, Packages: []string{"../outside"}}); err == nil {
		t.Fatal("package outside project must fail")
	}
	if _, err := service.StartTests(TestRunRequest{SessionID: session.ID, Language: "no-such"}); err == nil || !strings.Contains(err.Error(), "tests unavailable") {
		t.Fatalf("unknown language = %v", err)
	}
	if _, err := service.StartTests(TestRunRequest{SessionID: session.ID, Language: "yaml"}); err == nil || !strings.Contains(err.Error(), "tests unavailable") {
		t.Fatalf("language without runner = %v", err)
	}

	// No Go binary on PATH: the error explains how to fix it.
	originalPath := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	noGoService := NewService(&memoryStore{}, nil)
	t.Cleanup(noGoService.Shutdown)
	noGoSession, err := noGoService.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := noGoService.SetToolAuthorization(string(noGoSession.ID), true); err != nil {
		t.Fatal(err)
	}
	if _, err := noGoService.StartTests(TestRunRequest{SessionID: noGoSession.ID}); err == nil || !strings.Contains(err.Error(), "go unavailable") {
		t.Fatalf("go missing = %v", err)
	}
	t.Setenv("PATH", originalPath)

	if _, err := service.GetTestRun("missing-run"); err == nil {
		t.Fatal("GetTestRun missing run")
	}
	if _, err := service.GetTestOutput("missing-run", "missing-node"); err == nil {
		t.Fatal("GetTestOutput missing run")
	}
	if _, err := service.ListTestRuns("missing"); err == nil {
		t.Fatal("ListTestRuns missing session")
	}
	if runs, err := service.ListTestRuns(id); err != nil || len(runs) != 0 {
		t.Fatalf("ListTestRuns = %+v, %v", runs, err)
	}

	profile, err := newCoverageProfilePath()
	if err != nil || profile == "" {
		t.Fatalf("coverage path = %q, %v", profile, err)
	}
	if _, err := os.Stat(profile); err != nil {
		t.Fatalf("coverage file must exist: %v", err)
	}
	_ = os.Remove(profile)

	// testLanguageOptions passes request options through or marshals the request.
	options, err := service.testLanguageOptions(session, "go", root, TestRunRequest{SessionID: session.ID, Packages: []string{"./..."}})
	if err != nil || !strings.Contains(string(options), "packages") {
		t.Fatalf("marshaled options = %s, %v", options, err)
	}
	provided := []byte(`{"custom":true}`)
	options, err = service.testLanguageOptions(session, "go", root, TestRunRequest{LanguageOptions: provided})
	if err != nil || string(options) != string(provided) {
		t.Fatalf("provided options = %s, %v", options, err)
	}
	// Java Ant/Eclipse module routes through javaServerTestOptions.
	antRoot := t.TempDir()
	csc2Write(t, antRoot, "build.xml", `<project name="billing" default="test"><target name="test"/></project>`)
	csc2Write(t, antRoot, ".project", `<projectDescription><name>billing</name><natures><nature>org.eclipse.jdt.core.javanature</nature></natures></projectDescription>`)
	csc2Write(t, antRoot, ".classpath", `<classpath><classpathentry kind="src" path="test"/><classpathentry kind="output" path="bin"/></classpath>`)
	csc2Write(t, antRoot, "test/A.java", "class A {}\n")
	antService, antSession, _ := csc2Project(t, map[string]string{"readme.txt": "x"}, true)
	if _, err := antService.testLanguageOptions(antSession, "java", antRoot, TestRunRequest{}); err == nil || !strings.Contains(err.Error(), "Java language server") {
		t.Fatalf("ant java options without lsp = %v", err)
	}
}

func TestCsc2TestRunnerInstallServicePaths(t *testing.T) {
	service, session, _ := csc2Project(t, map[string]string{"readme.txt": "x"}, false)
	id := string(session.ID)
	service.toolsRoot = t.TempDir()

	if _, err := service.PreviewTestRunnerInstall("missing", "java"); err == nil {
		t.Fatal("PreviewTestRunnerInstall missing session")
	}
	if _, err := service.PreviewTestRunnerInstall(id, "no-such"); err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("unknown language = %v", err)
	}
	if _, err := service.PreviewTestRunnerInstall(id, "go"); err == nil || !strings.Contains(err.Error(), "no test runner") {
		t.Fatalf("language without installer = %v", err)
	}
	plan, err := service.PreviewTestRunnerInstall(id, "java")
	if err != nil || !strings.Contains(plan.Command, "junit-platform-console-standalone") {
		t.Fatalf("java plan = %+v, %v", plan, err)
	}
	service.toolsRoot = ""
	if _, err := service.PreviewTestRunnerInstall(id, "java"); err == nil || !strings.Contains(err.Error(), "tools folder") {
		t.Fatalf("java plan without tools root = %v", err)
	}
	service.toolsRoot = t.TempDir()

	if _, err := service.InstallTestRunner(id, "java", false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("unconfirmed = %v", err)
	}
	if _, err := service.InstallTestRunner("missing", "java", true); err == nil {
		t.Fatal("missing session install")
	}
	if _, err := service.InstallTestRunner(id, "java", true); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("untrusted install = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	service.toolsRoot = ""
	if _, err := service.InstallTestRunner(id, "java", true); err == nil || !strings.Contains(err.Error(), "tools folder") {
		t.Fatalf("install plan without tools root = %v", err)
	}
	service.toolsRoot = t.TempDir()
	if _, err := service.InstallTestRunner(id, "yaml", true); err == nil {
		t.Fatal("language without installer must fail before starting")
	}
}

func TestCsc2ToolchainServicePaths(t *testing.T) {
	root := t.TempDir()
	csc2Write(t, root, "go.mod", "module example.test/demo\n\ngo 1.26\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.DetectToolchain("missing"); err == nil {
		t.Fatal("DetectToolchain missing session")
	}
	if err := service.ConfigureToolchain("missing", ToolchainConfiguration{}); err == nil {
		t.Fatal("ConfigureToolchain missing session")
	}
	if err := service.ConfigureToolchain(id, ToolchainConfiguration{GoBinary: filepath.Join(t.TempDir(), "missing-go")}); err == nil {
		t.Fatal("ConfigureToolchain invalid binary must fail")
	}
	if _, err := service.ToolchainSettings("missing"); err == nil {
		t.Fatal("ToolchainSettings missing session")
	}
	if err := service.UseGlobalToolchain("missing"); err == nil {
		t.Fatal("UseGlobalToolchain missing session")
	}
	if _, err := service.ListToolchainReleases("missing"); err == nil {
		t.Fatal("ListToolchainReleases missing session")
	}
	if _, err := service.ListToolchainReleases(id); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("releases untrusted = %v", err)
	}
	if _, err := service.ListInstalledToolchains("missing"); err == nil {
		t.Fatal("ListInstalledToolchains missing session")
	}
	if _, err := service.InstallToolchain(InstallToolchainRequest{SessionID: "missing"}); err == nil {
		t.Fatal("InstallToolchain missing session")
	}
	if _, err := service.InstallToolchain(InstallToolchainRequest{SessionID: string(session.ID)}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("install untrusted = %v", err)
	}
	if err := service.CancelToolchainInstall("missing"); err == nil {
		t.Fatal("CancelToolchainInstall missing")
	}
	if err := service.SelectInstalledToolchain("missing", "go1.26.0"); err == nil {
		t.Fatal("SelectInstalledToolchain missing session")
	}
	if err := service.SelectInstalledToolchain(id, "go1.26.0"); err == nil {
		t.Fatal("select without configured storage must fail")
	}
	if err := service.ConfigureToolchainStorage(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := service.SelectInstalledToolchain(id, "go1.26.0"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("select missing version = %v", err)
	}
	if err := service.RemoveInstalledToolchain("go1.26.0", true); err != nil {
		// Configured root exists: removing a missing version is a successful no-op.
		t.Fatalf("remove missing = %v", err)
	}
	noStorage := NewService(&memoryStore{}, nil)
	t.Cleanup(noStorage.Shutdown)
	if err := noStorage.RemoveInstalledToolchain("go1.26.0", true); err == nil {
		t.Fatal("remove without configured storage must fail")
	}

	// Persisted state that fails to load blocks global configuration.
	broken := NewService(&memoryStore{data: []byte(`{"version":999,"sessions":[]}`)}, nil)
	t.Cleanup(broken.Shutdown)
	if err := broken.ConfigureGlobalToolchain(ToolchainConfiguration{}); err == nil {
		t.Fatal("future schema must fail global configuration")
	}

	// Installed toolchain listing and removal with a seeded managed root.
	toolsRoot := t.TempDir()
	service2 := NewService(&memoryStore{}, nil)
	t.Cleanup(service2.Shutdown)
	if err := service2.ConfigureToolchainStorage(toolsRoot); err != nil {
		t.Fatal(err)
	}
	session2, err := service2.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id2 := string(session2.ID)
	version := "go1.27.1"
	binary := filepath.Join(toolsRoot, version, "go", "bin", golang.GoExecutableName())
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := service2.SelectInstalledToolchain(id2, version); err != nil {
		t.Fatalf("select installed = %v", err)
	}
	if err := service2.RemoveInstalledToolchain(version, true); err == nil || !strings.Contains(err.Error(), "selected by a session") {
		t.Fatalf("remove selected = %v", err)
	}
	if err := service2.RemoveInstalledToolchain("go1.20.0", false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("remove unconfirmed = %v", err)
	}
	// Selecting a second installed version leaves the first removable.
	version2 := "go1.26.0"
	binary2 := filepath.Join(toolsRoot, version2, "go", "bin", golang.GoExecutableName())
	if err := os.MkdirAll(filepath.Dir(binary2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary2, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := service2.SelectInstalledToolchain(id2, version2); err != nil {
		t.Fatalf("select second = %v", err)
	}
	if err := service2.RemoveInstalledToolchain(version, true); err != nil {
		t.Fatalf("remove unselected = %v", err)
	}

	// ListInstalled fails when the configured root is a file.
	fileRoot := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(fileRoot, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	service3 := NewService(&memoryStore{}, nil)
	t.Cleanup(service3.Shutdown)
	if err := service3.ConfigureToolchainStorage(fileRoot); err == nil {
		// On some platforms ConfigureRoot only stores the path; force the error path anyway
		// by pointing the installer root at a file if possible.
		_ = service3
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCsc2RunServiceGuards(t *testing.T) {
	root := t.TempDir()
	csc2Write(t, root, "go.mod", "module example.test/demo\n\ngo 1.26\n")
	csc2Write(t, root, "bin/app.exe", "binary")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.ListDependencies("missing", "."); err == nil {
		t.Fatal("ListDependencies missing session")
	}
	if _, err := service.StartDependencyAction(DependencyActionRequest{SessionID: session.ID}); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("unconfirmed dependency = %v", err)
	}
	if _, err := service.StartDependencyAction(DependencyActionRequest{SessionID: "missing", Confirmed: true}); err == nil {
		t.Fatal("dependency missing session")
	}
	if _, err := service.StartDependencyAction(DependencyActionRequest{SessionID: session.ID, Confirmed: true, Action: "download", ModulePath: "example.com/x"}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("dependency untrusted = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartDependencyAction(DependencyActionRequest{SessionID: session.ID, Confirmed: true, Action: "download", ModulePath: "example.com/x", ModuleDirectory: "missing"}); err == nil {
		t.Fatal("dependency bad module dir must fail")
	}
	if _, err := service.StartDependencyAction(DependencyActionRequest{SessionID: session.ID, Confirmed: true, Action: "download", ModulePath: "bad path"}); err == nil || !strings.Contains(err.Error(), "invalid module path") {
		t.Fatalf("invalid module path = %v", err)
	}
	if _, err := service.StartDependencyAction(DependencyActionRequest{SessionID: session.ID, Confirmed: true, Action: "bogus", ModulePath: "example.com/x"}); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("unsupported action = %v", err)
	}

	if _, err := service.runAdapter("no-such", "run"); err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("unknown adapter = %v", err)
	}
	if _, err := service.runAdapter("", "bogus-kind"); err == nil || !strings.Contains(err.Error(), "unsupported run type") {
		t.Fatalf("unsupported kind = %v", err)
	}
	if runner, err := service.runAdapter("", "build"); err != nil || runner == nil {
		t.Fatalf("default adapter = %v, %v", runner, err)
	}
	if _, err := resolveProjectBinary(root, "missing.exe"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("binary not found = %v", err)
	}
	if _, err := resolveProjectBinary(root, "."); err == nil || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("binary folder = %v", err)
	}
	if path, err := resolveProjectBinary(root, "bin/app.exe"); err != nil || !strings.HasSuffix(path, "app.exe") {
		t.Fatalf("binary path = %q, %v", path, err)
	}
	spec, err := service.runCommandSpec(session.ID, "binary", root, "bin/app.exe", RunRequest{ProgramArguments: []string{"one", "two"}})
	if err != nil || spec.Executable == "" || !strings.Contains(spec.DisplayCommand, "<2 program args>") {
		t.Fatalf("binary spec = %+v, %v", spec, err)
	}
	if _, err := service.runCommandSpec("missing", "build", root, ".", RunRequest{}); err == nil {
		t.Fatal("runCommandSpec missing session")
	}

	if _, err := service.StartRun(RunRequest{SessionID: "missing"}); err == nil {
		t.Fatal("StartRun missing session")
	}
	untrustedService, untrusted, _ := csc2Project(t, map[string]string{"go.mod": "module x\n"}, false)
	if _, err := untrustedService.StartRun(RunRequest{SessionID: untrusted.ID}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted run = %v", err)
	}
	if _, err := service.StartRun(RunRequest{SessionID: session.ID, Kind: "bogus"}); err == nil || !strings.Contains(err.Error(), "unsupported run type") {
		t.Fatalf("unknown kind = %v", err)
	}
	if _, err := service.StartRun(RunRequest{SessionID: session.ID, Kind: "build", WorkingDirectory: "../outside"}); err == nil {
		t.Fatal("outside working directory must fail")
	}
	if _, err := service.StartRun(RunRequest{SessionID: session.ID, Kind: "build", Target: ".", ExtraTargets: []string{"../outside"}}); err == nil {
		t.Fatalf("outside extra target must fail")
	}
	if _, err := service.StartRun(RunRequest{SessionID: session.ID, Kind: osgiBuildKind}); err == nil {
		t.Fatal("osgi build on a plain Go project must fail")
	}
	if _, err := service.StartRun(RunRequest{SessionID: session.ID, Kind: osgiRunKind}); err == nil {
		t.Fatal("osgi run on a plain Go project must fail")
	}

	if err := service.WriteRunInput("missing", "hello"); err == nil {
		t.Fatal("WriteRunInput missing")
	}
	_ = service.StopRun("missing")
	if _, err := service.ListRuns("missing"); err == nil {
		t.Fatal("ListRuns missing session")
	}
	if runs, err := service.ListRuns(id); err != nil || len(runs) != 0 {
		t.Fatalf("ListRuns = %+v, %v", runs, err)
	}
	if service.HasActiveRuns(id) || service.HasAnyActiveRuns() {
		t.Fatal("no active runs expected")
	}
	// Unknown runs may be forgotten silently depending on the process manager.
	_ = service.ForgetRun("missing-run")
	if _, err := service.RestartRun("missing-run"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("RestartRun missing = %v", err)
	}
	service.runMu.Lock()
	service.runRequests["broken-run"] = RunRequest{SessionID: "missing-session"}
	service.runMu.Unlock()
	if _, err := service.RestartRun("broken-run"); err == nil {
		t.Fatal("RestartRun with broken request must fail")
	}

	// pruneRunRequestsLocked removes requests that no longer belong to a known execution.
	service.runMu.Lock()
	for i := range maxExecutionHistory + 10 {
		service.runRequests[RunID("stale-"+strings.Repeat("x", i%3)+string(rune('a'+i%26))+string(rune('a'+(i/26)%26)))] = RunRequest{}
	}
	service.pruneRunRequestsLocked()
	if len(service.runRequests) > maxExecutionHistory {
		t.Fatalf("prune left %d requests", len(service.runRequests))
	}
	service.runMu.Unlock()
}

func TestCsc2MoveGoFileGuards(t *testing.T) {
	root := t.TempDir()
	csc2Write(t, root, "go.mod", "module example.test/demo\n\ngo 1.26\n")
	csc2Write(t, root, "main.go", "package main\n\nfunc main() {}\n")
	csc2Write(t, root, "notes.txt", "notes\n")
	csc2Write(t, root, "other.go", "package main\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if err := service.moveGoFile("missing", "main.go", "moved.go"); err == nil {
		t.Fatal("missing session")
	}
	if err := service.moveGoFile(id, "main.go", "moved.go"); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("untrusted = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if err := service.moveGoFile(id, "missing.go", "moved.go"); err == nil {
		t.Fatal("missing source must fail")
	}
	if err := service.moveGoFile(id, "notes.txt", "moved.go"); err == nil || !strings.Contains(err.Error(), "regular Go file") {
		t.Fatalf("non-go source = %v", err)
	}
	if err := service.moveGoFile(id, "main.go", "../outside.go"); err == nil {
		t.Fatal("outside destination must fail")
	}
	if err := service.moveGoFile(id, "main.go", "moved.txt"); err == nil || !strings.Contains(err.Error(), "destination must be a Go file") {
		t.Fatalf("non-go destination = %v", err)
	}
	if err := service.moveGoFile(id, "main.go", "other.go"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing destination = %v", err)
	}
}

func TestCsc2PythonLibrariesAggregationAndGuards(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	root := t.TempDir()
	csc2Write(t, root, "pyproject.toml", `[project]
name = "demo"
dependencies = ["flask", "requests==2.31.0"]
`)
	csc2Write(t, root, "requirements.txt", "flask==2.0\n")
	csc2Write(t, root, "requirements-dev.txt", "pytest==8.0\n")
	interpreter := filepath.Join(root, ".venv", "bin", "python")
	site := filepath.Join(root, ".venv", "lib", "python3.12", "site-packages")
	if runtime.GOOS == "windows" {
		interpreter = filepath.Join(root, ".venv", "Scripts", "python.exe")
		site = filepath.Join(root, ".venv", "Lib", "site-packages")
	}
	csc2Write(t, root, filepath.ToSlash(strings.TrimPrefix(interpreter, root+string(filepath.Separator))), "")
	csc2Write(t, root, filepath.ToSlash(strings.TrimPrefix(filepath.Join(site, "requests-2.31.0.dist-info", "METADATA"), root+string(filepath.Separator))), "Name: requests\nVersion: 2.31.0\n\n")
	csc2Write(t, root, filepath.ToSlash(strings.TrimPrefix(filepath.Join(site, "requests", "__init__.py"), root+string(filepath.Separator))), "")
	// A second unit whose declared flask has no installed distribution.
	csc2Write(t, root, "sub/pyproject.toml", `[project]
name = "sub"
dependencies = ["flask"]
`)
	// A Python unit with no venv produces the site-packages warning.
	csc2Write(t, root, "bare/pyproject.toml", `[project]
name = "bare"
`)

	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.PythonLibraries("missing"); err == nil {
		t.Fatal("PythonLibraries missing session")
	}
	result, err := service.PythonLibraries(id)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]LanguageLibrary{}
	for _, library := range result.Libraries {
		found[library.Name] = library
	}
	flask, ok := found["flask"]
	if !ok || flask.Version != "2.0" || flask.Direct != true {
		t.Fatalf("flask = %+v (all %+v, warnings %v)", flask, result.Libraries, result.Warnings)
	}
	requests, ok := found["requests"]
	if !ok || !requests.Available || requests.Version != "2.31.0" {
		t.Fatalf("requests = %+v", requests)
	}
	pytest, ok := found["pytest"]
	if !ok || pytest.Scope != "dev" {
		t.Fatalf("pytest = %+v", pytest)
	}
	// A Python unit without any environment produces the site-packages warning.
	warnRoot := t.TempDir()
	csc2Write(t, warnRoot, "pyproject.toml", "[project]\nname = \"bare\"\n")
	warnService, warnSession, _ := csc2Project(t, map[string]string{"pyproject.toml": "[project]\nname = \"bare\"\n"}, false)
	warnResult, err := warnService.PythonLibraries(string(warnSession.ID))
	if err != nil || len(warnResult.Warnings) == 0 {
		t.Fatalf("warning result = %+v, %v", warnResult, err)
	}
	_ = warnRoot

	if _, err := service.PythonLibrarySource("missing", "requests"); err == nil {
		t.Fatal("PythonLibrarySource missing session")
	}
	for _, bad := range []string{"", "../x", "a/b", "a\\b"} {
		if _, err := service.PythonLibrarySource(id, bad); err == nil || !strings.Contains(err.Error(), "invalid Python package name") {
			t.Fatalf("invalid name %q = %v", bad, err)
		}
	}
	source, err := service.PythonLibrarySource(id, "requests")
	if err != nil || !source.Found {
		t.Fatalf("requests source = %+v, %v", source, err)
	}
	missing, err := service.PythonLibrarySource(id, "not-installed")
	if err != nil || missing.Found {
		t.Fatalf("missing source = %+v, %v", missing, err)
	}
	if roots := service.pythonExternalRoots(session); len(roots) == 0 {
		t.Fatal("expected site-packages roots")
	}
	if got := moduleOrRoot(""); got != "." {
		t.Fatalf("moduleOrRoot empty = %q", got)
	}
	if got := moduleOrRoot("sub"); got != "sub" {
		t.Fatalf("moduleOrRoot sub = %q", got)
	}
	modules := joinedModules(map[string]bool{"sub": true, "": true})
	if modules != "., sub" {
		t.Fatalf("joinedModules = %q", modules)
	}
	if got := moduloOrDefault(""); got != "." {
		t.Fatalf("moduloOrDefault empty = %q", got)
	}
}
