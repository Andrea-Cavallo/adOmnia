package declared

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

//nolint:gocyclo // linear list of independent assertions
func TestCov2DotnetOptionsSchemasAndHelpers(t *testing.T) {
	csharp := rowAdapter(t, "csharp")
	schema := csharp.(run.SchemaProvider).RunSchema(KindDotnet)
	if len(schema.Fields) != 1 || schema.Fields[0].Key != "project" {
		t.Fatalf("dotnet schema = %+v", schema)
	}
	if other := csharp.(run.SchemaProvider).RunSchema("other"); len(other.Fields) != 0 {
		t.Fatalf("other kind schema = %+v", other)
	}
	if _, err := dotnetOptions("other", nil); err == nil {
		t.Fatal("unsupported kind must fail")
	}
	if _, err := dotnetOptions(KindDotnet, []byte("{bad")); err == nil {
		t.Fatal("invalid JSON must fail")
	}
	for _, bad := range []string{`{"project":"-x"}`, `{"project":"a\nb"}`, `{"project":"a\u0000b"}`} {
		if _, err := dotnetOptions(KindDotnet, []byte(bad)); err == nil {
			t.Errorf("%s must fail", bad)
		}
	}
	options, err := dotnetOptions(KindDotnet, []byte(`{"project":" App.csproj "}`))
	if err != nil || options.Project != "App.csproj" {
		t.Fatalf("options = %+v %v", options, err)
	}
	if options, err := dotnetOptions(KindDotnet, nil); err != nil || options.Project != "" {
		t.Fatalf("empty options = %+v %v", options, err)
	}
	validator := csharp.(run.ConfigValidator)
	if err := validator.ValidateRunConfiguration(run.Configuration{Kind: KindDotnet, LanguageOptions: []byte(`{"project":"App.csproj"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := validator.ValidateRunConfiguration(run.Configuration{Kind: "other"}); err == nil {
		t.Fatal("wrong kind must fail validation")
	}

	// CommandSpec without project and with arguments; missing dotnet explained.
	t.Cleanup(func() { lookPath, runDotnetBuild = defaultLookPath, defaultRunDotnetBuild })
	lookPath = func(name string) (string, error) { return "/bin/" + name, nil }
	runner := csharp.(run.Runner)
	root := t.TempDir()
	spec, err := runner.CommandSpec(run.Request{Kind: KindDotnet, Root: root, WorkingDirectory: root, ProgramArguments: []string{"a"}})
	if err != nil || strings.Join(spec.Arguments, " ") != "run -- a" {
		t.Fatalf("spec = %+v %v", spec, err)
	}
	lookPath = func(string) (string, error) { return "", errors.New("missing") }
	if _, err := runner.CommandSpec(run.Request{Kind: KindDotnet, Root: root, WorkingDirectory: root}); err == nil || !strings.Contains(err.Error(), "dotnet is not on PATH") {
		t.Fatalf("missing dotnet error = %v", err)
	}

	// projectFile: zero, one, chosen, multiple candidates.
	d := dotnetAdapter{adapter{definition{id: "csharp", name: "C#", manifests: []string{"*.sln", "*.csproj"}}}}
	if _, err := d.projectFile(root, root, ""); err == nil || !strings.Contains(err.Error(), "0 project files") {
		t.Fatalf("no project error = %v", err)
	}
	csproj := filepath.Join(root, "App.csproj")
	writeProjectFile(t, root, "App.csproj", "<Project/>")
	if got, err := d.projectFile(root, root, ""); err != nil || filepath.Base(got) != "App.csproj" {
		t.Fatalf("one project = %q %v", got, err)
	}
	if got, err := d.projectFile(root, root, "App.csproj"); err != nil || filepath.Base(got) != "App.csproj" {
		t.Fatalf("chosen = %q %v", got, err)
	}
	writeProjectFile(t, root, "Other.csproj", "<Project/>")
	if _, err := d.projectFile(root, root, ""); err == nil || !strings.Contains(err.Error(), "2 project files") {
		t.Fatalf("two projects error = %v", err)
	}

	// assemblyOf: relative dll, absolute dll, newest fallback, missing dll.
	writeProjectFile(t, root, "bin/Debug/net8.0/App.dll", "x")
	out, err := assemblyOf(root, csproj, []byte("Build succeeded.\nbin/Debug/net8.0/App.dll\n"))
	if err != nil || filepath.Base(out) != "App.dll" {
		t.Fatalf("relative assembly = %q %v", out, err)
	}
	absDll := filepath.Join(root, "bin", "Debug", "net8.0", "App.dll")
	if out, err := assemblyOf(root, csproj, []byte(absDll+"\n")); err != nil || filepath.Base(out) != "App.dll" {
		t.Fatalf("absolute assembly = %q %v", out, err)
	}
	if out, err := assemblyOf(root, csproj, []byte("no path here\n")); err != nil || filepath.Base(out) != "App.dll" {
		t.Fatalf("fallback assembly = %q %v", out, err)
	}
	emptyRoot := t.TempDir()
	emptyProj := filepath.Join(emptyRoot, "Nope.csproj")
	writeProjectFile(t, emptyRoot, "Nope.csproj", "<Project/>")
	if _, err := assemblyOf(emptyRoot, emptyProj, []byte("Build succeeded.\n")); err == nil {
		t.Fatal("missing assembly must fail")
	}

	if env := buildEnvironment(nil); len(env) == 0 {
		t.Fatal("empty environment falls back to os.Environ")
	}
	if env := buildEnvironment([]string{"A=1"}); len(env) != 1 || env[0] != "A=1" {
		t.Fatalf("environment = %v", env)
	}
	if got := lastLines("a\nb\nc\nd", 2); got != "c\nd" {
		t.Fatalf("lastLines = %q", got)
	}
	if got := lastLines("only", 5); got != "only" {
		t.Fatalf("lastLines short = %q", got)
	}
	// defaultRunDotnetBuild failure path with a missing executable.
	if _, err := defaultRunDotnetBuild(filepath.Join(t.TempDir(), "missing-dotnet"), root, csproj, nil); err == nil || !strings.Contains(err.Error(), "dotnet build failed") {
		t.Fatalf("defaultRunDotnetBuild error = %v", err)
	}

	// DebugAdapter error branches before launching anything.
	debugger := csharp.(dap.DebugAdapterProvider)
	if _, err := debugger.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte("{bad")}); err == nil {
		t.Fatal("invalid options must fail")
	}
	if _, err := debugger.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"program":"-x"}`)}); err == nil {
		t.Fatal("program starting with dash must fail")
	}
	if _, err := debugger.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"program":"../outside.csproj"}`)}); err == nil {
		t.Fatal("outside project must fail")
	}
}

func TestCov2DotnetSDKAndMissingMessage(t *testing.T) {
	root := t.TempDir()
	if sdk := dotnetSDK(root); sdk.Requested != "" || sdk.GlobalJSON != "" {
		t.Fatalf("no global.json = %+v", sdk)
	}
	writeProjectFile(t, root, "global.json", "{bad")
	if sdk := dotnetSDK(root); sdk.Requested != "" || sdk.GlobalJSON == "" {
		t.Fatalf("malformed global.json = %+v", sdk)
	}
	writeProjectFile(t, root, "global.json", `{"sdk":{}}`)
	if sdk := dotnetSDK(root); sdk.Requested != "" || sdk.GlobalJSON == "" {
		t.Fatalf("global.json without version = %+v", sdk)
	}
	message := dotnetMissingMessage("run", "C#", root)
	if !strings.Contains(message, "install the .NET SDK to run C# projects") {
		t.Fatalf("missing message = %q", message)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCov2NativeRunDebugAndResolveProgram(t *testing.T) {
	cpp := rowAdapter(t, "cpp")
	if kinds := cpp.(run.Runner).RunKinds(); len(kinds) != 2 || kinds[0] != KindExecutable || kinds[1] != KindBuildRun {
		t.Fatalf("cpp kinds = %v", kinds)
	}
	swift := rowAdapter(t, "swift")
	if kinds := swift.(run.Runner).RunKinds(); len(kinds) != 1 || kinds[0] != KindExecutable {
		t.Fatalf("swift kinds = %v", kinds)
	}
	if schema := cpp.(run.SchemaProvider).RunSchema(KindBuildRun); len(schema.Fields) != 1 || schema.Fields[0].Key != "source" {
		t.Fatalf("buildrun schema = %+v", schema)
	}
	if schema := cpp.(run.SchemaProvider).RunSchema(KindExecutable); len(schema.Fields) != 1 || schema.Fields[0].Key != "program" {
		t.Fatalf("exec schema = %+v", schema)
	}
	if schema := cpp.(run.SchemaProvider).RunSchema("other"); len(schema.Fields) != 0 {
		t.Fatalf("other schema = %+v", schema)
	}
	if _, err := nativeOptions("other", nil); err == nil {
		t.Fatal("unsupported kind must fail")
	}
	if _, err := nativeOptions(KindExecutable, []byte("{bad")); err == nil {
		t.Fatal("invalid JSON must fail")
	}
	for _, bad := range []string{`{"program":""}`, `{"program":"-x"}`, `{"program":"a\rb"}`, `{"program":"a\u0000b"}`} {
		if _, err := nativeOptions(KindExecutable, []byte(bad)); err == nil {
			t.Errorf("%s must fail", bad)
		}
	}
	if opts, err := nativeOptions(KindExecutable, []byte(`{"program":" app "}`)); err != nil || opts.Program != "app" {
		t.Fatalf("native options = %+v %v", opts, err)
	}
	validator := cpp.(run.ConfigValidator)
	if err := validator.ValidateRunConfiguration(run.Configuration{Kind: KindExecutable, LanguageOptions: []byte(`{"program":"app"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := validator.ValidateRunConfiguration(run.Configuration{Kind: KindBuildRun, LanguageOptions: []byte(`{}`)}); err == nil {
		t.Fatal("buildrun without source must fail validation")
	}

	root := t.TempDir()
	writeProjectFile(t, root, "build/app", "bin")
	writeProjectFile(t, root, "src/main.cpp", "int main(){return 0;}\n")
	writeProjectFile(t, root, "src/helper.cpp", "int f(){return 1;}\n")
	outside := filepath.Join(t.TempDir(), "evil")
	writeProjectFile(t, filepath.Dir(outside), "evil", "bin")
	t.Cleanup(func() { lookPath = defaultLookPath })
	lookPath = func(name string) (string, error) { return "/bin/" + name, nil }
	runner := cpp.(run.Runner)
	spec, err := runner.CommandSpec(run.Request{Kind: KindExecutable, Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"program":"build/app"}`), ProgramArguments: []string{"x"}})
	if err != nil || len(spec.Arguments) != 1 || spec.Arguments[0] != "x" {
		t.Fatalf("run spec = %+v %v", spec, err)
	}
	if _, err := runner.CommandSpec(run.Request{Kind: KindExecutable, Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"program":"` + filepath.ToSlash(outside) + `"}`)}); err == nil {
		t.Fatal("outside program must fail")
	}
	if _, err := runner.CommandSpec(run.Request{Kind: KindBuildRun, Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{}`)}); err == nil {
		t.Fatal("buildrun without source must fail")
	}
	spec, err = runner.CommandSpec(run.Request{Kind: KindBuildRun, Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"source":"src/main.cpp"}`)})
	if err != nil || spec.Executable != "/bin/make" {
		t.Fatalf("buildrun spec = %+v %v", spec, err)
	}
	if len(spec.Arguments) != 3 || spec.Arguments[0] != "-f" {
		t.Fatalf("buildrun args = %v", spec.Arguments)
	}
	if spec.DisplayCommand == "" || !strings.Contains(spec.DisplayCommand, "clang++") {
		t.Fatalf("display = %q", spec.DisplayCommand)
	}
	// Compiler missing, make missing.
	lookPath = func(name string) (string, error) {
		if name == "make" {
			return "", errors.New("no make")
		}
		return "/bin/" + name, nil
	}
	if _, err := runner.CommandSpec(run.Request{Kind: KindBuildRun, Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"source":"src/main.cpp"}`)}); err == nil || !strings.Contains(err.Error(), "make is not on PATH") {
		t.Fatalf("no make error = %v", err)
	}
	lookPath = func(string) (string, error) { return "", errors.New("missing") }
	if _, err := runner.CommandSpec(run.Request{Kind: KindBuildRun, Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"source":"src/main.cpp"}`)}); err == nil || !strings.Contains(err.Error(), "clang++") {
		t.Fatalf("no compiler error = %v", err)
	}

	// DebugAdapter branches.
	debugger := cpp.(dap.DebugAdapterProvider)
	if _, err := debugger.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte("{bad")}); err == nil {
		t.Fatal("invalid options must fail")
	}
	if _, err := debugger.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"program":"build/missing"}`)}); err == nil {
		t.Fatal("missing program must fail")
	}
	dbgSpec, err := debugger.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"program":"build/app","adapter":"/tools/codelldb","programArguments":["-v"]}`)})
	if err != nil || dbgSpec.Transport != dap.TCPListen || !strings.HasPrefix(dbgSpec.Address, "127.0.0.1:") {
		t.Fatalf("codelldb spec = %+v %v", dbgSpec, err)
	}
	if _, launch := dbgSpec.Launch(""); launch["type"] != "lldb" {
		t.Fatalf("launch = %+v", launch)
	}
	if dbgSpec.ExplainError(errors.New("boom")) == nil {
		t.Fatal("ExplainError must wrap")
	}

	// resolveProgram error paths.
	if _, err := resolveProgram(filepath.Join(t.TempDir(), "missing-root"), root, "build/app"); err == nil {
		t.Fatal("missing root must fail")
	}
	if _, err := resolveProgram(root, root, "build/missing"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("missing file error = %v", err)
	}
	if _, err := resolveProgram(root, root, "build"); err == nil || !strings.Contains(err.Error(), "not a folder") && !strings.Contains(err.Error(), "select a file") {
		t.Fatalf("folder error = %v", err)
	}
	if _, err := resolveProgram(root, root, "../evil"); err == nil {
		t.Fatal("relative escape must fail")
	}

	// lldbDAP missing / success and callbacks.
	lookPath = func(string) (string, error) { return "", errors.New("missing") }
	if _, err := lldbDAP("cpp", "/bin/app", nil, dap.LaunchRequest{Root: root}); err == nil || !strings.Contains(err.Error(), "no debugger found") {
		t.Fatalf("lldb missing error = %v", err)
	}
	lookPath = func(name string) (string, error) { return "/llvm/" + name, nil }
	lldbSpec, err := lldbDAP("cpp", "/bin/app", []string{"-v"}, dap.LaunchRequest{Root: root, WorkingDirectory: root})
	if err != nil || lldbSpec.Executable != "/llvm/lldb-dap" || lldbSpec.Transport != dap.Stdio {
		t.Fatalf("lldb spec = %+v %v", lldbSpec, err)
	}
	if _, launch := lldbSpec.Launch(""); launch["program"] != "/bin/app" {
		t.Fatalf("lldb launch = %+v", launch)
	}
	if lldbSpec.ExplainError(errors.New("x")) == nil {
		t.Fatal("lldb ExplainError must wrap")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCov2ScriptAdapterOptionsDebugAndInstall(t *testing.T) {
	base := adapter{definition{id: "fake", name: "Fake", interpreters: []server{{"fake", []string{"--run"}}, {"fake2", nil}}}}
	script := scriptAdapter{base}
	if kinds := script.RunKinds(); len(kinds) != 1 || kinds[0] != KindScript {
		t.Fatalf("kinds = %v", kinds)
	}
	if schema := script.RunSchema(KindScript); len(schema.Fields) != 1 || schema.Fields[0].Key != "script" {
		t.Fatalf("schema = %+v", schema)
	}
	if schema := script.RunSchema("other"); len(schema.Fields) != 0 {
		t.Fatalf("other schema = %+v", schema)
	}
	if _, err := scriptOptions("other", nil); err == nil {
		t.Fatal("wrong kind must fail")
	}
	if _, err := scriptOptions(KindScript, []byte("{bad")); err == nil {
		t.Fatal("invalid JSON must fail")
	}
	for _, bad := range []string{`{}`, `{"script":"-x"}`, `{"script":"a\nb"}`, `{"script":"a\u0000b"}`} {
		if _, err := scriptOptions(KindScript, []byte(bad)); err == nil {
			t.Errorf("%s must fail", bad)
		}
	}
	if opts, err := scriptOptions(KindScript, []byte(`{"script":" a.py "}`)); err != nil || opts.Script != "a.py" {
		t.Fatalf("options = %+v %v", opts, err)
	}
	if err := script.ValidateRunConfiguration(run.Configuration{Kind: KindScript, LanguageOptions: []byte(`{"script":"a.py"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := script.ValidateRunConfiguration(run.Configuration{Kind: "other"}); err == nil {
		t.Fatal("wrong kind validation must fail")
	}
	if script.debuggerHint() != "no debug adapter is known for this language" {
		t.Fatalf("hint = %q", script.debuggerHint())
	}
	if _, err := script.DebuggerInstallPlan(""); err == nil {
		t.Fatal("no debugger install plan must fail")
	}
	if _, err := script.DebugAdapter(dap.LaunchRequest{}); err == nil || !strings.Contains(err.Error(), "cannot be debugged") {
		t.Fatalf("no debugger error = %v", err)
	}

	root := t.TempDir()
	writeProjectFile(t, root, "run.fake", "print")
	t.Cleanup(func() { lookPath = defaultLookPath })
	// First interpreter missing, second found.
	lookPath = func(name string) (string, error) {
		if name == "fake2" {
			return "/bin/fake2", nil
		}
		return "", errors.New("missing")
	}
	spec, err := script.CommandSpec(run.Request{Kind: KindScript, Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"script":"run.fake"}`), ProgramArguments: []string{"x"}})
	if err != nil || spec.Executable != "/bin/fake2" || len(spec.Arguments) != 2 || spec.Arguments[1] != "x" {
		t.Fatalf("fallback interpreter = %+v %v", spec, err)
	}
	lookPath = func(string) (string, error) { return "", errors.New("missing") }
	if _, err := script.CommandSpec(run.Request{Kind: KindScript, Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"script":"run.fake"}`)}); err == nil || !strings.Contains(err.Error(), "is not on PATH") {
		t.Fatalf("no interpreter error = %v", err)
	}

	// DebugAdapter with an installable debugger.
	hintDbg := &debugger{command: "adapter", args: []string{"--stdio"}, dapType: "fake", hint: "install it",
		install: func(toolsRoot string) (lsp.InstallPlan, error) { return lsp.InstallPlan{Task: "install"}, nil }}
	withDbg := scriptAdapter{adapter{definition{id: "fake", name: "Fake", debugger: hintDbg, interpreters: []server{{"fake", nil}}}}}
	if hintDbg.hint == "" {
		t.Fatal("unreachable")
	}
	if plan, err := withDbg.DebuggerInstallPlan("tools"); err != nil || plan.Task != "install" {
		t.Fatalf("install plan = %+v %v", plan, err)
	}
	if _, err := withDbg.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte("{bad")}); err == nil {
		t.Fatal("invalid debug options must fail")
	}
	for _, options := range []string{`{}`, `{"program":"-x"}`} {
		if _, err := withDbg.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte(options)}); err == nil {
			t.Fatalf("%s must fail", options)
		}
	}
	if _, err := withDbg.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"program":"missing.fake"}`)}); err == nil {
		t.Fatal("missing script must fail")
	}
	// Adapter missing on PATH.
	lookPath = func(string) (string, error) { return "", errors.New("missing") }
	if _, err := withDbg.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, LanguageOptions: []byte(`{"program":"run.fake"}`)}); err == nil || !strings.Contains(err.Error(), "is not on PATH: install it") {
		t.Fatalf("missing adapter error = %v", err)
	}
	// Managed adapter is used without lookPath; callbacks work.
	managedDbg := &debugger{command: "adapter", dapType: "fake", runtime: true, hint: "hint",
		managed: func(toolsRoot string) (string, []string, bool) {
			return "/managed/adapter", []string{"--managed"}, true
		}}
	managed := scriptAdapter{adapter{definition{id: "fake", name: "Fake", debugger: managedDbg, interpreters: []server{{"fake", nil}}}}}
	lookPath = func(name string) (string, error) {
		if name == "fake" {
			return "/bin/fake", nil
		}
		return "", errors.New("missing")
	}
	spec2, err := managed.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, ToolsRoot: "/tools", LanguageOptions: []byte(`{"program":"run.fake","programArguments":["a"]}`)})
	if err != nil || spec2.Executable != "/managed/adapter" || len(spec2.Arguments) != 1 || spec2.Arguments[0] != "--managed" {
		t.Fatalf("managed debug = %+v %v", spec2, err)
	}
	if _, launch := spec2.Launch(""); launch["runtimeExecutable"] != "/bin/fake" || launch["type"] != "fake" {
		t.Fatalf("managed launch = %+v", launch)
	}
	if spec2.ExplainError(errors.New("x")) == nil {
		t.Fatal("ExplainError must wrap")
	}
	// Runtime interpreter missing.
	lookPath = func(string) (string, error) { return "", errors.New("missing") }
	if _, err := managed.DebugAdapter(dap.LaunchRequest{Root: root, WorkingDirectory: root, ToolsRoot: "/tools", LanguageOptions: []byte(`{"program":"run.fake"}`)}); err == nil || !strings.Contains(err.Error(), "install fake") && !strings.Contains(err.Error(), "is not on PATH") {
		t.Fatalf("missing runtime error = %v", err)
	}
}

func TestCov2TestCommandAndCTestBranches(t *testing.T) {
	t.Cleanup(func() { lookPath = defaultLookPath })
	lookPath = func(name string) (string, error) { return "/bin/" + name, nil }
	root := t.TempDir()
	// adapter without test runner.
	if _, _, err := (adapter{definition{id: "x", name: "X"}}).TestCommand(idetesting.Request{WorkingDirectory: root}); err == nil {
		t.Fatal("no test runner must fail")
	}
	// local runner exists and wins.
	writeProjectFile(t, root, "vendor/bin/phpunit", "#!/bin/sh\n")
	php := adapter{definition{id: "php", name: "PHP", test: &tester{local: "vendor/bin/phpunit", command: "phpunit", args: []string{"--log-junit", reportDirectory + "/out.xml"}}}}
	spec, _, err := php.TestCommand(idetesting.Request{Root: root, WorkingDirectory: root})
	if err != nil || !strings.HasSuffix(spec.Executable, "phpunit") || !strings.Contains(spec.Arguments[1], "adomnia-tests-") {
		t.Fatalf("php test = %+v %v", spec, err)
	}
	if spec.DisplayCommand == "" || !strings.Contains(spec.DisplayCommand, "<report folder>") {
		t.Fatalf("display = %q", spec.DisplayCommand)
	}
	if len(spec.Arguments) > 1 {
		_ = os.RemoveAll(spec.Arguments[1])
	}
	// Missing local falls to PATH, missing PATH explains.
	lookPath = func(string) (string, error) { return "", errors.New("missing") }
	missing := adapter{definition{id: "x", name: "X", test: &tester{local: "bin/missing", command: "missing-tool"}}}
	if _, _, err := missing.TestCommand(idetesting.Request{WorkingDirectory: root}); err == nil || !strings.Contains(err.Error(), "is not on PATH") {
		t.Fatalf("missing tool error = %v", err)
	}
	lookPath = func(name string) (string, error) { return "/bin/" + name, nil }
	// Single-test rerun unsupported for rows without rerun.
	noRerun := adapter{definition{id: "x", name: "X", test: &tester{command: "tool", args: []string{"test", reportDirectory}}}}
	_, _, err = noRerun.TestCommand(idetesting.Request{WorkingDirectory: root, LanguageOptions: []byte(`{"run":"one"}`)})
	if err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("rerun unsupported error = %v", err)
	}
	// Prepare failure cleans up and returns the error.
	badPrepare := adapter{definition{id: "x", name: "X", test: &tester{command: "tool", args: []string{reportDirectory}, prepare: func(string, []string) ([]string, error) {
		return nil, errors.New("prepare failed")
	}}}}
	if _, _, err := badPrepare.TestCommand(idetesting.Request{WorkingDirectory: root}); err == nil || !strings.Contains(err.Error(), "prepare failed") {
		t.Fatalf("prepare error = %v", err)
	}
	// Rerun with rerun function and explicit parser; reportDir keeps directory.
	rerunAdapter := adapter{definition{id: "x", name: "X", test: &tester{command: "tool", args: []string{"test", reportDirectory},
		rerun: func(name string, args []string) []string { return append(args, "--only", name) }, parser: newTAPParser}}}
	spec, parser, err := rerunAdapter.TestCommand(idetesting.Request{WorkingDirectory: root, LanguageOptions: []byte(`{"run":"only me"}`)})
	if err != nil || !strings.Contains(strings.Join(spec.Arguments, " "), "--only only me") {
		t.Fatalf("rerun = %+v %v", spec, err)
	}
	if _, ok := parser.(*coverageParser); !ok {
		t.Fatalf("parser = %T", parser)
	}
	if len(spec.Arguments) > 2 {
		_ = os.RemoveAll(spec.Arguments[2])
	}
	reportDir := t.TempDir()
	reportAdapter := adapter{definition{id: "x", name: "X", test: &tester{command: "tool", args: []string{"test"}, reportDir: func(string) string { return reportDir }}}}
	if _, parser, err := reportAdapter.TestCommand(idetesting.Request{WorkingDirectory: root}); err != nil {
		t.Fatal(err)
	} else {
		events := parser.(idetesting.Finisher).Finish()
		_ = events
		if _, err := os.Stat(reportDir); err != nil {
			t.Fatal("reportDir must be kept")
		}
	}

	// ctest build directory detection and argument adaptation.
	project := t.TempDir()
	if _, err := ctestBuildDirectory(project); err == nil || !strings.Contains(err.Error(), "no configured CMake build directory") {
		t.Fatalf("no cmake dir error = %v", err)
	}
	writeProjectFile(t, project, "cmake-build-debug/CTestTestfile.cmake", "")
	build, err := ctestBuildDirectory(project)
	if err != nil || filepath.Base(build) != "cmake-build-debug" {
		t.Fatalf("build dir = %q %v", build, err)
	}
	adapted, err := prepareCTest(project, []string{"--test-dir", "old", "--output-junit", "x"})
	if err != nil || adapted[1] != build {
		t.Fatalf("adapted = %v %v", adapted, err)
	}
	unchanged, err := prepareCTest(project, []string{"--output-junit", "x"})
	if err != nil || len(unchanged) != 2 {
		t.Fatalf("unchanged = %v %v", unchanged, err)
	}
	if _, err := prepareCTest(t.TempDir(), []string{"--test-dir", "x"}); err == nil {
		t.Fatal("prepare without build dir must fail")
	}
	// Build directory in out/build/<preset>.
	project2 := t.TempDir()
	writeProjectFile(t, project2, "out/build/release/CTestTestfile.cmake", "")
	if dir, err := ctestBuildDirectory(project2); err != nil || filepath.Base(dir) != "release" {
		t.Fatalf("preset build dir = %q %v", dir, err)
	}
	// locate falls back to PATH.
	if bin, err := (&tester{command: "tool"}).locate(project); err != nil || bin != "/bin/tool" {
		t.Fatalf("locate = %q %v", bin, err)
	}
}

func TestCov2CoverageBranches(t *testing.T) {
	if scanProjectCoverage("") != nil {
		t.Fatal("empty root has no coverage")
	}
	root := t.TempDir()
	if scanProjectCoverage(root) != nil {
		t.Fatal("empty folder has no coverage")
	}
	// Invalid lcov is skipped and a later candidate (cobertura) is read.
	writeCoverageFile(t, root, "lcov.info", "SF:\nDA:bad,1\nDA:0,1\nDA:2\nDA:3,0\n")
	if report := lcovCoverage([]byte("SF:\nDA:bad,1\nDA:0,1\nDA:2\nDA:3,0\n"), root); report == nil || report.Files[0].Statements != 1 || report.Files[0].Covered != 0 {
		t.Fatalf("lcov edge = %+v", report)
	}
	if lcovCoverage([]byte("TN:\n"), root) != nil {
		t.Fatal("lcov without files must be nil")
	}
	if lcovCoverage([]byte("DA:1,1\nSF:file.js\nDA:1,1\nSF:\nDA:2,2\nend_of_record\n"), root) == nil {
		t.Fatal("lcov multiple files must parse")
	}
	if coveragePercent(0, 0) != 0 || coveragePercent(1, 2) != 50 {
		t.Fatal("coveragePercent wrong")
	}
	if got := coveragePath(filepath.Join(t.TempDir(), "outside.go"), root); got != "outside.go" {
		t.Fatalf("outside path = %q", got)
	}
	if got := coveragePath("relative/file.go", root); got != "relative/file.go" {
		t.Fatalf("relative path = %q", got)
	}
	if got := coveragePath(filepath.Join(root, "src", "a.go"), root); got != "src/a.go" {
		t.Fatalf("inside path = %q", got)
	}
	// Cobertura edge: invalid xml nil, lines number <1 skipped, class without lines skipped, no files nil.
	if coberturaCoverage([]byte("<bad"), root) != nil {
		t.Fatal("malformed cobertura must be nil")
	}
	if coberturaCoverage([]byte(`<coverage><packages><package><classes><class filename="a"><lines><line number="0" hits="1"/></lines></class></classes></package></packages></coverage>`), root) != nil {
		t.Fatal("cobertura without valid lines must be nil")
	}
	cb := coberturaCoverage([]byte(`<coverage><packages><package><classes>
<class filename="a"><lines><line number="0" hits="1"/><line number="2" hits="1"/></lines></class>
<class filename="b"><lines></lines></class>
</classes></package></packages></coverage>`), root)
	if cb == nil || cb.Statements != 1 || cb.Covered != 1 || len(cb.Files) != 1 {
		t.Fatalf("cobertura edge = %+v", cb)
	}
	// SimpleCov edge: invalid json, duplicate file across suites, file with no executable lines, missing lines.
	if simpleCovCoverage([]byte("{bad"), root) != nil {
		t.Fatal("malformed simplecov must be nil")
	}
	if simpleCovCoverage([]byte(`{"S":{"coverage":{"a.rb":{"lines":[null,null]}}}}`), root) != nil {
		t.Fatal("simplecov with no executable lines must be nil")
	}
	sc := simpleCovCoverage([]byte(`{"S1":{"coverage":{"a.rb":{"lines":[1,0]}}},"S2":{"coverage":{"a.rb":{"lines":[1,1]},"b.rb":{"lines":[]}}}}`), root)
	if sc == nil || sc.Statements != 2 || sc.Covered != 1 || len(sc.Files) != 1 {
		t.Fatalf("simplecov edge = %+v", sc)
	}
	// coverageParser with inner parser without Finisher returns nil events but still scans coverage.
	if err := os.Remove(filepath.Join(root, "lcov.info")); err != nil {
		t.Fatal(err)
	}
	writeCoverageFile(t, root, "coverage/cobertura-coverage.xml", `<coverage><packages><package><classes><class filename="x"><lines><line number="1" hits="1"/></lines></class></classes></package></packages></coverage>`)
	plain := &cov2PlainParser{}
	parser := &coverageParser{inner: plain, root: root}
	if _, ok := parser.Parse([]byte("line")); ok {
		t.Fatal("inner parser decides events")
	}
	if events := parser.Finish(); events != nil {
		t.Fatalf("events = %+v", events)
	}
	if parser.Coverage() == nil || parser.Coverage().Mode != "cobertura" {
		t.Fatalf("coverage = %+v", parser.Coverage())
	}
}

type cov2PlainParser struct{}

func (*cov2PlainParser) Parse([]byte) (idetesting.Event, bool) { return idetesting.Event{}, false }

func TestCov2ClangdFallbackReuseAndErrors(t *testing.T) {
	root, tools := t.TempDir(), t.TempDir()
	writeProjectFile(t, root, "legacy.c", "main() { return 0; }\n")
	writeProjectFile(t, root, "typed.cpp", "int main() { return 0; }\n")
	first, err := writeClangdFallback(root, tools)
	if err != nil {
		t.Fatal(err)
	}
	// Second call hits the existing identical file path.
	second, err := writeClangdFallback(root, tools)
	if err != nil || first != second {
		t.Fatalf("second fallback = %q %v (first %q)", second, err, first)
	}
	// Directory path obstructed by a file -> error.
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := writeClangdFallback(root, file); err == nil {
		t.Fatal("fallback under a file must fail")
	}
	// readHead works and fails on missing.
	data, err := readHead(filepath.Join(root, "legacy.c"), 5)
	if err != nil || string(data) != "main(" {
		t.Fatalf("readHead = %q %v", data, err)
	}
	if _, err := readHead(filepath.Join(root, "missing.c"), 5); err == nil {
		t.Fatal("readHead missing must fail")
	}
	// hasClangProjectConfig ignores a directory named compile_flags.txt.
	dirConfig := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirConfig, "compile_flags.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if hasClangProjectConfig(dirConfig) {
		t.Fatal("directory named compile_flags.txt is not a compilation database")
	}
	// Implicit int inside a skipped directory is ignored.
	skipped := t.TempDir()
	writeProjectFile(t, skipped, "node_modules/legacy.c", "main() {}\n")
	if hasImplicitIntSource(skipped) {
		t.Fatal("implicit int inside node_modules must not count")
	}
}

func TestCov2DeclaredAdaptersAndRoutesHelpers(t *testing.T) {
	php := rowAdapter(t, "php")
	if php.Name() != "PHP" || php.ID() != "php" {
		t.Fatalf("php = %s %s", php.ID(), php.Name())
	}
	if _, ok := EditorLanguage("no-extension-unknown"); ok {
		t.Fatal("unknown file must have no editor language")
	}
	if got := same("x", ".a", ".b"); len(got) != 2 || got[".a"] != "x" {
		t.Fatalf("same = %v", got)
	}
	if got := one("cmd", "a"); len(got) != 1 || got[0].command != "cmd" || got[0].args[0] != "a" {
		t.Fatalf("one = %+v", got)
	}
	// Routes helpers.
	if got := singular("categories"); got != "category" {
		t.Fatalf("singular ies = %q", got)
	}
	if got := singular("buses"); got != "bus" {
		t.Fatalf("singular ses = %q", got)
	}
	if got := singular("/users"); got != "user" {
		t.Fatalf("singular slash = %q", got)
	}
	if got := singular("profile"); got != "profile" {
		t.Fatalf("singular unchanged = %q", got)
	}
	if got := joinRoute("/api/", "/users/"); got != "/api/users" {
		t.Fatalf("joinRoute = %q", got)
	}
	var stack blockStack
	if (stack.top()) != (routeFrame{}) {
		t.Fatal("empty stack top must be zero")
	}
	stack.pop()
	stack.push(routeFrame{prefix: "/api"})
	if stack.top().prefix != "/api" {
		t.Fatalf("top = %+v", stack.top())
	}
	stack.pop()
	if len(stack) != 0 {
		t.Fatal("stack must be empty after pop")
	}
	keep := filterActions("only: [:index, :show]")
	if keep == nil || !keep("index") || keep("destroy") {
		t.Fatal("only filter wrong")
	}
	keepExcept := filterActions("except: [:new, :edit]")
	if keepExcept == nil || keepExcept("new") || !keepExcept("index") {
		t.Fatal("except filter wrong")
	}
	if filterActions("no filter here") != nil {
		t.Fatal("no filter must be nil")
	}
	if got := EndpointsInFile("README.md", []byte("# hi")); got != nil {
		t.Fatalf("unknown extension = %v", got)
	}
	if got := aspnetEndpoints("no maps here"); got != nil {
		t.Fatalf("plain C# = %v", got)
	}
	if got := phoenixEndpoints("defmodule X do\nend"); got != nil {
		t.Fatalf("plain elixir = %v", got)
	}
	if got := vaporEndpoints("import Foundation"); got != nil {
		t.Fatalf("plain swift = %v", got)
	}
	if got := rubyEndpoints("lib/foo.rb", "get '/x' do end"); got != nil {
		t.Fatalf("non-route ruby = %v", got)
	}
	// Elixir scope/resource/live branches, including comments and end.
	elixir := `defmodule R do
  use MyApp, :router
  # comment
  scope "/v1" do
    live "/dash", DashLive
    get "/x", XController
    resources "/posts", PostController, only: [:index] do
      post "/pin", PinController, :pin
    end
  end
end`
	got := EndpointsInFile("lib/router.ex", []byte(elixir))
	expectRoutes(t, got, "GET /v1/dash", "GET /v1/x", "GET /v1/posts", "POST /v1/posts/{post_id}/pin")
	// PHP laravel group without prefix and API resource branches.
	phpSrc := `Route::group(['prefix' => 'admin'], function () {
    Route::resource('users', UserController::class);
    Route::apiResource('photos', PhotoController::class);
    Route::post('/x', fn () => null);
});`
	expectRoutes(t, EndpointsInFile("routes/web.php", []byte(phpSrc)), "POST /admin/x", "GET /admin/users")
	// Swift vapor grouped/group/use handler branches.
	swift := `import Vapor
let api = app.grouped("api", "v1")
api.get("hello", ":name") { req in }
app.group("users") { users in
  users.post("create", use: create)
}
app.get("plain") { req in }`
	expectRoutes(t, EndpointsInFile("routes.swift", []byte(swift)), "GET /api/v1/hello/{name}", "POST /users/create", "GET /plain")
	// Ruby nested blocks and root without controller.
	ruby := `Rails.application.routes.draw do
  root
  if true
    get :health
  end
end`
	expectRoutes(t, EndpointsInFile("config/routes.rb", []byte(ruby)), "GET /health")
}

//nolint:gocyclo // linear list of independent assertions
func TestCov2PinnedServerHelpersAndBuildRun(t *testing.T) {
	p := pinnedServer{tool: "tool", version: "1.2.3", releaseURL: "https://example.test/", binary: true,
		assets: map[string]pinnedAsset{"any": {name: "tool-bin", sha256: "abc", program: "tool-bin"}}}
	if asset, ok := p.asset(); !ok || asset.name != "tool-bin" {
		t.Fatalf("asset any = %+v %v", asset, ok)
	}
	if got := p.local(pinnedAsset{name: "tool-bin", program: "tool-bin"}); got != "tool-bin" {
		t.Fatalf("local binary = %q", got)
	}
	p2 := pinnedServer{tool: "tool", version: "1", assets: map[string]pinnedAsset{"any": {name: "tool.zip", sha256: "abc", program: "bin/tool"}}}
	if got := p2.local(pinnedAsset{name: "tool.zip"}); got != "tool.zip" {
		t.Fatalf("local zip = %q", got)
	}
	if got := p2.local(pinnedAsset{name: "tool.tar.gz"}); got != "tool.tar.gz" {
		t.Fatalf("local tar = %q", got)
	}
	if p.managed("") != "" || p2.directory("/tools") == "" {
		t.Fatal("managed with empty toolsRoot must be empty")
	}
	if _, _, ok := p.command("", nil); ok {
		t.Fatal("command without install must fail")
	}
	if _, err := p.installPlan("", "lang", "install hint"); err == nil || !strings.Contains(err.Error(), "install hint") {
		t.Fatalf("installPlan without tools root = %v", err)
	}
	unsupported := pinnedServer{tool: "x", version: "1", assets: map[string]pinnedAsset{}}
	if _, err := unsupported.installPlan(t.TempDir(), "lang", "hint"); err == nil || !strings.Contains(err.Error(), "no tool build is published") && !strings.Contains(err.Error(), "no x build") {
		t.Fatalf("unsupported install = %v", err)
	}
	tools := t.TempDir()
	plan, err := p.installPlan(tools, "lang", "hint")
	if err != nil || plan.Task == "" || plan.Executable == "" {
		t.Fatalf("install plan = %+v %v", plan, err)
	}
	if plan.Prepare != nil {
		if err := plan.Prepare(); err != nil {
			t.Fatal(err)
		}
	}
	if plan, err := p2.installPlan(tools, "lang", "hint"); err != nil || len(plan.Arguments) == 0 {
		t.Fatalf("zip plan = %+v %v", plan, err)
	}
	if got := exe("tool"); got == "" {
		t.Fatal("exe must not be empty")
	}

	// Build-run options and source discovery.
	if _, err := buildRunOptions([]byte("{bad")); err == nil {
		t.Fatal("invalid build-run options must fail")
	}
	for _, bad := range []string{`{}`, `{"source":"-x"}`, `{"source":"a\nb"}`, `{"source":"a\u0000b"}`} {
		if _, err := buildRunOptions([]byte(bad)); err == nil {
			t.Errorf("%s must fail", bad)
		}
	}
	if opts, err := buildRunOptions([]byte(`{"source":" main.c "}`)); err != nil || opts.Source != "main.c" {
		t.Fatalf("build-run options = %+v %v", opts, err)
	}
	if got := compilerCandidates(".c"); len(got) != 3 || got[0] != "clang" {
		t.Fatalf("c compilers = %v", got)
	}
	if got := compilerCandidates(".cpp"); len(got) != 3 || got[0] != "clang++" {
		t.Fatalf("cpp compilers = %v", got)
	}
	if got := compilerCandidates(".rs"); got != nil {
		t.Fatalf("other compilers = %v", got)
	}
	t.Cleanup(func() { lookPath = defaultLookPath })
	lookPath = func(string) (string, error) { return "", errors.New("missing") }
	if _, err := firstOnPath(nil); err == nil || !strings.Contains(err.Error(), "no C or C++ compiler") {
		t.Fatalf("firstOnPath empty = %v", err)
	}
	if _, err := firstOnPath([]string{"clang"}); err == nil || !strings.Contains(err.Error(), "clang is not on PATH") {
		t.Fatalf("firstOnPath missing = %v", err)
	}
	lookPath = func(name string) (string, error) {
		if name == "gcc" {
			return "/bin/gcc", nil
		}
		return "", errors.New("missing")
	}
	if got, err := firstOnPath([]string{"clang", "gcc"}); err != nil || got != "/bin/gcc" {
		t.Fatalf("firstOnPath found = %q %v", got, err)
	}

	dir := t.TempDir()
	writeProjectFile(t, dir, "main.cpp", "int main(){}\n")
	writeProjectFile(t, dir, "helper.cpp", "int helper(){return 1;}\n")
	sources, err := buildRunSources(filepath.Join(dir, "main.cpp"))
	if err != nil || len(sources) != 2 {
		t.Fatalf("multi-source = %v %v", sources, err)
	}
	single := t.TempDir()
	writeProjectFile(t, single, "main.cpp", "int main(){}\n")
	writeProjectFile(t, single, "other.cpp", "int main(){}\n")
	if sources, err := buildRunSources(filepath.Join(single, "main.cpp")); err != nil || len(sources) != 1 {
		t.Fatalf("multiple mains = %v %v", sources, err)
	}
	if sources, err := buildRunSources(filepath.Join(single, "main.c")); err != nil || len(sources) != 1 {
		t.Fatalf("single C = %v %v", sources, err)
	}
	if got := makePath("/a b/$x/it's"); !strings.Contains(got, "$$") || !strings.Contains(got, `'\''`) {
		t.Fatalf("makePath = %q", got)
	}
	// Build-run with missing source / outside.
	lookPath = func(name string) (string, error) { return "/bin/" + name, nil }
	cpp := rowAdapter(t, "cpp").(nativeAdapter)
	if _, err := cpp.buildRunCommandSpec(run.Request{Root: dir, WorkingDirectory: dir, LanguageOptions: []byte(`{"source":"missing.cpp"}`)}); err == nil {
		t.Fatal("missing source must fail")
	}
	if _, err := cpp.buildRunCommandSpec(run.Request{Root: dir, WorkingDirectory: dir, LanguageOptions: []byte(`{"source":"../outside.cpp"}`)}); err == nil {
		t.Fatal("outside source must fail")
	}
}

func TestCov2DetectUnitsEdges(t *testing.T) {
	ctx := context.Background()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := rowAdapter(t, "csharp").(language.ProjectDetector).DetectUnits(canceled, t.TempDir()); err == nil {
		t.Fatal("canceled context must fail")
	}
	if units, err := rowAdapter(t, "yaml").(language.ProjectDetector).DetectUnits(ctx, t.TempDir()); err != nil || len(units) != 0 {
		t.Fatalf("no-manifest adapter = %+v %v", units, err)
	}
	// Visitor stops after maxUnits and past maxDepth.
	v := &unitsVisitor{id: "x", manifests: []string{"*.csproj"}}
	if v.VisitDirectory(project.DirectoryVisit{Path: t.TempDir(), Files: []string{"a.csproj"}, Depth: 13}) {
		t.Fatal("too-deep directory must stop the walk")
	}
	for range maxUnits {
		v.units = append(v.units, project.Unit{})
	}
	if v.VisitDirectory(project.DirectoryVisit{Path: t.TempDir(), Files: []string{"a.csproj"}}) {
		t.Fatal("maxUnits must stop the walk")
	}
}
