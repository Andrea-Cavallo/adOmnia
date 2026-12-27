package browserrules

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const preflightMaxAgeCap = 300 * time.Second

const preflightCacheLimit = 1024

type preflightCacheEntry struct {
	allowOrigin      string
	allowCredentials bool
	allowMethods     string
	allowHeaders     string
	expiresAt        time.Time
}

// PreflightCache is a concurrency-safe, bounded cache of successful preflight
// responses. It must not be copied and owns no goroutines or network clients.
type PreflightCache struct {
	mu      sync.Mutex
	entries map[string]preflightCacheEntry
	now     func() time.Time
}

// NewPreflightCache returns an empty cache with the standard 300-second Max-Age
// cap and 1024-entry bound. The zero value is also ready for use.
func NewPreflightCache() *PreflightCache {
	return &PreflightCache{
		entries: make(map[string]preflightCacheEntry),
		now:     time.Now,
	}
}

// NewPreflightKey scopes a cache entry to origin, fragmentless target URL,
// and credential mode. Query differences remain significant.
func NewPreflightKey(origin string, target *url.URL, withCredentials bool) string {
	credentials := "0"
	if withCredentials {
		credentials = "1"
	}
	return origin + "\x00" + urlWithoutFragment(target) + "\x00" + credentials
}

// Covers reports whether an unexpired cached response covers the method,
// request headers, origin, and credential mode.
func (c *PreflightCache) Covers(key, method string, requestHeaders []string, ctx Context) bool {
	entry, ok := c.lookup(key)
	return ok && preflightCacheCovers(entry, method, requestHeaders, ctx)
}

// Store caches a successful preflight response when Access-Control-Max-Age
// is positive. Invalid responses and nil caches are ignored.
func (c *PreflightCache) Store(key string, resp *http.Response) {
	if resp == nil || resp.StatusCode < 200 || resp.StatusCode > 299 {
		return
	}
	cachePreflightResponse(c, key, resp)
}

// Reset drops every cached entry. It is safe for concurrent use with Covers
// and Store, so a shared cache can be cleared while sends are in flight.
func (c *PreflightCache) Reset() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]preflightCacheEntry)
}

func (c *PreflightCache) lookup(key string) (preflightCacheEntry, bool) {
	if c == nil {
		return preflightCacheEntry{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return preflightCacheEntry{}, false
	}
	if !c.currentTime().Before(entry.expiresAt) {
		delete(c.entries, key)
		return preflightCacheEntry{}, false
	}
	return entry, true
}

func (c *PreflightCache) store(key string, entry preflightCacheEntry) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]preflightCacheEntry)
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= preflightCacheLimit {
		c.evictLocked()
	}
	c.entries[key] = entry
}

func (c *PreflightCache) evictLocked() {
	now := c.currentTime()
	for key, entry := range c.entries {
		if !now.Before(entry.expiresAt) {
			delete(c.entries, key)
		}
	}
	for len(c.entries) >= preflightCacheLimit {
		oldestKey := ""
		var oldest time.Time
		for key, entry := range c.entries {
			if oldestKey == "" || entry.expiresAt.Before(oldest) {
				oldestKey, oldest = key, entry.expiresAt
			}
		}
		delete(c.entries, oldestKey)
	}
}

func (c *PreflightCache) currentTime() time.Time {
	if c.now == nil {
		return time.Now()
	}
	return c.now()
}

func cachePreflightResponse(c *PreflightCache, key string, resp *http.Response) {
	if c == nil || resp == nil {
		return
	}
	maxAge := parsePreflightMaxAge(resp.Header.Get("Access-Control-Max-Age"))
	if maxAge <= 0 {
		return
	}
	if maxAge > preflightMaxAgeCap {
		maxAge = preflightMaxAgeCap
	}
	entry := preflightCacheEntry{
		allowOrigin:      strings.TrimSpace(resp.Header.Get("Access-Control-Allow-Origin")),
		allowCredentials: strings.EqualFold(strings.TrimSpace(resp.Header.Get("Access-Control-Allow-Credentials")), "true"),
		allowMethods:     resp.Header.Get("Access-Control-Allow-Methods"),
		allowHeaders:     resp.Header.Get("Access-Control-Allow-Headers"),
		expiresAt:        c.currentTime().Add(maxAge),
	}
	c.store(key, entry)
}

func parsePreflightMaxAge(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds <= 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

func preflightCacheCovers(entry preflightCacheEntry, method string, requestHeaders []string, ctx Context) bool {
	if entry.allowOrigin == "" {
		return false
	}
	if ctx.WithCredentials && entry.allowOrigin == "*" {
		return false
	}
	if entry.allowOrigin != "*" && entry.allowOrigin != ctx.Origin {
		return false
	}
	if ctx.WithCredentials && !entry.allowCredentials {
		return false
	}
	if !isSimpleCORSMethod(method) && !corsHeaderAllowsToken(entry.allowMethods, method, !ctx.WithCredentials) {
		return false
	}
	for _, header := range requestHeaders {
		if !corsHeaderAllowsToken(entry.allowHeaders, header, !ctx.WithCredentials) {
			return false
		}
	}
	return true
}

func urlWithoutFragment(u *url.URL) string {
	if u == nil {
		return ""
	}
	withoutFragment := *u
	withoutFragment.Fragment = ""
	withoutFragment.RawFragment = ""
	return withoutFragment.String()
}
