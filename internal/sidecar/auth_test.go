package sidecar

import (
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/oauth"
)

func TestGenerateSidecarTokenRandFailure(t *testing.T) {
	_, err := generateSidecarToken(func([]byte) (int, error) {
		return 0, errors.New("entropy exhausted")
	})
	if err == nil {
		t.Fatal("generateSidecarToken succeeded with a failing reader")
	}
}

func TestSecurityRejectsRequestsWhenTokenUnset(t *testing.T) {
	if err := InitToken(); err != nil {
		t.Fatalf("InitToken() error = %v", err)
	}
	previous := sidecarToken
	sidecarToken = ""
	t.Cleanup(func() { sidecarToken = previous })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/mock/status", nil)
	WithSecurity(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func resetOAuthSessionsForTest() {
	oauth.ResetSessions()
}

func TestOAuthAuthorizationCallbackReturnsCodeOnce(t *testing.T) {
	resetOAuthSessionsForTest()
	oauth.SetServerPort(45123)
	t.Cleanup(func() {
		oauth.SetServerPort(0)
		resetOAuthSessionsForTest()
	})

	startRecorder := httptest.NewRecorder()
	oauth.StartHandler(startRecorder, httptest.NewRequest(http.MethodPost, "/oauth/start", nil))
	if startRecorder.Code != http.StatusOK {
		t.Fatalf("start status = %d, body = %s", startRecorder.Code, startRecorder.Body.String())
	}
	var started map[string]string
	if err := json.Unmarshal(startRecorder.Body.Bytes(), &started); err != nil {
		t.Fatalf("decode start response: %v", err)
	}
	if started["state"] == "" {
		t.Fatal("OAuth state was empty")
	}
	if started["redirectUri"] != "http://127.0.0.1:45123/oauth/callback" {
		t.Fatalf("redirect URI = %q", started["redirectUri"])
	}

	callbackURL := "/oauth/callback?state=" + url.QueryEscape(started["state"]) + "&code=returned-code"
	callbackRecorder := httptest.NewRecorder()
	oauth.CallbackHandler(callbackRecorder, httptest.NewRequest(http.MethodGet, callbackURL, nil))
	if callbackRecorder.Code != http.StatusOK {
		t.Fatalf("callback status = %d, body = %s", callbackRecorder.Code, callbackRecorder.Body.String())
	}

	statusURL := "/oauth/status?state=" + url.QueryEscape(started["state"])
	statusRecorder := httptest.NewRecorder()
	oauth.StatusHandler(statusRecorder, httptest.NewRequest(http.MethodGet, statusURL, nil))
	var completed map[string]string
	if err := json.Unmarshal(statusRecorder.Body.Bytes(), &completed); err != nil {
		t.Fatalf("decode status response: %v", err)
	}
	if completed["status"] != "complete" || completed["code"] != "returned-code" {
		t.Fatalf("OAuth completion = %#v", completed)
	}

	consumedRecorder := httptest.NewRecorder()
	oauth.StatusHandler(consumedRecorder, httptest.NewRequest(http.MethodGet, statusURL, nil))
	if consumedRecorder.Code != http.StatusNotFound {
		t.Fatalf("consumed status = %d, want %d", consumedRecorder.Code, http.StatusNotFound)
	}
}

func TestSecurityOriginAllowlist(t *testing.T) {
	if err := InitToken(); err != nil {
		t.Fatalf("InitToken() error = %v", err)
	}
	cases := []struct {
		origin string
		want   int // status when a valid token is supplied
	}{
		{"", http.StatusOK},                        // direct IPC, no Origin
		{"wails://wails", http.StatusOK},           // legacy Wails webview
		{"http://wails.localhost", http.StatusOK},  // WebView2 / current Wails webview
		{"https://wails.localhost", http.StatusOK}, // https variant
		{"http://localhost:5173", http.StatusOK},   // Vite dev server
		{"http://127.0.0.1:34567", http.StatusOK},  // loopback IPv4
		{"https://evil.example.com", http.StatusForbidden},
		{"http://attacker.localhost.evil.com", http.StatusForbidden},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/mock/status", nil)
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		req.Header.Set("X-Sidecar-Token", Token())
		WithSecurity(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("origin %q: status = %d, want %d", tc.origin, rec.Code, tc.want)
		}
	}
}

func TestSecurityAllowsOnlyValidOAuthCallbackWithoutSidecarToken(t *testing.T) {
	resetOAuthSessionsForTest()
	if err := InitToken(); err != nil {
		t.Fatalf("InitToken() error = %v", err)
	}

	startRecorder := httptest.NewRecorder()
	oauth.StartHandler(startRecorder, httptest.NewRequest(http.MethodPost, "/oauth/start", nil))
	var started map[string]string
	if err := json.Unmarshal(startRecorder.Body.Bytes(), &started); err != nil {
		t.Fatalf("decode start response: %v", err)
	}

	handler := WithSecurity(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		oauth.CallbackHandler(w, r)
	}))
	valid := httptest.NewRecorder()
	handler.ServeHTTP(valid, httptest.NewRequest(http.MethodGet, "/oauth/callback?state="+url.QueryEscape(started["state"])+"&code=ok", nil))
	if valid.Code != http.StatusOK {
		t.Fatalf("public callback status = %d, body = %s", valid.Code, valid.Body.String())
	}

	protected := httptest.NewRecorder()
	WithSecurity(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(protected, httptest.NewRequest(http.MethodGet, "/oauth/status?state="+url.QueryEscape(started["state"]), nil))
	if protected.Code != http.StatusUnauthorized {
		t.Fatalf("protected OAuth status = %d, want %d", protected.Code, http.StatusUnauthorized)
	}
}

func TestSecurityQueryTokenRestrictedToStreams(t *testing.T) {
	if err := InitToken(); err != nil {
		t.Fatalf("InitToken() error = %v", err)
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	// GET may carry the token in the query string (EventSource streams).
	getRec := httptest.NewRecorder()
	WithSecurity(ok).ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/sse/stream?token="+Token(), nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET with query token = %d, want %d", getRec.Code, http.StatusOK)
	}

	// A state-changing POST must use the header, never the query string.
	postRec := httptest.NewRecorder()
	WithSecurity(ok).ServeHTTP(postRec, httptest.NewRequest(http.MethodPost, "/storage/put?token="+Token(), nil))
	if postRec.Code != http.StatusUnauthorized {
		t.Fatalf("POST with query token = %d, want %d", postRec.Code, http.StatusUnauthorized)
	}

	// The header still works for POST.
	headerRec := httptest.NewRecorder()
	headerReq := httptest.NewRequest(http.MethodPost, "/storage/put", nil)
	headerReq.Header.Set("X-Sidecar-Token", Token())
	WithSecurity(ok).ServeHTTP(headerRec, headerReq)
	if headerRec.Code != http.StatusOK {
		t.Fatalf("POST with header token = %d, want %d", headerRec.Code, http.StatusOK)
	}
}
