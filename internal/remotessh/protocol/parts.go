package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
)

// A file travels in binary parts, so that a keystroke does not wait for it: between two parts the channel takes the
// frames of everybody else. Every other frame stays whole, because what follows must not overtake it.
const (
	partSize = 64 << 10
	// partWindow is how much may be on its way before the peer has taken it. Without it the buffers of ssh
	// would fill with megabytes and every small frame would queue behind them.
	partWindow = 512 << 10

	// First byte of a body that is not a JSON frame, which always starts with '{'.
	bodyPart   = 1 // then 8 bytes of frame number, 1 for the last part or 0, and data
	bodyCredit = 2 // then 4 bytes: how much was taken
	partHeader = 1 + 8 + 1
)

var errAborted = errors.New("the connection is closed")

// parts is the state of both directions of a Stream.
type parts struct {
	enabled bool // the peer reads parts

	mu      sync.Mutex
	cond    *sync.Cond
	seq     uint64
	flight  int // bytes sent and not taken yet
	aborted bool
	owed    int // bytes taken whose credit is still to be written
	paying  bool

	incoming map[uint64][]byte // used by Read alone
}

// EnableParts allows Write to split large frames. Call it once the peer has said that it reads them (Hello.Parts)
// and before the stream is shared.
func (s *Stream) EnableParts() {
	s.parts.enabled = true
	s.parts.cond = sync.NewCond(&s.parts.mu)
}

// Abort releases the writes that wait for credit: the connection is over.
func (s *Stream) Abort() {
	p := &s.parts
	p.mu.Lock()
	defer p.mu.Unlock()
	p.aborted = true
	if p.cond != nil {
		p.cond.Broadcast()
	}
}

// splitMethods only move the text of a file: terminal input, events and the snapshots they update need their order.
var splitMethods = map[string]bool{
	"SaveDocument": true, "OpenDocument": true, "OpenExternalDocument": true, "ReadFileDataURL": true, "ReadLargeFile": true, "VCSFileAtRevision": true,
}

func (s *Stream) splits(f Frame, size int) bool {
	return s.parts.enabled && size > partSize && (f.Kind == Request || f.Kind == Response) && splitMethods[f.Method]
}

func (s *Stream) writeParts(data []byte) error {
	p := &s.parts
	p.mu.Lock()
	p.seq++
	id := p.seq
	p.mu.Unlock()
	for len(data) > 0 {
		n := min(len(data), partSize)
		if err := p.reserve(n); err != nil {
			return err
		}
		var header [partHeader]byte
		header[0] = bodyPart
		binary.BigEndian.PutUint64(header[1:], id)
		if n == len(data) {
			header[partHeader-1] = 1
		}
		if err := s.writeBody(header[:], data[:n]); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

func (p *parts) reserve(n int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for p.flight+n > partWindow && !p.aborted {
		p.cond.Wait()
	}
	if p.aborted {
		return errAborted
	}
	p.flight += n
	return nil
}

// readPart takes a body that is not JSON. It returns the whole frame with its last part, nil before.
func (s *Stream) readPart(body []byte) ([]byte, error) {
	p := &s.parts
	switch {
	case body[0] == bodyCredit && len(body) == 5:
		p.mu.Lock()
		p.flight = max(0, p.flight-int(binary.BigEndian.Uint32(body[1:])))
		if p.cond != nil {
			p.cond.Broadcast()
		}
		p.mu.Unlock()
		return nil, nil
	case body[0] != bodyPart || len(body) <= partHeader || len(body) > partHeader+partSize:
		return nil, fmt.Errorf("invalid part of %d bytes", len(body))
	}
	id, last, data := binary.BigEndian.Uint64(body[1:]), body[partHeader-1] == 1, body[partHeader:]
	if p.incoming == nil {
		p.incoming = map[uint64][]byte{}
	}
	whole, known := p.incoming[id]
	if !known && len(p.incoming) >= MaxPending {
		return nil, errors.New("too many split frames at once")
	}
	if len(whole)+len(data) > MaxFrameSize {
		return nil, ErrFrameTooLarge
	}
	whole = append(whole, data...)
	s.credit(len(data))
	if last {
		delete(p.incoming, id)
		return whole, nil
	}
	p.incoming[id] = whole
	return nil, nil
}

// credit never blocks the read loop: if both ends waited to write a credit, nobody would read. One goroutine at
// a time writes what is owed, and ends with it.
func (s *Stream) credit(n int) {
	p := &s.parts
	p.mu.Lock()
	defer p.mu.Unlock()
	p.owed += n
	if p.paying {
		return
	}
	p.paying = true
	go func() {
		for {
			p.mu.Lock()
			owed := p.owed
			p.owed = 0
			p.paying = owed > 0
			p.mu.Unlock()
			if owed == 0 {
				return
			}
			var body [5]byte
			body[0] = bodyCredit
			binary.BigEndian.PutUint32(body[1:], uint32(owed)) // #nosec G115 -- bounded by the window of the peer
			if s.writeBody(body[:]) != nil {
				return // the read loop reports the end of the connection
			}
		}
	}()
}
