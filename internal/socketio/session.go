package socketio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type session struct {
	manager       *Manager
	id            string
	request       ConnectRequest
	baseURL       *url.URL
	headers       http.Header
	redactor      *secretRedactor
	callbacks     Callbacks
	ctx           context.Context
	cancel        context.CancelFunc
	done          chan struct{}
	acks          *AckTracker
	allowedEvents map[string]bool

	mu      sync.Mutex
	conn    *websocket.Conn
	ready   bool
	stopped bool
	writeMu sync.Mutex
}

func (m *Manager) runSession(s *session) {
	defer func() {
		defer m.workerDone()
		defer close(s.done)
		m.removeSession(s)
		s.acks.ClearAll()
		if s.callbacks.OnDone != nil && !m.isStale(s) {
			s.callbacks.OnDone()
		}
	}()

	attempts := s.request.ReconnectAttempts
	for attempt := 0; ; attempt++ {
		retry := m.runConnection(s)
		if !retry || s.ctx.Err() != nil || attempt >= attempts {
			return
		}
		interval, _ := milliseconds(s.request.ReconnectIntervalMS)
		s.emitReconnect(ReconnectEvent{
			SessionID:   s.id,
			Attempt:     attempt + 1,
			MaxAttempts: attempts,
			IntervalMs:  s.request.ReconnectIntervalMS,
			Timestamp:   time.Now().UnixMilli(),
		})
		if !waitReconnect(s.ctx, interval) {
			return
		}
	}
}

func waitReconnect(ctx context.Context, interval time.Duration) bool {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (s *session) stop() {
	s.cancel()
	s.mu.Lock()
	s.stopped = true
	s.ready = false
	conn := s.conn
	s.conn = nil
	s.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
	s.acks.ClearAll()
}

func (s *session) attachConn(conn *websocket.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.ctx.Err() != nil || s.conn != nil {
		return false
	}
	s.conn = conn
	s.ready = false
	return true
}

func (s *session) clearConn(conn *websocket.Conn) {
	s.mu.Lock()
	if s.conn == conn {
		s.conn = nil
		s.ready = false
	}
	s.mu.Unlock()
}

func (s *session) markReady(conn *websocket.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.ctx.Err() != nil || s.conn != conn {
		return false
	}
	s.ready = true
	return true
}

func (s *session) currentConn() *websocket.Conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.ctx.Err() != nil || !s.ready {
		return nil
	}
	return s.conn
}

func (s *session) handshakeTimeout() time.Duration {
	if s.request.HandshakeTimeoutMS <= 0 {
		return s.manager.config.HandshakeTimeout
	}
	timeout, _ := milliseconds(s.request.HandshakeTimeoutMS)
	return timeout
}

func (s *session) readLimit() int64 {
	if s.request.MaxMessageSizeMB <= 0 {
		return s.manager.config.ReadLimit
	}
	limit, _ := messageSizeBytes(s.request.MaxMessageSizeMB)
	return limit
}

func (s *session) writeText(ctx context.Context, conn *websocket.Conn, data []byte) error {
	return s.writeMessage(ctx, conn, websocket.TextMessage, data)
}

func (s *session) writeMessage(ctx context.Context, conn *websocket.Conn, messageType int, data []byte) error {
	writeCtx, cancel := context.WithTimeout(ctx, s.manager.config.WriteTimeout)
	defer cancel()

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := writeCtx.Err(); err != nil {
		return err
	}
	if err := s.ctx.Err(); err != nil {
		return err
	}
	deadline, ok := writeCtx.Deadline()
	if !ok {
		deadline = time.Now().Add(s.manager.config.WriteTimeout)
	}
	if err := conn.SetWriteDeadline(deadline); err != nil {
		return fmt.Errorf("setting websocket write deadline: %w", err)
	}
	if err := conn.WriteMessage(messageType, data); err != nil {
		return fmt.Errorf("writing websocket message: %w", err)
	}
	return nil
}

func closeOnContextDone(ctx context.Context, conn *websocket.Conn) func() {
	finished := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = conn.Close()
		close(finished)
	})
	return func() {
		// Join the cancellation callback before releasing the connection attempt.
		if !stop() {
			<-finished
		}
		_ = conn.Close()
	}
}

func (s *session) startPing(conn *connection) func() {
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(conn.pingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := s.writeText(s.ctx, conn.socket, []byte{EIOPing}); err != nil {
					_ = conn.socket.Close()
					return
				}
			case <-stop:
				return
			case <-s.ctx.Done():
				return
			}
		}
	}()
	return func() {
		// The connection owner joins the ping loop before starting another attempt.
		close(stop)
		<-done
	}
}

func (s *session) connectionFailed(handshake *Handshake, err error) bool {
	if s.ctx.Err() != nil {
		s.emitClose(CloseEvent{SessionID: s.id, Message: "Disconnected", Timestamp: time.Now().UnixMilli()})
		return false
	}
	if err == nil {
		err = errors.New("Socket.IO session stopped")
	}
	s.emitError(ErrorEvent{SessionID: s.id, Message: err.Error(), Timestamp: time.Now().UnixMilli(), Handshake: handshake})
	return false
}

func (s *session) finishRead(result readResult) bool {
	if result.closeMessage != "" {
		s.emitClose(CloseEvent{SessionID: s.id, Message: result.closeMessage, Timestamp: time.Now().UnixMilli()})
		return result.retry && s.ctx.Err() == nil
	}
	if result.err == nil {
		return false
	}
	if s.ctx.Err() != nil {
		s.emitClose(CloseEvent{SessionID: s.id, Message: "Disconnected", Timestamp: time.Now().UnixMilli()})
		return false
	}
	s.emitError(ErrorEvent{SessionID: s.id, Message: "read error: " + result.err.Error(), Timestamp: time.Now().UnixMilli()})
	return result.retry && s.ctx.Err() == nil
}

func (s *session) newMessage(direction, namespace, eventName string, args []string) Message {
	return Message{
		ID:        fmt.Sprintf("evt-%d", s.manager.eventIDs.Add(1)),
		Direction: direction,
		EventName: eventName,
		Args:      args,
		Namespace: namespace,
		Timestamp: time.Now().UnixMilli(),
	}
}

func (s *session) newSystemMessage(isError bool, message string) Message {
	messageEvent := s.newMessage("system", "/", "", nil)
	messageEvent.IsSystem = true
	messageEvent.IsError = isError
	messageEvent.Message = message
	return messageEvent
}

func (s *session) emitOpen(event OpenEvent) {
	if s.manager.isStale(s) || s.callbacks.OnOpen == nil {
		return
	}
	s.callbacks.OnOpen(event)
}

func (s *session) emitEvent(event Message) {
	event.Message = s.redactor.text(event.Message)
	if s.manager.isStale(s) || s.callbacks.OnEvent == nil {
		return
	}
	s.callbacks.OnEvent(event)
}

func (s *session) emitClose(event CloseEvent) {
	event.Message = s.redactor.text(event.Message)
	if s.manager.isStale(s) || s.callbacks.OnClose == nil {
		return
	}
	s.callbacks.OnClose(event)
}

func (s *session) emitError(event ErrorEvent) {
	event.Message = s.redactor.text(event.Message)
	if s.manager.isStale(s) || s.callbacks.OnError == nil {
		return
	}
	s.callbacks.OnError(event)
}

func (s *session) emitReconnect(event ReconnectEvent) {
	if s.manager.isStale(s) || s.callbacks.OnReconnect == nil {
		return
	}
	s.callbacks.OnReconnect(event)
}

func (s *session) emitAck(event AckEvent) {
	if s.manager.isStale(s) || s.callbacks.OnAck == nil {
		return
	}
	s.callbacks.OnAck(event)
}
