package client

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/tunnel"
)

// Tunnel is a port of the server reachable on the loopback of this computer.
type Tunnel struct {
	SessionID  string `json:"sessionId"`
	RemotePort int    `json:"remotePort"`
	LocalPort  int    `json:"localPort"`
	Error      string `json:"error,omitempty"` // why the last connection failed
}

// TunnelResult carries the tunnel, or a free port to propose when the wanted one is taken here.
type TunnelResult struct {
	Tunnel        *Tunnel `json:"tunnel,omitempty"`
	SuggestedPort int     `json:"suggestedPort,omitempty"`
}

// TunnelsEvent is emitted as "remote-ssh:tunnels" with every tunnel left on the connection.
type TunnelsEvent struct {
	ConnectionID string   `json:"connectionId"`
	Tunnels      []Tunnel `json:"tunnels"`
}

type openTunnel struct {
	Tunnel   // Error is guarded by Manager.mu
	listener net.Listener
	cancel   context.CancelFunc
	workers  sync.WaitGroup
}

const tunnelDialTimeout = 15 * time.Second

// OpenTunnel forwards 127.0.0.1:localPort (0 = same as remotePort) to the loopback of the server.
// A port already forwarded for the session returns its tunnel.
func (m *Manager) OpenTunnel(ctx context.Context, sessionID string, remotePort, localPort int) (TunnelResult, error) {
	if remotePort < 1 || remotePort > 65535 || localPort < 0 || localPort > 65535 {
		return TunnelResult{}, &Error{Code: CodeInvalidPort, Message: "Enter a port between 1 and 65535."}
	}
	id, _ := ConnectionOf(sessionID)
	conn, err := m.ready(id)
	if err != nil {
		return TunnelResult{}, err
	}
	// Checked before listening too: a port this computer refuses must not turn into a suggestion for a closed session.
	if !m.hasSession(id, sessionID) {
		return TunnelResult{}, errSessionClosed
	}
	if existing := m.findTunnel(id, sessionID, remotePort); existing != nil {
		return TunnelResult{Tunnel: existing}, nil
	}
	if localPort == 0 {
		localPort = remotePort
	}
	failure := probe(ctx, conn, remotePort)
	listener, err := listenLoopback(ctx, localPort)
	if err != nil {
		suggested, err := freePort()
		if err != nil {
			return TunnelResult{}, fmt.Errorf("no free port on this computer: %w", err)
		}
		return TunnelResult{SuggestedPort: suggested}, nil
	}
	life, cancel := context.WithCancel(context.Background())
	opened := &openTunnel{SessionID: sessionID, RemotePort: remotePort, LocalPort: localPort, Error: failure, listener: listener, cancel: cancel}
	if err := m.register(id, conn, opened); err != nil {
		cancel()
		_ = listener.Close()
		return TunnelResult{}, err
	}
	view := opened.Tunnel
	opened.workers.Go(func() { m.acceptTunnel(life, id, conn, opened) })
	m.emitTunnels(id)
	return TunnelResult{Tunnel: &view}, nil
}

// register refuses a tunnel whose session or connection ended while it was opening: nothing would close it.
func (m *Manager) register(id string, conn *Conn, opened *openTunnel) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.conns[id]
	if current == nil || current.conn != conn || conn.ended() {
		return errLost
	}
	if current.sessions[opened.SessionID] == nil {
		return errSessionClosed
	}
	current.tunnels = append(current.tunnels, opened)
	return nil
}

var errSessionClosed = &Error{Code: CodeDisconnected, Message: "This remote session is closed. Reopen the folder."}

func (m *Manager) hasSession(id, sessionID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.conns[id]
	return current != nil && current.sessions[sessionID] != nil
}

func (m *Manager) findTunnel(id, sessionID string, remotePort int) *Tunnel {
	for _, item := range m.Tunnels(id) {
		if item.SessionID == sessionID && item.RemotePort == remotePort {
			return &item
		}
	}
	return nil
}

// listenLoopback also refuses a port served on every address: Windows would allow both listeners, and the
// tunnel would silently take the connections meant for that program.
func listenLoopback(ctx context.Context, port int) (net.Listener, error) {
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	dialer := net.Dialer{Timeout: 200 * time.Millisecond}
	if used, err := dialer.DialContext(ctx, "tcp", address); err == nil {
		_ = used.Close()
		return nil, fmt.Errorf("port %d is in use", port)
	}
	return net.Listen("tcp", address)
}

func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = listener.Close() }() // it accepted nothing
	return listener.Addr().(*net.TCPAddr).Port, nil
}

// probe says why the server port does not answer, "" when it does.
func probe(ctx context.Context, conn *Conn, port int) string {
	ctx, cancel := context.WithTimeout(ctx, tunnelDialTimeout)
	defer cancel()
	stream, err := conn.tunnels.Open(ctx, port)
	if err != nil {
		return err.Error()
	}
	_ = stream.Close()
	return ""
}

func (m *Manager) acceptTunnel(ctx context.Context, id string, conn *Conn, opened *openTunnel) {
	for {
		local, err := opened.listener.Accept()
		if ctx.Err() != nil {
			if err == nil {
				_ = local.Close()
			}
			return
		}
		if err != nil { // e.g. out of descriptors for a moment: keep the tunnel
			time.Sleep(50 * time.Millisecond)
			continue
		}
		opened.workers.Go(func() {
			release := context.AfterFunc(ctx, func() { _ = local.Close() })
			defer release()
			dial, cancel := context.WithTimeout(ctx, tunnelDialTimeout)
			defer cancel()
			stream, err := conn.tunnels.Open(dial, opened.RemotePort)
			if ctx.Err() == nil {
				m.noteTunnel(id, opened, err)
			}
			if err != nil {
				_ = local.Close()
				return
			}
			tunnel.Relay(local, stream)
		})
	}
}

// noteTunnel tells the view when the server port stops or starts answering.
func (m *Manager) noteTunnel(id string, opened *openTunnel, err error) {
	text := ""
	if err != nil {
		text = err.Error()
	}
	m.mu.Lock()
	changed := opened.Error != text
	opened.Error = text
	m.mu.Unlock()
	if changed {
		m.emitTunnels(id)
	}
}

// Tunnels lists the open tunnels of a connection.
func (m *Manager) Tunnels(id string) []Tunnel {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Tunnel{}
	if current := m.conns[id]; current != nil {
		for _, item := range current.tunnels {
			out = append(out, item.Tunnel)
		}
	}
	return out
}

func (m *Manager) emitTunnels(id string) {
	m.emit("remote-ssh:tunnels", TunnelsEvent{ConnectionID: id, Tunnels: m.Tunnels(id)})
}

// CloseTunnel stops a listener and its connections; one that is already gone is not an error.
func (m *Manager) CloseTunnel(sessionID string, localPort int) error {
	id, ok := ConnectionOf(sessionID)
	if !ok {
		return &Error{Code: CodeUnsupported, Message: "Not a remote session."}
	}
	m.endTunnels(id, func(item *openTunnel) bool { return item.SessionID == sessionID && item.LocalPort == localPort })
	return nil
}

// closeTunnels ends the tunnels of a session, or of the whole connection when sessionID is "".
func (m *Manager) closeTunnels(id, sessionID string) {
	m.endTunnels(id, func(item *openTunnel) bool { return sessionID == "" || item.SessionID == sessionID })
}

func (m *Manager) endTunnels(id string, match func(*openTunnel) bool) {
	m.mu.Lock()
	var ending, kept []*openTunnel
	if current := m.conns[id]; current != nil {
		for _, item := range current.tunnels {
			if match(item) {
				ending = append(ending, item)
			} else {
				kept = append(kept, item)
			}
		}
		current.tunnels = kept
	}
	m.mu.Unlock()
	if len(ending) == 0 {
		return
	}
	for _, item := range ending {
		item.cancel()
		_ = item.listener.Close() // fails only if already closed
	}
	for _, item := range ending {
		item.workers.Wait() // outside the lock: a worker may be reporting its state
	}
	m.emitTunnels(id)
}
