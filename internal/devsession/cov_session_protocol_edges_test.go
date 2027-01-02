package devsession

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestCovSessionPostgresEmptyQueryResponseCompletesStatement(t *testing.T) {
	tracker, _, recorded := newTestTracker()
	tracker.pgClientMessage('Q', []byte("SELECT 1\x00"))
	tracker.pgServerMessage('I', nil)
	if len(*recorded) != 1 || (*recorded)[0].Rows != -1 || !(*recorded)[0].Completed {
		t.Fatalf("empty query response = %+v", *recorded)
	}
}

func TestCovSessionMySQLEmptyCommandIsIgnored(t *testing.T) {
	tracker, _, recorded := newTestTracker()
	tracker.mysqlCommand(nil)
	if _, ok := tracker.front(); ok || len(*recorded) != 0 {
		t.Fatalf("empty command left state: pending=%v recorded=%+v", tracker.pending, *recorded)
	}
}

func TestCovSessionPostgresFakeTransportReadTruncation(t *testing.T) {
	startup := covSessionPGStartup(196608, []byte("abc"))
	tests := []struct {
		name  string
		input []byte
	}{
		{name: "startup body", input: startup[:len(startup)-1]},
		{name: "message header", input: append(append([]byte{}, covSessionPGStartup(196608, nil)...), 'Q', 0, 0)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tracker, _, _ := newTestTracker()
			client := &covSessionReadWriter{reader: bytes.NewReader(test.input), writer: &bytes.Buffer{}}
			if err := pgClientToServer(client, &bytes.Buffer{}, tracker); !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("truncation error = %v, want unexpected EOF", err)
			}
		})
	}
}

func TestCovSessionPostgresServerTransportRejectsTruncatedBody(t *testing.T) {
	tracker, _, _ := newTestTracker()
	input := []byte{'C', 0, 0, 0, 6, 'x'}
	if err := pgServerToClient(bytes.NewReader(input), &bytes.Buffer{}, tracker); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("server truncation error = %v, want unexpected EOF", err)
	}
}

func TestCovSessionPostgresServerTransportRejectsOversizeMessage(t *testing.T) {
	tracker, _, _ := newTestTracker()
	header := []byte{'C', 0, 0, 0, 0}
	binary.BigEndian.PutUint32(header[1:], maxSQLMessage+1)
	if err := pgServerToClient(bytes.NewReader(header), &bytes.Buffer{}, tracker); err == nil || !strings.Contains(err.Error(), "invalid postgres message") {
		t.Fatalf("oversize message error = %v", err)
	}
}

func TestCovSessionMySQLServerTransportReadAndWriteErrors(t *testing.T) {
	t.Run("initial read", func(t *testing.T) {
		tracker, _, _ := newTestTracker()
		if err := mysqlServerToClient(bytes.NewReader(nil), &bytes.Buffer{}, tracker); !errors.Is(err, io.EOF) {
			t.Fatalf("initial read error = %v, want EOF", err)
		}
	})
	t.Run("response write", func(t *testing.T) {
		writeErr := errors.New("fake response write failure")
		tracker, _, _ := newTestTracker()
		tracker.startCommands()
		greeting := covSessionMySQLPacket(0, covSessionMySQLGreeting(0, 0))
		ok := covSessionMySQLPacket(1, []byte{0x00, 0})
		input := append(greeting, ok...)
		writer := &covSessionFailAfterWriter{failAt: 2, err: writeErr}
		if err := mysqlServerToClient(bytes.NewReader(input), writer, tracker); !errors.Is(err, writeErr) {
			t.Fatalf("response write error = %v", err)
		}
	})
}

func TestCovSessionMySQLServerTransportAcceptsMalformedGreetingWithoutPanic(t *testing.T) {
	tests := []struct {
		name    string
		payload []byte
	}{
		{name: "empty", payload: nil},
		{name: "missing version terminator", payload: []byte{10, '8', '0'}},
		{name: "short capabilities", payload: []byte{10, '8', 0}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tracker, _, _ := newTestTracker()
			input := covSessionMySQLPacket(0, test.payload)
			var client bytes.Buffer
			if err := mysqlServerToClient(bytes.NewReader(input), &client, tracker); !errors.Is(err, io.EOF) {
				t.Fatalf("malformed greeting error = %v, want EOF", err)
			}
			if !bytes.Equal(client.Bytes(), input) {
				t.Fatalf("malformed greeting was not forwarded unchanged: %v", client.Bytes())
			}
		})
	}
}
