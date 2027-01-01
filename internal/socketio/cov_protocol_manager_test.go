package socketio

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// nilContext is the nil context the guards under test must reject; a literal nil trips SA1012.
var nilContext context.Context

func TestCovProtocolNormalizeConnectRequestDefaultsAndClones(t *testing.T) {
	query := url.Values{"room": {"one", "two"}}
	events := []string{"alpha", "beta"}
	got, err := normalizeConnectRequest(ConnectRequest{
		Query:               query,
		ListenEvents:        events,
		HandshakeTimeoutMS:  -1,
		MaxMessageSizeMB:    -2,
		ReconnectAttempts:   -3,
		ReconnectIntervalMS: -4,
	})
	if err != nil {
		t.Fatalf("normalizeConnectRequest: %v", err)
	}
	if got.Path != "/socket.io" || got.Namespace != "/" {
		t.Fatalf("defaults = path %q, namespace %q", got.Path, got.Namespace)
	}
	if got.HandshakeTimeoutMS != 0 || got.MaxMessageSizeMB != 0 || got.ReconnectAttempts != 0 || got.ReconnectIntervalMS != 0 {
		t.Fatalf("negative limits were not clamped: %+v", got)
	}
	query["room"][0] = "changed"
	events[0] = "changed"
	if got.Query["room"][0] != "one" || got.ListenEvents[0] != "alpha" {
		t.Fatal("normalized request aliases the caller's query or event slice")
	}

	nilNormalized, err := normalizeConnectRequest(ConnectRequest{})
	if err != nil {
		t.Fatalf("normalize empty request: %v", err)
	}
	if nilNormalized.Query != nil || nilNormalized.ListenEvents != nil {
		t.Fatal("nil query or event list became non-nil")
	}
}

func TestCovProtocolNormalizeConnectRequestRejectsInvalidFields(t *testing.T) {
	tests := []struct {
		name    string
		request ConnectRequest
		want    string
	}{
		{name: "namespace without slash", request: ConnectRequest{Namespace: "chat"}, want: "invalid Socket.IO namespace"},
		{name: "namespace with comma", request: ConnectRequest{Namespace: "/admin,"}, want: "invalid Socket.IO namespace"},
		{name: "path with query", request: ConnectRequest{Path: "/socket.io?x=1"}, want: "invalid Socket.IO path"},
		{name: "path with fragment", request: ConnectRequest{Path: "/socket.io#fragment"}, want: "invalid Socket.IO path"},
		{name: "blank header name", request: ConnectRequest{Headers: map[string]string{" \t": "value"}}, want: "invalid Socket.IO header name"},
		{name: "header name with colon", request: ConnectRequest{Headers: map[string]string{"X-Test:bad": "value"}}, want: "invalid Socket.IO header name"},
		{name: "header name with newline", request: ConnectRequest{Headers: map[string]string{"X-Test\n": "value"}}, want: "invalid Socket.IO header name"},
		{name: "header value with newline", request: ConnectRequest{Headers: map[string]string{"X-Test": "bad\nvalue"}}, want: "invalid newline in Socket.IO header value"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := normalizeConnectRequest(tt.request); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("normalizeConnectRequest error = %v; want text %q", err, tt.want)
			}
		})
	}
}

func TestCovProtocolEventFilter(t *testing.T) {
	if got := eventFilter(nil); got != nil {
		t.Fatalf("nil event filter = %v; want nil", got)
	}
	if got := eventFilter([]string{}); got == nil || len(got) != 0 {
		t.Fatalf("empty event filter = %v; want non-nil empty map", got)
	}
	got := eventFilter([]string{"alpha", "alpha", "", "beta"})
	if len(got) != 3 || !got["alpha"] || !got[""] || !got["beta"] || got["missing"] {
		t.Fatalf("event filter = %v", got)
	}
}

func TestCovProtocolMillisecondsAndMessageSizeBounds(t *testing.T) {
	for _, value := range []int{-1, 0} {
		if got, err := milliseconds(value); err != nil || got != 0 {
			t.Errorf("milliseconds(%d) = %v, %v; want zero", value, got, err)
		}
		if got, err := messageSizeBytes(value); err != nil || got != 0 {
			t.Errorf("messageSizeBytes(%d) = %v, %v; want zero", value, got, err)
		}
	}
	if got, err := milliseconds(25); err != nil || got != 25*time.Millisecond {
		t.Fatalf("milliseconds(25) = %v, %v", got, err)
	}
	if got, err := messageSizeBytes(2); err != nil || got != 2*(1<<20) {
		t.Fatalf("messageSizeBytes(2) = %v, %v", got, err)
	}

	maxInt := int(^uint(0) >> 1)
	if strconv.IntSize == 64 {
		if _, err := milliseconds(maxInt); err == nil {
			t.Fatal("milliseconds accepted an overflowing value")
		}
		if _, err := messageSizeBytes(maxInt); err == nil {
			t.Fatal("messageSizeBytes accepted an overflowing value")
		}
	} else {
		if _, err := milliseconds(maxInt); err != nil {
			t.Fatalf("milliseconds rejected the largest int on this platform: %v", err)
		}
		if got, err := messageSizeBytes(maxInt); err != nil || got != int64(maxInt)*(1<<20) {
			t.Fatalf("messageSizeBytes(maxInt) = %d, %v", got, err)
		}
	}
}

func TestCovProtocolConnectRejectsInvalidInputs(t *testing.T) {
	manager := newTestManager(t, Config{})
	validURL := "http://localhost"
	tests := []struct {
		name      string
		ctx       context.Context
		sessionID string
		request   ConnectRequest
		want      string
	}{
		{name: "nil context", ctx: nil, sessionID: "id", request: ConnectRequest{URL: validURL}, want: "nil connect context"},
		{name: "blank session id", ctx: t.Context(), sessionID: " \t", request: ConnectRequest{URL: validURL}, want: "empty session id"},
		{name: "unresolved variable", ctx: t.Context(), sessionID: "id", request: ConnectRequest{URL: "http://{{host}}"}, want: "unresolved variable"},
		{name: "invalid URL", ctx: t.Context(), sessionID: "id", request: ConnectRequest{URL: "3001"}, want: "invalid URL"},
		{name: "invalid namespace", ctx: t.Context(), sessionID: "id", request: ConnectRequest{URL: validURL, Namespace: "chat"}, want: "invalid Socket.IO namespace"},
		{name: "invalid path", ctx: t.Context(), sessionID: "id", request: ConnectRequest{URL: validURL, Path: "/socket.io?x=1"}, want: "invalid Socket.IO path"},
		{name: "invalid header", ctx: t.Context(), sessionID: "id", request: ConnectRequest{URL: validURL, Headers: map[string]string{"X-Test": "bad\r\nvalue"}}, want: "invalid newline"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := manager.Connect(tt.ctx, tt.sessionID, tt.request, Callbacks{})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Connect error = %v; want text %q", err, tt.want)
			}
		})
	}
	if got := manager.SessionCount(); got != 0 {
		t.Fatalf("invalid connects registered %d sessions", got)
	}
}

func TestCovProtocolConnectReplacesExistingSession(t *testing.T) {
	backend := holdBackend(t)
	manager := newTestManager(t, Config{})
	firstHub := newCallbackHub()
	if err := manager.Connect(t.Context(), "replace", ConnectRequest{URL: backend.URL}, firstHub.callbacks()); err != nil {
		t.Fatalf("first Connect: %v", err)
	}
	waitValue(t, firstHub.opens)

	secondHub := newCallbackHub()
	if err := manager.Connect(t.Context(), "replace", ConnectRequest{URL: backend.URL}, secondHub.callbacks()); err != nil {
		t.Fatalf("replacement Connect: %v", err)
	}
	waitValue(t, secondHub.opens)
	if got := manager.SessionCount(); got != 1 {
		t.Fatalf("session count after replacement = %d; want 1", got)
	}
	manager.Disconnect("replace")
	waitValue(t, secondHub.done)
}

func TestCovProtocolConnectRejectsOverflowingLimits(t *testing.T) {
	if strconv.IntSize != 64 {
		t.Skip("overflowing int limits require a 64-bit int")
	}
	manager := newTestManager(t, Config{})
	maxInt := int(^uint(0) >> 1)
	tests := []struct {
		name    string
		request ConnectRequest
		want    string
	}{
		{name: "handshake", request: ConnectRequest{URL: "http://localhost", HandshakeTimeoutMS: maxInt}, want: "invalid handshake timeout"},
		{name: "message size", request: ConnectRequest{URL: "http://localhost", MaxMessageSizeMB: maxInt}, want: "invalid websocket message size"},
		{name: "reconnect interval", request: ConnectRequest{URL: "http://localhost", ReconnectIntervalMS: maxInt}, want: "invalid reconnect interval"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := manager.Connect(t.Context(), "overflow", tt.request, Callbacks{})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Connect error = %v; want text %q", err, tt.want)
			}
		})
	}
}

func TestCovProtocolConnectAfterShutdownAndNilShutdownContext(t *testing.T) {
	manager := newTestManager(t, Config{})
	ctx, cancel := context.WithTimeout(t.Context(), testWait)
	defer cancel()
	if err := manager.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if err := manager.Connect(t.Context(), "closed", ConnectRequest{URL: "http://localhost"}, Callbacks{}); !errors.Is(err, ErrManagerClosed) {
		t.Fatalf("Connect after Shutdown error = %v; want ErrManagerClosed", err)
	}
	if err := manager.Shutdown(nilContext); err == nil {
		t.Fatal("Shutdown accepted a nil context")
	}
}

func TestCovProtocolEmitValidation(t *testing.T) {
	manager := newTestManager(t, Config{})
	if got := manager.Emit(nilContext, "missing", EmitMessage{}); got.OK || got.Error != "nil emit context" {
		t.Fatalf("Emit with nil context = %+v", got)
	}
	if got := manager.Emit(t.Context(), "missing", EmitMessage{}); got.OK || got.Error != "Socket.IO is not connected" {
		t.Fatalf("Emit to unknown session = %+v", got)
	}
}

func TestCovProtocolEmitCanceledWriteCancelsAck(t *testing.T) {
	backend := holdBackend(t)
	manager := newTestManager(t, Config{AckTimeout: -1})
	hub := newCallbackHub()
	if err := manager.Connect(t.Context(), "cancel-emit", ConnectRequest{URL: backend.URL}, hub.callbacks()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	waitValue(t, hub.opens)
	manager.mu.Lock()
	s := manager.sessions["cancel-emit"]
	manager.mu.Unlock()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	result := manager.Emit(ctx, "cancel-emit", EmitMessage{Ack: true})
	if result.OK || !strings.Contains(result.Error, "context canceled") {
		t.Fatalf("Emit with canceled context = %+v", result)
	}
	if got := s.acks.PendingCount("cancel-emit"); got != 0 {
		t.Fatalf("pending acks after canceled write = %d; want 0", got)
	}
}
