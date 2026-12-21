package codestudio

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

func TestCSA2BuildToolsMakeDetectionAndConfiguration(t *testing.T) {
	root := t.TempDir()
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.DetectMake("missing"); err == nil {
		t.Fatal("DetectMake accepted unknown session")
	}
	if err := service.ConfigureMake("missing", ""); err == nil {
		t.Fatal("ConfigureMake accepted unknown session")
	}
	// Empty PATH and no ProgramFiles fallback: make missing with a clear message.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ProgramFiles(x86)", "")
	info, err := service.DetectMake(id)
	if err != nil || info.Available || info.Error != makeMissingMessage {
		t.Fatalf("DetectMake without make = %+v, %v", info, err)
	}
	if _, err := service.resolveMake(session.ID); err == nil || err.Error() != makeMissingMessage {
		t.Fatalf("resolveMake without make = %v", err)
	}

	makeFile := filepath.Join(t.TempDir(), "custom-make")
	if err := os.WriteFile(makeFile, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := service.ConfigureMake(id, filepath.Join(t.TempDir(), "missing")); err == nil || !strings.Contains(err.Error(), "not a make executable") {
		t.Fatalf("missing custom make = %v", err)
	}
	dir := filepath.Join(t.TempDir(), "make-dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := service.ConfigureMake(id, dir); err == nil {
		t.Fatalf("directory custom make accepted")
	}
	if err := service.ConfigureMake(id, "  "+makeFile+"  "); err != nil {
		t.Fatal(err)
	}
	info, err = service.DetectMake(id)
	if err != nil || !info.Available || info.Source != "custom" {
		t.Fatalf("custom make detection = %+v, %v", info, err)
	}
	resolved, err := service.resolveMake(session.ID)
	if err != nil || resolved != makeFile {
		t.Fatalf("resolveMake custom = %q, %v", resolved, err)
	}
	// Configured custom binary that no longer exists reports a dedicated error.
	if err := os.Remove(makeFile); err != nil {
		t.Fatal(err)
	}
	info, _ = service.DetectMake(id)
	if info.Available || !strings.Contains(info.Error, "configurato") {
		t.Fatalf("missing configured make = %+v", info)
	}
	// Reset to automatic lookup: ProgramFiles candidate is still reported as candidate.
	if err := service.ConfigureMake(id, "   "); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ProgramFiles(x86)", `C:\Program Files (x86)`)
	candidates := service.makeCandidates(session.ID)
	foundGnu := false
	for _, candidate := range candidates {
		if candidate.Source == "gnuwin32" && strings.HasSuffix(candidate.Binary, filepath.Join("GnuWin32", "bin", "make.exe")) {
			foundGnu = true
		}
	}
	if !foundGnu {
		t.Fatalf("gnuwin32 candidate missing: %+v", candidates)
	}
}

func TestCSA2DevContainerStartBranches(t *testing.T) {
	recorder := &eventRecorder{}
	service := NewService(&memoryStore{}, recorder.record)
	t.Cleanup(service.Shutdown)
	if _, err := service.StartDevContainer("missing"); err == nil {
		t.Fatal("StartDevContainer accepted unknown session")
	}
	root := t.TempDir()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.StartDevContainer(id); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted devcontainer = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartDevContainer(id); err == nil || !strings.Contains(err.Error(), "no .devcontainer") {
		t.Fatalf("missing devcontainer config = %v", err)
	}
	writeFixtureFile(t, root, ".devcontainer/devcontainer.json", `{"name":"dev"}`)
	t.Setenv("PATH", t.TempDir())
	if _, err := service.StartDevContainer(id); err == nil || !strings.Contains(err.Error(), "Dev Container CLI") {
		t.Fatalf("missing devcontainer CLI = %v", err)
	}

	cliDir := t.TempDir()
	cli := csa2InstallHelper(t, "devcontainer")
	if err := os.Rename(cli, filepath.Join(cliDir, "devcontainer"+filepath.Ext(cli))); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", cliDir)
	execution, err := service.StartDevContainer(id)
	if err != nil {
		t.Fatal(err)
	}
	event := recorder.waitFor(t, 30*time.Second, func(event EventEnvelope) bool {
		return event.Type == "devcontainer.ready" && event.ResourceID == string(execution.ID)
	})
	result := event.Payload.(DevContainerResult)
	if result.Error != "" || result.Target.Name != "cid" || result.Target.User != "vscode" || result.Target.Directory != "/workspace" {
		t.Fatalf("devcontainer result = %+v", result)
	}
	if !strings.HasSuffix(result.Target.DevContainerConfig, "devcontainer.json") {
		t.Fatalf("config path = %q", result.Target.DevContainerConfig)
	}

	// Failing CLI reports an error in the event payload.
	t.Setenv("CSA2_DEVCONTAINER_MODE", "fail")
	execution, err = service.StartDevContainer(id)
	if err != nil {
		t.Fatal(err)
	}
	event = recorder.waitFor(t, 30*time.Second, func(event EventEnvelope) bool {
		return event.Type == "devcontainer.ready" && event.ResourceID == string(execution.ID)
	})
	result = event.Payload.(DevContainerResult)
	if result.Error == "" {
		t.Fatalf("failed devcontainer should carry an error: %+v", result)
	}
}

func TestCSA2GistBranches(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	writeFixtureFile(t, root, "notes.txt", "hello")
	if err := os.MkdirAll(filepath.Join(root, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.CreateGist("missing", "notes.txt", "", false); err == nil {
		t.Fatal("CreateGist accepted unknown session")
	}
	if _, err := service.CreateGist(id, "../escape.txt", "", false); err == nil {
		t.Fatal("CreateGist accepted escaping path")
	}
	if _, err := service.CreateGist(id, "missing.txt", "", false); err == nil {
		t.Fatal("CreateGist accepted missing file")
	}
	if _, err := service.CreateGist(id, "folder", "", false); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Fatalf("CreateGist folder = %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := service.CreateGist(id, "notes.txt", "", false); err == nil || !strings.Contains(err.Error(), "GitHub CLI") {
		t.Fatalf("CreateGist without gh = %v", err)
	}

	gh := csa2InstallHelper(t, "gh")
	t.Setenv("PATH", filepath.Dir(gh))
	url, err := service.CreateGist(id, "notes.txt", "  a description  ", true)
	if err != nil || url != "https://gist.github.com/user/abc123" {
		t.Fatalf("CreateGist success = %q, %v", url, err)
	}
	args := gistArguments("notes.txt", " a description ", true)
	if strings.Join(args, "|") != "gist|create|notes.txt|--public|--desc|a description" {
		t.Fatalf("gistArguments = %v", args)
	}
	t.Setenv("CSA2_GH_MODE", "bad")
	if _, err := service.CreateGist(id, "notes.txt", "", false); err == nil || !strings.Contains(err.Error(), "unexpected response") {
		t.Fatalf("CreateGist bad output = %v", err)
	}
	t.Setenv("CSA2_GH_MODE", "fail")
	if _, err := service.CreateGist(id, "notes.txt", "", false); err == nil || !strings.Contains(err.Error(), "create gist") {
		t.Fatalf("CreateGist failure = %v", err)
	}
}

func TestCSA2FormatToolRunnerBranches(t *testing.T) {
	formatter := csa2InstallHelper(t, "my-formatter")
	dir := t.TempDir()
	spec := run.CommandSpec{Executable: formatter}
	formatted, err := runFormatTool(context.Background(), spec, "x = 1\n", dir)
	if err != nil || formatted != "X = 1\n" {
		t.Fatalf("format upper = %q, %v", formatted, err)
	}
	t.Setenv("CSA2_FORMATTER_MODE", "same")
	formatted, err = runFormatTool(context.Background(), spec, "x = 1\n", dir)
	if err != nil || formatted != "x = 1\n" {
		t.Fatalf("format same = %q, %v", formatted, err)
	}
	t.Setenv("CSA2_FORMATTER_MODE", "fail")
	if _, err := runFormatTool(context.Background(), spec, "x", dir); err == nil || !strings.Contains(err.Error(), "cannot format file") {
		t.Fatalf("format failure = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runFormatTool(ctx, spec, "x", dir); err == nil || !strings.Contains(err.Error(), "did not finish in time") {
		t.Fatalf("format cancelled = %v", err)
	}
	if _, err := runFormatTool(context.Background(), run.CommandSpec{Executable: filepath.Join(dir, "missing")}, "x", dir); err == nil || !strings.Contains(err.Error(), "not executable") {
		t.Fatal("missing formatter accepted")
	}
}

func TestCSA2GoplsBranchesAndEnvironment(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.DetectGopls("missing"); err == nil {
		t.Fatal("DetectGopls accepted unknown session")
	}
	if err := service.ConfigureGopls("missing", ""); err == nil {
		t.Fatal("ConfigureGopls accepted unknown session")
	}
	if _, err := service.InstallGopls("missing", true); err == nil {
		t.Fatal("InstallGopls accepted unknown session")
	}
	root := t.TempDir()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.DetectGopls(id); err != nil {
		t.Fatalf("DetectGopls without gopls: %v", err)
	}
	if err := service.ConfigureGopls(id, filepath.Join(root, "missing-gopls")); err == nil || !strings.Contains(err.Error(), "not a gopls executable") {
		t.Fatalf("missing gopls path = %v", err)
	}
	dir := filepath.Join(root, "gopls-dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := service.ConfigureGopls(id, dir); err == nil {
		t.Fatal("directory accepted as gopls")
	}
	gopls := csa2InstallHelper(t, "gopls")
	if err := service.ConfigureGopls(id, gopls); err != nil {
		t.Fatal(err)
	}
	service.goplsMu.RLock()
	configured := service.goplsBinaries[session.ID]
	service.goplsMu.RUnlock()
	if configured != gopls {
		t.Fatalf("configured gopls = %q, want %q", configured, gopls)
	}
	if info, err := service.DetectGopls(id); err != nil || !info.Available || info.Source != "custom" {
		t.Fatalf("DetectGopls custom = %+v, %v", info, err)
	}
	if err := service.ConfigureGopls(id, "   "); err != nil {
		t.Fatal(err)
	}
	if err := service.ConfigureGopls(id, ""); err != nil {
		t.Fatal(err)
	}

	if _, err := service.InstallGopls(id, false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("InstallGopls unconfirmed = %v", err)
	}
	if _, err := service.InstallGopls(id, true); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("InstallGopls untrusted = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.InstallGopls(id, true); err == nil || !strings.Contains(err.Error(), "tools folder") {
		t.Fatalf("InstallGopls without tools root = %v", err)
	}
	service.toolsRoot = t.TempDir()
	t.Setenv("PATH", t.TempDir())
	service.toolchain.Configure(session.ID, ToolchainConfiguration{Environment: map[string]string{"PATH": t.TempDir()}})
	if _, err := service.InstallGopls(id, true); err == nil || !strings.Contains(err.Error(), "Go SDK") {
		t.Fatalf("InstallGopls without Go SDK = %v", err)
	}
	if _, err := service.InstallLinter(id, LinterStaticcheck, false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("InstallLinter unconfirmed = %v", err)
	}

	if goBinary, err := exec.LookPath("go"); err == nil {
		service.toolchain.Configure(session.ID, ToolchainConfiguration{GoBinary: goBinary})
		env, err := service.languageServerEnvironment(session.ID)
		if err != nil {
			t.Fatalf("languageServerEnvironment: %v", err)
		}
		goDir := filepath.Dir(goBinary)
		found := false
		for _, entry := range env {
			name, value, _ := strings.Cut(entry, "=")
			if strings.EqualFold(name, "PATH") && strings.HasPrefix(value, goDir+string(os.PathListSeparator)) {
				found = true
			}
		}
		if !found {
			t.Fatalf("go directory not prepended to PATH: %v", env)
		}
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCSA2LinterDetectionConfigAndBaseline(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.LinterConfigFile("missing", false); err == nil {
		t.Fatal("LinterConfigFile accepted unknown session")
	}
	if _, err := service.DetectLinter("missing"); err == nil {
		t.Fatal("DetectLinter accepted unknown session")
	}
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/lint\n\ngo 1.22\n")
	writeFixtureFile(t, root, "main.go", "package main\n\nfunc unusedOld() {}\n\nfunc main() {}\n")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}

	// Unavailable linter: LinterConfigFile propagates the detection error.
	t.Setenv("PATH", t.TempDir())
	service.toolsRoot = t.TempDir()
	service.toolchain.Configure(session.ID, ToolchainConfiguration{Environment: map[string]string{"PATH": t.TempDir()}})
	info, err := service.DetectLinter(id)
	if err != nil {
		t.Fatal(err)
	}
	if info.Available {
		t.Fatalf("linter unexpectedly available: %+v", info)
	}
	if _, err := service.LinterConfigFile(id, true); err == nil || err.Error() != info.Error {
		t.Fatalf("LinterConfigFile unavailable = %v, want %q", err, info.Error)
	}

	// Custom analyzer has no standard config file and runs via text output.
	custom := csa2InstallHelper(t, "customlint")
	if err := service.ConfigureLinter(id, custom); err != nil {
		t.Fatal(err)
	}
	detected, err := service.DetectLinter(id)
	if err != nil || !detected.Available || detected.Kind != LinterCustom || detected.Version != "custom" {
		t.Fatalf("custom linter detection = %+v, %v", detected, err)
	}
	if _, err := service.LinterConfigFile(id, true); err == nil || !strings.Contains(err.Error(), "custom analyzer") {
		t.Fatalf("LinterConfigFile custom = %v", err)
	}
	result, err := service.RunLint(context.Background(), id)
	if err != nil || result.Linter != LinterCustom || result.IssueCount != 1 || len(result.Reports) != 1 || result.Reports[0].RelativePath != "main.go" {
		t.Fatalf("RunLint custom = %+v, %v", result, err)
	}

	// Staticcheck: config creation, baseline save and hide.
	staticcheck := csa2InstallHelper(t, "staticcheck")
	if err := service.ConfigureLinter(id, staticcheck); err != nil {
		t.Fatal(err)
	}
	detected, err = service.DetectLinter(id)
	if err != nil || !detected.Available || detected.Kind != LinterStaticcheck || !strings.HasPrefix(detected.Version, "staticcheck") {
		t.Fatalf("staticcheck detection = %+v, %v", detected, err)
	}
	if name, err := service.LinterConfigFile(id, false); err != nil || name != "" {
		t.Fatalf("config without create = %q, %v", name, err)
	}
	name, err := service.LinterConfigFile(id, true)
	if err != nil || name != "staticcheck.conf" {
		t.Fatalf("config create = %q, %v", name, err)
	}
	data, err := os.ReadFile(filepath.Join(root, "staticcheck.conf"))
	if err != nil || string(data) != staticcheckConfig {
		t.Fatalf("staticcheck.conf = %q, %v", data, err)
	}
	// Existing config is not overwritten.
	if err := os.WriteFile(filepath.Join(root, "staticcheck.conf"), []byte("custom"), 0o644); err != nil {
		t.Fatal(err)
	}
	detected, _ = service.DetectLinter(id)
	if detected.ConfigPath == "" {
		t.Fatal("existing config not detected")
	}
	if got, err := service.LinterConfigFile(id, false); err != nil || got != "staticcheck.conf" {
		t.Fatalf("existing config path = %q, %v", got, err)
	}
	saved, err := service.SaveLintBaseline(context.Background(), id)
	if err != nil || saved != 1 {
		t.Fatalf("SaveLintBaseline = %d, %v", saved, err)
	}
	baselinePath := filepath.Join(root, ".adomnia", "lint-baseline.json")
	if _, err := os.Stat(baselinePath); err != nil {
		t.Fatal(err)
	}
	result, err = service.RunLint(context.Background(), id)
	if err != nil || result.Baselined != 1 || result.IssueCount != 0 {
		t.Fatalf("RunLint with baseline = %+v, %v", result, err)
	}
	if err := service.ClearLintBaseline(id); err != nil {
		t.Fatal(err)
	}
	result, err = service.RunLint(context.Background(), id)
	if err != nil || result.Baselined != 0 || result.IssueCount != 1 {
		t.Fatalf("RunLint without baseline = %+v, %v", result, err)
	}
	// SaveLintBaseline fails when the baseline folder cannot be created (a file is in the way).
	blocker := filepath.Join(root, ".adomnia")
	if err := os.RemoveAll(blocker); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocker, []byte("not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveLintBaseline(context.Background(), id); err == nil {
		t.Fatal("SaveLintBaseline should fail when .adomnia is a file")
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
}

func TestCSA2GolangciVersionedConfigsAndChangedLint(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	// golangci v2 default config.
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/lint2\n\ngo 1.22\n")
	writeFixtureFile(t, root, "main.go", "package main\n\nfunc unusedOld() {}\n\nfunc main() {}\n")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	golangci := csa2InstallHelper(t, "golangci-lint")
	if err := service.ConfigureLinter(id, golangci); err != nil {
		t.Fatal(err)
	}
	detected, err := service.DetectLinter(id)
	if err != nil || !detected.Available || detected.Kind != LinterGolangci || detected.Version != "v2.1.6" {
		t.Fatalf("golangci v2 detection = %+v, %v", detected, err)
	}
	name, err := service.LinterConfigFile(id, true)
	if err != nil || name != ".golangci.yml" {
		t.Fatalf("golangci v2 config = %q, %v", name, err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".golangci.yml"))
	if err != nil || string(data) != golangciV2Config {
		t.Fatalf("golangci v2 content = %q, %v", data, err)
	}
	result, err := service.RunLint(context.Background(), id)
	if err != nil || result.IssueCount != 1 || result.Reports[0].Diagnostics[0].Message != "field X is unused" {
		t.Fatalf("RunLint golangci = %+v, %v", result, err)
	}

	// golangci v1 selects the legacy configuration.
	serviceV1 := NewService(&memoryStore{}, nil)
	t.Cleanup(serviceV1.Shutdown)
	rootV1 := t.TempDir()
	writeFixtureFile(t, rootV1, "go.mod", "module example.com/lint1\n\ngo 1.22\n")
	sessionV1, err := serviceV1.OpenProject(rootV1)
	if err != nil {
		t.Fatal(err)
	}
	idV1 := string(sessionV1.ID)
	t.Setenv("CSA2_GOLANGCI_V1", "1")
	golangciV1 := csa2InstallHelper(t, "golangci-lint")
	if err := serviceV1.ConfigureLinter(idV1, golangciV1); err != nil {
		t.Fatal(err)
	}
	detected, err = serviceV1.DetectLinter(idV1)
	if err != nil || detected.Version != "v1.60.0" {
		t.Fatalf("golangci v1 detection = %+v, %v", detected, err)
	}
	if name, err := serviceV1.LinterConfigFile(idV1, true); err != nil || name != ".golangci.yml" {
		t.Fatalf("golangci v1 config = %q, %v", name, err)
	}
	data, err = os.ReadFile(filepath.Join(rootV1, ".golangci.yml"))
	if err != nil || string(data) != golangciV1Config {
		t.Fatalf("golangci v1 content = %q, %v", data, err)
	}

	// RunLintChanged on a git repository: clean, then modify main.go.
	t.Setenv("CSA2_GOLANGCI_V1", "")
	repo := t.TempDir()
	writeFixtureFile(t, repo, "go.mod", "module example.com/lintchanged\n\ngo 1.22\n")
	writeFixtureFile(t, repo, "main.go", "package main\n\nfunc main() {}\n")
	gitCommand(t, repo, "init", "-q", "-b", "main")
	gitCommand(t, repo, "add", ".")
	gitCommand(t, repo, "commit", "-q", "-m", "initial")
	changedService := NewService(&memoryStore{}, nil)
	t.Cleanup(changedService.Shutdown)
	changedSession, err := changedService.OpenProject(repo)
	if err != nil {
		t.Fatal(err)
	}
	changedID := string(changedSession.ID)
	if _, err := changedService.SetToolAuthorization(changedID, true); err != nil {
		t.Fatal(err)
	}
	if err := changedService.ConfigureLinter(changedID, golangci); err != nil {
		t.Fatal(err)
	}
	clean, err := changedService.RunLintChanged(context.Background(), changedID)
	if err != nil || !clean.ChangedOnly || clean.IssueCount != 0 || clean.ChangedFiles != 0 {
		t.Fatalf("RunLintChanged clean = %+v, %v", clean, err)
	}
	writeFixtureFile(t, repo, "main.go", "package main\n\nfunc unusedNew() {}\n\nfunc main() {}\n")
	// The git read cache has a one-second TTL and is normally invalidated by the watcher.
	time.Sleep(1100 * time.Millisecond)
	changed, err := changedService.RunLintChanged(context.Background(), changedID)
	if err != nil || !changed.ChangedOnly || changed.ChangedFiles != 1 || changed.IssueCount != 1 || changed.Reports[0].RelativePath != "main.go" {
		t.Fatalf("RunLintChanged modified = %+v, %v", changed, err)
	}
}
