package client

import (
	"errors"
	"sync"
)

var errSessionRegistryFull = errors.New("MCP session registry is full")

type session struct {
	id      string
	version string
}

type handshakeFlight struct {
	done      chan struct{}
	requested string
	response  MCPResponse
	session   *session
	secrets   []string
	err       error
	once      sync.Once
}

type handshakeResult struct {
	session  *session
	response MCPResponse
	secrets  []string
	err      error
}

type registryEntry struct {
	session   *session
	stateless bool
	flight    *handshakeFlight
	lastUsed  uint64
}

type sessionSnapshot struct {
	session   *session
	stateless bool
}

// SessionRegistry retains a bounded LRU set of stateless and initialized endpoints.
// Handshakes are single-flight per endpoint; the registry never performs network I/O.
type SessionRegistry struct {
	mu      sync.Mutex
	limit   int
	clock   uint64
	entries map[string]*registryEntry
	closed  bool
}

// NewSessionRegistry creates a registry retaining at most limit endpoint entries.
// Non-positive limits select DefaultMaxSessions.
func NewSessionRegistry(limit int) *SessionRegistry {
	if limit <= 0 {
		limit = DefaultMaxSessions
	}
	return &SessionRegistry{limit: limit, entries: make(map[string]*registryEntry)}
}

// Len returns the number of retained endpoint entries, including handshakes in flight.
func (r *SessionRegistry) Len() int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.entries)
}

// Close releases retained entries and wakes handshake waiters. In-flight HTTP
// operations remain owned by their callers and must be canceled by the Client.
func (r *SessionRegistry) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	flights := make([]*handshakeFlight, 0)
	for _, entry := range r.entries {
		if entry.flight != nil {
			flights = append(flights, entry.flight)
		}
	}
	r.entries = make(map[string]*registryEntry)
	r.mu.Unlock()
	for _, flight := range flights {
		flight.once.Do(func() {
			flight.err = ErrClientClosed
			close(flight.done)
		})
	}
}

func (r *SessionRegistry) snapshot(key string) (sessionSnapshot, bool) {
	if r == nil {
		return sessionSnapshot{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return sessionSnapshot{}, false
	}
	entry := r.entries[key]
	if entry == nil {
		return sessionSnapshot{}, false
	}
	r.touchLocked(entry)
	return sessionSnapshot{session: entry.session, stateless: entry.stateless}, true
}

func (r *SessionRegistry) begin(key, requested string, force bool) (*session, *handshakeFlight, bool, error) {
	if r == nil {
		return nil, nil, false, ErrClientClosed
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, nil, false, ErrClientClosed
	}
	entry := r.entries[key]
	if entry == nil {
		entry = r.createEntryLocked(key)
		if entry == nil {
			return nil, nil, false, errSessionRegistryFull
		}
	}
	r.touchLocked(entry)
	if !force && entry.session != nil && sessionVersionMatches(entry.session, requested) {
		return entry.session, nil, false, nil
	}
	if entry.flight != nil {
		return nil, entry.flight, false, nil
	}
	flight := &handshakeFlight{done: make(chan struct{}), requested: requested}
	entry.flight = flight
	return nil, flight, true, nil
}

func (r *SessionRegistry) finish(key string, flight *handshakeFlight, result handshakeResult) {
	if flight == nil {
		return
	}
	flight.once.Do(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if entry := r.entries[key]; entry != nil && entry.flight == flight {
			entry.flight = nil
			if result.err == nil && result.session != nil && result.session.id != "" {
				entry.session = result.session
				entry.stateless = false
				r.touchLocked(entry)
			} else if entry.session == nil && !entry.stateless {
				delete(r.entries, key)
			} else {
				r.touchLocked(entry)
			}
		}
		flight.response = cloneMCPResponse(result.response)
		flight.session = result.session
		flight.secrets = append([]string(nil), result.secrets...)
		flight.err = result.err
		close(flight.done)
	})
}

func (r *SessionRegistry) invalidate(key string, expected *session) {
	if r == nil || expected == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.entries[key]
	if entry == nil || entry.session != expected {
		return
	}
	entry.session = nil
	entry.stateless = false
	if entry.flight == nil {
		delete(r.entries, key)
	}
}

func (r *SessionRegistry) rememberStateless(key string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	entry := r.entries[key]
	if entry == nil {
		entry = r.createEntryLocked(key)
		if entry == nil {
			return
		}
	}
	if entry.session != nil || entry.flight != nil {
		return
	}
	entry.stateless = true
	r.touchLocked(entry)
}

func (r *SessionRegistry) createEntryLocked(key string) *registryEntry {
	if r.limit <= 0 {
		r.limit = DefaultMaxSessions
	}
	if r.entries == nil {
		r.entries = make(map[string]*registryEntry)
	}
	if len(r.entries) >= r.limit && !r.evictLocked() {
		return nil
	}
	entry := &registryEntry{}
	r.entries[key] = entry
	return entry
}

func (r *SessionRegistry) evictLocked() bool {
	var oldestKey string
	var oldest *registryEntry
	for key, entry := range r.entries {
		if entry.flight != nil {
			continue
		}
		if oldest == nil || entry.lastUsed < oldest.lastUsed {
			oldestKey, oldest = key, entry
		}
	}
	if oldest == nil {
		return false
	}
	delete(r.entries, oldestKey)
	return true
}

func (r *SessionRegistry) touchLocked(entry *registryEntry) {
	r.clock++
	entry.lastUsed = r.clock
}

func sessionVersionMatches(s *session, requested string) bool {
	return s != nil && (requested == "" || s.version == requested)
}
