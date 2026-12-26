package dap

import (
	"bufio"
	"strings"
	"testing"
)

// A debug peer must not exhaust IDE memory with unbounded header lines: the header
// itself is capped, not only the Content-Length body (security audit F-70d2ba659e).
func TestReadFrameRefusesOversizedHeader(t *testing.T) {
	header := "Content-Length: 5\r\nX-Pad: " + strings.Repeat("a", maxDAPHeaderBytes) + "\r\n\r\n"
	reader := bufio.NewReader(strings.NewReader(header + "hello"))
	if _, err := readFrame(reader); err == nil {
		t.Fatal("expected an error for an oversized DAP header")
	}
}

func TestReadFrameReadsAWellFormedFrame(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("Content-Length: 5\r\n\r\nhello"))
	frame, err := readFrame(reader)
	if err != nil {
		t.Fatal(err)
	}
	if string(frame) != "hello" {
		t.Fatalf("unexpected frame %q", frame)
	}
}
