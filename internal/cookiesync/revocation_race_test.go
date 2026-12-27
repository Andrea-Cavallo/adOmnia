package cookiesync

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type blockingHijackWriter struct {
	http.ResponseWriter
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (w *blockingHijackWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.once.Do(func() {
		close(w.started)
		<-w.release
	})
	return w.ResponseWriter.(http.Hijacker).Hijack()
}

func TestRevocationWinnerRejectsAnAuthenticatedSocketHandshake(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	started := make(chan struct{})
	release := make(chan struct{})
	returned := make(chan struct{})
	var releaseOnce sync.Once
	releaseHandshake := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseHandshake()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(returned)
		writer := &blockingHijackWriter{ResponseWriter: w, started: started, release: release}
		bridge.service.handleSocket(writer, r)
	}))
	defer server.Close()

	address := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws?token=" + bridge.token
	headers := http.Header{}
	headers.Set("Origin", testExtensionOrigin)
	type dialResult struct {
		conn     *websocket.Conn
		response *http.Response
		err      error
	}
	resultChannel := make(chan dialResult, 1)
	go func() {
		conn, response, err := websocket.DefaultDialer.Dial(address, headers)
		resultChannel <- dialResult{conn: conn, response: response, err: err}
	}()

	select {
	case <-started:
	case <-time.After(4 * time.Second):
		t.Fatal("socket did not reach the upgrade boundary")
	}
	revoked := bridge.service.RevokePairing(t.Context())
	if revoked.Paired || revoked.Connected {
		t.Fatalf("revocation status = %+v", revoked)
	}
	releaseHandshake()

	var result dialResult
	select {
	case result = <-resultChannel:
	case <-time.After(4 * time.Second):
		t.Fatal("socket handshake did not finish")
	}
	if result.err == nil {
		if result.conn == nil {
			t.Fatal("dial returned neither a connection nor an error")
		}
		_ = result.conn.SetReadDeadline(time.Now().Add(4 * time.Second))
		if _, _, err := result.conn.ReadMessage(); err == nil {
			_ = result.conn.Close()
			t.Fatal("stale socket received a greeting after revocation")
		}
		_ = result.conn.Close()
	}
	select {
	case <-returned:
	case <-time.After(4 * time.Second):
		t.Fatal("socket handler did not exit")
	}
	status := bridge.service.Status(t.Context())
	if status.Connected || status.Paired {
		t.Fatalf("stale socket registered after revocation: %+v", status)
	}
}
