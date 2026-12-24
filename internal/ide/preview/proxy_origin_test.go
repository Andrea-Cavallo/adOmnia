package preview

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

// TestProxyRefusesCrossSiteOrigins proves the proxy no longer launders a cross-site
// request's Origin into the dev server's own (F-08e51dea34): only requests whose Origin
// is the proxy's own base URL are forwarded, and Sec-Fetch-Site: cross-site is always
// refused, for plain HTTP and WebSocket handshakes alike.
func TestProxyRefusesCrossSiteOrigins(t *testing.T) {
	seenOrigin := make(chan string, 8)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenOrigin <- r.Header.Get("Origin")
		if r.URL.Path == "/hmr" {
			connection, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer connection.Close()
			for {
				if _, _, err := connection.ReadMessage(); err != nil {
					return
				}
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body>app</body></html>"))
	}))
	defer upstream.Close()

	proxy, err := StartProxy(upstream.URL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	ownOrigin := "http://127.0.0.1:" + itoa(proxy.Port())

	do := func(method, url, origin, fetchSite string) int {
		t.Helper()
		req, err := http.NewRequest(method, url, strings.NewReader("x"))
		if err != nil {
			t.Fatal(err)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if fetchSite != "" {
			req.Header.Set("Sec-Fetch-Site", fetchSite)
		}
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, response.Body)
		return response.StatusCode
	}

	// Cross-site requests must be refused before they reach the dev server.
	for _, tc := range []struct{ origin, fetchSite string }{
		{"http://attacker.example", "cross-site"},
		{"http://attacker.example", ""},
		{"null", ""},
		{"", "cross-site"},
		{"http://127.0.0.1:1", ""}, // loopback but not this proxy's port
	} {
		if status := do("POST", proxy.URL()+"api", tc.origin, tc.fetchSite); status != http.StatusForbidden {
			t.Errorf("origin=%q sec-fetch-site=%q: status = %d, want 403", tc.origin, tc.fetchSite, status)
		}
	}
	select {
	case origin := <-seenOrigin:
		t.Fatalf("a refused request reached the dev server with Origin %q", origin)
	default:
	}

	// The framed page's own requests still pass, with the Origin rewritten to the dev
	// server's own origin (that rewrite is what the dev server's host check expects).
	if status := do("POST", proxy.URL()+"api", ownOrigin, "same-origin"); status != http.StatusOK {
		t.Fatalf("the proxy's own origin must pass, got %d", status)
	}
	if origin := <-seenOrigin; origin != upstream.URL {
		t.Fatalf("the dev server must see its own origin, got %q (want %q)", origin, upstream.URL)
	}
	if status := do("POST", proxy.URL()+"api", "http://localhost:"+itoa(proxy.Port()), ""); status != http.StatusOK {
		t.Fatalf("the localhost spelling of the proxy origin must pass, got %d", status)
	}
	<-seenOrigin
	// Requests without an Origin header (same-origin GETs, non-browser clients) still pass.
	if status := do("GET", proxy.URL(), "", ""); status != http.StatusOK {
		t.Fatalf("an Origin-less request must pass, got %d", status)
	}
	<-seenOrigin

	// WebSocket handshakes are checked too: a cross-site HMR hijack must be refused.
	header := http.Header{"Origin": []string{"http://attacker.example"}}
	if _, _, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:"+itoa(proxy.Port())+"/hmr", header); err == nil {
		t.Fatal("a cross-site WebSocket handshake must be refused")
	}
}
