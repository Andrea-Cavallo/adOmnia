package cookiesync

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestDiscoveryRejectsWebOriginsAndRebindingHosts(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	for _, origin := range []string{"https://evil.test", "null", "", "chrome-extension://", "chrome-extension://id/path"} {
		status, _, _ := bridge.request(t, http.MethodGet, "/discover", origin, nil, "")
		if status != http.StatusForbidden {
			t.Errorf("origin %q received HTTP %d, want 403", origin, status)
		}
	}
	for _, host := range []string{"attacker.test", fmt.Sprintf("attacker.test:%d", bridge.status.Port), "127.0.0.1.evil.test", "127.0.0.1:bad"} {
		status, _, _ := bridge.request(t, http.MethodGet, "/discover", testExtensionOrigin, nil, host)
		if status != http.StatusForbidden {
			t.Errorf("host %q received HTTP %d, want 403", host, status)
		}
	}
	for _, host := range []string{fmt.Sprintf("127.0.0.1:%d", bridge.status.Port), fmt.Sprintf("localhost:%d", bridge.status.Port), fmt.Sprintf("[::1]:%d", bridge.status.Port)} {
		status, body, _ := bridge.request(t, http.MethodGet, "/discover", testExtensionOrigin, nil, host)
		if status != http.StatusOK || body["app"] != "adomnia" {
			t.Errorf("loopback host %q received %d %v", host, status, body)
		}
	}
}

func TestSocketRefusesWrongTokenAndWebOrigin(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	conn, response, err := bridge.dial(t, "not-the-token")
	if err == nil {
		_ = conn.Close()
		t.Fatal("socket accepted a wrong token")
	}
	if response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token response = %v", response)
	}

	address := fmt.Sprintf("ws://127.0.0.1:%d/ws?token=%s", bridge.status.Port, bridge.token)
	headers := http.Header{}
	headers.Set("Origin", "https://evil.test")
	conn, response, err = websocket.DefaultDialer.Dial(address, headers)
	if err == nil {
		_ = conn.Close()
		t.Fatal("socket accepted a web origin")
	}
	if response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("web origin response = %v", response)
	}
	if got := bridge.cookies.cookies("ws-1"); len(got) != 0 {
		t.Fatalf("unauthorized socket reached the store: %+v", got)
	}
}

func TestRevokeRotatesTokenAndClosesWithPolicyViolation(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	conn := bridge.connect(t)
	closed := make(chan int, 1)
	conn.SetCloseHandler(func(code int, _ string) error {
		closed <- code
		return nil
	})
	go func() {
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	before := bridge.service.Status(t.Context()).PairingCode
	revoked := bridge.service.RevokePairing(t.Context())
	if revoked.Paired || revoked.Connected || revoked.PairingCode == before {
		t.Fatalf("revoked status = %+v", revoked)
	}
	select {
	case code := <-closed:
		if code != websocket.ClosePolicyViolation {
			t.Fatalf("close code = %d, want %d", code, websocket.ClosePolicyViolation)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("revocation did not close the socket")
	}
	if stale, _, err := bridge.dial(t, bridge.token); err == nil {
		_ = stale.Close()
		t.Fatal("the revoked token still opens a socket")
	}
	_, saved, _, _ := bridge.store.snapshot()
	if saved == bridge.token || saved == "" {
		t.Fatalf("new token was not persisted: %q", saved)
	}
	bridge.token = saved
	replacement := bridge.connect(t)
	_ = replacement.Close()
}

func TestStopClosesListenerAndSocketWithGoingAway(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	conn := bridge.connect(t)
	closed := make(chan int, 1)
	conn.SetCloseHandler(func(code int, _ string) error {
		closed <- code
		return nil
	})
	go func() {
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	stopped := bridge.service.Stop(t.Context())
	if stopped.Running || stopped.Enabled || stopped.PairingCode != "" {
		t.Fatalf("stopped status = %+v", stopped)
	}
	select {
	case code := <-closed:
		if code != websocket.CloseGoingAway {
			t.Fatalf("close code = %d, want %d", code, websocket.CloseGoingAway)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("stop did not close the socket")
	}
	address := strings.TrimPrefix(bridge.status.URL, "http://")
	connection, err := net.DialTimeout("tcp", address, 300*time.Millisecond)
	if err == nil {
		_ = connection.Close()
		t.Fatal("listener still accepts connections after stop")
	}
}

func TestPairingBodyAndWebSocketMessageCaps(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	status, _, _ := bridge.request(t, http.MethodPost, "/pair", testExtensionOrigin, map[string]any{
		"browser": strings.Repeat("x", maxPairingBodyBytes+1),
	}, "")
	if status != http.StatusBadRequest {
		t.Fatalf("oversized pairing body received HTTP %d", status)
	}

	conn := bridge.connect(t)
	if err := conn.WriteMessage(websocket.TextMessage, bytes.Repeat([]byte(" "), MaxMessageBytes+1)); err != nil {
		t.Fatalf("write oversized frame: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("oversized WebSocket frame was accepted")
	}
}

func TestPairingLogsRedactReflectedSecrets(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	_, body, _ := bridge.request(t, http.MethodPost, "/pair", testExtensionOrigin, map[string]any{
		"browser": testPairingToken, "extensionId": testPairingToken,
	}, "")
	if body["status"] != "pending" {
		t.Fatalf("pairing response = %v", body)
	}
	status := bridge.service.Status(t.Context())
	requireNoSecret(t, status.Log, testPairingToken)
	requireNoSecret(t, status.Pending.Browser, testPairingToken)
	requireNoSecret(t, status.Pending.ExtensionID, testPairingToken)
	_, discovery, raw := bridge.request(t, http.MethodGet, "/discover", testExtensionOrigin, nil, "")
	requireNoSecret(t, discovery, testPairingToken)
	if bytes.Contains(raw, []byte(testPairingToken)) {
		t.Fatalf("discovery leaked the pairing token: %s", raw)
	}
}

func TestConstantTimeComparisonRejectsMissingAndDifferentSecrets(t *testing.T) {
	if constantTimeEqual("", "token") || constantTimeEqual("token", "") {
		t.Fatal("empty capabilities must not match")
	}
	if constantTimeEqual("short", "a-much-longer-token") {
		t.Fatal("different capabilities matched")
	}
	if !constantTimeEqual("same-token", "same-token") {
		t.Fatal("identical capabilities did not match")
	}
}

func TestCloseWithoutStartIsIdempotent(t *testing.T) {
	service := NewService(Dependencies{})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := service.Close(ctx); err != nil {
		t.Fatalf("first close: %v", err)
	}
	if err := service.Close(ctx); err != nil {
		t.Fatalf("second close: %v", err)
	}
}
