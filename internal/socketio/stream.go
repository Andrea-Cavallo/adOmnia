package socketio

import (
	"fmt"
	"net/http"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

// Stream event types carried in StreamEvent.Type.
const (
	// StreamTypeOpen carries an OpenEvent.
	StreamTypeOpen = "open"
	// StreamTypeEvent carries a Message.
	StreamTypeEvent = "event"
	// StreamTypeClose carries a CloseEvent.
	StreamTypeClose = "close"
	// StreamTypeError carries an ErrorEvent.
	StreamTypeError = "error"
	// StreamTypeReconnect carries a ReconnectEvent.
	StreamTypeReconnect = "reconnect"
	// StreamTypeAck carries an AckEvent.
	StreamTypeAck = "ack"
	// StreamTypeDone carries no data and ends the stream.
	StreamTypeDone = "done"
)

// maxQueuedEvents bounds one client's pending stream events. When the queue is full the
// oldest event is evicted, so a slow consumer cannot grow memory without bound and the most
// recent events survive.
const maxQueuedEvents = 128

// StreamEvent is one message on the /socketio/stream SSE feed, written as a single data:
// line. Type says which existing event shape Data carries: OpenEvent for StreamTypeOpen,
// Message for StreamTypeEvent, and CloseEvent, ErrorEvent, ReconnectEvent or AckEvent for
// their own types, each with its existing JSON tags unchanged. StreamTypeDone carries no
// Data and ends the stream; Dropped then reports how many events the bounded queue evicted
// before delivery.
type StreamEvent struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
	Data      any    `json:"data,omitempty"`
	Dropped   uint64 `json:"dropped,omitzero"`
}

// client is one session's delivery state: a bounded queue of stream events filled by the
// session's callbacks on the session goroutine and drained by at most one attached stream.
// done is closed by the OnDone callback, which the manager fires last on the session
// goroutine after every other callback, so no push can follow it.
type client struct {
	sessionID string
	redactor  *secretRedactor
	done      chan struct{}
	notify    chan struct{}
	doneOnce  sync.Once

	mu        sync.Mutex
	queue     []StreamEvent
	dropped   uint64
	streaming bool
}

func newClient(sessionID string, redactor *secretRedactor) *client {
	return &client{
		sessionID: sessionID,
		redactor:  redactor,
		done:      make(chan struct{}),
		notify:    make(chan struct{}, 1),
	}
}

// push appends one event, evicting the oldest when the queue is full. It never blocks: the
// session goroutine must return from its callbacks promptly.
func (c *client) push(event StreamEvent) {
	c.mu.Lock()
	if len(c.queue) >= maxQueuedEvents {
		c.queue = c.queue[1:]
		c.dropped++
	}
	c.queue = append(c.queue, event)
	c.mu.Unlock()
	select {
	case c.notify <- struct{}{}:
	default:
	}
}

// next pops the oldest queued event.
func (c *client) next() (StreamEvent, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.queue) == 0 {
		return StreamEvent{}, false
	}
	event := c.queue[0]
	c.queue[0] = StreamEvent{}
	c.queue = c.queue[1:]
	return event, true
}

// terminated reports whether the session's terminal signal has fired.
func (c *client) terminated() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// droppedCount returns how many events the bounded queue evicted before delivery.
func (c *client) droppedCount() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dropped
}

// attach claims the single stream slot; it reports false when a stream is already attached.
func (c *client) attach() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.streaming {
		return false
	}
	c.streaming = true
	return true
}

// detach releases the stream slot.
func (c *client) detach() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.streaming = false
}

// markDone closes the terminal signal exactly once.
func (c *client) markDone() {
	c.doneOnce.Do(func() { close(c.done) })
}

// callbacks maps the manager's session callbacks onto the client queue. The manager already
// redacts messages, handshake headers and URLs; the server re-applies the session redactor to
// the free-text fields it forwards (event and ack args) so a server echoing a credential
// cannot leak it onto the stream.
func (c *client) callbacks() Callbacks {
	return Callbacks{
		OnOpen: func(event OpenEvent) {
			c.push(StreamEvent{Type: StreamTypeOpen, SessionID: c.sessionID, Data: event})
		},
		OnEvent: func(event Message) {
			event.Message = c.redactor.text(event.Message)
			event.Args = redactArgs(c.redactor, event.Args)
			c.push(StreamEvent{Type: StreamTypeEvent, SessionID: c.sessionID, Data: event})
		},
		OnClose: func(event CloseEvent) {
			event.Message = c.redactor.text(event.Message)
			c.push(StreamEvent{Type: StreamTypeClose, SessionID: c.sessionID, Data: event})
		},
		OnError: func(event ErrorEvent) {
			event.Message = c.redactor.text(event.Message)
			c.push(StreamEvent{Type: StreamTypeError, SessionID: c.sessionID, Data: event})
		},
		OnReconnect: func(event ReconnectEvent) {
			c.push(StreamEvent{Type: StreamTypeReconnect, SessionID: c.sessionID, Data: event})
		},
		OnAck: func(event AckEvent) {
			event.Args = redactArgs(c.redactor, event.Args)
			c.push(StreamEvent{Type: StreamTypeAck, SessionID: c.sessionID, Data: event})
		},
		OnDone: c.markDone,
	}
}

// redactArgs applies the redactor to every raw JSON argument, copying the slice.
func redactArgs(redactor *secretRedactor, args []string) []string {
	if len(args) == 0 {
		return args
	}
	redacted := make([]string, len(args))
	for i, arg := range args {
		redacted[i] = redactor.text(arg)
	}
	return redacted
}

// handleStream serves GET /socketio/stream?sessionId=... as an SSE feed of the session's
// events. One stream per session: a second concurrent attach is refused with 409. When the
// session ends the handler drains every queued event, sends a StreamTypeDone message and
// closes the stream so the client does not reconnect against a finished session.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse{Error: "GET required"})
		return
	}
	sessionID := r.URL.Query().Get("sessionId")
	if sessionID == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "sessionId is required"})
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "streaming unsupported"})
		return
	}
	s.mu.Lock()
	c := s.clients[sessionID]
	s.mu.Unlock()
	if c == nil {
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "unknown session"})
		return
	}
	if !c.attach() {
		writeJSON(w, http.StatusConflict, errorResponse{Error: "a stream is already attached to this session"})
		return
	}
	defer c.detach()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	for {
		if event, queued := c.next(); queued {
			if err := writeStreamEvent(w, event); err != nil {
				return
			}
			flusher.Flush()
			continue
		}
		if c.terminated() {
			// Terminal drain: the queue is empty and the session is over.
			done := StreamEvent{Type: StreamTypeDone, SessionID: sessionID, Dropped: c.droppedCount()}
			_ = writeStreamEvent(w, done) // best effort: the client may already be gone
			flusher.Flush()
			s.removeClient(sessionID, c)
			return
		}
		select {
		case <-c.notify:
		case <-c.done:
		case <-r.Context().Done():
			return
		}
	}
}

// writeStreamEvent writes one StreamEvent as an SSE data line.
func writeStreamEvent(w http.ResponseWriter, event StreamEvent) error {
	data, err := jsonutil.Marshal(event)
	if err != nil {
		return fmt.Errorf("encoding stream event: %w", err)
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
		return fmt.Errorf("writing stream event: %w", err)
	}
	return nil
}
