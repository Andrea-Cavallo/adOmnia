package sshcore

import (
	"bytes"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/sshcore/sshtest"
)

// TestMain doubles as a ProxyCommand: it joins its input and output to the address in its arguments.
func TestMain(m *testing.M) {
	if os.Getenv("SSHCORE_PROXY") != "1" {
		os.Exit(m.Run())
	}
	conn, err := net.Dial("tcp", net.JoinHostPort(os.Args[1], os.Args[2]))
	if err != nil {
		_, _ = os.Stderr.WriteString("proxy cannot reach it")
		os.Exit(1)
	}
	go func() { _, _ = io.Copy(conn, os.Stdin) }()
	_, _ = io.Copy(os.Stdout, conn)
	os.Exit(0)
}

func TestProxyCommand(t *testing.T) {
	s := sshtest.Start(t, nil)
	t.Setenv("SSHCORE_PROXY", "1")
	proxy := `"` + filepath.ToSlash(os.Args[0]) + `"`
	useConfig(t, "Host good\n  HostName 127.0.0.1\n  ProxyCommand "+proxy+" %h %p\nHost bad\n  HostName 127.0.0.1\n  ProxyCommand "+proxy+" %h 1\n", line(s, s.Ed25519))
	to := target(s)
	to.Host = "good"
	client, err := Dial(t.Context(), to, 10*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	select {
	case <-client.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the connection did not end")
	}
	to.Host = "bad"
	if _, err := Dial(t.Context(), to, 10*time.Second, nil); err == nil || !strings.Contains(err.Error(), "proxy cannot reach it") {
		t.Fatalf("failing command: %v", err)
	}
}

func TestExpandCommand(t *testing.T) {
	values := map[byte]string{'h': "srv", 'n': "alias", 'p': "22", 'r': "dev"}
	if got, err := expandCommand("nc %h %p %n %r 100%%", values); err != nil || got != "nc srv 22 alias dev 100%" {
		t.Fatalf("%q %v", got, err)
	}
	for _, host := range []string{"a;reboot", "$(id)", "a b", "-oProxyCommand=x", "a&b", "%PATH%", "a\nb", "a|b", "`id`", `a"b`} {
		if got, err := expandCommand("nc %h", map[byte]string{'h': host}); err == nil {
			t.Errorf("%q accepted: %q", host, got)
		}
	}
	if _, err := expandCommand("nc %C", values); err == nil {
		t.Error("unknown token accepted")
	}
}

// Brokers and WebSockets set deadlines, which the connections of the ssh package refuse.
func TestDialFromSupportsDeadlines(t *testing.T) {
	s := sshtest.Start(t, nil)
	useConfig(t, "", line(s, s.Ed25519))
	client, err := Dial(t.Context(), target(s), 5*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	received := make(chan []byte, 1)
	go func() {
		in, err := listener.Accept()
		if err != nil {
			return
		}
		data, _ := io.ReadAll(in)
		received <- data
	}()
	conn, err := client.DialFrom(t.Context(), listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Read(make([]byte, 1)); err == nil || !os.IsTimeout(err) {
		t.Fatalf("read = %v", err)
	}
	sent := bytes.Repeat([]byte("x"), 300_000)
	if _, err := conn.Write(sent); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	select {
	case got := <-received:
		if !bytes.Equal(got, sent) {
			t.Fatalf("%d bytes arrived", len(got))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("closing did not reach the server")
	}
}
