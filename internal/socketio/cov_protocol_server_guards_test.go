package socketio

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func covProtocolSilentBackend(t *testing.T) *httptest.Server {
	t.Helper()
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	t.Cleanup(backend.Close)
	return backend
}

func TestCovProtocolServerConnectRejectsWhenClientCacheIsFull(t *testing.T) {
	backend := covProtocolSilentBackend(t)
	ts := newTestServer(t, Config{})
	existing := newClient("existing", newSecretRedactor(ConnectRequest{}))
	ts.server.mu.Lock()
	ts.server.maxClients = 1
	ts.server.clients["existing"] = existing
	ts.server.mu.Unlock()
	defer func() {
		ts.server.mu.Lock()
		delete(ts.server.clients, "existing")
		ts.server.mu.Unlock()
	}()

	status, raw := ts.post(t, "/socketio/connect", ConnectRequest{URL: backend.URL})
	if status != http.StatusTooManyRequests || !strings.Contains(string(raw), "too many tracked sessions") {
		t.Fatalf("full-cache connect = %d %s; want 429", status, raw)
	}
	if got := ts.server.manager.SessionCount(); got != 0 {
		t.Fatalf("rejected connect left %d manager sessions", got)
	}
}

func TestCovProtocolServerConnectHonorsClosedGuardAfterManagerAccept(t *testing.T) {
	backend := covProtocolSilentBackend(t)
	ts := newTestServer(t, Config{})
	ts.server.mu.Lock()
	ts.server.closed = true
	ts.server.mu.Unlock()
	defer func() {
		ts.server.mu.Lock()
		ts.server.closed = false
		ts.server.mu.Unlock()
	}()

	status, raw := ts.post(t, "/socketio/connect", ConnectRequest{URL: backend.URL})
	if status != http.StatusServiceUnavailable || !strings.Contains(string(raw), "server is shut down") {
		t.Fatalf("closed-guard connect = %d %s; want 503", status, raw)
	}
	if got := ts.server.manager.SessionCount(); got != 0 {
		t.Fatalf("closed-guard connect left %d manager sessions", got)
	}
}
