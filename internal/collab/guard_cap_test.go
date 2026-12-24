package collab

import (
	"fmt"
	"testing"
	"time"
)

// The brute guard must not grow without bound: beyond maxGuardEntries the entries
// with the earliest unblock time are evicted (security audit F-25caa7a29e).
func TestBruteGuardEvictsBeyondTheCap(t *testing.T) {
	g := newBruteGuard()
	now := time.Now()
	g.now = func() time.Time { return now }
	for i := 0; i < maxGuardEntries+500; i++ {
		g.fail(fmt.Sprintf("10.0.%d.%d", i/256, i%256))
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.entries) > maxGuardEntries {
		t.Fatalf("guard entries grew past the cap: %d", len(g.entries))
	}
}

// Expired entries are purged first, so legitimate recent failures keep working.
func TestBruteGuardPurgesExpiredEntries(t *testing.T) {
	g := newBruteGuard()
	now := time.Now()
	g.now = func() time.Time { return now }
	g.fail("1.2.3.4")
	now = now.Add(guardMaxBackoff + time.Minute)
	for i := 0; i < maxGuardEntries+10; i++ {
		g.fail(fmt.Sprintf("10.1.%d.%d", i/256, i%256))
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.entries["1.2.3.4"]; ok {
		t.Fatal("expired entry was not purged")
	}
	if len(g.entries) > maxGuardEntries {
		t.Fatalf("guard entries grew past the cap: %d", len(g.entries))
	}
}
