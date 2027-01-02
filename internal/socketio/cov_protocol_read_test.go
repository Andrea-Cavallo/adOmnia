package socketio

import (
	"errors"
	"testing"

	"github.com/gorilla/websocket"
)

func TestCovProtocolShouldReconnectCloseCodes(t *testing.T) {
	tests := []struct {
		name     string
		attempts int
		code     int
		want     bool
	}{
		{name: "no attempts", attempts: 0, code: websocket.CloseAbnormalClosure, want: false},
		{name: "negative attempts", attempts: -1, code: websocket.CloseAbnormalClosure, want: false},
		{name: "normal closure", attempts: 1, code: websocket.CloseNormalClosure, want: false},
		{name: "going away", attempts: 1, code: websocket.CloseGoingAway, want: false},
		{name: "message too big", attempts: 1, code: websocket.CloseMessageTooBig, want: false},
		{name: "protocol error", attempts: 1, code: websocket.CloseProtocolError, want: false},
		{name: "abnormal closure", attempts: 1, code: websocket.CloseAbnormalClosure, want: true},
		{name: "other close code", attempts: 2, code: websocket.CloseUnsupportedData, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := ConnectRequest{ReconnectAttempts: tt.attempts}
			if got := shouldReconnect(request, tt.code); got != tt.want {
				t.Fatalf("shouldReconnect(%d, %d) = %v; want %v", tt.attempts, tt.code, got, tt.want)
			}
		})
	}
}

func TestCovProtocolShouldReconnectReadErrors(t *testing.T) {
	tests := []struct {
		name     string
		attempts int
		err      error
		want     bool
	}{
		{name: "nil error", attempts: 1, err: nil, want: false},
		{name: "no attempts", attempts: 0, err: errors.New("boom"), want: false},
		{name: "read limit", attempts: 1, err: errors.New("websocket: read limit exceeded"), want: false},
		{name: "message too big", attempts: 1, err: errors.New("MESSAGE TOO BIG"), want: false},
		{name: "temporary network error", attempts: 1, err: errors.New("connection reset"), want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := ConnectRequest{ReconnectAttempts: tt.attempts}
			if got := shouldReconnectRead(request, tt.err); got != tt.want {
				t.Fatalf("shouldReconnectRead(%v) = %v; want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestCovProtocolWebsocketCloseMessage(t *testing.T) {
	tests := []struct {
		name string
		err  *websocket.CloseError
		want string
	}{
		{name: "normal with reason", err: &websocket.CloseError{Code: websocket.CloseNormalClosure, Text: " done "}, want: "Connection closed normally: done"},
		{name: "normal without reason", err: &websocket.CloseError{Code: websocket.CloseNormalClosure}, want: "Connection closed normally."},
		{name: "going away with reason", err: &websocket.CloseError{Code: websocket.CloseGoingAway, Text: "restart"}, want: "Server closed the connection: restart"},
		{name: "going away without reason", err: &websocket.CloseError{Code: websocket.CloseGoingAway}, want: "Server closed the connection."},
		{name: "abnormal with reason", err: &websocket.CloseError{Code: websocket.CloseAbnormalClosure, Text: "lost"}, want: "Connection closed unexpectedly: lost"},
		{name: "abnormal without reason", err: &websocket.CloseError{Code: websocket.CloseAbnormalClosure}, want: "Connection closed unexpectedly."},
		{name: "no status", err: &websocket.CloseError{Code: websocket.CloseNoStatusReceived, Text: "ignored"}, want: "Connection closed without a status code."},
		{name: "too big", err: &websocket.CloseError{Code: websocket.CloseMessageTooBig, Text: "ignored"}, want: "Message is too large for this WebSocket connection."},
		{name: "other with reason", err: &websocket.CloseError{Code: websocket.CloseUnsupportedData, Text: " bad data "}, want: "Connection closed: bad data"},
		{name: "other without reason", err: &websocket.CloseError{Code: 4999}, want: "Connection closed with websocket status 4999."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := websocketCloseMessage(tt.err); got != tt.want {
				t.Fatalf("websocketCloseMessage() = %q; want %q", got, tt.want)
			}
		})
	}
}
