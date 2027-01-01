package devsession

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
)

type covSessionReadWriter struct {
	reader io.Reader
	writer io.Writer
}

func (r *covSessionReadWriter) Read(p []byte) (int, error)  { return r.reader.Read(p) }
func (r *covSessionReadWriter) Write(p []byte) (int, error) { return r.writer.Write(p) }

type covSessionErrorWriter struct{ err error }

func (w *covSessionErrorWriter) Write([]byte) (int, error) { return 0, w.err }

type covSessionFailAfterWriter struct {
	writes int
	failAt int
	err    error
}

func (w *covSessionFailAfterWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes == w.failAt {
		return 0, w.err
	}
	return len(p), nil
}

func covSessionPGStartup(code uint32, rest []byte) []byte {
	header := make([]byte, 8)
	binary.BigEndian.PutUint32(header[:4], uint32(8+len(rest)))
	binary.BigEndian.PutUint32(header[4:], code)
	return append(header, rest...)
}

func covSessionPGMessage(kind byte, body []byte) []byte {
	header := []byte{kind, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(header[1:], uint32(len(body)+4))
	return append(header, body...)
}

func covSessionMySQLPacket(seq byte, payload []byte) []byte {
	n := len(payload)
	header := []byte{byte(n), byte(n >> 8), byte(n >> 16), seq}
	return append(header, payload...)
}

func covSessionMySQLGreeting(lower, upper uint16) []byte {
	payload := []byte{10}
	payload = append(payload, "8.0.36\x00"...)
	payload = append(payload, 1, 0, 0, 0)
	payload = append(payload, "abcdefgh"...)
	payload = append(payload, 0)
	var flags [2]byte
	binary.LittleEndian.PutUint16(flags[:], lower)
	payload = append(payload, flags[:]...)
	payload = append(payload, 0, 0, 0)
	binary.LittleEndian.PutUint16(flags[:], upper)
	payload = append(payload, flags[:]...)
	return payload
}

func TestCovSessionPostgresFakeTransportRefusesEncryptionAndForwards(t *testing.T) {
	tracker, _, recorded := newTestTracker()
	ssl := covSessionPGStartup(pgSSLRequest, nil)
	gss := covSessionPGStartup(pgGSSENCRequest, nil)
	startup := covSessionPGStartup(196608, []byte("user\x00app\x00\x00"))
	query := covSessionPGMessage('Q', []byte("SELECT 1\x00"))
	input := append([]byte{}, ssl...)
	input = append(input, gss...)
	input = append(input, startup...)
	input = append(input, query...)
	var clientOutput bytes.Buffer
	var serverOutput bytes.Buffer
	client := &covSessionReadWriter{reader: bytes.NewReader(input), writer: &clientOutput}
	if err := pgClientToServer(client, &serverOutput, tracker); !errors.Is(err, io.EOF) {
		t.Fatalf("pgClientToServer error = %v, want EOF", err)
	}
	if clientOutput.String() != "NN" {
		t.Fatalf("encryption responses = %q, want NN", clientOutput.String())
	}
	want := append([]byte{}, startup...)
	want = append(want, query...)
	if !bytes.Equal(serverOutput.Bytes(), want) {
		t.Fatalf("forwarded Postgres bytes differ: got %v want %v", serverOutput.Bytes(), want)
	}
	tracker.flush()
	if len(*recorded) != 1 || (*recorded)[0].SQL != "SELECT 1" || (*recorded)[0].Completed {
		t.Fatalf("tracked Postgres query = %+v", *recorded)
	}
}

func TestCovSessionPostgresFakeTransportRejectsInvalidLengths(t *testing.T) {
	validStartup := covSessionPGStartup(196608, []byte("user\x00app\x00\x00"))
	tooLargeStartup := make([]byte, 8)
	binary.BigEndian.PutUint32(tooLargeStartup[:4], maxSQLMessage+1)
	binary.BigEndian.PutUint32(tooLargeStartup[4:], 196608)
	tests := []struct {
		name  string
		input []byte
		want  string
	}{
		{name: "short startup", input: []byte{0, 0, 0, 7, 0, 0, 0, 0}, want: "invalid postgres startup packet"},
		{name: "large startup", input: tooLargeStartup, want: "invalid postgres startup packet"},
		{name: "short message", input: append(append([]byte{}, validStartup...), 'Q', 0, 0, 0, 3), want: "invalid postgres message"},
		{name: "truncated message", input: append(append([]byte{}, validStartup...), 'Q', 0, 0, 0, 6, 'x'), want: "unexpected EOF"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tracker, _, _ := newTestTracker()
			client := &covSessionReadWriter{reader: bytes.NewReader(test.input), writer: &bytes.Buffer{}}
			err := pgClientToServer(client, &bytes.Buffer{}, tracker)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want text %q", err, test.want)
			}
		})
	}
}

func TestCovSessionPostgresFakeTransportPropagatesWriterErrors(t *testing.T) {
	writeErr := errors.New("fake write failure")
	t.Run("encryption response", func(t *testing.T) {
		tracker, _, _ := newTestTracker()
		client := &covSessionReadWriter{reader: bytes.NewReader(covSessionPGStartup(pgSSLRequest, nil)), writer: &covSessionErrorWriter{err: writeErr}}
		if err := pgClientToServer(client, &bytes.Buffer{}, tracker); !errors.Is(err, writeErr) {
			t.Fatalf("encryption write error = %v", err)
		}
	})
	t.Run("startup forward", func(t *testing.T) {
		tracker, _, _ := newTestTracker()
		client := &covSessionReadWriter{reader: bytes.NewReader(covSessionPGStartup(196608, nil)), writer: &bytes.Buffer{}}
		if err := pgClientToServer(client, &covSessionErrorWriter{err: writeErr}, tracker); !errors.Is(err, writeErr) {
			t.Fatalf("startup write error = %v", err)
		}
	})
	t.Run("message forward", func(t *testing.T) {
		tracker, _, _ := newTestTracker()
		input := append(covSessionPGStartup(196608, nil), covSessionPGMessage('Q', []byte("SELECT 1\x00"))...)
		client := &covSessionReadWriter{reader: bytes.NewReader(input), writer: &bytes.Buffer{}}
		writer := &covSessionFailAfterWriter{failAt: 2, err: writeErr}
		if err := pgClientToServer(client, writer, tracker); !errors.Is(err, writeErr) {
			t.Fatalf("message write error = %v", err)
		}
	})
	t.Run("server response forward", func(t *testing.T) {
		tracker, _, _ := newTestTracker()
		input := covSessionPGMessage('C', []byte("SELECT 1\x00"))
		if err := pgServerToClient(bytes.NewReader(input), &covSessionErrorWriter{err: writeErr}, tracker); !errors.Is(err, writeErr) {
			t.Fatalf("response write error = %v", err)
		}
	})
}

func TestCovSessionMySQLPacketReaderValidation(t *testing.T) {
	packet := covSessionMySQLPacket(7, []byte{1, 2, 3})
	header, payload, err := readMySQLPacket(bytes.NewReader(packet))
	if err != nil || !bytes.Equal(header, packet[:4]) || !bytes.Equal(payload, []byte{1, 2, 3}) {
		t.Fatalf("readMySQLPacket = %v, %v, %v", header, payload, err)
	}
	for _, input := range [][]byte{{1, 2}, packet[:len(packet)-1]} {
		if _, _, err := readMySQLPacket(bytes.NewReader(input)); err == nil {
			t.Fatalf("truncated packet %v accepted", input)
		}
	}
}

func TestCovSessionMySQLFakeClientTransportTracksCommands(t *testing.T) {
	tracker, _, recorded := newTestTracker()
	handshake := covSessionMySQLPacket(1, []byte{0x00, 0x08, 0, 0})
	query := covSessionMySQLPacket(0, append([]byte{mysqlComQuery}, "SELECT 1"...))
	input := append(append([]byte{}, handshake...), query...)
	var server bytes.Buffer
	if err := mysqlClientToServer(bytes.NewReader(input), &server, tracker); !errors.Is(err, io.EOF) {
		t.Fatalf("mysqlClientToServer error = %v, want EOF", err)
	}
	if !bytes.Equal(server.Bytes(), input) || !tracker.commandsStarted() {
		t.Fatalf("forwarded bytes or command state changed: %v", server.Bytes())
	}
	tracker.mu.Lock()
	capabilities := tracker.clientCaps
	tracker.mu.Unlock()
	if capabilities&mysqlClientSSL == 0 {
		t.Fatalf("client capabilities = %x", capabilities)
	}
	tracker.flush()
	if len(*recorded) != 1 || (*recorded)[0].SQL != "SELECT 1" || (*recorded)[0].Completed {
		t.Fatalf("tracked MySQL command = %+v", *recorded)
	}
}

func TestCovSessionMySQLFakeServerTransportClearsSSLAndTracksResponses(t *testing.T) {
	tracker, _, recorded := newTestTracker()
	tracker.mysqlCommand(append([]byte{mysqlComQuery}, "SELECT 1"...))
	tracker.startCommands()
	greeting := covSessionMySQLGreeting(mysqlClientSSL|0x0001, 0x0002)
	ok := covSessionMySQLPacket(1, []byte{0x00, 1, 0})
	input := append(covSessionMySQLPacket(0, greeting), ok...)
	var client bytes.Buffer
	if err := mysqlServerToClient(bytes.NewReader(input), &client, tracker); !errors.Is(err, io.EOF) {
		t.Fatalf("mysqlServerToClient error = %v, want EOF", err)
	}
	_, forwardedGreeting, err := readMySQLPacket(bytes.NewReader(client.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if flags := binary.LittleEndian.Uint16(forwardedGreeting[21:23]); flags&mysqlClientSSL != 0 {
		t.Fatalf("forwarded greeting retained CLIENT_SSL: %x", flags)
	}
	tracker.mu.Lock()
	capabilities := tracker.serverCaps
	tracker.mu.Unlock()
	if capabilities&mysqlClientSSL != 0 || capabilities&(0x0002<<16) == 0 {
		t.Fatalf("server capabilities = %x", capabilities)
	}
	if len(*recorded) != 1 || (*recorded)[0].Rows != 1 || !(*recorded)[0].Completed {
		t.Fatalf("tracked MySQL response = %+v", *recorded)
	}
}

func TestCovSessionMySQLFakeTransportPropagatesWriterErrors(t *testing.T) {
	writeErr := errors.New("fake mysql write failure")
	tracker, _, _ := newTestTracker()
	query := covSessionMySQLPacket(0, append([]byte{mysqlComQuery}, "SELECT 1"...))
	if err := mysqlClientToServer(bytes.NewReader(query), &covSessionErrorWriter{err: writeErr}, tracker); !errors.Is(err, writeErr) {
		t.Fatalf("client forward error = %v", err)
	}
	serverTracker, _, _ := newTestTracker()
	greeting := covSessionMySQLPacket(0, covSessionMySQLGreeting(mysqlClientSSL, 0))
	if err := mysqlServerToClient(bytes.NewReader(greeting), &covSessionErrorWriter{err: writeErr}, serverTracker); !errors.Is(err, writeErr) {
		t.Fatalf("server forward error = %v", err)
	}
}

func TestCovSessionSQLProxyValidatesPortBeforeListening(t *testing.T) {
	for _, port := range []int{-1, 65536} {
		if _, err := StartSQLProxy("postgres", "127.0.0.1:5432", port, nil); err == nil {
			t.Fatalf("invalid port %d accepted", port)
		}
	}
}

func TestCovSessionCStringHandlesTerminatorAndEmptyInput(t *testing.T) {
	if got := cString([]byte("abc\x00def")); got != "abc" {
		t.Fatalf("cString with terminator = %q", got)
	}
	if got := cString(nil); got != "" {
		t.Fatalf("cString nil = %q", got)
	}
}

func TestCovSessionPostgresFakeTransportInitialReadError(t *testing.T) {
	tracker, _, _ := newTestTracker()
	client := &covSessionReadWriter{reader: bytes.NewReader(nil), writer: &bytes.Buffer{}}
	if err := pgClientToServer(client, &bytes.Buffer{}, tracker); !errors.Is(err, io.EOF) {
		t.Fatalf("initial read error = %v, want EOF", err)
	}
}
