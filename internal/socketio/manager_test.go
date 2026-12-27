package socketio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const (
	testWait       = 3 * time.Second
	testOpenPacket = `0{"sid":"test-sid","pingInterval":1000,"pingTimeout":1000}`
)

type callbackHub struct {
	opens      chan OpenEvent
	events     chan Message
	closes     chan CloseEvent
	errors     chan ErrorEvent
	reconnects chan ReconnectEvent
	acks       chan AckEvent
	done       chan struct{}
}

func newCallbackHub() *callbackHub {
	return &callbackHub{
		opens:      make(chan OpenEvent, 4),
		events:     make(chan Message, 16),
		closes:     make(chan CloseEvent, 8),
		errors:     make(chan ErrorEvent, 8),
		reconnects: make(chan ReconnectEvent, 4),
		acks:       make(chan AckEvent, 8),
		done:       make(chan struct{}, 4),
	}
}

func (h *callbackHub) callbacks() Callbacks {
	return Callbacks{
		OnOpen:      func(event OpenEvent) { h.opens <- event },
		OnEvent:     func(event Message) { h.events <- event },
		OnClose:     func(event CloseEvent) { h.closes <- event },
		OnError:     func(event ErrorEvent) { h.errors <- event },
		OnReconnect: func(event ReconnectEvent) { h.reconnects <- event },
		OnAck:       func(event AckEvent) { h.acks <- event },
		OnDone:      func() { h.done <- struct{}{} },
	}
}

func waitValue[T any](t *testing.T, values <-chan T) T {
	t.Helper()
	timer := time.NewTimer(testWait)
	defer timer.Stop()
	select {
	case value := <-values:
		return value
	case <-timer.C:
		t.Fatal("timed out waiting for Socket.IO callback")
		var zero T
		return zero
	}
}

func newTestManager(t *testing.T, config Config) *Manager {
	t.Helper()
	manager := NewManager(config)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), testWait)
		defer cancel()
		if err := manager.Shutdown(ctx); err != nil {
			t.Errorf("shutting down Socket.IO manager: %v", err)
		}
	})
	return manager
}

func acceptDefaultSession(w http.ResponseWriter, request *http.Request, openPacket string) (*websocket.Conn, error) {
	upgrader := websocket.Upgrader{}
	conn, err := upgrader.Upgrade(w, request, nil)
	if err != nil {
		return nil, err
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(openPacket)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetReadDeadline(time.Now().Add(testWait))
	_, data, err := conn.ReadMessage()
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if string(data) != "40" {
		_ = conn.Close()
		return nil, fmt.Errorf("connect packet = %q, want 40", data)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte("40")); err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetReadDeadline(time.Time{})
	return conn, nil
}

func TestManagerHandshakeEventAndSecretRedaction(t *testing.T) {
	type observation struct {
		query         url.Values
		authorization string
	}
	observed := make(chan observation, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observed <- observation{query: r.URL.Query(), authorization: r.Header.Get("Authorization")}
		w.Header().Set("Set-Cookie", "server_session=response-secret; HttpOnly")
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`42["message","hello"]`))
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(server.Close)
	manager := newTestManager(t, Config{})
	hub := newCallbackHub()
	request := ConnectRequest{
		URL:     server.URL + "?base_token=base-secret",
		Headers: map[string]string{"Authorization": "Bearer header-secret", "X-Normal": "visible"},
		Query: url.Values{
			"api_key":     {"query-secret"},
			"accessToken": {"camel-secret"},
			"room":        {"general"},
		},
	}
	if err := manager.Connect(t.Context(), "handshake", request, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}

	open := waitValue(t, hub.opens)
	if open.SessionID != "handshake" || open.Namespace != "/" || open.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("unexpected open event: %+v", open)
	}
	for _, secret := range []string{"base-secret", "query-secret", "camel-secret", "header-secret", "response-secret"} {
		if strings.Contains(fmt.Sprintf("%+v", open), secret) {
			t.Errorf("open event leaked %q: %+v", secret, open)
		}
	}
	if !strings.Contains(open.URL, "room=general") || !strings.Contains(open.URL, "[REDACTED]") {
		t.Errorf("open URL does not preserve non-secret query and redaction: %q", open.URL)
	}
	wire := waitValue(t, observed)
	if wire.query.Get("base_token") != "base-secret" || wire.query.Get("api_key") != "query-secret" || wire.query.Get("accessToken") != "camel-secret" {
		t.Errorf("secret query values were not sent on the wire: %v", wire.query)
	}
	if wire.authorization != "Bearer header-secret" {
		t.Errorf("authorization header was not sent on the wire: %q", wire.authorization)
	}

	event := waitValue(t, hub.events)
	if event.Direction != "incoming" || event.EventName != "message" || event.ID == "" {
		t.Fatalf("unexpected incoming event: %+v", event)
	}
	if len(event.Args) != 1 || event.Args[0] != `"hello"` {
		t.Fatalf("unexpected event args: %v", event.Args)
	}
}

func TestManagerEmitEvent(t *testing.T) {
	received := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer conn.Close()
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Errorf("reading emitted event: %v", err)
			return
		}
		received <- string(data)
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(server.Close)
	manager := newTestManager(t, Config{})
	hub := newCallbackHub()
	if err := manager.Connect(t.Context(), "emit", ConnectRequest{URL: server.URL}, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}
	waitValue(t, hub.opens)

	result := manager.Emit(t.Context(), "emit", EmitMessage{EventName: "chat", Args: []string{`"hello"`, `42`}})
	if !result.OK || result.Error != "" {
		t.Fatalf("emit failed: %+v", result)
	}
	if packet := waitValue(t, received); packet != `42["chat","hello",42]` {
		t.Fatalf("emitted packet = %q", packet)
	}
}

func TestManagerEmitReceivesAck(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer conn.Close()
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Errorf("reading ack event: %v", err)
			return
		}
		payload := strings.TrimPrefix(string(data), "42")
		digits := 0
		for digits < len(payload) && payload[digits] >= '0' && payload[digits] <= '9' {
			digits++
		}
		if digits == 0 {
			t.Errorf("event has no ack id: %q", data)
			return
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte("43"+payload[:digits]+`["ok",1]`))
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(server.Close)
	manager := newTestManager(t, Config{})
	hub := newCallbackHub()
	if err := manager.Connect(t.Context(), "ack", ConnectRequest{URL: server.URL}, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}
	waitValue(t, hub.opens)

	result := manager.Emit(t.Context(), "ack", EmitMessage{EventName: "greet", Args: []string{`"world"`}, Ack: true})
	if !result.OK || result.AckID == 0 {
		t.Fatalf("emit with ack failed: %+v", result)
	}
	ack := waitValue(t, hub.acks)
	if ack.AckID != result.AckID || ack.EventName != "greet" || ack.Namespace != "/" {
		t.Fatalf("unexpected ack: %+v, emit result: %+v", ack, result)
	}
	if len(ack.Args) != 2 || ack.Args[0] != `"ok"` || ack.Args[1] != "1" {
		t.Fatalf("unexpected ack args: %v", ack.Args)
	}
}

func TestManagerDisconnect(t *testing.T) {
	serverClosed := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer conn.Close()
		_, _, _ = conn.ReadMessage()
		serverClosed <- struct{}{}
	}))
	t.Cleanup(server.Close)
	manager := newTestManager(t, Config{})
	hub := newCallbackHub()
	if err := manager.Connect(t.Context(), "disconnect", ConnectRequest{URL: server.URL}, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}
	waitValue(t, hub.opens)

	manager.Disconnect("disconnect")
	closeEvent := waitValue(t, hub.closes)
	if closeEvent.Message != "Disconnected" {
		t.Fatalf("close message = %q", closeEvent.Message)
	}
	waitValue(t, hub.done)
	waitValue(t, serverClosed)
	if manager.SessionCount() != 0 {
		t.Fatalf("session count = %d after disconnect", manager.SessionCount())
	}
	if result := manager.Emit(t.Context(), "disconnect", EmitMessage{}); result.OK || result.Error != "Socket.IO is not connected" {
		t.Fatalf("emit after disconnect = %+v", result)
	}
}
