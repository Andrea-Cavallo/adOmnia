package devsession

import (
	"strings"
	"testing"
	"time"
)

// covSessionManager disables the background port probe. These tests exercise
// state and parsing directly and never need a listener or an external process.
func covSessionManager(hooks Hooks) (*Manager, *recorder) {
	events := &recorder{}
	manager := NewManager(hooks, events.emit)
	manager.detect = detectConfig{interval: time.Millisecond, timeout: -time.Second}
	return manager, events
}

func covSessionStartRun(t *testing.T, manager *Manager, id string, port int) string {
	t.Helper()
	manager.RunStarted("go-"+id, id, "run", "go run .", 0)
	sessionID := sessionKey("run", id)
	if port != 0 {
		if err := manager.SetPort(sessionID, port); err != nil {
			t.Fatalf("SetPort(%s): %v", sessionID, err)
		}
	}
	return sessionID
}

func covSessionEventCount(events *recorder, eventType string) int {
	events.mu.Lock()
	defer events.mu.Unlock()
	count := 0
	for _, event := range events.events {
		if event.Type == eventType {
			count++
		}
	}
	return count
}

func TestCovSessionLocalPortAcceptsOnlyLoopbackURLs(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want int
	}{
		{name: "explicit HTTP port", raw: "http://localhost:8080/users", want: 8080},
		{name: "HTTPS default port", raw: " https://127.0.0.1/users ", want: 443},
		{name: "WebSocket IPv6 loopback", raw: "ws://[::1]:8081/socket", want: 8081},
		{name: "secure WebSocket default port", raw: "wss://localhost/socket", want: 443},
		{name: "unspecified IPv4 host", raw: "http://0.0.0.0", want: 80},
		{name: "IPv6 loopback default port", raw: "http://[::1]", want: 80},
		{name: "remote DNS host", raw: "http://example.com:8080", want: 0},
		{name: "remote IPv4 host", raw: "http://192.168.1.10:8080", want: 0},
		{name: "remote IPv6 host", raw: "http://[::2]:8080", want: 0},
		{name: "unsupported scheme", raw: "ftp://localhost:8080", want: 0},
		{name: "malformed URL", raw: "://bad", want: 0},
		{name: "malformed port", raw: "http://localhost:not-a-port", want: 0},
		{name: "zero port", raw: "http://localhost:0", want: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := localPort(test.raw); got != test.want {
				t.Fatalf("localPort(%q) = %d, want %d", test.raw, got, test.want)
			}
		})
	}
}

func TestCovSessionBeginValidatesSessionAndProtocol(t *testing.T) {
	manager, _ := covSessionManager(Hooks{})
	id := covSessionStartRun(t, manager, "r", 8080)

	if _, err := manager.Begin(BeginRequest{SessionID: id, URL: "http://localhost:8080/", Protocol: "soap"}); err == nil {
		t.Fatal("unsupported protocol accepted")
	}
	manager.RunFinished("r", "")
	if run, err := manager.Begin(BeginRequest{SessionID: id, URL: "http://localhost:8080/"}); err != nil || run.ID != "" {
		t.Fatalf("ended session produced a run: %+v, %v", run, err)
	}
	if run, err := manager.Begin(BeginRequest{SessionID: "missing", URL: "http://localhost:8080/"}); err != nil || run.ID != "" {
		t.Fatalf("unknown session produced a run: %+v, %v", run, err)
	}
	if run, err := manager.Begin(BeginRequest{URL: "http://localhost:9999/"}); err != nil || run.ID != "" {
		t.Fatalf("unmatched URL produced a run: %+v, %v", run, err)
	}
	if _, err := manager.Run("missing"); err == nil {
		t.Fatal("missing run lookup succeeded")
	}
	if _, err := manager.End("missing", 200, 0, ""); err == nil {
		t.Fatal("missing run completion succeeded")
	}
}

func TestCovSessionDistributedRequestRejectsNonDebugMember(t *testing.T) {
	manager, _ := covSessionManager(Hooks{})
	manager.DebugState("go-debug", "d", "running", "api", "", 0, "")
	covSessionStartRun(t, manager, "worker", 8081)

	_, err := manager.Begin(BeginRequest{
		SessionID:  "debug:d",
		SessionIDs: []string{"run:worker"},
		Method:     "GET",
		URL:        "http://localhost:8080/",
	})
	if err == nil || !strings.Contains(err.Error(), "no longer available") {
		t.Fatalf("non-debug distributed member error = %v", err)
	}
}

func TestCovSessionAttributionIncludesOnlyTheAfterResponseGrace(t *testing.T) {
	current := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	manager, _ := covSessionManager(Hooks{})
	manager.now = func() time.Time { return current }
	id := covSessionStartRun(t, manager, "r", 8080)
	run, err := manager.Begin(BeginRequest{SessionID: id, Method: "GET", URL: "http://localhost:8080/"})
	if err != nil {
		t.Fatal(err)
	}
	current = current.Add(time.Second)
	completed, err := manager.End(run.ID, 200, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	completedAt := *completed.CompletedAt

	current = completedAt.Add(afterResponseGrace / 2)
	manager.Output("run", "r", "stdout", "within grace\n")
	current = completedAt.Add(afterResponseGrace + time.Nanosecond)
	manager.Output("run", "r", "stdout", "outside grace\n")

	logs := manager.Logs(id, "", 0)
	if len(logs) != 2 {
		t.Fatalf("logs = %+v", logs)
	}
	if logs[0].RequestRunID != run.ID || logs[0].Match != MatchTime {
		t.Fatalf("line inside grace was not attributed: %+v", logs[0])
	}
	if logs[1].RequestRunID != "" || logs[1].Match != "" {
		t.Fatalf("line outside grace was attributed: %+v", logs[1])
	}
}

func TestCovSessionTraceIDForFiltersAndTruncates(t *testing.T) {
	tests := []struct {
		name          string
		correlationID string
		want          string
	}{
		{name: "empty", correlationID: "", want: "a" + strings.Repeat("0", 31)},
		{name: "case and punctuation", correlationID: "ADM-BD07DDBFCE35", want: "a00000000000000000adbd07ddbfce35"},
		{name: "non hex characters", correlationID: "not-hex", want: "a" + strings.Repeat("0", 30) + "e"},
		{name: "keep newest 31 hex digits", correlationID: "adm-0123456789abcdef0123456789abcdef", want: "a123456789abcdef0123456789abcdef"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := TraceIDFor(test.correlationID); got != test.want {
				t.Fatalf("TraceIDFor(%q) = %q, want %q", test.correlationID, got, test.want)
			}
		})
	}
}

func TestCovSessionEndRPCKeepsExplicitError(t *testing.T) {
	manager, _ := covSessionManager(Hooks{})
	id := covSessionStartRun(t, manager, "r", 8080)
	run, err := manager.Begin(BeginRequest{SessionID: id, URL: "http://localhost:8080/", Protocol: "grpc"})
	if err != nil {
		t.Fatal(err)
	}
	done, err := manager.EndRPC(run.ID, "OK", 4, "client canceled")
	if err != nil {
		t.Fatal(err)
	}
	if done.State != RunError || done.Error != "client canceled" || done.ProtocolStatus != "OK" {
		t.Fatalf("EndRPC result = %+v", done)
	}
}
