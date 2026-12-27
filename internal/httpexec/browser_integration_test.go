// Response-side integration tests for the browser send path: the wire contract
// of the additive fields, CORS checks on the actual response, credential rules
// and the Sec-Fetch metadata. They drive Execute against hermetic httptest
// servers.

package httpexec

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// browserReq is the baseline emulated request: GET with redirects followed.
func browserReq(target string) HTTPExecRequest {
	return HTTPExecRequest{Method: http.MethodGet, URL: target, FollowRedirects: true, TimeoutMs: 10000}
}

func executeOK(t *testing.T, req HTTPExecRequest) HTTPExecResponse {
	t.Helper()
	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	return resp
}

func TestBrowserJSONFieldsAreOptIn(t *testing.T) {
	plain := marshalRequest(t, HTTPExecRequest{Method: "GET", URL: "http://example.test"})
	for _, key := range []string{"browserEmulation", "browserOrigin", "browserWithCredentials", "browserEnforceCORS", "browserEnforceCSP", "browserCSP"} {
		if strings.Contains(plain, key) {
			t.Fatalf("zero request must not serialize %q: %s", key, plain)
		}
	}
	plainResp := mustJSON(HTTPExecResponse{Status: 200, Body: "ok"})
	for _, key := range []string{"warnings", "browserHiddenHeaders"} {
		if strings.Contains(plainResp, key) {
			t.Fatalf("plain response must not serialize %q: %s", key, plainResp)
		}
	}
	full := marshalRequest(t, HTTPExecRequest{
		Method: "GET", URL: "http://example.test",
		BrowserEmulation: true, BrowserOrigin: "https://app.example.com",
		BrowserWithCredentials: true, BrowserEnforceCORS: true, BrowserEnforceCSP: true,
		BrowserCSP: "connect-src 'self'",
	})
	for _, want := range []string{`"browserEmulation":true`, `"browserOrigin":"https://app.example.com"`, `"browserWithCredentials":true`, `"browserEnforceCORS":true`, `"browserEnforceCSP":true`, `"browserCSP":"connect-src 'self'"`} {
		if !strings.Contains(full, want) {
			t.Fatalf("browser request missing %s: %s", want, full)
		}
	}
}

func TestActualResponseMissingAllowCredentialsForCredentialedRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserWithCredentials = true
	req.BrowserEnforceCORS = true

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "CORS_ERR" || !strings.Contains(resp.Error.Message, "missing Access-Control-Allow-Credentials") {
		t.Fatalf("expected credentialed actual response without ACAC to fail, got %+v", resp.Error)
	}
	if resp.Status != http.StatusOK {
		t.Fatalf("expected the actual response status on the error, got %d", resp.Status)
	}
}

func TestCookieIncludedOnCrossOriginWithCredentials(t *testing.T) {
	var gotCookie string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCookie = r.Header.Get("Cookie")
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserWithCredentials = true
	req.BrowserEnforceCORS = true
	req.Headers = map[string]string{"Cookie": "session=abc"}

	executeOK(t, req)
	if !strings.Contains(gotCookie, "session=abc") {
		t.Fatalf("expected user-set Cookie to be sent with credentials, got %q", gotCookie)
	}
}

func TestCrossOriginWithoutCredentialsDropsCookies(t *testing.T) {
	var gotCookie string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCookie = r.Header.Get("Cookie")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEmulation = true
	req.Headers = map[string]string{"Cookie": "session=abc"}

	executeOK(t, req)
	if gotCookie != "" {
		t.Fatalf("cross-origin send without credentials mode must drop the Cookie header, got %q", gotCookie)
	}

	// Same-origin control: the explicit header travels when the origin matches.
	req.BrowserOrigin = server.URL
	executeOK(t, req)
	if gotCookie != "session=abc" {
		t.Fatalf("same-origin send must keep the explicit Cookie header, got %q", gotCookie)
	}
}

func TestCORSEnforceDoesNotEatNonBrowserHeadersOnSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.Header().Set("X-Custom-Response", "preserved")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	resp := executeOK(t, req)
	if resp.Headers["X-Custom-Response"] != "preserved" {
		t.Fatalf("expected X-Custom-Response in response headers, got %v", resp.Headers)
	}
	if resp.Body != "ok" {
		t.Fatalf("expected body preserved when CORS passes, got %q", resp.Body)
	}
	// The header is still returned (adOmnia is a debugging tool), but reported
	// as hidden from page script under the emulated CORS policy.
	found := false
	for _, name := range resp.BrowserHiddenHeaders {
		if strings.EqualFold(name, "X-Custom-Response") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected X-Custom-Response in browserHiddenHeaders, got %v", resp.BrowserHiddenHeaders)
	}
}

func TestBrowserEmulationSetsSecFetchSiteSameOrigin(t *testing.T) {
	var gotSite string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSite = r.Header.Get("Sec-Fetch-Site")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserEmulation = true
	req.BrowserOrigin = server.URL

	executeOK(t, req)
	if gotSite != "same-origin" {
		t.Fatalf("expected Sec-Fetch-Site=same-origin, got %q", gotSite)
	}
}

func TestBrowserEmulationSetsSecFetchSiteNoneWhenOriginUnset(t *testing.T) {
	var gotSite string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSite = r.Header.Get("Sec-Fetch-Site")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserEmulation = true

	executeOK(t, req)
	if gotSite != "none" {
		t.Fatalf("expected Sec-Fetch-Site=none when origin unset, got %q", gotSite)
	}
}

func TestContentTypeTextPlainWithCharsetSkipsPreflight(t *testing.T) {
	var optionsCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			optionsCount.Add(1)
			w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
			w.Header().Set("Access-Control-Allow-Methods", "POST")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.Method = http.MethodPost
	req.Body = "hello"
	req.Headers = map[string]string{"Content-Type": "text/plain; charset=utf-8"}
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	executeOK(t, req)
	if optionsCount.Load() != 0 {
		t.Fatalf("text/plain POST with charset must not preflight, got %d", optionsCount.Load())
	}
}

func TestPoolExecuteAppliesBrowserEmulation(t *testing.T) {
	var gotSite string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSite = r.Header.Get("Sec-Fetch-Site")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	pool := NewPool(2)
	defer pool.Close()
	req := browserReq(server.URL)
	req.BrowserEmulation = true
	req.BrowserOrigin = server.URL
	resp, _ := pool.Execute(t.Context(), req)
	if resp.Error != nil {
		t.Fatalf("pool send failed: %+v", resp.Error)
	}
	if gotSite != "same-origin" {
		t.Fatalf("expected Sec-Fetch-Site=same-origin through the pool, got %q", gotSite)
	}
}
