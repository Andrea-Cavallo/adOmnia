package browserrules

import (
	"net/http"
	"strings"
	"testing"
)

func cspReason(t *testing.T, policy, origin, target string) string {
	t.Helper()
	req := Request{BrowserEnforceCSP: true, BrowserOrigin: origin, BrowserCSP: policy}
	targetURL := mustParseURL(t, target)
	ctx, err := NewContext(req, make(http.Header), targetURL, KindFetch)
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	return CheckCSP(req, targetURL, ctx)
}

func TestCheckCSPDirectives(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		policy string
		origin string
		target string
		want   string
	}{
		{"default src fallback", "default-src https://allowed.example.com", "https://app.example.com", "https://api.example.com", "violates default-src"},
		{"connect src overrides default", "default-src 'none'; connect-src https://api.example.com", "https://app.example.com", "https://api.example.com/x", ""},
		{"none blocks", "connect-src 'none'", "https://app.example.com", "https://api.example.com", "violates connect-src"},
		{"none mixed with sources blocks", "connect-src 'NONE' https://api.example.com", "https://app.example.com", "https://api.example.com", "violates connect-src"},
		{"self keyword ignores case", "connect-src 'SELF'", "https://app.example.com", "https://app.example.com/api", ""},
		{"self rejects another host", "connect-src 'Self'", "https://app.example.com", "https://other.example.com/api", "violates connect-src"},
		{"subdomain wildcard matches nested host", "connect-src https://*.example.com", "https://app.example.com", "https://api.team.example.com/x", ""},
		{"subdomain wildcard rejects apex", "connect-src https://*.example.com", "https://app.example.com", "https://example.com/x", "violates connect-src"},
		{"subdomain wildcard rejects other host", "connect-src https://*.example.com", "https://app.example.com", "https://other.com/x", "violates connect-src"},
		{"port wildcard matches", "connect-src https://example.com:*", "https://app.example.com", "https://example.com:8443/x", ""},
		{"explicit port rejects default", "connect-src https://example.com:8443", "https://app.example.com", "https://example.com/x", "violates connect-src"},
		{"wildcard allows HTTP", "connect-src *", "https://app.example.com", "http://api.example.com/x", ""},
		{"wildcard allows HTTPS", "connect-src *", "https://app.example.com", "https://api.example.com/x", ""},
		{"WS scheme allows WSS", "connect-src ws:", "https://app.example.com", "wss://socket.example.com/x", ""},
		{"HTTP source allows HTTPS target", "connect-src http://api.example.com", "http://app.example.com", "https://api.example.com/data", ""},
		{"HTTP scheme allows HTTPS target", "connect-src http:", "http://app.example.com", "https://api.example.com/data", ""},
		{"HTTPS source rejects HTTP target", "connect-src https://api.example.com", "https://app.example.com", "http://api.example.com/data", "violates connect-src"},
		{"malformed policy does not panic", ";;;;   ;;invalid syntax %^&* ;;", "https://app.example.com", "https://api.example.com", ""},
		{"unrelated directive allows", "img-src 'none'", "https://app.example.com", "https://api.example.com", ""},
		{"first duplicate directive wins", "connect-src 'none'; connect-src *", "https://app.example.com", "https://api.example.com", "violates connect-src"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			msg := cspReason(t, tc.policy, tc.origin, tc.target)
			if tc.want == "" && msg != "" {
				t.Fatalf("unexpected blocking reason: %q", msg)
			}
			if tc.want != "" && !strings.Contains(msg, tc.want) {
				t.Fatalf("message = %q, want substring %q", msg, tc.want)
			}
		})
	}
}

func TestCheckCSPRequiresPolicyAndHTTPOrigin(t *testing.T) {
	t.Parallel()
	if msg := cspReason(t, "", "https://app.example.com", "https://api.example.com"); !strings.Contains(msg, "requires a Content-Security-Policy") {
		t.Fatalf("empty policy message = %q", msg)
	}
	if msg := cspReason(t, "connect-src 'self'", "null", "https://api.example.com"); !strings.Contains(msg, "requires an http:// or https:// browser Origin") {
		t.Fatalf("null origin message = %q", msg)
	}
	req := Request{}
	if msg := CheckCSP(req, mustParseURL(t, "https://api.example.com"), Context{}); msg != "" {
		t.Fatalf("disabled CSP returned %q", msg)
	}
}

func TestNewContextHandshakeAllowsSecureWebSocketSelf(t *testing.T) {
	t.Parallel()
	req := Request{BrowserEmulation: true, BrowserEnforceCSP: true, BrowserOrigin: "https://app.example.com", BrowserCSP: "connect-src 'self'"}
	target := mustParseURL(t, "wss://app.example.com/socket")
	ctx, err := NewContext(req, make(http.Header), target, KindHandshake)
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	if ctx.CrossOrigin {
		t.Fatal("HTTPS origin and WSS target on port 443 must match for handshake")
	}
	if msg := CheckCSP(req, target, ctx); msg != "" {
		t.Fatalf("unexpected CSP blocking reason: %q", msg)
	}
}
