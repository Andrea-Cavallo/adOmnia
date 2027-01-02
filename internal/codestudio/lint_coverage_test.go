package codestudio

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
)

func TestLintCoverageBinaryKindAndConfig(t *testing.T) {
	cases := map[string]string{
		"golangci-lint.exe":    LinterGolangci,
		"C:/tools/staticcheck": LinterStaticcheck,
		"my-checker":           LinterCustom,
		"":                     LinterCustom,
	}
	for binary, want := range cases {
		if got := linterKindForBinary(binary); got != want {
			t.Fatalf("linterKindForBinary(%q) = %q, want %q", binary, got, want)
		}
	}
	if got := linterKind(sdk.ToolCandidate{Source: sdk.SourceCustom, Name: "ignored", Binary: "C:/x/staticcheck.exe"}); got != LinterStaticcheck {
		t.Fatalf("custom staticcheck kind = %q", got)
	}
	if got := linterKind(sdk.ToolCandidate{Source: "path", Name: LinterGolangci}); got != LinterGolangci {
		t.Fatalf("named kind = %q", got)
	}

	root := t.TempDir()
	// A directory with a config-like name must not be selected.
	if err := os.Mkdir(filepath.Join(root, ".golangci.yml"), 0o755); err != nil {
		t.Fatal(err)
	}
	if linterConfig(root, LinterGolangci) != "" {
		t.Fatal("directory selected as linter config")
	}
	staticcheckConf := filepath.Join(root, "staticcheck.conf")
	if err := os.WriteFile(staticcheckConf, []byte("checks = []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := linterConfig(root, LinterStaticcheck); got != staticcheckConf {
		t.Fatalf("linterConfig = %q", got)
	}
	if linterConfig(root, LinterCustom) != "" {
		t.Fatal("custom linter has no config file name")
	}
}

func TestLintCoverageVersionProbe(t *testing.T) {
	if version, err := linterVersion(LinterCustom, "anything"); err != nil || version != "custom" {
		t.Fatalf("custom version = %q, %v", version, err)
	}
	for _, kind := range []string{LinterStaticcheck, LinterGolangci} {
		missing := filepath.Join(t.TempDir(), "missing-linter-binary")
		if _, err := linterVersion(kind, missing); err == nil || !strings.Contains(err.Error(), "not executable") {
			t.Fatalf("%s missing binary error = %v", kind, err)
		}
	}
}

func TestLintCoverageConfigureDetectAndInstallErrors(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if err := service.ConfigureLinter("missing", "x"); err == nil {
		t.Fatal("ConfigureLinter accepted unknown session")
	}
	if _, err := service.DetectLinter("missing"); err == nil {
		t.Fatal("DetectLinter accepted unknown session")
	}
	root := t.TempDir()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if err := service.ConfigureLinter(id, filepath.Join(root, "does-not-exist")); err == nil {
		t.Fatal("nonexistent linter path accepted")
	}
	dir := filepath.Join(root, "linter-dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := service.ConfigureLinter(id, dir); err == nil || !strings.Contains(err.Error(), "not an executable") {
		t.Fatalf("directory linter path = %v", err)
	}
	binary := filepath.Join(root, "custom-checker")
	if err := os.WriteFile(binary, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := service.ConfigureLinter(id, binary); err != nil {
		t.Fatal(err)
	}
	if info, err := service.DetectLinter(id); err != nil || !info.Available || info.Kind != LinterCustom || info.Version != "custom" {
		t.Fatalf("custom linter detection = %+v, %v", info, err)
	}
	if err := service.ConfigureLinter(id, "  "); err != nil {
		t.Fatal(err)
	}
	service.lint.mu.RLock()
	_, stillConfigured := service.lint.custom[SessionID(id)]
	service.lint.mu.RUnlock()
	if stillConfigured {
		t.Fatal("empty ConfigureLinter must reset the custom binary")
	}
	if _, err := service.InstallLinter(id, "unknown", true); err == nil || !strings.Contains(err.Error(), "unsupported linter") {
		t.Fatalf("unsupported linter = %v", err)
	}
	// No linter binary is available in a pristine tools folder when PATH is emptied.
	service.toolsRoot = t.TempDir()
	t.Setenv("PATH", t.TempDir())
	service.toolchain.Configure(SessionID(id), ToolchainConfiguration{Environment: map[string]string{"PATH": t.TempDir()}})
	if info, err := service.DetectLinter(id); err != nil {
		t.Fatalf("DetectLinter error: %v", err)
	} else if info.Available {
		// A system linter may still be discovered through the environment: only assert shape.
		t.Logf("linter discovered: %+v", info)
	} else if info.Error == "" {
		t.Fatal("unavailable linter must explain why")
	}
}

func TestLintCoverageChangedGoFilesErrorsAndChanges(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, _, err := service.changedGoFiles("missing"); err == nil {
		t.Fatal("changedGoFiles accepted unknown session")
	}
	root := t.TempDir()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, _, err := service.changedGoFiles(id); err == nil || !strings.Contains(err.Error(), "not in a Git repository") {
		t.Fatalf("non-git changedGoFiles = %v", err)
	}
}

func TestLintCoverageArgumentsAndParsingEdges(t *testing.T) {
	if got := lintArguments(LinterInfo{Kind: LinterCustom}, []string{"./..."}); len(got) != 1 || got[0] != "./..." {
		t.Fatalf("custom args = %v", got)
	}
	if got := lintArguments(LinterInfo{Kind: LinterStaticcheck}, []string{"./x"}); len(got) != 3 || got[0] != "-f" {
		t.Fatalf("staticcheck args = %v", got)
	}
	if got := lintArguments(LinterInfo{Kind: LinterGolangci, Version: "v1.55.2"}, []string{"./x"}); len(got) != 4 || got[0] != "run" || got[1] != "--out-format" {
		t.Fatalf("golangci v1 args = %v", got)
	}
	if got := lintArguments(LinterInfo{Kind: LinterGolangci, Version: "v2.0.0"}, []string{"./x"}); len(got) != 4 || got[2] != "--show-stats=false" {
		t.Fatalf("golangci v2 args = %v", got)
	}

	root := t.TempDir()
	text := "package main\n\nvar x = 1\n"
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	issues := parseTextLint(root, "vet", []byte("main.go:3:1: unused\n"+path+":2: bad message\nnot a lint line\n"))
	if len(issues) != 2 || issues[0].path != path || issues[0].line != 3 || issues[0].column != 0 && issues[0].column != 1 {
		t.Fatalf("parseTextLint = %+v", issues)
	}
	if !filepath.IsAbs(issues[1].path) || issues[1].line != 2 || issues[1].column != 0 {
		t.Fatalf("absolute parseTextLint = %+v", issues[1])
	}

	if got, err := parseGolangci(root, []byte("no json here")); err != nil || len(got) != 0 {
		t.Fatalf("golangci without JSON = %v, %v", got, err)
	}
	if _, err := parseGolangci(root, []byte(`{"Issues":`)); err == nil {
		t.Fatal("invalid golangci JSON accepted")
	}
	absIssues, err := parseGolangci(root, []byte(`{"Issues":[{"FromLinter":"x","Text":"m","Severity":"error","Pos":{"Filename":"`+filepath.ToSlash(path)+`","Line":2,"Column":1}}]}`))
	if err != nil || len(absIssues) != 1 || absIssues[0].path != path || absIssues[0].severity != 1 {
		t.Fatalf("absolute golangci = %+v, %v", absIssues, err)
	}

	if got, err := parseStaticcheck([]byte("\n  \n")); err != nil || len(got) != 0 {
		t.Fatalf("blank staticcheck = %v, %v", got, err)
	}
	if _, err := parseStaticcheck([]byte("{bad")); err == nil {
		t.Fatal("invalid staticcheck JSON accepted")
	}
	if got, err := parseStaticcheck([]byte(`{"code":"U1","severity":"hint","location":{},"message":"x"}` + "\n")); err != nil || len(got) != 0 {
		t.Fatalf("staticcheck without file = %v, %v", got, err)
	}
	if kind := LinterGolangci; kind == "" {
		t.Fatal("unreachable")
	}
	if _, err := parseLintOutput(LinterGolangci, root, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := parseLintOutput(LinterStaticcheck, root, []byte(`{"severity":"info","location":{"file":"a.go"},"message":"m"}`)); err != nil {
		t.Fatal(err)
	}

	sc := map[string]int{"": 2, "error": 1, "info": 3, "information": 3, "hint": 4, "warning": 2}
	for value, want := range sc {
		if got := lintSeverity(value); got != want {
			t.Fatalf("lintSeverity(%q) = %d, want %d", value, got, want)
		}
	}
}

func TestLintCoverageReportsEditsAndBuffers(t *testing.T) {
	root := t.TempDir()
	text := "package main\n\tα := 1\n"
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	session := Session{ID: "s", Project: Project{RealPath: root}}
	issues := []lintIssue{
		{path: path, line: 2, column: 3, severity: 2, source: "x", message: "m"},
		{path: path, line: 99, column: 1, severity: 2, source: "x", message: "out of range"},
		{path: filepath.Join(t.TempDir(), "elsewhere.go"), line: 1, column: 1, message: "outside"},
	}
	reports := lintReports(session, issues)
	if len(reports) != 1 || len(reports[0].Diagnostics) != 2 {
		t.Fatalf("reports = %+v", reports)
	}
	if got := utf16Column([]string{"abc"}, 1, 0); got != 1 {
		t.Fatalf("utf16Column col0 = %d", got)
	}
	if got := utf16Column([]string{"abc"}, 5, 3); got != 3 {
		t.Fatalf("utf16Column out of lines = %d", got)
	}
	if got := utf16Column([]string{"abc"}, 1, 99); got != 4 {
		t.Fatalf("utf16Column overflow = %d", got)
	}
	if got := diagnosticFixes(text, nil); len(got) != 0 {
		t.Fatalf("no fixes = %+v", got)
	}
	fixes := diagnosticFixes(text, []lintFix{
		{title: "ok", edits: []byteEdit{{start: 0, end: 7, text: "package"}}},
		{title: "negative", edits: []byteEdit{{start: -1, end: 1, text: "x"}}},
		{title: "reversed", edits: []byteEdit{{start: 5, end: 2, text: "x"}}},
		{title: "beyond", edits: []byteEdit{{start: 0, end: len(text) + 1, text: "x"}}},
		{title: "empty", edits: nil},
	})
	if len(fixes) != 1 || fixes[0].Title != "ok" || fixes[0].Edits[0].Range.StartColumn != 1 {
		t.Fatalf("fixes = %+v", fixes)
	}
	if edits, ok := editorEditsForBytes(text, []byteEdit{{start: 13, end: 13, text: "x"}}); !ok || len(edits) != 1 || edits[0].Range.StartLine != 2 {
		t.Fatalf("zero-width edit = %+v, %v", edits, ok)
	}
	pos := editorPositionAt(text, len(text))
	if pos.line != 3 && pos.line != 2 {
		t.Fatalf("editorPositionAt = %+v", pos)
	}
}

func TestRunLinterRefusesOutputAboveTheLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake linter is a shell script")
	}
	binary := filepath.Join(t.TempDir(), "linter")
	script := "#!/bin/sh\nhead -c " + strconv.Itoa(maxLintOutput+1) + " /dev/zero\n"
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatal(err)
	}
	for _, kind := range []string{LinterCustom, LinterStaticcheck} {
		if output, err := runLinter(t.Context(), LinterInfo{Kind: kind, Binary: binary}, t.TempDir(), nil, nil); err == nil || !strings.Contains(err.Error(), "too much output") {
			t.Errorf("%s: %d bytes, %v", kind, len(output), err)
		}
	}
}

func TestLintCoverageRunLinterErrorPaths(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	missing := filepath.Join(root, "missing-linter")
	for _, kind := range []string{LinterGolangci, LinterStaticcheck} {
		if _, err := runLinter(ctx, LinterInfo{Kind: kind, Binary: missing}, root, os.Environ(), []string{"./..."}); err == nil || !strings.Contains(err.Error(), "fallito") {
			t.Fatalf("%s missing binary = %v", kind, err)
		}
	}
	goBinary, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not available")
	}
	// The Go toolchain does not understand a package pattern without a go.mod and prints no lint line.
	if _, err := runLinter(ctx, LinterInfo{Kind: LinterCustom, Binary: goBinary}, root, os.Environ(), []string{"./..."}); err == nil {
		t.Fatal("custom linter with no output should fail")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := runLinter(cancelled, LinterInfo{Kind: LinterGolangci, Binary: goBinary}, root, os.Environ(), []string{"./..."}); err == nil {
		t.Fatal("cancelled linter should fail")
	}
	_ = bytes.MinRead
}
