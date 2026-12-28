package agentspace

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/hubagent"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/terminal"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

type fakeTerminals struct {
	next int
	open map[string][]terminal.TerminalSession
}

func (f *fakeTerminals) OpenAgentTerminal(sessionID string, request terminal.TerminalRequest, _ []string) (terminal.TerminalSession, error) {
	f.next++
	opened := terminal.TerminalSession{ID: terminal.TerminalID(strings.Repeat("t", f.next)), Name: request.Name, Status: "running", StartedAt: time.Now()}
	f.open[sessionID] = append(f.open[sessionID], opened)
	return opened, nil
}

func (f *fakeTerminals) ListAgentTerminals(sessionID string) []terminal.TerminalSession {
	return f.open[sessionID]
}

func (f *fakeTerminals) CloseTerminal(id string) error {
	for session := range f.open {
		f.open[session] = slices.DeleteFunc(f.open[session], func(t terminal.TerminalSession) bool { return string(t.ID) == id })
	}
	return nil
}

type fixture struct {
	t        *testing.T
	manager  *Manager
	launches []hubagent.Launch
	folder   string
	other    string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	f := &fixture{t: t}
	var err error
	if f.folder, err = ApproveFolder(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if f.other, err = ApproveFolder(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	f.restart()
	return f
}

// restart is the app closing and opening again.
func (f *fixture) restart() {
	f.manager = NewManager(&fakeTerminals{open: map[string][]terminal.TerminalSession{}}, func(launch hubagent.Launch) (hubagent.Plan, error) {
		f.launches = append(f.launches, launch)
		return hubagent.Plan{Workspace: launch.Folder}, nil
	}, func(string) {})
}

func must[T any](f *fixture) func(T, error) T {
	return func(value T, err error) T {
		f.t.Helper()
		if err != nil {
			f.t.Fatal(err)
		}
		return value
	}
}

func (f *fixture) session(agents ...Agent) Session {
	f.t.Helper()
	project := must[Project](f)(f.manager.CreateProject("Payments", f.folder))
	session := must[Session](f)(f.manager.CreateSession(project.ID, "Timeout"))
	must[Opened](f)(f.manager.OpenSession(session.ID))
	for _, agent := range agents {
		session = must[Session](f)(f.manager.SaveAgent(session.ID, agent))
	}
	return session
}

func writer(name string) Agent {
	return Agent{Name: name, CLI: "claude", Profile: hubagent.ProfileWrite, Deny: []string{}}
}

func TestSessionsKeepTheirOwnContextAndStartNothing(t *testing.T) {
	f := newFixture(t)
	first := f.session(writer("A"))
	second := must[Session](f)(f.manager.CreateSession(first.ProjectID, "Second"))
	transcript := map[string]string{first.Agents[0].ID: "Authorization: Bearer abcdefghijklmnopqrstuvwxyz0123456789"}
	if err := f.manager.SaveSession(first.ID, "{}", `{"tab":"one","headers":[{"key":"Authorization","value":"Bearer xyz"}]}`, transcript); err != nil {
		t.Fatal(err)
	}
	if err := f.manager.SaveSession(second.ID, "{}", `{"tab":"two"}`, nil); err != nil {
		t.Fatal(err)
	}
	// A window without request tabs must not erase them.
	if err := f.manager.SaveSession(first.ID, "{}", "", nil); err != nil {
		t.Fatal(err)
	}
	f.restart()
	one := must[Opened](f)(f.manager.OpenSession(first.ID))
	two := must[Opened](f)(f.manager.OpenSession(second.ID))
	if !strings.Contains(one.Content.State, `"one"`) || !strings.Contains(two.Content.State, `"two"`) {
		t.Fatalf("states mixed: %q, %q", one.Content.State, two.Content.State)
	}
	if saved := one.Content.Transcripts[first.Agents[0].ID]; saved == "" || strings.Contains(saved, "abcdefghij") || strings.Contains(one.Content.State, "xyz") {
		t.Fatalf("a secret was stored: %q, %q", saved, one.Content.State)
	}
	if len(f.launches) != 0 || len(one.Running) != 0 {
		t.Fatal("opening a session started something")
	}
	if agent := one.Session.Agents[0]; agent.Profile != hubagent.ProfileRead || len(agent.Deny) != 2 {
		t.Fatalf("a reopened session kept its rights: %+v", agent)
	}
}

func TestWriteBelongsToOneAgentAndOneFolder(t *testing.T) {
	f := newFixture(t)
	reader := writer("B")
	reader.Profile = hubagent.ProfileRead
	session := f.session(writer("A"), reader)
	a, b := session.Agents[0], session.Agents[1]
	for _, agent := range []Agent{a, b} {
		must[Running](f)(f.manager.StartAgent(session.ID, agent.ID, 80, 24, 0))
	}
	if f.launches[0].Profile != hubagent.ProfileWrite || f.launches[1].Profile != hubagent.ProfileRead {
		t.Fatalf("profiles = %v, %v", f.launches[0].Profile, f.launches[1].Profile)
	}
	moved := a
	moved.Folder = f.other
	if _, err := f.manager.SaveAgent(session.ID, moved); err == nil {
		t.Fatal("a running agent changed folder")
	}
	if err := f.manager.StopAgent(session.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if running := f.manager.Running(session.ID); len(running) != 1 || running[0].AgentID != b.ID {
		t.Fatalf("stopping A left %+v", running)
	}
	session = must[Session](f)(f.manager.SaveAgent(session.ID, moved))
	if session.Agents[0].Profile != hubagent.ProfileRead || session.Agents[0].Conversation != "" {
		t.Fatalf("A kept its rights in the new folder: %+v", session.Agents[0])
	}
	if _, err := f.manager.SetProjectFolder(session.ProjectID, f.other); err == nil {
		t.Fatal("the project moved under a running agent")
	}
	stranger := moved
	stranger.Folder = t.TempDir()
	if _, err := f.manager.SaveAgent(session.ID, stranger); err == nil {
		t.Fatal("a folder the user never picked was accepted")
	}
}

func TestFullAccessEndsByItself(t *testing.T) {
	f := newFixture(t)
	synctest.Test(t, func(t *testing.T) {
		full := writer("A")
		full.Profile = hubagent.ProfileFull
		session := f.session(full)
		id := session.Agents[0].ID
		if _, err := f.manager.StartAgent(session.ID, id, 0, 0, 0); err == nil {
			t.Fatal("full access without a duration")
		}
		must[Running](f)(f.manager.StartAgent(session.ID, id, 0, 0, 5))
		time.Sleep(5*time.Minute + time.Second)
		synctest.Wait()
		opened := must[Opened](f)(f.manager.OpenSession(session.ID))
		if len(opened.Running) != 0 || opened.Session.Agents[0].Profile != hubagent.ProfileRead {
			t.Fatalf("full access outlived its duration: %+v", opened)
		}
	})
}

func TestConversationResumesInTheSameFolder(t *testing.T) {
	f := newFixture(t)
	session := f.session(writer("A"))
	id := session.Agents[0].ID
	for range 2 {
		must[Running](f)(f.manager.StartAgent(session.ID, id, 0, 0, 0))
	}
	first, second := f.launches[0], f.launches[1]
	if first.Resume || !second.Resume || first.Conversation == "" || first.Conversation != second.Conversation {
		t.Fatalf("launches = %+v, %+v", first, second)
	}
	copied := must[Session](f)(f.manager.DuplicateSession(session.ID, "Copy"))
	if copied.Agents[0].Conversation != "" || copied.Agents[0].ID == id {
		t.Fatalf("copy = %+v", copied.Agents[0])
	}
}

func TestActivityComesOnlyFromRunningAgents(t *testing.T) {
	f := newFixture(t)
	session := f.session(writer("A"))
	id := session.Agents[0].ID
	event := ReportedActivity{Agent: session.ID + "." + id, ID: "1", Tool: "kafka_browse", Phase: "started", Arguments: map[string]any{"topic": "payments", "password": "hunter2"}}
	if _, err := f.manager.Record(event); err == nil {
		t.Fatal("an agent that is not running reported activity")
	}
	must[Running](f)(f.manager.StartAgent(session.ID, id, 0, 0, 0))
	must[Activity](f)(f.manager.Record(event))
	event.Phase = "finished"
	must[Activity](f)(f.manager.Record(event))
	list := f.manager.Activities(session.ID)
	if len(list) != 1 || list[0].Phase != "finished" || list[0].AgentName != "A" || list[0].Arguments["password"] == "hunter2" {
		t.Fatalf("activities = %+v", list)
	}
}

func TestMissingFolderIsReported(t *testing.T) {
	f := newFixture(t)
	session := f.session()
	project := must[Project](f)(load[Project](projectPrefix + session.ProjectID))
	project.Folder = filepath.Join(f.folder, "gone")
	if err := save(projectPrefix+project.ID, project); err != nil {
		t.Fatal(err)
	}
	if views := must[[]ProjectView](f)(f.manager.Overview()); !views[0].FolderMissing || len(views[0].Sessions) != 1 {
		t.Fatalf("overview = %+v", views)
	}
	must[Project](f)(f.manager.SetProjectFolder(project.ID, f.other))
	if views := must[[]ProjectView](f)(f.manager.Overview()); views[0].FolderMissing {
		t.Fatal("relinking did not work")
	}
}
