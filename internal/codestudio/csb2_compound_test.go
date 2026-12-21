package codestudio

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

func TestCSB2ComposeUpTarget(t *testing.T) {
	root := t.TempDir()
	session := testSession(root)
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)

	cases := []struct {
		name   string
		config RunConfiguration
		wantOK bool
	}{
		{"not compose", RunConfiguration{Kind: RunKindGoTool, Target: "env", ProgramArguments: []string{"up"}}, false},
		{"bad command", RunConfiguration{Kind: RunKindDockerCompose, ProgramArguments: []string{"bogus"}}, false},
		{"bad service", RunConfiguration{Kind: RunKindDockerCompose, ProgramArguments: []string{"up", "bad service"}}, false},
		{"down", RunConfiguration{Kind: RunKindDockerCompose, ProgramArguments: []string{"down"}}, false},
		{"escaping workdir", RunConfiguration{Kind: RunKindDockerCompose, ProgramArguments: []string{"up"}, WorkingDirectory: "../outside"}, false},
	}
	for _, tc := range cases {
		if _, _, ok := service.composeUpTarget(session, tc.config); ok != tc.wantOK {
			t.Errorf("%s: ok = %v, want %v", tc.name, ok, tc.wantOK)
		}
	}

	file, services, ok := service.composeUpTarget(session, RunConfiguration{Kind: RunKindDockerCompose, ProgramArguments: []string{"up", "db", "cache"}})
	if !ok || file != filepath.Join(root, "docker-compose.yml") || strings.Join(services, ",") != "db,cache" {
		t.Fatalf("default target = %q %v %v", file, services, ok)
	}
	file, services, ok = service.composeUpTarget(session, RunConfiguration{Kind: RunKindDockerCompose, Target: "deploy/compose.yml", ProgramArguments: []string{"up"}})
	if !ok || file != filepath.Join(root, "deploy", "compose.yml") || len(services) != 0 {
		t.Fatalf("custom target = %q %v %v", file, services, ok)
	}
}

func TestCSB2StartCompoundValidationAndStartErrors(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/csb2\n\ngo 1.22\n")
	service, id := openSweepSession(t, root, true)
	session, err := service.session(id)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := service.startCompound(session, RunConfiguration{Name: "stack", Kind: RunKindCompound, Compound: []string{"missing"}}, nil); err == nil {
		t.Fatal("missing member should fail")
	}
	join := func(config RunConfiguration) RunConfiguration {
		t.Helper()
		saved, err := service.SaveRunConfiguration(id, config)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	member := join(RunConfiguration{Name: "member", Kind: RunKindGoTool, Target: "version"})
	member2 := join(RunConfiguration{Name: "member2", Kind: RunKindGoTool, Target: "env"})
	nested := join(RunConfiguration{Name: "nested", Kind: RunKindCompound, Compound: []string{member.ID, member2.ID}})
	if err := service.validateCompound(session, RunConfiguration{Name: "outer", Kind: RunKindCompound, Compound: []string{nested.ID, member.ID}}); err == nil || !strings.Contains(err.Error(), "cannot contain another compound") {
		t.Fatalf("nested compound = %v", err)
	}
	if _, err := service.startCompound(session, RunConfiguration{Name: "stack", Kind: RunKindCompound, PreRun: []string{"missing"}}, nil); err == nil {
		t.Fatal("missing pre-run task should fail")
	}

	badTask := join(RunConfiguration{Name: "badcmd", Kind: RunKindCommand, Target: "definitely-missing-csb2-cmd"})
	if _, err := service.startCompound(session, RunConfiguration{Name: "stack", Kind: RunKindCompound, PreRun: []string{badTask.ID}}, nil); err == nil || !strings.Contains(err.Error(), "badcmd") {
		t.Fatalf("failing first task = %v", err)
	}

	compose := join(RunConfiguration{
		Name: "db", Kind: RunKindDockerCompose, ProgramArguments: []string{"up"},
		Environment: []EnvironmentEntry{{Key: "DB_PASSWORD", Secret: true}},
	})
	if _, err := service.startCompound(session, RunConfiguration{Name: "stack", Kind: RunKindCompound, Compound: []string{compose.ID}}, nil); err == nil || !strings.Contains(err.Error(), "db") {
		t.Fatalf("compose start error = %v", err)
	}
}

func TestCSB2StartCompoundPortReadyGate(t *testing.T) {
	requireGo(t)
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/csb2gate\n\ngo 1.22\n")
	service, id := openSweepSession(t, root, true)
	save := func(config RunConfiguration) RunConfiguration {
		t.Helper()
		saved, err := service.SaveRunConfiguration(id, config)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	api := save(RunConfiguration{Name: "api", Kind: RunKindGoTool, Target: "version", Port: 1})
	worker := save(RunConfiguration{Name: "worker", Kind: RunKindGoTool, Target: "env"})
	stack := save(RunConfiguration{Name: "stack", Kind: RunKindCompound, Compound: []string{api.ID, worker.ID}})
	if _, err := service.StartConfiguredRun(id, stack.ID, nil); err != nil {
		t.Fatal(err)
	}
	waitRuns(t, service, id, 1)
	time.Sleep(700 * time.Millisecond)
	runs, err := service.ListRuns(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("the gated member should not start after the port gate failed: %+v", runs)
	}
}

func TestCSB2ContinueCompoundComposeError(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	service.continueCompound("stack", Execution{ID: "anchor"}, []composeMember{{name: "db", file: filepath.Join(root, "docker-compose.yml")}}, []Execution{{ID: "missing"}}, nil, nil)
}

func TestCSB2ContinueCompoundTasksAndOthers(t *testing.T) {
	requireGo(t)
	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/csb2chain\n\ngo 1.22\n")
	service, id := openSweepSession(t, root, true)
	zero := 0
	anchorOK := Execution{ID: "anchor-ok", Status: "exited", ExitCode: &zero}
	anchorRunning := Execution{ID: "anchor-running", Status: "running"}

	// First task already finished successfully as the anchor, nothing else to start.
	service.continueCompound("stack", anchorOK, nil, nil, []chainStep{{name: "first"}}, nil)
	// First task failed: remaining tasks and services are skipped.
	service.continueCompound("stack", anchorRunning, nil, nil, []chainStep{{name: "first"}}, nil)

	// Second task cannot start.
	service.continueCompound("stack", anchorOK, nil, nil, []chainStep{
		{name: "first"},
		{name: "bad", request: RunRequest{SessionID: SessionID(id), Kind: "run", Target: "../outside"}},
	}, nil)
	// Second task runs and exits non-zero.
	service.continueCompound("stack", anchorOK, nil, nil, []chainStep{
		{name: "first"},
		{name: "fail", request: RunRequest{SessionID: SessionID(id), Kind: "command", Target: "go", ProgramArguments: []string{"definitely-not-a-subcommand"}}},
	}, nil)

	// Others all fail to start.
	service.continueCompound("stack", Execution{ID: "anchor"}, nil, nil, nil, []run.Step{{
		Name: "bad-service",
		Start: func() (Execution, error) {
			return Execution{}, errors.New("boom")
		},
	}})

	if got := plural(1, "service", "services"); got != "service" {
		t.Fatalf("plural(1) = %q", got)
	}
	if got := plural(3, "service", "services"); got != "services" {
		t.Fatalf("plural(3) = %q", got)
	}
}
