package client

import (
	"maps"
	"testing"
	"time"
)

func TestLostConnectionEndsRunsAndDownloads(t *testing.T) {
	s := &remoteSession{work: map[string]remoteWork{}}
	s.noteWork("run.started", "run-1", map[string]any{"id": "run-1", "sessionId": "r1", "status": "running"})
	s.noteWork("run.started", "run-2", map[string]any{"id": "run-2", "status": "running"})
	s.noteWork("run.finished", "run-2", map[string]any{"id": "run-2", "status": "exited"})
	s.noteWork("toolchain.install.progress", "i-1", map[string]any{"id": "i-1", "status": "downloading"})
	s.noteWork("toolchain.install.progress", "i-2", map[string]any{"id": "i-2", "status": "extracting"})
	s.noteWork("toolchain.install.progress", "i-2", map[string]any{"id": "i-2", "status": "installed"})
	s.noteWork("tests.updated", "run-3", map[string]any{"runId": "run-3", "status": "running", "results": []any{1}})
	started := s.work["run-1"]
	started.since = time.Now().Add(-3 * time.Second)
	s.work["run-1"] = started
	got := map[string]string{}
	for _, event := range s.endWork("ssh~c~s") {
		payload := event["payload"].(map[string]any)
		if payload["status"] != "failed" || payload["sessionId"] != "ssh~c~s" {
			t.Fatalf("event = %v", event)
		}
		if ms, _ := payload["durationMillis"].(int64); event["type"] == "run.finished" && ms < 3000 {
			t.Fatalf("duration = %d ms", ms)
		}
		got[event["resourceId"].(string)] = event["type"].(string)
	}
	if !maps.Equal(got, map[string]string{"ssh~c~s~run-1": "run.finished", "ssh~c~s~run-3": "tests.updated", "i-1": "toolchain.install.progress"}) || len(s.work) != 0 {
		t.Fatalf("ended = %v, left %v", got, s.work)
	}
}

func TestToolOverridesArePerConnection(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.SetToolOverrides("a", map[string]string{"go": "/opt/go/bin/go"}); err != nil {
		t.Fatal(err)
	}
	a, err := NewStore(store.dir).ToolOverrides("a")
	b, _ := store.ToolOverrides("b")
	if err != nil || a["go"] != "/opt/go/bin/go" || len(b) != 0 {
		t.Fatalf("a = %v, b = %v, %v", a, b, err)
	}
	if err := store.SetToolOverrides("a", nil); err != nil {
		t.Fatal(err)
	}
	if a, _ = store.ToolOverrides("a"); len(a) != 0 {
		t.Fatalf("not cleared: %v", a)
	}
}
