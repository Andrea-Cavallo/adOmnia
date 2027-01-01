package agentspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func TestProjectSessionAndAgentLifecycle(t *testing.T) {
	f := newFixture(t)
	project := must[Project](f)(f.manager.CreateProject("  Payments   EU  ", f.folder))
	if project.Name != "Payments EU" {
		t.Fatalf("name = %q", project.Name)
	}
	refs := Refs{
		Collections:  []Ref{{ID: "collection", Name: "Collection"}},
		Environments: []Ref{{ID: "environment", Name: "Environment"}},
		Brokers:      []Ref{{ID: "broker", Name: "Broker"}},
		Databases:    []Ref{{ID: "database", Name: "Database"}},
	}
	project = must[Project](f)(f.manager.SetProjectRefs(project.ID, refs))
	if project.Refs.Collections[0].ID != "collection" || project.Refs.Databases[0].ID != "database" {
		t.Fatalf("refs = %+v", project.Refs)
	}
	project = must[Project](f)(f.manager.RenameProject(project.ID, "Receipts"))
	if project.Name != "Receipts" {
		t.Fatalf("renamed project = %+v", project)
	}

	session := must[Session](f)(f.manager.CreateSession(project.ID, "First"))
	session = must[Session](f)(f.manager.RenameSession(session.ID, "Renamed"))
	session = must[Session](f)(f.manager.SaveAgent(session.ID, writer("A")))
	agentID := session.Agents[0].ID
	must[Opened](f)(f.manager.OpenSession(session.ID))
	must[Running](f)(f.manager.StartAgent(session.ID, agentID, 80, 24, 0))
	if err := f.manager.CloseSession(session.ID); err != nil {
		t.Fatal(err)
	}
	if running := f.manager.Running(session.ID); len(running) != 0 {
		t.Fatalf("close left agents running: %+v", running)
	}
	session = must[Session](f)(f.manager.RemoveAgent(session.ID, agentID))
	if len(session.Agents) != 0 {
		t.Fatalf("remove left agents: %+v", session.Agents)
	}

	// Removing the project also removes its sessions and their saved content.
	if err := f.manager.RemoveProject(project.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := load[Session](sessionPrefix + session.ID); !errors.Is(err, errNotFound) {
		t.Fatalf("session still exists: %v", err)
	}
	if _, err := load[Project](projectPrefix + project.ID); !errors.Is(err, errNotFound) {
		t.Fatalf("project still exists: %v", err)
	}
	if _, err := f.manager.RenameProject(project.ID, "Missing"); !errors.Is(err, errNotFound) {
		t.Fatalf("renaming a missing project = %v", err)
	}
	if _, err := f.manager.CreateSession(project.ID, "Missing"); !errors.Is(err, errNotFound) {
		t.Fatalf("creating a session in a missing project = %v", err)
	}
}

func TestAgentConversationRemovalAndValidation(t *testing.T) {
	f := newFixture(t)
	session := f.session(writer("A"))
	agentID := session.Agents[0].ID
	must[Running](f)(f.manager.StartAgent(session.ID, agentID, 0, 0, 0))
	must[Running](f)(f.manager.StartAgent(session.ID, agentID, 0, 0, 0))
	if f.launches[0].Conversation == "" {
		t.Fatal("the first start did not create a conversation")
	}
	session = must[Session](f)(f.manager.ForgetConversation(session.ID, agentID))
	if session.Agents[0].Conversation != "" {
		t.Fatalf("conversation was not forgotten: %+v", session.Agents[0])
	}
	session = must[Session](f)(f.manager.RemoveAgent(session.ID, agentID))
	if len(session.Agents) != 0 {
		t.Fatalf("agents = %+v", session.Agents)
	}

	missing := writer("Missing")
	missing.ID = "missing"
	if _, err := f.manager.SaveAgent(session.ID, missing); !errors.Is(err, errNotFound) {
		t.Fatalf("saving a missing agent = %v", err)
	}
	invalid := writer("Invalid")
	invalid.Model = "not a valid model"
	if _, err := f.manager.SaveAgent(session.ID, invalid); err == nil {
		t.Fatal("an invalid model was accepted")
	}
	if _, err := f.manager.SaveAgent(session.ID, Agent{}); err == nil {
		t.Fatal("an empty name was accepted")
	}
	if _, err := f.manager.StartAgent(session.ID, "missing", 0, 0, 0); !errors.Is(err, errNotFound) {
		t.Fatalf("starting a missing agent = %v", err)
	}

	project := must[Project](f)(f.manager.CreateProject("Closed", f.folder))
	closed := must[Session](f)(f.manager.CreateSession(project.ID, "Closed"))
	closed = must[Session](f)(f.manager.SaveAgent(closed.ID, writer("A")))
	if _, err := f.manager.StartAgent(closed.ID, closed.Agents[0].ID, 0, 0, 0); err == nil {
		t.Fatal("an agent started in a session that was never opened")
	}
}

func TestContentMergeLimitsRedactionAndTranscriptTail(t *testing.T) {
	original := Content{
		State:       `{"old":true}`,
		Transcripts: map[string]string{"a": "old-a", "b": "old-b"},
	}
	agents := []Agent{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	fresh := strings.Repeat("a", maxTranscriptBytes+100) + "\ntoken=abcdefgh"
	merged, err := original.merge(`{"headers":[{"key":"Authorization","value":"Bearer abcdefgh"}]}`, map[string]string{
		"a":       fresh,
		"c":       "",
		"unknown": "ignored",
	}, agents)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(merged.State, "abcdefgh") || !strings.Contains(merged.State, "***") {
		t.Fatalf("state was not redacted: %q", merged.State)
	}
	if merged.Transcripts["a"] != "token=***" {
		t.Fatalf("fresh transcript = %q", merged.Transcripts["a"])
	}
	if merged.Transcripts["b"] != "old-b" {
		t.Fatalf("stored transcript = %q", merged.Transcripts["b"])
	}
	if _, ok := merged.Transcripts["c"]; ok {
		t.Fatal("an empty transcript was stored")
	}
	if _, ok := merged.Transcripts["unknown"]; ok {
		t.Fatal("a transcript without an agent was stored")
	}

	kept, err := merged.merge("", nil, agents)
	if err != nil {
		t.Fatal(err)
	}
	if kept.State != merged.State || kept.Transcripts["b"] != "old-b" {
		t.Fatalf("empty autosave erased content: %+v", kept)
	}
	if _, err := original.merge(strings.Repeat("x", maxStateBytes+1), nil, nil); err == nil {
		t.Fatal("oversized state was accepted")
	}

	for _, tc := range []struct {
		name  string
		text  string
		limit int
		want  string
	}{
		{name: "short", text: "abc", limit: 3, want: "abc"},
		{name: "whole last line", text: "header\nbody", limit: 6, want: "body"},
		{name: "no newline", text: "abcdef", limit: 3, want: "def"},
		{name: "invalid UTF-8", text: string([]byte{'a', 0xff, 'b'}), limit: 2, want: "b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tail(tc.text, tc.limit); got != tc.want {
				t.Fatalf("tail = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNameAndFolderValidation(t *testing.T) {
	if name, err := cleanName("  one\n two\tthree  "); err != nil || name != "one two three" {
		t.Fatalf("cleanName = %q, %v", name, err)
	}
	if _, err := cleanName(strings.Repeat("€", maxNameRunes)); err != nil {
		t.Fatalf("80 Unicode characters were rejected: %v", err)
	}
	if _, err := cleanName(strings.Repeat("€", maxNameRunes+1)); err == nil {
		t.Fatal("81 Unicode characters were accepted")
	}
	for _, text := range []string{
		"Authorization: Bearer abcdefgh",
		"cookie: session=abcdefgh",
		"password = 'hunter2'",
		"Basic abcdefgh",
	} {
		if redacted := redactText(text); strings.Contains(redacted, "abcdefgh") || strings.Contains(redacted, "hunter2") || !strings.Contains(redacted, "***") {
			t.Errorf("redactText(%q) = %q", text, redacted)
		}
	}

	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	folder := t.TempDir()
	approved, err := ApproveFolder(folder)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := ApproveFolder(folder); err != nil || again != approved {
		t.Fatalf("second approval = %q, %v", again, err)
	}
	folders, err := load[[]string](foldersKey)
	if err != nil || len(folders) != 1 {
		t.Fatalf("folders = %v, %v", folders, err)
	}
	if _, err := approvedFolder(folder); err != nil {
		t.Fatalf("approved folder was rejected: %v", err)
	}
	if _, err := approvedFolder(t.TempDir()); err == nil {
		t.Fatal("an unapproved folder was accepted")
	}
	if _, err := canonicalFolder(" "); err == nil {
		t.Fatal("an empty folder was accepted")
	}
	if _, err := canonicalFolder(filepath.Join(folder, "missing")); err == nil {
		t.Fatal("a missing folder was accepted")
	}
	file := filepath.Join(folder, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := canonicalFolder(file); err == nil {
		t.Fatal("a file was accepted as a folder")
	}
	if err := storage.Put(bucket, foldersKey, []byte("{")); err != nil {
		t.Fatal(err)
	}
	if _, err := ApproveFolder(folder); err == nil {
		t.Fatal("corrupt folder storage was ignored")
	}
}

func TestCorruptRecordsAndActivityRetention(t *testing.T) {
	t.Run("corrupt project", func(t *testing.T) {
		f := newFixture(t)
		if err := storage.Put(bucket, projectPrefix+"broken", []byte("{")); err != nil {
			t.Fatal(err)
		}
		if _, err := f.manager.Overview(); err == nil {
			t.Fatal("a corrupt project was ignored")
		}
		if err := save("unsupported", make(chan int)); err == nil {
			t.Fatal("an unsupported value was saved")
		}
	})

	t.Run("activity cap and updates", func(t *testing.T) {
		f := newFixture(t)
		session := f.session(writer("A"))
		agentID := session.Agents[0].ID
		must[Running](f)(f.manager.StartAgent(session.ID, agentID, 0, 0, 0))
		for i := 0; i < maxActivities+5; i++ {
			_, err := f.manager.Record(ReportedActivity{
				Agent: session.ID + "." + agentID,
				ID:    fmt.Sprintf("%03d", i),
				Tool:  "kafka_browse",
				Phase: "started",
				Arguments: map[string]any{
					"index": i,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		list := f.manager.Activities(session.ID)
		if len(list) != maxActivities || list[0].ID != "005" || list[len(list)-1].ID != "204" {
			t.Fatalf("activity window = %d entries, first %+v, last %+v", len(list), list[0], list[len(list)-1])
		}
		_, err := f.manager.Record(ReportedActivity{Agent: session.ID + "." + agentID, ID: "204", Phase: "finished"})
		if err != nil {
			t.Fatal(err)
		}
		list = f.manager.Activities(session.ID)
		if len(list) != maxActivities || list[len(list)-1].Phase != "finished" {
			t.Fatalf("update appended instead of replacing: %+v", list[len(list)-1])
		}
		list[0].ID = "changed"
		if fresh := f.manager.Activities(session.ID); fresh[0].ID != "005" {
			t.Fatal("Activities exposed the mutable internal slice")
		}
		if got := redactArguments(map[string]any{"unsupported": make(chan int)}); len(got) != 0 {
			t.Fatalf("unmarshalable arguments = %+v", got)
		}
		if err := storage.Delete(bucket, sessionPrefix+session.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.manager.Record(ReportedActivity{Agent: session.ID + "." + agentID, ID: "missing"}); err == nil {
			t.Fatal("activity for a missing session was accepted")
		}
	})
}
