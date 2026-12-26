// Package tunnel carries TCP connections that start from a server (forwarded ports, routed requests) as Chunk frames of the helper
// channel. Every stream has its own window, so a slow browser never blocks the calls and events that
// share the channel, and never grows memory beyond that window.
package tunnel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

const (
	window      = 256 << 10 // bytes a peer may send before the other side has read them
	chunkSize   = 32 << 10  // small, so tunnel data and editor calls take turns on the channel
	maxStreams  = 256
	dialTimeout = 10 * time.Second
	// drainTimeout is how long the last data of an ended stream may wait for a program that does not read.
	drainTimeout  = 30 * time.Second
	lingerTimeout = 5 * time.Second
)

// Operations, in Frame.Method; Frame.ID is the stream.
const (
	opOpen   = "open" // to the loopback
	opDial   = "dial" // to any host the server reaches
	opOpened = "opened"
	opData   = "data"
	opCredit = "credit"
	opEOF    = "eof"
	opClose  = "close"
)

// message is the payload of every operation.
// ponytail: base64 inside JSON costs a third more bandwidth; binary frames need a protocol version bump.
type message struct {
	Host   string `json:"host,omitempty"`
	Port   int    `json:"port,omitzero"`
	Data   []byte `json:"data,omitempty"`
	Credit int    `json:"credit,omitzero"`
	Error  string `json:"error,omitempty"`
}

var errClosed = errors.New("the tunnel is closed")

// Mux multiplexes the streams of one helper connection.
type Mux struct {
	send    func(protocol.Frame) error
	dials   bool
	mu      sync.Mutex
	streams map[string]*Stream
	seq     uint64
	closed  bool
}

// New creates one end. send writes a frame and may block; dials allows the peer to open connections
// from here: only the helper does, a server must never reach the ports of the desktop.
func New(send func(protocol.Frame) error, dials bool) *Mux {
	return &Mux{send: send, dials: dials, streams: map[string]*Stream{}}
}

func (m *Mux) add(id string) (*Stream, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, errClosed
	}
	if len(m.streams) >= maxStreams {
		return nil, fmt.Errorf("too many connections through the tunnels (limit %d)", maxStreams)
	}
	if id == "" {
		m.seq++
		id = strconv.FormatUint(m.seq, 10)
	}
	if m.streams[id] != nil {
		return nil, errors.New("duplicated tunnel stream")
	}
	s := &Stream{mux: m, id: id, credit: window, opened: make(chan struct{}), done: make(chan struct{})}
	s.cond = sync.NewCond(&s.mu)
	m.streams[id] = s
	return s, nil
}

func (m *Mux) write(id, operation string, body message) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return m.send(protocol.Frame{Kind: protocol.Chunk, ID: id, Method: operation, Payload: payload})
}

// Open connects to a loopback port of the peer. The error says what the peer found there.
func (m *Mux) Open(ctx context.Context, port int) (*Stream, error) {
	return m.start(ctx, opOpen, message{Port: port})
}

// Dial connects to a host as the peer resolves and reaches it: localhost is the peer itself.
func (m *Mux) Dial(ctx context.Context, host string, port int) (*Stream, error) {
	return m.start(ctx, opDial, message{Host: host, Port: port})
}

func (m *Mux) start(ctx context.Context, operation string, target message) (*Stream, error) {
	s, err := m.add("")
	if err != nil {
		return nil, err
	}
	s.remote = address(net.JoinHostPort(target.Host, strconv.Itoa(target.Port)))
	if err := m.write(s.id, operation, target); err != nil {
		s.end(errClosed, true)
		return nil, err
	}
	select {
	case <-s.opened:
		return s, nil
	case <-s.done:
		select {
		case <-s.opened: // opened and already over: what the server said is still to be read
			return s, nil
		default:
			return nil, s.failure()
		}
	case <-ctx.Done():
		_ = s.Close()
		return nil, ctx.Err()
	}
}

// Handle takes one Chunk frame. It never blocks: the caller is the read loop of the whole channel.
func (m *Mux) Handle(frame protocol.Frame) {
	var body message
	if json.Unmarshal(frame.Payload, &body) != nil {
		return
	}
	if frame.Method == opOpen || frame.Method == opDial {
		dial := func(ctx context.Context) (net.Conn, error) { return dialLoopback(ctx, body.Port) }
		if frame.Method == opDial {
			dial = func(ctx context.Context) (net.Conn, error) { return dialHost(ctx, body.Host, body.Port) }
		}
		m.accept(frame.ID, dial)
		return
	}
	m.mu.Lock()
	s := m.streams[frame.ID]
	m.mu.Unlock()
	if s != nil { // else closed here while the frame was on its way
		s.handle(frame.Method, body)
	}
}

func (m *Mux) accept(id string, dial func(context.Context) (net.Conn, error)) {
	if !m.dials || id == "" {
		return // no answer: a hostile server could pile them up
	}
	s, err := m.add(id)
	if err != nil {
		go func() { _ = m.write(id, opClose, message{Error: err.Error()}) }() // fails only with the channel
		return
	}
	go s.serve(dial)
}

// Close ends every stream. It sends nothing: the channel is already closing.
func (m *Mux) Close() {
	m.mu.Lock()
	m.closed = true
	streams := make([]*Stream, 0, len(m.streams))
	for _, s := range m.streams {
		streams = append(streams, s)
	}
	m.mu.Unlock()
	for _, s := range streams {
		s.end(errClosed, true)
	}
}

// Stream is one TCP connection through the channel. It is a net.Conn.
type Stream struct {
	mux    *Mux
	remote address
	id     string
	opened chan struct{}
	done   chan struct{}

	mu      sync.Mutex
	cond    *sync.Cond
	in      []byte // received and not read yet, at most window
	eof     bool   // the peer sends no more data
	credit  int    // bytes the peer still accepts
	started bool
	err     error // set once the stream ended

	readLimit, writeLimit limit
}

func (s *Stream) handle(operation string, body message) {
	switch operation {
	case opClose:
		err := errClosed
		if body.Error != "" {
			err = errors.New(body.Error)
		}
		s.end(err, false) // what arrived before is still readable
		return
	case opData:
		s.mu.Lock()
		overflow := len(s.in)+len(body.Data) > window
		if !overflow && s.err == nil && !s.eof {
			s.in = append(s.in, body.Data...)
		}
		s.mu.Unlock()
		if overflow {
			go s.fail(errors.New("the peer ignored the tunnel window"))
			return
		}
	case opOpened, opEOF, opCredit:
		s.mu.Lock()
		if operation == opOpened && !s.started {
			s.started = true
			close(s.opened)
		}
		s.eof = s.eof || operation == opEOF
		// Bounded: a hostile peer must not overflow it.
		s.credit = min(s.credit+min(max(body.Credit, 0), window), window)
		s.mu.Unlock()
	}
	s.cond.Broadcast()
}

// Read returns received data, then io.EOF after the peer's half-close.
func (s *Stream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	for len(s.in) == 0 && !s.eof && s.err == nil && !s.readLimit.passed {
		s.cond.Wait()
	}
	if s.readLimit.passed {
		s.mu.Unlock()
		return 0, os.ErrDeadlineExceeded
	}
	if len(s.in) == 0 {
		defer s.mu.Unlock()
		if s.eof {
			return 0, io.EOF
		}
		return 0, s.err
	}
	n := copy(p, s.in)
	s.in = s.in[n:]
	ended := s.err != nil
	s.mu.Unlock()
	if !ended {
		_ = s.mux.write(s.id, opCredit, message{Credit: n}) // a broken channel ends the stream by itself
	}
	return n, nil
}

// Write sends data, waiting while the peer has a full window unread.
func (s *Stream) Write(p []byte) (int, error) {
	written := 0
	for written < len(p) {
		s.mu.Lock()
		for s.credit == 0 && s.err == nil && !s.writeLimit.passed {
			s.cond.Wait()
		}
		if s.err != nil || s.writeLimit.passed {
			defer s.mu.Unlock()
			if s.err == nil {
				return written, os.ErrDeadlineExceeded
			}
			return written, s.err
		}
		n := min(len(p)-written, s.credit, chunkSize)
		s.credit -= n
		s.mu.Unlock()
		if err := s.mux.write(s.id, opData, message{Data: p[written : written+n]}); err != nil {
			return written, err
		}
		written += n
	}
	return written, nil
}

// CloseWrite tells the peer that no more data comes; reading goes on.
func (s *Stream) CloseWrite() error { return s.mux.write(s.id, opEOF, message{}) }

// Close ends the stream on both sides.
func (s *Stream) Close() error {
	s.fail(errClosed)
	return nil
}

func (s *Stream) fail(err error) {
	if s.end(err, true) {
		body := message{}
		if !errors.Is(err, errClosed) {
			body.Error = err.Error()
		}
		_ = s.mux.write(s.id, opClose, body) // a broken channel already ended the peer
	}
}

func (s *Stream) failure() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// end reports whether this call ended the stream.
func (s *Stream) end(err error, discard bool) bool {
	s.mu.Lock()
	first := s.err == nil
	if first {
		s.err = err
		close(s.done)
	}
	if discard {
		s.in = nil
	}
	s.mu.Unlock()
	s.cond.Broadcast()
	s.mux.mu.Lock()
	delete(s.mux.streams, s.id)
	s.mux.mu.Unlock()
	return first
}

// serve connects a stream opened by the peer.
func (s *Stream) serve(dial func(context.Context) (net.Conn, error)) {
	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	defer cancel()
	conn, err := dial(ctx)
	if err != nil {
		s.fail(err)
		return
	}
	if err := s.mux.write(s.id, opOpened, message{}); err != nil {
		_ = conn.Close()
		s.fail(errClosed)
		return
	}
	Relay(conn, s)
}

func dialLoopback(ctx context.Context, port int) (net.Conn, error) {
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("port %d is not valid", port)
	}
	var dialer net.Dialer
	for _, host := range []string{"127.0.0.1", "::1"} { // some dev servers listen on IPv6 only
		if conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port))); err == nil {
			return conn, nil
		}
	}
	return nil, fmt.Errorf("nothing is listening on port %d of the server", port)
}

func dialHost(ctx context.Context, host string, port int) (net.Conn, error) {
	if host == "" || strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return dialLoopback(ctx, port)
	}
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("port %d is not valid", port)
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("from the SSH server: %w", err)
	}
	return conn, nil
}

// Relay copies both ways until both directions end, or one fails, then closes conn and stream.
func Relay(conn net.Conn, stream *Stream) {
	closeBoth := func() {
		_ = conn.Close() // ending a connection: nothing to do about a failure
		_ = stream.Close()
	}
	defer closeBoth()
	go func() {
		<-stream.done
		if !stream.complete() {
			_ = conn.Close() // cut: also releases a write to a peer that reads nothing
			return
		}
		_ = conn.SetWriteDeadline(time.Now().Add(drainTimeout)) // fails only on a closed connection
	}()
	upstream := make(chan struct{})
	go func() {
		defer close(upstream)
		_, err := io.Copy(stream, conn)
		if err != nil && stream.failure() != nil && stream.complete() {
			// The peer answered and left without reading everything. Read the rest: closing a socket with
			// unread input resets it, and the answer still being delivered would be lost.
			_, _ = io.Copy(io.Discard, conn)
			return
		}
		if err != nil || stream.CloseWrite() != nil {
			closeBoth()
		}
	}()
	if _, err := io.Copy(conn, stream); err != nil {
		closeBoth()
	} else if half, ok := conn.(interface{ CloseWrite() error }); ok && half.CloseWrite() != nil {
		closeBoth()
	}
	select {
	case <-upstream:
	case <-stream.done: // everything was delivered: leave conn a moment to read it and close
		_ = conn.SetReadDeadline(time.Now().Add(lingerTimeout)) // fails only on a closed connection
		<-upstream
	}
}

// complete reports whether the peer sent all it had.
func (s *Stream) complete() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.eof
}
