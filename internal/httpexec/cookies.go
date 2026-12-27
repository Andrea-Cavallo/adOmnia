package httpexec

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/browserrules"
)

// trackedCookieJar wraps the standard library jar and keeps the cookie metadata
// (SameSite, Secure, HostOnly, expiry) that net/http/cookiejar drops, so
// browser-emulated sends can evaluate the SameSite rules in browserrules.
// Plain sends see the standard jar behavior unchanged: Cookies and SetCookies
// delegate to the wrapped jar, and the metadata map only feeds CookiesWithMeta.
// It owns no goroutines and must not be copied.
type trackedCookieJar struct {
	mu      sync.Mutex
	jar     http.CookieJar
	cookies map[string]browserrules.Cookie
}

func newTrackedCookieJar() *trackedCookieJar {
	jar, _ := cookiejar.New(nil)
	return &trackedCookieJar{jar: jar, cookies: make(map[string]browserrules.Cookie)}
}

func (j *trackedCookieJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.jar.SetCookies(u, cookies)
	now := time.Now()
	for _, cookie := range cookies {
		j.trackLocked(u, cookie, now)
	}
	j.pruneLocked(now)
}

func (j *trackedCookieJar) Cookies(u *url.URL) []*http.Cookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.pruneLocked(time.Now())
	return j.jar.Cookies(u)
}

// CookiesWithMeta returns the stored cookies matching u with their metadata,
// ordered like a browser sends them (longest path first, then earliest creation).
// Domain, path, host-only and expiry matching follow RFC 6265; the Secure scheme
// check stays with the caller because plain sends delegate to the wrapped jar.
func (j *trackedCookieJar) CookiesWithMeta(u *url.URL) []browserrules.Cookie {
	if u == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.pruneLocked(time.Now())
	host := strings.Trim(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return nil
	}
	reqPath := u.Path
	if reqPath == "" {
		reqPath = "/"
	}
	out := make([]browserrules.Cookie, 0, len(j.cookies))
	for _, cookie := range j.cookies {
		domain := strings.Trim(strings.ToLower(cookie.Domain), ".")
		if domain == "" {
			continue
		}
		if cookie.HostOnly {
			if host != domain {
				continue
			}
		} else if host != domain && !strings.HasSuffix(host, "."+domain) {
			continue
		}
		cookiePath := cookie.Path
		if cookiePath == "" {
			cookiePath = "/"
		}
		if reqPath != cookiePath {
			if !strings.HasPrefix(reqPath, cookiePath) {
				continue
			}
			if !strings.HasSuffix(cookiePath, "/") && reqPath[len(cookiePath)] != '/' {
				continue
			}
		}
		out = append(out, cookie)
	}
	sort.Slice(out, func(i, k int) bool {
		pi, pk := out[i].Path, out[k].Path
		if len(pi) != len(pk) {
			return len(pi) > len(pk)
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

// trackLocked records the metadata of one Set-Cookie cookie. Cookies the
// standard jar would reject (foreign domain, bad path) are not recorded, so the
// metadata never offers a cookie a plain send would not have stored.
func (j *trackedCookieJar) trackLocked(u *url.URL, cookie *http.Cookie, now time.Time) {
	if cookie == nil || cookie.Name == "" || u == nil {
		return
	}
	domain, hostOnly := normalizeCookieDomain(u, cookie.Domain)
	path := cookie.Path
	if !strings.HasPrefix(path, "/") {
		path = defaultCookiePath(u.Path)
	}
	entry := browserrules.Cookie{
		Name:      cookie.Name,
		Value:     cookie.Value,
		Domain:    domain,
		Path:      path,
		Secure:    cookie.Secure,
		HTTPOnly:  cookie.HttpOnly,
		SameSite:  sameSiteName(cookie.SameSite),
		HostOnly:  hostOnly,
		UpdatedAt: now.UnixMilli(),
	}
	switch {
	case cookie.MaxAge > 0:
		entry.ExpiresAt = now.Add(time.Duration(cookie.MaxAge) * time.Second).UnixMilli()
	case !cookie.Expires.IsZero():
		entry.ExpiresAt = cookie.Expires.UnixMilli()
	}
	entry.Session = entry.ExpiresAt == 0
	key := cookieMapKey(entry)
	if !j.acceptedLocked(u, cookie, entry, now) {
		return
	}
	if responseCookieExpired(cookie, now) {
		delete(j.cookies, key)
		return
	}
	if existing, ok := j.cookies[key]; ok && existing.CreatedAt > 0 {
		entry.CreatedAt = existing.CreatedAt
	} else {
		entry.CreatedAt = entry.UpdatedAt
	}
	j.cookies[key] = entry
}

// acceptedLocked probes a fresh jar with the single cookie: the shared jar could
// already hold a same-name cookie and hide a rejection.
func (j *trackedCookieJar) acceptedLocked(u *url.URL, cookie *http.Cookie, entry browserrules.Cookie, now time.Time) bool {
	probe := *cookie
	if responseCookieExpired(cookie, now) {
		probe.MaxAge = 3600
		probe.Expires = time.Time{}
	}
	jar, _ := cookiejar.New(nil)
	jar.SetCookies(u, []*http.Cookie{&probe})
	for _, accepted := range jar.Cookies(cookieURL(entry)) {
		if accepted.Name == cookie.Name {
			return true
		}
	}
	return false
}

func (j *trackedCookieJar) pruneLocked(now time.Time) {
	for key, cookie := range j.cookies {
		if cookie.Session || cookie.ExpiresAt <= 0 {
			continue
		}
		if time.UnixMilli(cookie.ExpiresAt).Before(now) {
			delete(j.cookies, key)
		}
	}
}

func responseCookieExpired(cookie *http.Cookie, now time.Time) bool {
	if cookie.MaxAge != 0 {
		return cookie.MaxAge < 0
	}
	return !cookie.Expires.IsZero() && cookie.Expires.Before(now)
}

func normalizeCookieDomain(u *url.URL, domain string) (string, bool) {
	domain = strings.Trim(strings.ToLower(strings.TrimSpace(domain)), ".")
	if domain == "" {
		return strings.ToLower(u.Hostname()), true
	}
	return domain, false
}

func defaultCookiePath(path string) string {
	if path == "" || !strings.HasPrefix(path, "/") {
		return "/"
	}
	lastSlash := strings.LastIndex(path, "/")
	if lastSlash <= 0 {
		return "/"
	}
	return path[:lastSlash]
}

func cookieMapKey(cookie browserrules.Cookie) string {
	return strings.Join([]string{
		strings.ToLower(strings.Trim(cookie.Domain, ".")),
		cookie.Path,
		cookie.Name,
	}, "\x1f")
}

func cookieURL(cookie browserrules.Cookie) *url.URL {
	scheme := "http"
	if cookie.Secure {
		scheme = "https"
	}
	path := cookie.Path
	if path == "" {
		path = "/"
	}
	return &url.URL{Scheme: scheme, Host: strings.Trim(cookie.Domain, "."), Path: path}
}

func sameSiteName(mode http.SameSite) string {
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
