package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSSHLanguagesProxyAuthorizationIsMaskedAndNotForwarded(t *testing.T) {
	resetProxyState(t)
	received := make(chan string, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Header.Get("Proxy-Authorization")
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()

	req := httptest.NewRequest(http.MethodGet, upstream.URL, nil)
	req.Header.Set("Proxy-Authorization", "Basic c2VjcmV0")
	recorder := httptest.NewRecorder()
	interceptHandler(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if got := <-received; got != "" {
		t.Fatalf("upstream received Proxy-Authorization %q", got)
	}
	entry := lastEntry(t)
	if got := entry.ReqHeaders["Proxy-Authorization"]; got != "***redacted***" {
		t.Fatalf("recorded Proxy-Authorization = %q", got)
	}
}

func TestSSHLanguagesMaskSensitiveHeadersIsCaseInsensitive(t *testing.T) {
	masked := maskSensitiveHeaders(map[string]string{
		"pRoXy-AuThOrIzAtIoN": "secret",
		"X-Ordinary":          "visible",
	})
	if masked["pRoXy-AuThOrIzAtIoN"] != "***redacted***" || masked["X-Ordinary"] != "visible" {
		t.Fatalf("masked headers = %v", masked)
	}
}
