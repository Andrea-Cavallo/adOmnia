package socketio

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"

	jsonv2 "encoding/json/v2"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

// maxRequestBodyBytes caps one connect, disconnect or emit body. The sidecar's security
// wrapper applies its own larger cap outside this package; this bound keeps a single handler
// from reading an unbounded body on its own.
const maxRequestBodyBytes = 1 << 20

// Server owns a Manager and exposes it over the sidecar HTTP surface: POST /socketio/connect,
// POST /socketio/disconnect, POST /socketio/emit and the GET /socketio/stream SSE feed.
// Create one with NewServer, mount it with RegisterHandlers and call Shutdown from the owner,
// not from a request handler. A Server must not be copied.
type Server struct {
	manager *Manager
	ctx     context.Context
	cancel  context.CancelFunc

	mu         sync.Mutex
	clients    map[string]*client
	closed     bool
	maxClients int
}

// NewServer returns a Server running a Manager with the given config. The server lifetime
// context derives from context.Background because the Server is a goroutine owner: every
// session it connects lives until its disconnect or Shutdown, never until the HTTP request
// that created it returns. Finished sessions stay tracked so a stream that attaches late
// still drains their terminal events; maxClients bounds how many can linger.
func NewServer(config Config) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	manager := NewManager(config)
	return &Server{
		manager:    manager,
		ctx:        ctx,
		cancel:     cancel,
		clients:    make(map[string]*client),
		maxClients: manager.config.MaxSessions * 4,
	}
}

// RegisterHandlers mounts the server endpoints on mux. Authentication, origin checks and the
// outer body cap stay with the sidecar's security wrapper.
func (s *Server) RegisterHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/socketio/connect", s.handleConnect)
	mux.HandleFunc("/socketio/disconnect", s.handleDisconnect)
	mux.HandleFunc("/socketio/emit", s.handleEmit)
	mux.HandleFunc("/socketio/stream", s.handleStream)
}

// Shutdown rejects new connections, ends the server lifetime context and stops every session,
// waiting for their goroutines until ctx expires. Attached streams drain their queued events
// and end when each session's terminal signal arrives. It is safe to call more than once.
func (s *Server) Shutdown(ctx context.Context) error {
	if ctx == nil {
		return errors.New("nil shutdown context")
	}
	s.mu.Lock()
	alreadyClosed := s.closed
	s.closed = true
	s.mu.Unlock()
	if !alreadyClosed {
		s.cancel()
	}
	return s.manager.Shutdown(ctx)
}

// handleConnect answers POST /socketio/connect with a generated session id. The session runs
// on the server lifetime context, so it survives the HTTP request that created it; handshake
// outcomes arrive asynchronously as stream events, not in this response.
func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "POST required"})
		return
	}
	var request ConnectRequest
	if err := decodeRequest(w, r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	sessionID, err := s.freshSessionID()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: err.Error()})
		return
	}
	redactor := newSecretRedactor(request)
	if baseURL, err := BuildBaseURL(request.URL); err == nil {
		// Mirror the secrets the manager adds once it normalizes the URL.
		redactor.addURL(baseURL)
	}
	c := newClient(sessionID, redactor)
	if err := s.manager.Connect(s.ctx, sessionID, request, c.callbacks()); err != nil {
		writeJSON(w, connectErrorStatus(err), errorResponse{Error: redactor.text(err.Error())})
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		s.manager.Disconnect(sessionID)
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "Socket.IO server is shut down"})
		return
	}
	if len(s.clients) >= s.maxClients && !s.evictTerminatedLocked() {
		s.mu.Unlock()
		s.manager.Disconnect(sessionID)
		writeJSON(w, http.StatusTooManyRequests, errorResponse{Error: "too many tracked sessions; disconnect finished ones first"})
		return
	}
	s.clients[sessionID] = c
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, connectResponse{SessionID: sessionID})
}

// handleDisconnect answers POST /socketio/disconnect. It is idempotent like a delete:
// disconnecting a session the server does not track is a no-op, so a frontend can always
// call it safely. The session's stream drains its remaining events and ends on its own.
func (s *Server) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "POST required"})
		return
	}
	var request disconnectRequest
	if err := decodeRequest(w, r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	if request.SessionID == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "sessionId is required"})
		return
	}
	s.mu.Lock()
	c := s.clients[request.SessionID]
	if c != nil {
		delete(s.clients, request.SessionID)
	}
	s.mu.Unlock()
	if c != nil {
		s.manager.Disconnect(request.SessionID)
	}
	writeJSON(w, http.StatusOK, okResponse{OK: true})
}

// handleEmit answers POST /socketio/emit with the manager's EmitResult JSON shape. The write
// is bounded by the manager's write timeout; the request context aborts it when the caller
// goes away mid-write.
func (s *Server) handleEmit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "POST required"})
		return
	}
	var request emitRequest
	if err := decodeRequest(w, r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
		return
	}
	if request.SessionID == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "sessionId is required"})
		return
	}
	s.mu.Lock()
	_, tracked := s.clients[request.SessionID]
	s.mu.Unlock()
	if !tracked {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "unknown session"})
		return
	}
	result := s.manager.Emit(r.Context(), request.SessionID, request.EmitMessage)
	writeJSON(w, http.StatusOK, result)
}

// connectErrorStatus maps a manager connect failure to an HTTP status: request validation
// errors are client errors, a full or closed manager is a server-side condition.
func connectErrorStatus(err error) int {
	switch {
	case errors.Is(err, ErrSessionLimit):
		return http.StatusTooManyRequests
	case errors.Is(err, ErrManagerClosed):
		return http.StatusServiceUnavailable
	default:
		return http.StatusBadRequest
	}
}

// freshSessionID returns a cryptographic random id that no tracked client holds. With 256
// random bits a collision is practically impossible; the bound exists to fail loudly instead
// of looping forever if the random source ever misbehaves.
func (s *Server) freshSessionID() (string, error) {
	for range 8 {
		id, err := newSessionID()
		if err != nil {
			return "", err
		}
		s.mu.Lock()
		_, taken := s.clients[id]
		s.mu.Unlock()
		if !taken {
			return id, nil
		}
	}
	return "", errors.New("could not allocate a unique session id")
}

// newSessionID returns 32 random bytes as hex, the same shape as the sidecar token.
func newSessionID() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generating session id: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

// removeClient drops c from the tracked set when it is still the registered one.
func (s *Server) removeClient(sessionID string, c *client) {
	s.mu.Lock()
	if s.clients[sessionID] == c {
		delete(s.clients, sessionID)
	}
	s.mu.Unlock()
}

// evictTerminatedLocked removes one finished client to free a tracked slot and reports
// whether it freed one. s.mu must be held.
func (s *Server) evictTerminatedLocked() bool {
	for id, c := range s.clients {
		if c.terminated() {
			delete(s.clients, id)
			return true
		}
	}
	return false
}

// connectResponse is the POST /socketio/connect success body.
type connectResponse struct {
	SessionID string `json:"sessionId"`
}

// disconnectRequest is the POST /socketio/disconnect body.
type disconnectRequest struct {
	SessionID string `json:"sessionId"`
}

// emitRequest is the POST /socketio/emit body: the target session plus the existing
// EmitMessage shape, so the event JSON stays identical to the manager contract.
type emitRequest struct {
	SessionID string `json:"sessionId"`
	EmitMessage
}

// errorResponse is the JSON body every endpoint returns for a rejected request.
type errorResponse struct {
	Error string `json:"error"`
}

// okResponse is the POST /socketio/disconnect success body.
type okResponse struct {
	OK bool `json:"ok"`
}

// decodeRequest reads one JSON body capped at maxRequestBodyBytes into target.
func decodeRequest(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return fmt.Errorf("reading request body: %w", err)
	}
	if err := jsonv2.Unmarshal(body, target); err != nil {
		return fmt.Errorf("decoding request body: %w", err)
	}
	return nil
}

// writeJSON writes value as the JSON response body with the given status.
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The response has started; a write error only means the client went away.
	_ = jsonutil.MarshalWrite(w, value)
}
