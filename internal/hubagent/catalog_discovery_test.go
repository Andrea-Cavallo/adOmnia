package hubagent

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func fakeExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("fake executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func isolatedPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("NoDefaultCurrentDirectoryInExePath", "1")
	return dir
}

func TestSpecFindPrefersTheFirstAvailableCommand(t *testing.T) {
	dir := isolatedPath(t)
	agent := spec{id: "fake", commands: []string{"fake-first", "fake-second"}}
	if got := agent.find(); got != "" {
		t.Fatalf("find without executables = %q", got)
	}
	second := fakeExecutable(t, dir, "fake-second")
	if got := agent.find(); got != second {
		t.Fatalf("fallback find = %q, want %q", got, second)
	}
	first := fakeExecutable(t, dir, "fake-first")
	if got := agent.find(); got != first {
		t.Fatalf("preferred find = %q, want %q", got, first)
	}
}

func TestDetectLocateAndPlansUseTheAllowlist(t *testing.T) {
	dir := isolatedPath(t)
	codex := fakeExecutable(t, dir, "codex")
	copilot := fakeExecutable(t, dir, "copilot")
	if got := Locate("codex"); got != codex {
		t.Fatalf("Locate(codex) = %q, want %q", got, codex)
	}
	if got := Locate("not-allowlisted"); got != "" {
		t.Fatalf("Locate(unknown) = %q", got)
	}

	agents := Detect()
	if len(agents) != len(specs) {
		t.Fatalf("Detect returned %d agents, want %d", len(agents), len(specs))
	}
	index := slices.IndexFunc(agents, func(agent Agent) bool { return agent.ID == "codex" })
	if index < 0 {
		t.Fatal("Codex is missing from Detect")
	}
	if agents[index].Path != codex || !agents[index].Connected {
		t.Fatalf("Codex detection = %+v", agents[index])
	}
	index = slices.IndexFunc(agents, func(agent Agent) bool { return agent.ID == "gemini" })
	if index < 0 {
		t.Fatal("Gemini is missing from Detect")
	}
	if agents[index].Path != "" || agents[index].Connected {
		t.Fatalf("Gemini detection = %+v", agents[index])
	}

	plan, err := NewPlan("codex", "/opt/adomnia", "/work/app", t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Executable != codex || plan.Command == "" || !strings.Contains(plan.Config, "--read-only") {
		t.Fatalf("NewPlan = %+v", plan)
	}
	launchPlan, err := NewLaunchPlan(Launch{Agent: "copilot", Folder: "/work/app", Profile: ProfileOwn}, "/opt/adomnia", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if launchPlan.Executable != copilot || launchPlan.Config == "" || !launchPlan.Connected {
		t.Fatalf("NewLaunchPlan = %+v", launchPlan)
	}

	environment := launchPlan.Environ()
	for _, want := range []string{"TERM=xterm-256color", "COLORTERM=truecolor"} {
		if !slices.Contains(environment, want) {
			t.Errorf("environment lacks %q", want)
		}
	}
	launchPlan.Environment["ADOMNIA_TEST_VALUE"] = "present"
	if !slices.Contains(launchPlan.Environ(), "ADOMNIA_TEST_VALUE=present") {
		t.Fatal("plan environment was not propagated")
	}
}

func TestPlansReportAMissingExecutable(t *testing.T) {
	isolatedPath(t)
	if _, err := NewPlan("codex", "adomnia", t.TempDir(), t.TempDir(), false); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("NewPlan missing executable = %v", err)
	}
	if _, err := NewLaunchPlan(Launch{Agent: "codex", Folder: t.TempDir(), Profile: ProfileRead}, "adomnia", t.TempDir()); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("NewLaunchPlan missing executable = %v", err)
	}
}
