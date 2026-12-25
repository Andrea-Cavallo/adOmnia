package protocol

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

type sshLanguagesWriterFunc func([]byte) (int, error)

func (f sshLanguagesWriterFunc) Write(p []byte) (int, error) { return f(p) }

func TestSSHLanguagesFrameRejectsUnknownKindAndZeroLength(t *testing.T) {
	var output bytes.Buffer
	stream := Stream{Writer: &output}
	var failure *Failure
	if err := stream.Write(Frame{Version: Version, Kind: Kind("unknown")}); !errors.As(err, &failure) || failure.Code != "invalid_frame" {
		t.Fatalf("unknown kind write = %v", err)
	}
	if output.Len() != 0 {
		t.Fatal("unknown kind wrote bytes")
	}

	body := []byte(`{"version":1,"kind":"unknown"}`)
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(body)))
	input := bytes.NewBuffer(append(header[:], body...))
	if _, err := (&Stream{Reader: input}).Read(); !errors.As(err, &failure) || failure.Code != "invalid_frame" {
		t.Fatalf("unknown kind read = %v", err)
	}

	binary.BigEndian.PutUint32(header[:], 0)
	if _, err := (&Stream{Reader: bytes.NewReader(header[:])}).Read(); err == nil {
		t.Fatal("zero-length frame accepted")
	}
}

func TestSSHLanguagesFrameWritesPartialBuffers(t *testing.T) {
	var encoded bytes.Buffer
	stream := Stream{Writer: sshLanguagesWriterFunc(func(p []byte) (int, error) {
		if len(p) > 1 {
			p = p[:1]
		}
		return encoded.Write(p)
	})}
	want := Frame{Version: Version, Kind: Ping, ID: "ping", Generation: 9}
	if err := stream.Write(want); err != nil {
		t.Fatal(err)
	}
	got, err := (&Stream{Reader: bytes.NewReader(encoded.Bytes())}).Read()
	if err != nil || got.Kind != Ping || got.ID != "ping" || got.Generation != 9 {
		t.Fatalf("partial-write round trip = %+v, %v", got, err)
	}
}

func TestSSHLanguagesFrameReportsWriterFailures(t *testing.T) {
	frame := Frame{Version: Version, Kind: Ping}
	zero := Stream{Writer: sshLanguagesWriterFunc(func([]byte) (int, error) { return 0, nil })}
	if err := zero.Write(frame); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("zero write = %v", err)
	}

	sentinel := errors.New("connection closed")
	broken := Stream{Writer: sshLanguagesWriterFunc(func([]byte) (int, error) { return 0, sentinel })}
	if err := broken.Write(frame); !errors.Is(err, sentinel) {
		t.Fatalf("writer error = %v", err)
	}
}

func TestSSHLanguagesFailureErrorText(t *testing.T) {
	failure := &Failure{Code: "invalid_arguments", Message: "bad payload"}
	if got := failure.Error(); got != "invalid_arguments: bad payload" {
		t.Fatalf("Error() = %q", got)
	}
}
