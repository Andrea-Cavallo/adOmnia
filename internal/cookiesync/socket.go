package cookiesync

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/gorilla/websocket"
)

type wireCookie struct {
	Name           string  `json:"name"`
	Value          string  `json:"value"`
	Domain         string  `json:"domain"`
	Path           string  `json:"path"`
	Secure         bool    `json:"secure"`
	HTTPOnly       bool    `json:"httpOnly"`
	SameSite       string  `json:"sameSite"`
	HostOnly       bool    `json:"hostOnly"`
	Session        bool    `json:"session"`
	ExpiresAt      int64   `json:"expiresAt"`
	ExpirationDate float64 `json:"expirationDate"`
}

type wireMessage struct {
	Type    string       `json:"type"`
	Browser string       `json:"browser"`
	Domains []string     `json:"domains"`
	Cookies []wireCookie `json:"cookies"`
	Cookie  wireCookie   `json:"cookie"`
	Removed bool         `json:"removed"`
	Cause   string       `json:"cause"`
}

type bridgeSession struct {
	id      string
	browser string
	conn    *websocket.Conn
	ctx     context.Context

	writeMu     sync.Mutex
	closeOnce   sync.Once
	done        chan struct{}
	pingDone    chan struct{}
	handlerDone chan struct{}
}

func newBridgeSession(id, browser string, conn *websocket.Conn, ctx context.Context) *bridgeSession {
	if ctx == nil {
		ctx = context.Background()
	}
	return &bridgeSession{
		id:          id,
		browser:     browser,
		conn:        conn,
		ctx:         ctx,
		done:        make(chan struct{}),
		pingDone:    make(chan struct{}),
		handlerDone: make(chan struct{}),
	}
}

func (s *bridgeSession) send(message any) error {
	payload, err := jsonutil.Marshal(message)
	if err != nil {
		return fmt.Errorf("encode socket message: %w", err)
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	select {
	case <-s.done:
		return net.ErrClosed
	default:
	}
	if err := s.conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return err
	}
	return s.conn.WriteMessage(websocket.TextMessage, payload)
}

func (s *bridgeSession) ping() error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	select {
	case <-s.done:
		return net.ErrClosed
	default:
	}
	return s.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout))
}

func writeCloseBestEffort(conn *websocket.Conn, code int, reason string) {
	// The TCP close still runs if the peer disappeared.
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, reason), time.Now().Add(writeTimeout))
}

func (s *bridgeSession) closeWith(code int, reason string) {
	s.closeOnce.Do(func() {
		close(s.done)
		s.writeMu.Lock()
		writeCloseBestEffort(s.conn, code, reason)
		s.writeMu.Unlock()
		_ = s.conn.Close() // the peer may already have closed the TCP connection
	})
}

func (s *bridgeSession) wait(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, done := range []chan struct{}{s.handlerDone, s.pingDone} {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (s *Service) handleSocket(w http.ResponseWriter, r *http.Request) {
	providedToken := strings.TrimSpace(r.URL.Query().Get("token"))
	if providedToken == "" {
		providedToken = strings.TrimSpace(r.Header.Get("X-adOmnia-Cookie-Sync"))
	}
	if !s.authorizedToken(providedToken) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "pairing token does not match"})
		return
	}
	upgrader := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin: func(request *http.Request) bool {
			return extensionOrigin(strings.TrimSpace(request.Header.Get("Origin")))
		},
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	browser := sanitizeLabel(r.URL.Query().Get("browser"))
	if browser == "" {
		browser = "A browser"
	}
	extensionVersion := sanitizeLabel(r.URL.Query().Get("version"))

	s.mu.Lock()
	if !s.running || s.closed || s.runCtx == nil {
		s.mu.Unlock()
		writeCloseBestEffort(conn, websocket.CloseGoingAway, "adOmnia is closing the bridge")
		_ = conn.Close() // the bridge stopped between authentication and upgrade
		return
	}
	if !constantTimeEqual(providedToken, s.token) {
		s.mu.Unlock()
		writeCloseBestEffort(conn, websocket.ClosePolicyViolation, "adOmnia disconnected this browser")
		_ = conn.Close() // revocation won the race with the upgraded socket
		return
	}
	if len(s.sessions) >= maxSessions {
		s.mu.Unlock()
		writeCloseBestEffort(conn, websocket.CloseTryAgainLater, "too many connected browsers")
		_ = conn.Close() // the session limit is enforced before tracking the socket
		return
	}
	session := newBridgeSession(fmt.Sprintf("cookie-sync-session-%d", s.seq.Add(1)), browser, conn, s.runCtx)
	s.sessions[session.id] = session
	s.paired = true
	s.browser = browser
	s.extensionVersion = extensionVersion
	s.lastContactAt = s.now()
	domains := cloneStrings(s.domains)
	s.mu.Unlock()

	conn.SetReadLimit(MaxMessageBytes)
	go s.pingSession(session)
	defer s.finishSession(session)
	if err := conn.SetReadDeadline(time.Now().Add(readTimeout)); err != nil {
		return
	}
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(readTimeout))
	})

	if err := session.send(map[string]any{
		"type":    "hello",
		"app":     "adomnia",
		"version": s.version,
		"domains": domains,
	}); err != nil {
		return
	}
	s.record(LogEntry{Timestamp: s.now().UnixMilli(), Browser: browser, Message: "connected"})
	s.publish()
	s.readSession(session)
}

func (s *Service) finishSession(session *bridgeSession) {
	session.closeWith(websocket.CloseNormalClosure, "")
	s.mu.Lock()
	delete(s.sessions, session.id)
	if len(s.sessions) == 0 {
		s.browser = ""
		s.extensionVersion = ""
		s.unreadable = make([]string, 0)
	}
	s.mu.Unlock()
	s.record(LogEntry{Timestamp: s.now().UnixMilli(), Browser: session.browser, Message: "disconnected"})
	s.publish()
	close(session.handlerDone)
}

func (s *Service) pingSession(session *bridgeSession) {
	defer close(session.pingDone)
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-session.done:
			return
		case <-ticker.C:
			if err := session.ping(); err != nil {
				session.closeWith(websocket.CloseGoingAway, "connection lost")
				return
			}
		}
	}
}

func (s *Service) readSession(session *bridgeSession) {
	for {
		_, payload, err := session.conn.ReadMessage()
		if err != nil {
			return
		}
		if len(payload) > MaxMessageBytes {
			sendBestEffort(session, map[string]any{"type": "error", "error": "message is too large"})
			continue
		}
		if err := session.conn.SetReadDeadline(time.Now().Add(readTimeout)); err != nil {
			return
		}
		var message wireMessage
		if err := json.Unmarshal(payload, &message); err != nil {
			sendBestEffort(session, map[string]any{"type": "error", "error": "could not read that message"})
			continue
		}
		switch message.Type {
		case "ping":
			sendBestEffort(session, map[string]any{"type": "pong"})
		case "snapshot":
			s.applySnapshot(session, message, len(payload))
		case "change":
			s.applyChange(session, message)
		default:
			sendBestEffort(session, map[string]any{"type": "error", "error": "unknown message type"})
		}
	}
}

func sendBestEffort(session *bridgeSession, message any) {
	_ = session.send(message) // socket errors are handled by the read loop and close path
}
