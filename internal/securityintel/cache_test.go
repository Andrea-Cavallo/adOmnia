package securityintel

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAdvisoryCachePersistsAcrossInstances(t *testing.T) {
	dir := t.TempDir()
	cache := NewAdvisoryCache(dir)
	if cache.Count() != 0 || cache.LastUpdated() != "" {
		t.Fatalf("new cache must be empty")
	}
	if !cache.ExpiredFor("Go", "m", "v1") {
		t.Fatal("missing entry must be reported expired")
	}
	cache.Put("Go", "m", "v1", []Advisory{{ID: "GO-1"}})
	if cache.ExpiredFor("Go", "m", "v1") {
		t.Fatal("fresh entry must not be expired")
	}
	if _, err := os.Stat(filepath.Join(dir, cacheFileName)); err != nil {
		t.Fatalf("database file not written: %v", err)
	}

	reopened := NewAdvisoryCache(dir)
	advisories, found := reopened.Get("Go", "m", "v1")
	if !found || len(advisories) != 1 || advisories[0].ID != "GO-1" {
		t.Fatalf("Get after reopen = %+v %v", advisories, found)
	}
	if _, found := reopened.Get("Go", "m", "v2"); found {
		t.Fatal("other version must miss")
	}
	if reopened.Count() != 1 || reopened.LastUpdated() == "" {
		t.Fatalf("count=%d last=%q", reopened.Count(), reopened.LastUpdated())
	}
}

func TestAdvisoryCacheExpiryAndEviction(t *testing.T) {
	cache := NewAdvisoryCache(t.TempDir())
	cache.MaxEntries = 2
	cache.Put("Go", "a", "1", nil)
	// Forza la voce "a" a essere vecchia: è quella da sfrattare.
	cache.mu.Lock()
	for key, entry := range cache.entries {
		entry.FetchedAt = time.Now().Add(-30 * 24 * time.Hour).UTC().Format(time.RFC3339)
		cache.entries[key] = entry
	}
	cache.mu.Unlock()
	if _, found := cache.Get("Go", "a", "1"); found {
		t.Fatal("entry older than the TTL must miss")
	}
	if !cache.ExpiredFor("Go", "a", "1") {
		t.Fatal("old entry must be expired")
	}
	cache.Put("Go", "b", "1", nil)
	cache.Put("Go", "c", "1", nil)
	if cache.Count() != 2 {
		t.Fatalf("count = %d, want 2 after eviction", cache.Count())
	}
	if _, found := cache.Get("Go", "c", "1"); !found {
		t.Fatal("newest entry must survive eviction")
	}
	if !cache.expired(cacheEntry{FetchedAt: "not a date"}) {
		t.Fatal("unparseable date must count as expired")
	}
	cache.TTL = 0
	if cache.expired(cacheEntry{FetchedAt: time.Now().UTC().Format(time.RFC3339)}) {
		t.Fatal("zero TTL must fall back to the default")
	}
}

func TestAdvisoryCacheDisabledAndCorrupt(t *testing.T) {
	var nilCache *AdvisoryCache
	if _, found := nilCache.Get("Go", "m", "1"); found || nilCache.Count() != 0 || nilCache.LastUpdated() != "" || !nilCache.ExpiredFor("Go", "m", "1") {
		t.Fatal("nil cache must behave as empty")
	}
	nilCache.Put("Go", "m", "1", nil) // non deve andare in panic

	disabled := &AdvisoryCache{}
	disabled.Put("Go", "m", "1", nil)
	if _, found := disabled.Get("Go", "m", "1"); found {
		t.Fatal("cache without a folder is disabled")
	}
	disabled.save()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, cacheFileName), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	corrupt := NewAdvisoryCache(dir)
	if corrupt.Count() != 0 || !corrupt.stale {
		t.Fatalf("corrupt database must start empty and be marked stale")
	}

	// Una cartella che è un file: la scrittura fallisce ma non blocca nulla.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	unwritable := NewAdvisoryCache(filepath.Join(blocker, "sub"))
	unwritable.Put("Go", "m", "1", nil)
	if !unwritable.stale {
		t.Fatal("write failure must mark the cache stale")
	}
	if _, found := unwritable.Get("Go", "m", "1"); !found {
		t.Fatal("in-memory entry must remain usable")
	}
}

func TestCacheKeyIsStableAndDistinct(t *testing.T) {
	if first, again := cacheKey("Go", "a", "1"), cacheKey("Go", "a", "1"); first != again {
		t.Fatal("key must be stable")
	}
	if cacheKey("Go", "a", "1") == cacheKey("Go", "a1", "") {
		t.Fatal("separator must keep keys distinct")
	}
}
