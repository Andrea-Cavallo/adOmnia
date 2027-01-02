// Package sshtest is an in-memory SSH server for tests: several host keys, password or one-time code,
// forwarding in both directions, SFTP on a folder and a shell that repeats its input.
package sshtest

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Server accepts the user "dev".
type Server struct {
	Addr     string
	Ed25519  ssh.Signer
	ECDSA    ssh.Signer
	Password string
	Code     string // one-time code asked after the password
	Key      ssh.PublicKey
	Exec     func(command string) string // output of a command; nil refuses them

	mu      sync.Mutex
	conns   []net.Conn
	Logins  int
	Resized [2]uint32
}

// Port is the TCP port of the server.
func (s *Server) Port() int {
	_, port, _ := net.SplitHostPort(s.Addr)
	n, _ := strconv.Atoi(port)
	return n
}

// DropAll cuts every connection, as a lost network does.
func (s *Server) DropAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, conn := range s.conns {
		_ = conn.Close()
	}
	s.conns = nil
}

// Count is the number of completed sign-ins.
func (s *Server) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Logins
}

// Start runs a server with an ed25519 and an ECDSA key until the test ends.
func Start(t testing.TB, configure func(*Server)) *Server {
	t.Helper()
	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	check(t, err)
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	check(t, err)
	s := &Server{Password: "secret"}
	s.Ed25519, err = ssh.NewSignerFromKey(edKey)
	check(t, err)
	s.ECDSA, err = ssh.NewSignerFromKey(ecKey)
	check(t, err)
	if configure != nil {
		configure(s)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	check(t, err)
	s.Addr = listener.Addr().String()
	t.Cleanup(func() { _ = listener.Close(); s.DropAll() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns = append(s.conns, conn)
			s.mu.Unlock()
			go s.serve(conn)
		}
	}()
	return s
}

func check(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (s *Server) config() *ssh.ServerConfig {
	wrong := errors.New("wrong")
	c := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if s.Key != nil && string(key.Marshal()) == string(s.Key.Marshal()) {
			return nil, nil
		}
		return nil, wrong
	}}
	if s.Code == "" {
		c.PasswordCallback = func(_ ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if string(password) == s.Password {
				return nil, nil
			}
			return nil, wrong
		}
	} else {
		c.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			answers, err := ask("", "", []string{"Password: ", "Verification code: "}, []bool{false, false})
			if err != nil || len(answers) != 2 || answers[0] != s.Password || answers[1] != s.Code {
				return nil, wrong
			}
			return nil, nil
		}
	}
	for _, key := range []ssh.Signer{s.ECDSA, s.Ed25519} {
		if key != nil {
			c.AddHostKey(key)
		}
	}
	return c
}

func (s *Server) serve(raw net.Conn) {
	conn, channels, requests, err := ssh.NewServerConn(raw, s.config())
	if err != nil {
		_ = raw.Close()
		return
	}
	s.mu.Lock()
	s.Logins++
	s.mu.Unlock()
	go s.forwards(conn, requests)
	for channel := range channels {
		switch channel.ChannelType() {
		case "session":
			go s.session(channel)
		case "direct-tcpip":
			go direct(channel)
		default:
			_ = channel.Reject(ssh.UnknownChannelType, "")
		}
	}
}

func direct(channel ssh.NewChannel) {
	var to struct {
		Host     string
		Port     uint32
		FromHost string
		FromPort uint32
	}
	_ = ssh.Unmarshal(channel.ExtraData(), &to)
	target, err := net.Dial("tcp", net.JoinHostPort(to.Host, strconv.Itoa(int(to.Port))))
	if err != nil {
		_ = channel.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	accepted, requests, err := channel.Accept()
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	join(accepted, target)
}

func join(a, b io.ReadWriteCloser) {
	go func() { _, _ = io.Copy(a, b); _ = a.Close() }()
	_, _ = io.Copy(b, a)
	_ = b.Close()
}

func (s *Server) forwards(conn *ssh.ServerConn, requests <-chan *ssh.Request) {
	var listeners []net.Listener
	defer func() {
		for _, listener := range listeners {
			_ = listener.Close()
		}
	}()
	for request := range requests {
		if request.Type != "tcpip-forward" {
			_ = request.Reply(request.Type == "cancel-tcpip-forward", nil)
			continue
		}
		var bind struct {
			Host string
			Port uint32
		}
		_ = ssh.Unmarshal(request.Payload, &bind)
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(bind.Port))))
		if err != nil {
			_ = request.Reply(false, nil)
			continue
		}
		listeners = append(listeners, listener)
		port := uint32(listener.Addr().(*net.TCPAddr).Port)
		_ = request.Reply(true, ssh.Marshal(struct{ Port uint32 }{port}))
		go func() {
			for {
				incoming, err := listener.Accept()
				if err != nil {
					return
				}
				reported := bind.Port
				if reported == 0 {
					reported = port
				}
				channel, channelRequests, err := conn.OpenChannel("forwarded-tcpip", ssh.Marshal(struct {
					Host     string
					Port     uint32
					FromHost string
					FromPort uint32
				}{bind.Host, reported, "127.0.0.1", 1}))
				if err != nil {
					_ = incoming.Close()
					return
				}
				go ssh.DiscardRequests(channelRequests)
				go join(channel, incoming)
			}
		}()
	}
}

// session serves SFTP, or a shell that repeats its input and ends at "exit".
func (s *Server) session(channel ssh.NewChannel) {
	accepted, requests, err := channel.Accept()
	if err != nil {
		return
	}
	defer func() { _ = accepted.Close() }()
	for request := range requests {
		switch request.Type {
		case "subsystem":
			_ = request.Reply(true, nil)
			server, err := sftp.NewServer(accepted)
			if err == nil {
				_ = server.Serve()
			}
			return
		case "window-change":
			var size struct{ Columns, Rows, Width, Height uint32 }
			_ = ssh.Unmarshal(request.Payload, &size)
			s.mu.Lock()
			s.Resized = [2]uint32{size.Columns, size.Rows}
			s.mu.Unlock()
		case "exec":
			var run struct{ Command string }
			_ = ssh.Unmarshal(request.Payload, &run)
			if s.Exec == nil {
				_ = request.Reply(false, nil)
				continue
			}
			_ = request.Reply(true, nil)
			_, _ = io.WriteString(accepted, s.Exec(run.Command))
			_, _ = accepted.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
			return
		case "shell":
			_ = request.Reply(true, nil)
			go func() {
				buffer := make([]byte, 1024)
				for {
					n, err := accepted.Read(buffer)
					if err != nil || string(buffer[:n]) == "exit\r" {
						_, _ = accepted.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{3}))
						_ = accepted.Close()
						return
					}
					_, _ = accepted.Write(buffer[:n])
				}
			}()
		default:
			_ = request.Reply(request.Type == "pty-req", nil)
		}
	}
}

// Size is the last terminal size received.
func (s *Server) Size() [2]uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Resized
}
