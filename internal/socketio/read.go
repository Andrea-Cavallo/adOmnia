package socketio

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type readResult struct {
	closeMessage string
	err          error
	retry        bool
}

type readState struct {
	connected bool
	binary    *BinaryPacket
}

func (s *session) readLoop(conn *connection) readResult {
	state := &readState{}
	for {
		timeout := conn.pingInterval + conn.pingTimeout
		if !state.connected && timeout > s.handshakeTimeout() {
			timeout = s.handshakeTimeout()
		}
		if err := conn.socket.SetReadDeadline(time.Now().Add(timeout)); err != nil {
			return s.readFailure(err)
		}
		messageType, data, err := conn.socket.ReadMessage()
		if err != nil {
			return s.readFailure(err)
		}

		var result *readResult
		switch {
		case messageType == websocket.BinaryMessage:
			result = s.handleBinary(conn, state, data)
		case messageType == websocket.TextMessage && len(data) > 0:
			result = s.handleText(conn, state, data)
		}
		if result != nil {
			return *result
		}
	}
}

func (s *session) handleText(conn *connection, state *readState, data []byte) *readResult {
	switch data[0] {
	case EIOClose:
		return &readResult{closeMessage: "Server closed the connection"}
	case EIOPing:
		pong := append([]byte{EIOPong}, data[1:]...)
		if err := s.writeText(s.ctx, conn.socket, pong); err != nil {
			return &readResult{err: err, retry: shouldReconnectRead(s.request, err)}
		}
	case EIOPong:
		return nil
	case EIOMessage:
		if len(data) < 2 {
			return nil
		}
		return s.handleSocketPacket(conn, state, data[1:])
	}
	return nil
}

func (s *session) handleBinary(conn *connection, state *readState, data []byte) *readResult {
	if state.binary == nil {
		return nil
	}
	if conn.legacy && len(data) > 0 && data[0] == EIOMessage {
		data = data[1:]
	}
	if err := state.binary.addAttachment(data, s.manager.config.MaxBinaryBytes); err != nil {
		return &readResult{err: err}
	}
	if !state.binary.Complete() {
		return nil
	}
	packet := state.binary
	state.binary = nil
	s.dispatchBinary(packet)
	return nil
}

func (s *session) handleSocketPacket(conn *connection, state *readState, data []byte) *readResult {
	switch data[0] {
	case SIOConnect:
		return s.handleConnect(conn, state, data[1:])
	case SIODisconnect:
		namespace, _ := ParseNamespace(data[1:])
		s.emitEvent(s.newSystemMessage(false, "Disconnected from "+namespace))
		return &readResult{closeMessage: "Socket.IO disconnected by server"}
	case SIOEvent:
		namespace, rest := ParseNamespace(data[1:])
		s.handleEvent(namespace, rest)
	case SIOAck:
		namespace, rest := ParseNamespace(data[1:])
		s.handleAck(namespace, rest)
	case SIOBinaryEvent, SIOBinaryAck:
		return s.handleBinaryHeader(state, data)
	case SIOConnectError:
		_, rest := ParseNamespace(data[1:])
		message := ParseConnectError(rest)
		s.emitEvent(s.newSystemMessage(true, "Connect error: "+message))
		return &readResult{err: fmt.Errorf("Socket.IO connect error: %s", message)}
	}
	return nil
}

func (s *session) handleConnect(conn *connection, state *readState, data []byte) *readResult {
	if state.connected {
		return nil
	}
	namespace, _ := ParseNamespace(data)
	if namespace == "" {
		namespace = s.request.Namespace
	}
	if !s.markReady(conn.socket) {
		return &readResult{closeMessage: "Disconnected"}
	}
	state.connected = true
	statusCode := http.StatusSwitchingProtocols
	statusText := "101 Switching Protocols"
	var responseHeaders []map[string]string
	if conn.response != nil {
		statusCode = conn.response.StatusCode
		statusText = conn.response.Status
		responseHeaders = s.redactor.headers(conn.response.Header)
	}
	s.emitOpen(OpenEvent{
		SessionID:       s.id,
		URL:             conn.displayURL,
		Namespace:       namespace,
		Timestamp:       time.Now().UnixMilli(),
		RequestHeaders:  s.redactor.headers(s.headers),
		ResponseHeaders: responseHeaders,
		StatusCode:      statusCode,
		StatusText:      statusText,
	})
	return nil
}

func (s *session) handleBinaryHeader(state *readState, data []byte) *readResult {
	if state.binary != nil {
		return &readResult{err: errors.New("interleaved Socket.IO binary packet headers")}
	}
	packet, ok := ParseBinaryHeader(data)
	if !ok {
		return nil
	}
	state.binary = packet
	if !packet.Complete() {
		return nil
	}
	state.binary = nil
	s.dispatchBinary(packet)
	return nil
}

func (s *session) dispatchBinary(packet *BinaryPacket) {
	rest := packet.FillPlaceholders()
	if packet.Ack {
		s.handleAck(packet.Namespace, rest)
		return
	}
	s.handleEvent(packet.Namespace, rest)
}

func (s *session) handleEvent(namespace string, data []byte) {
	eventName, args := ParseEvent(data)
	if s.allowedEvents != nil && !s.allowedEvents[eventName] {
		return
	}
	s.emitEvent(s.newMessage("incoming", namespace, eventName, args))
}

func (s *session) handleAck(namespace string, data []byte) {
	ackID, args := ParseAck(data)
	pending, ok := s.acks.Resolve(s.id, ackID)
	eventName := ""
	if ok {
		eventName = pending.EventName
	}
	event := AckEvent{
		SessionID: s.id,
		AckID:     ackID,
		EventName: eventName,
		Args:      args,
		Namespace: namespace,
		Timestamp: time.Now().UnixMilli(),
	}
	if ok {
		select {
		case pending.Ch <- event:
		default:
		}
	}
	s.emitAck(event)
}

func (s *session) readFailure(err error) readResult {
	if s.ctx.Err() != nil {
		return readResult{closeMessage: "Disconnected"}
	}
	if closeErr, ok := errors.AsType[*websocket.CloseError](err); ok {
		return readResult{
			closeMessage: websocketCloseMessage(closeErr),
			retry:        shouldReconnect(s.request, closeErr.Code),
		}
	}
	return readResult{err: err, retry: shouldReconnectRead(s.request, err)}
}

func shouldReconnect(request ConnectRequest, closeCode int) bool {
	if request.ReconnectAttempts <= 0 {
		return false
	}
	switch closeCode {
	case websocket.CloseNormalClosure, websocket.CloseGoingAway, websocket.CloseMessageTooBig, websocket.CloseProtocolError:
		return false
	default:
		return true
	}
}

func shouldReconnectRead(request ConnectRequest, err error) bool {
	if err == nil || request.ReconnectAttempts <= 0 {
		return false
	}
	message := strings.ToLower(err.Error())
	return !strings.Contains(message, "read limit") && !strings.Contains(message, "message too big")
}

func websocketCloseMessage(err *websocket.CloseError) string {
	reason := strings.TrimSpace(err.Text)
	switch err.Code {
	case websocket.CloseNormalClosure:
		if reason != "" {
			return "Connection closed normally: " + reason
		}
		return "Connection closed normally."
	case websocket.CloseGoingAway:
		if reason != "" {
			return "Server closed the connection: " + reason
		}
		return "Server closed the connection."
	case websocket.CloseAbnormalClosure:
		if reason != "" {
			return "Connection closed unexpectedly: " + reason
		}
		return "Connection closed unexpectedly."
	case websocket.CloseNoStatusReceived:
		return "Connection closed without a status code."
	case websocket.CloseMessageTooBig:
		return "Message is too large for this WebSocket connection."
	default:
		if reason != "" {
			return "Connection closed: " + reason
		}
		return fmt.Sprintf("Connection closed with websocket status %d.", err.Code)
	}
}
