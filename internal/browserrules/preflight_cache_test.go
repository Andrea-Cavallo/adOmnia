package browserrules

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"
)

const preflightTestOrigin = "https://app.example.com"

func cachedPreflightResponse(maxAge string) *http.Response {
	headers := make(http.Header)
	headers.Set("Access-Control-Allow-Origin", preflightTestOrigin)
	headers.Set("Access-Control-Allow-Credentials", "true")
	headers.Set("Access-Control-Allow-Methods", "GET, POST, PUT")
	headers.Set("Access-Control-Allow-Headers", "content-type, x-custom")
	if maxAge != "" {
		headers.Set("Access-Control-Max-Age", maxAge)
	}
	return &http.Response{StatusCode: http.StatusNoContent, Header: headers}
}

func TestPreflightCacheStaysBounded(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cache := NewPreflightCache()
	cache.now = func() time.Time { return now }
	for i := range preflightCacheLimit + 50 {
		cache.store(fmt.Sprintf("key-%d", i), preflightCacheEntry{expiresAt: now.Add(time.Duration(i+1) * time.Second)})
	}
	if len(cache.entries) > preflightCacheLimit {
		t.Fatalf("cache grew to %d entries, limit is %d", len(cache.entries), preflightCacheLimit)
	}
	if _, ok := cache.lookup("key-0"); ok {
		t.Fatal("the entry closest to expiry should have been evicted first")
	}
	newestKey := fmt.Sprintf("key-%d", preflightCacheLimit+49)
	if _, ok := cache.lookup(newestKey); !ok {
		t.Fatal("the newest entry should have been kept")
	}
}

func TestPreflightCacheExpiresAfterMaxAge(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cache := NewPreflightCache()
	cache.now = func() time.Time { return now }
	cache.store("k", preflightCacheEntry{allowOrigin: "*", allowMethods: "GET", expiresAt: now.Add(10 * time.Second)})
	ctx := Context{Origin: preflightTestOrigin}
	if !cache.Covers("k", http.MethodGet, nil, ctx) {
		t.Fatal("cache entry must be available within Max-Age")
	}
	now = now.Add(11 * time.Second)
	if cache.Covers("k", http.MethodGet, nil, ctx) {
		t.Fatal("cache entry must be expired after Max-Age")
	}
}

func TestParsePreflightMaxAge(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw  string
		want time.Duration
	}{
		{"", 0},
		{" ", 0},
		{"-1", 0},
		{"abc", 0},
		{"0", 0},
		{" 120 ", 120 * time.Second},
		{"99999", 99999 * time.Second},
	}
	for _, tc := range cases {
		if got := parsePreflightMaxAge(tc.raw); got != tc.want {
			t.Fatalf("parsePreflightMaxAge(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestPreflightCacheStoreAndCoverage(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cache := NewPreflightCache()
	cache.now = func() time.Time { return now }
	cache.Store("k", cachedPreflightResponse("120"))
	entry, ok := cache.lookup("k")
	if !ok {
		t.Fatal("entry must be stored")
	}
	if entry.allowOrigin != preflightTestOrigin || !entry.allowCredentials {
		t.Fatalf("stored origin credentials = %+v", entry)
	}
	if !entry.expiresAt.Equal(now.Add(120 * time.Second)) {
		t.Fatalf("expiresAt = %v, want %v", entry.expiresAt, now.Add(120*time.Second))
	}
	ctx := Context{Origin: preflightTestOrigin}
	if !cache.Covers("k", http.MethodPost, []string{"content-type"}, ctx) {
		t.Fatal("matching method and header must be covered")
	}
	if cache.Covers("k", http.MethodPost, []string{"x-other"}, ctx) {
		t.Fatal("a new header must invalidate coverage")
	}
	if cache.Covers("k", http.MethodDelete, nil, ctx) {
		t.Fatal("an unlisted method must invalidate coverage")
	}
	otherOrigin := Context{Origin: "https://other.example.com"}
	if cache.Covers("k", http.MethodPost, nil, otherOrigin) {
		t.Fatal("a different origin must invalidate coverage")
	}
}

func TestPreflightCacheClampsAtFiveMinutes(t *testing.T) {
	now := time.Unix(2_000_000_000, 0)
	cache := NewPreflightCache()
	cache.now = func() time.Time { return now }
	cache.Store("k", cachedPreflightResponse("99999999"))
	entry, ok := cache.lookup("k")
	if !ok {
		t.Fatal("entry must be stored")
	}
	if want := now.Add(300 * time.Second); !entry.expiresAt.Equal(want) {
		t.Fatalf("expiresAt = %v, want capped value %v", entry.expiresAt, want)
	}
	ctx := Context{Origin: preflightTestOrigin}
	now = now.Add(4 * time.Minute)
	if !cache.Covers("k", http.MethodPost, nil, ctx) {
		t.Fatal("entry must remain valid within the cap")
	}
	now = now.Add(2 * time.Minute)
	if cache.Covers("k", http.MethodPost, nil, ctx) {
		t.Fatal("entry must expire beyond the cap")
	}
}

func TestPreflightCacheRequiresPositiveMaxAge(t *testing.T) {
	for _, maxAge := range []string{"", "0", "-1", "abc"} {
		cache := NewPreflightCache()
		cache.Store("k", cachedPreflightResponse(maxAge))
		ctx := Context{Origin: preflightTestOrigin}
		if cache.Covers("k", http.MethodPost, nil, ctx) {
			t.Fatalf("Max-Age %q must not be cached", maxAge)
		}
	}
}

func TestPreflightCacheRejectsUnsuccessfulResponse(t *testing.T) {
	cache := NewPreflightCache()
	resp := cachedPreflightResponse("60")
	resp.StatusCode = http.StatusInternalServerError
	cache.Store("k", resp)
	ctx := Context{Origin: preflightTestOrigin}
	if cache.Covers("k", http.MethodPost, nil, ctx) {
		t.Fatal("a non-2xx preflight must not be cached")
	}
}

func TestPreflightCacheCredentialAndWildcardScope(t *testing.T) {
	cache := NewPreflightCache()
	resp := cachedPreflightResponse("60")
	resp.Header.Set("Access-Control-Allow-Origin", "*")
	resp.Header.Del("Access-Control-Allow-Credentials")
	resp.Header.Set("Access-Control-Allow-Methods", "*")
	resp.Header.Set("Access-Control-Allow-Headers", "*")
	cache.Store("k", resp)
	uncredentialed := Context{Origin: preflightTestOrigin}
	if !cache.Covers("k", http.MethodPut, []string{"x-custom"}, uncredentialed) {
		t.Fatal("wildcards must cover an uncredentialed request")
	}
	if cache.Covers("k", http.MethodGet, []string{"authorization"}, uncredentialed) {
		t.Fatal("wildcard must not cover Authorization")
	}
	credentialed := Context{Origin: preflightTestOrigin, WithCredentials: true}
	if cache.Covers("k", http.MethodPut, []string{"x-custom"}, credentialed) {
		t.Fatal("wildcard origin and headers must not cover a credentialed request")
	}
}

func TestNewPreflightKeyScope(t *testing.T) {
	t.Parallel()
	target := mustParseURL(t, "https://api.example.com/x?a=1#first")
	base := NewPreflightKey(preflightTestOrigin, target, false)
	otherFragment := *target
	otherFragment.Fragment = "second"
	otherFragment.RawFragment = "second"
	if got := NewPreflightKey(preflightTestOrigin, &otherFragment, false); got != base {
		t.Fatal("fragment differences must not change the cache key")
	}
	otherQuery := *target
	otherQuery.RawQuery = "a=2"
	if got := NewPreflightKey(preflightTestOrigin, &otherQuery, false); got == base {
		t.Fatal("query differences must change the cache key")
	}
	if got := NewPreflightKey("https://other.example.com", target, false); got == base {
		t.Fatal("origin differences must change the cache key")
	}
	if got := NewPreflightKey(preflightTestOrigin, target, true); got == base {
		t.Fatal("credential mode must change the cache key")
	}
}

func TestPreflightCacheZeroValueAndNilReceiver(t *testing.T) {
	var cache PreflightCache
	cache.Store("zero", cachedPreflightResponse("60"))
	ctx := Context{Origin: preflightTestOrigin}
	if !cache.Covers("zero", http.MethodPost, nil, ctx) {
		t.Fatal("zero-value cache must be ready for use")
	}
	var nilCache *PreflightCache
	nilCache.Store("nil", cachedPreflightResponse("60"))
	if nilCache.Covers("nil", http.MethodPost, nil, ctx) {
		t.Fatal("nil cache must not cover a request")
	}
}

func TestPreflightCacheConcurrentAccess(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cache := NewPreflightCache()
	cache.now = func() time.Time { return now }
	ctx := Context{Origin: preflightTestOrigin}
	const workers = 8
	const iterations = 100
	var wg sync.WaitGroup
	errors := make(chan error, workers)
	for worker := range workers {
		wg.Go(func() {
			for i := range iterations {
				key := fmt.Sprintf("key-%d", (worker+i)%32)
				cache.Store(key, cachedPreflightResponse("60"))
				if !cache.Covers(key, http.MethodPost, []string{"content-type"}, ctx) {
					errors <- fmt.Errorf("worker %d lost coverage for %s", worker, key)
					return
				}
			}
		})
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
}
