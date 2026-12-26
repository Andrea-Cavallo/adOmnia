package tunnel

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDialReachesAHostAndCarriesHTTP(t *testing.T) {
	desktop, helper := pair(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "hello "+r.Host) }))
	defer server.Close()
	host, text, _ := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	port, _ := strconv.Atoi(text)
	for _, name := range []string{host, "localhost", "LOCALHOST."} {
		stream, err := desktop.Dial(t.Context(), name, port)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(stream, "GET / HTTP/1.0\r\nHost: x\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		if body, err := io.ReadAll(stream); err != nil || !strings.HasSuffix(string(body), "hello x") {
			t.Fatalf("%s: %q %v", name, body, err)
		}
		_ = stream.Close()
	}
	if _, err := desktop.Dial(t.Context(), "no-such-host.invalid", 80); err == nil || !strings.Contains(err.Error(), "from the SSH server") {
		t.Fatalf("err = %v", err)
	}
	refused, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := helper.Dial(refused, host, port); err == nil {
		t.Fatal("the server reached a port of the desktop")
	}
}

func TestDeadlines(t *testing.T) {
	desktop, _ := pair(t)
	held := make(chan net.Conn, 1) // never read nor written, and not collected
	stream := open(t, desktop, listen(t, func(conn net.Conn) { held <- conn }))
	defer func() { _ = (<-held).Close() }()
	defer stream.Close()
	buffer := make([]byte, 1)
	_ = stream.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
	_, err := stream.Read(buffer)
	var timeout net.Error
	if !errors.Is(err, os.ErrDeadlineExceeded) || !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatalf("read = %v", err)
	}
	_ = stream.SetReadDeadline(time.Time{}) // usable again, and an older timer must not fire
	_ = stream.SetReadDeadline(time.Now().Add(10 * time.Millisecond))
	_ = stream.SetReadDeadline(time.Now().Add(time.Hour))
	read := make(chan error, 1)
	go func() { _, err := stream.Read(buffer); read <- err }()
	select {
	case err := <-read:
		t.Fatalf("a replaced deadline fired: %v", err)
	case <-time.After(60 * time.Millisecond):
	}
	_ = stream.SetReadDeadline(time.Unix(1, 0)) // net/http interrupts a pending read this way
	if err := <-read; !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("pending read = %v", err)
	}
	_ = stream.SetWriteDeadline(time.Now().Add(50 * time.Millisecond))
	if _, err := stream.Write(make([]byte, 64<<20)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("write = %v", err)
	}
}
