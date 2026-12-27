package agentmode

import (
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func openTestStorage(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	storage.Close()
	if err := storage.Open(directory); err != nil {
		t.Fatalf("open storage: %v", err)
	}
	t.Cleanup(storage.Close)
	return directory
}

func reopenTestStorage(t *testing.T, directory string) {
	t.Helper()
	storage.Close()
	if err := storage.Open(directory); err != nil {
		t.Fatalf("reopen storage: %v", err)
	}
}

func defaultTestScope() ThreadScope {
	return ThreadScope{Workspace: "/work/orders", WorkspaceID: "orders"}
}

func refForScope(id string, scope ThreadScope) ThreadRef {
	return ThreadRef{ThreadID: id, Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID}
}

func startTestThread(t *testing.T, history *History, scope ThreadScope, id string) Thread {
	t.Helper()
	thread, err := history.StartThread(Thread{
		ID: id, Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID, Title: id,
	})
	if err != nil {
		t.Fatalf("start thread %q: %v", id, err)
	}
	return thread
}

func TestHistoryPersistsScopedThreadsAndTurnsAcrossReopen(t *testing.T) {
	directory := openTestStorage(t)
	now := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	history := &History{now: func() time.Time { return now }}
	scope := defaultTestScope()
	created, err := history.StartThread(Thread{
		ID: " thread-1 ", Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID,
		Title: "  Orders   checks  ", Mode: "AUTO",
		AllowedHosts: []string{"http://LocalHost:8080/x", "localhost"},
		BudgetTokens: maxBudgetTokens + 1, BudgetRequests: maxBudgetRequests + 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "thread-1" || created.Title != "Orders checks" || created.Mode != modeAuto {
		t.Fatalf("normalized thread = %+v", created)
	}
	if strings.Join(created.AllowedHosts, ",") != "localhost" {
		t.Fatalf("allowed hosts = %v", created.AllowedHosts)
	}
	if created.BudgetTokens != maxBudgetTokens || created.BudgetRequests != maxBudgetRequests {
		t.Fatalf("budget caps = %d, %d", created.BudgetTokens, created.BudgetRequests)
	}
	if created.AllowedTools == nil || created.CreatedAt != now.UnixMilli() || created.UpdatedAt != created.CreatedAt {
		t.Fatalf("thread defaults = %+v", created)
	}
	if _, err := history.StartThread(created); err == nil || !errors.Is(err, ErrThreadExists) {
		t.Fatalf("duplicate thread error = %v", err)
	}

	ref := refForScope(created.ID, scope)
	if _, err := history.RecordTurn(ref, Turn{
		ID: "turn-b", Messages: []Message{{Role: "user"}},
		Usage: TokenUsage{Input: 10, Output: 5}, RequestsSent: 1,
	}); err != nil {
		t.Fatal(err)
	}
	updated, err := history.RecordTurn(ref, Turn{
		ID: "turn-a", Text: "done", HasUsage: true,
		Messages: []Message{{Role: "assistant", Blocks: []ContentBlock{{Type: "text", Text: "done"}}}},
		Usage:    TokenUsage{CacheRead: 2}, RequestsSent: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Usage.Input != 10 || updated.Usage.Output != 5 || updated.Usage.CacheRead != 2 || updated.RequestsSent != 3 {
		t.Fatalf("aggregate usage = %+v, requests = %d", updated.Usage, updated.RequestsSent)
	}
	if _, err := history.RecordTurn(ref, Turn{ID: "turn-a"}); !errors.Is(err, ErrTurnExists) {
		t.Fatalf("duplicate turn error = %v", err)
	}
	foreign := ref
	foreign.WorkspaceID = "other"
	if _, err := history.RecordTurn(foreign, Turn{ID: "turn-c"}); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("foreign turn error = %v", err)
	}

	turns, err := history.Turns(ref)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 || turns[0].ID != "turn-a" || turns[1].ID != "turn-b" {
		t.Fatalf("turn order = %+v", turns)
	}
	if turns[0].ThreadID != created.ID || turns[0].Warnings == nil || turns[1].Messages[0].Blocks == nil {
		t.Fatalf("turn JSON defaults = %+v", turns)
	}

	reopenTestStorage(t, directory)
	loaded, err := history.Thread(ref)
	if err != nil || loaded.Title != "Orders checks" || loaded.RequestsSent != 3 {
		t.Fatalf("loaded thread = %+v, %v", loaded, err)
	}
	if turns, err = history.Turns(ref); err != nil || len(turns) != 2 {
		t.Fatalf("loaded turns = %+v, %v", turns, err)
	}
}

func TestHistoryRejectsInvalidIDsAndForeignScope(t *testing.T) {
	openTestStorage(t)
	history := &History{}
	scope := defaultTestScope()
	invalidIDs := []string{"", "../x", "a/b", "a:b", "index", "two words", strings.Repeat("x", maxIdentifierBytes+1)}
	for _, id := range invalidIDs {
		if _, err := history.StartThread(Thread{ID: id, Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID}); err == nil {
			t.Errorf("thread id %q was accepted", id)
		}
	}
	if _, err := history.StartThread(Thread{ID: "../secret", Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID}); err == nil || strings.Contains(err.Error(), "../secret") {
		t.Fatalf("invalid id error leaks its input: %v", err)
	}
	startTestThread(t, history, scope, "valid_ID-123")
	ref := refForScope("valid_ID-123", scope)
	for _, id := range []string{"", "bad/turn", "bad:turn", "two words", strings.Repeat("t", maxIdentifierBytes+1)} {
		if _, err := history.RecordTurn(ref, Turn{ID: id}); err == nil {
			t.Errorf("turn id %q was accepted", id)
		}
	}
	foreign := ref
	foreign.Workspace = "/work/other"
	if _, err := history.Thread(foreign); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("foreign load error = %v", err)
	}
	if err := history.RemoveThread(foreign); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("foreign remove error = %v", err)
	}
	if _, err := history.Thread(ref); err != nil {
		t.Fatalf("foreign remove changed the thread: %v", err)
	}
	if _, err := history.StartThread(Thread{ID: "no-scope"}); err == nil {
		t.Fatal("empty scope was accepted")
	}
	if _, err := history.StartThread(Thread{ID: "bad-scope", Workspace: "/bad\nscope"}); err == nil {
		t.Fatal("control character in scope was accepted")
	}
}

func TestHistoryRenameAndRemoveThread(t *testing.T) {
	openTestStorage(t)
	now := time.Date(2026, time.February, 3, 4, 5, 6, 0, time.UTC)
	history := &History{now: func() time.Time { return now }}
	scope := defaultTestScope()
	startTestThread(t, history, scope, "thread-1")
	ref := refForScope("thread-1", scope)
	if _, err := history.RecordTurn(ref, Turn{ID: "turn-1"}); err != nil {
		t.Fatal(err)
	}
	beforeRename, err := history.Thread(ref)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	renamed, err := history.RenameThread(ref, "  Orders   checks  ")
	if err != nil || renamed.Title != "Orders checks" {
		t.Fatalf("rename = %+v, %v", renamed, err)
	}
	if renamed.UpdatedAt != beforeRename.UpdatedAt {
		t.Fatalf("rename changed activity time from %d to %d", beforeRename.UpdatedAt, renamed.UpdatedAt)
	}
	if _, err := history.RenameThread(ref, "  "); err == nil {
		t.Fatal("empty title was accepted")
	}
	renamed, err = history.RenameThread(ref, strings.Repeat("ä", maxThreadTitleRunes+1))
	if err != nil || len([]rune(renamed.Title)) != maxThreadTitleRunes {
		t.Fatalf("long title was not rune-bounded: %q, %v", renamed.Title, err)
	}
	if err := history.RemoveThread(ref); err != nil {
		t.Fatal(err)
	}
	if _, err := history.Thread(ref); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("removed thread load error = %v", err)
	}
	if raw, err := storage.Get(agentChatsBucket, string(turnKey(ref.ThreadID, "turn-1"))); err != nil || raw != nil {
		t.Fatalf("removed turn remains: %q, %v", raw, err)
	}
	if err := history.RemoveThread(ref); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("second remove error = %v", err)
	}
}

func TestHistoryWireJSONAndUnknownFields(t *testing.T) {
	openTestStorage(t)
	history := &History{}
	scope := defaultTestScope()
	startTestThread(t, history, scope, "wire-1")
	ref := refForScope("wire-1", scope)
	if _, err := history.RecordTurn(ref, Turn{ID: "turn-1", Messages: []Message{{Role: "user"}}}); err != nil {
		t.Fatal(err)
	}
	rawThread, err := storage.Get(agentChatsBucket, string(threadMetaKey(ref.ThreadID)))
	if err != nil {
		t.Fatal(err)
	}
	rawTurn, err := storage.Get(agentChatsBucket, string(turnKey(ref.ThreadID, "turn-1")))
	if err != nil {
		t.Fatal(err)
	}
	var threadWire map[string]any
	if err := jsonv1.Unmarshal(rawThread, &threadWire); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"id", "workspaceId", "workspace", "allowedTools", "usage"} {
		if _, ok := threadWire[key]; !ok {
			t.Errorf("thread wire key %q is missing: %s", key, rawThread)
		}
	}
	if _, ok := threadWire["threadId"]; ok {
		t.Fatalf("Go domain name leaked into wire JSON: %s", rawThread)
	}
	if tools, ok := threadWire["allowedTools"].([]any); !ok || tools == nil {
		t.Fatalf("allowedTools is not an empty array: %s", rawThread)
	}
	var turnWire map[string]any
	if err := jsonv1.Unmarshal(rawTurn, &turnWire); err != nil {
		t.Fatal(err)
	}
	if turnWire["chatId"] != "wire-1" {
		t.Fatalf("chatId wire value = %v", turnWire["chatId"])
	}
	if _, ok := turnWire["threadId"]; ok {
		t.Fatalf("threadId leaked into turn JSON: %s", rawTurn)
	}
	if warnings, ok := turnWire["warnings"].([]any); !ok || warnings == nil {
		t.Fatalf("warnings is not an empty array: %s", rawTurn)
	}
	messages := turnWire["messages"].([]any)
	blocks := messages[0].(map[string]any)["blocks"].([]any)
	if blocks == nil {
		t.Fatalf("blocks is null: %s", rawTurn)
	}
	refJSON, err := jsonv1.Marshal(ref)
	if err != nil || !strings.Contains(string(refJSON), `"chatId":"wire-1"`) || strings.Contains(string(refJSON), "threadId") {
		t.Fatalf("thread ref wire JSON = %s, %v", refJSON, err)
	}

	threadWire["ownBranch"] = true
	threadWire["summary"] = "legacy field"
	threadWire["futureObject"] = map[string]any{"enabled": true}
	rawThread, err = jsonv1.Marshal(threadWire)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Put(agentChatsBucket, string(threadMetaKey(ref.ThreadID)), rawThread); err != nil {
		t.Fatal(err)
	}
	turnWire["attachments"] = []any{}
	turnWire["steps"] = []any{}
	rawTurn, err = jsonv1.Marshal(turnWire)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Put(agentChatsBucket, string(turnKey(ref.ThreadID, "turn-1")), rawTurn); err != nil {
		t.Fatal(err)
	}
	if _, err := history.Thread(ref); err != nil {
		t.Fatalf("unknown thread fields broke compatibility: %v", err)
	}
	if _, err := history.Turns(ref); err != nil {
		t.Fatalf("unknown turn fields broke compatibility: %v", err)
	}
}

func TestHistoryConcurrentRecordTurn(t *testing.T) {
	openTestStorage(t)
	now := time.Date(2026, time.March, 4, 5, 6, 7, 0, time.UTC)
	history := &History{now: func() time.Time { return now }}
	scope := defaultTestScope()
	startTestThread(t, history, scope, "concurrent")
	ref := refForScope("concurrent", scope)
	const writers = 8
	const readers = 4
	start := make(chan struct{})
	errorsFound := make(chan error, writers+readers)
	var wait sync.WaitGroup
	for index := range writers {
		wait.Go(func() {
			<-start
			_, err := history.RecordTurn(ref, Turn{ID: fmt.Sprintf("turn-%d", index), Usage: TokenUsage{Input: 1}, RequestsSent: 1})
			if err != nil {
				errorsFound <- fmt.Errorf("writer %d: %w", index, err)
			}
		})
	}
	for index := range readers {
		wait.Go(func() {
			<-start
			for range 20 {
				if _, err := history.Thread(ref); err != nil {
					errorsFound <- fmt.Errorf("reader %d thread: %w", index, err)
					return
				}
				if _, err := history.Turns(ref); err != nil {
					errorsFound <- fmt.Errorf("reader %d turns: %w", index, err)
					return
				}
			}
		})
	}
	close(start)
	wait.Wait()
	close(errorsFound)
	for err := range errorsFound {
		t.Error(err)
	}
	turns, err := history.Turns(ref)
	if err != nil || len(turns) != writers {
		t.Fatalf("concurrent turns = %d, %v", len(turns), err)
	}
	thread, err := history.Thread(ref)
	if err != nil || thread.Usage.Input != writers || thread.RequestsSent != writers {
		t.Fatalf("concurrent aggregate = %+v, requests %d, %v", thread.Usage, thread.RequestsSent, err)
	}
}

func TestHistoryReturnsErrorWhenStorageIsClosed(t *testing.T) {
	storage.Close()
	history := &History{}
	scope := defaultTestScope()
	if _, err := history.StartThread(Thread{ID: "closed", Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID}); err == nil {
		t.Fatal("write succeeded without open storage")
	}
}
