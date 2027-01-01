package devsession

import (
	"errors"
	"testing"
)

func TestCovSessionValidPortBoundaries(t *testing.T) {
	tests := []struct {
		text string
		want int
	}{
		{text: "80", want: 80},
		{text: "79", want: 0},
		{text: "65535", want: 65535},
		{text: "65536", want: 0},
		{text: "not-a-number", want: 0},
		{text: "", want: 0},
		{text: "08080", want: 8080},
	}
	for _, test := range tests {
		if got := validPort(test.text); got != test.want {
			t.Errorf("validPort(%q) = %d, want %d", test.text, got, test.want)
		}
	}
}

func TestCovSessionPortFromOutputRejectsInvalidEndpoints(t *testing.T) {
	tests := []struct {
		line string
		want int
	}{
		{line: "http://localhost:79", want: 0},
		{line: "http://localhost:65536", want: 0},
		{line: "server listening on host:not-a-port", want: 0},
		{line: "port 8080", want: 8080},
		{line: "port=80", want: 80},
		{line: "port=79", want: 0},
		{line: "ready addr=localhost:8080", want: 8080},
		{line: "http://[::1]:8080", want: 8080},
		{line: "listening on :8080 and :9090", want: 8080},
		{line: "a timestamp 11:45:02 is not a port", want: 0},
	}
	for _, test := range tests {
		if got := portFromOutput(test.line); got != test.want {
			t.Errorf("portFromOutput(%q) = %d, want %d", test.line, got, test.want)
		}
	}
}

func TestCovSessionListeningPortSkipsErrorsAndTakenPorts(t *testing.T) {
	unavailable, _ := covSessionManager(Hooks{ListPorts: func() ([]Port, error) {
		return nil, errors.New("port enumeration unavailable")
	}})
	if got := unavailable.newListeningPort(42); got != 0 {
		t.Fatalf("newListeningPort with enumeration error = %d", got)
	}

	manager, _ := covSessionManager(Hooks{ListPorts: func() ([]Port, error) {
		return []Port{
			{Port: 0, PID: 42},
			{Port: 8080, PID: 42},
			{Port: 8081, PID: 42},
			{Port: 8082, PID: 99},
		}, nil
	}})
	covSessionStartRun(t, manager, "taken", 8080)
	if got := manager.newListeningPort(42); got != 8081 {
		t.Fatalf("newListeningPort = %d, want first untaken owned port 8081", got)
	}
	if !manager.portTaken(8080) || manager.portTaken(9999) {
		t.Fatal("portTaken did not distinguish owned and unknown ports")
	}
	manager.RunFinished("taken", "")
	if manager.portTaken(8080) {
		t.Fatal("ended session still owns its port")
	}
}

func TestCovSessionDetectedPortCannotOverwriteManualOrEndedSession(t *testing.T) {
	manager, events := covSessionManager(Hooks{})
	id := covSessionStartRun(t, manager, "r", 8080)
	manager.setDetectedPort(id, 9090, "output")
	if session := manager.Snapshot().Sessions[0]; session.Port != 8080 || session.PortSource != "manual" {
		t.Fatalf("manual port was overwritten: %+v", session)
	}
	manager.setDetectedPort("missing", 9090, "output")
	manager.RunFinished("r", "")
	manager.setDetectedPort(id, 9090, "output")
	if session := manager.Snapshot().Sessions[0]; session.Port != 8080 || session.EndedAt == nil {
		t.Fatalf("ended session was changed: %+v", session)
	}
	if got := covSessionEventCount(events, "service.updated"); got != 1 {
		t.Fatalf("service.updated events = %d, want only the manual SetPort event", got)
	}
}

func TestCovSessionTunnelsChangedSkipsUnchangedAndEndedSessions(t *testing.T) {
	local := 18080
	manager, events := covSessionManager(Hooks{Tunnel: func(goSessionID string, _ int) (int, bool) {
		return local, goSessionID == "ssh"
	}})
	manager.RunStartedIn("ssh", "remote", "run", "go run .", "", 0)
	if err := manager.SetPort("run:remote", 9090); err != nil {
		t.Fatal(err)
	}
	manager.RunStartedIn("local", "local", "run", "go run .", "", 0)
	if err := manager.SetPort("run:local", 8080); err != nil {
		t.Fatal(err)
	}
	before := covSessionEventCount(events, "service.updated")
	manager.TunnelsChanged()
	if after := covSessionEventCount(events, "service.updated"); after != before {
		t.Fatalf("unchanged tunnel emitted an event: before=%d after=%d", before, after)
	}
	manager.RunFinished("remote", "")
	manager.TunnelsChanged()
	if after := covSessionEventCount(events, "service.updated"); after != before {
		t.Fatalf("ended or non-remote session emitted an event: before=%d after=%d", before, after)
	}
}
