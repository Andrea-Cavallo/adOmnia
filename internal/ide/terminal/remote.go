package terminal

import (
	"fmt"
	"io"
	"time"
)

// Remote is a shell on a server with its own terminal, like an SSH channel. Close ends pending reads and Wait.
type Remote interface {
	io.ReadWriteCloser
	Resize(columns, rows int) error
	// Wait returns the exit code when the shell ends, or an error when the connection is lost.
	Wait() (int, error)
}

// Attach shows a shell of a server like the local ones: same events, same Write, Resize and Close.
func (m *TerminalManager) Attach(owner SessionID, name string, remote Remote) (TerminalSession, error) {
	m.openMu.Lock()
	defer m.openMu.Unlock()
	if count := m.countForSession(owner); count >= MaxTerminalsPerSession {
		_ = remote.Close()
		return TerminalSession{}, fmt.Errorf("at most %d terminals per session", MaxTerminalsPerSession)
	}
	managed := &managedTerminal{
		stream: remote,
		remote: remote,
		done:   make(chan struct{}),
		pumped: make(chan struct{}),
		session: TerminalSession{
			ID: m.newID(), SessionID: owner, Name: name, Shell: "ssh", Status: "running", StartedAt: time.Now().UTC(),
		},
	}
	m.mu.Lock()
	m.terminals[managed.session.ID] = managed
	m.mu.Unlock()
	m.emit("terminal.opened", managed.snapshot(), nil)
	go m.pump(managed)
	go m.wait(managed)
	return managed.snapshot(), nil
}

func (m *TerminalManager) waitRemote(managed *managedTerminal) {
	code, err := managed.remote.Wait()
	managed.exited.Store(true)
	now := time.Now().UTC()
	managed.sessionMu.Lock()
	managed.session.ExitedAt = &now
	switch {
	case managed.closing.Load():
		managed.session.Status = "closed"
	case err != nil:
		managed.session.Status, managed.session.Error = "failed", err.Error()
	default:
		managed.session.Status, managed.session.ExitCode = "exited", &code
	}
	snapshot := managed.session
	managed.sessionMu.Unlock()
	select {
	case <-managed.pumped: // the last output comes before the exit
	case <-time.After(terminalDrainTimeout):
	}
	managed.closePTY()
	m.emit("terminal.exited", snapshot, nil)
}
