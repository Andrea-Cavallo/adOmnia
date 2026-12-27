package socketio

import (
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type pollingObservation struct {
	transport     string
	eio           string
	sid           string
	cookie        string
	authorization string
	room          string
}

func expectPacket(conn *websocket.Conn, want string) error {
	_, data, err := conn.ReadMessage()
	if err != nil {
		return err
	}
	if string(data) != want {
		return fmt.Errorf("packet = %q, want %q", data, want)
	}
	return nil
}

func TestManagerPollingHandshakeUpgradeAndPing(t *testing.T) {
	observed := make(chan pollingObservation, 2)
	pinged := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observed <- pollingObservation{
			transport:     r.URL.Query().Get("transport"),
			eio:           r.URL.Query().Get("EIO"),
			sid:           r.URL.Query().Get("sid"),
			cookie:        r.Header.Get("Cookie"),
			authorization: r.Header.Get("Authorization"),
			room:          r.URL.Query().Get("room"),
		}
		if r.URL.Query().Get("transport") == "polling" {
			w.Header().Set("Set-Cookie", "poll_cookie=stored; Path=/")
			open := `0{"sid":"poll-sid","pingInterval":100,"pingTimeout":1000}`
			_, _ = fmt.Fprintf(w, "%d:%s", len(open), open)
			return
		}

		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrading polling session: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetReadDeadline(time.Now().Add(testWait))
		if err := expectPacket(conn, "2probe"); err != nil {
			t.Errorf("reading probe: %v", err)
			return
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte("3probe"))
		if err := expectPacket(conn, "5"); err != nil {
			t.Errorf("reading upgrade: %v", err)
			return
		}
		if err := expectPacket(conn, "40"); err != nil {
			t.Errorf("reading namespace connect: %v", err)
			return
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte("40"))
		if err := expectPacket(conn, "2"); err != nil {
			t.Errorf("reading legacy ping: %v", err)
			return
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte("3"))
		pinged <- struct{}{}
		_, _, _ = conn.ReadMessage()
	}))
	t.Cleanup(server.Close)
	manager := newTestManager(t, Config{})
	hub := newCallbackHub()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("creating cookie jar: %v", err)
	}
	request := ConnectRequest{
		URL:           server.URL,
		Headers:       map[string]string{"Authorization": "Bearer polling-secret"},
		Query:         url.Values{"room": {"chat"}},
		ClientVersion: "v2",
		Jar:           jar,
	}
	if err := manager.Connect(t.Context(), "polling", request, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}
	waitValue(t, hub.opens)

	polling := waitValue(t, observed)
	upgrade := waitValue(t, observed)
	if polling.transport != "polling" || polling.eio != "3" || polling.sid != "" || polling.room != "chat" {
		t.Fatalf("unexpected polling handshake: %+v", polling)
	}
	if upgrade.transport != "websocket" || upgrade.eio != "3" || upgrade.sid != "poll-sid" {
		t.Fatalf("unexpected websocket upgrade: %+v", upgrade)
	}
	if polling.authorization != "Bearer polling-secret" || upgrade.authorization != "Bearer polling-secret" {
		t.Errorf("authorization did not survive both handshakes: %+v %+v", polling, upgrade)
	}
	if !strings.Contains(upgrade.cookie, "poll_cookie=stored") {
		t.Errorf("polling cookie did not survive upgrade: %q", upgrade.cookie)
	}
	waitValue(t, pinged)

	manager.Disconnect("polling")
	waitValue(t, hub.closes)
	waitValue(t, hub.done)
}

func TestManagerPollingHandshakeDoesNotFollowRedirects(t *testing.T) {
	reached := make(chan struct{}, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached <- struct{}{}
		open := `0{"sid":"redirected-sid","pingInterval":1000,"pingTimeout":1000}`
		_, _ = fmt.Fprintf(w, "%d:%s", len(open), open)
	}))
	t.Cleanup(target.Close)
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirect.Close)
	manager := newTestManager(t, Config{})
	hub := newCallbackHub()
	request := ConnectRequest{URL: redirect.URL, ClientVersion: "v2"}
	if err := manager.Connect(t.Context(), "polling-redirect", request, hub.callbacks()); err != nil {
		t.Fatalf("connecting: %v", err)
	}

	errorEvent := waitValue(t, hub.errors)
	if !strings.Contains(errorEvent.Message, "307") {
		t.Fatalf("redirect handshake error = %q", errorEvent.Message)
	}
	waitValue(t, hub.done)
	select {
	case <-reached:
		t.Fatal("polling handshake followed a redirect to another origin")
	default:
	}
}
