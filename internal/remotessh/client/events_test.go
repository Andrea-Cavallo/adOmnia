package client

import (
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

func TestServiceEventHasTheLocalType(t *testing.T) {
	event, ok := ServiceEvent(map[string]any{"type": "run.started", "sessionId": "ssh~c~1", "payload": map[string]any{"id": "ssh~c~1~run-1", "kind": "main", "command": "java", "pid": 42.0}})
	execution, typed := event.Payload.(codestudio.Execution)
	if !ok || !typed || string(event.SessionID) != "ssh~c~1" || string(execution.ID) != "ssh~c~1~run-1" || execution.Kind != "main" {
		t.Fatalf("event = %+v", event)
	}
	if execution.PID != 0 {
		t.Fatal("a process of the server passed for one of this computer")
	}
	if _, ok := ServiceEvent(map[string]any{"type": "search.match"}); ok {
		t.Fatal("an event nobody follows was decoded")
	}
}
