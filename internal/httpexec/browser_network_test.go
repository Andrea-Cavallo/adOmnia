// Origin, CSP and network-warning integration tests for the browser send path:
// origin parsing and validation, connect-src enforcement, mixed-content
// blocking and Local Network Access warnings, against hermetic httptest servers.

package httpexec

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCSPDefaultSrcFallbackWhenConnectSrcAbsent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCSP = true
	req.BrowserCSP = "default-src https://allowed.example.com"

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "CSP_ERR" || !strings.Contains(resp.Error.Message, "violates default-src") {
		t.Fatalf("expected default-src fallback to block, got %+v", resp.Error)
	}
}

func TestCSPConnectSrcOverridesDefaultSrc(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	target := strings.TrimPrefix(server.URL, "http://")

	req := browserReq(server.URL)
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCSP = true
	req.BrowserCSP = fmt.Sprintf("default-src 'none'; connect-src http://%s", target)

	executeOK(t, req)
}

func TestCSPNoneBlocksEverything(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCSP = true
	req.BrowserCSP = "connect-src 'none'"

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "CSP_ERR" {
		t.Fatalf("'none' must block, got %+v", resp.Error)
	}
}

func TestCSPMalformedPolicyDoesNotPanic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCSP = true
	req.BrowserCSP = ";;;;   ;;invalid syntax %^&* ;;"

	// A policy without connect-src/default-src restricts nothing.
	executeOK(t, req)
}

func TestEmptyOriginRejectedWhenCORSOrCSPEnforced(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserEnforceCORS = true

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "BROWSER_ERR" || !strings.Contains(resp.Error.Message, "browser emulation requires an Origin") {
		t.Fatalf("expected error about missing Origin, got %+v", resp.Error)
	}
}

func TestInvalidOriginRejected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserEnforceCORS = true
	req.BrowserOrigin = "http://"

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "BROWSER_ERR" || !strings.Contains(resp.Error.Message, "invalid browser Origin") {
		t.Fatalf("expected invalid origin error, got %+v", resp.Error)
	}
}

func TestSchemelessOriginAccepted(t *testing.T) {
	var gotOrigin string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotOrigin = r.Header.Get("Origin")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserEmulation = true
	req.BrowserOrigin = "localhost:5173"

	executeOK(t, req)
	if gotOrigin != "http://localhost:5173" {
		t.Fatalf("expected scheme-less origin to default to http://, got %q", gotOrigin)
	}
}

func TestFTPOriginRejected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserEnforceCORS = true
	req.BrowserOrigin = "ftp://example.com"

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "BROWSER_ERR" || !strings.Contains(resp.Error.Message, "Use http:// or https://") {
		t.Fatalf("expected ftp:// origin rejected, got %+v", resp.Error)
	}
}

func TestNullOriginCSPSelfBlocks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserOrigin = "null"
	req.BrowserEnforceCSP = true
	req.BrowserCSP = "connect-src 'self'"

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "CSP_ERR" {
		t.Fatalf("null origin should NOT match 'self', got %+v", resp.Error)
	}
}

// mixedContentReq targets a public-looking host dialed to the test server
// through the hosts map, so the mixed-content rules see a non-local http
// target while the test stays hermetic.
func mixedContentReq(t *testing.T, server *httptest.Server) HTTPExecRequest {
	t.Helper()
	port := strings.TrimPrefix(server.URL, "http://127.0.0.1:")
	req := browserReq("http://example.test:" + port + "/")
	req.HostsMap = []HostMapEntry{{Host: "example.test", IP: "127.0.0.1", Enabled: true}}
	req.BrowserOrigin = "https://app.example.com"
	return req
}

func TestMixedContentBlockedWhenEnforced(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := mixedContentReq(t, server)
	req.BrowserEnforceCORS = true

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "BROWSER_ERR" || !strings.Contains(resp.Error.Message, "Mixed Content") {
		t.Fatalf("expected mixed content to block, got %+v", resp.Error)
	}
}

func TestMixedContentWarnsWhenNotEnforced(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	req := mixedContentReq(t, server)
	req.BrowserEmulation = true

	resp := executeOK(t, req)
	warnings := strings.Join(resp.Warnings, "\n")
	if !strings.Contains(warnings, "Mixed Content") || !strings.Contains(warnings, "adOmnia sent it") {
		t.Fatalf("expected a mixed-content warning for the unenforced send, got:\n%s", warnings)
	}
}

func TestLocalNetworkAccessWarnsFromPublicOrigin(t *testing.T) {
	var gotHost string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost = r.Host
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	// localhost is a loopback target: exempt from mixed content, but a public
	// page reaching it is exactly the Local Network Access scenario.
	target := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)

	req := browserReq(target)
	req.BrowserEmulation = true
	req.BrowserOrigin = "https://app.example.com"

	resp := executeOK(t, req)
	if gotHost == "" {
		t.Fatal("the request must reach the loopback target")
	}
	warnings := strings.Join(resp.Warnings, "\n")
	if !strings.Contains(warnings, "Local Network Access") {
		t.Fatalf("expected an LNA warning for a public page reaching loopback, got:\n%s", warnings)
	}
	if strings.Contains(warnings, "Mixed Content") {
		t.Fatalf("loopback targets are exempt from mixed content, got:\n%s", warnings)
	}
}

// TestPreflightRunsAgainOnARedirectHop proves the redirect policy preflights a
// hop that needs it: a cross-origin JSON POST answered with a 307 keeps method
// and body, so the hop target gets its own OPTIONS before the replayed POST.
