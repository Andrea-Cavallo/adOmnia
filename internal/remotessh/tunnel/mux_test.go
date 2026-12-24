package tunnel

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"io"
	"math"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

// pair connects a desktop and a helper mux with one ordered queue per direction, like the ssh pipes.
func pair(t *testing.T) (desktop, helper *Mux) {
	t.Helper()
	toHelper, toDesktop := make(chan protocol.Frame), make(chan protocol.Frame)
	done := make(chan struct{})
	sendTo := func(queue chan protocol.Frame) func(protocol.Frame) error {
		return func(frame protocol.Frame) error {
			select {
			case queue <- frame:
				return nil
			case <-done:
				return io.ErrClosedPipe
			}
		}
	}
	desktop, helper = New(sendTo(toHelper), false), New(sendTo(toDesktop), true)
	pump := func(queue chan protocol.Frame, mux *Mux) {
		for {
			select {
			case frame := <-queue:
				mux.Handle(frame)
			case <-done:
				return
			}
		}
	}
	go pump(toHelper, helper)
	go pump(toDesktop, desktop)
	t.Cleanup(func() { close(done); desktop.Close(); helper.Close() })
	return desktop, helper
}

func listen(t *testing.T, serve func(net.Conn)) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serve(conn)
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port
}

func open(t *testing.T, mux *Mux, port int) *Stream {
	t.Helper()
	stream, err := mux.Open(t.Context(), port)
	if err != nil {
		t.Fatal(err)
	}
	return stream
}

func (m *Mux) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.streams)
}

func waitEmpty(t *testing.T, muxes ...*Mux) {
	t.Helper()
	for _, mux := range muxes {
		for deadline := time.Now().Add(5 * time.Second); mux.count() != 0; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%d streams left", mux.count())
			}
		}
	}
}

// The reply comes only after the end of the request: half-close must cross the tunnel, and no byte
// may be lost when the server closes right after a reply larger than the window.
func TestStreamCarriesMoreThanTheWindowAndHalfClose(t *testing.T) {
	desktop, helper := pair(t)
	port := listen(t, func(conn net.Conn) {
		defer conn.Close()
		all, _ := io.ReadAll(conn)
		_, _ = conn.Write(all)
	})
	want := make([]byte, 3*window+17)
	_, _ = rand.Read(want)
	stream := open(t, desktop, port)
	go func() {
		_, _ = stream.Write(want)
		_ = stream.CloseWrite()
	}()
	got, err := io.ReadAll(stream)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("got %d bytes of %d, %v", len(got), len(want), err)
	}
	_ = stream.Close()
	waitEmpty(t, desktop, helper)
}

// A browser that stops reading must not stall the channel the editor uses, nor grow memory.
func TestStalledReaderBlocksOnlyItsStream(t *testing.T) {
	desktop, _ := pair(t)
	flood := listen(t, func(conn net.Conn) {
		defer conn.Close()
		_, _ = io.Copy(conn, rand.Reader)
	})
	echo := listen(t, func(conn net.Conn) { defer conn.Close(); _, _ = io.Copy(conn, conn) })
	stalled := open(t, desktop, flood)
	buffered := func() int { stalled.mu.Lock(); defer stalled.mu.Unlock(); return len(stalled.in) }
	for deadline := time.Now().Add(5 * time.Second); buffered() < window; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("buffered %d", buffered())
		}
	}
	other := open(t, desktop, echo)
	if _, err := other.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 4)
	if _, err := io.ReadFull(other, reply); err != nil || string(reply) != "ping" {
		t.Fatalf("reply %q %v", reply, err)
	}
	if buffered() > window {
		t.Fatalf("buffered %d > window", buffered())
	}
}

func TestOpenReportsAClosedPort(t *testing.T) {
	desktop, helper := pair(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	if _, err := desktop.Open(t.Context(), port); err == nil || !strings.Contains(err.Error(), "listening") {
		t.Fatalf("err = %v", err)
	}
	waitEmpty(t, desktop, helper)
}

// The server must never make the desktop connect to its own ports.
func TestDesktopRefusesToDial(t *testing.T) {
	_, helper := pair(t)
	dialled := make(chan struct{}, 1)
	port := listen(t, func(conn net.Conn) { dialled <- struct{}{}; _ = conn.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := helper.Open(ctx, port); err == nil {
		t.Fatal("the desktop accepted a stream opened by the server")
	}
	if len(dialled) != 0 {
		t.Fatal("the desktop connected to a local port")
	}
}

func TestCloseEndsBlockedStreams(t *testing.T) {
	desktop, _ := pair(t)
	port := listen(t, func(conn net.Conn) { defer conn.Close(); _, _ = io.Copy(io.Discard, conn) })
	stream := open(t, desktop, port)
	ended := make(chan error, 1)
	go func() { _, err := stream.Read(make([]byte, 1)); ended <- err }()
	desktop.Close()
	select {
	case err := <-ended:
		if err == nil {
			t.Fatal("read succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("read still blocked")
	}
	if _, err := desktop.Open(context.Background(), port); err == nil {
		t.Fatal("opened on a closed mux")
	}
}

// Closing a tunnel must release the server connection even when neither side reads.
func TestCloseReleasesAStuckServerConnection(t *testing.T) {
	desktop, helper := pair(t)
	accepted, released := make(chan net.Conn, 1), make(chan struct{})
	port := listen(t, func(conn net.Conn) { accepted <- conn })
	stream := open(t, desktop, port)
	conn := <-accepted
	defer conn.Close()
	go func() { _, _ = io.Copy(stream, rand.Reader) }()
	time.Sleep(100 * time.Millisecond) // the socket buffers fill up
	_ = stream.Close()
	waitEmpty(t, desktop, helper)
	go func() { _, _ = io.Copy(io.Discard, conn); close(released) }()
	select {
	case <-released:
	case <-time.After(5 * time.Second):
		t.Fatal("the helper kept the server connection open")
	}
}

func frame(t *testing.T, id, operation string, body message) protocol.Frame {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return protocol.Frame{ID: id, Method: operation, Payload: payload}
}

// A hostile server must not crash the desktop with an overflowing credit, nor make it queue answers.
func TestHostileServerFrames(t *testing.T) {
	var sent atomic.Int64
	mux := New(func(protocol.Frame) error { sent.Add(1); return nil }, false)
	t.Cleanup(mux.Close)
	for range 1000 {
		mux.Handle(frame(t, "x", opOpen, message{Port: 22}))
	}
	time.Sleep(50 * time.Millisecond)
	if sent.Load() != 0 {
		t.Fatalf("%d answers to refused opens", sent.Load())
	}
	stream, err := mux.add("")
	if err != nil {
		t.Fatal(err)
	}
	mux.Handle(frame(t, stream.id, opCredit, message{Credit: math.MaxInt}))
	if stream.credit < 0 || stream.credit > window {
		t.Fatalf("credit = %d", stream.credit)
	}
	if _, err := stream.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
}

// A server that greets and closes at once: the greeting must arrive.
func TestOpenKeepsAStreamThatAlreadyEnded(t *testing.T) {
	for range 50 { // select picks at random when both are ready
		var mux *Mux
		mux = New(func(sent protocol.Frame) error {
			if sent.Method == opOpen {
				mux.Handle(frame(t, sent.ID, opOpened, message{}))
				mux.Handle(frame(t, sent.ID, opData, message{Data: []byte("hi")}))
				mux.Handle(frame(t, sent.ID, opEOF, message{}))
				mux.Handle(frame(t, sent.ID, opClose, message{}))
			}
			return nil
		}, false)
		stream, err := mux.Open(t.Context(), 1)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := io.ReadAll(stream); err != nil || string(got) != "hi" {
			t.Fatalf("got %q %v", got, err)
		}
	}
}

// An early answer (413) to an upload still waiting for the window must reach the browser whole.
func TestEarlyAnswerSurvivesABlockedUpload(t *testing.T) {
	mux := New(func(protocol.Frame) error { return nil }, false)
	t.Cleanup(mux.Close)
	stream, err := mux.add("")
	if err != nil {
		t.Fatal(err)
	}
	relayed := make(chan struct{})
	port := listen(t, func(conn net.Conn) { Relay(conn, stream); close(relayed) })
	browser, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Close()
	if _, err := browser.Write(make([]byte, 2*window)); err != nil {
		t.Fatal(err)
	}
	blocked := func() bool { stream.mu.Lock(); defer stream.mu.Unlock(); return stream.credit == 0 }
	for deadline := time.Now().Add(5 * time.Second); !blocked(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the upload never filled the window")
		}
	}
	answer := bytes.Repeat([]byte("a"), window)
	for part := range slices.Chunk(answer, chunkSize) {
		mux.Handle(frame(t, stream.id, opData, message{Data: part}))
	}
	mux.Handle(frame(t, stream.id, opEOF, message{}))
	mux.Handle(frame(t, stream.id, opClose, message{}))
	got := make([]byte, len(answer))
	_ = browser.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, err := io.ReadFull(browser, got); err != nil {
		t.Fatalf("answer cut at %d of %d: %v", n, len(answer), err)
	}
	_ = browser.Close()
	select {
	case <-relayed:
	case <-time.After(5 * time.Second):
		t.Fatal("relay still running")
	}
}
