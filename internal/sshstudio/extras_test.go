package sshstudio

import (
	"io"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/terminal"
)

func TestTerminalOnlyHostIsAskedForNothingElse(t *testing.T) {
	m, server := connected(t)
	m.Disconnect(profile)
	if err := m.Connect(profile, "test", target(server), true); err != nil {
		t.Fatal(err)
	}
	m.Attach = func(_, _ string, remote terminal.Remote) (terminal.TerminalSession, error) {
		return terminal.TerminalSession{ID: "t1"}, remote.Close()
	}
	if _, err := m.OpenTerminal(profile, "one"); err != nil {
		t.Fatal(err)
	}
	_, listErr := m.List(profile, "")
	_, statsErr := m.Stats(profile)
	_, routeErr := m.RouteRequests(profile)
	for what, err := range map[string]error{"files": listErr, "monitor": statsErr, "requests": routeErr} {
		if err == nil || !strings.Contains(err.Error(), "terminal only") {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// The folders come in the order in which the shells started, not in the one of the process numbers.
func TestTerminalFolderFollowsTheRightShell(t *testing.T) {
	m, server := connected(t)
	server.Exec = func(string) string { return "900 12 /srv/second one\n100 77 /home/dev\n@@\n" }
	ids := []terminal.TerminalID{"a", "b"}
	var shells []terminal.Remote
	m.Attach = func(_, _ string, remote terminal.Remote) (terminal.TerminalSession, error) {
		shells = append(shells, remote)
		return terminal.TerminalSession{ID: ids[len(shells)-1]}, nil
	}
	for range ids {
		if _, err := m.OpenTerminal(profile, "x"); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]string{"a": "/home/dev", "b": "/srv/second one"} {
		if got, err := m.TerminalFolder(profile, id); err != nil || got != want {
			t.Errorf("%s: %q, %v", id, got, err)
		}
	}
	_ = shells[0].Close()
	_, _ = shells[0].Wait()
	if got, err := m.TerminalFolder(profile, "b"); err == nil {
		t.Errorf("two shells on the server and one here: %q", got)
	}
}

func TestTunnelCountsTrafficAndKeepsTheLastError(t *testing.T) {
	m, _ := connected(t)
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		conn, err := echo.Accept()
		if err != nil {
			return
		}
		_, _ = io.ReadFull(conn, make([]byte, 5))
		_, _ = conn.Write([]byte("hi"))
		_ = conn.Close()
	}()
	if err := m.SaveTunnel(Tunnel{ProfileID: profile, Kind: KindLocal, Listen: "127.0.0.1:0", Target: echo.Addr().String()}); err != nil {
		t.Fatal(err)
	}
	id := m.State().Tunnels[0].ID
	if err := m.StartTunnel(id); err != nil {
		t.Fatal(err)
	}
	use := func() {
		m.mu.Lock()
		address := m.tunnels[0].listener.Addr().String()
		m.mu.Unlock()
		conn, err := net.Dial("tcp", address)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = conn.Write([]byte("hello"))
		_, _ = io.ReadAll(conn) // a refused connection ends here
		_ = conn.Close()
	}
	use()
	eventually(t, "traffic", func() bool { s := m.State().Tunnels[0]; return s.Sent == 5 && s.Received == 2 && s.Connections == 0 })
	_ = echo.Close()
	use()
	eventually(t, "error", func() bool { return strings.Contains(m.State().Tunnels[0].Error, "last connection failed") })
}

func TestCommandsAreKept(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SaveCommand(Command{Name: "x", Text: "ls\x1b[A"}); err == nil {
		t.Error("escape sequences accepted")
	}
	if _, err := m.SaveCommand(Command{Name: "logs", Text: "cd /srv\r\ntail -f log\r\n"}); err != nil {
		t.Fatal(err)
	}
	all, err := m.SaveCommand(Command{Name: "Disk", Text: "df -h"})
	if err != nil || len(all) != 2 || all[0].Name != "Disk" || all[1].Text != "cd /srv\ntail -f log" {
		t.Fatalf("%+v, %v", all, err)
	}
	all[0].Text = "df -h /"
	if _, err := m.SaveCommand(all[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := m.DeleteCommand(all[1].ID); err != nil {
		t.Fatal(err)
	}
	again, _ := NewManager(dir)
	if kept, err := again.Commands(); err != nil || !slices.Equal(kept, all[:1]) {
		t.Fatalf("%+v, %v", kept, err)
	}
}
