package cookiesync

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/browserrules"
	"golang.org/x/net/publicsuffix"
)

// WorkspaceCookieJar keeps metadata that net/http/cookiejar intentionally
// discards. The metadata and the standard jar are replaced together after each
// mutation, so callers never observe a half-applied snapshot. Create one through
// WorkspaceCookieStore.Jar; its zero value is not ready for use.
type WorkspaceCookieJar struct {
	mu      sync.Mutex
	jar     http.CookieJar
	cookies map[string]Cookie
	now     func() time.Time
}

var _ http.CookieJar = (*WorkspaceCookieJar)(nil)

func newWorkspaceCookieJar(now func() time.Time) *WorkspaceCookieJar {
	if now == nil {
		now = time.Now
	}
	return &WorkspaceCookieJar{
		jar:     newStandardWorkspaceJar(),
		cookies: make(map[string]Cookie),
		now:     now,
	}
}

func newStandardWorkspaceJar() http.CookieJar {
	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		// This is a static startup configuration error, not a runtime input path.
		panic(fmt.Sprintf("cookiesync: invalid cookie jar configuration: %v", err))
	}
	return jar
}

func normalizeWorkspaceCookie(cookie Cookie, now time.Time) (Cookie, error) {
	cookie.Name = strings.TrimSpace(cookie.Name)
	cookie.Domain = normalizeDomain(cookie.Domain)
	cookie.Path = strings.TrimSpace(cookie.Path)
	cookie.SameSite = normalizeSameSite(cookie.SameSite)
	if cookie.Path == "" {
		cookie.Path = "/"
	} else if !strings.HasPrefix(cookie.Path, "/") {
		cookie.Path = "/" + cookie.Path
	}
	if !validCookie(cookie) || strings.ContainsAny(cookie.Name, "=; \t\r\n\x00") ||
		strings.ContainsAny(cookie.Value, "\r\n\x00") || strings.ContainsAny(cookie.Path, "\r\n\x00") {
		return Cookie{}, errors.New("invalid synchronized cookie")
	}
	if cookie.Session || cookie.ExpiresAt <= 0 {
		cookie.Session = true
		cookie.ExpiresAt = 0
	} else {
		cookie.Session = false
	}
	if cookie.CreatedAt <= 0 {
		cookie.CreatedAt = now.UnixMilli()
	}
	cookie.UpdatedAt = now.UnixMilli()
	return cookie, nil
}

func workspaceHTTPCookie(cookie Cookie) *http.Cookie {
	out := &http.Cookie{
		Name:     cookie.Name,
		Value:    cookie.Value,
		Path:     cookie.Path,
		Secure:   cookie.Secure,
		HttpOnly: cookie.HTTPOnly,
		SameSite: workspaceSameSite(cookie.SameSite),
	}
	if !cookie.HostOnly {
		out.Domain = cookie.Domain
	}
	if !cookie.Session && cookie.ExpiresAt > 0 {
		out.Expires = time.UnixMilli(cookie.ExpiresAt)
	}
	return out
}

func workspaceSameSite(value string) http.SameSite {
	switch normalizeSameSite(value) {
	case "strict":
		return http.SameSiteStrictMode
	case "lax":
		return http.SameSiteLaxMode
	case "none":
		return http.SameSiteNoneMode
	default:
		return http.SameSiteDefaultMode
	}
}

func workspaceCookieURL(cookie Cookie) *url.URL {
	scheme := "http"
	if cookie.Secure {
		scheme = "https"
	}
	host := cookie.Domain
	if net.ParseIP(host) != nil && strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	path := cookie.Path
	if path == "" {
		path = "/"
	}
	return &url.URL{Scheme: scheme, Host: host, Path: path}
}

func rebuildWorkspaceCookieJar(source map[string]Cookie, now time.Time) (http.CookieJar, map[string]Cookie, error) {
	keys := make([]string, 0, len(source))
	for key, cookie := range source {
		if !workspaceCookieExpired(cookie, now) {
			keys = append(keys, key)
		}
	}
	if len(keys) > MaxSnapshotCookies {
		return nil, nil, fmt.Errorf("too many cookies in workspace jar; %d is the limit", MaxSnapshotCookies)
	}
	jar := newStandardWorkspaceJar()
	normalized := make(map[string]Cookie, len(keys))
	// Insertion order breaks creation-time ties deterministically in net/http.
	sort.Slice(keys, func(i, k int) bool {
		left, right := source[keys[i]], source[keys[k]]
		if left.CreatedAt != right.CreatedAt {
			return left.CreatedAt < right.CreatedAt
		}
		return keys[i] < keys[k]
	})
	for _, key := range keys {
		cookie := source[key]
		if !workspaceCookieAccepted(cookie) {
			return nil, nil, errors.New("the workspace cookie jar rejected a synchronized cookie")
		}
		jar.SetCookies(workspaceCookieURL(cookie), []*http.Cookie{workspaceHTTPCookie(cookie)})
		normalized[key] = cookie
	}
	return jar, normalized, nil
}

func workspaceCookieAccepted(cookie Cookie) bool {
	probe := newStandardWorkspaceJar()
	u := workspaceCookieURL(cookie)
	probe.SetCookies(u, []*http.Cookie{workspaceHTTPCookie(cookie)})
	for _, accepted := range probe.Cookies(u) {
		if accepted.Name == cookie.Name && accepted.Value == cookie.Value {
			return true
		}
	}
	return false
}

// SetCookies records response metadata only after the standard jar accepts the
// cookie. http.CookieJar cannot return an error, so a failed rebuild retains the
// last consistent jar rather than exposing partial metadata.
func (j *WorkspaceCookieJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if u == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	now := j.now()
	next := cloneWorkspaceCookies(j.cookies)
	changed := false
	for _, raw := range cookies {
		entry, key, accepted := workspaceResponseCookie(u, raw, now)
		if !accepted {
			continue
		}
		if workspaceResponseCookieExpired(raw, now) {
			if _, exists := next[key]; exists {
				delete(next, key)
				changed = true
			}
			continue
		}
		if earlier, exists := next[key]; exists && earlier.CreatedAt > 0 {
			entry.CreatedAt = earlier.CreatedAt
		}
		next[key] = entry
		changed = true
	}
	if !changed {
		return
	}
	_ = j.commit(next, now) // retain the previous consistent jar if rebuilding fails
}

// Cookies returns the unexpired standard-library cookies matching u.
func (j *WorkspaceCookieJar) Cookies(u *url.URL) []*http.Cookie {
	if u == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.pruneExpiredLocked(j.now()); err != nil {
		return nil
	}
	return j.jar.Cookies(u)
}

// CookiesWithMeta supplies the metadata contract used by adOmnia's browser
// rules. Secure-scheme enforcement remains with the caller, as with the HTTP
// package's existing tracked jar.
func (j *WorkspaceCookieJar) CookiesWithMeta(u *url.URL) []browserrules.Cookie {
	if u == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	now := j.now()
	if err := j.pruneExpiredLocked(now); err != nil {
		return nil
	}
	host := strings.Trim(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return nil
	}
	requestPath := u.Path
	if requestPath == "" {
		requestPath = "/"
	}
	out := make([]browserrules.Cookie, 0, len(j.cookies))
	for _, cookie := range j.cookies {
		domain := strings.Trim(strings.ToLower(cookie.Domain), ".")
		if domain == "" || !workspaceCookieHostMatches(cookie, domain, host) || !workspaceCookiePathMatches(cookie.Path, requestPath) {
			continue
		}
		out = append(out, browserrules.Cookie{
			Name: cookie.Name, Value: cookie.Value, Domain: cookie.Domain, Path: cookie.Path,
			ExpiresAt: cookie.ExpiresAt, Session: cookie.Session, Secure: cookie.Secure,
			HTTPOnly: cookie.HTTPOnly, SameSite: cookie.SameSite, HostOnly: cookie.HostOnly,
			CreatedAt: cookie.CreatedAt, UpdatedAt: cookie.UpdatedAt,
		})
	}
	sort.Slice(out, func(i, k int) bool {
		if len(out[i].Path) != len(out[k].Path) {
			return len(out[i].Path) > len(out[k].Path)
		}
		if out[i].CreatedAt != out[k].CreatedAt {
			return out[i].CreatedAt < out[k].CreatedAt
		}
		if out[i].Domain != out[k].Domain {
			return out[i].Domain < out[k].Domain
		}
		return out[i].Name < out[k].Name
	})
	return out
}

func workspaceCookieHostMatches(cookie Cookie, domain, host string) bool {
	if cookie.HostOnly {
		return host == domain
	}
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func workspaceCookiePathMatches(cookiePath, requestPath string) bool {
	if cookiePath == "" {
		cookiePath = "/"
	}
	if requestPath == cookiePath || cookiePath == "/" {
		return true
	}
	if !strings.HasPrefix(requestPath, cookiePath) {
		return false
	}
	return strings.HasSuffix(cookiePath, "/") || requestPath[len(cookiePath)] == '/'
}

func workspaceResponseCookie(u *url.URL, raw *http.Cookie, now time.Time) (Cookie, string, bool) {
	if raw == nil || raw.Name == "" || u == nil || u.Hostname() == "" {
		return Cookie{}, "", false
	}
	// A network response must not plant or replace a Secure cookie over HTTP.
	if raw.Secure && !strings.EqualFold(u.Scheme, "https") {
		return Cookie{}, "", false
	}
	domain := strings.Trim(strings.ToLower(strings.TrimSpace(raw.Domain)), ".")
	hostOnly := domain == ""
	if hostOnly {
		domain = u.Hostname()
	}
	path := raw.Path
	if !strings.HasPrefix(path, "/") {
		path = defaultWorkspaceCookiePath(u.Path)
	}
	entry := Cookie{
		Name:      raw.Name,
		Value:     raw.Value,
		Domain:    domain,
		Path:      path,
		Secure:    raw.Secure,
		HTTPOnly:  raw.HttpOnly,
		SameSite:  workspaceSameSiteName(raw.SameSite),
		HostOnly:  hostOnly,
		CreatedAt: now.UnixMilli(),
		UpdatedAt: now.UnixMilli(),
	}
	if !raw.Expires.IsZero() {
		entry.ExpiresAt = raw.Expires.UnixMilli()
	}
	if raw.MaxAge > 0 {
		entry.ExpiresAt = now.Add(time.Duration(raw.MaxAge) * time.Second).UnixMilli()
	} else if raw.MaxAge < 0 {
		entry.ExpiresAt = now.Add(-time.Second).UnixMilli()
	}
	entry.Session = entry.ExpiresAt == 0
	normalized, err := normalizeWorkspaceCookie(entry, now)
	if err != nil {
		return Cookie{}, "", false
	}
	probe := *raw
	probe.Path = normalized.Path
	if workspaceResponseCookieExpired(raw, now) {
		probe.MaxAge = 3600
		probe.Expires = time.Time{}
	}
	jar := newStandardWorkspaceJar()
	jar.SetCookies(u, []*http.Cookie{&probe})
	for _, accepted := range jar.Cookies(workspaceCookieURL(normalized)) {
		if accepted.Name == normalized.Name {
			return normalized, workspaceCookieKey(normalized), true
		}
	}
	return Cookie{}, "", false
}

func workspaceResponseCookieExpired(cookie *http.Cookie, now time.Time) bool {
	if cookie == nil {
		return false
	}
	if cookie.MaxAge != 0 {
		return cookie.MaxAge < 0
	}
	return !cookie.Expires.IsZero() && !cookie.Expires.After(now)
}

func defaultWorkspaceCookiePath(path string) string {
	if path == "" || !strings.HasPrefix(path, "/") {
		return "/"
	}
	lastSlash := strings.LastIndex(path, "/")
	if lastSlash <= 0 {
		return "/"
	}
	return path[:lastSlash]
}

func workspaceSameSiteName(mode http.SameSite) string {
	switch mode {
	case http.SameSiteStrictMode:
		return "strict"
	case http.SameSiteLaxMode:
		return "lax"
	case http.SameSiteNoneMode:
		return "none"
	default:
		return ""
	}
}
