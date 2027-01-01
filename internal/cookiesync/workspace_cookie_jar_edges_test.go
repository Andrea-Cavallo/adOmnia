package cookiesync

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func findJarEdgeCookie(cookies []Cookie, name string) *Cookie {
	for index := range cookies {
		if cookies[index].Name == name {
			return &cookies[index]
		}
	}
	return nil
}

// newJarEdgeClock anchors the shared fake clock at the real current time.
// Expiries derived from the fake clock must stay in the future for the
// standard library jar, which always reads the real clock: a persistent
// cookie dated in the past is refused by workspaceCookieAccepted and the
// commit is silently retained. Session-only tests can keep newFakeClock.
func newJarEdgeClock() *fakeClock {
	clock := newFakeClock()
	clock.now = time.Now()
	return clock
}

func TestNormalizeWorkspaceCookieDefaultsAndRejectsInvalidInput(t *testing.T) {
	now := time.Unix(1700000000, 0)
	for _, test := range []struct {
		name     string
		cookie   Cookie
		wantPath string
		wantErr  bool
	}{
		{name: "empty path becomes root", cookie: Cookie{Name: "a", Value: "v", Domain: "example.com"}, wantPath: "/"},
		{name: "relative path gains slash", cookie: Cookie{Name: "a", Value: "v", Domain: "example.com", Path: "account"}, wantPath: "/account"},
		{name: "absolute path kept", cookie: Cookie{Name: "a", Value: "v", Domain: "example.com", Path: "/account"}, wantPath: "/account"},
		{name: "empty name", cookie: Cookie{Value: "v", Domain: "example.com"}, wantErr: true},
		{name: "empty domain", cookie: Cookie{Name: "a", Value: "v"}, wantErr: true},
		{name: "name with separator", cookie: Cookie{Name: "a=b", Value: "v", Domain: "example.com"}, wantErr: true},
		{name: "value with newline", cookie: Cookie{Name: "a", Value: "v\r\nx", Domain: "example.com"}, wantErr: true},
		{name: "path with carriage return", cookie: Cookie{Name: "a", Value: "v", Domain: "example.com", Path: "/a\rb"}, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			normalized, err := normalizeWorkspaceCookie(test.cookie, now)
			if test.wantErr {
				if err == nil {
					t.Fatalf("normalizeWorkspaceCookie(%+v) succeeded", test.cookie)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalizeWorkspaceCookie: %v", err)
			}
			if normalized.Path != test.wantPath {
				t.Fatalf("path = %q, want %q", normalized.Path, test.wantPath)
			}
			if normalized.CreatedAt != now.UnixMilli() || normalized.UpdatedAt != now.UnixMilli() {
				t.Fatalf("timestamps = %+v", normalized)
			}
		})
	}
	// A session flag or a missing expiry always collapses to a session cookie.
	session, err := normalizeWorkspaceCookie(Cookie{Name: "a", Value: "v", Domain: "example.com", Session: true, ExpiresAt: now.Add(time.Hour).UnixMilli()}, now)
	if err != nil || !session.Session || session.ExpiresAt != 0 {
		t.Fatalf("session normalization = %+v, %v", session, err)
	}
	persistent, err := normalizeWorkspaceCookie(Cookie{Name: "a", Value: "v", Domain: "example.com", ExpiresAt: now.Add(time.Hour).UnixMilli()}, now)
	if err != nil || persistent.Session || persistent.ExpiresAt == 0 {
		t.Fatalf("persistent normalization = %+v, %v", persistent, err)
	}
}

func TestWorkspaceSameSiteConversions(t *testing.T) {
	for _, test := range []struct {
		in   string
		want http.SameSite
	}{
		{in: "strict", want: http.SameSiteStrictMode},
		{in: "lax", want: http.SameSiteLaxMode},
		{in: "none", want: http.SameSiteNoneMode},
		{in: "no_restriction", want: http.SameSiteNoneMode},
		{in: "", want: http.SameSiteDefaultMode},
		{in: "unknown", want: http.SameSiteDefaultMode},
	} {
		if got := workspaceSameSite(test.in); got != test.want {
			t.Errorf("workspaceSameSite(%q) = %v, want %v", test.in, got, test.want)
		}
	}
	for _, test := range []struct {
		in   http.SameSite
		want string
	}{
		{in: http.SameSiteStrictMode, want: "strict"},
		{in: http.SameSiteLaxMode, want: "lax"},
		{in: http.SameSiteNoneMode, want: "none"},
		{in: http.SameSiteDefaultMode, want: ""},
	} {
		if got := workspaceSameSiteName(test.in); got != test.want {
			t.Errorf("workspaceSameSiteName(%v) = %q, want %q", test.in, got, test.want)
		}
	}
}

func TestWorkspaceCookieURLAndHTTPCookieMapping(t *testing.T) {
	secure := Cookie{Name: "a", Value: "v", Domain: "example.com", Path: "/x", Secure: true, ExpiresAt: 1700003600000}
	u := workspaceCookieURL(secure)
	if u.Scheme != "https" || u.Host != "example.com" || u.Path != "/x" {
		t.Fatalf("secure URL = %v", u)
	}
	plain := workspaceCookieURL(Cookie{Name: "a", Value: "v", Domain: "example.com"})
	if plain.Scheme != "http" || plain.Path != "/" {
		t.Fatalf("plain URL = %v", plain)
	}
	httpCookie := workspaceHTTPCookie(secure)
	if httpCookie.Expires.IsZero() || httpCookie.Domain != "example.com" || !httpCookie.Secure {
		t.Fatalf("persistent http cookie = %+v", httpCookie)
	}
	hostOnly := workspaceHTTPCookie(Cookie{Name: "a", Value: "v", Domain: "example.com", HostOnly: true, Session: true})
	if hostOnly.Domain != "" || !hostOnly.Expires.IsZero() {
		t.Fatalf("host-only session http cookie = %+v", hostOnly)
	}
}

func TestDefaultWorkspaceCookiePath(t *testing.T) {
	for _, test := range []struct{ in, want string }{
		{in: "", want: "/"},
		{in: "no-leading-slash", want: "/"},
		{in: "/", want: "/"},
		{in: "/account", want: "/"},
		{in: "/account/login", want: "/account"},
		{in: "/a/b/c", want: "/a/b"},
	} {
		if got := defaultWorkspaceCookiePath(test.in); got != test.want {
			t.Errorf("defaultWorkspaceCookiePath(%q) = %q, want %q", test.in, got, test.want)
		}
	}
}

func TestWorkspaceCookiePathMatches(t *testing.T) {
	for _, test := range []struct {
		cookiePath  string
		requestPath string
		want        bool
	}{
		{cookiePath: "", requestPath: "/anything", want: true},
		{cookiePath: "/", requestPath: "/x", want: true},
		{cookiePath: "/account", requestPath: "/account", want: true},
		{cookiePath: "/account", requestPath: "/account/x", want: true},
		{cookiePath: "/account/", requestPath: "/account/x", want: true},
		{cookiePath: "/account", requestPath: "/accountx", want: false},
		{cookiePath: "/account", requestPath: "/other", want: false},
		{cookiePath: "/a/b", requestPath: "/a", want: false},
	} {
		if got := workspaceCookiePathMatches(test.cookiePath, test.requestPath); got != test.want {
			t.Errorf("workspaceCookiePathMatches(%q, %q) = %v, want %v", test.cookiePath, test.requestPath, got, test.want)
		}
	}
}

func TestWorkspaceCookieHostMatches(t *testing.T) {
	hostOnly := Cookie{Domain: "app.example.com", HostOnly: true}
	if !workspaceCookieHostMatches(hostOnly, "app.example.com", "app.example.com") {
		t.Error("host-only cookie must match its exact host")
	}
	if workspaceCookieHostMatches(hostOnly, "app.example.com", "sub.app.example.com") {
		t.Error("host-only cookie must not match subdomains")
	}
	domainCookie := Cookie{Domain: "example.com"}
	if !workspaceCookieHostMatches(domainCookie, "example.com", "example.com") {
		t.Error("domain cookie must match its domain")
	}
	if !workspaceCookieHostMatches(domainCookie, "example.com", "app.example.com") {
		t.Error("domain cookie must match subdomains")
	}
	if workspaceCookieHostMatches(domainCookie, "example.com", "badexample.com") {
		t.Error("domain cookie must not match a suffix without a dot boundary")
	}
}

func TestNewWorkspaceCookieJarDefaultsTheClock(t *testing.T) {
	jar := newWorkspaceCookieJar(nil)
	u := &url.URL{Scheme: "https", Host: "app.example.com", Path: "/"}
	jar.SetCookies(u, []*http.Cookie{{Name: "sid", Value: "v", Path: "/"}})
	stored := jar.snapshot()
	if len(stored) != 1 || stored[0].CreatedAt <= 0 {
		t.Fatalf("jar with default clock = %+v", stored)
	}
}

func TestRebuildWorkspaceCookieJarRefusesOverflowAndUnsupportedDomains(t *testing.T) {
	now := time.Unix(1700000000, 0)
	// Normalized public writes strip ports from domains, so a port-suffixed
	// domain can only appear through corrupted state. The standard jar refuses
	// it because the port makes the domain attribute mismatch the probe host.
	poison := Cookie{Name: "poison", Value: "v", Domain: "example.com:8080", Path: "/", Session: true}
	if workspaceCookieAccepted(poison) {
		t.Fatal("standard jar accepted a domain with a port suffix")
	}
	if _, _, err := rebuildWorkspaceCookieJar(map[string]Cookie{workspaceCookieKey(poison): poison}, now); err == nil {
		t.Fatal("rebuild accepted a cookie the standard jar refuses")
	}
	overflow := make(map[string]Cookie, MaxSnapshotCookies+1)
	for index := 0; index <= MaxSnapshotCookies; index++ {
		cookie := Cookie{Name: fmt.Sprintf("c%d", index), Value: "v", Domain: "example.com", Path: "/", Session: true}
		overflow[workspaceCookieKey(cookie)] = cookie
	}
	if _, _, err := rebuildWorkspaceCookieJar(overflow, now); err == nil || !strings.Contains(err.Error(), "too many cookies") {
		t.Fatalf("rebuild overflow error = %v", err)
	}
}

func TestJarResponseCookiesKeepMetadata(t *testing.T) {
	clock := newJarEdgeClock()
	jar := newWorkspaceCookieJar(clock.Now)
	loginURL := &url.URL{Scheme: "https", Host: "app.example.com", Path: "/account/login"}
	rootURL := &url.URL{Scheme: "https", Host: "app.example.com", Path: "/"}

	jar.SetCookies(loginURL, []*http.Cookie{{
		Name: "sid", Value: "abc", Path: "/account", MaxAge: 3600,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}})
	sid := findJarEdgeCookie(jar.snapshot(), "sid")
	if sid == nil {
		t.Fatal("sid cookie was not stored")
	}
	if sid.ExpiresAt != clock.Now().Add(time.Hour).UnixMilli() || sid.Session {
		t.Fatalf("Max-Age expiry = %+v", sid)
	}
	if sid.SameSite != "lax" || !sid.Secure || !sid.HTTPOnly || !sid.HostOnly || sid.Domain != "app.example.com" || sid.Path != "/account" {
		t.Fatalf("response metadata = %+v", sid)
	}

	// A response without a Path attribute inherits the request directory.
	jar.SetCookies(loginURL, []*http.Cookie{{Name: "csrf", Value: "x"}})
	if csrf := findJarEdgeCookie(jar.snapshot(), "csrf"); csrf == nil || csrf.Path != "/account" {
		t.Fatalf("default path cookie = %+v", csrf)
	}

	// An explicit Expires attribute is preserved as Unix milliseconds.
	expires := clock.Now().Add(2 * time.Hour)
	jar.SetCookies(rootURL, []*http.Cookie{{Name: "exp", Value: "v", Expires: expires}})
	if exp := findJarEdgeCookie(jar.snapshot(), "exp"); exp == nil || exp.ExpiresAt != expires.UnixMilli() || exp.Session {
		t.Fatalf("Expires attribute cookie = %+v", exp)
	}

	// Re-setting a cookie keeps its original creation time.
	createdAt := sid.CreatedAt
	clock.Advance(time.Second)
	jar.SetCookies(loginURL, []*http.Cookie{{
		Name: "sid", Value: "updated", Path: "/account", MaxAge: 3600,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}})
	updated := findJarEdgeCookie(jar.snapshot(), "sid")
	if updated == nil || updated.Value != "updated" || updated.CreatedAt != createdAt || updated.UpdatedAt != clock.Now().UnixMilli() {
		t.Fatalf("re-set cookie = %+v, original createdAt = %d", updated, createdAt)
	}
}

func TestJarRejectsResponseCookiesThatMustNotBeStored(t *testing.T) {
	clock := newFakeClock()
	for _, test := range []struct {
		name    string
		u       *url.URL
		cookies []*http.Cookie
	}{
		{name: "secure cookie over plain http", u: &url.URL{Scheme: "http", Host: "app.example.com", Path: "/"}, cookies: []*http.Cookie{{Name: "sec", Value: "v", Secure: true}}},
		{name: "empty name", u: &url.URL{Scheme: "https", Host: "app.example.com", Path: "/"}, cookies: []*http.Cookie{{Value: "v"}}},
		{name: "nil cookie", u: &url.URL{Scheme: "https", Host: "app.example.com", Path: "/"}, cookies: []*http.Cookie{nil}},
		{name: "newline in value", u: &url.URL{Scheme: "https", Host: "app.example.com", Path: "/"}, cookies: []*http.Cookie{{Name: "bad", Value: "a\rb"}}},
		{name: "foreign domain", u: &url.URL{Scheme: "https", Host: "example.com", Path: "/"}, cookies: []*http.Cookie{{Name: "evil", Value: "v", Domain: "evil.com"}}},
		{name: "public suffix domain", u: &url.URL{Scheme: "https", Host: "app.co.uk", Path: "/"}, cookies: []*http.Cookie{{Name: "ps", Value: "v", Domain: "co.uk"}}},
		{name: "delete of an unknown cookie", u: &url.URL{Scheme: "https", Host: "app.example.com", Path: "/"}, cookies: []*http.Cookie{{Name: "ghost", Value: "", MaxAge: -1}}},
		{name: "nil url", u: nil, cookies: []*http.Cookie{{Name: "a", Value: "v"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			jar := newWorkspaceCookieJar(clock.Now)
			jar.SetCookies(test.u, test.cookies)
			if stored := jar.snapshot(); len(stored) != 0 {
				t.Fatalf("rejected response stored cookies: %+v", stored)
			}
		})
	}
}

func TestJarDeleteViaMaxAgeRemovesStoredCookie(t *testing.T) {
	clock := newJarEdgeClock()
	jar := newWorkspaceCookieJar(clock.Now)
	u := &url.URL{Scheme: "https", Host: "app.example.com", Path: "/account/login"}
	jar.SetCookies(u, []*http.Cookie{{Name: "sid", Value: "abc", Path: "/account", MaxAge: 3600}})
	if stored := jar.snapshot(); len(stored) != 1 {
		t.Fatalf("stored = %+v", stored)
	}
	// Max-Age=0 or negative is the response-level delete signal.
	jar.SetCookies(u, []*http.Cookie{{Name: "sid", Value: "", Path: "/account", MaxAge: -1}})
	if stored := jar.snapshot(); len(stored) != 0 {
		t.Fatalf("cookie survived its deletion response: %+v", stored)
	}
	if cookies := jar.Cookies(&url.URL{Scheme: "https", Host: "app.example.com", Path: "/account"}); len(cookies) != 0 {
		t.Fatalf("standard jar still returns the deleted cookie: %+v", cookies)
	}
}

func TestCookiesWithMetaMatchesHostPathAndOrdersResults(t *testing.T) {
	clock := newFakeClock()
	jar := newWorkspaceCookieJar(clock.Now)
	appURL := &url.URL{Scheme: "https", Host: "app.example.com", Path: "/"}
	domainURL := &url.URL{Scheme: "https", Host: "example.com", Path: "/"}
	set := func(u *url.URL, cookie *http.Cookie) { jar.SetCookies(u, []*http.Cookie{cookie}) }

	// Same path and creation instant: the name breaks the tie.
	set(appURL, &http.Cookie{Name: "zeta", Value: "1", Path: "/p"})
	set(appURL, &http.Cookie{Name: "alpha", Value: "2", Path: "/p"})
	// A host-only cookie on another host must never match this query.
	set(&url.URL{Scheme: "https", Host: "other.test", Path: "/"}, &http.Cookie{Name: "foreign", Value: "3", Path: "/p"})
	// A domain cookie is shared with subdomains.
	set(domainURL, &http.Cookie{Name: "shared", Value: "4", Domain: "example.com", Path: "/p"})

	clock.Advance(time.Second)
	// Newer creation instant, plus a domain tie-break pair at the same instant.
	set(appURL, &http.Cookie{Name: "beta", Value: "5", Path: "/p"})
	set(domainURL, &http.Cookie{Name: "omega", Value: "6", Domain: "example.com", Path: "/p"})
	// Longer paths sort first; the root path sorts last.
	set(appURL, &http.Cookie{Name: "deep", Value: "7", Path: "/p/sub"})
	set(appURL, &http.Cookie{Name: "root", Value: "8", Path: "/"})

	meta := jar.CookiesWithMeta(&url.URL{Scheme: "https", Host: "app.example.com", Path: "/p/sub/page"})
	got := make([]string, 0, len(meta))
	for _, cookie := range meta {
		got = append(got, cookie.Name)
	}
	want := []string{"deep", "alpha", "zeta", "shared", "beta", "omega", "root"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("metadata order = %v, want %v", got, want)
	}

	// A path prefix without a slash boundary must not match.
	boundary := jar.CookiesWithMeta(&url.URL{Scheme: "https", Host: "app.example.com", Path: "/px"})
	if len(boundary) != 1 || boundary[0].Name != "root" {
		t.Fatalf("boundary query = %+v, want only root", boundary)
	}

	// An empty request path is treated as the root path.
	emptyPath := jar.CookiesWithMeta(&url.URL{Scheme: "https", Host: "app.example.com"})
	if len(emptyPath) != 1 || emptyPath[0].Name != "root" {
		t.Fatalf("empty path query = %+v, want only root", emptyPath)
	}
}

func TestJarReadsHandleNilAndEmptyURLs(t *testing.T) {
	jar := newWorkspaceCookieJar(newFakeClock().Now)
	if cookies := jar.Cookies(nil); cookies != nil {
		t.Fatalf("Cookies(nil) = %+v", cookies)
	}
	if meta := jar.CookiesWithMeta(nil); meta != nil {
		t.Fatalf("CookiesWithMeta(nil) = %+v", meta)
	}
	if meta := jar.CookiesWithMeta(&url.URL{Scheme: "https", Path: "/"}); meta != nil {
		t.Fatalf("CookiesWithMeta without host = %+v", meta)
	}
}

func TestJarReadsPruneExpiredCookies(t *testing.T) {
	clock := newJarEdgeClock()
	jar := newWorkspaceCookieJar(clock.Now)
	u := &url.URL{Scheme: "https", Host: "app.example.com", Path: "/"}
	jar.SetCookies(u, []*http.Cookie{{Name: "short", Value: "v", Path: "/", MaxAge: 60}})
	jar.SetCookies(u, []*http.Cookie{{Name: "session", Value: "v", Path: "/"}})
	if stored := jar.snapshot(); len(stored) != 2 {
		t.Fatalf("stored = %+v", stored)
	}
	clock.Advance(2 * time.Minute)
	cookies := jar.Cookies(u)
	if len(cookies) != 1 || cookies[0].Name != "session" {
		t.Fatalf("cookies after expiry = %+v", cookies)
	}
	if stored := jar.snapshot(); len(stored) != 1 || stored[0].Name != "session" {
		t.Fatalf("snapshot after prune = %+v", stored)
	}
	if meta := jar.CookiesWithMeta(u); len(meta) != 1 || meta[0].Name != "session" {
		t.Fatalf("metadata after prune = %+v", meta)
	}
}

func TestJarReadsFailClosedWhenTheJarCannotBeRebuilt(t *testing.T) {
	clock := newFakeClock()
	jar := newWorkspaceCookieJar(clock.Now)
	// Public writes normalize domains before storing, so a domain the standard
	// jar refuses can only appear through corrupted state. Reads must fail
	// closed instead of serving a stale jar.
	poison := Cookie{Name: "poison", Value: "v", Domain: "example.com:8080", Path: "/", Session: true}
	expired := Cookie{Name: "expired", Value: "v", Domain: "app.example.com", Path: "/", ExpiresAt: clock.Now().Add(-time.Hour).UnixMilli()}
	jar.cookies = map[string]Cookie{
		workspaceCookieKey(poison):  poison,
		workspaceCookieKey(expired): expired,
	}
	u := &url.URL{Scheme: "https", Host: "app.example.com", Path: "/"}
	if cookies := jar.Cookies(u); cookies != nil {
		t.Fatalf("Cookies = %+v, want nil when the rebuild fails", cookies)
	}
	if meta := jar.CookiesWithMeta(u); meta != nil {
		t.Fatalf("CookiesWithMeta = %+v, want nil when the rebuild fails", meta)
	}
}

func TestStoreRejectsChangesThatWouldCorruptTheJar(t *testing.T) {
	clock := newFakeClock()
	store := NewWorkspaceCookieStore()
	store.now = clock.Now
	jar := store.Jar("ws-1")
	// Direct injection: normalized public writes can never store a domain the
	// standard jar refuses, so the rebuild guard is exercised with corrupted
	// state. Every mutation must fail without disturbing the existing jars.
	poison := Cookie{Name: "poison", Value: "v", Domain: "example.com:8080", Path: "/", Session: true}
	target := Cookie{Name: "target", Value: "v", Domain: "app.example.com", Path: "/", Session: true, HostOnly: true}
	jar.cookies = map[string]Cookie{
		workspaceCookieKey(poison): poison,
		workspaceCookieKey(target): target,
	}
	fresh := Cookie{Name: "new", Value: "v", Domain: "app.example.com", Path: "/", Session: true, HostOnly: true}

	if _, err := store.ReplaceCookies(t.Context(), "ws-1", []string{"app.example.com"}, []Cookie{fresh}); err == nil {
		t.Fatal("replace succeeded with an unrebuildable jar")
	}
	changed, err := store.ApplyCookieChange(t.Context(), CookieChange{WorkspaceID: "ws-1", Domains: []string{"app.example.com"}, Cookie: fresh})
	if err == nil || changed {
		t.Fatalf("apply update = %v, %v", changed, err)
	}
	changed, err = store.ApplyCookieChange(t.Context(), CookieChange{WorkspaceID: "ws-1", Domains: []string{"app.example.com"}, Cookie: target, Removed: true})
	if err == nil || changed {
		t.Fatalf("apply removal = %v, %v", changed, err)
	}
	if stored := jar.snapshot(); len(stored) != 2 {
		t.Fatalf("failed mutations changed the jar: %+v", stored)
	}
}

func TestReplaceCookiesValidatesTheScope(t *testing.T) {
	store := NewWorkspaceCookieStore()
	original := workspaceTestCookie("sid", "example.com")
	if _, err := store.ReplaceCookies(t.Context(), "ws-1", []string{"example.com"}, []Cookie{original}); err != nil {
		t.Fatal(err)
	}
	tooMany := make([]string, 0, MaxDomains+1)
	for index := 0; index <= MaxDomains; index++ {
		tooMany = append(tooMany, fmt.Sprintf("d%d.example.com", index))
	}
	for _, test := range []struct {
		name    string
		domains []string
		wantErr string
	}{
		{name: "too many domains", domains: tooMany, wantErr: "too many domains"},
		{name: "no valid domains", domains: []string{"not a domain"}, wantErr: "no valid domains"},
		{name: "public suffix", domains: []string{"co.uk"}, wantErr: "cannot own cookies"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := store.ReplaceCookies(t.Context(), "ws-1", test.domains, []Cookie{original}); err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("ReplaceCookies error = %v, want containing %q", err, test.wantErr)
			}
			if stored := store.snapshot("ws-1"); len(stored) != 1 || stored[0].Name != "sid" {
				t.Fatalf("invalid scope changed the jar: %+v", stored)
			}
		})
	}
}

func TestNilCookieStoreAnswersSafely(t *testing.T) {
	var store *WorkspaceCookieStore
	if jar := store.Jar("ws-1"); jar != nil {
		t.Fatalf("nil store Jar = %v", jar)
	}
	if _, err := store.ReplaceCookies(t.Context(), "ws-1", []string{"example.com"}, nil); err == nil {
		t.Fatal("nil store ReplaceCookies succeeded")
	}
	if _, err := store.ApplyCookieChange(t.Context(), CookieChange{WorkspaceID: "ws-1", Domains: []string{"example.com"}}); err == nil {
		t.Fatal("nil store ApplyCookieChange succeeded")
	}
	if stored := store.snapshot("ws-1"); stored != nil {
		t.Fatalf("nil store snapshot = %+v", stored)
	}
}
