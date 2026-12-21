package codestudio

import (
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

func TestCSB2ResourcesAndRunSuggestions(t *testing.T) {
	service, id := openSweepSession(t, t.TempDir(), true)
	_ = service.ResourceUsage()

	if _, err := service.GetRunSuggestions("missing"); err == nil {
		t.Fatal("unknown session should fail")
	}
	if _, err := service.GetRunSuggestions(id); err != nil {
		t.Fatalf("GetRunSuggestions: %v", err)
	}

	root := t.TempDir()
	suggestions := finalizeSuggestions(root,
		[]run.Suggestion{
			{ID: "dup", UnitRoot: root, Configuration: run.Configuration{Kind: run.Kind("run"), Target: "."}},
			{ID: "dup", UnitRoot: root, Configuration: run.Configuration{Kind: run.Kind("run"), Target: "."}},
			{ID: "outside", UnitRoot: t.TempDir()},
			{ID: "main", UnitRoot: root, Configuration: run.Configuration{Kind: "java-main", Target: "Main", LanguageOptions: []byte(`{"mainClass":"App"}`)}},
		},
		[]RunConfiguration{{Kind: "java-main", Target: "Main", WorkingDirectory: ".", LanguageOptions: []byte(`{"mainClass":"App"}`)}},
	)
	if len(suggestions) != 2 {
		t.Fatalf("finalized suggestions = %+v", suggestions)
	}
	if !suggestions[1].Saved || suggestions[1].Configuration.WorkingDirectory != "." {
		t.Fatalf("saved match = %+v", suggestions[1])
	}
	if mainClassOf([]byte("not json")) != "" || mainClassOf([]byte(`{"mainClass":"X"}`)) != "X" {
		t.Fatal("mainClassOf parsing failed")
	}
}

func TestCSB2StudioWorkspacesLifecycle(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	initial, err := service.ListStudioWorkspaces()
	if err != nil || len(initial.Workspaces) != 1 || initial.ActiveID != DefaultStudioWorkspaceID {
		t.Fatalf("initial workspaces = %+v %v", initial, err)
	}
	created, err := service.CreateStudioWorkspace("  Feature  ")
	if err != nil || len(created.Workspaces) != 2 || created.ActiveID == DefaultStudioWorkspaceID {
		t.Fatalf("create = %+v %v", created, err)
	}
	var featureID string
	for _, workspace := range created.Workspaces {
		if workspace.Name == "Feature" {
			featureID = workspace.ID
		}
	}
	if featureID == "" {
		t.Fatalf("created workspace missing: %+v", created)
	}
	if _, err := service.RenameStudioWorkspace(featureID, "Renamed"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if _, err := service.RenameStudioWorkspace("missing", "Nope"); err == nil {
		t.Fatal("rename unknown should fail")
	}
	if _, err := service.RenameStudioWorkspace(featureID, "main"); err == nil {
		t.Fatal("duplicate name should fail")
	}
	if _, err := service.RenameStudioWorkspace(featureID, strings.Repeat("x", maxStudioWorkspaceName+1)); err == nil {
		t.Fatal("too long name should fail")
	}
	if state, err := service.SetActiveStudioWorkspace(DefaultStudioWorkspaceID); err != nil || state.ActiveID != DefaultStudioWorkspaceID {
		t.Fatalf("activate default = %+v %v", state, err)
	}
	if _, err := service.SetActiveStudioWorkspace("missing"); err == nil {
		t.Fatal("activate unknown should fail")
	}
	if _, err := service.DeleteStudioWorkspace(DefaultStudioWorkspaceID); err == nil {
		t.Fatal("delete default should fail")
	}
	if state, err := service.DeleteStudioWorkspace(featureID); err != nil || len(state.Workspaces) != 1 {
		t.Fatalf("delete = %+v %v", state, err)
	}
}

func TestCSB2SupervisorServiceWrappers(t *testing.T) {
	now := time.Now().UTC()
	store := &memoryStore{}
	payload := `{"version":1,"running":[` +
		`{"runId":"r2","sessionId":"s","startedAt":"` + now.Format(time.RFC3339) + `"},` +
		`{"runId":"r1","sessionId":"s","startedAt":"` + now.Add(-time.Hour).Format(time.RFC3339) + `"}]}`
	if err := store.Save([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if err := service.ConfigureSupervisorStore(store); err != nil {
		t.Fatalf("ConfigureSupervisorStore: %v", err)
	}
	interrupted := service.InterruptedProcesses()
	if len(interrupted) != 2 || interrupted[0].RunID != "r1" || interrupted[1].RunID != "r2" {
		t.Fatalf("interrupted = %+v", interrupted)
	}
	service.DismissInterruptedProcess("r1")
	interrupted = service.InterruptedProcesses()
	if len(interrupted) != 1 || interrupted[0].RunID != "r2" {
		t.Fatalf("after dismiss = %+v", interrupted)
	}
	if err := service.ConfigureSupervisorStore(&csb2LoadFailStore{}); err == nil {
		t.Fatal("store load failure should be reported")
	}
}

type csb2LoadFailStore struct{}

func (csb2LoadFailStore) Load() ([]byte, error) { return nil, csb2Err("load failed") }
func (csb2LoadFailStore) Save([]byte) error     { return nil }

type csb2Err string

func (e csb2Err) Error() string { return string(e) }

func TestCSB2RemoteInspectUnknownSession(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.InspectContainer("missing", "container"); err == nil {
		t.Fatal("InspectContainer accepted unknown session")
	}
}

func TestCSB2QuickOpenWarmerStop(t *testing.T) {
	warmer := newIndexWarmer()
	warmer.delay = 20 * time.Millisecond
	ran := make(chan struct{}, 1)
	warmer.schedule("s", func() { ran <- struct{}{} })
	warmer.stop("s")
	warmer.stop("s")
	select {
	case <-ran:
		t.Fatal("stopped warm callback must not run")
	case <-time.After(60 * time.Millisecond):
	}
}
