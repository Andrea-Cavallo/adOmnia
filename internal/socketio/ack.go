package socketio

import (
	"sync"
	"time"
)

// DefaultAckTimeout is how long a pending ack stays registered before eviction when the caller
// does not pick its own timeout.
const DefaultAckTimeout = 60 * time.Second

// PendingAck is one outstanding Socket.IO acknowledgement request.
type PendingAck struct {
	// EventName is the event the ack answers.
	EventName string
	// Ch receives the AckEvent when the server answers; it is buffered so the read loop never
	// blocks on a delivery.
	Ch chan AckEvent
}

// AckTracker tracks the outstanding acknowledgements of every session and evicts them after a
// timeout, so a server that never answers cannot grow the pending map without bounds.
type AckTracker struct {
	mu       sync.Mutex
	timeout  time.Duration
	counters map[string]int
	pending  map[string]map[int]PendingAck
}

// NewAckTracker returns a tracker that evicts pending acks after timeout. A timeout <= 0
// disables eviction.
func NewAckTracker(timeout time.Duration) *AckTracker {
	return &AckTracker{
		timeout:  timeout,
		counters: make(map[string]int),
		pending:  make(map[string]map[int]PendingAck),
	}
}

// Register records a new pending ack for sessionID and returns its id and channel. Ids are
// monotonic per session, starting at 1.
func (t *AckTracker) Register(sessionID, eventName string) (int, chan AckEvent) {
	t.mu.Lock()
	t.counters[sessionID]++
	ackID := t.counters[sessionID]
	ackCh := make(chan AckEvent, 1)
	if t.pending[sessionID] == nil {
		t.pending[sessionID] = make(map[int]PendingAck)
	}
	t.pending[sessionID][ackID] = PendingAck{EventName: eventName, Ch: ackCh}
	t.mu.Unlock()
	t.scheduleEviction(sessionID, ackID)
	return ackID, ackCh
}

// scheduleEviction drops the ack after the tracker timeout; a resolved or cancelled ack is
// already gone and the delete is a no-op.
func (t *AckTracker) scheduleEviction(sessionID string, ackID int) {
	if t.timeout <= 0 {
		return
	}
	time.AfterFunc(t.timeout, func() {
		t.mu.Lock()
		if pending, ok := t.pending[sessionID]; ok {
			delete(pending, ackID)
		}
		t.mu.Unlock()
	})
}

// Resolve removes the pending ack with the given id and returns it, so the caller can deliver
// the answer. The second return value reports whether the ack was still pending.
func (t *AckTracker) Resolve(sessionID string, ackID int) (PendingAck, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	pending, ok := t.pending[sessionID][ackID]
	if ok {
		delete(t.pending[sessionID], ackID)
	}
	return pending, ok
}

// Cancel drops a pending ack without delivering it, e.g. when the emit write failed.
func (t *AckTracker) Cancel(sessionID string, ackID int) {
	t.mu.Lock()
	delete(t.pending[sessionID], ackID)
	t.mu.Unlock()
}

// PendingCount returns how many acks are still outstanding for sessionID.
func (t *AckTracker) PendingCount(sessionID string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.pending[sessionID])
}

// Clear drops every pending ack of sessionID and restarts its id counter, e.g. when the
// session disconnects.
func (t *AckTracker) Clear(sessionID string) {
	t.mu.Lock()
	delete(t.pending, sessionID)
	delete(t.counters, sessionID)
	t.mu.Unlock()
}

// ClearAll drops every pending ack of every session.
func (t *AckTracker) ClearAll() {
	t.mu.Lock()
	t.pending = make(map[string]map[int]PendingAck)
	t.counters = make(map[string]int)
	t.mu.Unlock()
}
