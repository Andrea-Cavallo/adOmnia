package socketio

import (
	"testing"
	"time"
)

// Adapted from the upstream TestSocketIOPendingAckEviction.
func TestAckTrackerEvictsPendingAcks(t *testing.T) {
	t.Parallel()
	tracker := NewAckTracker(20 * time.Millisecond)
	tracker.Register("session-1", "evt")
	tracker.Register("session-1", "evt2")

	if got := tracker.PendingCount("session-1"); got != 2 {
		t.Fatalf("expected 2 pending acks, got %d", got)
	}

	time.Sleep(80 * time.Millisecond)

	if got := tracker.PendingCount("session-1"); got != 0 {
		t.Fatalf("expected pending acks to be evicted after the timeout, got %d", got)
	}
}

// Adapted from the upstream TestSocketIOPendingAckMonotonicIDs.
func TestAckTrackerMonotonicIDs(t *testing.T) {
	t.Parallel()
	tracker := NewAckTracker(0) // eviction disabled
	id1, ch1 := tracker.Register("s", "a")
	id2, ch2 := tracker.Register("s", "b")
	if id1 == id2 {
		t.Fatalf("expected distinct ack ids, got %d twice", id1)
	}
	if ch1 == nil || ch2 == nil {
		t.Fatal("expected non-nil ack channels")
	}
	if got := tracker.PendingCount("s"); got != 2 {
		t.Fatalf("expected 2 pending acks with eviction disabled, got %d", got)
	}
}

func TestAckTrackerResolve(t *testing.T) {
	t.Parallel()
	tracker := NewAckTracker(0)
	ackID, ch := tracker.Register("s", "greet")

	pending, ok := tracker.Resolve("s", ackID)
	if !ok {
		t.Fatal("expected the ack to still be pending")
	}
	if pending.EventName != "greet" || pending.Ch != ch {
		t.Fatalf("unexpected pending ack: %+v", pending)
	}
	if _, ok := tracker.Resolve("s", ackID); ok {
		t.Fatal("a resolved ack must not resolve twice")
	}
	if got := tracker.PendingCount("s"); got != 0 {
		t.Fatalf("expected no pending acks after resolve, got %d", got)
	}
}

func TestAckTrackerCancelAndClear(t *testing.T) {
	t.Parallel()
	tracker := NewAckTracker(0)
	ackID, _ := tracker.Register("s", "a")
	tracker.Register("s", "b")

	tracker.Cancel("s", ackID)
	if got := tracker.PendingCount("s"); got != 1 {
		t.Fatalf("expected cancel to drop one ack, got %d pending", got)
	}

	tracker.Clear("s")
	if got := tracker.PendingCount("s"); got != 0 {
		t.Fatalf("expected clear to drop every ack, got %d pending", got)
	}
	id, _ := tracker.Register("s", "c")
	if id != 1 {
		t.Fatalf("expected the id counter to restart at 1 after clear, got %d", id)
	}

	tracker.Register("other", "x")
	tracker.ClearAll()
	if got := tracker.PendingCount("other"); got != 0 {
		t.Fatalf("expected ClearAll to drop every session, got %d pending", got)
	}
	if got := tracker.PendingCount("s"); got != 0 {
		t.Fatalf("expected ClearAll to drop every session, got %d pending", got)
	}
}
