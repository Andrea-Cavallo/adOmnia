package socketio

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"
	"github.com/gorilla/websocket"
)

func TestManagerBinaryAttachmentCap(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		header := `452-[{"_placeholder":true,"num":0},{"_placeholder":true,"num":1}]`
		if err := conn.WriteMessage(websocket.TextMessage, []byte(header)); err != nil {
			t.Errorf("writing binary header: %v", err)
			return
		}
		if err := conn.WriteMessage(websocket.BinaryMessage, []byte{1, 2, 3}); err != nil {
			t.Errorf("writing first attachment: %v", err)
			return
		}
		_ = conn.WriteMessage(websocket.BinaryMessage, []byte{4, 5})
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(server.Close)
	manager := newTestManager(t, Config{MaxBinaryBytes: 4, ReadLimit: 1024})
	hub := newCallbackHub()
	if err := manager.Connect(t.Context(), "binary-cap", ConnectRequest{URL: server.URL}, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}
	waitValue(t, hub.opens)

	errorEvent := waitValue(t, hub.errors)
	if !strings.Contains(errorEvent.Message, "4 byte cap") {
		t.Fatalf("binary cap error = %q", errorEvent.Message)
	}
	waitValue(t, hub.done)
	select {
	case event := <-hub.events:
		t.Fatalf("over-cap binary event was delivered: %+v", event)
	default:
	}
}

func TestManagerReadDeadline(t *testing.T) {
	openPacket := `0{"sid":"deadline-sid","pingInterval":40,"pingTimeout":40}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, openPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(server.Close)
	manager := newTestManager(t, Config{})
	hub := newCallbackHub()
	if err := manager.Connect(t.Context(), "deadline", ConnectRequest{URL: server.URL}, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}
	waitValue(t, hub.opens)

	errorEvent := waitValue(t, hub.errors)
	if !strings.Contains(strings.ToLower(errorEvent.Message), "timeout") {
		t.Fatalf("read deadline error = %q", errorEvent.Message)
	}
	waitValue(t, hub.done)
}

func TestManagerHandshakeTimeoutMS(t *testing.T) {
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrading handshake timeout session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(server.Close)
	manager := newTestManager(t, Config{})
	hub := newCallbackHub()
	request := ConnectRequest{URL: server.URL, HandshakeTimeoutMS: 40}
	if err := manager.Connect(t.Context(), "handshake-timeout", request, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}

	errorEvent := waitValue(t, hub.errors)
	if !strings.Contains(strings.ToLower(errorEvent.Message), "timeout") {
		t.Fatalf("handshake timeout error = %q", errorEvent.Message)
	}
	waitValue(t, hub.done)
}

func TestManagerMaxMessageSizeMB(t *testing.T) {
	var connections atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connections.Add(1)
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.WriteMessage(websocket.TextMessage, bytes.Repeat([]byte("x"), (1<<20)+1))
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(server.Close)
	manager := newTestManager(t, Config{})
	hub := newCallbackHub()
	request := ConnectRequest{URL: server.URL, MaxMessageSizeMB: 1, ReconnectAttempts: 1}
	if err := manager.Connect(t.Context(), "message-cap", request, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}
	waitValue(t, hub.opens)

	errorEvent := waitValue(t, hub.errors)
	if !strings.Contains(strings.ToLower(errorEvent.Message), "read limit") {
		t.Fatalf("message cap error = %q", errorEvent.Message)
	}
	waitValue(t, hub.done)
	if got := connections.Load(); got != 1 {
		t.Fatalf("connections after read-limit failure = %d, want no reconnect", got)
	}
}

func TestManagerReconnectsAfterAbnormalClose(t *testing.T) {
	var connections atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		if connections.Add(1) == 1 {
			_ = conn.Close() // drop without a close frame to exercise reconnect
			return
		}
		defer func() { _ = conn.Close() }()
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(server.Close)
	manager := newTestManager(t, Config{})
	hub := newCallbackHub()
	request := ConnectRequest{URL: server.URL, ReconnectAttempts: 1, ReconnectIntervalMS: 10}
	if err := manager.Connect(t.Context(), "reconnect", request, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}
	waitValue(t, hub.opens)

	reconnect := waitValue(t, hub.reconnects)
	if reconnect.Attempt != 1 || reconnect.MaxAttempts != 1 || reconnect.IntervalMs != 10 {
		t.Fatalf("unexpected reconnect event: %+v", reconnect)
	}
	waitValue(t, hub.opens)
	if got := connections.Load(); got != 2 {
		t.Fatalf("connection count = %d, want 2", got)
	}
}

func TestManagerSessionLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(server.Close)
	manager := newTestManager(t, Config{MaxSessions: 1})
	firstHub := newCallbackHub()
	if err := manager.Connect(t.Context(), "first", ConnectRequest{URL: server.URL}, firstHub.callbacks()); err != nil {
		t.Fatalf("connecting first session: %v", err)
	}
	waitValue(t, firstHub.opens)

	secondHub := newCallbackHub()
	err := manager.Connect(t.Context(), "second", ConnectRequest{URL: server.URL}, secondHub.callbacks())
	if !errors.Is(err, ErrSessionLimit) {
		t.Fatalf("second connect error = %v, want ErrSessionLimit", err)
	}
	manager.Disconnect("first")
	waitValue(t, firstHub.done)
	if err := manager.Connect(t.Context(), "second", ConnectRequest{URL: server.URL}, secondHub.callbacks()); err != nil {
		t.Fatalf("connecting after disconnect: %v", err)
	}
	waitValue(t, secondHub.opens)
	if manager.SessionCount() != 1 {
		t.Fatalf("session count = %d, want 1", manager.SessionCount())
	}
}

func TestManagerConcurrentEmitAndDisconnect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	t.Cleanup(server.Close)
	manager := newTestManager(t, Config{AckTimeout: 20 * time.Millisecond})
	hub := newCallbackHub()
	if err := manager.Connect(t.Context(), "concurrent", ConnectRequest{URL: server.URL}, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}
	waitValue(t, hub.opens)

	const (
		writers   = 8
		emitsEach = 25
	)
	ctx := t.Context()
	start := make(chan struct{})
	results := make(chan EmitResult, writers*emitsEach)
	var ready sync.WaitGroup
	var finished sync.WaitGroup
	ready.Add(writers)
	finished.Add(writers)
	for range writers {
		go func() {
			defer finished.Done()
			ready.Done()
			<-start
			for range emitsEach {
				results <- manager.Emit(ctx, "concurrent", EmitMessage{EventName: "tick", Ack: true})
			}
		}()
	}
	ready.Wait()
	close(start)
	manager.Disconnect("concurrent")
	finished.Wait()
	close(results)
	waitValue(t, hub.done)
	count := 0
	for result := range results {
		count++
		if result.OK && result.AckID == 0 {
			t.Error("successful ack emit returned id zero")
		}
	}
	if count != writers*emitsEach {
		t.Fatalf("emit result count = %d, want %d", count, writers*emitsEach)
	}
}

func TestManagerDialsThroughNetroute(t *testing.T) {
	dialed := make(chan string, 1)
	netroute.Use("socketio-test", func(_ context.Context, network, address string) (net.Conn, error) {
		dialed <- network + " " + address
		return nil, netroute.ErrUnavailable
	})
	t.Cleanup(netroute.UseLocal)
	manager := newTestManager(t, Config{})
	hub := newCallbackHub()
	if err := manager.Connect(t.Context(), "route", ConnectRequest{URL: "http://socket.invalid:8080"}, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}

	if address := waitValue(t, dialed); address != "tcp socket.invalid:8080" {
		t.Fatalf("route dial address = %q", address)
	}
	waitValue(t, hub.errors)
	waitValue(t, hub.done)
}
