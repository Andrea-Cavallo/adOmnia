package agentmode

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func TestHistoryRetentionIsGlobalAndDeletesTurns(t *testing.T) {
	openTestStorage(t)
	now := time.Date(2026, time.April, 1, 0, 0, 0, 0, time.UTC)
	history := &History{
		now: func() time.Time { return now }, retention: 90 * 24 * time.Hour, maxActiveThreads: 2,
	}
	scopeA := defaultTestScope()
	scopeB := ThreadScope{Workspace: "/work/other", WorkspaceID: "other"}
	startTestThread(t, history, scopeA, "thread-a")
	refA := refForScope("thread-a", scopeA)
	if _, err := history.RecordTurn(refA, Turn{ID: "turn-a"}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	startTestThread(t, history, scopeB, "thread-b")
	now = now.Add(time.Hour)
	startTestThread(t, history, scopeA, "thread-c")

	if _, err := history.Thread(refA); !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("oldest active thread was retained: %v", err)
	}
	if raw, err := storage.Get(agentChatsBucket, string(turnKey("thread-a", "turn-a"))); err != nil || raw != nil {
		t.Fatalf("pruned thread left its turn behind: %q, %v", raw, err)
	}
	listA, err := history.Threads(scopeA)
	if err != nil || len(listA) != 1 || listA[0].ID != "thread-c" {
		t.Fatalf("scope A threads = %+v, %v", listA, err)
	}
	listB, err := history.Threads(scopeB)
	if err != nil || len(listB) != 1 || listB[0].ID != "thread-b" {
		t.Fatalf("scope B threads = %+v, %v", listB, err)
	}

	now = now.Add(91 * 24 * time.Hour)
	startTestThread(t, history, scopeB, "thread-d")
	listA, err = history.Threads(scopeA)
	if err != nil || len(listA) != 0 || listA == nil {
		t.Fatalf("expired scope A threads = %+v, %v", listA, err)
	}
	listB, err = history.Threads(scopeB)
	if err != nil || len(listB) != 1 || listB[0].ID != "thread-d" {
		t.Fatalf("threads after age pruning = %+v, %v", listB, err)
	}
}

func TestHistoryRetentionPreservesArchivedRecords(t *testing.T) {
	openTestStorage(t)
	now := time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC)
	history := &History{now: func() time.Time { return now }, retention: 24 * time.Hour, maxActiveThreads: 1}
	scope := defaultTestScope()
	old := now.Add(-100 * 24 * time.Hour)
	archived := Thread{
		ID: "archived", Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID, Title: "Archived",
		CreatedAt: old.UnixMilli(), UpdatedAt: old.UnixMilli(), ArchivedAt: old.UnixMilli(),
		AllowedTools: []string{},
	}
	encodedThread, err := jsonutil.Marshal(archived)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Put(agentChatsBucket, string(threadMetaKey(archived.ID)), encodedThread); err != nil {
		t.Fatal(err)
	}
	archivedTurn := Turn{
		ID: "old-turn", ThreadID: archived.ID, CreatedAt: old.UnixMilli(),
		Messages: []Message{}, Warnings: []string{},
	}
	encodedTurn, err := jsonutil.Marshal(archivedTurn)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Put(agentChatsBucket, string(turnKey(archived.ID, archivedTurn.ID)), encodedTurn); err != nil {
		t.Fatal(err)
	}
	startTestThread(t, history, scope, "active")
	now = now.Add(48 * time.Hour)
	summaries, err := history.Threads(scope)
	if err != nil || len(summaries) != 1 || summaries[0].ID != archived.ID {
		t.Fatalf("archived retention = %+v, %v", summaries, err)
	}
	ref := refForScope(archived.ID, scope)
	if turns, err := history.Turns(ref); err != nil || len(turns) != 1 {
		t.Fatalf("archived turns = %+v, %v", turns, err)
	}
	if _, err := history.RecordTurn(ref, Turn{ID: "new-turn"}); !errors.Is(err, ErrThreadArchived) {
		t.Fatalf("archived turn error = %v", err)
	}
	if _, err := history.RenameThread(ref, "Changed"); !errors.Is(err, ErrThreadArchived) {
		t.Fatalf("archived rename error = %v", err)
	}
}

func TestHistoryListsOnlyMatchingScopeInStableOrder(t *testing.T) {
	openTestStorage(t)
	now := time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	history := &History{now: func() time.Time { return now }, maxActiveThreads: 10}
	scope := defaultTestScope()
	other := ThreadScope{Workspace: scope.Workspace, WorkspaceID: "other"}
	startTestThread(t, history, scope, "a-old")
	now = now.Add(time.Hour)
	startTestThread(t, history, other, "other-thread")
	now = now.Add(time.Hour)
	startTestThread(t, history, scope, "a-tie")
	startTestThread(t, history, scope, "a-new")
	summaries, err := history.Threads(scope)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(summaries))
	for index, summary := range summaries {
		ids[index] = summary.ID
	}
	if strings.Join(ids, ",") != "a-new,a-tie,a-old" {
		t.Fatalf("thread order = %v", ids)
	}
}

func TestHistoryBoundsStoredToolResultsWithoutSplittingUTF8(t *testing.T) {
	openTestStorage(t)
	history := &History{}
	scope := defaultTestScope()
	startTestThread(t, history, scope, "bounded")
	ref := refForScope("bounded", scope)
	huge := strings.Repeat("aя", maxStoredToolResultBytes)
	messages := []Message{
		{Role: "tool", Blocks: []ContentBlock{{Type: toolResultBlock, Text: huge}}},
		{Role: "user", Blocks: []ContentBlock{{Type: "text", Text: huge}}},
	}
	if _, err := history.RecordTurn(ref, Turn{ID: "turn-1", Messages: messages}); err != nil {
		t.Fatal(err)
	}
	if messages[0].Blocks[0].Text != huge {
		t.Fatal("RecordTurn mutated its input messages")
	}
	turns, err := history.Turns(ref)
	if err != nil {
		t.Fatal(err)
	}
	stored := turns[0].Messages[0].Blocks[0].Text
	if len(stored) > maxStoredToolResultBytes+200 || !strings.Contains(stored, "not kept") || !utf8.ValidString(stored) {
		t.Fatalf("stored tool result bytes = %d, valid = %v", len(stored), utf8.ValidString(stored))
	}
	if turns[0].Messages[1].Blocks[0].Text != huge {
		t.Fatal("storage bounding changed a non-tool message")
	}
}
