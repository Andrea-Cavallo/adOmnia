// Package ws implements adOmnia's WebSocket client sessions.
package ws

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httputil"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/gorilla/websocket"
)

// ── Types ────────────────────────────────────────────────────────────────────

const (
	maxWSSessions        = 20
	wsSessionIdleTimeout = 5 * time.Minute
	// maxWSMessageBytes caps one inbound WS message (also bounds permessage-deflate
	// expansion, which gorilla applies before the limit check on the read side).
	maxWSMessageBytes = 16 << 20
)

type WSEvent struct {
	Type      string `json:"type"`      // message | ping | pong | close | error
	Direction string `json:"direction"` // inbound | outbound | system
	Content   string `json:"content"`
	Timestamp int64  `json:"timestamp"`
	Binary    bool   `json:"binary,omitzero"` // true when payload is base64-encoded binary
}

type WSSession struct {
	id         string
	conn       *websocket.Conn
	graphql    *graphqlWSClient // nil for raw WebSocket sessions; set before the session is published
	mu         sync.Mutex
	clients    []chan WSEvent
	clientsMu  sync.Mutex
	done       chan struct{}
	closeOnce  sync.Once
	createdAt  int64        // UnixNano — immutable after creation
	lastActive atomic.Int64 // UnixNano — updated on any I/O
}

type WSConnectRequest struct {
	URL          string            `json:"url"`
	Headers      map[string]string `json:"headers"`
	Subprotocols []string          `json:"subprotocols,omitempty"`
	// GraphQL is additive: nil keeps the session a raw WebSocket. When set, the
	// operation must be a subscription and the session speaks graphql-transport-ws
	// or legacy graphql-ws.
	GraphQL *WSGraphQLRequest `json:"graphql,omitempty"`
	Auth    struct {
		Type     string `json:"type"` // none | bearer | basic
		Token    string `json:"token"`
		Username string `json:"username"`
		Password string `json:"password"`
	} `json:"auth"`
}

// WSGraphQLRequest carries one GraphQL subscription on a connect request.
type WSGraphQLRequest struct {
	Operation         string `json:"operation"`
	Variables         string `json:"variables,omitempty"`         // JSON object with the operation variables
	OperationName     string `json:"operationName,omitempty"`     // selects the operation in a multi-operation document
	ConnectionPayload string `json:"connectionPayload,omitempty"` // JSON object sent as the connection_init payload
}

type WSSendRequest struct {
	SessionID   string `json:"sessionId"`
	Content     string `json:"content"`
	MessageType string `json:"messageType,omitempty"` // "text" | "binary" (base64 payload)
}

type WSPingRequest struct {
	SessionID string `json:"sessionId"`
}

type WSDisconnectRequest struct {
	SessionID string `json:"sessionId"`
}

// ── State ────────────────────────────────────────────────────────────────────

var wsSessions sync.Map // sessionId → *WSSession

// ── Helpers ──────────────────────────────────────────────────────────────────

func wsNewSessionID() string {
	b := make([]byte, 12)
	rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)
}

func (s *WSSession) touch() {
	s.lastActive.Store(time.Now().UnixNano())
}

func wsSessionCount() int {
	n := 0
	wsSessions.Range(func(_, _ any) bool { n++; return true })
	return n
}

func wsBasicAuth(username, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
}

func (s *WSSession) broadcast(ev WSEvent) {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	for _, ch := range s.clients {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (s *WSSession) addClient(ch chan WSEvent) {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	s.clients = append(s.clients, ch)
}

func (s *WSSession) removeClient(ch chan WSEvent) {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	next := s.clients[:0]
	for _, c := range s.clients {
		if c != ch {
			next = append(next, c)
		}
	}
	s.clients = next
}

func (s *WSSession) closeConn() {
	s.closeOnce.Do(func() {
		// GraphQL sessions say goodbye at the protocol layer before the close
		// frame: complete (graphql-transport-ws) or stop + connection_terminate
		// (legacy graphql-ws). stop writes under s.mu itself, so it runs before
		// the lock below is taken.
		if s.graphql != nil {
			s.graphql.stop()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.conn == nil {
			return
		}
		_ = s.conn.WriteMessage(websocket.CloseMessage, // best-effort goodbye
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
		_ = s.conn.Close()
	})
}

// ── Session management ───────────────────────────────────────────────────────

var wsReaperOnce sync.Once

func ensureWSReaper() {
	wsReaperOnce.Do(func() {
		go wsSessionReaper()
	})
}

func wsSessionReaper() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now().UnixNano()
		wsSessions.Range(func(key, value any) bool {
			sess := value.(*WSSession)
			last := sess.lastActive.Load()
			if now-last > int64(wsSessionIdleTimeout) {
				log.Printf("[ws] reaping idle session %s (idle %v)", sess.id, time.Duration(now-last))
				sess.closeConn()
			}
			return true
		})
	}
}

// WsShutdown closes every active WebSocket session. Safe to call multiple times.
func WsShutdown() {
	wsSessions.Range(func(key, value any) bool {
		sess := value.(*WSSession)
		sess.closeConn()
		return true
	})
}

// ── Read pump ────────────────────────────────────────────────────────────────

func wsReadPump(sess *WSSession) {
	terminal := false // a GraphQL completion already broadcast its own close event
	defer func() {
		wsSessions.Delete(sess.id)
		if sess.graphql != nil {
			sess.graphql.close()
		}
		if !terminal {
			sess.broadcast(WSEvent{
				Type:      "close",
				Direction: "system",
				Content:   "connection closed",
				Timestamp: time.Now().UnixMilli(),
			})
		}
		close(sess.done)
	}()

	for {
		mt, data, err := sess.conn.ReadMessage()
		if err != nil {
			if sess.graphql != nil && sess.graphql.ackTimedOut() {
				sess.broadcast(WSEvent{
					Type:      "error",
					Direction: "system",
					Content:   "the server did not acknowledge the graphql connection within " + sess.graphql.ackTimeout.String() + "; check the url and the connection payload",
					Timestamp: time.Now().UnixMilli(),
				})
				return
			}
			if !websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				sess.broadcast(WSEvent{
					Type:      "error",
					Direction: "system",
					Content:   readError(err),
					Timestamp: time.Now().UnixMilli(),
				})
			}
			return
		}
		sess.touch()
		if mt == websocket.TextMessage && sess.graphql != nil {
			result := sess.graphql.receive(data)
			if !result.done {
				continue
			}
			if result.failed {
				sess.broadcast(WSEvent{
					Type:      "error",
					Direction: "system",
					Content:   result.message,
					Timestamp: time.Now().UnixMilli(),
				})
			} else {
				terminal = true
				sess.broadcast(WSEvent{
					Type:      "close",
					Direction: "system",
					Content:   result.message,
					Timestamp: time.Now().UnixMilli(),
				})
			}
			sess.closeConn()
			return
		}
		// Control frames (ping/pong/close) are handled inside ReadMessage.
		isBinary := mt == websocket.BinaryMessage
		content := string(data)
		if isBinary {
			content = base64.StdEncoding.EncodeToString(data)
		}
		sess.broadcast(WSEvent{
			Type:      "message",
			Direction: "inbound",
			Content:   content,
			Timestamp: time.Now().UnixMilli(),
			Binary:    isBinary,
		})
	}
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func wsConnectHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req WSConnectRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid request", http.StatusBadRequest)
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	if req.URL == "" {
		httputil.JSONError(w, "url required", http.StatusBadRequest)
		return
	}
	if parsed, err := url.Parse(req.URL); err != nil || (parsed.Scheme != "ws" && parsed.Scheme != "wss") {
		httputil.JSONError(w, "invalid url: ws:// or wss:// required", http.StatusBadRequest)
		return
	}

	if wsSessionCount() >= maxWSSessions {
		httputil.JSONError(w, "max WebSocket sessions reached", http.StatusTooManyRequests)
		return
	}

	headers := http.Header{}
	for k, v := range req.Headers {
		if k != "" {
			headers.Set(k, v)
		}
	}
	switch req.Auth.Type {
	case "bearer":
		headers.Set("Authorization", "Bearer "+req.Auth.Token)
	case "basic":
		headers.Set("Authorization", wsBasicAuth(req.Auth.Username, req.Auth.Password))
	}

	plan, err := planGraphQLConnect(req.GraphQL, headers, req.Subprotocols)
	if err != nil {
		httputil.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	subprotocols := req.Subprotocols
	if plan != nil {
		subprotocols = plan.subprotocols
	}

	dialer, err := wsDialer(subprotocols)
	if err != nil {
		httputil.JSONError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	conn, response, err := dialer.Dial(req.URL, headers)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_ = jsonutil.MarshalWrite(w, map[string]string{"error": handshakeError(err, response)})
		return
	}
	// A malicious server must not exhaust the app process with one huge (or
	// decompression-bomb) message: cap every read.
	conn.SetReadLimit(maxWSMessageBytes)

	now := time.Now().UnixNano()
	sessionID := wsNewSessionID()
	sess := &WSSession{
		id:        sessionID,
		conn:      conn,
		done:      make(chan struct{}),
		createdAt: now,
	}
	sess.lastActive.Store(now)
	if plan != nil {
		sess.graphql = plan.newClient(conn, &sess.mu, conn.Subprotocol(), sess.broadcast)
		// connection_init goes out before the session is published: a write
		// failure fails the connect instead of leaking a half-open session.
		if err := sess.graphql.start(graphqlAckTimeout); err != nil {
			sess.closeConn()
			httputil.JSONError(w, "could not start the graphql connection: "+err.Error(), http.StatusBadGateway)
			return
		}
	}
	wsSessions.Store(sessionID, sess)
	ensureWSReaper()
	go wsReadPump(sess)

	w.Header().Set("Content-Type", "application/json")
	_ = jsonutil.MarshalWrite(w, map[string]string{"sessionId": sessionID})
}

func wsStreamHandler(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("sessionId")
	val, ok := wsSessions.Load(sessionID)
	if !ok {
		httputil.JSONError(w, "session not found", http.StatusNotFound)
		return
	}
	sess := val.(*WSSession)

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	ch := make(chan WSEvent, 64)
	sess.addClient(ch)
	defer sess.removeClient(ch)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// Send the response headers now: EventSource fires onopen, and a caller
	// that waits for the response knows frames can no longer be missed.
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	writeEvent := func(ev WSEvent) {
		data, _ := jsonutil.Marshal(ev)
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-sess.done:
			// The pump broadcasts its terminal event before closing done:
			// drain what is still queued so the select above never drops it.
			for {
				select {
				case ev := <-ch:
					writeEvent(ev)
				default:
					return
				}
			}
		case ev := <-ch:
			writeEvent(ev)
		}
	}
}

func wsSendHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req WSSendRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid request", http.StatusBadRequest)
		return
	}
	val, ok := wsSessions.Load(req.SessionID)
	if !ok {
		httputil.JSONError(w, "session not found", http.StatusNotFound)
		return
	}
	sess := val.(*WSSession)

	msgType := websocket.TextMessage
	payload := []byte(req.Content)
	isBinary := req.MessageType == "binary"
	if isBinary {
		decoded, decErr := base64.StdEncoding.DecodeString(req.Content)
		if decErr != nil {
			httputil.JSONError(w, "invalid base64 payload: "+decErr.Error(), http.StatusBadRequest)
			return
		}
		msgType = websocket.BinaryMessage
		payload = decoded
	}

	sess.mu.Lock()
	err := sess.conn.WriteMessage(msgType, payload)
	sess.mu.Unlock()
	if err != nil {
		httputil.JSONError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	sess.touch()
	sess.broadcast(WSEvent{
		Type:      "message",
		Direction: "outbound",
		Content:   req.Content,
		Timestamp: time.Now().UnixMilli(),
		Binary:    isBinary,
	})
	w.Header().Set("Content-Type", "application/json")
	_ = jsonutil.MarshalWrite(w, map[string]bool{"ok": true})
}

func wsPingHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req WSPingRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid request", http.StatusBadRequest)
		return
	}
	val, ok := wsSessions.Load(req.SessionID)
	if !ok {
		httputil.JSONError(w, "session not found", http.StatusNotFound)
		return
	}
	sess := val.(*WSSession)
	sess.mu.Lock()
	err := sess.conn.WriteMessage(websocket.PingMessage, []byte("ping"))
	sess.mu.Unlock()
	if err != nil {
		httputil.JSONError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	sess.touch()
	sess.broadcast(WSEvent{
		Type:      "ping",
		Direction: "outbound",
		Content:   "ping",
		Timestamp: time.Now().UnixMilli(),
	})
	w.Header().Set("Content-Type", "application/json")
	_ = jsonutil.MarshalWrite(w, map[string]bool{"ok": true})
}

func wsDisconnectHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req WSDisconnectRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid request", http.StatusBadRequest)
		return
	}
	val, ok := wsSessions.Load(req.SessionID)
	if ok {
		sess := val.(*WSSession)
		sess.closeConn()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = jsonutil.MarshalWrite(w, map[string]bool{"ok": true})
}

// RegisterHandlers registers WebSocket client sidecar endpoints.
func RegisterHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/ws/connect", wsConnectHandler)
	mux.HandleFunc("/ws/disconnect", wsDisconnectHandler)
	mux.HandleFunc("/ws/send", wsSendHandler)
	mux.HandleFunc("/ws/ping", wsPingHandler)
	mux.HandleFunc("/ws/stream", wsStreamHandler)
}
