package socketio

import (
	jsonv1 "encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestCovProtocolServerHandlerRequestValidation(t *testing.T) {
	ts := newTestServer(t, Config{})
	tests := []struct {
		name       string
		path       string
		method     string
		body       []byte
		wantStatus int
		wantBody   string
	}{
		{name: "disconnect wrong method", path: "/socketio/disconnect", method: http.MethodGet, wantStatus: http.StatusMethodNotAllowed, wantBody: "POST required"},
		{name: "disconnect malformed JSON", path: "/socketio/disconnect", method: http.MethodPost, body: []byte(`{"sessionId":`), wantStatus: http.StatusBadRequest, wantBody: "decoding request body"},
		{name: "disconnect missing id", path: "/socketio/disconnect", method: http.MethodPost, body: []byte(`{}`), wantStatus: http.StatusBadRequest, wantBody: "sessionId is required"},
		{name: "disconnect unknown id is idempotent", path: "/socketio/disconnect", method: http.MethodPost, body: []byte(`{"sessionId":"unknown"}`), wantStatus: http.StatusOK, wantBody: `"ok":true`},
		{name: "emit wrong method", path: "/socketio/emit", method: http.MethodGet, wantStatus: http.StatusMethodNotAllowed, wantBody: "POST required"},
		{name: "emit malformed JSON", path: "/socketio/emit", method: http.MethodPost, body: []byte(`{"sessionId":`), wantStatus: http.StatusBadRequest, wantBody: "decoding request body"},
		{name: "emit missing id", path: "/socketio/emit", method: http.MethodPost, body: []byte(`{}`), wantStatus: http.StatusBadRequest, wantBody: "sessionId is required"},
		{name: "emit unknown id", path: "/socketio/emit", method: http.MethodPost, body: []byte(`{"sessionId":"unknown"}`), wantStatus: http.StatusNotFound, wantBody: "unknown session"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var status int
			var raw []byte
			if tt.method == http.MethodGet {
				status = ts.getStatus(t, tt.path)
				raw = []byte(http.StatusText(status))
			} else {
				status, raw = ts.postRaw(t, tt.path, tt.body)
			}
			if status != tt.wantStatus {
				t.Fatalf("status = %d, body %s; want %d", status, raw, tt.wantStatus)
			}
			if tt.method != http.MethodGet && !strings.Contains(string(raw), tt.wantBody) {
				t.Fatalf("body = %s; want text %q", raw, tt.wantBody)
			}
		})
	}
	if err := ts.server.Shutdown(nilContext); err == nil {
		t.Fatal("Server.Shutdown accepted a nil context")
	}
}

func TestCovProtocolServerConnectValidationDoesNotTrackSessions(t *testing.T) {
	ts := newTestServer(t, Config{})
	requests := []ConnectRequest{
		{URL: "http://{{host}}"},
		{URL: "http://localhost", Path: "/socket.io#fragment"},
		{URL: "http://localhost", Headers: map[string]string{"X-Test": "bad\nvalue"}},
	}
	for _, request := range requests {
		status, raw := ts.post(t, "/socketio/connect", request)
		if status != http.StatusBadRequest {
			t.Fatalf("connect status = %d, body %s; want 400", status, raw)
		}
	}
	if got := ts.server.manager.SessionCount(); got != 0 {
		t.Fatalf("invalid handler connects registered %d sessions", got)
	}
}

func TestCovProtocolServerStreamDeliversSystemDisconnect(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := acceptDefaultSession(w, r, testOpenPacket)
		if err != nil {
			t.Errorf("accepting Socket.IO session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		if err := conn.WriteMessage(websocket.TextMessage, []byte("41")); err != nil {
			t.Errorf("writing disconnect packet: %v", err)
			return
		}
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(backend.Close)

	ts := newTestServer(t, Config{})
	sessionID := ts.connect(t, ConnectRequest{URL: backend.URL})
	stream := ts.openStream(t, sessionID)
	if event := stream.next(t); event.Type != StreamTypeOpen {
		t.Fatalf("first event = %q; want open", event.Type)
	}
	event := stream.next(t)
	if event.Type != StreamTypeEvent {
		t.Fatalf("second event = %q; want system event", event.Type)
	}
	var message Message
	if err := jsonv1.Unmarshal(event.Data, &message); err != nil {
		t.Fatalf("decoding system message: %v", err)
	}
	if !message.IsSystem || message.IsError || message.Direction != "system" || message.Message != "Disconnected from /" {
		t.Fatalf("unexpected system message: %+v", message)
	}
	if event := stream.next(t); event.Type != StreamTypeClose {
		t.Fatalf("third event = %q; want close", event.Type)
	}
	if event := stream.next(t); event.Type != StreamTypeDone {
		t.Fatalf("terminal event = %q; want done", event.Type)
	}
	stream.expectClosed(t)
}

func TestCovProtocolServerEvictsOnlyTerminatedClients(t *testing.T) {
	ts := newTestServer(t, Config{})
	active := newClient("active", newSecretRedactor(ConnectRequest{}))
	finished := newClient("finished", newSecretRedactor(ConnectRequest{}))
	finished.markDone()
	ts.server.mu.Lock()
	ts.server.clients["active"] = active
	ts.server.clients["finished"] = finished
	evicted := ts.server.evictTerminatedLocked()
	ts.server.mu.Unlock()
	if !evicted {
		t.Fatal("terminated client was not evicted")
	}
	ts.server.mu.Lock()
	_, activePresent := ts.server.clients["active"]
	_, finishedPresent := ts.server.clients["finished"]
	noneEvicted := ts.server.evictTerminatedLocked()
	ts.server.mu.Unlock()
	if !activePresent || finishedPresent || noneEvicted {
		t.Fatalf("eviction state: active=%v finished=%v second=%v", activePresent, finishedPresent, noneEvicted)
	}
}
