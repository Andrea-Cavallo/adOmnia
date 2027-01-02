package client

// Edge-branch tests for conn.go, transport.go and askpass.go that are deterministically
// fakeable without real waits: scripted Conns over in-memory pipes, the fake ssh child of
// fakeshell_test.go, and loopback-only askpass servers. Long timeouts (15s ping, 20s
// handshake, 2m prompt, 3s close) and unreachable pipe-creation errors are deliberately
// not exercised.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/tunnel"
)

// errWriter fails every write, like a broken pipe.
type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("pipe broken") }

// scriptedConn is a Conn whose stream writes into writer and never reads; tests drive its
// pending channels directly, the way readLoop and shutdown would.
func scriptedConn(writer io.Writer) *Conn {
	return &Conn{
		generation: 7,
		stream:     &protocol.Stream{Reader: bytes.NewReader(nil), Writer: writer},
		logs:       &LogRing{},
		slots:      make(chan struct{}, maxInFlight),
		pending:    map[string]chan protocol.Frame{},
		done:       make(chan struct{}),
	}
}

// awaitPending returns the id and reply channel of the in-flight call of c.
func awaitPending(t *testing.T, c *Conn) (string, chan protocol.Frame) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		if len(c.pending) > 0 {
			for id, reply := range c.pending {
				c.mu.Unlock()
				return id, reply
			}
		}
		c.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("call did not register a pending request")
	return "", nil
}

// waitFor polls cond until it holds or the deadline passes.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestLogRingKeepsOnlyTheLastLines(t *testing.T) {
	logs := &LogRing{}
	for i := range maxLogLines + 10 {
		logs.Add(fmt.Sprintf("line %d", i))
	}
	lines := strings.Split(logs.Text(), "\n")
	if len(lines) != maxLogLines {
		t.Fatalf("kept %d lines, want %d", len(lines), maxLogLines)
	}
	if !strings.Contains(lines[0], "line 10") || !strings.Contains(lines[len(lines)-1], "line "+strconv.Itoa(maxLogLines+9)) {
		t.Fatalf("kept the wrong window: %q … %q", lines[0], lines[len(lines)-1])
	}
}

func TestParseFingerprintVariants(t *testing.T) {
	for _, test := range []struct {
		listing   string
		wantPrint string
		wantAlgo  string
	}{
		{"", "", ""},
		{"256", "", ""},
		{"256 SHA256:abc", "SHA256:abc", ""},
		{"256 SHA256:abc [h]:22 (ED25519)", "SHA256:abc", "ED25519"},
		{"256 SHA256:abc [h]:22 (ED25519)\n2048 SHA256:other [h]:22 (RSA)", "SHA256:abc", "ED25519"},
		{"  2048   SHA256:xyz   host   (RSA)  ", "SHA256:xyz", "RSA"},
	} {
		key := parseFingerprint(test.listing)
		if key.Fingerprint != test.wantPrint || key.Algorithm != test.wantAlgo {
			t.Errorf("parseFingerprint(%q) = %+v, want fingerprint %q algorithm %q", test.listing, key, test.wantPrint, test.wantAlgo)
		}
	}
}

// fakeTransport returns a Transport whose ssh and keygen are the fake child processes.
func fakeTransport(t *testing.T) *Transport {
	t.Helper()
	t.Setenv("ADOMNIA_FAKE_SSH", "1")
	return &Transport{OpenSSH: OpenSSH{SSH: os.Args[0], Keygen: os.Args[0], Version: "OpenSSH_9.6p1"}}
}

func TestProbeHostKeyEdges(t *testing.T) {
	p := fakeProfile()
	effective := Effective{User: "dev", HostName: "fakehost", Port: 2222}

	t.Run("keygen failure", func(t *testing.T) {
		t.Setenv("ADOMNIA_FAKE_KEYGEN_FAIL", "1")
		_, err := fakeTransport(t).ProbeHostKey(t.Context(), p, effective)
		apiErr := requireCode(t, err, CodeSSH)
		if !strings.Contains(apiErr.Message, "ssh-keygen") {
			t.Fatalf("message = %q", apiErr.Message)
		}
	})

	t.Run("cancelled sign-in", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := fakeTransport(t).ProbeHostKey(ctx, p, effective)
		requireCode(t, err, CodeCancelled)
	})

	t.Run("unreachable host is classified", func(t *testing.T) {
		t.Setenv("ADOMNIA_FAKE_PROBE_UNREACHABLE", "1")
		t.Setenv("ADOMNIA_FAKE_PROBE_STDERR", "ssh: connect to host fakehost port 2222: Connection refused")
		_, err := fakeTransport(t).ProbeHostKey(t.Context(), p, effective)
		requireCode(t, err, CodeRefused)
	})

	t.Run("probe args direct and proxied", func(t *testing.T) {
		for _, test := range []struct {
			proxied     bool
			wantTimeout string
		}{{false, "ConnectTimeout=15"}, {true, "ConnectTimeout=300"}} {
			argvLog := filepath.Join(t.TempDir(), "argv.log")
			t.Setenv("ADOMNIA_FAKE_ARGV_LOG", argvLog)
			tr := fakeTransport(t)
			tr.Proxied = test.proxied
			key, err := tr.ProbeHostKey(t.Context(), p, effective)
			if err != nil {
				t.Fatalf("proxied=%v: %v", test.proxied, err)
			}
			if key.Fingerprint != fakeFingerprintDefault || key.Algorithm != "ED25519" || key.Host != "fakehost" || key.Port != 2222 || key.line == "" {
				t.Fatalf("proxied=%v key = %+v", test.proxied, key)
			}
			lines := readLogLines(t, argvLog)
			if len(lines) != 2 {
				t.Fatalf("proxied=%v invocations = %v, want ssh probe + keygen", test.proxied, lines)
			}
			for _, want := range []string{test.wantTimeout, "BatchMode=yes", "StrictHostKeyChecking=accept-new", "PubkeyAuthentication=no", "PasswordAuthentication=no", "KbdInteractiveAuthentication=no", "IdentityAgent=none"} {
				if !strings.Contains(lines[0], want) {
					t.Errorf("proxied=%v probe args miss %q: %s", test.proxied, want, lines[0])
				}
			}
			if !strings.HasPrefix(lines[1], "-l -E sha256 -f ") {
				t.Errorf("proxied=%v keygen args = %q", test.proxied, lines[1])
			}
		}
	})

	t.Run("temp dir failure", func(t *testing.T) {
		// Point the temp dir into a regular file: MkdirTemp must fail.
		blocker := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		bad := filepath.Join(blocker, "tmp")
		t.Setenv("TMPDIR", bad)
		t.Setenv("TMP", bad)
		t.Setenv("TEMP", bad)
		if _, err := os.MkdirTemp("", "probe"); err == nil {
			t.Skip("temp dir override not effective on this platform")
		}
		if _, err := fakeTransport(t).ProbeHostKey(t.Context(), p, effective); err == nil {
			t.Fatal("ProbeHostKey succeeded without a temp dir")
		}
	})
}

func TestAcceptHostKeyFilesystemErrors(t *testing.T) {
	key := HostKey{line: "host ssh-ed25519 AAAA"}

	t.Run("parent path is a file", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := AcceptHostKey(filepath.Join(blocker, "known_hosts"), key)
		if err == nil {
			t.Fatal("recorded a key under a regular file")
		}
		if apiErr, ok := errors.AsType[*Error](err); ok {
			t.Fatalf("expected a raw filesystem error, got client error %v", apiErr)
		}
	})

	t.Run("target is a directory", func(t *testing.T) {
		err := AcceptHostKey(t.TempDir(), key)
		if err == nil {
			t.Fatal("recorded a key onto a directory")
		}
		if apiErr, ok := errors.AsType[*Error](err); ok {
			t.Fatalf("expected a raw filesystem error, got client error %v", apiErr)
		}
	})
}

func TestConnCallEdges(t *testing.T) {
	t.Run("unmarshalable args fail before sending", func(t *testing.T) {
		c := scriptedConn(&bytes.Buffer{})
		_, err := c.Call(t.Context(), "X", []jsontext.Value{jsontext.Value("not json{")})
		if err == nil {
			t.Fatal("invalid args accepted")
		}
		if apiErr, ok := errors.AsType[*Error](err); ok {
			t.Fatalf("expected a marshal error, got client error %v", apiErr)
		}
	})

	t.Run("ended connection refuses before sending", func(t *testing.T) {
		c := scriptedConn(&bytes.Buffer{})
		for range maxInFlight {
			c.slots <- struct{}{}
		}
		close(c.done)
		_, err := c.Call(t.Context(), "X", nil)
		apiErr := requireCode(t, err, CodeDisconnected)
		if !strings.Contains(apiErr.Message, "closed") {
			t.Fatalf("message = %q", apiErr.Message)
		}
	})

	t.Run("closed flag refuses after the slot", func(t *testing.T) {
		c := scriptedConn(&bytes.Buffer{})
		c.mu.Lock()
		c.closed = true
		c.mu.Unlock()
		_, err := c.Call(t.Context(), "X", nil)
		requireCode(t, err, CodeDisconnected)
	})

	t.Run("write failure loses the request", func(t *testing.T) {
		c := scriptedConn(errWriter{})
		_, err := c.Call(t.Context(), "X", nil)
		apiErr := requireCode(t, err, CodeDisconnected)
		if !strings.Contains(apiErr.Message, "lost") {
			t.Fatalf("message = %q", apiErr.Message)
		}
	})

	t.Run("cancelled context sends a cancel frame", func(t *testing.T) {
		var buf bytes.Buffer
		c := scriptedConn(&buf)
		ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
		defer cancel()
		_, err := c.Call(ctx, "X", nil)
		requireCode(t, err, CodeCancelled)
		stream := &protocol.Stream{Reader: bytes.NewReader(buf.Bytes())}
		request, err := stream.Read()
		if err != nil || request.Kind != protocol.Request {
			t.Fatalf("request frame = %+v, %v", request, err)
		}
		cancelFrame, err := stream.Read()
		if err != nil || cancelFrame.Kind != protocol.Cancel || cancelFrame.ID != request.ID {
			t.Fatalf("cancel frame = %+v, %v (request id %s)", cancelFrame, err, request.ID)
		}
	})

	t.Run("dropped reply loses the request", func(t *testing.T) {
		c := scriptedConn(&bytes.Buffer{})
		result := make(chan error, 1)
		go func() {
			_, err := c.Call(t.Context(), "X", nil)
			result <- err
		}()
		id, reply := awaitPending(t, c)
		// What shutdown does to every pending call when the stream ends.
		c.mu.Lock()
		close(reply)
		delete(c.pending, id)
		c.mu.Unlock()
		apiErr := requireCode(t, <-result, CodeDisconnected)
		if !strings.Contains(apiErr.Message, "lost") {
			t.Fatalf("message = %q", apiErr.Message)
		}
	})

	t.Run("error frame with invalid payload", func(t *testing.T) {
		c := scriptedConn(&bytes.Buffer{})
		result := make(chan error, 1)
		go func() {
			_, err := c.Call(t.Context(), "X", nil)
			result <- err
		}()
		_, reply := awaitPending(t, c)
		reply <- protocol.Frame{Kind: protocol.Error, Payload: jsontext.Value("not json{")}
		err := <-result
		if err == nil {
			t.Fatal("invalid error payload accepted")
		}
		if apiErr, ok := errors.AsType[*Error](err); ok {
			t.Fatalf("expected a decode error, got client error %v", apiErr)
		}
	})
}

// handshakePair returns a Conn whose stream is paired with a scripted server stream.
func handshakePair(t *testing.T, respond func(server *protocol.Stream)) *Conn {
	t.Helper()
	serverToClientR, serverToClientW := io.Pipe()
	clientToServerR, clientToServerW := io.Pipe()
	t.Cleanup(func() {
		_ = serverToClientR.Close()
		_ = serverToClientW.Close()
		_ = clientToServerR.Close()
		_ = clientToServerW.Close()
	})
	go respond(&protocol.Stream{Reader: clientToServerR, Writer: serverToClientW})
	return &Conn{generation: 7, stream: &protocol.Stream{Reader: serverToClientR, Writer: clientToServerW}}
}

func TestConnHandshakeEdges(t *testing.T) {
	t.Run("write failure", func(t *testing.T) {
		c := &Conn{generation: 7, stream: &protocol.Stream{Reader: bytes.NewReader(nil), Writer: errWriter{}}}
		if _, err := c.handshake(nil); err == nil {
			t.Fatal("handshake succeeded on a broken pipe")
		}
	})

	t.Run("wrong first frame", func(t *testing.T) {
		c := handshakePair(t, func(server *protocol.Stream) {
			if _, err := server.Read(); err != nil {
				return
			}
			_ = server.Write(protocol.Frame{Version: protocol.Version, Kind: protocol.Response, Generation: 7, Payload: jsontext.Value(`{}`)})
		})
		_, err := c.handshake(nil)
		if err == nil || !strings.Contains(err.Error(), "unexpected first frame") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("hello payload that does not decode", func(t *testing.T) {
		c := handshakePair(t, func(server *protocol.Stream) {
			if _, err := server.Read(); err != nil {
				return
			}
			// Valid frame JSON, but the protocol field is not a number.
			_ = server.Write(protocol.Frame{Version: protocol.Version, Kind: protocol.Handshake, Generation: 7, Payload: jsontext.Value(`{"protocol":"x"}`)})
		})
		_, err := c.handshake(nil)
		if err == nil {
			t.Fatal("handshake accepted an undecodable hello")
		}
		if apiErr, ok := errors.AsType[*Error](err); ok {
			t.Fatalf("expected a decode error, got client error %v", apiErr)
		}
	})

	t.Run("protocol mismatch", func(t *testing.T) {
		c := handshakePair(t, func(server *protocol.Stream) {
			if _, err := server.Read(); err != nil {
				return
			}
			_ = server.Write(protocol.Frame{Version: protocol.Version, Kind: protocol.Handshake, Generation: 7,
				Payload: jsontext.Value(fmt.Sprintf(`{"protocol":%d,"version":"v","maxFrameSize":1,"maxPending":1,"parts":false}`, protocol.Version+1))})
		})
		_, err := c.handshake(nil)
		apiErr := requireCode(t, err, CodeHandshake)
		if !strings.Contains(apiErr.Message, "does not match") {
			t.Fatalf("message = %q", apiErr.Message)
		}
	})

	t.Run("valid hello", func(t *testing.T) {
		c := handshakePair(t, func(server *protocol.Stream) {
			if _, err := server.Read(); err != nil {
				return
			}
			_ = server.Write(protocol.Frame{Version: protocol.Version, Kind: protocol.Handshake, Generation: 7,
				Payload: jsontext.Value(fmt.Sprintf(`{"protocol":%d,"version":"v1","maxFrameSize":1,"maxPending":1,"parts":false}`, protocol.Version))})
		})
		hello, err := c.handshake(nil)
		if err != nil || hello.Version != "v1" {
			t.Fatalf("hello = %+v, %v", hello, err)
		}
	})
}

func TestConnReadLoopEdges(t *testing.T) {
	serverToClientR, serverToClientW := io.Pipe()
	clientToServerR, clientToServerW := io.Pipe()
	defer func() {
		_ = serverToClientR.Close()
		_ = serverToClientW.Close()
		_ = clientToServerR.Close()
		_ = clientToServerW.Close()
	}()
	c := &Conn{
		generation: 7,
		cmd:        &exec.Cmd{},
		stdin:      clientToServerW,
		stream:     &protocol.Stream{Reader: serverToClientR, Writer: clientToServerW},
		logs:       &LogRing{},
		slots:      make(chan struct{}, maxInFlight),
		pending:    map[string]chan protocol.Frame{},
		done:       make(chan struct{}),
	}
	c.tunnels = tunnel.New(c.sendTunnel, false)
	var mu sync.Mutex
	var events []protocol.Frame
	c.onEvent = func(f protocol.Frame) {
		mu.Lock()
		events = append(events, f)
		mu.Unlock()
	}
	go c.readLoop()
	server := &protocol.Stream{Reader: clientToServerR, Writer: serverToClientW}

	// A stale generation is skipped; the current one reaches the event callback.
	if err := server.Write(protocol.Frame{Version: protocol.Version, Kind: protocol.Event, Generation: 6, Payload: jsontext.Value(`{"type":"stale"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := server.Write(protocol.Frame{Version: protocol.Version, Kind: protocol.Event, Generation: 7, Payload: jsontext.Value(`{"type":"fresh"}`)}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the fresh event", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(events) == 1
	})
	mu.Lock()
	if string(events[0].Payload) != `{"type":"fresh"}` {
		mu.Unlock()
		t.Fatalf("events = %v", events)
	}
	mu.Unlock()

	// Garbage on the wire ends the loop with a protocol log line and closes done.
	if _, err := serverToClientW.Write([]byte{0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the read loop to end", func() bool {
		select {
		case <-c.done:
			return true
		default:
			return false
		}
	})
	if !strings.Contains(c.logs.Text(), "protocol:") {
		t.Fatalf("logs = %q", c.logs.Text())
	}
	if !c.ended() {
		t.Fatal("connection not marked ended")
	}
}

// askpassServer starts a loopback listener that hands one connection to serve.
func askpassServer(t *testing.T, serve func(net.Conn)) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		serve(conn)
	}()
	return listener.Addr().(*net.TCPAddr).Port
}

// readAskpassQuestion reads one newline-terminated question from conn. It must not read
// until EOF: the client keeps the connection open while it waits for the answer.
func readAskpassQuestion(conn net.Conn) []byte {
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, _ := bufio.NewReader(conn).ReadBytes('\n')
	return line
}

func TestRunAskpassEdges(t *testing.T) {
	t.Run("dial failure", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := listener.Addr().(*net.TCPAddr).Port
		_ = listener.Close() // nothing listens there now
		t.Setenv(askpassEnv, strconv.Itoa(port)+".tok")
		if code := RunAskpass([]string{"q"}, &bytes.Buffer{}); code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
	})

	t.Run("server hangs up without an answer", func(t *testing.T) {
		port := askpassServer(t, func(conn net.Conn) {
			readAskpassQuestion(conn) // read the question, then close without answering
		})
		t.Setenv(askpassEnv, strconv.Itoa(port)+".tok")
		if code := RunAskpass([]string{"q"}, &bytes.Buffer{}); code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
	})

	t.Run("refused answer", func(t *testing.T) {
		port := askpassServer(t, func(conn net.Conn) {
			question := readAskpassQuestion(conn)
			var q askpassQuestion
			if json.Unmarshal(bytes.TrimSpace(question), &q) != nil || q.Token != "tok" || q.Text != "q" {
				t.Errorf("question = %q", question)
			}
			_, _ = conn.Write([]byte("{\"ok\":false}\n"))
		})
		t.Setenv(askpassEnv, strconv.Itoa(port)+".tok")
		if code := RunAskpass([]string{"q"}, &bytes.Buffer{}); code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
	})

	t.Run("answer writer failure", func(t *testing.T) {
		port := askpassServer(t, func(conn net.Conn) {
			readAskpassQuestion(conn)
			_, _ = conn.Write([]byte("{\"ok\":true,\"text\":\"secret\"}\n"))
		})
		t.Setenv(askpassEnv, strconv.Itoa(port)+".tok")
		if code := RunAskpass([]string{"q"}, errWriter{}); code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
	})
}

func TestPromptKindClassification(t *testing.T) {
	for _, test := range []struct {
		question askpassQuestion
		want     string
	}{
		{askpassQuestion{Hint: "none"}, PromptNotice},
		{askpassQuestion{Hint: "none", Text: "Are you sure (yes/no)?"}, PromptNotice}, // the hint wins
		{askpassQuestion{Hint: "confirm"}, PromptConfirm},
		{askpassQuestion{Text: "Are you sure you want to continue connecting (yes/no)?"}, PromptConfirm},
		{askpassQuestion{Text: "dev@h's password: "}, PromptSecret},
		{askpassQuestion{}, PromptSecret},
	} {
		if got := promptKind(test.question); got != test.want {
			t.Errorf("promptKind(%+v) = %q, want %q", test.question, got, test.want)
		}
	}
}

func TestPromptsListsOpenQuestionsAndAnswerPromptExpiry(t *testing.T) {
	m := NewManager(nil, nil, nil)
	if got := m.Prompts(); len(got) != 0 {
		t.Fatalf("prompts = %v", got)
	}
	answers := make(chan askpassAnswer, 1)
	m.asks["q1"] = openPrompt{prompt: Prompt{ID: "q1", Host: "h", Kind: PromptSecret, Text: "Password:"}, answers: answers}
	prompts := m.Prompts()
	if len(prompts) != 1 || prompts[0].ID != "q1" || prompts[0].Text != "Password:" || prompts[0].Kind != PromptSecret {
		t.Fatalf("prompts = %+v", prompts)
	}

	// An unknown id is a question that already expired.
	requireCode(t, m.AnswerPrompt("nope", "x", true), CodeAuth)

	// A registered id receives the answer and leaves the list.
	if err := m.AnswerPrompt("q1", "s3cret", true); err != nil {
		t.Fatal(err)
	}
	select {
	case answer := <-answers:
		if !answer.OK || answer.Text != "s3cret" {
			t.Fatalf("answer = %+v", answer)
		}
	default:
		t.Fatal("answer not delivered")
	}
	if got := m.Prompts(); len(got) != 0 {
		t.Fatalf("answered prompt still listed: %v", got)
	}
}

func TestSignInVersionBranches(t *testing.T) {
	t.Setenv("ADOMNIA_FAKE_SSH", "1")

	t.Run("ssh without askpass support gets no asker", func(t *testing.T) {
		m := NewManager(nil, nil, nil)
		m.openssh = &OpenSSH{SSH: os.Args[0], Keygen: os.Args[0], Version: "OpenSSH_7.4p1"}
		tr, signed, finish, err := m.signIn(t.Context(), fakeProfile())
		if err != nil {
			t.Fatal(err)
		}
		if tr.asker != nil {
			t.Fatal("asker created for an ssh without SSH_ASKPASS_REQUIRE")
		}
		finish()
		if signed.Err() == nil {
			t.Fatal("finish did not cancel the sign-in context")
		}
	})

	t.Run("modern ssh gets a loopback asker that finish closes", func(t *testing.T) {
		m := NewManager(nil, nil, nil)
		m.openssh = &OpenSSH{SSH: os.Args[0], Keygen: os.Args[0], Version: "OpenSSH_9.6p1"}
		tr, _, finish, err := m.signIn(t.Context(), fakeProfile())
		if err != nil {
			t.Fatal(err)
		}
		if tr.asker == nil {
			t.Fatal("no asker for a modern ssh")
		}
		port := tr.asker.listener.Addr().(*net.TCPAddr).Port
		finish()
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
		if err == nil {
			_ = conn.Close()
			t.Fatal("asker listener still open after finish")
		}
	})

	t.Run("no ssh on PATH fails the sign-in", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		m := NewManager(nil, nil, nil)
		_, _, _, err := m.signIn(t.Context(), fakeProfile())
		requireCode(t, err, CodeNoOpenSSH)
	})
}

func TestNilAskerGuardsAndUnanswered(t *testing.T) {
	var nilAsker *asker
	env, done := nilAsker.command()
	if env != nil {
		t.Fatalf("nil asker env = %v", env)
	}
	done(true) // no-op, must not panic
	if nilAsker.asking() {
		t.Fatal("nil asker reports a waiting question")
	}

	fresh := &asker{}
	if fresh.timedOut() {
		t.Fatal("fresh asker reports expired")
	}
	fresh.mu.Lock()
	fresh.expired = true
	fresh.mu.Unlock()
	if !fresh.timedOut() {
		t.Fatal("expired asker not reported")
	}

	base := errors.New("base error")
	if err := (&Transport{}).unanswered(base); !errors.Is(err, base) {
		t.Fatalf("nil asker changed the error: %v", err)
	}
	if err := (&Transport{asker: &asker{}}).unanswered(base); !errors.Is(err, base) {
		t.Fatalf("live asker changed the error: %v", err)
	}
	apiErr := requireCode(t, (&Transport{asker: &asker{expired: true}}).unanswered(base), CodeAuth)
	if !strings.Contains(apiErr.Message, "2 minutes") {
		t.Fatalf("message = %q", apiErr.Message)
	}
}
