package socketio

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultMaxSessions            = 20
	defaultHandshakeTimeout       = 30 * time.Second
	defaultWriteTimeout           = 10 * time.Second
	defaultReadLimit        int64 = 64 << 20
)

// ErrSessionLimit reports that the manager already holds its configured number of sessions.
var ErrSessionLimit = errors.New("maximum Socket.IO sessions reached")

// ErrManagerClosed reports a connect attempted after Shutdown.
var ErrManagerClosed = errors.New("Socket.IO manager is shut down")

// Config supplies manager defaults and absolute session and binary bounds. Zero values select
// secure defaults. HandshakeTimeout and ReadLimit can be overridden per ConnectRequest.
// A negative AckTimeout disables ack eviction; negative values for the other fields select
// the defaults. MaxBinaryBytes can lower, but never raise, MaxBinaryAttachmentBytes.
type Config struct {
	MaxSessions      int
	HandshakeTimeout time.Duration
	WriteTimeout     time.Duration
	ReadLimit        int64
	MaxBinaryBytes   int
	AckTimeout       time.Duration
}

// ConnectRequest describes one Socket.IO client session. The Socket.IO and reconnect JSON
// names preserve the wire contract; Headers and Query use adOmnia's map representation.
// Query values are sent on both polling and websocket handshakes. Jar is optional and is
// shared by those two handshakes so polling cookies survive the upgrade.
type ConnectRequest struct {
	URL                 string            `json:"url"`
	Headers             map[string]string `json:"headers"`
	Query               url.Values        `json:"query,omitempty"`
	Path                string            `json:"sioPath"`
	Namespace           string            `json:"sioNamespace"`
	ClientVersion       string            `json:"sioClientVersion"`
	ListenEvents        []string          `json:"sioListenEvents"`
	HandshakeTimeoutMS  int               `json:"wsHandshakeTimeoutMs"`
	MaxMessageSizeMB    int               `json:"wsMaxMessageSizeMb"`
	ReconnectAttempts   int               `json:"wsReconnectAttempts"`
	ReconnectIntervalMS int               `json:"wsReconnectIntervalMs"`
	Jar                 http.CookieJar    `json:"-"`
}

// Callbacks receives session events on the session's owned goroutine. Implementations must
// return promptly and must not call Manager.Shutdown from inside a callback. Disconnect,
// Connect and Emit are safe to call. Callback delivery is generation-checked; a callback
// already in flight during replacement may finish.
type Callbacks struct {
	OnOpen      func(OpenEvent)
	OnEvent     func(Message)
	OnClose     func(CloseEvent)
	OnError     func(ErrorEvent)
	OnReconnect func(ReconnectEvent)
	OnAck       func(AckEvent)
	OnDone      func()
}

// Manager owns Socket.IO sessions and every goroutine they start. Create one with NewManager
// and call Shutdown from the owner, not from a session callback. A Manager must not be copied.
type Manager struct {
	config Config

	mu               sync.Mutex
	sessions         map[string]*session
	activeWorkers    int
	closed           bool
	shutdownDone     chan struct{}
	shutdownSignaled bool
	eventIDs         atomic.Uint64
}

// NewManager returns a manager with normalized limits and no active sessions.
func NewManager(config Config) *Manager {
	return &Manager{
		config:       normalizeConfig(config),
		sessions:     make(map[string]*session),
		shutdownDone: make(chan struct{}),
	}
}

func normalizeConfig(config Config) Config {
	if config.MaxSessions <= 0 {
		config.MaxSessions = defaultMaxSessions
	}
	if config.HandshakeTimeout <= 0 {
		config.HandshakeTimeout = defaultHandshakeTimeout
	}
	if config.WriteTimeout <= 0 {
		config.WriteTimeout = defaultWriteTimeout
	}
	if config.ReadLimit <= 0 {
		config.ReadLimit = defaultReadLimit
	}
	if config.MaxBinaryBytes <= 0 || config.MaxBinaryBytes > MaxBinaryAttachmentBytes {
		config.MaxBinaryBytes = MaxBinaryAttachmentBytes
	}
	if config.AckTimeout == 0 {
		config.AckTimeout = DefaultAckTimeout
	}
	return config
}

// Connect registers sessionID and starts its owned connection loop. The context controls the
// whole session lifetime, not only the initial dial, so a sidecar must pass its server context
// rather than a short-lived HTTP request context. Handshake failures arrive through OnError.
// Connecting an existing id replaces it; stale callbacks from the old generation are dropped.
func (m *Manager) Connect(ctx context.Context, sessionID string, request ConnectRequest, callbacks Callbacks) error {
	if ctx == nil {
		return errors.New("nil connect context")
	}
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("empty session id")
	}
	request, err := normalizeConnectRequest(request)
	if err != nil {
		return err
	}
	redactor := newSecretRedactor(request)
	if strings.Contains(request.URL, "{{") {
		return errors.New("URL contains an unresolved variable; define all {{variables}} first")
	}
	baseURL, err := BuildBaseURL(request.URL)
	if err != nil {
		return errors.New(redactor.text(err.Error()))
	}
	redactor.addURL(baseURL)
	if _, err := milliseconds(request.HandshakeTimeoutMS); err != nil {
		return fmt.Errorf("invalid handshake timeout: %w", err)
	}
	if _, err := messageSizeBytes(request.MaxMessageSizeMB); err != nil {
		return fmt.Errorf("invalid websocket message size: %w", err)
	}
	if _, err := milliseconds(request.ReconnectIntervalMS); err != nil {
		return fmt.Errorf("invalid reconnect interval: %w", err)
	}

	sessionCtx, cancel := context.WithCancel(ctx)
	s := &session{
		manager:       m,
		id:            sessionID,
		request:       request,
		baseURL:       baseURL,
		headers:       makeHeaders(request.Headers),
		redactor:      redactor,
		callbacks:     callbacks,
		ctx:           sessionCtx,
		cancel:        cancel,
		done:          make(chan struct{}),
		acks:          NewAckTracker(m.config.AckTimeout),
		allowedEvents: eventFilter(request.ListenEvents),
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		cancel()
		return ErrManagerClosed
	}
	existing := m.sessions[sessionID]
	if existing == nil && len(m.sessions) >= m.config.MaxSessions {
		m.mu.Unlock()
		cancel()
		return ErrSessionLimit
	}
	m.sessions[sessionID] = s
	m.activeWorkers++
	m.mu.Unlock()

	if existing != nil {
		existing.stop()
	}
	go m.runSession(s)
	return nil
}

func normalizeConnectRequest(request ConnectRequest) (ConnectRequest, error) {
	if request.Path == "" {
		request.Path = "/socket.io"
	}
	if request.Namespace == "" {
		request.Namespace = "/"
	}
	if !strings.HasPrefix(request.Namespace, "/") || strings.Contains(request.Namespace, ",") {
		return ConnectRequest{}, errors.New("invalid Socket.IO namespace: it must start with / and contain no comma")
	}
	if strings.ContainsAny(request.Path, "?#") {
		return ConnectRequest{}, errors.New("invalid Socket.IO path: query and fragment belong in URL or Query")
	}
	for name, value := range request.Headers {
		if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\r\n:") {
			return ConnectRequest{}, errors.New("invalid Socket.IO header name")
		}
		if strings.ContainsAny(value, "\r\n") {
			return ConnectRequest{}, errors.New("invalid newline in Socket.IO header value")
		}
	}
	request.Query = cloneValues(request.Query)
	if request.ListenEvents != nil {
		request.ListenEvents = append([]string{}, request.ListenEvents...)
	}
	if request.HandshakeTimeoutMS < 0 {
		request.HandshakeTimeoutMS = 0
	}
	if request.MaxMessageSizeMB < 0 {
		request.MaxMessageSizeMB = 0
	}
	if request.ReconnectAttempts < 0 {
		request.ReconnectAttempts = 0
	}
	if request.ReconnectIntervalMS < 0 {
		request.ReconnectIntervalMS = 0
	}
	return request, nil
}

func cloneValues(values url.Values) url.Values {
	if values == nil {
		return nil
	}
	cloned := make(url.Values, len(values))
	for key, entries := range values {
		cloned[key] = append([]string(nil), entries...)
	}
	return cloned
}

func makeHeaders(values map[string]string) http.Header {
	headers := make(http.Header, len(values))
	for name, value := range values {
		headers.Set(name, value)
	}
	return headers
}

func eventFilter(events []string) map[string]bool {
	if events == nil {
		return nil
	}
	filter := make(map[string]bool, len(events))
	for _, event := range events {
		filter[event] = true
	}
	return filter
}

// Disconnect removes sessionID and closes its current connection. It is idempotent and does
// not wait for the session goroutine; OnClose and OnDone report the asynchronous shutdown.
func (m *Manager) Disconnect(sessionID string) {
	m.mu.Lock()
	s := m.sessions[sessionID]
	if s != nil {
		delete(m.sessions, sessionID)
	}
	m.mu.Unlock()
	if s != nil {
		s.stop()
	}
}

// SessionCount returns the number of registered connecting or connected sessions.
func (m *Manager) SessionCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// Shutdown prevents new sessions, stops every current one and waits for their goroutines.
// The context bounds the wait. If it expires, shutdown continues in the background and a
// later call can wait on the same completion signal.
func (m *Manager) Shutdown(ctx context.Context) error {
	if ctx == nil {
		return errors.New("nil shutdown context")
	}
	m.mu.Lock()
	m.closed = true
	sessions := make([]*session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.sessions = make(map[string]*session)
	m.closeShutdownIfIdleLocked()
	m.mu.Unlock()

	for _, s := range sessions {
		s.stop()
	}
	select {
	case <-m.shutdownDone:
		return nil
	default:
	}
	select {
	case <-m.shutdownDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Manager) closeShutdownIfIdleLocked() {
	if m.closed && m.activeWorkers == 0 && !m.shutdownSignaled {
		close(m.shutdownDone)
		m.shutdownSignaled = true
	}
}

func (m *Manager) workerDone() {
	m.mu.Lock()
	m.activeWorkers--
	m.closeShutdownIfIdleLocked()
	m.mu.Unlock()
}

func (m *Manager) removeSession(s *session) {
	m.mu.Lock()
	if m.sessions[s.id] == s {
		delete(m.sessions, s.id)
	}
	m.mu.Unlock()
}

func (m *Manager) isStale(s *session) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.sessions[s.id]
	return ok && current != s
}

// Emit sends one event on a connected session. When msg.Ack is true, the result carries the
// acknowledgement id and the answer arrives through Callbacks.OnAck. Args remain raw JSON.
func (m *Manager) Emit(ctx context.Context, sessionID string, msg EmitMessage) EmitResult {
	if ctx == nil {
		return EmitResult{Error: "nil emit context"}
	}
	m.mu.Lock()
	s := m.sessions[sessionID]
	m.mu.Unlock()
	if s == nil {
		return EmitResult{Error: "Socket.IO is not connected"}
	}
	conn := s.currentConn()
	if conn == nil {
		return EmitResult{Error: "Socket.IO is not connected"}
	}

	eventName := msg.EventName
	if eventName == "" {
		eventName = "message"
	}
	ackID := 0
	if msg.Ack {
		ackID, _ = s.acks.Register(sessionID, eventName)
	}
	packet, err := BuildEventPacket(msg, ackID)
	if err != nil {
		if msg.Ack {
			s.acks.Cancel(sessionID, ackID)
		}
		return EmitResult{Error: s.redactor.text(err.Error())}
	}
	if err := s.writeText(ctx, conn, []byte(packet)); err != nil {
		if msg.Ack {
			s.acks.Cancel(sessionID, ackID)
		}
		return EmitResult{Error: s.redactor.text(err.Error())}
	}
	return EmitResult{OK: true, AckID: ackID}
}

func milliseconds(value int) (time.Duration, error) {
	if value <= 0 {
		return 0, nil
	}
	converted := time.Duration(value) * time.Millisecond
	if converted <= 0 || converted/time.Millisecond != time.Duration(value) {
		return 0, errors.New("millisecond value is too large")
	}
	return converted, nil
}

func messageSizeBytes(value int) (int64, error) {
	if value <= 0 {
		return 0, nil
	}
	if int64(value) > math.MaxInt64/(1<<20) {
		return 0, errors.New("megabyte value is too large")
	}
	return int64(value) * (1 << 20), nil
}
