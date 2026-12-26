package browser

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// TestConnectToTargetRefusesUntrustedDebugURLs proves that direct attachment
// still refuses non-loopback hosts, wrong schemes and malformed endpoints
// (F-f1cbd48e4c).
func TestConnectToTargetRefusesUntrustedDebugURLs(t *testing.T) {
	b := NewBrowserDebug()
	b.debugPort = 9223
	cases := []string{
		"wss://127.0.0.1:9223/devtools/page/1",       // wrong scheme
		"http://127.0.0.1:9223/devtools/page/1",      // wrong scheme
		"ws://192.168.0.10:9223/devtools/page/1",     // non-loopback host
		"ws://attacker.example:9223/devtools/page/1", // non-loopback host
		"ws://127.0.0.1/devtools/page/1",             // no port
		"not a url",                                  // garbage
	}
	for _, wsURL := range cases {
		if err := b.ConnectToTarget(wsURL); err == nil || !strings.Contains(err.Error(), "refusing") {
			t.Errorf("ConnectToTarget(%q) = %v, want a refusal", wsURL, err)
		}
	}
	if b.IsConnected() {
		t.Fatal("a refused URL must leave the session disconnected")
	}
}

// TestConnectToTargetAcceptsLoopbackEndpoints proves direct explicit attachment
// works on any loopback port, however the loopback name is spelled.
func TestConnectToTargetAcceptsLoopbackEndpoints(t *testing.T) {
	fake := startFakeCDP(t)
	b := NewBrowserDebug()
	b.debugPort = fake.port() + 1
	if err := b.ConnectToTarget(fake.wsURL()); err != nil {
		t.Fatalf("an explicit loopback endpoint must connect: %v", err)
	}
	_ = b.Disconnect()

	localhostURL := strings.Replace(fake.wsURL(), "127.0.0.1", "localhost", 1)
	b2 := NewBrowserDebug()
	b2.debugPort = fake.port() + 1
	if err := b2.ConnectToTarget(localhostURL); err != nil {
		t.Fatalf("the localhost spelling must connect: %v", err)
	}
	_ = b2.Disconnect()
}

// TestConnectRefusesDiscoveredURLPointingElsewhere proves that a responder on the session
// port whose /json answer points at another host or port is not dialed (F-f1cbd48e4c).
func TestConnectRefusesDiscoveredURLPointingElsewhere(t *testing.T) {
	for _, wsURL := range []string{
		"ws://127.0.0.1:1/devtools/page/x",
		"ws://attacker.example:9223/devtools/page/x",
		"wss://127.0.0.1:9223/devtools/page/x",
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode([]map[string]string{
				{"id": "page-1", "type": "page", "webSocketDebuggerUrl": wsURL},
			})
		}))
		serverURL, _ := url.Parse(server.URL)
		port, _ := strconv.Atoi(serverURL.Port())
		b := NewBrowserDebug()
		b.debugPort = port
		err := b.Connect()
		server.Close()
		if err == nil || !strings.Contains(err.Error(), "refusing") {
			t.Errorf("Connect with /json pointing at %q = %v, want a refusal", wsURL, err)
		}
		if b.IsConnected() {
			t.Errorf("Connect with /json pointing at %q must leave the session disconnected", wsURL)
		}
	}
}
