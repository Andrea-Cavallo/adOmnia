package protocol

import (
	"bytes"
	"encoding/binary"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"
)

func TestFrameRoundTrip(t *testing.T) {
	for _, kind := range []Kind{Handshake, Request, Response, Error, Event, Chunk, Cancel, Close} {
		t.Run(string(kind), func(t *testing.T) {
			var buffer bytes.Buffer
			stream := Stream{Reader: &buffer, Writer: &buffer}
			want := Frame{Version: Version, Kind: kind, ID: "request", SessionID: "session", Generation: 42, Method: "ListSessions", Payload: jsontext.Value(`{"args":[]}`)}
			if err := stream.Write(want); err != nil {
				t.Fatal(err)
			}
			got, err := stream.Read()
			if err != nil {
				t.Fatal(err)
			}
			a, _ := json.Marshal(want)
			b, _ := json.Marshal(got)
			if !bytes.Equal(a, b) {
				t.Fatalf("got %s want %s", b, a)
			}
		})
	}
}
func TestRejectOversizeBeforeReadingBody(t *testing.T) {
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], MaxFrameSize+1)
	stream := Stream{Reader: bytes.NewReader(header[:])}
	if _, err := stream.Read(); err == nil {
		t.Fatal("accepted oversized frame")
	}
	var out bytes.Buffer
	stream.Writer = &out
	if err := stream.Write(Frame{Version: Version, Kind: Chunk, Payload: jsontext.Value(`"` + string(bytes.Repeat([]byte("a"), MaxFrameSize)) + `"`)}); err == nil || out.Len() != 0 {
		t.Fatal("oversized write accepted")
	}
}
func TestRejectUnknownVersion(t *testing.T) {
	body := []byte(`{"version":999,"kind":"handshake"}`)
	var buffer bytes.Buffer
	if err := binary.Write(&buffer, binary.BigEndian, uint32(len(body))); err != nil {
		t.Fatal(err)
	}
	buffer.Write(body)
	if _, err := (&Stream{Reader: &buffer}).Read(); err == nil {
		t.Fatal("accepted incompatible version")
	}
}
func TestRejectTruncatedFrame(t *testing.T) {
	for _, data := range [][]byte{{0, 0}, {0, 0, 0, 8, '{'}} {
		if _, err := (&Stream{Reader: bytes.NewReader(data)}).Read(); err == nil {
			t.Fatal("accepted truncated frame")
		}
	}
}
