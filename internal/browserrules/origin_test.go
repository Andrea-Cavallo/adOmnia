package browserrules

import (
	"net/http"
	"strings"
	"testing"
)

func TestParseOriginStripsDefaultPort(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw string

		expected string
	}{
		{"https://example.com:443", "https://example.com"},
		{"http://example.com:80", "http://example.com"},
		{"https://example.com:8443", "https://example.com:8443"},
		{"http://localhost:80", "http://localhost"},
		{"HTTPS://EXAMPLE.COM:443/path?q=1", "https://example.com"},
		{"localhost:5173", "http://localhost:5173"},
		{"app.example.com", "http://app.example.com"},
		{"//app.example.com", "http://app.example.com"},
		{"https://[::1]:443/path", "https://[::1]"},
		{"null", "null"},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()
			got, originURL, err := ParseOrigin(tc.raw)
			if err != nil {
				t.Fatalf("ParseOrigin(%q): %v", tc.raw, err)
			}
			if got != tc.expected {
				t.Fatalf("ParseOrigin(%q) = %q, want %q", tc.raw, got, tc.expected)
			}
			if tc.expected == "null" && originURL != nil {
				t.Fatalf("null origin returned URL %v", originURL)
			}
		})
	}
}

func TestParseOriginRejectsInvalidValues(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", "http://", "ftp://example.com", "https://"} {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			if _, _, err := ParseOrigin(raw); err == nil || !strings.Contains(err.Error(), "invalid browser Origin") {
				t.Fatalf("ParseOrigin(%q) error = %v", raw, err)
			}
		})
	}
}

func TestNewContextAddsFetchMetadata(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name          string
		origin        string
		target        string
		wantOrigin    string
		wantSite      string
		wantCORS      bool
		wantCrossSite bool
	}{
		{"same origin", "HTTPS://EXAMPLE.COM:443/path?q=1", "https://example.com/api", "https://example.com", "same-origin", false, false},
		{"same site cross origin", "https://app.example.com", "https://api.example.com/v1", "https://app.example.com", "same-site", true, false},
		{"cross site", "https://app.example.com", "https://api.other.com/v1", "https://app.example.com", "cross-site", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			headers := make(http.Header)
			req := Request{BrowserEmulation: true, BrowserEnforceCORS: true, BrowserOrigin: tc.origin}
			ctx, err := NewContext(req, headers, mustParseURL(t, tc.target), KindFetch)
			if err != nil {
				t.Fatalf("NewContext: %v", err)
			}
			if got := headers.Get("Origin"); got != tc.wantOrigin {
				t.Fatalf("Origin = %q, want %q", got, tc.wantOrigin)
			}
			if got := headers.Get("Sec-Fetch-Site"); got != tc.wantSite {
				t.Fatalf("Sec-Fetch-Site = %q, want %q", got, tc.wantSite)
			}
			if headers.Get("Accept") != "*/*" || headers.Get("Sec-Fetch-Dest") != "empty" || headers.Get("Sec-Fetch-Mode") != "cors" {
				t.Fatalf("fetch metadata missing: %v", headers)
			}
			if ctx.EnforceCORS != tc.wantCORS || ctx.CrossSiteCookie != tc.wantCrossSite {
				t.Fatalf("context = %+v", ctx)
			}
		})
	}
}

func TestNewContextUsesHeaderOriginAndPreservesAccept(t *testing.T) {
	t.Parallel()
	headers := make(http.Header)
	headers.Set("Origin", "localhost:5173")
	headers.Set("Accept", "application/json")
	ctx, err := NewContext(Request{BrowserEmulation: true}, headers, mustParseURL(t, "http://localhost:5173/api"), KindFetch)
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	if ctx.Origin != "http://localhost:5173" || headers.Get("Origin") != ctx.Origin {
		t.Fatalf("origin was not normalized from headers: %+v, %v", ctx, headers)
	}
	if headers.Get("Accept") != "application/json" || headers.Get("Sec-Fetch-Site") != "same-origin" {
		t.Fatalf("headers = %v", headers)
	}
}

func TestNewContextWithoutOriginUsesFetchSiteNone(t *testing.T) {
	t.Parallel()
	headers := make(http.Header)
	ctx, err := NewContext(Request{BrowserEmulation: true}, headers, mustParseURL(t, "https://example.com"), KindFetch)
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	if !ctx.Active || ctx.Origin != "" || headers.Get("Sec-Fetch-Site") != "none" {
		t.Fatalf("context = %+v, headers = %v", ctx, headers)
	}
}

func TestNewContextHandshakeUsesCSPSelfMatching(t *testing.T) {
	t.Parallel()
	headers := make(http.Header)
	ctx, err := NewContext(Request{BrowserEmulation: true, BrowserOrigin: "http://example.com:443"}, headers, mustParseURL(t, "https://example.com/socket"), KindHandshake)
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	if ctx.CrossOrigin || headers.Get("Sec-Fetch-Site") != "" {
		t.Fatalf("handshake context = %+v, headers = %v", ctx, headers)
	}
}

func TestNewContextRejectsMissingOriginForEnforcement(t *testing.T) {
	t.Parallel()
	for _, req := range []Request{{BrowserEnforceCORS: true}, {BrowserEnforceCSP: true}} {
		if _, err := NewContext(req, make(http.Header), mustParseURL(t, "https://example.com"), KindFetch); err == nil || !strings.Contains(err.Error(), "requires an Origin") {
			t.Fatalf("NewContext(%+v) error = %v", req, err)
		}
	}
}

func TestNewContextInactiveDoesNotChangeHeaders(t *testing.T) {
	t.Parallel()
	headers := make(http.Header)
	headers.Set("Accept", "application/json")
	ctx, err := NewContext(Request{}, headers, mustParseURL(t, "https://example.com"), KindFetch)
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	if ctx.Active || headers.Get("Origin") != "" || headers.Get("Accept") != "application/json" || headers.Get("Sec-Fetch-Site") != "" {
		t.Fatalf("inactive context = %+v, headers = %v", ctx, headers)
	}
}

func TestNewContextRejectsNilHeadersWhenActive(t *testing.T) {
	t.Parallel()
	req := Request{BrowserEmulation: true}
	if _, err := NewContext(req, nil, mustParseURL(t, "https://example.com"), KindFetch); err == nil {
		t.Fatal("active browser emulation with nil headers must return an error")
	}
	if _, err := NewContext(Request{}, nil, mustParseURL(t, "https://example.com"), KindFetch); err != nil {
		t.Fatalf("inactive request must accept nil headers: %v", err)
	}
}

func TestOriginsMatchUsesEffectivePorts(t *testing.T) {
	t.Parallel()
	if !OriginsMatch(mustParseURL(t, "https://example.com"), mustParseURL(t, "https://example.com:443/a")) {
		t.Fatal("default port must not change origin")
	}
	if OriginsMatch(mustParseURL(t, "http://example.com"), mustParseURL(t, "https://example.com")) {
		t.Fatal("scheme change must change origin")
	}
	if OriginsMatch(nil, mustParseURL(t, "https://example.com")) {
		t.Fatal("nil URL cannot match")
	}
}
