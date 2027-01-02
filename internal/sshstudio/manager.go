// Package sshstudio is the daily SSH client: terminals, files and tunnels of a server on one shared connection.
package sshstudio

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/terminal"
	"github.com/Andrea-Cavallo/adOmnia/internal/sshcore"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const (
	dialTimeout = 15 * time.Second
	// StateEvent carries the whole State after every change.
	StateEvent = "ssh-studio:state"
	// OwnerPrefix and the profile id own the terminals of a server.
	OwnerPrefix = "ssh-studio:"
)

// States of a Connection.
const (
	Connecting = "connecting"
	Connected  = "connected"
	Closed     = "closed"
)

// Connection is the link to the server of a saved profile; they share the id.
type Connection struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// TerminalOnly is for bastions and appliances that refuse everything else: nothing else is ever asked of them.
	TerminalOnly bool `json:"terminalOnly,omitempty"`
}

// State is everything the panel shows.
type State struct {
	Connections []Connection `json:"connections"`
	Transfers   []Transfer   `json:"transfers"`
	Tunnels     []Tunnel     `json:"tunnels"`
}

type link struct {
	Connection
	client *sshcore.Client
	cancel context.CancelFunc
	files  *sftp.Client
	filesM sync.Mutex     // one SFTP channel, opened when the first file is asked for
	queue  sync.Mutex     // one transfer at a time
	shells []*remoteShell // running, in the order they started
	shellM sync.Mutex
}

// Manager owns the connections.
type Manager struct {
	Ask    sshcore.Ask
	Emit   func(name string, payload any)
	Attach func(owner, name string, remote terminal.Remote) (terminal.TerminalSession, error)
	dir    string
	file   string // saved tunnels

	emitM     sync.Mutex
	mu        sync.Mutex
	links     map[string]*link
	transfers []*transfer
	tunnels   []*tunnel
}

// NewManager keeps the saved tunnels in dir.
func NewManager(dir string) (*Manager, error) {
	m := &Manager{dir: dir, file: filepath.Join(dir, "tunnels.json"), links: map[string]*link{}, Emit: func(string, any) {}}
	data, err := os.ReadFile(m.file)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	var saved []Tunnel
	if err := json.Unmarshal(data, &saved); err != nil {
		return m, err
	}
	for _, t := range saved {
		t.Active, t.Error, t.Connections = false, "", 0
		m.tunnels = append(m.tunnels, &tunnel{Tunnel: t})
	}
	return m, nil
}

// State is a copy of what the panel shows.
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := State{Connections: []Connection{}, Transfers: []Transfer{}, Tunnels: []Tunnel{}}
	for _, l := range m.links {
		state.Connections = append(state.Connections, l.Connection)
	}
	slices.SortFunc(state.Connections, func(a, b Connection) int { return strings.Compare(a.Label, b.Label) })
	for _, t := range m.transfers {
		state.Transfers = append(state.Transfers, t.view())
	}
	for _, t := range m.tunnels {
		state.Tunnels = append(state.Tunnels, t.view())
	}
	return state
}

// changed publishes the state; one at a time, so an older one never arrives last.
func (m *Manager) changed() {
	m.emitM.Lock()
	defer m.emitM.Unlock()
	m.Emit(StateEvent, m.State())
}

// Connect signs in to the server of a profile. A connection already open is kept.
func (m *Manager) Connect(id, label string, target sshcore.Target, terminalOnly bool) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	current := &link{ID: id, Label: label, State: Connecting, TerminalOnly: terminalOnly, cancel: cancel}
	m.mu.Lock()
	if old := m.links[id]; old != nil && old.State != Closed {
		m.mu.Unlock()
		return nil
	}
	m.links[id] = current
	m.mu.Unlock()
	m.changed()

	client, err := sshcore.Dial(ctx, target, dialTimeout, m.Ask)
	m.mu.Lock()
	if err == nil && ctx.Err() != nil {
		_ = client.Close()
		err = ctx.Err()
	}
	if err != nil {
		current.State = Closed
		if !errors.Is(err, context.Canceled) && !errors.Is(err, sshcore.ErrRefused) {
			current.Error = err.Error()
		}
		m.mu.Unlock()
		m.changed()
		return err
	}
	current.client, current.State = client, Connected
	m.mu.Unlock()
	m.changed()
	go func() {
		<-client.Done()
		m.ended(current)
	}()
	return nil
}

// ended runs once per connection, whether the user closed it or the network did.
func (m *Manager) ended(l *link) {
	m.stopTunnels(l.ID)
	m.mu.Lock()
	if l.State != Closed {
		l.State, l.Error = Closed, "The connection was lost."
	}
	m.mu.Unlock()
	m.changed()
}

// Disconnect closes a connection with its terminals, transfers and tunnels, or stops a sign-in.
func (m *Manager) Disconnect(id string) {
	m.mu.Lock()
	l := m.links[id]
	if l == nil {
		m.mu.Unlock()
		return
	}
	l.cancel()
	client := l.client
	if client != nil {
		l.State, l.Error = Closed, ""
	}
	m.mu.Unlock()
	_ = client.Close() // nil-safe; an error means that it was already over
	m.changed()
}

func (m *Manager) link(id string) (*link, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.links[id]
	if l == nil || l.State != Connected {
		return nil, errors.New("this server is not connected")
	}
	return l, nil
}

// full is a link that may be used for more than terminals.
func (m *Manager) full(id string) (*link, error) {
	l, err := m.link(id)
	if err == nil && l.TerminalOnly {
		return nil, errors.New("this host is set to terminal only")
	}
	return l, err
}

// OpenTerminal starts a shell on the shared connection.
func (m *Manager) OpenTerminal(id, name string) (terminal.TerminalSession, error) {
	l, err := m.link(id)
	if err != nil {
		return terminal.TerminalSession{}, err
	}
	shell, err := l.startShell()
	if err != nil {
		return terminal.TerminalSession{}, err
	}
	session, err := m.Attach(OwnerPrefix+id, name, shell)
	l.shellM.Lock()
	defer l.shellM.Unlock()
	if err != nil {
		l.forget(shell)
		return session, err
	}
	shell.id = session.ID
	return session, nil
}

// startShell keeps the order in which the server started the shells.
func (l *link) startShell() (*remoteShell, error) {
	l.shellM.Lock()
	defer l.shellM.Unlock()
	shell, err := startShell(l.client)
	if err != nil {
		return nil, err
	}
	shell.ended = func() {
		l.shellM.Lock()
		defer l.shellM.Unlock()
		l.forget(shell)
	}
	l.shells = append(l.shells, shell)
	return shell, nil
}

func (l *link) forget(shell *remoteShell) {
	l.shells = slices.DeleteFunc(l.shells, func(s *remoteShell) bool { return s == shell })
}

// remoteShell adapts an SSH session to the terminals of the app.
type remoteShell struct {
	id      terminal.TerminalID
	ended   func()
	session *ssh.Session
	in      interface{ Write([]byte) (int, error) }
	out     interface{ Read([]byte) (int, error) }
}

func startShell(client *sshcore.Client) (*remoteShell, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	shell := &remoteShell{session: session}
	err = func() error {
		if shell.in, err = session.StdinPipe(); err != nil {
			return err
		}
		if shell.out, err = session.StdoutPipe(); err != nil {
			return err
		}
		if err := session.RequestPty("xterm-256color", 24, 80, ssh.TerminalModes{}); err != nil {
			return err
		}
		return session.Shell()
	}()
	if err != nil {
		_ = session.Close() // the first error is the one to report
		return nil, err
	}
	return shell, nil
}

func (s *remoteShell) Read(p []byte) (int, error)     { return s.out.Read(p) }
func (s *remoteShell) Write(p []byte) (int, error)    { return s.in.Write(p) }
func (s *remoteShell) Close() error                   { return s.session.Close() }
func (s *remoteShell) Resize(columns, rows int) error { return s.session.WindowChange(rows, columns) }

func (s *remoteShell) Wait() (int, error) {
	err := s.session.Wait()
	s.ended()
	if exit, ok := errors.AsType[*ssh.ExitError](err); ok {
		return exit.ExitStatus(), nil
	}
	return 0, err
}

func newFile(path string, value any) error {
	data, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
