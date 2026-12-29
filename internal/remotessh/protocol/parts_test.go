package protocol

import (
	"encoding/binary"
	"encoding/json/jsontext"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func partsPair(t *testing.T) (near, far *Stream) {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	deadline := time.Now().Add(20 * time.Second)
	_, _ = a.SetDeadline(deadline), b.SetDeadline(deadline)
	near, far = &Stream{Reader: a, Writer: a}, &Stream{Reader: b, Writer: b}
	near.EnableParts()
	far.EnableParts()
	return near, far
}

func bigFrame(id string, size int) Frame {
	return Frame{Version: Version, Kind: Request, ID: id, Generation: 1, Method: "SaveDocument", Payload: jsontext.Value(`"` + strings.Repeat("a", size) + `"`)}
}

// A small frame written while a large one is on its way arrives first, and the large one arrives whole.
func TestSmallFrameOvertakesLargeOne(t *testing.T) {
	near, far := partsPair(t)
	go func() { // near must read the credit it gets back
		for {
			if _, err := near.Read(); err != nil {
				return
			}
		}
	}()
	large := bigFrame("large", 4<<20)
	written := make(chan error, 2)
	go func() { written <- near.Write(large) }()
	time.Sleep(20 * time.Millisecond) // the first part is already waiting on the pipe
	go func() { written <- near.Write(Frame{Version: Version, Kind: Request, ID: "small", Generation: 1}) }()
	time.Sleep(20 * time.Millisecond)
	first, err := far.Read()
	if err != nil || first.ID != "small" {
		t.Fatalf("first frame = %q %v, want small", first.ID, err)
	}
	second, err := far.Read()
	if err != nil || second.ID != "large" || string(second.Payload) != string(large.Payload) {
		t.Fatalf("second frame = %q (%d bytes) %v", second.ID, len(second.Payload), err)
	}
	for range 2 {
		if err := <-written; err != nil {
			t.Fatal(err)
		}
	}
}

// A peer that does not take the data holds only the window, and the end of the connection frees the writer.
func TestWriterWaitsForCreditUntilAbort(t *testing.T) {
	sent := make(chan int, 1024)
	stream := &Stream{Writer: writerFunc(func(p []byte) (int, error) { sent <- len(p); return len(p), nil })}
	stream.EnableParts()
	done := make(chan error, 1)
	go func() { done <- stream.Write(bigFrame("1", 4*partWindow)) }()
	select {
	case err := <-done:
		t.Fatalf("written without credit: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	total := 0
	for len(sent) > 0 {
		total += <-sent
	}
	if total < partWindow || total > partWindow+partWindow/partSize*64 {
		t.Fatalf("%d bytes on the wire without credit, want one window (%d)", total, partWindow)
	}
	stream.Abort()
	if err := <-done; err == nil {
		t.Fatal("an aborted write succeeded")
	}
}

func TestTerminalInputIsNeverSplit(t *testing.T) {
	stream := &Stream{Writer: io.Discard}
	stream.EnableParts()
	paste := bigFrame("1", 4*partWindow)
	paste.Method = "WriteTerminal"
	if err := stream.Write(paste); err != nil { // nobody gives credit: split, it would wait for ever
		t.Fatal(err)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestPeerWithoutPartsGetsPlainFrames(t *testing.T) {
	reader, writer := io.Pipe()
	go func() { _ = (&Stream{Writer: writer}).Write(bigFrame("1", 1<<20)) }()
	got, err := (&Stream{Reader: reader}).Read()
	if err != nil || got.ID != "1" || len(got.Payload) != 1<<20+2 {
		t.Fatalf("got %q %d %v", got.ID, len(got.Payload), err)
	}
}

func rawBody(body []byte) string {
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(body)))
	return string(header[:]) + string(body)
}

func TestRejectMalformedParts(t *testing.T) {
	part := func(id byte, size int) string {
		body := make([]byte, partHeader+size)
		body[0], body[8] = bodyPart, id
		return rawBody(body)
	}
	many := strings.Builder{}
	for id := range MaxPending + 1 {
		many.WriteString(part(byte(id), 1))
	}
	endless := strings.Repeat(part(1, partSize), MaxFrameSize/partSize+1)
	for name, wire := range map[string]string{
		"truncated header": rawBody([]byte{bodyPart, 0, 0}), "oversized part": part(1, partSize+1),
		"short credit": rawBody([]byte{bodyCredit, 0}), "too many at once": many.String(), "endless frame": endless,
	} {
		if _, err := (&Stream{Reader: strings.NewReader(wire), Writer: io.Discard}).Read(); err == nil || errors.Is(err, io.EOF) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
