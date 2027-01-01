package agentmode

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	bolt "go.etcd.io/bbolt"
)

// corruptThreadJSON builds stored thread bytes whose scope matches
// defaultTestScope, plus optional extra raw JSON fields (each leading with a
// comma). The id is written verbatim so tests can store it under a different
// key to simulate corruption.
func corruptThreadJSON(t *testing.T, id, fields string) []byte {
	t.Helper()
	scope := defaultTestScope()
	return []byte(fmt.Sprintf(`{"id":%q,"workspace":%q,"workspaceId":%q%s}`, id, scope.Workspace, scope.WorkspaceID, fields))
}

func corruptTurnJSON(t *testing.T, id, threadID, fields string) []byte {
	t.Helper()
	return []byte(fmt.Sprintf(`{"id":%q,"chatId":%q%s}`, id, threadID, fields))
}

func putRawThread(t *testing.T, id string, raw []byte) {
	t.Helper()
	if err := storage.Put(agentChatsBucket, string(threadMetaKey(id)), raw); err != nil {
		t.Fatalf("store raw thread: %v", err)
	}
}

func putRawTurn(t *testing.T, threadID, turnID string, raw []byte) {
	t.Helper()
	if err := storage.Put(agentChatsBucket, string(turnKey(threadID, turnID)), raw); err != nil {
		t.Fatalf("store raw turn: %v", err)
	}
}

// Stored thread bytes are hostile input: every record that fails its own
// key, scope or normalization contract must be rejected on load.
func TestHistoryCorruptThreadRecordsAreRejected(t *testing.T) {
	for _, test := range []struct {
		name     string
		keyID    string
		raw      []byte
		wantText string
	}{
		{name: "invalid json", keyID: "thread-c", raw: []byte("{not json"), wantText: "decode thread"},
		{name: "id does not match key", keyID: "thread-c", raw: corruptThreadJSON(t, "other", ""), wantText: "stored thread id does not match its key"},
		// The \n stays a JSON escape in the raw bytes and decodes to a real
		// newline, which the scope validator rejects as a control character.
		{name: "control character in scope", keyID: "thread-c", raw: []byte(fmt.Sprintf(`{"id":"thread-c","workspace":"/bad\nscope","workspaceId":%q}`, defaultTestScope().WorkspaceID)), wantText: "control characters"},
		{name: "negative timestamps", keyID: "thread-c", raw: corruptThreadJSON(t, "thread-c", `,"createdAt":-1`), wantText: "must not be negative"},
		{name: "non-normalized mode", keyID: "thread-c", raw: corruptThreadJSON(t, "thread-c", `,"mode":"AUTO"`), wantText: "stored thread mode is invalid"},
		{name: "non-normalized host allowlist", keyID: "thread-c", raw: corruptThreadJSON(t, "thread-c", `,"allowedHosts":["HTTP://LocalHost:8080/x"]`), wantText: "stored thread host allowlist is invalid"},
		{name: "duplicate host allowlist entries", keyID: "thread-c", raw: corruptThreadJSON(t, "thread-c", `,"allowedHosts":["localhost","localhost"]`), wantText: "stored thread host allowlist is invalid"},
		{name: "non-normalized budget", keyID: "thread-c", raw: corruptThreadJSON(t, "thread-c", `,"budgetTokens":-5`), wantText: "stored thread budget is invalid"},
		{name: "negative usage", keyID: "thread-c", raw: corruptThreadJSON(t, "thread-c", `,"usage":{"input":-1}`), wantText: "must not be negative"},
	} {
		t.Run(test.name, func(t *testing.T) {
			openTestStorage(t)
			history := &History{}
			putRawThread(t, test.keyID, test.raw)
			ref := refForScope(test.keyID, defaultTestScope())
			if _, err := history.Thread(ref); err == nil || !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("load error = %v, want text %q", err, test.wantText)
			}
		})
	}
}

// Stored turn bytes must match their key, their thread and the turn contract.
func TestHistoryCorruptTurnRecordsAreRejected(t *testing.T) {
	for _, test := range []struct {
		name     string
		raw      []byte
		wantText string
	}{
		{name: "invalid json", raw: []byte("{not json"), wantText: "decode turn"},
		{name: "turn id does not match key", raw: corruptTurnJSON(t, "other", "thread-c", ""), wantText: "stored turn id does not match its key"},
		{name: "thread id does not match key", raw: corruptTurnJSON(t, "turn-c", "other-thread", ""), wantText: "stored turn thread id does not match its key"},
		{name: "negative creation time", raw: corruptTurnJSON(t, "turn-c", "thread-c", `,"createdAt":-1`), wantText: "turn creation time must not be negative"},
		{name: "negative request count", raw: corruptTurnJSON(t, "turn-c", "thread-c", `,"requestsSent":-1`), wantText: "turn sent-request count must not be negative"},
		{name: "negative usage", raw: corruptTurnJSON(t, "turn-c", "thread-c", `,"usage":{"output":-1}`), wantText: "usage output must not be negative"},
		{name: "blank message role", raw: corruptTurnJSON(t, "turn-c", "thread-c", `,"messages":[{"role":"  ","blocks":[]}]`), wantText: "turn message role is required"},
		{name: "blank block type", raw: corruptTurnJSON(t, "turn-c", "thread-c", `,"messages":[{"role":"user","blocks":[{"type":""}]}]`), wantText: "turn content block type is required"},
	} {
		t.Run(test.name, func(t *testing.T) {
			openTestStorage(t)
			history := &History{}
			scope := defaultTestScope()
			startTestThread(t, history, scope, "thread-c")
			putRawTurn(t, "thread-c", "turn-c", test.raw)
			ref := refForScope("thread-c", scope)
			if _, err := history.Turns(ref); err == nil || !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("load error = %v, want text %q", err, test.wantText)
			}
		})
	}
}

// Null slices in stored JSON are normalized to empty non-nil slices so wire
// compatibility never depends on how the record was written.
func TestHistoryDecodeTurnNormalizesNullSlices(t *testing.T) {
	openTestStorage(t)
	history := &History{}
	scope := defaultTestScope()
	startTestThread(t, history, scope, "thread-c")
	putRawTurn(t, "thread-c", "turn-nulls", corruptTurnJSON(t, "turn-nulls", "thread-c", `,"createdAt":1,"messages":null,"warnings":null`))
	putRawTurn(t, "thread-c", "turn-blocks", corruptTurnJSON(t, "turn-blocks", "thread-c", `,"createdAt":2,"messages":[{"role":"user","blocks":null}]`))
	ref := refForScope("thread-c", scope)
	turns, err := history.Turns(ref)
	if err != nil {
		t.Fatalf("load turns: %v", err)
	}
	if len(turns) != 2 || turns[0].ID != "turn-nulls" || turns[1].ID != "turn-blocks" {
		t.Fatalf("turns = %+v", turns)
	}
	if turns[0].Messages == nil || len(turns[0].Messages) != 0 || turns[0].Warnings == nil {
		t.Fatalf("null slices were not normalized: %+v", turns[0])
	}
	if turns[1].Messages[0].Blocks == nil || len(turns[1].Messages[0].Blocks) != 0 {
		t.Fatalf("null blocks were not normalized: %+v", turns[1].Messages[0])
	}
}

// One corrupt thread record must fail listing and every write path that reads
// thread metadata, without silently dropping or overwriting history.
func TestHistoryCorruptThreadBreaksListingAndWrites(t *testing.T) {
	openTestStorage(t)
	history := &History{}
	scope := defaultTestScope()
	putRawThread(t, "thread-bad", []byte("{corrupt"))
	ref := refForScope("thread-bad", scope)

	if _, err := history.Threads(scope); err == nil || !strings.Contains(err.Error(), "decode thread") {
		t.Fatalf("list error = %v", err)
	}
	if _, err := history.StartThread(Thread{ID: "thread-new", Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID}); err == nil || !strings.Contains(err.Error(), "decode thread") {
		t.Fatalf("start error = %v", err)
	}
	if _, err := history.RecordTurn(ref, Turn{ID: "turn-1"}); err == nil || !strings.Contains(err.Error(), "decode thread") {
		t.Fatalf("record error = %v", err)
	}
	if _, err := history.RenameThread(ref, "New title"); err == nil || !strings.Contains(err.Error(), "decode thread") {
		t.Fatalf("rename error = %v", err)
	}
	if _, err := history.Turns(ref); err == nil || !strings.Contains(err.Error(), "decode thread") {
		t.Fatalf("turns error = %v", err)
	}
}

// Aggregate usage and request counts are stored values too: overflowing them
// must fail the write instead of wrapping around.
func TestHistoryRecordTurnAggregateOverflow(t *testing.T) {
	t.Run("usage total overflow", func(t *testing.T) {
		openTestStorage(t)
		history := &History{}
		scope := defaultTestScope()
		putRawThread(t, "thread-max", corruptThreadJSON(t, "thread-max", `,"usage":{"input":9223372036854775807}`))
		ref := refForScope("thread-max", scope)
		if _, err := history.RecordTurn(ref, Turn{ID: "turn-1", Usage: TokenUsage{Input: 1}}); err == nil || !strings.Contains(err.Error(), "overflow") {
			t.Fatalf("record error = %v", err)
		}
	})

	t.Run("request count overflow", func(t *testing.T) {
		openTestStorage(t)
		history := &History{}
		scope := defaultTestScope()
		maxInt := int64(^uint(0) >> 1)
		putRawThread(t, "thread-maxreq", corruptThreadJSON(t, "thread-maxreq", fmt.Sprintf(`,"requestsSent":%d`, maxInt)))
		ref := refForScope("thread-maxreq", scope)
		if _, err := history.RecordTurn(ref, Turn{ID: "turn-1", RequestsSent: 1}); err == nil || !strings.Contains(err.Error(), "overflow") {
			t.Fatalf("record error = %v", err)
		}
	})
}

// A database without the agentchats bucket (older or hand-migrated stores)
// must produce a clear error from every history entry point.
func TestHistoryMissingAgentBucketFailsCleanly(t *testing.T) {
	openTestStorage(t)
	database := storage.DB()
	if err := database.Update(func(tx *bolt.Tx) error {
		return tx.DeleteBucket([]byte(agentChatsBucket))
	}); err != nil {
		t.Fatalf("delete bucket: %v", err)
	}
	history := &History{}
	scope := defaultTestScope()
	ref := refForScope("thread-1", scope)
	const wantText = "agentchats bucket not found"

	if _, err := history.StartThread(Thread{ID: "thread-1", Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID}); err == nil || !strings.Contains(err.Error(), wantText) {
		t.Fatalf("start error = %v", err)
	}
	if _, err := history.Thread(ref); err == nil || !strings.Contains(err.Error(), wantText) {
		t.Fatalf("thread error = %v", err)
	}
	if _, err := history.Threads(scope); err == nil || !strings.Contains(err.Error(), wantText) {
		t.Fatalf("threads error = %v", err)
	}
	if _, err := history.RecordTurn(ref, Turn{ID: "turn-1"}); err == nil || !strings.Contains(err.Error(), wantText) {
		t.Fatalf("record error = %v", err)
	}
	if _, err := history.Turns(ref); err == nil || !strings.Contains(err.Error(), wantText) {
		t.Fatalf("turns error = %v", err)
	}
	if _, err := history.RenameThread(ref, "title"); err == nil || !strings.Contains(err.Error(), wantText) {
		t.Fatalf("rename error = %v", err)
	}
	if err := history.RemoveThread(ref); err == nil || !strings.Contains(err.Error(), wantText) {
		t.Fatalf("remove error = %v", err)
	}
}

// Prepare-side validation rejects hostile Go values before anything is
// encoded: encoding/json/v2 already refuses invalid UTF-8 inside JSON strings,
// so these branches are only reachable through the prepare path.
func TestHistoryPrepareRejectsInvalidInput(t *testing.T) {
	openTestStorage(t)
	history := &History{}
	scope := defaultTestScope()

	for _, test := range []struct {
		name     string
		thread   Thread
		wantText string
	}{
		{name: "invalid UTF-8 title", thread: Thread{ID: "thread-utf8-title", Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID, Title: "\xff\xfe"}, wantText: "thread title must be valid UTF-8"},
		{name: "invalid UTF-8 metadata", thread: Thread{ID: "thread-utf8-meta", Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID, Driver: "\xff"}, wantText: "thread metadata must be valid UTF-8"},
		{name: "invalid UTF-8 workspace", thread: Thread{ID: "thread-utf8-ws", Workspace: "/work/\xff", WorkspaceID: scope.WorkspaceID}, wantText: "invalid workspace"},
		{name: "over-long workspace", thread: Thread{ID: "thread-long-ws", Workspace: strings.Repeat("x", maxScopeBytes+1), WorkspaceID: scope.WorkspaceID}, wantText: "is too long"},
		{name: "invalid UTF-8 workspace id", thread: Thread{ID: "thread-utf8-wsid", Workspace: scope.Workspace, WorkspaceID: "\xff"}, wantText: "invalid workspace id"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := history.StartThread(test.thread); err == nil || !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("start error = %v, want text %q", err, test.wantText)
			}
		})
	}

	t.Run("reference with control character in scope", func(t *testing.T) {
		ref := ThreadRef{ThreadID: "thread-1", Workspace: "/bad\nscope", WorkspaceID: scope.WorkspaceID}
		if _, err := history.Thread(ref); err == nil || !strings.Contains(err.Error(), "control characters") {
			t.Fatalf("thread error = %v", err)
		}
	})

	startTestThread(t, history, scope, "thread-valid")
	ref := refForScope("thread-valid", scope)
	for _, test := range []struct {
		name     string
		turn     Turn
		wantText string
	}{
		{name: "invalid UTF-8 text", turn: Turn{ID: "turn-utf8-text", Text: "\xff"}, wantText: "turn content must be valid UTF-8"},
		{name: "invalid UTF-8 warning", turn: Turn{ID: "turn-utf8-warn", Warnings: []string{"\xff"}}, wantText: "turn content must be valid UTF-8"},
		{name: "invalid UTF-8 message role", turn: Turn{ID: "turn-utf8-role", Messages: []Message{{Role: "\xff"}}}, wantText: "turn content must be valid UTF-8"},
		{name: "invalid UTF-8 block field", turn: Turn{ID: "turn-utf8-block", Messages: []Message{{Role: "user", Blocks: []ContentBlock{{Type: "text", Text: "\xff"}}}}}, wantText: "turn content must be valid UTF-8"},
		{name: "negative request count", turn: Turn{ID: "turn-neg-req", RequestsSent: -1}, wantText: "turn sent-request count must not be negative"},
		{name: "negative usage", turn: Turn{ID: "turn-neg-usage", Usage: TokenUsage{Input: -1}}, wantText: "usage input must not be negative"},
		{name: "blank message role", turn: Turn{ID: "turn-blank-role", Messages: []Message{{Role: " "}}}, wantText: "turn message role is required"},
		{name: "blank block type", turn: Turn{ID: "turn-blank-block", Messages: []Message{{Role: "user", Blocks: []ContentBlock{{Type: ""}}}}}, wantText: "turn content block type is required"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := history.RecordTurn(ref, test.turn); err == nil || !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("record error = %v, want text %q", err, test.wantText)
			}
		})
	}
}

// The stored tool-result bound must cut on a rune boundary: a multi-byte
// character straddling the limit exercises the back-tracking cut loop.
func TestHistoryBoundsToolResultAtUTF8Boundary(t *testing.T) {
	openTestStorage(t)
	history := &History{}
	scope := defaultTestScope()
	startTestThread(t, history, scope, "thread-cut")
	ref := refForScope("thread-cut", scope)

	// "€" is three bytes; byte maxStoredToolResultBytes lands mid-character.
	text := strings.Repeat("€", 30000)
	messages := []Message{{Role: "tool", Blocks: []ContentBlock{{Type: toolResultBlock, Text: text}}}}
	if _, err := history.RecordTurn(ref, Turn{ID: "turn-cut", Messages: messages}); err != nil {
		t.Fatal(err)
	}
	if messages[0].Blocks[0].Text != text {
		t.Fatal("RecordTurn mutated its input messages")
	}
	turns, err := history.Turns(ref)
	if err != nil || len(turns) != 1 {
		t.Fatalf("turns = %+v, %v", turns, err)
	}
	stored := turns[0].Messages[0].Blocks[0].Text
	if !utf8.ValidString(stored) {
		t.Fatal("stored tool result splits a UTF-8 rune")
	}
	if len(stored) >= len(text) || !strings.Contains(stored, "not kept") {
		t.Fatalf("stored tool result was not bounded: %d bytes", len(stored))
	}
	if len(stored) > maxStoredToolResultBytes+200 {
		t.Fatalf("stored tool result exceeds the bound: %d bytes", len(stored))
	}
}
