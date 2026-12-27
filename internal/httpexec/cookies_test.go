package httpexec

import (
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"
)

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	return u
}

func TestTrackedCookieJarRecordsMetadata(t *testing.T) {
	jar := newTrackedCookieJar()
	u := mustURL(t, "https://app.example.com/login")
	jar.SetCookies(u, []*http.Cookie{
		{Name: "sid", Value: "abc", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode},
		{Name: "pref", Value: "dark", Path: "/", SameSite: http.SameSiteLaxMode},
	})

	meta := jar.CookiesWithMeta(mustURL(t, "https://app.example.com/"))
	if len(meta) != 2 {
		t.Fatalf("expected 2 cookies with metadata, got %+v", meta)
	}
	byName := map[string]int{}
	for i, c := range meta {
		byName[c.Name] = i
	}
	sid := meta[byName["sid"]]
	if sid.SameSite != "strict" || !sid.Secure || !sid.HTTPOnly || !sid.HostOnly || sid.Domain != "app.example.com" || sid.Path != "/" {
		t.Fatalf("sid metadata = %+v", sid)
	}
	if pref := meta[byName["pref"]]; pref.SameSite != "lax" || pref.Secure {
		t.Fatalf("pref metadata = %+v", pref)
	}

	// Plain sends still see the standard jar view: name and value only.
	plain := jar.Cookies(mustURL(t, "https://app.example.com/"))
	if len(plain) != 2 || plain[0].Value == "" {
		t.Fatalf("plain Cookies = %+v", plain)
	}
}

func TestTrackedCookieJarDomainAndPathMatching(t *testing.T) {
	jar := newTrackedCookieJar()
	jar.SetCookies(mustURL(t, "https://app.example.com/"), []*http.Cookie{
		{Name: "host", Value: "1", Path: "/"},
		{Name: "domain", Value: "2", Path: "/", Domain: "example.com"},
		{Name: "deep", Value: "3", Path: "/api"},
	})

	// Host-only cookie stays on the exact host; the domain cookie reaches
	// subdomains; the path cookie only matches under /api.
	meta := jar.CookiesWithMeta(mustURL(t, "https://app.example.com/api/x"))
	names := map[string]bool{}
	for _, c := range meta {
		names[c.Name] = true
	}
	if !names["host"] || !names["domain"] || !names["deep"] {
		t.Fatalf("expected all three on /api/x, got %+v", meta)
	}
	meta = jar.CookiesWithMeta(mustURL(t, "https://other.example.com/"))
	names = map[string]bool{}
	for _, c := range meta {
		names[c.Name] = true
	}
	if names["host"] || !names["domain"] || names["deep"] {
		t.Fatalf("subdomain matching wrong: %+v", meta)
	}
	meta = jar.CookiesWithMeta(mustURL(t, "https://app.example.com/other"))
	for _, c := range meta {
		if c.Name == "deep" {
			t.Fatalf("path cookie leaked outside /api: %+v", meta)
		}
	}
}

func TestTrackedCookieJarExpiryAndDeletion(t *testing.T) {
	jar := newTrackedCookieJar()
	u := mustURL(t, "https://app.example.com/")
	jar.SetCookies(u, []*http.Cookie{
		{Name: "gone", Value: "1", Path: "/", MaxAge: -1},
		{Name: "short", Value: "2", Path: "/", MaxAge: 3600},
		{Name: "session", Value: "3", Path: "/"},
	})
	meta := jar.CookiesWithMeta(u)
	if len(meta) != 2 {
		t.Fatalf("MaxAge<0 must delete and never record, got %+v", meta)
	}
	for _, c := range meta {
		if c.Name == "short" && (c.Session || c.ExpiresAt <= time.Now().UnixMilli()) {
			t.Fatalf("MaxAge cookie must carry a future expiry: %+v", c)
		}
		if c.Name == "session" && !c.Session {
			t.Fatalf("cookie without expiry must be a session cookie: %+v", c)
		}
	}

	// A past Expires deletes an existing cookie.
	jar.SetCookies(u, []*http.Cookie{{Name: "short", Value: "2", Path: "/", Expires: time.Now().Add(-time.Hour)}})
	for _, c := range jar.CookiesWithMeta(u) {
		if c.Name == "short" {
			t.Fatalf("expired cookie must be deleted: %+v", c)
		}
	}
}

func TestTrackedCookieJarRejectsForeignDomain(t *testing.T) {
	jar := newTrackedCookieJar()
	// A response from app.example.com cannot set a cookie for other.com.
	jar.SetCookies(mustURL(t, "https://app.example.com/"), []*http.Cookie{
		{Name: "evil", Value: "1", Path: "/", Domain: "other.com"},
	})
	if meta := jar.CookiesWithMeta(mustURL(t, "https://other.com/")); len(meta) != 0 {
		t.Fatalf("foreign-domain cookie must not be recorded: %+v", meta)
	}
}

// TestTrackedCookieJarConcurrentAccess exercises the jar lock the way parallel
// batch sends would; run with -race.
func TestTrackedCookieJarConcurrentAccess(t *testing.T) {
	jar := newTrackedCookieJar()
	u := mustURL(t, "https://app.example.com/")
	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Go(func() {
			for i := range 50 {
				jar.SetCookies(u, []*http.Cookie{{Name: fmt.Sprintf("c-%d-%d", worker, i), Value: "v", Path: "/", SameSite: http.SameSiteLaxMode}})
				_ = jar.Cookies(u)
				_ = jar.CookiesWithMeta(u)
			}
		})
	}
	wg.Wait()
	if meta := jar.CookiesWithMeta(u); len(meta) != 8*50 {
		t.Fatalf("expected 400 cookies, got %d", len(meta))
	}
}
