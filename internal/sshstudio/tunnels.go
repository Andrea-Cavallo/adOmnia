package sshstudio

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/sshcore"
)

// Kinds of Tunnel.
const (
	KindLocal  = "local"  // a port here reaches a service of the server
	KindRemote = "remote" // a port of the server reaches a service here
	KindSocks  = "socks"  // a SOCKS5 proxy here leaves from the server
)

// Tunnel is a saved rule. None starts by itself.
type Tunnel struct {
	ID        string `json:"id"`
	ProfileID string `json:"profileId"`
	Kind      string `json:"kind"`
	Listen    string `json:"listen"`           // host:port
	Target    string `json:"target,omitempty"` // host:port, not for SOCKS5
	// Public allows a listening address other than loopback: everyone who reaches it can use the tunnel.
	Public bool `json:"public,omitempty"`

	Active      bool   `json:"active"`
	Connections int64  `json:"connections"`
	Sent        int64  `json:"sent"` // bytes to the server since the start
	Received    int64  `json:"received"`
	Error       string `json:"error,omitempty"` // why it did not start, or why the last connection failed
}

type tunnel struct {
	Tunnel
	listener net.Listener
	traffic  *sshcore.Traffic
}

func (t *tunnel) view() Tunnel {
	view := t.Tunnel
	view.Active = t.listener != nil
	if t.traffic != nil {
		view.Connections, view.Sent, view.Received = t.traffic.Active.Load(), t.traffic.In.Load(), t.traffic.Out.Load()
		if t.Kind == KindRemote { // accepted by the server
			view.Sent, view.Received = view.Received, view.Sent
		}
	}
	return view
}

func (t Tunnel) validate() error {
	host, err := splitAddress(t.Listen, 0)
	if err != nil {
		return fmt.Errorf("listening address: %w", err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) && !t.Public {
		return errors.New("this address is reachable from other computers: allow it explicitly or use 127.0.0.1")
	}
	switch t.Kind {
	case KindSocks:
		return nil
	case KindLocal, KindRemote:
		if host, err = splitAddress(t.Target, 1); err != nil || host == "" {
			return errors.New("enter the destination as host:port")
		}
		return nil
	}
	return errors.New("unknown tunnel kind")
}

func splitAddress(address string, lowest int) (string, error) {
	host, service, err := net.SplitHostPort(address)
	if err != nil {
		return "", errors.New("enter it as host:port")
	}
	if port, err := strconv.Atoi(service); err != nil || port < lowest || port > 65535 {
		return "", errors.New("the port must be between 1 and 65535")
	}
	return host, nil
}

// SaveTunnel adds a rule.
func (m *Manager) SaveTunnel(t Tunnel) error {
	if err := t.validate(); err != nil {
		return err
	}
	t.ID = rand.Text()
	m.mu.Lock()
	m.tunnels = append(m.tunnels, &tunnel{Tunnel: t})
	err := m.saveTunnelsLocked()
	m.mu.Unlock()
	m.changed()
	return err
}

// DeleteTunnel stops and forgets a rule.
func (m *Manager) DeleteTunnel(id string) error {
	m.StopTunnel(id)
	m.mu.Lock()
	m.tunnels = slices.DeleteFunc(m.tunnels, func(t *tunnel) bool { return t.ID == id })
	err := m.saveTunnelsLocked()
	m.mu.Unlock()
	m.changed()
	return err
}

func (m *Manager) saveTunnelsLocked() error {
	saved := make([]Tunnel, 0, len(m.tunnels))
	for _, t := range m.tunnels {
		rule := t.Tunnel
		rule.Error = ""
		saved = append(saved, rule)
	}
	return newFile(m.file, saved)
}

// StartTunnel listens until StopTunnel or the end of the connection.
func (m *Manager) StartTunnel(id string) error {
	m.mu.Lock()
	i := slices.IndexFunc(m.tunnels, func(t *tunnel) bool { return t.ID == id })
	if i < 0 {
		m.mu.Unlock()
		return errors.New("this tunnel no longer exists")
	}
	t := m.tunnels[i]
	rule, running := t.Tunnel, t.listener != nil
	m.mu.Unlock()
	if running {
		return nil
	}
	l, err := m.full(rule.ProfileID)
	if err != nil {
		return err
	}
	listen, dial := net.Listen, func(net.Conn) (net.Conn, error) { return l.client.Dial("tcp", rule.Target) }
	switch rule.Kind {
	case KindRemote:
		listen = l.client.Listen
		dial = func(net.Conn) (net.Conn, error) { return net.DialTimeout("tcp", rule.Target, dialTimeout) }
	case KindSocks:
		dial = func(in net.Conn) (net.Conn, error) { return socksDial(in, l.client) }
	}
	listener, err := listen("tcp", rule.Listen)
	traffic := &sshcore.Traffic{}
	m.mu.Lock()
	t.Error = ""
	switch {
	case err != nil:
		t.Error = err.Error()
		if rule.Kind == KindRemote {
			t.Error = "The server refused to listen on " + rule.Listen + ": " + t.Error
		}
		err = errors.New(t.Error)
	case t.listener != nil || l.State != Connected: // started twice, or the connection ended meanwhile
		_ = listener.Close()
		listener = nil
	default:
		t.listener, t.traffic = listener, traffic
	}
	m.mu.Unlock()
	m.changed()
	if err != nil || listener == nil {
		return err
	}
	go func() {
		sshcore.Forward(listener, func(in net.Conn) (net.Conn, error) {
			out, err := dial(in)
			m.mu.Lock()
			defer m.mu.Unlock()
			if t.listener == listener {
				t.Error = ""
				if err != nil {
					t.Error = "The last connection failed: " + err.Error()
				}
			}
			return out, err
		}, traffic)
		m.mu.Lock()
		if t.listener == listener {
			t.listener = nil
		}
		m.mu.Unlock()
		m.changed()
	}()
	return nil
}

// StopTunnel closes the port and the connections through it.
func (m *Manager) StopTunnel(id string) { m.stopWhere(func(t *tunnel) bool { return t.ID == id }) }

func (m *Manager) stopTunnels(profile string) {
	m.stopWhere(func(t *tunnel) bool { return t.ProfileID == profile })
}

func (m *Manager) stopWhere(match func(*tunnel) bool) {
	m.mu.Lock()
	var listeners []net.Listener
	for _, t := range m.tunnels {
		if match(t) && t.listener != nil {
			listeners = append(listeners, t.listener)
			t.listener = nil
		}
	}
	m.mu.Unlock()
	for _, listener := range listeners {
		_ = listener.Close() // over a lost connection it fails, and is closed anyway
	}
	m.changed()
}

// socksDial reads a SOCKS5 CONNECT request without authentication and opens its destination from the server.
func socksDial(in net.Conn, client *sshcore.Client) (net.Conn, error) {
	_ = in.SetDeadline(time.Now().Add(dialTimeout)) // a failure shows up in the next read
	head := make([]byte, 2)
	if _, err := io.ReadFull(in, head); err != nil {
		return nil, err
	}
	if head[0] != 5 {
		return nil, errors.New("not SOCKS5")
	}
	if _, err := io.CopyN(io.Discard, in, int64(head[1])); err != nil {
		return nil, err
	}
	if _, err := in.Write([]byte{5, 0}); err != nil {
		return nil, err
	}
	request := make([]byte, 4)
	if _, err := io.ReadFull(in, request); err != nil {
		return nil, err
	}
	reply := func(code byte) error {
		_, err := in.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
		return err
	}
	size := map[byte]int{1: net.IPv4len, 4: net.IPv6len}[request[3]]
	if request[3] == 3 {
		length := make([]byte, 1)
		if _, err := io.ReadFull(in, length); err != nil {
			return nil, err
		}
		size = int(length[0])
	}
	if request[1] != 1 || size == 0 {
		return nil, errors.Join(errors.New("unsupported SOCKS5 request"), reply(7))
	}
	address := make([]byte, size+2)
	if _, err := io.ReadFull(in, address); err != nil {
		return nil, err
	}
	host := string(address[:size])
	if request[3] != 3 {
		host = net.IP(address[:size]).String()
	}
	out, err := client.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(address[size:])))))
	if err != nil {
		return nil, errors.Join(err, reply(5))
	}
	if err := reply(0); err != nil {
		_ = out.Close()
		return nil, err
	}
	return out, in.SetDeadline(time.Time{})
}
