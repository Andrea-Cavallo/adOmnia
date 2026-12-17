package oauth

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func serve(t *testing.T, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func start(t *testing.T) string {
	t.Helper()
	rec := serve(t, http.MethodPost, "/oauth/start")
	if rec.Code != http.StatusOK {
		t.Fatalf("start status = %d", rec.Code)
	}
	var out map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out["state"]) != 64 {
		t.Fatalf("state = %q", out["state"])
	}
	if out["redirectUri"] != "http://127.0.0.1:4567/oauth/callback" {
		t.Fatalf("redirectUri = %q", out["redirectUri"])
	}
	return out["state"]
}

func status(t *testing.T, state string) (int, map[string]string) {
	t.Helper()
	rec := serve(t, http.MethodGet, "/oauth/status?state="+url.QueryEscape(state))
	var out map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func setup(t *testing.T) {
	t.Helper()
	ResetSessions()
	SetServerPort(4567)
	t.Cleanup(ResetSessions)
}

func TestMethodGuards(t *testing.T) {
	setup(t)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/oauth/start"},
		{http.MethodPost, "/oauth/callback"},
		{http.MethodPost, "/oauth/status"},
	} {
		if rec := serve(t, tc.method, tc.path); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d", tc.method, tc.path, rec.Code)
		}
	}
}

func TestFlowComplete(t *testing.T) {
	setup(t)
	state := start(t)

	code, out := status(t, state)
	if code != http.StatusOK || out["status"] != "pending" {
		t.Fatalf("pending status = %d %v", code, out)
	}

	rec := serve(t, http.MethodGet, "/oauth/callback?state="+state+"&code=abc123")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Authorization complete") {
		t.Fatalf("callback = %d %s", rec.Code, rec.Body.String())
	}

	code, out = status(t, state)
	if code != http.StatusOK || out["status"] != "complete" || out["code"] != "abc123" {
		t.Fatalf("complete status = %d %v", code, out)
	}
	// The completed session is consumed.
	if code, _ = status(t, state); code != http.StatusNotFound {
		t.Fatalf("second status = %d, want 404", code)
	}
}

func TestFlowErrors(t *testing.T) {
	tests := []struct {
		name, query, wantErr string
	}{
		{"provider error", "&error=access_denied", "access_denied"},
		{"error description wins", "&error=access_denied&error_description=%3Cb%3Enope%3C%2Fb%3E", "<b>nope</b>"},
		{"no code", "", "Authorization provider returned no code."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setup(t)
			state := start(t)
			rec := serve(t, http.MethodGet, "/oauth/callback?state="+state+tc.query)
			body := rec.Body.String()
			if !strings.Contains(body, "Authorization failed") {
				t.Fatalf("callback body = %s", body)
			}
			if strings.Contains(body, "<b>nope") {
				t.Fatalf("callback body not escaped: %s", body)
			}
			code, out := status(t, state)
			if code != http.StatusOK || out["status"] != "error" || out["error"] != tc.wantErr {
				t.Fatalf("status = %d %v", code, out)
			}
		})
	}
}

func TestUnknownState(t *testing.T) {
	setup(t)
	if rec := serve(t, http.MethodGet, "/oauth/callback?state=nope&code=x"); rec.Code != http.StatusBadRequest {
		t.Fatalf("callback unknown = %d", rec.Code)
	}
	if code, _ := status(t, "nope"); code != http.StatusNotFound {
		t.Fatalf("status unknown = %d", code)
	}
}

func TestExpiredSessionsAreRemoved(t *testing.T) {
	setup(t)
	oauthSessionsMu.Lock()
	oauthSessions["old"] = oauthAuthorizationSession{ExpiresAt: time.Now().Add(-time.Minute)}
	oauthSessions["fresh"] = oauthAuthorizationSession{ExpiresAt: time.Now().Add(time.Minute)}
	oauthSessionsMu.Unlock()

	if code, _ := status(t, "old"); code != http.StatusNotFound {
		t.Fatalf("expired session status = %d", code)
	}
	oauthSessionsMu.Lock()
	_, oldOK := oauthSessions["old"]
	_, freshOK := oauthSessions["fresh"]
	oauthSessionsMu.Unlock()
	if oldOK || !freshOK {
		t.Fatalf("old=%v fresh=%v", oldOK, freshOK)
	}
}
