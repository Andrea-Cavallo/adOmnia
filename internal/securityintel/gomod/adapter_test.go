package gomod

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/securityintel"
	"github.com/Andrea-Cavallo/adOmnia/internal/securityintel/govuln"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverFindsModulesAndSkipsGeneratedFolders(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/app\n\ngo 1.22\n")
	writeFile(t, filepath.Join(root, "tools", "go.mod"), "this is not a go.mod\n")
	for _, skipped := range []string{"vendor", "node_modules", "testdata", ".git"} {
		writeFile(t, filepath.Join(root, skipped, "go.mod"), "module skipped\n")
	}
	adapter := New()
	if adapter.Ecosystem() != securityintel.EcosystemGo {
		t.Fatal("ecosystem")
	}
	targets, err := adapter.Discover(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 {
		t.Fatalf("targets = %+v", targets)
	}
	if targets[0].Name != "example.com/app" || targets[0].Root != root {
		t.Fatalf("root target = %+v", targets[0])
	}
	if targets[1].Name != "tools" {
		t.Fatalf("an unparseable go.mod falls back to the folder name: %+v", targets[1])
	}
}

func TestResolveAppliesReplacesWorkspaceAndStdlib(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.work"), `go 1.22

use ./app

replace example.com/fromwork => example.com/fork v1.9.0
`)
	manifest := filepath.Join(root, "app", "go.mod")
	writeFile(t, manifest, `module example.com/app

go 1.22.3

require (
	example.com/direct v1.0.0
	example.com/indirect v0.3.0 // indirect
	example.com/local v1.1.0
	example.com/pinned v1.0.0
	example.com/fromwork v1.0.0
)

replace example.com/local => ../local

replace example.com/pinned v1.0.0 => example.com/pinned v1.0.1

exclude example.com/direct v0.9.0
`)
	resolution, err := New().Resolve(context.Background(), securityintel.Target{Manifest: manifest}, securityintel.ResolveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]securityintel.Component{}
	for _, component := range resolution.Components {
		byName[component.Name] = component
	}
	if len(byName) != 6 {
		t.Fatalf("components = %+v", resolution.Components)
	}
	if direct := byName["example.com/direct"]; !direct.Direct || direct.Origin != securityintel.OriginDeclared || direct.DependencyPath[0] != "example.com/app" {
		t.Fatalf("direct = %+v", direct)
	}
	if indirect := byName["example.com/indirect"]; indirect.Direct || indirect.Origin != securityintel.OriginTransitive {
		t.Fatalf("indirect = %+v", indirect)
	}
	if local := byName["example.com/local"]; local.Replace != "../local" || local.Version != "0.0.0-replaced" {
		t.Fatalf("local replace = %+v", local)
	}
	if pinned := byName["example.com/pinned"]; pinned.Version != "v1.0.1" {
		t.Fatalf("versioned replace = %+v", pinned)
	}
	if fromWork := byName["example.com/fromwork"]; fromWork.Replace != "example.com/fork" || fromWork.Version != "v1.9.0" {
		t.Fatalf("go.work replace = %+v", fromWork)
	}
	if stdlib := byName[govuln.StdlibModulePath]; stdlib.Version != "1.22.3" || stdlib.Origin != securityintel.OriginToolchain {
		t.Fatalf("stdlib = %+v", stdlib)
	}
	if len(resolution.Warnings) != 1 || !strings.Contains(resolution.Warnings[0], "example.com/direct@v0.9.0 is excluded") {
		t.Fatalf("warnings = %v", resolution.Warnings)
	}
	for index := 1; index < len(resolution.Components); index++ {
		if resolution.Components[index-1].Name > resolution.Components[index].Name {
			t.Fatal("components must be sorted by name")
		}
	}
}

func TestResolveErrorsAndBrokenWorkspace(t *testing.T) {
	root := t.TempDir()
	if _, err := New().Resolve(context.Background(), securityintel.Target{Manifest: filepath.Join(root, "go.mod")}, securityintel.ResolveOptions{}); err == nil {
		t.Fatal("missing go.mod must fail")
	}
	broken := filepath.Join(root, "broken", "go.mod")
	writeFile(t, broken, "module\nrequire (\n")
	if _, err := New().Resolve(context.Background(), securityintel.Target{Manifest: broken}, securityintel.ResolveOptions{}); err == nil || !strings.Contains(err.Error(), "parse") {
		t.Fatalf("unparseable go.mod err = %v", err)
	}
	replaces, warnings := readWorkspace(filepath.Join(root, "missing.work"))
	if replaces != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "could not be read") {
		t.Fatalf("missing go.work = %v %v", replaces, warnings)
	}
	badWork := filepath.Join(root, "bad.work")
	writeFile(t, badWork, "use (\n")
	if _, warnings := readWorkspace(badWork); len(warnings) != 1 || !strings.Contains(warnings[0], "could not be parsed") {
		t.Fatalf("bad go.work warnings = %v", warnings)
	}
	if _, found := lookupReplace(nil, nil, "x", "v1"); found {
		t.Fatal("no replaces means no match")
	}
}

func TestAnalyzeReachabilityWithoutProcessesOrTool(t *testing.T) {
	findings := []securityintel.Finding{{Advisory: securityintel.Advisory{ID: "GO-1"}}}
	evidence, err := New().AnalyzeReachability(context.Background(), securityintel.Target{}, findings, securityintel.ResolveOptions{})
	if err != nil || len(evidence) != 1 || evidence[0].Method != "none" || evidence[0].Note == "" {
		t.Fatalf("no authorization = %+v %v", evidence, err)
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("GOPATH", t.TempDir())
	t.Setenv("GOBIN", "")
	_, err = New().AnalyzeReachability(context.Background(), securityintel.Target{}, findings, securityintel.ResolveOptions{AllowProcesses: true})
	if err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("missing govulncheck err = %v", err)
	}
}

func TestAnalyzeReachabilityTranslatesGovulncheckFindings(t *testing.T) {
	directory := t.TempDir()
	stream := filepath.Join(directory, "stream.json")
	writeFile(t, stream, `{"config":{"scanner_version":"v1"}}
{"osv":{"id":"GO-2024-0001","aliases":["CVE-2024-0001"]}}
{"osv":{"id":"GO-2024-0002"}}
{"osv":{"id":"GO-2024-0003"}}
{"finding":{"osv":"GO-2024-0001","trace":[{"module":"example.com/lib","package":"example.com/lib","function":"Parse","position":{"filename":"lib.go","line":3}},{"module":"example.com/app","package":"example.com/app","function":"main"}]}}
{"finding":{"osv":"GO-2024-0002","trace":[{"module":"example.com/lib","package":"example.com/lib"}]}}
{"finding":{"osv":"GO-2024-0003","trace":[{"module":"example.com/lib"}]}}
`)
	argsFile := filepath.Join(directory, "args.txt")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_GOVULNCHECK", "stream")
	t.Setenv("FAKE_GOVULNCHECK_STREAM", stream)
	t.Setenv("FAKE_GOVULNCHECK_ARGS", argsFile)

	findings := []securityintel.Finding{
		{Advisory: securityintel.Advisory{ID: "CVE-2024-0001"}},
		{Advisory: securityintel.Advisory{ID: "GO-2024-0002"}},
		{Advisory: securityintel.Advisory{ID: "GO-2024-0003"}},
		{Advisory: securityintel.Advisory{ID: "GO-2024-0099"}, Component: securityintel.Component{Name: "stdlib"}},
		{Advisory: securityintel.Advisory{ID: "GO-2024-0098"}, Component: securityintel.Component{Name: "example.com/x"}},
		{Advisory: securityintel.Advisory{ID: "GHSA-1"}},
	}
	adapter := &Adapter{GovulncheckExecutable: self}
	evidence, err := adapter.AnalyzeReachability(context.Background(), securityintel.Target{Root: directory}, findings, securityintel.ResolveOptions{
		AllowProcesses: true, BuildTags: "integration", Environment: []string{"CGO_ENABLED=0"}, GOOS: "linux", GOARCH: "amd64",
	})
	if err != nil {
		t.Fatalf("AnalyzeReachability: %v", err)
	}
	called := evidence[0]
	if called.Method != "govulncheck-symbol" || !called.Confirmed || len(called.CallPaths) != 1 || called.CallPaths[0][0].Function != "main" {
		t.Fatalf("called evidence = %+v", called)
	}
	if evidence[1].Method != "govulncheck-imports" || evidence[1].Confirmed {
		t.Fatalf("imported evidence = %+v", evidence[1])
	}
	if evidence[2].Method != "govulncheck-required" {
		t.Fatalf("required evidence = %+v", evidence[2])
	}
	if !strings.Contains(evidence[3].Why, "already includes the fix") ||
		!strings.Contains(evidence[4].Why, "not part of the build") ||
		!strings.Contains(evidence[5].Why, "Not in the Go vulnerability database") {
		t.Fatalf("reasons = %q | %q | %q", evidence[3].Why, evidence[4].Why, evidence[5].Why)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "-json -tags integration ./...") || !strings.HasSuffix(string(args), "|linux") {
		t.Fatalf("govulncheck invocation = %q", args)
	}
}

func TestAnalyzeReachabilityRejectsUnparseableOutput(t *testing.T) {
	directory := t.TempDir()
	stream := filepath.Join(directory, "stream.json")
	writeFile(t, stream, `"finding" but not json`)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_GOVULNCHECK", "stream")
	t.Setenv("FAKE_GOVULNCHECK_STREAM", stream)
	adapter := &Adapter{GovulncheckExecutable: self}
	_, err = adapter.AnalyzeReachability(context.Background(), securityintel.Target{Root: directory},
		[]securityintel.Finding{{Advisory: securityintel.Advisory{ID: "GO-1"}}}, securityintel.ResolveOptions{AllowProcesses: true})
	if err == nil || !strings.Contains(err.Error(), "unrecognized govulncheck output") {
		t.Fatalf("err = %v", err)
	}
}

func TestFindGovulncheckPrefersGoInstallDirectories(t *testing.T) {
	bin := t.TempDir()
	name := "govulncheck"
	if filepath.Separator == '\\' {
		name = "govulncheck.exe"
	}
	candidate := filepath.Join(bin, name)
	writeFile(t, candidate, "")
	t.Setenv("GOBIN", bin)
	if got := findGovulncheck(); got != candidate {
		t.Fatalf("findGovulncheck = %q, want %q", got, candidate)
	}
}

func TestVerifyStepsAndHelpers(t *testing.T) {
	target := securityintel.Target{Root: "/work"}
	component := securityintel.Component{Name: "example.com/lib"}
	steps := New().VerifySteps(target, component, "v1.2.4", securityintel.ResolveOptions{Offline: true})
	if len(steps) != 3 || steps[0].ID != "checksums" || steps[1].ID != "build" || steps[2].ID != "test" {
		t.Fatalf("steps = %+v", steps)
	}
	for _, step := range steps {
		if !step.RequiresProcess || step.Dir != "/work" || len(step.Env) != 1 || step.Env[0] != "GOPROXY=off" {
			t.Fatalf("step = %+v", step)
		}
	}
	if online := New().VerifySteps(target, component, "v1.2.4", securityintel.ResolveOptions{}); len(online[0].Env) != 0 {
		t.Fatalf("online steps must not force GOPROXY=off: %+v", online[0].Env)
	}
	tests := []struct{ current, fixed, want string }{
		{"v1.2.3", "v1.2.4", securityintel.CompatibilityPatch},
		{"v1.2.3", "v1.3.0", securityintel.CompatibilityMinor},
		{"v1.2.3", "v2.0.0", securityintel.CompatibilityMajor},
		{"1.2.3", "v1.2.4", securityintel.CompatibilityUnknown},
	}
	for _, tt := range tests {
		if got := SemverCompatible(tt.current, tt.fixed); got != tt.want {
			t.Errorf("SemverCompatible(%s,%s) = %s", tt.current, tt.fixed, got)
		}
	}
	escaped, err := ModulePathEscaped("github.com/Azure/sdk")
	if err != nil || escaped != "github.com/!azure/sdk" {
		t.Fatalf("ModulePathEscaped = %q %v", escaped, err)
	}
	if firstLine("a\nb") != "a" || firstLine("a") != "a" {
		t.Fatal("firstLine")
	}
	if identityOf(securityintel.Finding{Advisory: securityintel.Advisory{Aliases: []string{"CVE-2024-1"}}}) != "CVE-2024-1" {
		t.Fatal("identityOf must fall back to the canonical id")
	}
}
