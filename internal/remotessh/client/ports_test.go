package client

import (
	"bufio"
	"io"
	"net"
	"os/exec"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/tunnel"
)

const tunnelSession = "ssh~conn~sess"

// localHelper is a manager connected to a real helper loop in this process, instead of through ssh.
func localHelper(t *testing.T) (*Manager, *Conn) {
	t.Helper()
	fromDesktop, stdin := io.Pipe()
	stdout, toDesktop := io.Pipe()
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = remotessh.Serve(fromDesktop, toDesktop, "test", "")
		_ = toDesktop.Close()
	}()
	m := NewManager(nil, Helpers{}, nil)
	c := &Conn{generation: 1, cmd: &exec.Cmd{}, stdin: stdin, stream: &protocol.Stream{Reader: bufio.NewReader(stdout), Writer: stdin},
		logs: &LogRing{}, slots: make(chan struct{}, maxInFlight), pending: map[string]chan protocol.Frame{}, done: make(chan struct{})}
	c.tunnels = tunnel.New(c.sendTunnel, false)
	if _, err := c.handshake(nil); err != nil {
		t.Fatal(err)
	}
	go c.readLoop()
	remote := &remoteSession{remoteID: "r1", docs: map[string]remoteDocument{}, terminals: map[string]remoteTerminal{}, runs: map[string]string{}}
	m.conns["conn"] = &entry{logs: c.logs, conn: c, sessions: map[string]*remoteSession{tunnelSession: remote}}
	go m.watch("conn", c)
	t.Cleanup(func() { c.Close(); <-served })
	return m, c
}

func echoServer(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() { defer conn.Close(); _, _ = io.Copy(conn, conn) }()
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port
}

func mustOpenTunnel(t *testing.T, m *Manager, session string, remotePort int) Tunnel {
	t.Helper()
	result, err := m.OpenTunnel(t.Context(), session, remotePort, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.Tunnel == nil { // the server is this computer here, so the same port is always taken
		if result, err = m.OpenTunnel(t.Context(), session, remotePort, result.SuggestedPort); err != nil || result.Tunnel == nil {
			t.Fatalf("suggested port refused: %+v %v", result, err)
		}
	}
	return *result.Tunnel
}

func checkEcho(t *testing.T, port int) {
	t.Helper()
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	reply := make([]byte, 4)
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, reply); err != nil || string(reply) != "ping" {
		t.Fatalf("reply %q %v", reply, err)
	}
}

func checkFree(t *testing.T, port int) {
	t.Helper()
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("listener left on port %d: %v", port, err)
	}
	_ = listener.Close()
}

func TestTunnelCyclesLeaveNoListenerEND01(t *testing.T) {
	m, _ := localHelper(t)
	server := echoServer(t)
	for range 20 {
		opened := mustOpenTunnel(t, m, tunnelSession, server)
		checkEcho(t, opened.LocalPort)
		if err := m.CloseTunnel(tunnelSession, opened.LocalPort); err != nil {
			t.Fatal(err)
		}
		checkFree(t, opened.LocalPort)
	}
	if left := m.Tunnels("conn"); len(left) != 0 {
		t.Fatalf("tunnels = %v", left)
	}
}

// The connection watcher must not take the tunnels away from Disconnect, which would return with the ports still open.
func TestDisconnectFreesTheTunnelPortsBeforeReturning(t *testing.T) {
	for range 200 {
		m, _ := localHelper(t)
		opened := mustOpenTunnel(t, m, tunnelSession, echoServer(t))
		m.Disconnect("conn")
		checkFree(t, opened.LocalPort)
	}
}

func TestTunnelProposesAFreePortAndIsNotDuplicated(t *testing.T) {
	m, _ := localHelper(t)
	server := echoServer(t)
	result, err := m.OpenTunnel(t.Context(), tunnelSession, server, 0)
	if err != nil || result.Tunnel != nil || result.SuggestedPort == 0 || result.SuggestedPort == server {
		t.Fatalf("collision = %+v %v", result, err)
	}
	first := mustOpenTunnel(t, m, tunnelSession, server)
	again, err := m.OpenTunnel(t.Context(), tunnelSession, server, 0)
	if err != nil || again.Tunnel == nil || again.Tunnel.LocalPort != first.LocalPort {
		t.Fatalf("second open = %+v %v", again, err)
	}
}

func TestTunnelRefusesWrongInput(t *testing.T) {
	m, _ := localHelper(t)
	// A local port that cannot be taken (as port 80 for a non-root Linux user) must not hide a closed session.
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = busy.Close() })
	busyPort := busy.Addr().(*net.TCPAddr).Port
	for _, test := range []struct {
		session       string
		remote, local int
	}{{"local", 80, 0}, {"ssh~conn~other", 80, 0}, {"ssh~conn~other", 80, busyPort}, {tunnelSession, 0, 0}, {tunnelSession, 65536, 0}, {tunnelSession, 80, -1}} {
		if result, err := m.OpenTunnel(t.Context(), test.session, test.remote, test.local); err == nil {
			t.Errorf("%+v accepted: %+v", test, result)
		}
	}
}

func TestTunnelReportsAServerThatIsNotListening(t *testing.T) {
	m, _ := localHelper(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	if opened := mustOpenTunnel(t, m, tunnelSession, port); opened.Error == "" {
		t.Fatalf("tunnel to a closed port looks fine: %+v", opened)
	}
}

func TestTunnelsEndWithTheirSessionAndConnection(t *testing.T) {
	m, conn := localHelper(t)
	const other = "ssh~conn~other"
	m.conns["conn"].sessions[other] = &remoteSession{}
	var mu sync.Mutex
	var last []Tunnel
	m.emit = func(name string, payload any) {
		if name == "remote-ssh:tunnels" {
			mu.Lock()
			last = payload.(TunnelsEvent).Tunnels
			mu.Unlock()
		}
	}
	kept, closed := mustOpenTunnel(t, m, other, echoServer(t)), mustOpenTunnel(t, m, tunnelSession, echoServer(t))
	m.closeTunnels("conn", tunnelSession)
	checkFree(t, closed.LocalPort)
	checkEcho(t, kept.LocalPort)
	mu.Lock()
	if !slices.Equal(last, []Tunnel{kept}) {
		t.Fatalf("event = %v", last)
	}
	mu.Unlock()
	conn.Close()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		// The connection watcher closes it on its own goroutine.
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(kept.LocalPort)))
		if err == nil {
			_ = listener.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the tunnel survived the connection")
		}
	}
	if _, err := m.OpenTunnel(t.Context(), other, 80, 0); err == nil {
		t.Fatal("tunnel opened on a lost connection")
	}
}
