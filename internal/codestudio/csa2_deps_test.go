package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

func TestCSA2GoModEditArgumentsAndRetractions(t *testing.T) {
	validModule := "example.com/demo"
	cases := []struct {
		action  string
		request DependencyActionRequest
		want    string
		wantOK  bool
		wantErr bool
	}{
		{"goversion", DependencyActionRequest{Version: "1.23"}, "mod edit -go=1.23", true, false},
		{"goversion", DependencyActionRequest{Version: "1.23.4"}, "mod edit -go=1.23.4", true, false},
		{"goversion", DependencyActionRequest{Version: "1.23rc1"}, "mod edit -go=1.23rc1", true, false},
		{"goversion", DependencyActionRequest{Version: "go1.23"}, "", true, true},
		{"goversion", DependencyActionRequest{Version: "1"}, "", true, true},
		{"toolchain", DependencyActionRequest{Version: "go1.23.4"}, "mod edit -toolchain=go1.23.4", true, false},
		{"toolchain", DependencyActionRequest{Version: "go1.23.4-custom"}, "mod edit -toolchain=go1.23.4-custom", true, false},
		{"toolchain", DependencyActionRequest{Version: "none"}, "mod edit -toolchain=none", true, false},
		{"toolchain", DependencyActionRequest{Version: "latest"}, "", true, true},
		{"module", DependencyActionRequest{ModulePath: validModule}, "mod edit -module=" + validModule, true, false},
		{"module", DependencyActionRequest{ModulePath: "bad path"}, "", true, true},
		{"module", DependencyActionRequest{ModulePath: "example.com//x"}, "", true, true},
		{"retract", DependencyActionRequest{Version: "v1.2.3"}, "mod edit -retract=v1.2.3", true, false},
		{"dropretract", DependencyActionRequest{Version: "[v1.0.0, v1.2.0]"}, "mod edit -dropretract=[v1.0.0, v1.2.0]", true, false},
		{"retract", DependencyActionRequest{Version: "[v1.0.0,v1.2.0"}, "", true, true},
		{"retract", DependencyActionRequest{Version: "not-semver"}, "", true, true},
		{"other", DependencyActionRequest{}, "", false, false},
	}
	for _, tc := range cases {
		args, ok, err := goModEditArguments(tc.action, tc.request)
		if ok != tc.wantOK || (err != nil) != tc.wantErr || strings.Join(args, " ") != tc.want {
			t.Fatalf("goModEditArguments(%s, %+v) = %v, %v, %v", tc.action, tc.request, args, ok, err)
		}
	}
	for _, value := range []string{"v1.2.3", "v1.2.3-alpha.1+build", "[v1.0.0,v1.2.0]", "[ v1.0.0 , v1.2.0 ]"} {
		if !validRetraction(value) {
			t.Fatalf("validRetraction(%q) = false", value)
		}
	}
	for _, value := range []string{"", "v1.2", "[v1.0.0]", "[v1.0.0,]", "v1.0.0,v1.2.0", "[bad,v1.2.0]"} {
		if validRetraction(value) {
			t.Fatalf("validRetraction(%q) = true", value)
		}
	}
}

func TestCSA2DependencyArgumentsEdges(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/app\n")
	writeFixtureFile(t, root, "sub/go.mod", "module example.com/sub\n")
	cases := []struct {
		request DependencyActionRequest
		want    string
		wantErr bool
	}{
		{DependencyActionRequest{Action: "download", ModulePath: "bad path"}, "", true},
		{DependencyActionRequest{Action: "updateall"}, "get -u ./...", false},
		{DependencyActionRequest{Action: "TIDY"}, "mod tidy", false},
		{DependencyActionRequest{Action: "tidydiff"}, "mod tidy -diff", false},
		{DependencyActionRequest{Action: "verify"}, "mod verify", false},
		{DependencyActionRequest{Action: "delete", ModulePath: "example.com/x"}, "", true},
		{DependencyActionRequest{Action: "remove", ModulePath: "bad path"}, "", true},
		{DependencyActionRequest{Action: "dropreplace", ModulePath: "example.com/x"}, "mod edit -dropreplace=example.com/x", false},
		{DependencyActionRequest{Action: "exclude", ModulePath: "example.com/x", Version: "v1.0.0"}, "mod edit -exclude=example.com/x@v1.0.0", false},
		{DependencyActionRequest{Action: "dropexclude", ModulePath: "example.com/x", Version: "v1.0.0"}, "mod edit -dropexclude=example.com/x@v1.0.0", false},
		{DependencyActionRequest{Action: "exclude", ModulePath: "example.com/x", Version: "bad"}, "", true},
		{DependencyActionRequest{Action: "replace", ModulePath: "example.com/x", LocalPath: "sub"}, "mod edit -replace=example.com/x=./sub", false},
		{DependencyActionRequest{Action: "replace", ModulePath: "example.com/x", LocalPath: ""}, "", true},
		{DependencyActionRequest{Action: "replace", ModulePath: "example.com/x", LocalPath: filepath.Join(root, "a=b")}, "", true},
		{DependencyActionRequest{Action: "add", ModulePath: "example.com/x"}, "get example.com/x@latest", false},
		{DependencyActionRequest{Action: "update", ModulePath: "example.com/x", Version: "v1.2.3"}, "get example.com/x@v1.2.3", false},
		{DependencyActionRequest{Action: "add", ModulePath: "example.com/x", Version: "bad version"}, "", true},
		{DependencyActionRequest{Action: "goversion", Version: "1.24"}, "mod edit -go=1.24", false},
		{DependencyActionRequest{Action: "unknown", ModulePath: "example.com/x"}, "", true},
		{DependencyActionRequest{Action: "download", ModulePath: "example.com/x"}, "mod download example.com/x", false},
	}
	for _, tc := range cases {
		args, err := dependencyArguments(tc.request, root)
		if (err != nil) != tc.wantErr || (!tc.wantErr && strings.Join(args, " ") != tc.want) {
			t.Fatalf("dependencyArguments(%+v) = %v, %v; want %q err=%v", tc.request, args, err, tc.want, tc.wantErr)
		}
	}

	// localReplacementPath validation.
	workspace := t.TempDir()
	projectDir := filepath.Join(workspace, "app")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, workspace, "lib/go.mod", "module example.com/lib\n")
	if _, err := localReplacementPath(projectDir, "   "); err == nil {
		t.Fatal("empty local replacement accepted")
	}
	if _, err := localReplacementPath(projectDir, "../lib"); err != nil {
		t.Fatal(err)
	}
	if _, err := localReplacementPath(projectDir, "../missing"); err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Fatalf("missing go.mod replacement = %v", err)
	}
	absLib := filepath.Join(workspace, "lib")
	if got, err := localReplacementPath(projectDir, absLib); err != nil || got != "../lib" {
		t.Fatalf("absolute replacement = %q, %v", got, err)
	}
	// Same-folder replacement becomes ./<name>? A module inside the module dir must not start with ".".
	writeFixtureFile(t, projectDir, "sub/go.mod", "module example.com/sub\n")
	if got, err := localReplacementPath(projectDir, "sub"); err != nil || got != "./sub" {
		t.Fatalf("relative replacement = %q, %v", got, err)
	}

	// parseModuleVersions.
	if _, err := parseModuleVersions("not json"); err == nil {
		t.Fatal("invalid go list JSON accepted")
	}
	versions, err := parseModuleVersions(`{"Versions":["v1.0.0","v1.1.0","v1.2.0"]}`)
	if err != nil || strings.Join(versions, ",") != "v1.2.0,v1.1.0,v1.0.0" {
		t.Fatalf("parseModuleVersions = %v, %v", versions, err)
	}
	single, err := parseModuleVersions(`{"Version":"v2.0.0"}`)
	if err != nil || len(single) != 1 || single[0] != "v2.0.0" {
		t.Fatalf("parseModuleVersions single = %v, %v", single, err)
	}
	empty, err := parseModuleVersions(`{}`)
	if err != nil || len(empty) != 0 {
		t.Fatalf("parseModuleVersions empty = %v, %v", empty, err)
	}
}

func TestCSA2ReadDependencyStateErrorsAndFields(t *testing.T) {
	missing := t.TempDir()
	if _, err := readDependencyState(testSession(missing).Project, ""); err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Fatalf("missing go.mod = %v", err)
	}
	invalid := t.TempDir()
	writeFixtureFile(t, invalid, "go.mod", "not a valid go.mod file\n")
	if _, err := readDependencyState(testSession(invalid).Project, ""); err == nil || !strings.Contains(err.Error(), "invalid go.mod") {
		t.Fatalf("invalid go.mod = %v", err)
	}
	if _, err := readDependencyState(testSession(invalid).Project, "missing-dir"); err == nil {
		t.Fatal("missing directory accepted")
	}
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", `module example.com/full

go 1.23.1

toolchain go1.23.4

require example.com/dep v1.2.3

exclude example.com/dep v1.0.0

replace example.com/dep => example.com/fork v1.4.0

replace example.com/local => ../local

retract [v1.0.0, v1.0.5]
retract v1.1.0 // broken
`)
	state, err := readDependencyState(testSession(root).Project, "")
	if err != nil {
		t.Fatal(err)
	}
	if state.ModulePath != "example.com/full" || state.GoVersion != "1.23.1" || state.Toolchain != "go1.23.4" {
		t.Fatalf("state header = %+v", state)
	}
	if len(state.Excludes) != 1 || state.Excludes[0].Version != "v1.0.0" || len(state.Retracts) != 2 || state.Retracts[0].Low != "v1.0.0" || state.Retracts[1].Rationale != "broken" {
		t.Fatalf("state directives = %+v %+v", state.Excludes, state.Retracts)
	}
	if len(state.Replacements) != 2 || state.Replacements[0].Local || !state.Replacements[1].Local {
		t.Fatalf("state replacements = %+v", state.Replacements)
	}
}

func TestCSA2ListModuleVersionsAndRenameErrors(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.ListModuleVersions("missing", "", "example.com/x"); err == nil {
		t.Fatal("ListModuleVersions accepted unknown session")
	}
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/app\n")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.ListModuleVersions(id, "", "example.com/x"); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted ListModuleVersions = %v", err)
	}
	if _, err := service.RenameGoModule(id, "", "example.com/app", "example.com/next", ""); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted RenameGoModule = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ListModuleVersions(id, "", "bad path"); err == nil || !strings.Contains(err.Error(), "invalid module path") {
		t.Fatalf("invalid module path versions = %v", err)
	}
	if _, err := service.ListModuleVersions(id, "missing", "example.com/x"); err == nil {
		t.Fatal("missing module directory accepted")
	}
	// No Go SDK: the module command fails cleanly.
	t.Setenv("PATH", t.TempDir())
	service.toolchain.Configure(session.ID, ToolchainConfiguration{Environment: map[string]string{"PATH": t.TempDir()}})
	if _, err := service.ListModuleVersions(id, "", "example.com/x"); err == nil || !strings.Contains(err.Error(), "go unavailable") {
		t.Fatalf("ListModuleVersions without go = %v", err)
	}
	if _, err := service.RenameGoModule(id, "missing", "example.com/app", "example.com/next", ""); err == nil {
		t.Fatal("RenameGoModule accepted missing directory")
	}
}

func TestCSA2DependencySourceResolutionEdges(t *testing.T) {
	if _, err := resolveDependencySource(testSession(t.TempDir()).Project, "", "bad path", ""); err == nil {
		t.Fatal("invalid module path accepted")
	}
	noMod := t.TempDir()
	if _, err := resolveDependencySource(testSession(noMod).Project, "", "example.com/dep", ""); err == nil {
		t.Fatal("missing go.mod accepted")
	}
	workspace := t.TempDir()
	app := filepath.Join(workspace, "app")
	writeFixtureFile(t, app, "go.mod", `module example.com/app

go 1.22

require (
	example.com/dep v1.2.3
	example.com/missingreplace v1.0.0
	example.com/notrequired v1.0.0
)

replace example.com/missingreplace => ../gone

replace example.com/dep => example.com/fork v1.4.0
`)
	project := testSession(app).Project

	missingReplace, err := resolveDependencySource(project, "", "example.com/missingreplace", "")
	if err != nil || missingReplace.Found || missingReplace.Reason != "the local replacement folder does not exist" || !missingReplace.Replaced {
		t.Fatalf("missing local replace = %+v, %v", missingReplace, err)
	}
	noCache, err := resolveDependencySource(project, "", "example.com/dep", "")
	if err != nil || !noCache.Found || noCache.Downloaded || noCache.Version != "v1.4.0" || !strings.Contains(noCache.Reason, "Go SDK") || !noCache.Replaced {
		t.Fatalf("remote replacement without cache = %+v, %v", noCache, err)
	}
	modCache := t.TempDir()
	cached := filepath.Join(modCache, "example.com", "fork@v1.4.0")
	writeFixtureFile(t, cached, "go.mod", "module example.com/fork\n")
	writeFixtureFile(t, cached, "pkg/lib.go", "package pkg\n")
	writeFixtureFile(t, cached, ".hidden/secret.go", "package hidden\n")
	writeFixtureFile(t, cached, "vendor/v.go", "package vendor\n")
	writeFixtureFile(t, cached, "node_modules/n.js", "x")
	writeFixtureFile(t, cached, "README.md", "# readme\n")
	writeFixtureFile(t, cached, "main.go", "package fork\n")
	found, err := resolveDependencySource(project, "", "example.com/dep", modCache)
	if err != nil || !found.Found || !found.Downloaded || found.Version != "v1.4.0" || found.Kind != "module-cache" {
		t.Fatalf("remote replacement in cache = %+v, %v", found, err)
	}
	if strings.HasSuffix(found.EntryFile, "doc.go") || !strings.HasSuffix(found.EntryFile, "main.go") {
		t.Fatalf("entry file = %q", found.EntryFile)
	}
	for _, file := range found.Files {
		if strings.HasPrefix(file.Path, ".hidden") || strings.HasPrefix(file.Path, "vendor") || strings.HasPrefix(file.Path, "node_modules") {
			t.Fatalf("excluded file listed: %+v", found.Files)
		}
	}
	notRequired, err := resolveDependencySource(project, "", "example.com/unknown", "")
	if err != nil || notRequired.Found || !strings.Contains(notRequired.Reason, "not required") {
		t.Fatalf("not required = %+v, %v", notRequired, err)
	}
	// Module required but not downloaded into the cache.
	notDownloaded, err := resolveDependencySource(project, "", "example.com/notrequired", modCache)
	if err != nil || !notDownloaded.Found || notDownloaded.Downloaded || !strings.Contains(notDownloaded.Reason, "not in the Go module cache") {
		t.Fatalf("not downloaded = %+v, %v", notDownloaded, err)
	}
}

func TestCSA2DependencySourceHelpersAndDirectories(t *testing.T) {
	// dependencyEntryFile preferences.
	root := t.TempDir()
	writeFixtureFile(t, root, "README.md", "x")
	writeFixtureFile(t, root, "go.mod", "module example.com/e\n")
	writeFixtureFile(t, root, "pkg/a.go", "package pkg\n")
	writeFixtureFile(t, root, "pkg/a_test.go", "package pkg\n")
	writeFixtureFile(t, root, "root_test.go", "package e\n")
	writeFixtureFile(t, root, "root.go", "package e\n")
	files := dependencySourceFiles(root)
	if entry := dependencyEntryFile(root, files); !strings.HasSuffix(entry, "root.go") {
		t.Fatalf("entry root go = %q", entry)
	}
	if entry := dependencyEntryFile(root, []DependencySourceFile{{Path: "pkg/a.go"}}); !strings.HasSuffix(entry, filepath.Join("pkg", "a.go")) {
		t.Fatalf("entry nested go = %q", entry)
	}
	if entry := dependencyEntryFile(root, []DependencySourceFile{{Path: "go.mod"}}); !strings.HasSuffix(entry, "go.mod") {
		t.Fatalf("entry go.mod = %q", entry)
	}
	if entry := dependencyEntryFile(root, []DependencySourceFile{{Path: "README.md"}}); !strings.HasSuffix(entry, "README.md") {
		t.Fatalf("entry first = %q", entry)
	}
	if entry := dependencyEntryFile(root, nil); entry != "" {
		t.Fatalf("entry empty = %q", entry)
	}
	priority := t.TempDir()
	writeFixtureFile(t, priority, "doc.go", "package x\n")
	writeFixtureFile(t, priority, "main.go", "package main\n")
	if entry := dependencyEntryFile(priority, dependencySourceFiles(priority)); !strings.HasSuffix(entry, "doc.go") {
		t.Fatalf("entry preference = %q", entry)
	}
	initDir := t.TempDir()
	writeFixtureFile(t, initDir, "__init__.py", "")
	if entry := dependencyEntryFile(initDir, dependencySourceFiles(initDir)); !strings.HasSuffix(entry, "__init__.py") {
		t.Fatalf("entry python = %q", entry)
	}

	// dependencySourceName filtering.
	for _, name := range []string{"main.go", "go.mod", "README", "license.txt", "COPYING", "NOTICE", "AUTHORS", "app.py", "x.c", "x.hpp", "x.cmake", "x.def"} {
		if !dependencySourceName(name) {
			t.Fatalf("dependencySourceName(%q) = false", name)
		}
	}
	for _, name := range []string{"binary.exe", "image.png", "x.so", "Makefile", "lib.rs"} {
		if dependencySourceName(name) {
			t.Fatalf("dependencySourceName(%q) = true", name)
		}
	}

	// projectRelativePath.
	proj := testSession(root).Project
	if got := projectRelativePath(proj, ""); got != "" {
		t.Fatalf("empty relative = %q", got)
	}
	if got := projectRelativePath(proj, root); got != "" {
		t.Fatalf("root relative = %q", got)
	}
	if got := projectRelativePath(proj, filepath.Join(root, "pkg", "a.go")); got != "pkg/a.go" {
		t.Fatalf("nested relative = %q", got)
	}
	outside := filepath.Join(t.TempDir(), "x.go")
	if got := projectRelativePath(proj, outside); got != "" {
		t.Fatalf("outside relative = %q", got)
	}
	// RootPath fallback when RealPath is different.
	alt := Project{RealPath: csa2TempDir(t), RootPath: root}
	if got := projectRelativePath(alt, filepath.Join(root, "pkg", "a.go")); got != "pkg/a.go" {
		t.Fatalf("RootPath relative = %q", got)
	}

	// describeDependencyDirectory marks inside-project sources as project kind.
	describe := describeDependencyDirectory(proj, DependencySource{ModulePath: "example.com/x", Files: []DependencySourceFile{}}, filepath.Join(root, "pkg"), "local")
	if describe.Kind != "project" || describe.RelativeDir != "pkg" || describe.EntryRelative == "" {
		t.Fatalf("describe inside project = %+v", describe)
	}
	describe = describeDependencyDirectory(proj, DependencySource{ModulePath: "example.com/x", Files: []DependencySourceFile{}}, t.TempDir(), "module-cache")
	if describe.Kind != "module-cache" || describe.RelativeDir != "" {
		t.Fatalf("describe outside project = %+v", describe)
	}

	// localDependencyRoots falls back to the project root go.mod and skips missing targets.
	fallback := t.TempDir()
	writeFixtureFile(t, fallback, "go.mod", "module example.com/app\n\nreplace example.com/a => ./lib\n\nreplace example.com/b => ./missing\n")
	writeFixtureFile(t, fallback, "lib/go.mod", "module example.com/a\n")
	roots := localDependencyRoots(testSession(fallback).Project)
	resolvedLib, _ := filepath.EvalSymlinks(filepath.Join(fallback, "lib"))
	if len(roots) != 1 || roots[0] != resolvedLib {
		t.Fatalf("localDependencyRoots fallback = %v, want %q", roots, resolvedLib)
	}

	// workspaceUseDirectories handles relative/absolute use entries and malformed go.work.
	writeFixtureFile(t, fallback, "work/go.work", "go 1.22\n\nuse (\n\t../lib\n\t"+filepath.ToSlash(filepath.Join(fallback, "other"))+"\n\t./missing\n)\n")
	writeFixtureFile(t, fallback, "other/go.mod", "module example.com/other\n")
	projectWork := Project{RealPath: fallback, RootPath: fallback}
	projectWork.Units = []project.Unit{{Language: "go", Kind: "workspace", Root: fallback, Manifest: filepath.Join(fallback, "work", "go.work")}}
	dirs := workspaceUseDirectories(projectWork)
	if len(dirs) != 2 {
		t.Fatalf("workspaceUseDirectories = %v", dirs)
	}
	// malformed go.work returns nil.
	badWork := t.TempDir()
	writeFixtureFile(t, badWork, "go.work", "use (\n")
	if dirs := workspaceUseDirectories(testSession(badWork).Project); dirs != nil {
		t.Fatalf("malformed go.work dirs = %v", dirs)
	}
}

func csa2TempDir(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

func TestCSA2ResolveDependencySourceServiceMethod(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.ResolveDependencySource("missing", "", "example.com/x"); err == nil {
		t.Fatal("ResolveDependencySource accepted unknown session")
	}
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/app\n\nrequire example.com/x v1.0.0\n")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	source, err := service.ResolveDependencySource(string(session.ID), "", "example.com/x")
	if err != nil {
		t.Fatal(err)
	}
	if !source.Found || !strings.Contains(source.Reason, "Go SDK") {
		t.Fatalf("ResolveDependencySource = %+v", source)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCSA2FuzzReadPromoteDeleteEdges(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.ListFuzzTargets("missing"); err == nil {
		t.Fatal("ListFuzzTargets accepted unknown session")
	}
	root := t.TempDir()
	cache := t.TempDir()
	t.Setenv("GOCACHE", cache)
	writeFixtureFile(t, root, "go.mod", "module example.com/fz2\n\ngo 1.22\n")
	writeFixtureFile(t, root, "p/parse_test.go", "package p\n\nimport \"testing\"\n\nfunc FuzzParse(f *testing.F) {}\n")
	writeFixtureFile(t, root, "p/testdata/fuzz/FuzzParse/bad", "not a fuzz corpus file\n")
	if err := os.MkdirAll(filepath.Join(root, "p/testdata/fuzz/FuzzParse/adir"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, root, "p/testdata/fuzz/FuzzParse/empty", "go test fuzz v1\n")
	oversizedDir := filepath.Join(root, "p/testdata/fuzz/FuzzParse/big")
	if err := os.MkdirAll(filepath.Dir(oversizedDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oversizedDir, make([]byte, maxFuzzInputBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	targets, err := service.ListFuzzTargets(id)
	if err != nil || len(targets) != 1 {
		t.Fatalf("ListFuzzTargets = %+v, %v", targets, err)
	}
	if targets[0].Seeds == nil || len(targets[0].Seeds) != 3 {
		// adir is a directory and must be skipped.
		t.Fatalf("seeds = %+v", targets[0].Seeds)
	}

	badContent, err := service.ReadFuzzInput(id, "p", "FuzzParse", "testdata", "bad")
	if err != nil || badContent.Error == "" || len(badContent.Values) != 0 {
		t.Fatalf("ReadFuzzInput malformed = %+v, %v", badContent, err)
	}
	if _, err := service.ReadFuzzInput(id, "p", "FuzzParse", "testdata", "big"); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("ReadFuzzInput oversized = %v", err)
	}
	if _, err := service.ReadFuzzInput(id, "p", "FuzzParse", "testdata", "adir"); err == nil || !strings.Contains(err.Error(), "invalid or too large") {
		t.Fatalf("ReadFuzzInput directory = %v", err)
	}
	if _, err := service.ReadFuzzInput(id, "p", "FuzzParse", "bogus", "empty"); err == nil || !strings.Contains(err.Error(), "invalid corpus source") {
		t.Fatalf("ReadFuzzInput bad source = %v", err)
	}
	if _, err := service.ReadFuzzInput(id, "p", "BadTarget", "testdata", "empty"); err == nil || !strings.Contains(err.Error(), "invalid fuzz target") {
		t.Fatalf("ReadFuzzInput bad target = %v", err)
	}
	if _, err := service.ReadFuzzInput("missing", "p", "FuzzParse", "testdata", "empty"); err == nil {
		t.Fatal("ReadFuzzInput accepted unknown session")
	}

	// Promote validation.
	cacheDir := filepath.Join(cache, "fuzz", "example.com", "fz2", "p", "FuzzParse")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "badcache"), []byte("garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "good"), []byte("go test fuzz v1\nstring(\"x\")\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PromoteFuzzInput(id, "p", "FuzzParse", "good"); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("PromoteFuzzInput untrusted = %v", err)
	}
	if err := service.DeleteFuzzInput(id, "p", "FuzzParse", "cache", "good"); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatal("DeleteFuzzInput untrusted succeeded")
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PromoteFuzzInput(id, "p", "FuzzParse", "badcache"); err == nil || !strings.Contains(err.Error(), "not a Go fuzz corpus") {
		t.Fatalf("PromoteFuzzInput malformed = %v", err)
	}
	if _, err := service.PromoteFuzzInput(id, "p", "FuzzParse", "missing"); err == nil {
		t.Fatal("PromoteFuzzInput missing source succeeded")
	}
	promoted, err := service.PromoteFuzzInput(id, "p", "FuzzParse", "good")
	if err != nil || promoted != "p/testdata/fuzz/FuzzParse/good" {
		t.Fatalf("PromoteFuzzInput = %q, %v", promoted, err)
	}
	// Destination blocked by a file: MkdirAll fails cleanly.
	writeFixtureFile(t, root, "p/testdata/fuzz/FuzzBlocked", "a file, not a folder")
	blockedCache := filepath.Join(cache, "fuzz", "example.com", "fz2", "p", "FuzzParse")
	if err := os.WriteFile(filepath.Join(blockedCache, "blocker"), []byte("go test fuzz v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PromoteFuzzInput(id, "p", "FuzzBlocked", "blocker"); err == nil {
		t.Fatal("PromoteFuzzInput into blocked destination succeeded")
	}
	if err := service.DeleteFuzzInput(id, "p", "FuzzParse", "cache", "good"); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteFuzzInput(id, "p", "FuzzParse", "cache", "good"); err == nil {
		t.Fatal("DeleteFuzzInput missing file succeeded")
	}
	if err := service.DeleteFuzzInput(id, "p", "FuzzParse", "bogus", "good"); err == nil {
		t.Fatal("DeleteFuzzInput bad source succeeded")
	}

	// Helpers.
	writeFixtureFile(t, root, "plain/file.go", "package plain\n")
	if got := packageImportPath(root, filepath.Join(root, "plain")); got != "example.com/fz2/plain" {
		t.Fatalf("packageImportPath nested = %q", got)
	}
	if got := packageImportPath(root, root); got != "example.com/fz2" {
		t.Fatalf("packageImportPath root = %q", got)
	}
	if got := packageImportPath(t.TempDir(), root); got != "" {
		t.Fatalf("packageImportPath outside = %q", got)
	}
	if got := relativeOrDot(root, root); got != "." {
		t.Fatalf("relativeOrDot root = %q", got)
	}
	if got := relativeOrDot(root, filepath.Join(root, "p")); got != "p" {
		t.Fatalf("relativeOrDot child = %q", got)
	}
	if _, err := fileDigest(filepath.Join(root, "missing")); err == nil {
		t.Fatal("fileDigest missing succeeded")
	}
	if _, err := readLimited(filepath.Join(root, "missing"), 10); err == nil {
		t.Fatal("readLimited missing succeeded")
	}
	inputs, total := listFuzzInputs(filepath.Join(root, "missing"), "testdata")
	if len(inputs) != 0 || total != 0 {
		t.Fatalf("listFuzzInputs missing = %v, %d", inputs, total)
	}
}
