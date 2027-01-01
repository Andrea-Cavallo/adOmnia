package golang

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

func covGoWriteLayoutFile(t *testing.T, root, relative, content string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCovGoUnitsVisitorReadsManifestsAndOnlyRootWorkspace(t *testing.T) {
	root := t.TempDir()
	covGoWriteLayoutFile(t, root, "GO.MOD", "module example.com/root\n")
	covGoWriteLayoutFile(t, root, "nested/go.mod", "module example.com/nested\n")
	visitor := New().NewUnitsVisitor(root)
	if !visitor.VisitDirectory(project.DirectoryVisit{Path: root, Depth: 0, Files: []string{"GO.MOD", "go.work", "MAIN.GO"}}) {
		t.Fatal("root visit stopped the scan")
	}
	nested := filepath.Join(root, "nested")
	if !visitor.VisitDirectory(project.DirectoryVisit{Path: nested, Depth: 1, Files: []string{"go.mod", "go.work", "nested.go"}}) {
		t.Fatal("nested visit stopped the scan")
	}
	units, err := visitor.Units()
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 3 {
		t.Fatalf("units = %+v", units)
	}
	if units[0].Kind != UnitModule || units[0].Name != "example.com/root" || units[0].Root != root {
		t.Fatalf("root module = %+v", units[0])
	}
	if units[1].Kind != UnitModule || units[1].Name != "example.com/nested" || units[1].Root != nested {
		t.Fatalf("nested module = %+v", units[1])
	}
	if units[2].Kind != UnitWorkspace || units[2].Manifest != filepath.Join(root, "go.work") {
		t.Fatalf("workspace = %+v", units[2])
	}

	caseSensitive := New().NewUnitsVisitor(root)
	caseSensitive.VisitDirectory(project.DirectoryVisit{Path: root, Files: []string{"GO.WORK"}})
	units, err = caseSensitive.Units()
	if err != nil || len(units) != 0 {
		t.Fatalf("uppercase go.work was not ignored: %+v, %v", units, err)
	}
}

func TestCovGoLooseDirectoriesSortsCapsAndExcludesModules(t *testing.T) {
	root := t.TempDir()
	module := filepath.Join(root, "module", "go.mod")
	directories := map[string]struct{}{
		filepath.Join(root, "aaa"):              {},
		filepath.Join(root, "zz"):               {},
		filepath.Join(root, "module", "inside"): {},
	}
	for index := 0; index < maxLooseGoDirectories+5; index++ {
		directories[filepath.Join(root, fmt.Sprintf("dir%02d", index))] = struct{}{}
	}
	got := looseDirectories(root, []string{module}, directories)
	if len(got) != maxLooseGoDirectories {
		t.Fatalf("loose directory count = %d, want %d", len(got), maxLooseGoDirectories)
	}
	relative := make([]string, len(got))
	for index, directory := range got {
		rel, err := filepath.Rel(root, directory)
		if err != nil {
			t.Fatal(err)
		}
		relative[index] = filepath.ToSlash(rel)
		if project.EnsureWithin(filepath.Dir(module), directory) == nil {
			t.Fatalf("module directory returned as loose: %s", directory)
		}
	}
	if !slices.IsSorted(relative) {
		t.Fatalf("loose directories not sorted: %v", relative)
	}
	if got[0] != filepath.Join(root, "aaa") {
		t.Fatalf("first loose directory = %s", got[0])
	}
}

func TestCovGoReadModulePathHandlesMissingAndMalformedFiles(t *testing.T) {
	root := t.TempDir()
	valid := covGoWriteLayoutFile(t, root, "go.mod", "module example.com/valid\n\ngo 1.22\n")
	if got := ReadModulePath(valid); got != "example.com/valid" {
		t.Fatalf("module path = %q", got)
	}
	malformed := covGoWriteLayoutFile(t, root, "bad.mod", "module\n")
	if got := ReadModulePath(malformed); got != "" {
		t.Fatalf("malformed module path = %q", got)
	}
	if got := ReadModulePath(filepath.Join(root, "missing.mod")); got != "" {
		t.Fatalf("missing module path = %q", got)
	}
}

func TestCovGoDiscoverRunTargetsWithParserUsesSourceLayout(t *testing.T) {
	root := t.TempDir()
	covGoWriteLayoutFile(t, root, "go.mod", "module example.com/layout\n")
	covGoWriteLayoutFile(t, root, "main.go", "package main\nfunc main() {}\n")
	covGoWriteLayoutFile(t, root, "cmd/api/main.go", "package main\nfunc main() {}\n")
	covGoWriteLayoutFile(t, root, "cmd/worker/main.go", "package main\nfunc main(value int) {}\n")
	covGoWriteLayoutFile(t, root, "cmd/results/main.go", "package main\nfunc main() int { return 0 }\n")
	covGoWriteLayoutFile(t, root, "cmd/method/main.go", "package main\ntype T struct{}\nfunc (T) main() {}\n")
	covGoWriteLayoutFile(t, root, "cmd/ignored/main.go", "//go:build ignore\n\npackage main\nfunc main() {}\n")
	covGoWriteLayoutFile(t, root, "cmd/testonly/main_test.go", "package main\nfunc main() {}\n")
	covGoWriteLayoutFile(t, root, "nested/go.mod", "module example.com/nested\n")
	covGoWriteLayoutFile(t, root, "nested/cmd/main.go", "package main\nfunc main() {}\n")
	covGoWriteLayoutFile(t, root, "vendor/ignored/main.go", "package main\nfunc main() {}\n")
	covGoWriteLayoutFile(t, root, ".git/main.go", "package main\nfunc main() {}\n")
	covGoWriteLayoutFile(t, root, "broken/main.go", "package main\nfunc main(\n")

	targets, err := discoverRunTargetsWithParser(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 {
		t.Fatalf("targets = %+v", targets)
	}
	if targets[0].Package != "." || targets[0].Label != filepath.Base(root) || targets[0].ModuleDir != root {
		t.Fatalf("root target = %+v", targets[0])
	}
	if targets[1].Package != "./cmd/api" || targets[1].Label != "api" || targets[1].Dir != filepath.Join(root, "cmd", "api") {
		t.Fatalf("API target = %+v", targets[1])
	}
}

func TestCovGoPackageHasMainValidatesFunctionShape(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   bool
	}{
		{"valid", "package main\nfunc main() {}\n", true},
		{"method", "package main\ntype T struct{}\nfunc (T) main() {}\n", false},
		{"parameters", "package main\nfunc main(value int) {}\n", false},
		{"results", "package main\nfunc main() int { return 0 }\n", false},
		{"wrong package", "package lib\nfunc main() {}\n", false},
		{"broken", "package main\nfunc main(\n", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			covGoWriteLayoutFile(t, directory, "main.go", test.source)
			if got := packageHasMain(directory, []string{"main.go"}); got != test.want {
				t.Fatalf("packageHasMain = %v, want %v", got, test.want)
			}
		})
	}
	directory := t.TempDir()
	covGoWriteLayoutFile(t, directory, "broken.go", "package main\nfunc main(\n")
	covGoWriteLayoutFile(t, directory, "main.go", "package main\nfunc main() {}\n")
	if !packageHasMain(directory, []string{"broken.go", "main.go", "missing.go"}) {
		t.Fatal("a valid file among broken and missing files was not found")
	}
}

func TestCovGoHasIgnoreBuildTagStopsAtPackageAndPrefixLimit(t *testing.T) {
	root := t.TempDir()
	ignored := covGoWriteLayoutFile(t, root, "ignored.go", "  //go:build ignore\r\n\r\npackage main\r\n")
	if !hasIgnoreBuildTag(ignored) {
		t.Fatal("ignore constraint before package not detected")
	}
	afterPackage := covGoWriteLayoutFile(t, root, "after.go", "package main\n//go:build ignore\n")
	if hasIgnoreBuildTag(afterPackage) {
		t.Fatal("constraint after package must not be treated as a build constraint")
	}
	if hasIgnoreBuildTag(filepath.Join(root, "missing.go")) {
		t.Fatal("missing file reported an ignore constraint")
	}
	long := covGoWriteLayoutFile(t, root, "long.go", strings.Repeat("// padding\n", 600)+"//go:build ignore\npackage main\n")
	if hasIgnoreBuildTag(long) {
		t.Fatal("constraint beyond the read prefix was inspected")
	}
}

func TestCovGoNormalizeRunTargetsDeduplicatesAndSorts(t *testing.T) {
	root := t.TempDir()
	targets := []run.RunTarget{
		{Dir: filepath.Join(root, "Z"), Package: "./z"},
		{Dir: filepath.Join(root, "a"), Package: "./a"},
		{Dir: filepath.Join(root, "A"), Package: "./duplicate"},
	}
	got := normalizeRunTargets(targets)
	if len(got) != 2 || got[0].Package != "./a" || got[1].Package != "./z" {
		t.Fatalf("normalized targets = %+v", got)
	}
}

func TestCovGoMakeRunTargetAndNearestModuleRoot(t *testing.T) {
	root := t.TempDir()
	covGoWriteLayoutFile(t, root, "go.mod", "module example.com/root\n")
	nested := filepath.Join(root, "services", "api")
	covGoWriteLayoutFile(t, root, "services/api/go.mod", "module example.com/api\n")
	command := filepath.Join(nested, "cmd")
	if err := os.MkdirAll(command, 0o755); err != nil {
		t.Fatal(err)
	}
	rootTarget := makeRunTarget(root, root)
	if rootTarget.Package != "." || rootTarget.Label != filepath.Base(root) {
		t.Fatalf("root target = %+v", rootTarget)
	}
	nestedTarget := makeRunTarget(nested, command)
	if nestedTarget.Package != "./cmd" || nestedTarget.Label != "cmd" || nestedTarget.ModuleDir != nested {
		t.Fatalf("nested target = %+v", nestedTarget)
	}
	if got := nearestModuleRoot(root, command); got != nested {
		t.Fatalf("nearest module = %s, want %s", got, nested)
	}
	other := filepath.Join(root, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := nearestModuleRoot(root, other); got != root {
		t.Fatalf("root fallback = %s", got)
	}
	fake := filepath.Join(root, "fake")
	if err := os.MkdirAll(filepath.Join(fake, "go.mod"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := nearestModuleRoot(root, fake); got != root {
		t.Fatalf("directory named go.mod accepted as manifest: %s", got)
	}
	if got := nearestModuleRoot(root, t.TempDir()); got != root {
		t.Fatalf("outside directory fallback = %s", got)
	}
	withoutManifest := t.TempDir()
	child := filepath.Join(withoutManifest, "child")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := nearestModuleRoot(withoutManifest, child); got != withoutManifest {
		t.Fatalf("manifest-less root fallback = %s", got)
	}
}

func TestCovGoResolveRunTargetPassesThroughExplicitTargets(t *testing.T) {
	root := t.TempDir()
	for _, request := range []run.ResolveTargetRequest{
		{Root: root, WorkingDirectory: root, Target: "./cmd/api", Kind: "run"},
		{Root: root, WorkingDirectory: root, Target: ".", Kind: "test"},
		{Root: root, WorkingDirectory: root, Kind: "test"},
	} {
		target, err := New().ResolveRunTarget(context.Background(), request)
		if err != nil {
			t.Fatalf("ResolveRunTarget(%+v): %v", request, err)
		}
		want := request.Target
		if want == "" {
			want = "."
		}
		if target.Package != want || target.Label != want || target.Dir != root || target.ModuleDir != root {
			t.Errorf("ResolveRunTarget(%+v) = %+v", request, target)
		}
	}
}

func TestCovGoValidateGoArgumentsChecksPathFlags(t *testing.T) {
	root := t.TempDir()
	working := filepath.Join(root, "work")
	if err := os.MkdirAll(working, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := covGoWriteLayoutFile(t, root, "work/existing.out", "data")
	outside := t.TempDir()
	tests := []struct {
		name      string
		arguments []string
		wantError string
	}{
		{"no arguments", nil, ""},
		{"unrelated flag", []string{"-X", "../outside"}, ""},
		{"relative output", []string{"-o", "result.out"}, ""},
		{"existing overlay", []string{"-overlay=" + existing}, ""},
		{"absolute modfile", []string{"-modfile", filepath.Join(root, "other.mod")}, ""},
		{"NUL", []string{"-o=bad\x00path"}, "invalid Go flag"},
		{"missing separate value", []string{"-o"}, "-o requires a path"},
		{"blank equals value", []string{"-overlay="}, "-overlay requires a path"},
		{"blank separate value", []string{"-modfile", " "}, "-modfile requires a path"},
		{"absolute outside", []string{"-o", filepath.Join(outside, "result.out")}, "not allowed"},
		{"relative outside", []string{"-pkgdir", filepath.Join("..", "..", "outside")}, "not allowed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateGoArguments(root, working, test.arguments)
			if test.wantError == "" && err != nil {
				t.Fatalf("ValidateGoArguments: %v", err)
			}
			if test.wantError != "" && (err == nil || !strings.Contains(err.Error(), test.wantError)) {
				t.Fatalf("error = %v, want %q", err, test.wantError)
			}
		})
	}
}

func TestCovGoValidateGoArgumentsRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	covGoWriteLayoutFile(t, outside, "existing.out", "data")
	link := filepath.Join(root, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("directory symlinks unavailable: %v", err)
	}
	for _, target := range []string{filepath.Join(link, "existing.out"), filepath.Join(link, "new.out")} {
		if err := ValidateGoArguments(root, root, []string{"-o", target}); err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Errorf("symlink target %s error = %v", target, err)
		}
	}
}
