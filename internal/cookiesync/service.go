package cookiesync

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type pairing struct {
	id          string
	browser     string
	extensionID string
	code        string
	requestedAt time.Time
	expiresAt   time.Time
	approved    bool
	denied      bool
}

// Service owns one loopback bridge and its sessions. Its lifetime is independent
// of an individual Wails request; Close is the owner-only final shutdown method.
type Service struct {
	store   Store
	cookies CookieStore
	version string
	emit    func(Status)
	now     func() time.Time

	lifetimeCtx    context.Context
	lifetimeCancel context.CancelFunc
	hydrationMu    sync.Mutex
	mu             sync.RWMutex

	server           *http.Server
	listener         net.Listener
	serveDone        chan struct{}
	runCancel        context.CancelFunc
	runCtx           context.Context
	running          bool
	closed           bool
	enabled          bool
	port             int
	token            string
	domains          []string
	workspaceID      string
	sessions         map[string]*bridgeSession
	pending          *pairing
	cooldownUntil    time.Time
	paired           bool
	browser          string
	extensionVersion string
	lastContactAt    time.Time
	lastSyncAt       time.Time
	lastSyncCount    int
	syncedTotal      int
	unreadable       []string
	log              []LogEntry
	seq              atomic.Uint64
	startErr         string
	hydrated         bool
}

// NewService constructs a bridge with local persistence and cookie adapters.
// Nil adapters provide an ephemeral bridge, which is useful for isolated tests.
func NewService(dependencies Dependencies) *Service {
	now := dependencies.Now
	if now == nil {
		now = time.Now
	}
	version := sanitizeLabel(dependencies.Version)
	if version == "" {
		version = "0.0.0"
	}
	lifetimeCtx, cancel := context.WithCancel(context.Background())
	return &Service{
		store:          dependencies.Store,
		cookies:        dependencies.Cookies,
		version:        version,
		emit:           dependencies.Emit,
		now:            now,
		lifetimeCtx:    lifetimeCtx,
		lifetimeCancel: cancel,
		port:           DefaultPort,
		domains:        make([]string, 0),
		unreadable:     make([]string, 0),
		log:            make([]LogEntry, 0),
		sessions:       make(map[string]*bridgeSession),
	}
}

// Status returns a snapshot of the bridge, hydrating local settings on first use.
func (s *Service) Status(ctx context.Context) Status {
	if s == nil {
		return Status{Error: "cookie sync is unavailable"}
	}
	if err := s.ensureHydrated(ctx); err != nil {
		status := s.status()
		status.Error = "cookie sync settings could not be loaded"
		return status
	}
	return s.status()
}

// Start opens the loopback HTTP and WebSocket bridge. The listener is always
// bound to 127.0.0.1, never to an interface supplied by the caller.
func (s *Service) Start(ctx context.Context, config Config) Status {
	if s == nil {
		return Status{Error: "cookie sync is unavailable"}
	}
	if err := s.ensureHydrated(ctx); err != nil {
		return s.operationError("cookie sync settings could not be loaded")
	}
	if s.isClosed() {
		return s.operationError("cookie sync is closed")
	}
	if err := s.stopRunning(ctx); err != nil {
		return s.operationError("the previous cookie sync bridge could not be closed")
	}

	port := config.Port
	if port <= 0 {
		port = DefaultPort
	}
	if port < 1024 || port > 65535 {
		s.mu.Lock()
		s.enabled = false
		s.startErr = fmt.Sprintf("port %d is out of range; use 1024-65535", port)
		s.mu.Unlock()
		return s.finishStart(ctx)
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		s.mu.Lock()
		s.enabled = true
		s.port = port
		s.startErr = listenError(err, port)
		s.mu.Unlock()
		return s.finishStart(ctx)
	}

	runCtx, runCancel := context.WithCancel(s.lifetimeCtx)
	serveDone := make(chan struct{})
	server := &http.Server{
		Handler:           http.HandlerFunc(s.handleHTTP),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       readTimeout,
		MaxHeaderBytes:    16 << 10,
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		runCancel()
		_ = listener.Close() // the service closed while the listener was being prepared
		return s.operationError("cookie sync is closed")
	}
	s.server = server
	s.listener = listener
	s.serveDone = serveDone
	s.runCancel = runCancel
	s.runCtx = runCtx
	s.running = true
	s.enabled = true
	s.port = listener.Addr().(*net.TCPAddr).Port
	s.domains = SyncableDomains(config.Domains)
	s.workspaceID = normalizeWorkspaceID(config.WorkspaceID)
	s.startErr = ""
	s.pending = nil
	s.browser = ""
	s.extensionVersion = ""
	s.lastContactAt = time.Time{}
	s.unreadable = make([]string, 0)
	s.mu.Unlock()

	go s.serve(server, listener, serveDone)
	return s.finishStart(ctx)
}

func (s *Service) finishStart(ctx context.Context) Status {
	if err := s.persistPreferences(ctx); err != nil {
		s.setOperationError("cookie sync settings could not be saved")
	}
	return s.status()
}

// Stop closes the listener and every live session but keeps the pairing token
// so an approved extension can reconnect after a restart.
func (s *Service) Stop(ctx context.Context) Status {
	if s == nil {
		return Status{}
	}
	stopErr := s.stopRunning(ctx)
	hydrateErr := s.ensureHydrated(ctx)
	s.mu.Lock()
	s.enabled = false
	s.startErr = ""
	s.lastSyncCount = 0
	s.log = make([]LogEntry, 0)
	s.mu.Unlock()
	persistErr := s.persistPreferences(ctx)
	switch {
	case stopErr != nil:
		s.setOperationError("the cookie sync bridge could not be closed cleanly")
	case hydrateErr != nil:
		s.setOperationError("cookie sync settings could not be loaded")
	case persistErr != nil:
		s.setOperationError("cookie sync settings could not be saved")
	}
	return s.status()
}

// Close permanently releases the service goroutines and listener. A closed
// Service cannot be restarted; create a new one for a new desktop session.
func (s *Service) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	stopErr := s.stopRunning(ctx)
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		s.enabled = false
		s.lifetimeCancel()
	}
	s.mu.Unlock()
	return stopErr
}

// SetDomains replaces the allowlist and pushes it to connected extensions.
func (s *Service) SetDomains(ctx context.Context, domains []string) Status {
	if s == nil {
		return Status{Error: "cookie sync is unavailable"}
	}
	if err := s.ensureHydrated(ctx); err != nil {
		return s.operationError("cookie sync settings could not be loaded")
	}
	accepted := SyncableDomains(domains)
	rejected := make([]string, 0)
	for _, domain := range NormalizeDomains(domains) {
		if !IsSyncableDomain(domain) {
			rejected = append(rejected, domain)
		}
	}

	s.mu.Lock()
	s.domains = accepted
	s.startErr = ""
	if len(rejected) > 0 {
		s.startErr = fmt.Sprintf("%s cannot hold cookies of its own; list a domain below it, like app.%s", strings.Join(rejected, ", "), rejected[0])
	}
	status := s.statusLocked()
	s.mu.Unlock()
	if err := s.persistPreferences(ctx); err != nil {
		s.setOperationError("cookie sync settings could not be saved")
		status = s.status()
	}
	s.broadcastDomains()
	return status
}

// SetWorkspace selects the workspace used by subsequent snapshot and change
// messages. Existing sockets intentionally follow the new selection.
func (s *Service) SetWorkspace(workspaceID string) Status {
	if s == nil {
		return Status{}
	}
	s.mu.Lock()
	s.workspaceID = normalizeWorkspaceID(workspaceID)
	status := s.statusLocked()
	s.mu.Unlock()
	return status
}

func (s *Service) isClosed() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.closed
}

func (s *Service) status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.statusLocked()
}

func (s *Service) statusLocked() Status {
	now := s.now()
	status := Status{
		Enabled:          s.enabled,
		Running:          s.running,
		Port:             s.port,
		Domains:          cloneStrings(s.domains),
		Paired:           s.paired,
		Connected:        len(s.sessions) > 0,
		Browser:          s.browser,
		ExtensionVersion: s.extensionVersion,
		Unreadable:       cloneStrings(s.unreadable),
		LastSyncCount:    s.lastSyncCount,
		SyncedTotal:      s.syncedTotal,
		Log:              append([]LogEntry{}, s.log...),
		Error:            s.startErr,
	}
	if s.running {
		status.URL = fmt.Sprintf("http://127.0.0.1:%d", s.port)
		status.PairingCode = FormatPairingCode(s.port, s.token)
	}
	if !s.lastContactAt.IsZero() {
		status.LastContactAt = s.lastContactAt.UnixMilli()
	}
	if !s.lastSyncAt.IsZero() {
		status.LastSyncAt = s.lastSyncAt.UnixMilli()
	}
	if s.pending != nil && !s.pending.approved && !s.pending.denied && now.Before(s.pending.expiresAt) {
		status.Pending = PairRequest{
			ID:          s.pending.id,
			Browser:     s.pending.browser,
			ExtensionID: s.pending.extensionID,
			Code:        s.pending.code,
			RequestedAt: s.pending.requestedAt.UnixMilli(),
			ExpiresAt:   s.pending.expiresAt.UnixMilli(),
		}
	}
	secrets := s.sensitiveValuesLocked()
	status.Browser = redactText(status.Browser, secrets...)
	status.ExtensionVersion = redactText(status.ExtensionVersion, secrets...)
	status.Error = redactText(status.Error, secrets...)
	status.Pending.Browser = redactText(status.Pending.Browser, secrets...)
	status.Pending.ExtensionID = redactText(status.Pending.ExtensionID, secrets...)
	for index := range status.Unreadable {
		status.Unreadable[index] = redactText(status.Unreadable[index], secrets...)
	}
	for index := range status.Log {
		status.Log[index].Browser = redactText(status.Log[index].Browser, secrets...)
		status.Log[index].Domain = redactText(status.Log[index].Domain, secrets...)
		status.Log[index].Message = redactText(status.Log[index].Message, secrets...)
	}
	return status
}

// FormatPairingCode returns the manual pairing representation shown by adOmnia.
func FormatPairingCode(port int, token string) string {
	if token == "" || port <= 0 || port > 65535 {
		return ""
	}
	return fmt.Sprintf("adomnia-%d-%s", port, token)
}

func (s *Service) ensureHydrated(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	s.hydrationMu.Lock()
	defer s.hydrationMu.Unlock()
	s.mu.RLock()
	hydrated := s.hydrated
	s.mu.RUnlock()
	if hydrated {
		return nil
	}

	preferences := Preferences{}
	token := ""
	if s.store != nil {
		loaded, err := s.store.LoadPreferences(ctx)
		if err != nil {
			return err
		}
		preferences = loaded
		token, err = s.store.LoadToken(ctx)
		if err != nil {
			return err
		}
	}
	token = strings.TrimSpace(token)
	if token == "" {
		var err error
		token, err = newToken()
		if err != nil {
			return err
		}
	}
	if s.store != nil {
		if err := s.store.SaveToken(ctx, token); err != nil {
			return err
		}
	}

	s.mu.Lock()
	s.enabled = preferences.Enabled
	if preferences.Port > 0 {
		s.port = preferences.Port
	}
	s.domains = SyncableDomains(preferences.Domains)
	s.token = token
	s.hydrated = true
	s.mu.Unlock()
	if err := s.persistPreferences(ctx); err != nil {
		s.setOperationError("cookie sync settings could not be saved")
	}
	return nil
}

func (s *Service) persistPreferences(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	s.mu.RLock()
	preferences := Preferences{Enabled: s.enabled, Port: s.port, Domains: cloneStrings(s.domains)}
	s.mu.RUnlock()
	return s.store.SavePreferences(ctx, preferences)
}

func (s *Service) persistToken(ctx context.Context, token string) error {
	if s.store == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	return s.store.SaveToken(ctx, token)
}

func (s *Service) operationError(message string) Status {
	s.setOperationError(message)
	return s.status()
}

func (s *Service) setOperationError(message string) {
	s.mu.Lock()
	s.startErr = message
	s.mu.Unlock()
}

func (s *Service) serve(server *http.Server, listener net.Listener, done chan struct{}) {
	defer close(done)
	err := server.Serve(listener)
	if err == nil || errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
		return
	}
	s.mu.Lock()
	if s.server == server {
		s.running = false
		s.startErr = listenError(err, s.port)
	}
	s.mu.Unlock()
	s.publish()
}

func (s *Service) stopRunning(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	server := s.server
	listener := s.listener
	done := s.serveDone
	cancel := s.runCancel
	sessions := make([]*bridgeSession, 0, len(s.sessions))
	for _, session := range s.sessions {
		sessions = append(sessions, session)
	}
	s.server = nil
	s.listener = nil
	s.serveDone = nil
	s.runCancel = nil
	s.runCtx = nil
	s.sessions = make(map[string]*bridgeSession)
	s.pending = nil
	s.running = false
	s.browser = ""
	s.extensionVersion = ""
	s.lastContactAt = time.Time{}
	s.unreadable = make([]string, 0)
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	for _, session := range sessions {
		session.closeWith(websocket.CloseGoingAway, "adOmnia is closing the bridge")
	}
	shutdownCtx := ctx
	cancelShutdown := func() {}
	if _, hasDeadline := shutdownCtx.Deadline(); !hasDeadline {
		shutdownCtx, cancelShutdown = context.WithTimeout(shutdownCtx, shutdownTimeout)
	}
	defer cancelShutdown()
	var result error
	if server != nil {
		if err := server.Shutdown(shutdownCtx); err != nil {
			result = err
			_ = server.Close() // Shutdown failed; close the listener and active HTTP connections
		}
	}
	if listener != nil {
		_ = listener.Close() // Shutdown does not necessarily close a listener after a hijacked socket
	}
	if done != nil {
		select {
		case <-done:
		case <-shutdownCtx.Done():
			if result == nil {
				result = shutdownCtx.Err()
			}
		}
	}
	for _, session := range sessions {
		if err := session.wait(shutdownCtx); err != nil && result == nil {
			result = err
		}
	}
	return result
}

func (s *Service) publish() {
	if s == nil || s.emit == nil {
		return
	}
	s.emit(s.status())
}

func (s *Service) record(entry LogEntry, secrets ...string) {
	entry.ID = fmt.Sprintf("cookie-sync-%d", s.seq.Add(1))
	s.mu.Lock()
	allSecrets := append(secrets, s.sensitiveValuesLocked()...)
	entry.Browser = redactText(entry.Browser, allSecrets...)
	entry.Domain = redactText(entry.Domain, allSecrets...)
	entry.Message = redactText(entry.Message, allSecrets...)
	s.log = append(s.log, entry)
	if len(s.log) > maxLogEntries {
		s.log = s.log[len(s.log)-maxLogEntries:]
	}
	s.mu.Unlock()
}

func (s *Service) sensitiveValuesLocked() []string {
	values := make([]string, 0, 3)
	if s.token != "" {
		values = append(values, s.token)
	}
	if s.pending != nil {
		if s.pending.id != "" {
			values = append(values, s.pending.id)
		}
		if s.pending.code != "" {
			values = append(values, s.pending.code)
		}
	}
	return values
}

func (s *Service) authorizedToken(provided string) bool {
	s.mu.RLock()
	token := s.token
	running := s.running
	s.mu.RUnlock()
	return running && constantTimeEqual(provided, token)
}

func constantTimeEqual(provided, expected string) bool {
	if provided == "" || expected == "" {
		return false
	}
	providedHash := sha256.Sum256([]byte(provided))
	expectedHash := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(providedHash[:], expectedHash[:]) == 1
}

func newToken() (string, error) {
	buffer := make([]byte, tokenBytes)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("generate pairing token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}

func newRequestID() (string, error) {
	buffer := make([]byte, requestIDBytes)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("generate pairing request id: %w", err)
	}
	return "pair-" + base64.RawURLEncoding.EncodeToString(buffer), nil
}

func newApprovalCode() (string, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", fmt.Errorf("generate pairing approval code: %w", err)
	}
	return fmt.Sprintf("%06d", value.Int64()), nil
}

func redactText(value string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			value = strings.ReplaceAll(value, secret, "***redacted***")
		}
	}
	return value
}

func listenError(err error, port int) string {
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "address already in use"), strings.Contains(message, "only one usage of each socket address"):
		return fmt.Sprintf("port %d is already in use; pick another one", port)
	case strings.Contains(message, "permission denied"), strings.Contains(message, "access permissions"):
		return fmt.Sprintf("port %d needs elevated permissions; pick one above 1024", port)
	default:
		return fmt.Sprintf("could not listen on loopback port %d", port)
	}
}
