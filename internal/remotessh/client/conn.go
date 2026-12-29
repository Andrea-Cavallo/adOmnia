package client

import (
	"bufio"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/tunnel"
)

// Conn is one running helper reached through one ssh process (no PTY; stdout = frames,
// stderr = diagnostics kept in a bounded log).
type Conn struct {
	generation uint64
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stream     *protocol.Stream
	hello      protocol.Hello
	logs       *LogRing
	onEvent    func(protocol.Frame)
	tunnels    *tunnel.Mux

	seq     atomic.Uint64
	mu      sync.Mutex
	slots   chan struct{} // bounds requests in flight
	pending map[string]chan protocol.Frame
	closed  bool
	done    chan struct{}
}

// errLost answers a request that was sent, or partly sent: the server may have completed it.
var errLost = &Error{Code: CodeDisconnected, Message: "The remote connection was lost. Reconnect to continue."}

// maxInFlight leaves room for cancelled requests the helper is still finishing.
const maxInFlight = protocol.MaxPending / 2

// handshakeTimeout bounds the wait for the helper's first frame.
const handshakeTimeout = 20 * time.Second

func startHelper(ctx context.Context, t *Transport, p Profile, path string, generation uint64, logs *LogRing, onEvent func(protocol.Frame)) (*Conn, error) {
	cmd := t.command(ctx, p, quote(path))
	env, done := t.asker.command()
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		done(false)
		if ctx.Err() != nil {
			return nil, &Error{Code: CodeCancelled, Message: "Cancelled."}
		}
		return nil, &Error{Code: CodeSSH, Message: "Cannot start ssh.", Detail: err.Error()}
	}
	signedIn := false
	defer func() { done(signedIn) }()
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			logs.Add("helper: " + scanner.Text())
		}
	}()
	c := &Conn{generation: generation, cmd: cmd, stdin: stdin, stream: &protocol.Stream{Reader: bufio.NewReaderSize(stdout, 64<<10), Writer: stdin}, logs: logs, onEvent: onEvent, slots: make(chan struct{}, maxInFlight), pending: map[string]chan protocol.Frame{}, done: make(chan struct{})}
	c.tunnels = tunnel.New(c.sendTunnel, false)
	hello, err := c.handshake(t.asker)
	if err != nil {
		c.kill()
		_ = cmd.Wait()
		<-stderrDone
		if ctx.Err() != nil {
			return nil, &Error{Code: CodeCancelled, Message: "Cancelled."}
		}
		if _, ok := errors.AsType[*Error](err); ok {
			return nil, err
		}
		return nil, &Error{Code: CodeHandshake, Message: "The helper did not answer with a valid handshake. A shell startup file that prints to stdout can cause this.", Detail: lastLines(logs.Text()+"\n"+err.Error(), 3)}
	}
	c.hello, signedIn = hello, true
	go c.readLoop()
	go c.ping()
	return c, nil
}

// ping tells the helper that this computer is still there: it stops its processes after a long silence.
func (c *Conn) ping() {
	ticker := time.NewTicker(protocol.PingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if c.stream.Write(protocol.Frame{Version: protocol.Version, Kind: protocol.Ping, Generation: c.generation}) != nil {
				return // the read loop reports the end of the connection
			}
		case <-c.done:
			return
		}
	}
}

func (c *Conn) handshake(asker *asker) (protocol.Hello, error) {
	payload, err := json.Marshal(protocol.Hello{Protocol: protocol.Version, MaxFrameSize: protocol.MaxFrameSize, Parts: true})
	if err != nil {
		return protocol.Hello{}, err
	}
	frame := protocol.Frame{Version: protocol.Version, Kind: protocol.Handshake, Generation: c.generation, Payload: payload}
	if err := c.stream.Write(frame); err != nil {
		return protocol.Hello{}, err
	}
	type result struct {
		frame protocol.Frame
		err   error
	}
	got := make(chan result, 1)
	go func() { f, err := c.stream.Read(); got <- result{f, err} }()
	var r result
	for waiting := true; waiting; {
		select {
		case r = <-got:
			waiting = false
		case <-time.After(handshakeTimeout):
			if !asker.asking() {
				return protocol.Hello{}, fmt.Errorf("no handshake within %s", handshakeTimeout)
			}
		}
	}
	if r.err != nil {
		return protocol.Hello{}, r.err
	}
	if r.frame.Kind != protocol.Handshake || r.frame.Generation != c.generation {
		return protocol.Hello{}, fmt.Errorf("unexpected first frame %q", r.frame.Kind)
	}
	var hello protocol.Hello
	if err := json.Unmarshal(r.frame.Payload, &hello); err != nil {
		return protocol.Hello{}, err
	}
	if hello.Protocol != protocol.Version {
		return protocol.Hello{}, &Error{Code: CodeHandshake, Message: fmt.Sprintf("Helper protocol %d does not match the desktop protocol %d.", hello.Protocol, protocol.Version)}
	}
	if hello.Parts {
		c.stream.EnableParts()
	}
	return hello, nil
}

func (c *Conn) readLoop() {
	defer c.shutdown()
	for {
		frame, err := c.stream.Read()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				c.logs.Add("protocol: " + err.Error())
			}
			return
		}
		if frame.Generation != c.generation {
			continue // stale frame from an older connection generation
		}
		switch frame.Kind {
		case protocol.Response, protocol.Error:
			c.mu.Lock()
			reply := c.pending[frame.ID]
			delete(c.pending, frame.ID)
			c.mu.Unlock()
			if reply != nil {
				reply <- frame
			}
		case protocol.Event:
			if c.onEvent != nil {
				c.onEvent(frame)
			}
		case protocol.Chunk:
			c.tunnels.Handle(frame)
		}
	}
}

// Call sends one request and waits for its response; ctx cancellation sends a cancel frame.
func (c *Conn) Call(ctx context.Context, method string, args []jsontext.Value) (jsontext.Value, error) {
	payload, err := json.Marshal(protocol.Call{Args: args})
	if err != nil {
		return nil, err
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-c.done:
		return nil, &Error{Code: CodeDisconnected, Message: "The remote connection is closed. Reconnect to continue."}
	case <-ctx.Done():
		return nil, &Error{Code: CodeCancelled, Message: "Cancelled."}
	}
	id := strconv.FormatUint(c.seq.Add(1), 10)
	reply := make(chan protocol.Frame, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, &Error{Code: CodeDisconnected, Message: "The remote connection is closed. Reconnect to continue."}
	}
	c.pending[id] = reply
	c.mu.Unlock()
	frame := protocol.Frame{Version: protocol.Version, Kind: protocol.Request, ID: id, Generation: c.generation, Method: method, Payload: payload}
	if err := c.stream.Write(frame); err != nil {
		c.forget(id)
		if errors.Is(err, protocol.ErrFrameTooLarge) {
			return nil, &Error{Code: "too_large", Message: "The request is too large to send over the remote connection."}
		}
		return nil, errLost
	}
	select {
	case got, ok := <-reply:
		if !ok {
			return nil, errLost
		}
		if got.Kind == protocol.Error {
			var failure protocol.Failure
			if err := json.Unmarshal(got.Payload, &failure); err != nil {
				return nil, err
			}
			return nil, remoteFailure(failure)
		}
		return got.Payload, nil
	case <-ctx.Done():
		c.forget(id)
		_ = c.stream.Write(protocol.Frame{Version: protocol.Version, Kind: protocol.Cancel, ID: id, Generation: c.generation})
		return nil, &Error{Code: CodeCancelled, Message: "Cancelled."}
	}
}

func (c *Conn) sendTunnel(frame protocol.Frame) error {
	frame.Version, frame.Generation = protocol.Version, c.generation
	return c.stream.Write(frame)
}

func (c *Conn) ended() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

func (c *Conn) forget(id string) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// Done is closed when the helper stream ends for any reason.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Close asks the helper to stop, then makes sure ssh is gone.
func (c *Conn) Close() {
	_ = c.stream.Write(protocol.Frame{Version: protocol.Version, Kind: protocol.Close, Generation: c.generation})
	_ = c.stdin.Close()
	select {
	case <-c.done:
	case <-time.After(3 * time.Second):
		c.kill()
		<-c.done
	}
}

func (c *Conn) kill() {
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
}

func (c *Conn) shutdown() {
	c.mu.Lock()
	c.closed = true
	for id, reply := range c.pending {
		close(reply)
		delete(c.pending, id)
	}
	c.mu.Unlock()
	c.stream.Abort()
	c.tunnels.Close()
	_ = c.stdin.Close()
	_ = c.cmd.Wait()
	close(c.done)
}

// LogRing keeps the last lines of ssh/helper diagnostics for "Show Remote Logs".
type LogRing struct {
	mu    sync.Mutex
	lines []string
}

const maxLogLines = 500

// Add appends a timestamped line, dropping the oldest beyond the limit.
func (l *LogRing) Add(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, time.Now().Format("15:04:05 ")+scrub(strings.TrimRight(line, "\r\n")))
	if len(l.lines) > maxLogLines {
		l.lines = l.lines[len(l.lines)-maxLogLines:]
	}
}

// Text returns the retained lines.
func (l *LogRing) Text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}
