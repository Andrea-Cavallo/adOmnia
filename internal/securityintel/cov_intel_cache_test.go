package securityintel

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCovIntelCacheRetainsMemoryWhenPersistenceWriteFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, cacheFileName), 0o755); err != nil {
		t.Fatal(err)
	}
	cache := NewAdvisoryCache(dir)
	want := Advisory{ID: "GO-1", Summary: "in memory"}
	cache.Put("Go", "example.com/m", "1", []Advisory{want})
	if !cache.stale {
		t.Fatal("a failed persistence write must mark the cache stale")
	}
	got, found := cache.Get("Go", "example.com/m", "1")
	if !found || len(got) != 1 || got[0].ID != want.ID || got[0].Summary != want.Summary {
		t.Fatalf("in-memory entry was lost after write failure: %+v, found=%v", got, found)
	}
	if cache.Count() != 1 {
		t.Fatalf("cache count = %d, want the in-memory entry retained", cache.Count())
	}
}
