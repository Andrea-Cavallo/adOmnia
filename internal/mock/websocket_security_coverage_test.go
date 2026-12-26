package mock

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSSHLanguagesWsMockOriginAllowlist(t *testing.T) {
	for _, test := range []struct {
		origin string
		allow  bool
	}{
		{"", true},
		{"wails://wails", true},
		{"http://127.0.0.1:8080", true},
		{"http://localhost:3000", true},
		{"http://[::1]:8080", true},
		{"http://tools.localhost:3000", true},
		{"https://evil.example", false},
		{"https://127.0.0.1.evil.example", false},
		{"%", false},
		{"null", false},
	} {
		req := httptest.NewRequest(http.MethodGet, "http://mock.local/", nil)
		req.Header.Set("Origin", test.origin)
		if got := wsMockUpgrader.CheckOrigin(req); got != test.allow {
			t.Errorf("origin %q allowed = %v, want %v", test.origin, got, test.allow)
		}
	}
}

func TestSSHLanguagesWsMockHandlerRejectsRemoteOrigin(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://mock.local/", nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	req.Header.Set("Origin", "https://evil.example")
	recorder := httptest.NewRecorder()
	wsMockWSHandler(recorder, req)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("remote origin status = %d", recorder.Code)
	}
}
