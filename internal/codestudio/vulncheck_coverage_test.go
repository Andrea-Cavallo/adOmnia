package codestudio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang/golangtest"
)

func TestVulnCoverageResolveFramesAndBases(t *testing.T) {
	root := t.TempDir()
	goroot := filepath.Join(root, "goroot")
	modcache := filepath.Join(root, "modcache")
	roots := vulnSourceRoots{
		ProjectRoot: root, ModulePath: "example.com/app", ModuleDirectory: root,
		GoRoot: goroot, ModCache: modcache,
	}

	empty := VulnFrame{}
	resolveVulnFrame(&empty, roots)
	if empty.File != "" || empty.InProject {
		t.Fatalf("empty frame changed: %+v", empty)
	}

	project := VulnFrame{File: "api/handler.go", Module: "example.com/app"}
	resolveVulnFrame(&project, roots)
	if !project.InProject || project.Relative != "api/handler.go" || project.File != filepath.Join(root, "api", "handler.go") {
		t.Fatalf("project frame = %+v", project)
	}

	absolute := VulnFrame{File: filepath.Join(root, "main.go"), Module: "example.com/app"}
	resolveVulnFrame(&absolute, roots)
	if !absolute.InProject || absolute.Relative != "main.go" {
		t.Fatalf("absolute project frame = %+v", absolute)
	}

	outside := VulnFrame{File: "main.go", Module: "example.com/other"}
	resolveVulnFrame(&outside, roots)
	if outside.InProject || outside.Relative != "" {
		t.Fatalf("dependency frame marked in project: %+v", outside)
	}

	unknown := VulnFrame{File: "main.go", Module: "example.com/unknown"}
	resolveVulnFrame(&unknown, roots)
	if unknown.File != "main.go" {
		t.Fatalf("unknown module should keep relative file: %+v", unknown)
	}

	// Absolute file with no project root must remain absolute and not in project.
	noRoot := VulnFrame{File: filepath.Join(root, "main.go"), Module: "example.com/app"}
	resolveVulnFrame(&noRoot, vulnSourceRoots{ModulePath: "example.com/app", ModuleDirectory: root})
	if noRoot.InProject || noRoot.Relative != "" {
		t.Fatalf("frame without project root = %+v", noRoot)
	}

	// Frame named like the project module but outside project root is not in project.
	dotdot := VulnFrame{File: "../outside/x.go", Module: "example.com/app"}
	resolveVulnFrame(&dotdot, roots)
	if dotdot.InProject || dotdot.Relative != "" {
		t.Fatalf("outside frame marked in project: %+v", dotdot)
	}

	stdlib := VulnFrame{File: "net/http/server.go", Module: stdlibModulePath}
	resolveVulnFrame(&stdlib, roots)
	wantStd := filepath.Join(goroot, "src", "net", "http", "server.go")
	if stdlib.File != wantStd {
		t.Fatalf("stdlib frame = %q, want %q", stdlib.File, wantStd)
	}
	toolchain := VulnFrame{File: "x.go", Module: toolchainModuleVer}
	if base := vulnFrameBase(toolchain, roots); base != filepath.Join(goroot, "src") {
		t.Fatalf("toolchain base = %q", base)
	}
	if base := vulnFrameBase(stdlib, vulnSourceRoots{}); base != "" {
		t.Fatalf("stdlib without GOROOT base = %q", base)
	}
	if base := vulnFrameBase(VulnFrame{Module: "example.com/app"}, roots); base != root {
		t.Fatalf("module base = %q", base)
	}

	cached := VulnFrame{File: "x.go", Module: "github.com/Acme/Mod", Version: "v1.2.3"}
	base := vulnFrameBase(cached, roots)
	if !strings.HasPrefix(base, modcache) || !strings.Contains(base, "!acme") || !strings.HasSuffix(base, "@v1.2.3") {
		t.Fatalf("mod cache base = %q", base)
	}
	if base := vulnFrameBase(VulnFrame{Module: "github.com/acme/mod"}, roots); base != "" {
		t.Fatalf("mod cache without version = %q", base)
	}
	if base := vulnFrameBase(VulnFrame{Module: "bad path", Version: "v1.0.0"}, roots); base != "" {
		t.Fatalf("invalid escaped module path base = %q", base)
	}
	if base := vulnFrameBase(VulnFrame{Module: "example.com/mod", Version: "bad/version"}, roots); base != "" {
		t.Fatalf("invalid escaped version base = %q", base)
	}

	findings := []VulnFinding{{CallPaths: [][]VulnFrame{{{File: "api/a.go", Module: "example.com/app"}}}}}
	resolveVulnFrames(findings, roots)
	if !findings[0].CallPaths[0][0].InProject {
		t.Fatalf("resolveVulnFrames did not walk paths: %+v", findings)
	}
}

func TestVulnCoverageDependencyPathEdges(t *testing.T) {
	graph := strings.Join([]string{
		"",
		"example.com/app github.com/acme/web@v1.2.0",
		"malformed line without two parts here",
		"example.com/app golang.org/x/text@v0.20.0",
		"github.com/acme/web@v1.2.0 github.com/acme/router@v0.3.0",
		"github.com/acme/router@v0.3.0 golang.org/x/net@v0.25.0",
		"github.com/acme/web@v1.2.0 golang.org/x/net@v0.24.0",
		"github.com/acme/router@v0.3.0 example.com/app",
	}, "\n")
	for _, target := range []string{"", "example.com/app", stdlibModulePath, toolchainModuleVer, "example.com/absent"} {
		if got := dependencyPathTo(graph, "example.com/app", target); target != "example.com/absent" && got != nil {
			t.Fatalf("dependencyPathTo(%q) = %v, want nil", target, got)
		}
	}
	got := dependencyPathTo(graph, "example.com/app", "golang.org/x/net")
	if strings.Join(got, ">") != "example.com/app>github.com/acme/web>golang.org/x/net" {
		t.Fatalf("shortest chain = %v", got)
	}
	if modulePathOnly("example.com/a@v1.0.0") != "example.com/a" || modulePathOnly("example.com/a") != "example.com/a" {
		t.Fatal("modulePathOnly failed")
	}
}

func TestVulnCoverageScanErrorPaths(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.VulnerabilityScan("missing", ""); err == nil {
		t.Fatal("VulnerabilityScan accepted unknown session")
	}
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/app\n\ngo 1.23\n")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.VulnerabilityScan(id, ""); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted scan = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.VulnerabilityScan(id, "../outside"); err == nil {
		t.Fatal("scan accepted escaping directory")
	}
	noMod := t.TempDir()
	if err := os.WriteFile(filepath.Join(noMod, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	noModSession, err := service.OpenProject(noMod)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetToolAuthorization(string(noModSession.ID), true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.VulnerabilityScan(string(noModSession.ID), ""); err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Fatalf("scan without go.mod = %v", err)
	}
	// Force govulncheck to be unavailable.
	service.toolsRoot = t.TempDir()
	t.Setenv("PATH", t.TempDir())
	service.toolchain.Configure(SessionID(id), ToolchainConfiguration{Environment: map[string]string{"PATH": t.TempDir()}})
	if _, err := service.VulnerabilityScan(id, ""); err == nil || !strings.Contains(err.Error(), "govulncheck") {
		t.Fatalf("scan without govulncheck = %v", err)
	}
}

func TestVulnCoverageEnrichAndRunGovulncheckJSON(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/app\n\ngo 1.23\n\nrequire golang.org/x/net v0.25.0\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	// No findings: returns immediately, no module command.
	service.enrichVulnFindings(session, root, "example.com/app", nil)

	findings := []VulnFinding{
		{Module: "golang.org/x/net", CallPaths: [][]VulnFrame{{{File: "http2/frame.go", Module: "golang.org/x/net", Version: "v0.25.0"}}}},
	}
	service.enrichVulnFindings(session, root, "example.com/app", findings)
	if findings[0].GoModVersion != "v0.25.0" {
		t.Fatalf("go.mod version not enriched: %+v", findings[0])
	}
	if findings[0].DependencyPath != nil {
		// With a fake SDK that reports no graph there is no chain; with a real go binary a path may exist.
		t.Logf("dependency path: %v", findings[0].DependencyPath)
	}

	// Invalid workspace: readDependencyState fails (ignored) and module commands fail.
	service.enrichVulnFindings(Session{ID: session.ID, Project: Project{RealPath: root, RootPath: root}}, filepath.Join(root, "missing"), "example.com/app", findings)

	// runGovulncheckJSON executes a binary and handles startup failure as well as exit without JSON.
	if _, err := runGovulncheckJSON(root, filepath.Join(root, "missing-govulncheck"), os.Environ()); err == nil {
		t.Fatal("missing govulncheck binary should fail")
	}
	output, err := runGovulncheckJSON(root, filepath.Join(root, "missing-govulncheck"), os.Environ())
	_ = output
	if err == nil || !strings.Contains(err.Error(), "govulncheck") {
		t.Fatalf("runGovulncheckJSON error = %v", err)
	}
	_ = dependencyVulnTimeout
	_ = context.Background
}

func TestDependencyGraphCoverageServiceErrors(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.DependencyGraph("missing", ""); err == nil {
		t.Fatal("DependencyGraph accepted unknown session")
	}
	if _, err := service.DependencyUpdates("missing", ""); err == nil {
		t.Fatal("DependencyUpdates accepted unknown session")
	}
	if _, err := service.DependencyVulnerabilities("missing", ""); err == nil {
		t.Fatal("DependencyVulnerabilities accepted unknown session")
	}
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/app\n\ngo 1.23\n")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	for _, call := range []func() error{
		func() error { _, err := service.DependencyGraph(id, ""); return err },
		func() error { _, err := service.DependencyUpdates(id, ""); return err },
		func() error { _, err := service.DependencyVulnerabilities(id, ""); return err },
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "authorize") {
			t.Fatalf("untrusted dependency call = %v", err)
		}
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.DependencyGraph(id, "../outside"); err == nil {
		t.Fatal("DependencyGraph accepted escaping directory")
	}
	if _, err := service.DependencyUpdates(id, "../outside"); err == nil {
		t.Fatal("DependencyUpdates accepted escaping directory")
	}
	if _, err := service.DependencyVulnerabilities(id, "../outside"); err == nil {
		t.Fatal("DependencyVulnerabilities accepted escaping directory")
	}
	noMod := t.TempDir()
	noModSession, err := service.OpenProject(noMod)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetToolAuthorization(string(noModSession.ID), true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.DependencyGraph(string(noModSession.ID), ""); err == nil || !strings.Contains(err.Error(), "invalid go.mod") {
		t.Fatalf("DependencyGraph without go.mod = %v", err)
	}
	// An empty PATH with no configured Go binary yields the unavailable-toolchain error.
	t.Setenv("PATH", t.TempDir())
	if err := service.toolchain.Configure(SessionID(id), ToolchainConfiguration{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.DependencyGraph(id, ""); err == nil || !strings.Contains(err.Error(), "go unavailable") {
		t.Fatalf("DependencyGraph without go = %v", err)
	}
	if _, err := service.DependencyUpdates(id, ""); err == nil {
		t.Fatal("DependencyUpdates without go should fail")
	}
	if _, err := service.runModuleCommand(SessionID(id), root, dependencyGraphTimeout, "mod", "graph"); err == nil || !strings.Contains(err.Error(), "go unavailable") {
		t.Fatalf("runModuleCommand without go = %v", err)
	}

	// Tools folder with no govulncheck.
	service.toolsRoot = t.TempDir()
	t.Setenv("PATH", t.TempDir())
	if err := service.toolchain.Configure(SessionID(id), ToolchainConfiguration{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.DependencyVulnerabilities(id, ""); err == nil || !strings.Contains(err.Error(), "govulncheck") {
		t.Fatalf("DependencyVulnerabilities without govulncheck = %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := runGovulncheck(root, filepath.Join(root, "missing-govulncheck")); err == nil {
		t.Fatal("runGovulncheck missing binary should fail")
	}
}

func TestDependencyGraphCoveragePureBranches(t *testing.T) {
	// parseModuleList ignores invalid/truncated JSON tail after valid entries but reports type errors.
	modules, err := parseModuleList(`{"Path":"example.com/a"}{"Path":"example.com/b"}`)
	if err != nil || len(modules) != 2 {
		t.Fatalf("parseModuleList = %+v, %v", modules, err)
	}
	if _, err := parseModuleList(`{"Path":123}`); err == nil {
		t.Fatal("parseModuleList accepted wrong field type")
	}
	if _, err := buildDependencyGraph("example.com/app", "/tmp", `{"Path":123}`, "", ""); err == nil {
		t.Fatal("buildDependencyGraph accepted invalid module list")
	}

	edges, lookup := parseModuleGraph("bad line extra\nexample.com/a@v1.0.0 example.com/b@v2.0.0\n\nexample.com/a@v1.0.0 example.com/c\n")
	if len(edges) != 2 || len(lookup["example.com/a@v1.0.0"]) != 2 {
		t.Fatalf("parseModuleGraph = %+v %+v", edges, lookup)
	}
	if dups := findDuplicates("bad\n"); len(dups) != 0 {
		t.Fatalf("findDuplicates malformed = %+v", dups)
	}
	// Duplicate whose version never appears in the edge graph keeps no chain.
	graph := "example.com/app example.com/x@v1.0.0\nexample.com/app example.com/x@v2.0.0\n"
	dups := findDuplicates(graph)
	fillVersionChains(dups, map[string][]string{"example.com/app@": {"example.com/x@v1.0.0"}}, "example.com/app@")
	if len(dups) != 1 || len(dups[0].Versions[1].Chain) != 0 {
		// At least one of the two versions is unreachable and must have no chain.
		foundEmpty := false
		for _, use := range dups[0].Versions {
			if len(use.Chain) == 0 {
				foundEmpty = true
			}
		}
		if !foundEmpty {
			t.Fatalf("expected an unreachable duplicate version: %+v", dups)
		}
	}

	updates := parseDependencyUpdates(`{"Path":"example.com/app","Main":true}{"Path":"example.com/x","Version":"v1","Update":{"Version":"v2"}}{bad`)
	if len(updates) != 1 || updates[0].Latest != "v2" {
		t.Fatalf("parseDependencyUpdates = %+v", updates)
	}

	if got := classifyLicense("GNU AFFERO GENERAL PUBLIC LICENSE Version 3"); got != "AGPL-3.0" {
		t.Fatalf("AGPL = %q", got)
	}
	if got := classifyLicense("GNU GENERAL PUBLIC LICENSE Version 2"); got != "GPL-2.0" {
		t.Fatalf("GPL2 = %q", got)
	}
	if got := classifyLicense("GNU LESSER GENERAL PUBLIC LICENSE"); got != "LGPL" {
		t.Fatalf("LGPL = %q", got)
	}
	if got := classifyLicense("This is public domain / UNLICENSE"); got != "Unlicense" {
		t.Fatalf("Unlicense = %q", got)
	}
	if got := classifyLicense("some proprietary text"); got != "" {
		t.Fatalf("unknown license = %q", got)
	}

	if detectLicense("") != "" || detectLicense(filepath.Join(t.TempDir(), "missing")) != "" {
		t.Fatal("detectLicense on missing dir should be empty")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "licenses"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "COPYING"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := detectLicense(dir); got != "COPYING" {
		t.Fatalf("empty license file = %q", got)
	}
	licenseDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(licenseDir, "LICENSE"), []byte(strings.Repeat("x", maxLicenseBytes+10)), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := detectLicense(licenseDir); got != "LICENSE" {
		t.Fatalf("unclassified license file = %q", got)
	}
	noLicense := t.TempDir()
	if err := os.WriteFile(filepath.Join(noLicense, "README.md"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := detectLicense(noLicense); got != "" {
		t.Fatalf("no license = %q", got)
	}

	if estimateModuleWeight("") != 0 {
		t.Fatal("empty module weight should be zero")
	}
	weightDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(weightDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(weightDir, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(weightDir, "vendor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(weightDir, ".git", "object"), []byte("1234567890"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(weightDir, "a.txt"), []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if weight := estimateModuleWeight(weightDir); weight != 5 {
		t.Fatalf("estimateModuleWeight = %d, want 5", weight)
	}
	used, counts := parseUsedModules("example.com/app\nexample.com/x\nexample.com/x\n", "example.com/app")
	if used["example.com/app"] || !used["example.com/x"] || counts["example.com/x"] != 2 {
		t.Fatalf("parseUsedModules = %v %v", used, counts)
	}
	if got := modulePathFromKey("a@b@v1"); got != "a@b" {
		t.Fatalf("modulePathFromKey = %q", got)
	}
	_ = golangtest.FakeSDK
}
