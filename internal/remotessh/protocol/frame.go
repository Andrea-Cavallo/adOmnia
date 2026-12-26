// Package protocol defines the versioned SSH stdio wire format.
package protocol

import (
	"encoding/binary"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"sync"
	"time"
)

// Version is the incompatible wire protocol version.
const Version = 1

// MaxFrameSize bounds allocation before decoding (48 MiB, excluding the prefix): room for the largest
// editor document (16 MiB) after JSON escaping, so remote sessions open what local ones open.
const MaxFrameSize = 48 << 20

// ErrFrameTooLarge is returned by Write before any byte is sent: the stream stays usable.
var ErrFrameTooLarge = fmt.Errorf("frame exceeds %d bytes", MaxFrameSize)

// MaxPending bounds the requests a helper runs at once; more are refused, never queued. The desktop
// stays below it (client.maxInFlight), so eight busy terminals cannot starve the editor.
const MaxPending = 64

// PingInterval is how often the desktop writes at least one frame. The helper ends after several missed ones
// (remotessh.silenceLimit).
const PingInterval = 15 * time.Second

// Kind identifies a frame's typed payload.
type Kind string

const (
	Handshake Kind = "handshake"
	Request   Kind = "request"
	Response  Kind = "response"
	Error     Kind = "error"
	Event     Kind = "event"
	Chunk     Kind = "chunk"
	Cancel    Kind = "cancel"
	Close     Kind = "close"
	// Ping only says that the desktop is still there; it has no answer.
	Ping Kind = "ping"
)

// Frame carries correlation and connection identity on every message.
type Frame struct {
	Version    int            `json:"version"`
	Kind       Kind           `json:"kind"`
	ID         string         `json:"id"`
	SessionID  string         `json:"sessionId"`
	Generation uint64         `json:"generation"`
	Method     string         `json:"method"`
	Payload    jsontext.Value `json:"payload"`
}

// Hello negotiates the helper build and wire limits.
type Hello struct {
	Version      string `json:"version"`
	Protocol     int    `json:"protocol"`
	MaxFrameSize int    `json:"maxFrameSize"`
	MaxPending   int    `json:"maxPending"`
}

// Call contains positional arguments decoded against the allowlisted signature.
type Call struct {
	Args []jsontext.Value `json:"args"`
}

// Failure codes the desktop explains with a recovery action.
const (
	CodeMissingTool = "missing_tool"
	CodePermission  = "permission_denied"
	CodeConflict    = "conflict"
)

// Failure is a machine-readable RPC error.
type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Failure) Error() string { return e.Code + ": " + e.Message }

// Stream serializes writes; callers own and close the underlying transport.
type Stream struct {
	Reader io.Reader
	Writer io.Writer
	mu     sync.Mutex
}

// Read rejects oversized frames before allocating their bodies.
func (s *Stream) Read() (Frame, error) {
	var f Frame
	var header [4]byte
	if _, err := io.ReadFull(s.Reader, header[:]); err != nil {
		return f, err
	}
	n := binary.BigEndian.Uint32(header[:])
	if n == 0 || n > MaxFrameSize {
		return f, fmt.Errorf("invalid frame size %d", n)
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(s.Reader, data); err != nil {
		return f, err
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return f, err
	}
	if err := f.validate(); err != nil {
		return f, err
	}
	return f, nil
}
func (f Frame) validate() error {
	if f.Version != Version {
		return &Failure{Code: "unsupported_version", Message: "incompatible protocol version"}
	}
	switch f.Kind {
	case Handshake, Request, Response, Error, Event, Chunk, Cancel, Close, Ping:
	default:
		return &Failure{Code: "invalid_frame", Message: "unknown frame kind"}
	}
	return nil
}

// Write emits one complete length-prefixed JSON frame without interleaving.
func (s *Stream) Write(f Frame) error {
	if err := f.validate(); err != nil {
		return err
	}
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if len(data) > MaxFrameSize {
		return ErrFrameTooLarge
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(data)))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, part := range [][]byte{header[:], data} {
		for len(part) > 0 {
			n, err := s.Writer.Write(part)
			if err != nil {
				return err
			}
			if n == 0 {
				return io.ErrShortWrite
			}
			part = part[n:]
		}
	}
	return nil
}
