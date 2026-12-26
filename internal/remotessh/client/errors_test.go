package client

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

func helperProcess(t *testing.T, env []string, args ...string) *exec.Cmd {
	t.Helper()
	program := ""
	for _, entry := range env {
		if value, ok := strings.CutPrefix(entry, "SSH_ASKPASS="); ok {
			program = value
		}
	}
	command := procutil.Command(program, args...)
	command.Env = env
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = command.Wait() })
	return command
}

// One case per error class: its code, and a phase and a recovery action in what the frontend gets.
func TestErrorClassesHavePhaseAndAction(t *testing.T) {
	late, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	ssh := func(stderr string) error { return classifySSH([]byte(stderr), "h") }
	cases := []struct {
		class string
		err   error
		code  string
		phase string
	}{
		{"dns", ssh("ssh: Could not resolve hostname h: No such host is known."), CodeDNS, "Network"},
		{"timeout", ssh("ssh: connect to host h port 22: Connection timed out"), CodeTimeout, "Network"},
		{"timeout after the limit", stopped(late, Profile{Host: "h"}), CodeTimeout, "Network"},
		{"no route", ssh("ssh: connect to host h port 22: No route to host"), CodeUnreachable, "Network"},
		{"changed key", ssh("WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!\nHost key for bastion has changed and you have requested strict checking."), CodeHostKeyChanged, "Host verification"},
		{"auth", ssh("dev@h: Permission denied (publickey,password)."), CodeAuth, "Sign-in"},
		{"bootstrap", scriptError(errors.New("exit status 1"), captured{stderr: []byte("This account is not available")}, CodeUnsupportedServer, "No shell."), CodeUnsupportedServer, "Helper setup"},
		{"bootstrap permissions", &Error{Code: CodeNotWritable, Message: "home"}, CodeNotWritable, "Helper setup"},
		{"permissions", remoteFailure(protocol.Failure{Code: protocol.CodePermission, Message: "open x: permission denied"}), CodePermission, "Remote files"},
		{"missing tool", remoteFailure(protocol.Failure{Code: protocol.CodeMissingTool, Message: "gopls"}), CodeMissingTool, "Server tools"},
		{"conflict", remoteFailure(protocol.Failure{Code: protocol.CodeConflict, Message: "changed"}), CodeConflict, "Save"},
		{"disconnect", errLost, CodeDisconnected, "Connection"},
	}
	for _, c := range cases {
		var got Error
		if err := json.Unmarshal(MarshalError(c.err), &got); err != nil {
			t.Fatalf("%s: %v", c.class, err)
		}
		if got.Code != c.code || got.Phase != c.phase || got.Action == "" || got.Message == "" {
			t.Errorf("%s = %+v", c.class, got)
		}
	}
	if !strings.Contains(cases[4].err.Error(), "bastion") {
		t.Errorf("the changed key is not attributed to the bastion: %v", cases[4].err)
	}
	if MarshalError(errors.New("plain")) != nil {
		t.Error("a foreign error was changed")
	}
	if errLost.Phase != "" {
		t.Error("the shared error was modified")
	}
}

func TestLogsAreScrubbed(t *testing.T) {
	m := NewManager(nil, nil, nil)
	logs := &LogRing{}
	m.conns["c"] = &entry{logs: logs, status: Status{Label: "dev@h"}}
	for _, line := range []string{
		"helper: password=hunter2 next", "helper: Authorization: Bearer hunter2", "helper: clone https://me:hunter2@git.test/x",
		`helper: {"api_key": "hunter2"}`, "helper: passphrase: hunter2", "helper: postgres://u:hunter2@db/x",
	} {
		logs.Add(line)
	}
	logs.Add("dev@h: Permission denied (publickey,password).")
	m.setState("c", StateFailed, classifySSH([]byte("token=hunter2\nPermission denied"), "h"))
	report := m.LogReport("c")
	if strings.Contains(report, "hunter2") {
		t.Fatalf("secret in the report:\n%s", report)
	}
	for _, want := range []string{"next", "git.test/x", "(publickey,password)", "authentication (Sign-in)", "dev@h"} {
		if !strings.Contains(report, want) {
			t.Errorf("%q missing in:\n%s", want, report)
		}
	}
}
