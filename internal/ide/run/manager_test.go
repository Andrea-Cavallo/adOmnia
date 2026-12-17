package run

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func configNames(configs []Configuration) []string {
	names := make([]string, 0, len(configs))
	for _, config := range configs {
		names = append(names, config.Name)
	}
	return names
}

func TestConfigurationManagerLifecycle(t *testing.T) {
	manager := NewManager(nil)
	api, err := manager.Save("s1", Configuration{Name: "api", Kind: "run", Port: 8080, Environment: []EnvironmentEntry{{Key: "TOKEN", Value: "secret", Secret: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(api.ID, "cfg-") || api.SessionID != "s1" || api.Order != 0 || api.CreatedAt.IsZero() {
		t.Fatalf("saved = %+v", api)
	}
	worker, _ := manager.Save("s1", Configuration{Name: "worker", Kind: "run"})
	if _, err := manager.Save("s2", Configuration{Name: "other session", Kind: "run"}); err != nil {
		t.Fatal(err)
	}
	if got := configNames(manager.List("s1")); !slices.Equal(got, []string{"api", "worker"}) {
		t.Fatalf("List = %v", got)
	}

	// Update keeps identity, creation time and position.
	api.Name = "api v2"
	updated, err := manager.Save("s1", api)
	if err != nil || updated.ID != api.ID || updated.Order != 0 || !updated.CreatedAt.Equal(api.CreatedAt) {
		t.Fatalf("update = %+v, %v", updated, err)
	}

	// The returned copies are independent of the stored state.
	got, err := manager.Get("s1", api.ID)
	if err != nil {
		t.Fatal(err)
	}
	got.Environment[0].Value = "mutated"
	if again, _ := manager.Get("s1", api.ID); again.Environment[0].Value != "secret" {
		t.Fatal("Get leaked internal state")
	}
	if _, err := manager.Get("s2", api.ID); err == nil {
		t.Fatal("a configuration must not cross sessions")
	}

	copy1, err := manager.Duplicate("s1", api.ID)
	if err != nil || copy1.Name != "api v2 copy" || copy1.ID == api.ID || copy1.Order != 2 {
		t.Fatalf("duplicate = %+v, %v", copy1, err)
	}
	copy2, _ := manager.Duplicate("s1", api.ID)
	if copy2.Name != "api v2 copy 2" {
		t.Fatalf("second duplicate name = %q", copy2.Name)
	}
	if _, err := manager.Duplicate("s1", "missing"); err == nil {
		t.Fatal("duplicate of a missing configuration")
	}

	renamed, err := manager.Rename("s1", worker.ID, "  jobs  ")
	if err != nil || renamed.Name != "jobs" {
		t.Fatalf("rename = %+v, %v", renamed, err)
	}
	if _, err := manager.Rename("s1", worker.ID, "  "); err == nil {
		t.Fatal("empty name accepted")
	}
	if _, err := manager.Rename("s1", "missing", "x"); err == nil {
		t.Fatal("rename of a missing configuration")
	}

	// Unknown ids are ignored and a duplicate keeps its last position.
	reordered, err := manager.Reorder("s1", []string{copy2.ID, worker.ID, "stranger", api.ID, copy1.ID, worker.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got := configNames(reordered); !slices.Equal(got, []string{"api v2 copy 2", "api v2", "api v2 copy", "jobs"}) {
		t.Fatalf("reorder = %v", got)
	}
	for index, config := range reordered {
		if config.Order != index {
			t.Fatalf("orders must be compacted: %+v", reordered)
		}
	}
	if _, err := manager.Reorder("s1", []string{api.ID}); err == nil {
		t.Fatal("an incomplete reorder must be refused")
	}

	if err := manager.Delete("s1", worker.ID); err != nil {
		t.Fatal(err)
	}
	if err := manager.Delete("s1", worker.ID); err == nil {
		t.Fatal("double delete accepted")
	}
	for index, config := range manager.List("s1") {
		if config.Order != index || config.ID == worker.ID {
			t.Fatalf("after delete: %+v", manager.List("s1"))
		}
	}

	manager.CloseSession("s1")
	if len(manager.List("s1")) != 0 || len(manager.List("s2")) != 1 {
		t.Fatal("CloseSession must drop only its session")
	}
}

func TestConfigurationManagerValidatesAndLimits(t *testing.T) {
	manager := NewManager(nil)
	for name, config := range map[string]Configuration{
		"port":          {Name: "x", Port: 70000},
		"self pre-run":  {ID: "a", Name: "x", PreRun: []string{"a"}},
		"self post-run": {ID: "a", Name: "x", PostRun: []string{"a"}},
	} {
		if _, err := manager.Save("s", config); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
	for index := range maxConfigurationsPerSession {
		if _, err := manager.Save("s", Configuration{Name: fmt.Sprint(index)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := manager.Save("s", Configuration{Name: "one too many"}); err == nil {
		t.Fatal("the per-session limit was not enforced")
	}
	if manager.Import("s", Configuration{ID: "shared", Name: "shared"}) {
		t.Fatal("Import must respect the per-session limit")
	}
}

func TestConfigurationManagerSnapshotRedactsSecretsAndReplaceRestores(t *testing.T) {
	manager := NewManager(nil)
	saved, _ := manager.Save("b", Configuration{Name: "build", Kind: "docker-build",
		Environment: []EnvironmentEntry{{Key: "PUBLIC", Value: "1"}, {Key: "TOKEN", Value: "s3cret", Secret: true}},
		Docker:      DockerOptions{BuildArgs: []EnvironmentEntry{{Key: "NPM_TOKEN", Value: "n", Secret: true}, {Key: "V", Value: "2"}}},
	})
	_, _ = manager.Save("a", Configuration{Name: "first"})

	snapshot := manager.Snapshot()
	if len(snapshot) != 2 || snapshot[0].SessionID != "a" {
		t.Fatalf("snapshot must be sorted by session: %+v", snapshot)
	}
	build := snapshot[1]
	if build.Environment[0].Value != "1" || build.Environment[1].Value != "" || build.Docker.BuildArgs[0].Value != "" || build.Docker.BuildArgs[1].Value != "2" {
		t.Fatalf("secrets not redacted: %+v", build)
	}
	if live, _ := manager.Get("b", saved.ID); live.Environment[1].Value != "s3cret" {
		t.Fatal("Snapshot must not change the in-memory secret")
	}

	restored := NewManager(nil)
	snapshot = append(snapshot,
		Configuration{ID: "", SessionID: "b", Name: "no id"},
		Configuration{ID: "x", SessionID: "", Name: "no session"},
		Configuration{ID: "bad", SessionID: "b", Name: "bad", Port: -1},
		Configuration{ID: "early", SessionID: "b", Name: "early", Order: -1},
	)
	restored.Replace(snapshot)
	if got := configNames(restored.List("b")); !slices.Equal(got, []string{"early", "build"}) {
		t.Fatalf("Replace = %v", got)
	}
	if got := restored.List("b")[1]; got.ID != saved.ID || !got.CreatedAt.Equal(saved.CreatedAt) {
		t.Fatalf("Replace must keep identity and timestamps: %+v", got)
	}
}

func TestConfigurationManagerImportSharedConfigurations(t *testing.T) {
	manager := NewManager(nil)
	shared := Configuration{ID: "team-api", Name: "API", Kind: "run", Environment: []EnvironmentEntry{{Key: "TOKEN", Secret: true}}}
	if !manager.Import("s", shared) {
		t.Fatal("a new shared configuration must be imported")
	}
	imported, err := manager.Get("s", "team-api")
	if err != nil || !imported.Shared || imported.SessionID != "s" {
		t.Fatalf("imported = %+v, %v", imported, err)
	}

	// Local-only state survives a re-import; identical content is not a change.
	manager.mu.Lock()
	manager.configs["s"][0].Pinned = true
	manager.configs["s"][0].Environment[0].Value = "local secret"
	manager.mu.Unlock()
	if manager.Import("s", shared) {
		t.Fatal("unchanged shared content reported as a change")
	}
	changed := shared
	changed.Name = "API (renamed)"
	if !manager.Import("s", changed) {
		t.Fatal("a changed shared configuration must be applied")
	}
	if got, _ := manager.Get("s", "team-api"); got.Name != "API (renamed)" || !got.Pinned {
		t.Fatalf("after re-import: %+v", got)
	}
	if manager.Import("s", Configuration{ID: "bad", Port: 99999}) {
		t.Fatal("an invalid shared configuration must be skipped")
	}
}

func TestUniqueNameGivesUpAfterManyClashes(t *testing.T) {
	existing := []Configuration{{Name: "x"}}
	for suffix := 2; suffix < 100; suffix++ {
		existing = append(existing, Configuration{Name: fmt.Sprintf("x %d", suffix)})
	}
	if got := uniqueName(existing, "x"); got != "x" {
		t.Fatalf("uniqueName = %q", got)
	}
}

type fakeRunner struct {
	kinds []string
	spec  CommandSpec
	err   error
}

func (r fakeRunner) RunKinds() []string { return r.kinds }
func (r fakeRunner) CommandSpec(request Request) (CommandSpec, error) {
	spec := r.spec
	spec.Arguments = append(spec.Arguments, request.Target)
	return spec, r.err
}

func TestManagerStartBuildsAndRunsTheRunnerCommand(t *testing.T) {
	processes, recorded := newManager(t)
	manager := NewManager(nil)
	helper := helperSpec(t, "echo")
	runner := fakeRunner{kinds: []string{"script"}, spec: CommandSpec{Executable: helper.Executable, Arguments: helper.Arguments[:1], DisplayCommand: "helper"}}
	request := Request{Kind: "script", WorkingDirectory: helper.WorkingDirectory, Target: "-test.v=false", Environment: helper.Environment}

	execution, err := manager.Start(processes, "s1", runner, request)
	if err != nil {
		t.Fatal(err)
	}
	if execution.SessionID != "s1" || execution.Kind != "script" || execution.WorkingDirectory != request.WorkingDirectory {
		t.Fatalf("execution = %+v", execution)
	}
	if finished := recorded.waitFinished(t); finished.ExitCode == nil || *finished.ExitCode != 0 {
		t.Fatalf("finished = %+v", finished)
	}
	if !strings.Contains(recorded.text(execution.ID, "stdout"), "stdout-line") {
		t.Fatal("the runner environment did not reach the process")
	}

	if _, err := manager.Start(processes, "s1", nil, request); err == nil {
		t.Fatal("a nil runner must be refused")
	}
	if _, err := manager.Start(processes, "s1", runner, Request{Kind: "test"}); err == nil || !strings.Contains(err.Error(), "unsupported run type") {
		t.Fatalf("unsupported kind: err = %v", err)
	}
	failing := fakeRunner{kinds: []string{"script"}, err: errors.New("no main")}
	if _, err := manager.Start(processes, "s1", failing, request); err == nil || err.Error() != "no main" {
		t.Fatalf("runner error lost: %v", err)
	}
}

func TestManagerStartKeepsRunnerEnvironment(t *testing.T) {
	processes, recorded := newManager(t)
	helper := helperSpec(t, "echo")
	runner := fakeRunner{kinds: []string{"script"}, spec: CommandSpec{Executable: helper.Executable, Arguments: helper.Arguments, Environment: helper.Environment}}
	// The request has no environment: the runner's own one must be used.
	execution, err := NewManager(nil).Start(processes, "s", runner, Request{Kind: "script", WorkingDirectory: helper.WorkingDirectory, Target: "-test.v=false"})
	if err != nil {
		t.Fatal(err)
	}
	if !processes.WaitStopped(execution.ID, 30*time.Second) {
		t.Fatal("run did not stop")
	}
	recorded.waitFinished(t)
	if !strings.Contains(recorded.text(execution.ID, "stdout"), "stdout-line") {
		t.Fatal("runner environment ignored")
	}
}
