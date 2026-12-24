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
	s.noteWork("debug.state", "debug-1", map[string]any{"id": "debug-1", "state": "stopped"})
	s.noteWork("debug.state", "debug-2", map[string]any{"id": "debug-2", "state": "running"})
	s.noteWork("debug.state", "debug-2", map[string]any{"id": "debug-2", "state": "terminated"})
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
		if event["type"] == "debug.state" && (payload["state"] != "terminated" || payload["id"] != "ssh~c~s~debug-1" || payload["error"] != connectionLost) {
			t.Fatalf("debug = %v", payload)
		}
		got[event["resourceId"].(string)] = event["type"].(string)
	}
	if !maps.Equal(got, map[string]string{"ssh~c~s~run-1": "run.finished", "ssh~c~s~run-3": "tests.updated", "ssh~c~s~debug-1": "debug.state", "i-1": "toolchain.install.progress"}) || len(s.work) != 0 {
		t.Fatalf("ended = %v, left %v", got, s.work)
	}
}

func TestBreakpointsAreSavedPerFolder(t *testing.T) {
	store := NewStore(t.TempDir())
	s := &remoteSession{}
	s.noteBreakpoints("SetBreakpoints", []any{"s", "main.go", []any{map[string]any{"line": 3}}})
	s.noteBreakpoints("SetBreakpoints", []any{"s", "other.go", []any{map[string]any{"line": 4}}})
	s.noteBreakpoints("SetBreakpoints", []any{"s", "other.go", []any{}})
	s.noteBreakpoints("SetFunctionBreakpoints", []any{"s", map[string]any{"stopOnPanic": true}})
	if s.noteBreakpoints("OpenDocument", []any{"s", "main.go"}) {
		t.Fatal("not a breakpoint call")
	}
	if err := store.SetBreakpoints("a", "/p", s.breakpoints); err != nil {
		t.Fatal(err)
	}
	saved, err := NewStore(store.dir).Breakpoints("a", "/p")
	other, _ := store.Breakpoints("b", "/p")
	if err != nil || len(saved.Files) != 1 || saved.Files["main.go"] == nil || saved.Functions == nil || saved.Exceptions != nil || other.Files != nil {
		t.Fatalf("saved = %+v, other = %+v, %v", saved, other, err)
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
