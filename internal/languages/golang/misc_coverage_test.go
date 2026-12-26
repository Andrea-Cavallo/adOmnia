package golang

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/pprof"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

// fakeScript scrive uno script eseguibile che stampa output: .cmd su Windows, sh altrove.
func fakeScript(t *testing.T, name string, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	var body string
	if runtime.GOOS == "windows" {
		path += ".cmd"
		body = "@echo off\r\n"
		for _, line := range lines {
			body += "echo " + line + "\r\n"
		}
	} else {
		body = "#!/bin/sh\n"
		for _, line := range lines {
			body += "echo '" + line + "'\n"
		}
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func heapProfile(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	if err := pprof.Lookup("heap").WriteTo(&buffer, 0); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestRetryPoliciesFindsBackoffCallsInTheEnclosingFunction(t *testing.T) {
	source := `package main

import (
	"github.com/cenkalti/backoff/v4"
	rt "github.com/avast/retry-go"
	"fmt"
)

func call() {
	b := backoff.NewExponentialBackOff()
	_ = rt.Do(nil)
	fmt.Println(b)
	_ = local()
}

func other() { backoff.Retry(nil, nil) }
`
	candidates, err := RetryPolicies("main.go", source, 11)
	if err != nil {
		t.Fatal(err)
	}
	want := []RetryPolicyCandidate{{Line: 10, Name: "backoff.NewExponentialBackOff"}, {Line: 11, Name: "rt.Do"}}
	if !reflect.DeepEqual(candidates, want) {
		t.Fatalf("candidates = %+v", candidates)
	}
	if _, err := RetryPolicies("bad.go", "package", 1); err == nil {
		t.Fatal("a source that does not parse must fail")
	}
}

func TestTest2JSONParserReadsFailuresBuildsAndBenchmarks(t *testing.T) {
	parser := Test2JSONParser{}
	if _, ok := parser.Parse([]byte("not json")); ok {
		t.Fatal("non JSON lines are not events")
	}
	cases := []struct {
		line  string
		check func(idetesting.Event) bool
	}{
		{`{"Action":"output","Package":"p","Test":"TestX","Output":"    x_test.go:12: boom\n"}`, func(e idetesting.Event) bool {
			return e.Failure != nil && e.Failure.File == "x_test.go" && e.Failure.Line == 12
		}},
		{`{"Action":"build-output","ImportPath":"p [p.test]","Output":"x.go:3:7: undefined: y\n"}`, func(e idetesting.Event) bool {
			return e.Package == "p" && e.Failure != nil && e.Failure.Line == 3
		}},
		{`{"Action":"build-fail","ImportPath":"p"}`, func(e idetesting.Event) bool { return e.Package == "p" }},
		{`{"Action":"output","Package":"p","Output":"-test.shuffle 1234\n"}`, func(e idetesting.Event) bool { return e.ShuffleSeed == "1234" }},
		{`{"Action":"output","Package":"p","Test":"BenchmarkSum","Output":"BenchmarkSum-8   \t 1000\t  12.5 ns/op\t 0 B/op\n"}`, func(e idetesting.Event) bool {
			return e.Benchmark == "1000 12.5 ns/op 0 B/op"
		}},
		{`{"Action":"output","Package":"p","Output":"panic: test timed out after 10m0s\n"}`, func(e idetesting.Event) bool { return e.TimedOut }},
	}
	for _, tc := range cases {
		event, ok := parser.Parse([]byte(tc.line))
		if !ok || !tc.check(event) {
			t.Errorf("%s → %+v", tc.line, event)
		}
	}
	if atoiOrZero("12a") != 0 || atoiOrZero("42") != 42 {
		t.Fatal("atoiOrZero")
	}
}

func TestRaceCollectorRebuildsReports(t *testing.T) {
	collector := &RaceCollector{}
	if collector.Reports() != nil {
		t.Fatal("no reports yet")
	}
	lines := []string{
		`{"Output":"=== RUN TestX\n"}`,
		`{"Output":"WARNING: DATA RACE\n"}`,
		`{"Output":"Write at 0x00c by goroutine 7:\n"}`,
		`not json but capturing`,
		`{"Output":""}`,
		`{"Output":"==================\n"}`,
		`{"Output":"PASS\n"}`,
	}
	for _, line := range lines {
		collector.ConsumeJSON([]byte(line))
	}
	reports := collector.Reports()
	if len(reports) != 1 || !strings.HasPrefix(reports[0], "WARNING: DATA RACE\nWrite at") || !strings.HasSuffix(reports[0], "==================") {
		t.Fatalf("reports = %q", reports)
	}
	for range maxRaceReports + 3 {
		collector.ConsumeText("WARNING: DATA RACE\nx\n==================\n")
	}
	if len(collector.Reports()) != maxRaceReports {
		t.Fatalf("reports must be capped at %d, got %d", maxRaceReports, len(collector.Reports()))
	}
}

func TestFuzzCorpusParsingAndLocations(t *testing.T) {
	values, err := ParseFuzzInput([]byte("go test fuzz v1\r\nstring(\"a\")\r\n\r\nint(7)\r\n"))
	if err != nil || len(values) != 2 || values[0].Type != "string" || values[1].Literal != "7" || values[1].Expression != "int(7)" {
		t.Fatalf("values = %+v err = %v", values, err)
	}
	for _, bad := range []string{"", "go test fuzz v2\n", "go test fuzz v1\nint7\n", "go test fuzz v1\n(7)\n"} {
		if _, err := ParseFuzzInput([]byte(bad)); err == nil {
			t.Errorf("ParseFuzzInput(%q) must fail", bad)
		}
	}
	if !ValidFuzzTargetName("FuzzParse") || ValidFuzzTargetName("../FuzzX") || ValidFuzzTargetName("TestX") {
		t.Fatal("fuzz target names")
	}

	path := filepath.Join(t.TempDir(), "parse_test.go")
	write(t, path, "package p\n\nimport \"testing\"\n\nfunc FuzzParse(f *testing.F) {}\nfunc TestX(t *testing.T) {}\nfunc FuzzOther( f  *testing.F ) {}\n")
	if got := FuzzTargetsInFile(path); !reflect.DeepEqual(got, []FuzzTargetDecl{{"FuzzParse", 5}, {"FuzzOther", 7}}) {
		t.Fatalf("targets = %+v", got)
	}
	if FuzzTargetsInFile(filepath.Join(t.TempDir(), "missing_test.go")) != nil {
		t.Fatal("a missing file has no targets")
	}

	if got := GoBuildCache(map[string]string{"GOCACHE": " /cache "}); got != "/cache" {
		t.Fatalf("explicit GOCACHE = %q", got)
	}
	t.Setenv("GOCACHE", "/from-env")
	if got := GoBuildCache(map[string]string{"GOCACHE": "off"}); got != "/from-env" {
		t.Fatalf("process GOCACHE = %q", got)
	}
	t.Setenv("GOCACHE", "")
	if got := GoBuildCache(nil); got != "" && filepath.Base(got) != "go-build" {
		t.Fatalf("default GOCACHE = %q", got)
	}
	if got := FuzzCacheDir("c", "example.com/p", "FuzzParse"); got != filepath.Join("c", "fuzz", "example.com", "p", "FuzzParse") {
		t.Fatalf("cache dir = %q", got)
	}
	for _, args := range [][3]string{{"", "m", "FuzzX"}, {"c", "", "FuzzX"}, {"c", "m", "bad"}} {
		if FuzzCacheDir(args[0], args[1], args[2]) != "" {
			t.Errorf("FuzzCacheDir%v must be empty", args)
		}
	}
}

func TestLocateDelveReadsTheVersion(t *testing.T) {
	dlv := fakeScript(t, "dlv", "Delve Debugger", "Version: 1.23.1", "Build: $Id$")
	info := LocateDelve(dlv, "", "")
	if !info.Available || info.Version != "1.23.1" || info.Source == "" {
		t.Fatalf("info = %+v", info)
	}
	unknown := fakeScript(t, "dlv", "something else")
	if info := LocateDelve(unknown, "", ""); info.Available || info.Error == "" {
		t.Fatalf("an unrecognized version must not be available: %+v", info)
	}
	if _, err := delveVersion(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("a missing dlv has no version")
	}
}

func TestDelveAdapterSpecForEveryMode(t *testing.T) {
	language := New()
	if _, err := language.DebugAdapter(dap.LaunchRequest{LanguageOptions: []byte("{")}); err == nil {
		t.Fatal("invalid options must fail")
	}
	options := `{"mode":"test","target":"./pkg","testName":"^TestSum$","programArguments":["-v"],"buildTags":["integration"],"buildFlags":["-gcflags=all=-N"]}`
	spec, err := language.DebugAdapter(dap.LaunchRequest{Executable: "dlv", Program: "./pkg", WorkingDirectory: "mod", LanguageOptions: []byte(options)})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Title != "TestSum" || spec.Detach || spec.Transport != dap.TCPListen {
		t.Fatalf("spec = %+v", spec)
	}
	command, arguments := spec.Launch("build")
	if command != "launch" || arguments["mode"] != "test" || arguments["output"] != filepath.Join("build", DebugBinaryName()) {
		t.Fatalf("launch = %s %+v", command, arguments)
	}
	if !reflect.DeepEqual(arguments["args"], []string{"-test.run", "^TestSum$", "-v"}) || arguments["buildFlags"] != "-gcflags=all=-N -tags=integration" {
		t.Fatalf("args = %+v flags = %v", arguments["args"], arguments["buildFlags"])
	}
	if retry, ok := spec.RetryEvaluate("f()", "repl", errors.New(evaluateNeedsCall)); !ok || retry != "call f()" {
		t.Fatalf("retry = %q %v", retry, ok)
	}
	if _, ok := spec.RetryEvaluate("f()", "watch", errors.New(evaluateNeedsCall)); ok {
		t.Fatal("only the console retries with call")
	}

	remote, _ := language.DebugAdapter(dap.LaunchRequest{LanguageOptions: []byte(`{"mode":"remote","address":"127.0.0.1:2345","remoteSourceRoot":"/app","localSourceRoot":"C:/src"}`)})
	if remote.Address != "127.0.0.1:2345" || !remote.Detach || remote.Title != "remote 127.0.0.1:2345" {
		t.Fatalf("remote = %+v", remote)
	}
	if command, arguments := remote.Launch(""); command != "attach" || arguments["mode"] != "remote" || arguments["substitutePath"] == nil {
		t.Fatalf("remote launch = %s %+v", command, arguments)
	}
	attach, _ := language.DebugAdapter(dap.LaunchRequest{LanguageOptions: []byte(`{"mode":"attach","processId":42}`)})
	if command, arguments := attach.Launch(""); command != "attach" || arguments["processId"] != 42 || attach.Title != "attach 42" {
		t.Fatalf("attach = %s %+v %q", command, arguments, attach.Title)
	}
}

func TestDebugTitlesAndErrorExplanations(t *testing.T) {
	cases := []struct {
		request DebugRequest
		want    string
	}{
		{DebugRequest{Mode: "debug", Target: "./cmd/api"}, "cmd/api"},
		{DebugRequest{Mode: "debug", Target: " . "}, "main"},
		{DebugRequest{Mode: "test", Target: "./p"}, "tests ./p"},
		{DebugRequest{Mode: "test", TestName: "^$", ProgramArguments: []string{"-test.bench", "BenchmarkSum"}}, "BenchmarkSum"},
	}
	for _, tc := range cases {
		if got := DebugTitle(tc.request); got != tc.want {
			t.Errorf("title(%+v) = %q, want %q", tc.request, got, tc.want)
		}
	}
	if err := explainLaunchError(errors.New("Go version 1.18 is too old for this version of Delve")); !strings.Contains(err.Error(), "older than this Delve supports") {
		t.Fatalf("old SDK = %v", err)
	}
	for _, message := range []string{"could not launch process: fork/exec /tmp/x: operation not permitted", "could not attach to pid 7: ... /proc/sys/kernel/yama/ptrace_scope"} {
		if err := explainLaunchError(errors.New(message)); !strings.Contains(err.Error(), "ptrace is not permitted") {
			t.Fatalf("ptrace error = %v", err)
		}
	}
	if err := explainLaunchError(errors.New("boom")); !strings.Contains(err.Error(), "starting the program under debug failed") {
		t.Fatalf("generic = %v", err)
	}
	for _, tc := range []struct{ message, context, want string }{
		{evaluateErrorPrefix + "could not find symbol value for total", "watch", "total is not visible in the selected frame"},
		{evaluateErrorPrefix + evaluateNeedsCall, "watch", "function calls run only from the Debug console"},
		{evaluateErrorPrefix + evaluateNeedsCall, "repl", evaluateNeedsCall},
		{"other", "hover", "other"},
	} {
		if got := explainEvaluateError(errors.New(tc.message), tc.context).Error(); got != tc.want {
			t.Errorf("explain(%q, %s) = %q, want %q", tc.message, tc.context, got, tc.want)
		}
	}
}

func TestGoTestCommandValidatesAndBuildsArguments(t *testing.T) {
	root := t.TempDir()
	language := New()
	request := idetesting.Request{Root: root, WorkingDirectory: root, Executable: "go", CoverageFile: "cover.out",
		LanguageOptions: []byte(`{"packages":["./internal/..."],"run":"TestSum","race":true,"buildTags":["it"],"repeat":3,"shuffle":"on","cpu":[1,4]}`)}
	spec, parser, err := language.TestCommand(request)
	if err != nil {
		t.Fatal(err)
	}
	want := "test -json -count=3 -shuffle=on -cpu=1,4 -tags it -race -run TestSum -coverpkg=./internal/... -coverprofile cover.out ./internal/..."
	if strings.Join(spec.Arguments, " ") != want || !spec.QuietStdout {
		t.Fatalf("arguments = %q", spec.Arguments)
	}
	if _, ok := parser.(Test2JSONParser); !ok {
		t.Fatalf("parser = %T", parser)
	}
	for _, options := range []string{`{`, `{"packages":["../outside"]}`, `{"run":"("}`} {
		if _, _, err := language.TestCommand(idetesting.Request{Root: root, WorkingDirectory: root, LanguageOptions: []byte(options)}); err == nil {
			t.Errorf("options %s must fail", options)
		}
	}
	bench, err := TestArguments(TestOptions{Bench: "BenchmarkSum"}, "")
	if err != nil || strings.Join(bench, " ") != "test -json -count=1 -run ^$ -bench BenchmarkSum -benchmem ./..." {
		t.Fatalf("bench = %q err = %v", bench, err)
	}
	tooMany := make([]string, maxTestPatterns+1)
	for _, options := range []TestOptions{
		{Packages: tooMany}, {Repeat: -1}, {Shuffle: "sometimes"}, {CPU: []int{0}},
	} {
		if _, err := TestArguments(options, ""); err == nil {
			t.Errorf("TestArguments(%+v) must fail", options)
		}
	}
}

func TestRunParametersHelpers(t *testing.T) {
	if !ValidSubcommand("serve") || ValidSubcommand("Serve") || ValidSubcommand("rm -rf") {
		t.Fatal("subcommand validation")
	}
	results := []idetesting.TestResult{
		{Package: "example.com/m/internal/api"},
		{Package: "example.com/m/internal/api", Name: "TestX", Failure: &idetesting.TestLocation{File: "api_test.go", Line: 3}},
		{Package: "example.com/m", Name: "TestY", BuildFailed: true, Failure: &idetesting.TestLocation{File: "main.go", Line: 1}},
		{Package: "other.org/x", Name: "TestZ", Failure: &idetesting.TestLocation{File: "pkg/z_test.go", Line: 9}},
	}
	ResolveTestLocations(results, "mod", "example.com/m")
	if results[0].Directory != "mod/internal/api" {
		t.Fatalf("package directory = %q", results[0].Directory)
	}
	if got := results[1].Failure.RelativePath; got != "mod/internal/api/api_test.go" {
		t.Fatalf("failure path = %q", got)
	}
	if got := results[2].Failure.RelativePath; got != "mod/main.go" {
		t.Fatalf("build failure path = %q", got)
	}
	if got := results[3].Failure.RelativePath; got != "mod/pkg/z_test.go" {
		t.Fatalf("foreign package path = %q", got)
	}
}

func TestAPIOperationsAndEventShapes(t *testing.T) {
	report := ArchitectureReport{
		Schemas: []ArchSchema{{Name: "Order", Fields: []ArchField{{Name: "id", Type: "string", Required: true}}}},
		Entries: []ArchEntry{
			{Kind: "http", Name: "POST /orders", Request: &ArchBody{Ref: "Order"}, Response: &ArchBody{Ref: "Order", Array: true}, Site: ArchSite{Path: "api.go", Line: 4}},
			{Kind: "http", Name: "/health"},
			{Kind: "kafka-producer", Topics: []string{"orders"}, Event: &ArchBody{Ref: "Order"}, Function: "publish"},
			{Kind: "kafka-consumer", Topics: []string{"orders"}},
			{Kind: "grpc", Name: "x"},
		},
	}
	operations := APIOperations(report)
	if len(operations) != 2 || operations[0].Method != "POST" || operations[0].Request.Fields[0].Name != "id" || !operations[0].Response.Array {
		t.Fatalf("operations = %+v", operations)
	}
	if operations[1].Method != "ANY" || operations[1].Path != "/health" || operations[1].Request != nil {
		t.Fatalf("any operation = %+v", operations[1])
	}
	shapes := EventShapes(report)
	if len(shapes) != 1 || shapes[0].Broker != "kafka" || shapes[0].Role != "producer" || len(shapes[0].Fields) != 1 {
		t.Fatalf("shapes = %+v", shapes)
	}
}

func TestDiscoverRunTargetsWithParserSkipsIgnoredFiles(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "go.mod"), "module example.com/m\n")
	write(t, filepath.Join(root, "cmd", "api", "main.go"), "package main\n\nfunc main() {}\n")
	write(t, filepath.Join(root, "tools", "gen.go"), "//go:build ignore\n\npackage main\n\nfunc main() {}\n")
	write(t, filepath.Join(root, "lib", "lib.go"), "package lib\n")
	write(t, filepath.Join(root, "nested", "go.mod"), "module example.com/nested\n")
	write(t, filepath.Join(root, "nested", "main.go"), "package main\n\nfunc main() {}\n")
	write(t, filepath.Join(root, "node_modules", "x", "main.go"), "package main\n\nfunc main() {}\n")
	targets, err := discoverRunTargetsWithParser(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].Package != "./cmd/api" || targets[0].Label != "api" {
		t.Fatalf("targets = %+v", targets)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := discoverRunTargetsWithParser(ctx, root); err == nil {
		t.Fatal("a cancelled walk must fail")
	}
	if hasIgnoreBuildTag(filepath.Join(root, "missing.go")) {
		t.Fatal("a missing file has no tag")
	}
}

func TestResolveRunTargetPassesExplicitTargetsThrough(t *testing.T) {
	root := t.TempDir()
	target, err := New().ResolveRunTarget(context.Background(), run.ResolveTargetRequest{Root: root, WorkingDirectory: ".", Target: "./cmd/x", Kind: "run"})
	if err != nil || target.Package != "./cmd/x" || target.Dir != root {
		t.Fatalf("target = %+v err = %v", target, err)
	}
}

func TestCaptureLiveProfileAndTraceFromALocalService(t *testing.T) {
	heap := heapProfile(t)
	traceData := recordTrace(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/debug/pprof/heap":
			_, _ = w.Write(heap)
		case "/debug/pprof/trace":
			_, _ = w.Write(traceData)
		case "/debug/pprof/goroutine":
			_, _ = w.Write([]byte("not a profile"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	root := t.TempDir()
	ctx := context.Background()

	file, err := CaptureLiveProfile(ctx, root, LiveProfileRequest{URL: server.URL, Kind: "heap"})
	if err != nil || file.Kind != "heap" || file.Size != int64(len(heap)) || !strings.HasPrefix(file.Name, "heap-") {
		t.Fatalf("heap = %+v err = %v", file, err)
	}
	traceFile, err := CaptureLiveTrace(ctx, root, LiveProfileRequest{URL: server.URL + "/debug/pprof/", Seconds: 1})
	if err != nil || traceFile.Kind != "trace" || !strings.HasPrefix(traceFile.Name, "trace-") {
		t.Fatalf("trace = %+v err = %v", traceFile, err)
	}
	for _, tc := range []struct {
		request LiveProfileRequest
		want    string
	}{
		{LiveProfileRequest{URL: server.URL, Kind: "bogus"}, "unsupported profile type"},
		{LiveProfileRequest{URL: server.URL, Kind: "goroutine"}, "not a pprof profile"},
		{LiveProfileRequest{URL: server.URL, Kind: "block"}, "does the service expose"},
		{LiveProfileRequest{URL: "", Kind: "heap"}, "specify the service address"},
	} {
		if _, err := CaptureLiveProfile(ctx, root, tc.request); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("capture %+v err = %v, want %q", tc.request, err, tc.want)
		}
	}
	if _, err := CaptureLiveTrace(ctx, root, LiveProfileRequest{URL: "http://example.com"}); err == nil {
		t.Fatal("a remote host must be refused")
	}
	notTrace := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("nope")) }))
	defer notTrace.Close()
	if _, err := CaptureLiveTrace(ctx, root, LiveProfileRequest{URL: notTrace.URL}); err == nil || !strings.Contains(err.Error(), "not a Go trace") {
		t.Fatalf("not a trace: %v", err)
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	if _, err := CaptureLiveTrace(ctx, root, LiveProfileRequest{URL: closed.URL}); err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("closed service: %v", err)
	}

	// I file catturati sono quelli che il pannello elenca e apre.
	profiles, err := ListProfileFiles(root)
	if err != nil || len(profiles) != 1 || profiles[0].Name != file.Name {
		t.Fatalf("profiles = %+v err = %v", profiles, err)
	}
	report, err := LoadProfile(root, file.Relative)
	if err != nil || report.Kind != "heap" {
		t.Fatalf("report = %+v err = %v", report.Kind, err)
	}
	traces, err := ListTraceFiles(root)
	if err != nil || len(traces) != 1 {
		t.Fatalf("traces = %+v err = %v", traces, err)
	}
	if loaded, err := LoadTrace(root, traces[0].Path); err != nil || loaded.Name != traceFile.Name {
		t.Fatalf("trace report = %+v err = %v", loaded.Name, err)
	}
}

func TestLoadProfileAndTraceRefuseBadInput(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "empty.pprof"), "")
	write(t, filepath.Join(root, "junk.pprof"), "junk")
	write(t, filepath.Join(root, "trace.out"), "junk")
	write(t, filepath.Join(root, ".git", "cpu.pprof"), "x")
	if err := os.MkdirAll(filepath.Join(root, "dir.pprof"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(filepath.Dir(root), "outside.pprof")
	for _, tc := range []struct{ path, want string }{
		{" ", "no profile selected"},
		{outside, "outside the project"},
		{"missing.pprof", "not found"},
		{"empty.pprof", "invalid or too large"},
		{"dir.pprof", "invalid or too large"},
		{"junk.pprof", "invalid pprof profile"},
	} {
		if _, err := LoadProfile(root, tc.path); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("LoadProfile(%q) err = %v, want %q", tc.path, err, tc.want)
		}
	}
	for _, tc := range []struct{ path, want string }{
		{"", "no trace selected"},
		{outside, "outside the project"},
		{"missing.out", "not found"},
		{"empty.pprof", "invalid or too large"},
		{"trace.out", "invalid Go trace"},
	} {
		if _, err := LoadTrace(root, tc.path); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("LoadTrace(%q) err = %v, want %q", tc.path, err, tc.want)
		}
	}
	if profiles, _ := ListProfileFiles(root); len(profiles) != 1 || profiles[0].Name != "junk.pprof" {
		t.Fatalf("listing must skip empty files and .git: %+v", profiles)
	}
}

func TestToolchainManagerSessionsAndSnapshots(t *testing.T) {
	goBinary, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not on the PATH")
	}
	manager := NewToolchainManager[string]()
	if err := manager.Configure("a", ToolchainConfiguration{GoBinary: goBinary}); err != nil {
		t.Fatal(err)
	}
	if binary, err := manager.GoBinary("a"); err != nil || binary == "" {
		t.Fatalf("GoBinary = %q err = %v", binary, err)
	}
	if !manager.UsesBinary(goBinary) || manager.UsesBinary(filepath.Join(t.TempDir(), "go")) {
		t.Fatal("UsesBinary must match only the configured binary")
	}
	manager.CloseSession("a")
	if manager.UsesBinary(goBinary) {
		t.Fatal("a closed session no longer uses its binary")
	}
	if err := manager.ConfigureGlobal(ToolchainConfiguration{GoBinary: goBinary}); err != nil || !manager.UsesBinary(goBinary) {
		t.Fatalf("global binary: %v", err)
	}

	manager.RestoreDetected(map[string]ToolchainInfo{
		"ok":   {Available: true, GoBinary: goBinary, Version: "go1.99", Error: "stale"},
		"gone": {Available: false},
	})
	snapshot := manager.DetectedSnapshot()
	if len(snapshot) != 1 || snapshot["ok"].Version != "go1.99" || snapshot["ok"].Error != "" {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if info, ok := manager.LastDetected("ok"); !ok || info.GoBinary != goBinary {
		t.Fatalf("restored detection = %+v %v", info, ok)
	}
}

func TestBinaryHelpersOnTheTestExecutable(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if ranges := FileBackedRanges(executable); len(ranges) == 0 {
		t.Fatal("the test binary must have file-backed sections")
	}
	if ranges := FileBackedRanges(filepath.Join(t.TempDir(), "missing")); ranges != nil {
		t.Fatalf("a missing file has no ranges: %v", ranges)
	}
	report := &BinaryReport{}
	ParseNM("  401000        16 T main.main\n  401010        32 T example.com/m/pkg.F\n", report)
	if report.SymbolBytes == 0 || len(report.Packages) == 0 {
		t.Fatalf("report = %+v", report)
	}
	if len(SecurityAnalyzer{}.Rules()) == 0 {
		t.Fatal("the Go security analyzer must declare its rules")
	}
}
