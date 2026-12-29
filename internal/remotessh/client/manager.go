package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

// State is one step of the connection lifecycle, emitted as "remote-ssh:state".
type State string

const (
	StateConnecting     State = "connecting"
	StateAuthenticating State = "authenticating"
	StateInstalling     State = "installing"
	StateNegotiating    State = "negotiating"
	StateReady          State = "ready"
	StateReconnecting   State = "reconnecting"
	StateFailed         State = "failed"
	StateClosed         State = "closed"
)

// Status is the public view of a connection.
type Status struct {
	ConnectionID string    `json:"connectionId"`
	ProfileID    string    `json:"profileId"`
	Label        string    `json:"label"`
	State        State     `json:"state"`
	Error        *Error    `json:"error,omitempty"`
	HostKey      HostKey   `json:"hostKey"`
	Platform     Platform  `json:"platform"`
	Helper       string    `json:"helper,omitempty"`
	Roots        []string  `json:"roots"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// ConnectResult carries either a ready connection or a host key the user must confirm.
type ConnectResult struct {
	Status        Status   `json:"status"`
	HostKeyPrompt *HostKey `json:"hostKeyPrompt,omitempty"`
	PromptToken   string   `json:"promptToken,omitempty"`
}

// Session prefix and URI scheme of remote sessions on the desktop.
const (
	SessionPrefix = "ssh~"
	URIScheme     = "adomnia-ssh://"
)

// Emitter publishes desktop events (Wails Event.Emit in production).
type Emitter func(name string, payload any)

// Manager owns every Remote SSH connection of the desktop.
type Manager struct {
	Helpers HelperSource
	Store   *Store
	emit    Emitter
	// KnownHostsFile overrides known_hosts for every connection (fixture tests only).
	KnownHostsFile string
	// ConfigFile overrides the ssh config of the user (fixture tests only).
	ConfigFile string
	// StateHook, when set, runs synchronously at each lifecycle transition (tests cancel there).
	StateHook func(State)

	generation atomic.Uint64
	dirsOnce   sync.Once
	dirs       map[string]string // arch → remote install directory of the bundled helper
	mu         sync.Mutex
	openssh    *OpenSSH
	conns      map[string]*entry
	prompts    map[string]pendingKey
	// hostKeys caches what ProbeHostKey learned, per user@host:port, for the life of the app. The probe
	// is an SSH handshake of its own and the same server answers the same thing; a key that changed
	// under us is caught by the real connection, which then re-probes to name the presented key.
	hostKeys map[string]HostKey
	asks     map[string]openPrompt // open questions of ssh, by Prompt.ID
}

type pendingKey struct {
	profile    Profile
	key        HostKey
	knownHosts string
}

type entry struct {
	status   Status
	profile  Profile
	proxied  bool
	conn     *Conn
	cancel   context.CancelFunc
	logs     *LogRing
	sessions map[string]*remoteSession // desktop session id → remote
	tunnels  []*openTunnel
}

type remoteSession struct {
	root        string
	remoteID    string
	docs        map[string]remoteDocument // desktop document id → current helper document
	breakpoints savedBreakpoints
	// terminals of the current helper process: they end with it and never survive a reconnect.
	terminals map[string]remoteTerminal // desktop terminal id → helper terminal
	trusted   bool                      // the user allowed tools: pushed again to every new helper
	// runs are the runs, test runs and debug sessions of the current helper process, finished ones too.
	runs map[string]string // desktop run id → helper run id
	// work are the runs and downloads in progress on the helper, by id: they end with it too.
	work map[string]remoteWork
	// servers are the languages whose server runs on the current helper.
	servers map[string]bool
}

type remoteWork struct {
	kind     string // the event that reported it
	remoteID string
	state    map[string]any // its last payload
	since    time.Time      // desktop clock: the one of the server may differ
}

type remoteTerminal struct {
	remoteID string
	exited   bool
}

// noteTerminal follows terminal events. The desktop id starts with the session id, so the calls that
// carry only a terminal id still route to the right connection.
func (s *remoteSession) noteTerminal(desktopID, kind, remoteID string) {
	id := desktopID + "~" + remoteID
	switch kind {
	case "terminal.opened":
		s.terminals[id] = remoteTerminal{remoteID: remoteID}
	case "terminal.exited":
		if _, ok := s.terminals[id]; ok {
			s.terminals[id] = remoteTerminal{remoteID: remoteID, exited: true}
		}
	}
}

// noteServer follows the language servers of the helper: they end with it, without a last status event.
func (s *remoteSession) noteServer(payload any) {
	status, _ := payload.(map[string]any)
	language, _ := status["language"].(string)
	if language == "" {
		return
	}
	if status["state"] == "stopped" {
		delete(s.servers, language)
		return
	}
	if s.servers == nil {
		s.servers = map[string]bool{}
	}
	s.servers[language] = true
}

// remoteDocument survives a reconnect: the helper derives document ids from its own session id,
// so the desktop keeps the first id it saw and maps it to the current one.
type remoteDocument struct {
	path     string
	remoteID string
	external bool // a read-only source outside the project (SDK, module cache)
}

// ids maps the session and its open documents, desktop → helper or the reverse.
func (s *remoteSession) ids(desktopID string, toDesktop bool) map[string]string {
	out := make(map[string]string, len(s.docs)+1)
	add := func(desktop, remote string) {
		if toDesktop {
			desktop, remote = remote, desktop
		}
		out[desktop] = remote
	}
	add(desktopID, s.remoteID)
	for id, doc := range s.docs {
		add(id, doc.remoteID)
	}
	for id, terminal := range s.terminals {
		add(id, terminal.remoteID)
	}
	for id, remoteID := range s.runs {
		add(id, remoteID)
	}
	return out
}

// remember records a document returned by the helper; a known document keeps its desktop id.
func (s *remoteSession) remember(opened any) {
	result, _ := opened.(map[string]any)
	document, _ := result["document"].(map[string]any)
	remoteID, _ := document["id"].(string)
	path, _ := document["relativePath"].(string)
	if remoteID == "" || path == "" {
		return
	}
	for _, doc := range s.docs {
		if doc.remoteID == remoteID {
			return
		}
	}
	external, _ := document["external"].(bool)
	s.docs[remoteID] = remoteDocument{path: path, remoteID: remoteID, external: external}
}

// NewManager creates a manager; emit may be nil.
func NewManager(store *Store, helpers HelperSource, emit Emitter) *Manager {
	if emit == nil {
		emit = func(string, any) {}
	}
	return &Manager{Helpers: helpers, Store: store, emit: emit, conns: map[string]*entry{}, prompts: map[string]pendingKey{}, asks: map[string]openPrompt{}, hostKeys: map[string]HostKey{}}
}

func (m *Manager) transport(ctx context.Context) (*Transport, error) {
	m.mu.Lock()
	cached := m.openssh
	m.mu.Unlock()
	if cached == nil {
		detected, err := DetectOpenSSH(ctx)
		if err != nil {
			return nil, err
		}
		m.mu.Lock()
		m.openssh = &detected
		m.mu.Unlock()
		cached = &detected
	}
	return &Transport{OpenSSH: *cached, KnownHostsFile: m.KnownHostsFile, ConfigFile: m.ConfigFile}, nil
}

// OpenSSH reports the detected system client.
func (m *Manager) OpenSSH(ctx context.Context) (OpenSSH, error) {
	t, err := m.transport(ctx)
	if err != nil {
		return OpenSSH{}, err
	}
	return t.OpenSSH, nil
}

// connectionID is the workspace identity minus the root: user, host, port and verified key.
func connectionID(e Effective, key HostKey) string {
	sum := sha256.Sum256([]byte(e.User + "@" + e.HostName + ":" + strconv.Itoa(e.Port) + "|" + key.Fingerprint))
	return hex.EncodeToString(sum[:6])
}

func (m *Manager) setState(id string, state State, failure *Error) {
	m.mu.Lock()
	current := m.conns[id]
	if current == nil {
		m.mu.Unlock()
		return
	}
	failure = failure.guided()
	current.status.State, current.status.Error, current.status.UpdatedAt = state, failure, time.Now()
	current.status.Roots = current.rootsLocked()
	status := current.status
	if failure != nil {
		current.logs.Add(fmt.Sprintf("%s: %s", state, failure.Error()))
	} else {
		current.logs.Add(string(state))
	}
	m.mu.Unlock()
	m.emit("remote-ssh:state", status)
	if m.StateHook != nil {
		m.StateHook(state)
	}
}

func (e *entry) rootsLocked() []string {
	roots := make([]string, 0, len(e.sessions))
	for _, s := range e.sessions {
		roots = append(roots, s.root)
	}
	slices.Sort(roots)
	return roots
}

// Connect runs the whole lifecycle. An unknown host key stops before authentication and
// returns a prompt; a changed key fails before the helper is touched.
func (m *Manager) Connect(ctx context.Context, p Profile) (ConnectResult, error) {
	if err := p.Validate(); err != nil {
		return ConnectResult{}, err
	}
	t, ctx, finish, err := m.signIn(ctx, p)
	if err != nil {
		return ConnectResult{}, err
	}
	defer finish()
	effective, err := t.Resolve(ctx, p)
	if err != nil {
		return ConnectResult{}, err
	}
	t.Proxied = effective.ProxyJump != "" || effective.ProxyCommand
	// Through a bastion the probe earns its handshake twice over: it signs in to the bastion only, with every
	// authentication to the server itself disabled, so one question covers the key of both and the answer is
	// already proven when the real commands run. Skipping it there would ask the user for the same passphrase
	// a second time, marked as a retry. On a direct connection there is nothing to prime.
	key, fromCache := HostKey{}, false
	if !t.Proxied {
		key, fromCache = m.cachedHostKey(effective)
	}
	if !fromCache {
		key, err = t.ProbeHostKey(ctx, p, effective)
		if err != nil {
			return ConnectResult{}, t.unanswered(err)
		}
		m.cacheHostKey(effective, key)
	}
	id := connectionID(effective, key)
	m.mu.Lock()
	if existing := m.conns[id]; existing != nil && (existing.status.State == StateReady || existing.cancel != nil) {
		status := existing.status
		m.mu.Unlock()
		return ConnectResult{Status: status}, nil
	}
	life, cancel := context.WithCancel(context.Background())
	stop := context.AfterFunc(ctx, cancel) // the caller's ctx cancels only the attempt, not the session
	defer stop()
	current := &entry{profile: p, proxied: t.Proxied, cancel: cancel, logs: &LogRing{}, sessions: map[string]*remoteSession{}, status: Status{ConnectionID: id, ProfileID: p.ID, Label: p.Label(), HostKey: key}}
	if old := m.conns[id]; old != nil {
		current.logs, current.sessions = old.logs, old.sessions
	}
	m.conns[id] = current
	m.mu.Unlock()
	result, err := m.establish(life, t, id, p, key, effective)
	if err != nil {
		cancel()
		m.mu.Lock()
		current.cancel = nil
		m.mu.Unlock()
		err = t.unanswered(err)
		var failure *Error
		if e, ok := errors.AsType[*Error](err); ok {
			failure = e
		} else {
			failure = &Error{Code: CodeSSH, Message: err.Error()}
		}
		if failure.Code == CodeHostKeyUnknown {
			token := newID()
			m.mu.Lock()
			m.prompts[token] = pendingKey{profile: p, key: key, knownHosts: effective.KnownHostsFile}
			m.mu.Unlock()
			m.setState(id, StateClosed, nil)
			return ConnectResult{Status: m.status(id), HostKeyPrompt: &key, PromptToken: token}, nil
		}
		if failure.Code == CodeHostKeyChanged {
			// A cached key is the one this session probed, not necessarily the one the server shows
			// now: ask again, so the message names the key the user is actually being offered.
			if fromCache {
				m.forgetHostKey(effective)
				if presented, perr := t.ProbeHostKey(ctx, p, effective); perr == nil {
					key = presented
				}
			}
			failure.Detail = "presented " + key.Algorithm + " " + key.Fingerprint
		}
		state := StateFailed
		if failure.Code == CodeCancelled {
			state = StateClosed
		}
		m.setState(id, state, failure)
		return ConnectResult{Status: m.status(id)}, failure
	}
	return result, nil
}

// hostKeyTarget is what the cache is keyed by: the same triple the connection id is built from.
func hostKeyTarget(e Effective) string {
	return e.User + "@" + e.HostName + ":" + strconv.Itoa(e.Port)
}

func (m *Manager) cachedHostKey(e Effective) (HostKey, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key, ok := m.hostKeys[hostKeyTarget(e)]
	return key, ok
}

func (m *Manager) cacheHostKey(e Effective, key HostKey) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hostKeys[hostKeyTarget(e)] = key
}

func (m *Manager) forgetHostKey(e Effective) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.hostKeys, hostKeyTarget(e))
}

// installDirs is where each bundled helper lives on a server. It is memoised: HelperSource.For reads
// and hashes a ~60 MB binary, and the answer cannot change while the app runs.
func (m *Manager) installDirs() map[string]string {
	m.dirsOnce.Do(func() {
		m.dirs = map[string]string{}
		for arch := range archPattern {
			if bundle, err := m.Helpers.For(arch); err == nil {
				m.dirs[arch] = bundle.InstallDir()
			}
		}
	})
	return m.dirs
}

func (m *Manager) establish(ctx context.Context, t *Transport, id string, p Profile, key HostKey, effective Effective) (ConnectResult, error) {
	m.setState(id, StateConnecting, nil)
	if ctx.Err() != nil {
		return ConnectResult{}, &Error{Code: CodeCancelled, Message: "Cancelled."}
	}
	m.setState(id, StateAuthenticating, nil)
	// One invocation answers both "which server is this" and "is my helper already there": a second
	// ssh would pay a second handshake, which is what a high-latency connect is made of.
	platform, installed, err := t.Probe(ctx, p, m.installDirs())
	if err != nil {
		return ConnectResult{}, err
	}
	m.mu.Lock()
	m.conns[id].status.Platform = platform
	m.mu.Unlock()
	bundle, err := m.Helpers.For(platform.Arch)
	if err != nil {
		return ConnectResult{}, err
	}
	m.setState(id, StateInstalling, nil)
	path := HelperPath(platform, bundle)
	want := fmt.Sprintf("adomnia-remote %s protocol %d", bundle.Version, protocol.Version)
	if installed != want {
		if err := t.Install(ctx, p, bundle); err != nil {
			return ConnectResult{}, err
		}
	}
	m.setState(id, StateNegotiating, nil)
	if ctx.Err() != nil {
		return ConnectResult{}, &Error{Code: CodeCancelled, Message: "Cancelled."}
	}
	generation := m.generation.Add(1)
	m.mu.Lock()
	logs := m.conns[id].logs
	m.mu.Unlock()
	conn, err := startHelper(ctx, t, p, path, generation, logs, func(frame protocol.Frame) { m.forwardEvent(id, generation, frame) })
	if err != nil {
		return ConnectResult{}, err
	}
	m.mu.Lock()
	current := m.conns[id]
	current.conn = conn
	current.status.Helper = conn.hello.Version
	m.mu.Unlock()
	go m.watch(id, conn)
	m.setState(id, StateReady, nil)
	return ConnectResult{Status: m.status(id)}, nil
}

// watch turns an unexpected end of the helper stream into a failed state.
func (m *Manager) watch(id string, conn *Conn) {
	<-conn.Done()
	m.mu.Lock()
	current := m.conns[id]
	ours := current != nil && current.conn == conn
	closing := ours && current.cancel == nil
	if ours {
		current.conn = nil
		if current.cancel != nil {
			current.cancel()
			current.cancel = nil
		}
	}
	m.mu.Unlock()
	if ours {
		m.endServerWork(id)
	}
	if ours && !closing {
		m.setState(id, StateFailed, &Error{Code: CodeDisconnected, Message: "The connection to the server was lost. Reconnect to continue; unsaved edits stay in the editor."})
	}
}

// endServerWork closes the tunnels and reports the shells, runs and downloads that went away with the
// helper: its own exit events cannot arrive.
func (m *Manager) endServerWork(id string) {
	m.closeTunnels(id, "")
	m.mu.Lock()
	var events []map[string]any
	if current := m.conns[id]; current != nil {
		for sessionID, session := range current.sessions {
			for terminalID, terminal := range session.terminals {
				if terminal.exited {
					continue
				}
				event := func(kind string, payload map[string]any) {
					events = append(events, map[string]any{"version": 1, "type": kind, "sessionId": sessionID, "resourceId": terminalID, "sequence": 0, "timestamp": time.Now().UTC(), "payload": payload})
				}
				event("terminal.output", map[string]any{"terminalId": terminalID, "data": "\r\n\x1b[31m[connection to the server closed]\x1b[0m"})
				event("terminal.exited", map[string]any{"id": terminalID, "sessionId": sessionID, "status": "closed"})
			}
			clear(session.terminals)
			clear(session.runs)
			for language := range session.servers {
				events = append(events, map[string]any{"version": 1, "type": "lsp.status", "sessionId": sessionID, "resourceId": "", "sequence": 0, "timestamp": time.Now().UTC(), "payload": map[string]any{"sessionId": sessionID, "language": language, "state": "stopped", "restarts": 0}})
			}
			clear(session.servers)
			events = append(events, session.endWork(sessionID)...)
		}
	}
	m.mu.Unlock()
	for _, event := range events {
		m.emit("code-studio:event", event)
	}
}

// AcceptHostKey records the confirmed key and connects again with strict checking.
func (m *Manager) AcceptHostKey(ctx context.Context, token string) (ConnectResult, error) {
	m.mu.Lock()
	pending, ok := m.prompts[token]
	delete(m.prompts, token)
	m.mu.Unlock()
	if !ok {
		return ConnectResult{}, &Error{Code: CodeHostKeyUnknown, Message: "This host key confirmation expired. Connect again."}
	}
	if err := AcceptHostKey(pending.knownHosts, pending.key); err != nil {
		return ConnectResult{}, err
	}
	return m.Connect(ctx, pending.profile)
}

// Cancel stops an attempt in progress (killing its ssh processes) or closes a connection.
func (m *Manager) Cancel(id string) {
	m.mu.Lock()
	current := m.conns[id]
	var conn *Conn
	if current != nil {
		if current.cancel != nil {
			current.cancel()
			current.cancel = nil
		}
		conn = current.conn
	}
	m.mu.Unlock()
	if conn != nil {
		conn.Close()
	}
}

// Disconnect closes the connection and forgets its sessions; other connections are untouched.
func (m *Manager) Disconnect(id string) {
	m.mu.Lock()
	current := m.conns[id]
	var conn *Conn
	if current != nil {
		// Taken away first: the watcher would end the tunnels on its own goroutine, and this could return before they are closed.
		conn, current.conn = current.conn, nil
	}
	m.mu.Unlock()
	m.Cancel(id)
	if conn != nil {
		conn.Close()
	}
	m.endServerWork(id)
	m.mu.Lock()
	current = m.conns[id]
	if current != nil {
		current.conn, current.sessions = nil, map[string]*remoteSession{}
	}
	m.mu.Unlock()
	m.setState(id, StateClosed, nil)
}

// Reconnect starts a new generation for the same profile and reopens the same roots under the
// same desktop session ids, so open editor tabs keep working.
func (m *Manager) Reconnect(ctx context.Context, id string) (ConnectResult, error) {
	m.mu.Lock()
	current := m.conns[id]
	if current == nil {
		m.mu.Unlock()
		return ConnectResult{}, &Error{Code: CodeDisconnected, Message: "Unknown connection."}
	}
	profile, conn := current.profile, current.conn
	current.conn = nil
	if current.cancel != nil {
		current.cancel()
		current.cancel = nil
	}
	m.mu.Unlock()
	if conn != nil {
		conn.Close()
	}
	m.endServerWork(id)
	m.setState(id, StateReconnecting, nil)
	result, err := m.Connect(ctx, profile)
	if err != nil || result.HostKeyPrompt != nil {
		return result, err
	}
	m.mu.Lock()
	sessions := make(map[string]*remoteSession, len(current.sessions))
	maps.Copy(sessions, current.sessions)
	m.mu.Unlock()
	for desktopID, s := range sessions {
		if _, err := m.openRemote(ctx, result.Status.ConnectionID, s.root, desktopID); err != nil {
			return result, err
		}
	}
	return ConnectResult{Status: m.status(id)}, nil
}

// RemoveInactiveHelpers deletes the helper versions installed on the server of connection id
// that no connection runs and that are not the version this desktop would install. Active
// connections and the current bundle are always kept; unrecognized names are never touched.
// It returns the removed directory names.
func (m *Manager) RemoveInactiveHelpers(ctx context.Context, id string) ([]string, error) {
	m.mu.Lock()
	current := m.conns[id]
	if current == nil {
		m.mu.Unlock()
		return nil, &Error{Code: CodeDisconnected, Message: "Unknown connection."}
	}
	p, platform, proxied := current.profile, current.status.Platform, current.proxied
	var actives []Platform
	for _, e := range m.conns {
		if e.conn != nil && e.status.Platform.Home != "" {
			actives = append(actives, e.status.Platform)
		}
	}
	m.mu.Unlock()
	if platform.Home == "" {
		return nil, &Error{Code: CodeDisconnected, Message: "Connect to this host once before removing old helpers."}
	}
	// The keep set must be computable, or nothing is removed: deleting the helper an active
	// connection runs would break it.
	keep := map[string]bool{}
	add := func(pl Platform) error {
		b, err := m.Helpers.For(pl.Arch)
		if err != nil {
			return err
		}
		keep[strings.TrimPrefix(b.InstallDir(), ".adomnia-server/")] = true
		return nil
	}
	if err := add(platform); err != nil {
		return nil, err
	}
	for _, pl := range actives {
		if pl.Home == platform.Home {
			if err := add(pl); err != nil {
				return nil, err
			}
		}
	}
	t, ctx, finish, err := m.signIn(ctx, p)
	if err != nil {
		return nil, err
	}
	defer finish()
	t.Proxied = proxied
	names, err := t.ListHelperDirs(ctx, p)
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, name := range names {
		if !helperDirName(name) || keep[name] {
			continue
		}
		gone, err := t.RemoveHelperDir(ctx, p, name)
		if err != nil {
			return removed, err
		}
		if gone {
			removed = append(removed, name)
		}
	}
	return removed, nil
}

func (m *Manager) status(id string) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.conns[id]; current != nil {
		status := current.status
		status.Roots = current.rootsLocked()
		return status
	}
	return Status{ConnectionID: id, State: StateClosed}
}

// Statuses lists every known connection.
func (m *Manager) Statuses() []Status {
	m.mu.Lock()
	ids := make([]string, 0, len(m.conns))
	for id := range m.conns {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	slices.Sort(ids)
	statuses := make([]Status, 0, len(ids))
	for _, id := range ids {
		statuses = append(statuses, m.status(id))
	}
	return statuses
}

// Logs returns the bounded ssh/helper diagnostics of a connection.
func (m *Manager) Logs(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.conns[id]; current != nil {
		return current.logs.Text()
	}
	return ""
}

// LogReport is the text of a saved log: what was connected, how it ended, and the scrubbed diagnostics.
func (m *Manager) LogReport(id string) string {
	status := m.status(id)
	m.mu.Lock()
	client := ""
	if m.openssh != nil {
		client = m.openssh.Version
	}
	m.mu.Unlock()
	var out strings.Builder
	fmt.Fprintf(&out, "adOmnia Remote SSH log\nhost: %s\nserver: %s %s\nhelper: %s\nssh: %s\nstate: %s\n", status.Label, status.Platform.OS, status.Platform.Arch, status.Helper, client, status.State)
	if e := status.Error; e != nil {
		fmt.Fprintf(&out, "error: %s (%s)\n%s\n%s\n", e.Code, e.Phase, e.Error(), e.Action)
	}
	return out.String() + "\n" + m.Logs(id) + "\n"
}

func (m *Manager) ready(id string) (*Conn, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.conns[id]
	if current == nil || current.conn == nil {
		return nil, &Error{Code: CodeDisconnected, Message: "This remote connection is not active. Reconnect to continue."}
	}
	return current.conn, nil
}

func (m *Manager) call(ctx context.Context, id, method string, args ...any) (jsontext.Value, error) {
	conn, err := m.ready(id)
	if err != nil {
		return nil, err
	}
	raw := make([]jsontext.Value, len(args))
	for i, arg := range args {
		if raw[i], err = json.Marshal(arg); err != nil {
			return nil, err
		}
	}
	return conn.Call(ctx, method, raw)
}

// Browse lists a remote folder for the picker ("" = remote home).
func (m *Manager) Browse(ctx context.Context, id, path string, offset, limit int) (remotessh.Listing, error) {
	raw, err := m.call(ctx, id, "BrowseDirectory", path, offset, limit)
	if err != nil {
		return remotessh.Listing{}, err
	}
	var listing remotessh.Listing
	return listing, json.Unmarshal(raw, &listing)
}

// reopenDocuments registers the open tabs with a new helper session. The desktop keeps its buffers
// and revisions, so a file changed meanwhile is still a conflict; one that is gone fails when saved.
func (m *Manager) reopenDocuments(ctx context.Context, id string, session *remoteSession) {
	m.mu.Lock()
	docs := maps.Clone(session.docs)
	m.mu.Unlock()
	for docID, doc := range docs {
		method := "OpenDocument"
		if doc.external {
			method = "OpenExternalDocument"
		}
		raw, err := m.call(ctx, id, method, session.remoteID, doc.path)
		if err != nil {
			continue
		}
		var opened struct {
			Document struct {
				ID string `json:"id"`
			} `json:"document"`
		}
		if json.Unmarshal(raw, &opened) != nil || opened.Document.ID == "" {
			continue
		}
		m.mu.Lock()
		session.docs[docID] = remoteDocument{path: doc.path, remoteID: opened.Document.ID, external: doc.external}
		m.mu.Unlock()
	}
}

// OpenFolder opens a Code Studio session on the server rooted at the canonical path.
func (m *Manager) OpenFolder(ctx context.Context, id, path string) (map[string]any, error) {
	session, err := m.openRemote(ctx, id, path, "")
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	current := m.conns[id]
	profile, label := current.profile, current.status.Label
	m.mu.Unlock()
	if m.Store != nil {
		root, _ := session["project"].(map[string]any)["realPath"].(string)
		_ = m.Store.AddRecent(Recent{ProfileID: profile.ID, Label: label, Root: root, OpenedAt: time.Now().UTC()}) // best effort: recents are a convenience
	}
	m.emit("remote-ssh:state", m.status(id))
	return session, nil
}

func (m *Manager) openRemote(ctx context.Context, id, path, desktopID string) (map[string]any, error) {
	raw, err := m.call(ctx, id, "OpenProject", path)
	if err != nil {
		return nil, err
	}
	var session map[string]any
	if err := json.Unmarshal(raw, &session); err != nil {
		return nil, err
	}
	remoteID, _ := session["id"].(string)
	project, _ := session["project"].(map[string]any)
	root, _ := project["realPath"].(string)
	if root == "" {
		root, _ = project["rootPath"].(string)
	}
	if remoteID == "" || root == "" {
		return nil, &Error{Code: CodeHandshake, Message: "The helper returned an incomplete session."}
	}
	trusted, err := m.pushTrust(ctx, id, root, remoteID, project)
	if err != nil {
		return nil, err
	}
	if err := m.restoreRunConfigurations(ctx, id, root, remoteID); err != nil {
		m.log(id, "run configurations not restored: "+err.Error())
	}
	var breakpoints savedBreakpoints
	if m.Store != nil {
		if breakpoints, err = m.Store.Breakpoints(id, root); err != nil {
			m.log(id, "breakpoints not restored: "+err.Error())
		}
	}
	m.mu.Lock()
	current := m.conns[id]
	if desktopID == "" {
		for existingID, s := range current.sessions {
			if s.root == root {
				desktopID = existingID // same identity (connection + canonical root) → same session
			}
		}
	}
	if desktopID == "" {
		desktopID = SessionPrefix + id + "~" + newID()
	}
	previous := current.sessions[desktopID]
	fresh := previous == nil || previous.remoteID != remoteID
	opened := &remoteSession{root: root, remoteID: remoteID, docs: map[string]remoteDocument{}, breakpoints: breakpoints, terminals: map[string]remoteTerminal{}, trusted: trusted, runs: map[string]string{}, work: map[string]remoteWork{}}
	if previous != nil {
		maps.Copy(opened.docs, previous.docs)
		opened.breakpoints = previous.breakpoints
		if !fresh {
			opened.terminals, opened.runs, opened.work, opened.servers = previous.terminals, previous.runs, previous.work, previous.servers // the same helper session, reopened
		}
	}
	current.sessions[desktopID] = opened
	m.mu.Unlock()
	if fresh {
		m.reopenDocuments(ctx, id, opened)
		m.restoreBreakpoints(ctx, id, opened)
	}
	rewritten := rewrite(session, id, map[string]string{remoteID: desktopID}, true)
	out, _ := rewritten.(map[string]any)
	return out, nil
}

// pushTrust applies the desktop's decision to a session just opened on a helper, which starts every
// project untrusted. It runs before the session is registered, so its events never show a stale state.
func (m *Manager) pushTrust(ctx context.Context, id, root, remoteID string, project map[string]any) (bool, error) {
	m.mu.Lock()
	trusted := false
	for _, s := range m.conns[id].sessions {
		trusted = trusted || (s.root == root && s.trusted)
	}
	m.mu.Unlock()
	if !trusted && (m.Store == nil || !m.Store.Trusted(id, root)) {
		return false, nil
	}
	raw, err := m.call(ctx, id, "SetToolAuthorization", remoteID, true)
	if err != nil {
		return false, err
	}
	var session struct {
		Project struct {
			Authorization string `json:"authorization"`
		} `json:"project"`
	}
	if err := json.Unmarshal(raw, &session); err != nil {
		return false, err
	}
	project["authorization"] = session.Project.Authorization
	return true, m.pushTools(ctx, id, remoteID)
}

func (m *Manager) log(id, line string) {
	m.mu.Lock()
	current := m.conns[id]
	m.mu.Unlock()
	if current != nil {
		current.logs.Add(line)
	}
}

// resourceArg splits a desktop terminal or run id (ssh~<connection>~<session>~<helper id>).
func resourceArg(arg string) (sessionID string, ok bool) {
	if strings.HasPrefix(arg, SessionPrefix) && strings.Count(arg, "~") == 3 {
		return arg[:strings.LastIndexByte(arg, '~')], true
	}
	return arg, false
}

// ConnectionOf parses a desktop remote session id.
func ConnectionOf(sessionID string) (string, bool) {
	rest, ok := strings.CutPrefix(sessionID, SessionPrefix)
	if !ok {
		return "", false
	}
	id, _, ok := strings.Cut(rest, "~")
	return id, ok && id != ""
}

// Invoke routes one GoIDE call of a remote session. Only remotessh.SessionMethods pass; the rest
// are refused here with a reason the UI shows, never run locally.
func (m *Manager) Invoke(ctx context.Context, method string, args []any) (any, error) {
	target := sessionArg(args)
	sessionID, isResource := resourceArg(target)
	id, ok := ConnectionOf(sessionID)
	if !ok {
		return nil, &Error{Code: CodeUnsupported, Message: "Not a remote session."}
	}
	if !slices.Contains(remotessh.SessionMethods, method) {
		return nil, &Error{Code: CodeUnsupported, Message: method + " is not available in remote sessions yet."}
	}
	if operation := repoGitOperation(method, args); operation != "" && !slices.Contains(remotessh.RepoGitMethods, operation) {
		return nil, &Error{Code: CodeUnsupported, Message: operation + " is not available in remote sessions yet."}
	}
	m.mu.Lock()
	current := m.conns[id]
	var session *remoteSession
	if current != nil {
		session = current.sessions[sessionID]
	}
	var toRemote map[string]string
	alive := false
	if session != nil {
		toRemote = session.ids(sessionID, false)
		_, isTerminal := session.terminals[target]
		_, isRun := session.runs[target]
		alive = isTerminal || isRun
	}
	m.mu.Unlock()
	if isResource && !alive {
		return nil, deadResource(method)
	}
	if session == nil {
		return nil, &Error{Code: CodeDisconnected, Message: "This remote session is closed. Reopen the folder."}
	}
	remoteArgs, _ := rewrite(args, id, toRemote, false).([]any)
	raw, err := m.call(ctx, id, method, remoteArgs...)
	if err != nil {
		return nil, gitOutcome(method, args, err)
	}
	if method == "CloseSession" {
		m.mu.Lock()
		delete(current.sessions, sessionID)
		m.mu.Unlock()
		m.closeTunnels(id, sessionID)
		m.emit("remote-ssh:state", m.status(id))
	}
	var result any
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	if saved, ok := result.(map[string]any); ok && method == "SaveDocument" && saved["contentAsSent"] == true {
		delete(saved, "contentAsSent")
		saved["content"] = args[2] // remotessh.SavedDocument
	}
	if method == "SetToolAuthorization" && len(args) > 1 && m.Store != nil {
		allowed, _ := args[1].(bool)
		if err := m.Store.SetTrusted(id, session.root, allowed); err != nil {
			return nil, err
		}
		if allowed {
			if err := m.pushTools(ctx, id, session.remoteID); err != nil {
				return nil, err
			}
		}
	}
	if runConfigurationChanges[method] {
		if err := m.saveRunConfigurations(ctx, id, session); err != nil {
			return nil, err
		}
	}
	m.mu.Lock()
	session.noteStarted(sessionID, method, result)
	switch method {
	case "ForgetRun":
		delete(session.runs, target)
	case "SetToolAuthorization":
		if len(args) > 1 {
			session.trusted, _ = args[1].(bool)
		}
	case "CloseTerminal":
		delete(session.terminals, target)
	case "OpenDocument", "OpenExternalDocument":
		session.remember(result)
	case "CloseDocument":
		if len(args) > 1 {
			docID, _ := args[1].(string)
			delete(session.docs, docID)
		}
	}
	toDesktop := session.ids(sessionID, true)
	var saveErr error
	if session.noteBreakpoints(method, args) && m.Store != nil {
		// Under the lock: two quick changes must reach the file in order.
		saveErr = m.Store.SetBreakpoints(id, session.root, session.breakpoints)
	}
	m.mu.Unlock()
	if saveErr != nil {
		m.log(id, "breakpoints not saved: "+saveErr.Error())
	}
	return rewrite(result, id, toDesktop, true), nil
}

func sessionArg(args []any) string {
	if len(args) == 0 {
		return ""
	}
	switch first := args[0].(type) {
	case string:
		return first
	case map[string]any:
		s, _ := first["sessionId"].(string)
		return s
	}
	return ""
}

func (m *Manager) forwardEvent(id string, generation uint64, frame protocol.Frame) {
	m.mu.Lock()
	current := m.conns[id]
	if current == nil || current.conn == nil || current.conn.generation != generation {
		m.mu.Unlock()
		return // event from a previous generation
	}
	var event map[string]any
	if json.Unmarshal(frame.Payload, &event) != nil {
		m.mu.Unlock()
		return
	}
	kind, _ := event["type"].(string)
	remoteID, _ := event["resourceId"].(string)
	ids := map[string]string{}
	for desktopID, s := range current.sessions {
		if s.remoteID == event["sessionId"] {
			s.noteTerminal(desktopID, kind, remoteID)
			if strings.HasPrefix(kind, "run.") || kind == "tests.updated" || kind == "debug.state" {
				s.noteRun(desktopID, remoteID)
			}
			s.noteWork(kind, remoteID, event["payload"])
			if kind == "lsp.status" {
				s.noteServer(event["payload"])
			}
		}
		maps.Copy(ids, s.ids(desktopID, true))
	}
	m.mu.Unlock()
	if sid, _ := event["sessionId"].(string); sid != "" && ids[sid] == "" {
		return // a session the desktop does not know (closed): never leak it
	}
	m.emit("code-studio:event", rewrite(event, id, ids, true))
}

// rewrite maps session and document ids by exact match anywhere, and URIs only in fields whose key ends in
// "uri": file contents are never touched. toDesktop picks file:// → adomnia-ssh://<id>.
func rewrite(value any, id string, ids map[string]string, toDesktop bool) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			if s, ok := item.(string); ok && strings.HasSuffix(strings.ToLower(key), "uri") {
				out[key] = rewriteURI(s, id, toDesktop)
				continue
			}
			if key == "content" || key == "data" { // file text, terminal output
				out[key] = item
				continue
			}
			out[key] = rewrite(item, id, ids, toDesktop)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = rewrite(item, id, ids, toDesktop)
		}
		return out
	case string:
		if mapped, ok := ids[v]; ok {
			return mapped
		}
		return v
	}
	return value
}

func rewriteURI(uri, id string, toDesktop bool) string {
	remote, desktop := "file://", URIScheme+id
	if toDesktop {
		if rest, ok := strings.CutPrefix(uri, remote); ok {
			return desktop + rest
		}
		return uri
	}
	if rest, ok := strings.CutPrefix(uri, desktop); ok {
		return remote + rest
	}
	return uri
}
