package browserrules

import (
	"net/url"
	"strings"
	"testing"
)

func TestCookieSitesMatchClassification(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		origin string
		target string
		want   bool
	}{
		{"same origin", "https://app.example.com", "https://app.example.com/api", true},
		{"sibling subdomains same scheme", "https://app.example.com", "https://api.example.com/v1", true},
		{"different ports localhost", "http://localhost:5173", "http://localhost:8080/api", true},
		{"different ports loopback IP", "http://127.0.0.1:5173", "http://127.0.0.1:8080/api", true},
		{"localhost vs loopback IP", "http://localhost:5173", "http://127.0.0.1:8080/api", false},
		{"scheme mismatch same host", "http://app.example.com", "https://app.example.com/api", false},
		{"scheme mismatch sibling subdomain", "https://app.example.com", "http://api.example.com/api", false},
		{"different registrable domains", "https://app.example.com", "https://api.other.com/api", false},
		{"public suffix sibling domains", "https://a.github.io", "https://b.github.io/api", false},
		{"HTTPS origin to WSS same site", "https://app.example.com", "wss://ws.example.com/live", true},
		{"HTTPS origin to WS cross site", "https://app.example.com", "ws://ws.example.com/live", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := CookieSitesMatch(mustParseURL(t, tc.origin), mustParseURL(t, tc.target))
			if got != tc.want {
				t.Fatalf("CookieSitesMatch(%q, %q) = %v, want %v", tc.origin, tc.target, got, tc.want)
			}
		})
	}
}

func TestCheckCookieSend(t *testing.T) {
	t.Parallel()
	httpsTarget := mustParseURL(t, "https://api.example.com")
	httpTarget := mustParseURL(t, "http://api.example.com")
	cases := []struct {
		name      string
		cookie    Cookie
		target    *url.URL
		crossSite bool
		want      string
	}{
		{"strict cross site", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "strict", Secure: true}, httpsTarget, true, "SameSite attribute is Strict"},
		{"lax cross site", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "lax", Secure: true}, httpsTarget, true, "SameSite attribute is Lax"},
		{"default cross site", Cookie{Name: "sid", Value: "do-not-expose", Secure: true}, httpsTarget, true, "no SameSite attribute"},
		{"none without secure", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "none"}, httpsTarget, true, "SameSite=None requires the Secure"},
		{"none secure cross site HTTPS", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "none", Secure: true}, httpsTarget, true, ""},
		{"none secure cross site HTTP", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "none", Secure: true}, httpTarget, true, "Secure requires HTTPS"},
		{"strict same site", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "strict", Secure: true}, httpsTarget, false, ""},
		{"none insecure same site", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "none"}, httpsTarget, false, "SameSite=None requires the Secure"},
		{"same site value ignores case and space", Cookie{Name: "sid", Value: "do-not-expose", SameSite: " Strict ", Secure: true}, httpsTarget, true, "SameSite attribute is Strict"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reason := CheckCookieSend(tc.cookie, tc.target, tc.crossSite)
			if tc.want == "" && reason != "" {
				t.Fatalf("unexpected blocking reason: %q", reason)
			}
			if tc.want != "" && !strings.Contains(reason, tc.want) {
				t.Fatalf("reason = %q, want substring %q", reason, tc.want)
			}
			if strings.Contains(reason, tc.cookie.Value) {
				t.Fatalf("reason exposed cookie value: %q", reason)
			}
		})
	}
}

func TestCheckCookieReceive(t *testing.T) {
	t.Parallel()
	httpsTarget := mustParseURL(t, "https://api.example.com")
	httpTarget := mustParseURL(t, "http://api.example.com")
	if reason := CheckCookieReceive(nil, httpsTarget, true); reason != "" {
		t.Fatalf("nil cookie returned %q", reason)
	}
	if reason := CheckCookieReceive(&Cookie{}, httpsTarget, true); reason != "" {
		t.Fatalf("unnamed cookie returned %q", reason)
	}
	cases := []struct {
		name      string
		cookie    Cookie
		target    *url.URL
		crossSite bool
		want      string
	}{
		{"strict cross site", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "strict", Secure: true}, httpsTarget, true, "SameSite attribute is Strict"},
		{"lax cross site", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "lax", Secure: true}, httpsTarget, true, "SameSite attribute is Lax"},
		{"default cross site", Cookie{Name: "sid", Value: "do-not-expose", Secure: true}, httpsTarget, true, "no SameSite attribute"},
		{"strict same site", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "strict", Secure: true}, httpsTarget, false, ""},
		{"none insecure same site", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "none"}, httpsTarget, false, "SameSite=None requires the Secure"},
		{"none secure HTTP", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "none", Secure: true}, httpTarget, false, "Secure requires HTTPS"},
		{"none secure HTTPS", Cookie{Name: "sid", Value: "do-not-expose", SameSite: "none", Secure: true}, httpsTarget, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reason := CheckCookieReceive(&tc.cookie, tc.target, tc.crossSite)
			if tc.want == "" && reason != "" {
				t.Fatalf("unexpected blocking reason: %q", reason)
			}
			if tc.want != "" && !strings.Contains(reason, tc.want) {
				t.Fatalf("reason = %q, want substring %q", reason, tc.want)
			}
			if strings.Contains(reason, tc.cookie.Value) {
				t.Fatalf("reason exposed cookie value: %q", reason)
			}
		})
	}
}

func TestContextIsCrossSite(t *testing.T) {
	t.Parallel()
	ctx := contextForOrigin(t, "https://app.example.com")
	sameSiteTarget := mustParseURL(t, "https://api.example.com/v1")
	if ctx.IsCrossSite(sameSiteTarget) {
		t.Fatal("sibling subdomain must be same-site")
	}
	if !ctx.IsCrossSite(mustParseURL(t, "https://other.com")) {
		t.Fatal("different registrable domain must be cross-site")
	}
	inactive := ctx
	inactive.Active = false
	if inactive.IsCrossSite(mustParseURL(t, "https://other.com")) {
		t.Fatal("inactive context must not block cookies")
	}
	withoutOrigin := ctx
	withoutOrigin.Origin = ""
	if withoutOrigin.IsCrossSite(mustParseURL(t, "https://other.com")) {
		t.Fatal("context without an origin must not block cookies")
	}
	tainted := ctx
	tainted.CrossSiteCookie = true
	if !tainted.IsCrossSite(sameSiteTarget) {
		t.Fatal("tainted context must remain cross-site")
	}
	nullContext := contextForOrigin(t, "null")
	if !nullContext.IsCrossSite(sameSiteTarget) {
		t.Fatal("null origin must be cross-site for cookies")
	}
	var nilContext *Context
	if nilContext.IsCrossSite(sameSiteTarget) {
		t.Fatal("nil context must not block cookies")
	}
}
