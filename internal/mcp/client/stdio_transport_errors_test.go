package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

// stdinFake is an io.WriteCloser that can fail or short-write on demand, so the
// transport write paths can be exercised without a child process.
type stdinFake struct {
	bytes.Buffer
	err   error
	short bool
}

func (f *stdinFake) Write(p []byte) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	if f.short {
		return len(p) - 1, nil
	}
	return f.Buffer.Write(p)
}

func (f *stdinFake) Close() error { return nil }

// fakeStdioTransport builds a transport whose process side is replaced by fakes.
// The done channel is never closed, so tests must not call Close on it.
func fakeStdioTransport(stdin io.WriteCloser) *stdioTransport {
	return &stdioTransport{
		stdin:   stdin,
		stderr:  &stdioTailBuffer{limit: maxStderrBytes},
		pending: make(map[string]*stdioPending),
		done:    make(chan struct{}),
	}
}

func TestStartStdioTransportValidatesInput(t *testing.T) {
	t.Run("nil context", func(t *testing.T) {
		if _, err := startStdioTransport(nilContext, HTTPRequest{}, workspace.Session{}); err == nil || !strings.Contains(err.Error(), "MCP stdio context is nil") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("missing stdio configuration", func(t *testing.T) {
		if _, err := startStdioTransport(t.Context(), HTTPRequest{}, workspace.Session{}); err == nil || !strings.Contains(err.Error(), "MCP stdio configuration is required") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("invalid configuration", func(t *testing.T) {
		req := HTTPRequest{Stdio: &StdioConfig{SessionID: "session"}}
		if _, err := startStdioTransport(t.Context(), req, workspace.Session{}); err == nil || !strings.Contains(err.Error(), "requires a command") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("process start failure", func(t *testing.T) {
		root := t.TempDir()
		req := HTTPRequest{Stdio: &StdioConfig{
			SessionID: "session",
			Command:   "adomnia-mcp-nonexistent-command-xyz",
		}}
		session := workspace.Session{Project: workspace.Project{RealPath: root}}
		_, err := startStdioTransport(t.Context(), req, session)
		if err == nil || !strings.Contains(err.Error(), "start MCP stdio process") {
			t.Fatalf("error = %v, want the start failure", err)
		}
	})
}

func TestValidateStdioConfigMatrix(t *testing.T) {
	cases := []struct {
		name   string
		config *StdioConfig
		want   string
	}{
		{name: "nil config", config: nil, want: "MCP stdio configuration is required"},
		{name: "empty command", config: &StdioConfig{SessionID: "s"}, want: "MCP stdio transport requires a command"},
		{name: "blank command", config: &StdioConfig{SessionID: "s", Command: "  "}, want: "MCP stdio transport requires a command"},
		{name: "empty session id", config: &StdioConfig{Command: "cmd"}, want: "requires a Code Studio session ID"},
		{name: "NUL in command", config: &StdioConfig{SessionID: "s", Command: "cm\x00d"}, want: "must not contain NUL"},
		{name: "NUL in working directory", config: &StdioConfig{SessionID: "s", Command: "cmd", WorkingDirectory: "a\x00b"}, want: "must not contain NUL"},
		{name: "NUL in argument", config: &StdioConfig{SessionID: "s", Command: "cmd", Args: []string{"a\x00b"}}, want: "arguments must not contain NUL"},
		{name: "NUL in environment name", config: &StdioConfig{SessionID: "s", Command: "cmd", Env: StdioEnvironment{"A\x00B": "v"}}, want: "environment must not contain NUL"},
		{name: "NUL in environment value", config: &StdioConfig{SessionID: "s", Command: "cmd", Env: StdioEnvironment{"A": "v\x00"}}, want: "environment must not contain NUL"},
		{name: "invalid environment name", config: &StdioConfig{SessionID: "s", Command: "cmd", Env: StdioEnvironment{"1BAD": "v"}}, want: "invalid MCP stdio environment"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateStdioConfig(tc.config); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}

	t.Run("valid config is normalized in place", func(t *testing.T) {
		config := &StdioConfig{SessionID: " s ", Command: " cmd ", Env: StdioEnvironment{"A": "v"}}
		if err := validateStdioConfig(config); err != nil {
			t.Fatalf("validateStdioConfig: %v", err)
		}
		if config.Transport != TransportStdio || config.Command != "cmd" || config.SessionID != "s" {
			t.Fatalf("config = %+v", config)
		}
	})
}

// TestValidateStdioEnvironmentDuplicateCanonicalNames covers the case-insensitive
// duplicate check, which only collapses names on Windows.
func TestValidateStdioEnvironmentDuplicateCanonicalNames(t *testing.T) {
	_, err := validateStdioEnvironment(StdioEnvironment{"Path": "a", "PATH": "b"})
	if runtime.GOOS == "windows" {
		if err == nil || !strings.Contains(err.Error(), "duplicate MCP stdio environment names") {
			t.Fatalf("error = %v, want duplicate names on Windows", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("error = %v, want distinct names on this platform", err)
	}
}

func TestResolveTrustedSessionMatrix(t *testing.T) {
	t.Run("resolver failure", func(t *testing.T) {
		resolver := func(string) (workspace.Session, error) {
			return workspace.Session{}, errors.New("no such session")
		}
		if _, err := resolveTrustedSession(resolver, "s"); err == nil || !strings.Contains(err.Error(), "resolve MCP project session") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("session id mismatch", func(t *testing.T) {
		resolver := func(string) (workspace.Session, error) {
			return workspace.Session{ID: "other"}, nil
		}
		if _, err := resolveTrustedSession(resolver, "s"); err == nil || !strings.Contains(err.Error(), "does not match the saved request") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestStdioWorkingDirectoryMatrix(t *testing.T) {
	root := t.TempDir()
	sessionWith := func(realPath, rootPath string) workspace.Session {
		return workspace.Session{Project: workspace.Project{RealPath: realPath, RootPath: rootPath}}
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("empty project root", func(t *testing.T) {
		if _, err := stdioWorkingDirectory(sessionWith("", ""), &StdioConfig{}); err == nil || !strings.Contains(err.Error(), "MCP project root is invalid") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("root path fallback", func(t *testing.T) {
		dir, err := stdioWorkingDirectory(sessionWith("", root), &StdioConfig{})
		if err != nil {
			t.Fatalf("stdioWorkingDirectory: %v", err)
		}
		if dir != resolvedRoot {
			t.Fatalf("dir = %q, want %q", dir, resolvedRoot)
		}
	})

	t.Run("nonexistent project root", func(t *testing.T) {
		missing := filepath.Join(root, "missing-root")
		if _, err := stdioWorkingDirectory(sessionWith(missing, ""), &StdioConfig{}); err == nil || !strings.Contains(err.Error(), "resolve MCP project root") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("default working directory is the project root", func(t *testing.T) {
		dir, err := stdioWorkingDirectory(sessionWith(root, ""), &StdioConfig{})
		if err != nil {
			t.Fatalf("stdioWorkingDirectory: %v", err)
		}
		if dir != resolvedRoot {
			t.Fatalf("dir = %q, want %q", dir, resolvedRoot)
		}
	})

	t.Run("relative working directory resolves inside the root", func(t *testing.T) {
		sub := filepath.Join(root, "sub")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		dir, err := stdioWorkingDirectory(sessionWith(root, ""), &StdioConfig{WorkingDirectory: "sub"})
		if err != nil {
			t.Fatalf("stdioWorkingDirectory: %v", err)
		}
		want, err := filepath.EvalSymlinks(sub)
		if err != nil {
			t.Fatal(err)
		}
		if dir != want {
			t.Fatalf("dir = %q, want %q", dir, want)
		}
	})

	t.Run("nonexistent working directory", func(t *testing.T) {
		if _, err := stdioWorkingDirectory(sessionWith(root, ""), &StdioConfig{WorkingDirectory: "missing"}); err == nil || !strings.Contains(err.Error(), "resolve MCP working directory") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("working directory is a file", func(t *testing.T) {
		file := filepath.Join(root, "file.txt")
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := stdioWorkingDirectory(sessionWith(root, ""), &StdioConfig{WorkingDirectory: "file.txt"}); err == nil || !strings.Contains(err.Error(), "not a folder") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestCompactStdioMessageValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{name: "invalid JSON", body: "{invalid", want: "encode MCP stdio message"},
		{name: "JSON value that is not an object", body: `"just a string"`, want: "decode MCP stdio message"},
		{name: "missing method", body: `{"jsonrpc":"2.0","id":1}`, want: "MCP stdio message is not a JSON-RPC request"},
		{name: "wrong JSON-RPC version", body: `{"jsonrpc":"1.0","method":"tools/list"}`, want: "MCP stdio message is not a JSON-RPC request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := compactStdioMessage(tc.body); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}

	t.Run("valid message is compacted", func(t *testing.T) {
		message, raw, err := compactStdioMessage(`{ "jsonrpc": "2.0", "id": 1, "method": "tools/list" }`)
		if err != nil {
			t.Fatalf("compactStdioMessage: %v", err)
		}
		if message.Method != methodToolsList {
			t.Fatalf("method = %q", message.Method)
		}
		if string(raw) != `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` {
			t.Fatalf("raw = %s", raw)
		}
	})
}

func TestStdioTransportSendGuards(t *testing.T) {
	requestBody := func(id string) string {
		return `{"jsonrpc":"2.0","id":` + id + `,"method":"tools/list"}`
	}

	t.Run("nil transport", func(t *testing.T) {
		var transport *stdioTransport
		if _, err := transport.Send(t.Context(), HTTPRequest{}); err == nil || !strings.Contains(err.Error(), "MCP stdio transport is nil") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("nil context", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		if _, err := transport.Send(nilContext, HTTPRequest{}); err == nil || !strings.Contains(err.Error(), "MCP stdio context is nil") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("invalid body", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		if _, err := transport.Send(t.Context(), HTTPRequest{Body: "{invalid"}); err == nil || !strings.Contains(err.Error(), "encode MCP stdio message") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("invalid JSON-RPC id", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		if _, err := transport.Send(t.Context(), HTTPRequest{Body: requestBody("{}")}); err == nil || !strings.Contains(err.Error(), "invalid JSON-RPC id") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("closed transport rejects a notification write", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		transport.closed = true
		_, err := transport.Send(t.Context(), HTTPRequest{Body: `{"jsonrpc":"2.0","method":"notifications/initialized"}`})
		if err == nil || !strings.Contains(err.Error(), "MCP stdio transport is closed") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("closed transport rejects a pending request", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		transport.closed = true
		if _, err := transport.Send(t.Context(), HTTPRequest{Body: requestBody("1")}); err == nil || !strings.Contains(err.Error(), "MCP stdio transport is closed") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("terminated transport returns the terminal error", func(t *testing.T) {
		terminal := errors.New("server exited")
		transport := fakeStdioTransport(&stdinFake{})
		transport.termErr = terminal
		if _, err := transport.Send(t.Context(), HTTPRequest{Body: requestBody("1")}); !errors.Is(err, terminal) {
			t.Fatalf("error = %v, want the terminal error", err)
		}
	})

	t.Run("duplicate request id", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		transport.pending["number:1"] = &stdioPending{done: make(chan struct{})}
		if _, err := transport.Send(t.Context(), HTTPRequest{Body: requestBody("1")}); err == nil || !strings.Contains(err.Error(), "already in flight") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("stdin write failure", func(t *testing.T) {
		writeErr := errors.New("broken pipe")
		transport := fakeStdioTransport(&stdinFake{err: writeErr})
		if _, err := transport.Send(t.Context(), HTTPRequest{Body: requestBody("2")}); !errors.Is(err, writeErr) {
			t.Fatalf("error = %v, want the write failure", err)
		}
	})

	t.Run("stdin short write", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{short: true})
		if _, err := transport.Send(t.Context(), HTTPRequest{Body: requestBody("3")}); !errors.Is(err, io.ErrShortWrite) {
			t.Fatalf("error = %v, want io.ErrShortWrite", err)
		}
	})

	t.Run("notification is accepted without a wait", func(t *testing.T) {
		stdin := &stdinFake{}
		transport := fakeStdioTransport(stdin)
		response, err := transport.Send(t.Context(), HTTPRequest{Body: `{"jsonrpc":"2.0","method":"notifications/initialized"}`})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}
		if response.StatusCode != 202 || response.Status != "202 Accepted" {
			t.Fatalf("response = %+v", response)
		}
		if got := stdin.String(); got != "{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}\n" {
			t.Fatalf("stdin = %q", got)
		}
	})

	t.Run("canceled context returns the context error", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := transport.Send(ctx, HTTPRequest{Body: requestBody("4")}); !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	})
}

func TestStdioTransportPendingResponseMatrix(t *testing.T) {
	transport := fakeStdioTransport(&stdinFake{})

	t.Run("terminal error with a live context", func(t *testing.T) {
		terminal := errors.New("server exited")
		response, err := transport.pendingResponse(t.Context(), &stdioPending{err: terminal})
		if !errors.Is(err, terminal) || response.Error != terminal.Error() {
			t.Fatalf("response = %+v, err = %v", response, err)
		}
	})

	t.Run("terminal error with a canceled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		response, err := transport.pendingResponse(ctx, &stdioPending{err: errors.New("server exited")})
		if !errors.Is(err, context.Canceled) || response.Error != context.Canceled.Error() {
			t.Fatalf("response = %+v, err = %v", response, err)
		}
	})

	t.Run("buffered lines form the body", func(t *testing.T) {
		response, err := transport.pendingResponse(t.Context(), &stdioPending{lines: []string{"a", "b"}})
		if err != nil {
			t.Fatalf("pendingResponse: %v", err)
		}
		if response.StatusCode != 200 || response.Body != "a\nb" || response.Size != 3 {
			t.Fatalf("response = %+v", response)
		}
		if len(response.Headers) != 1 || response.Headers[0].Value != "application/json" {
			t.Fatalf("headers = %+v", response.Headers)
		}
	})
}

func TestStdioTransportScanStdoutMatrix(t *testing.T) {
	t.Run("blank lines are skipped", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		if err := transport.scanStdout(strings.NewReader("\n   \n\t\n")); err != nil {
			t.Fatalf("scanStdout: %v", err)
		}
	})

	t.Run("undecodable lines are ignored", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		input := "not json\n" + `{"jsonrpc":"1.0","id":1}` + "\n" + `{"jsonrpc":"2.0","id":{},"result":{}}` + "\n"
		if err := transport.scanStdout(strings.NewReader(input)); err != nil {
			t.Fatalf("scanStdout: %v", err)
		}
	})

	t.Run("notifications broadcast to every pending request", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		first := &stdioPending{done: make(chan struct{})}
		second := &stdioPending{done: make(chan struct{})}
		transport.pending["number:1"] = first
		transport.pending["number:2"] = second
		line := `{"jsonrpc":"2.0","method":"notifications/progress","params":{"progress":1}}` + "\n"
		if err := transport.scanStdout(strings.NewReader(line)); err != nil {
			t.Fatalf("scanStdout: %v", err)
		}
		for name, pending := range map[string]*stdioPending{"first": first, "second": second} {
			if len(pending.lines) != 1 || !strings.Contains(pending.lines[0], "notifications/progress") {
				t.Errorf("%s pending lines = %v", name, pending.lines)
			}
		}
	})

	t.Run("a route failure stops the scan", func(t *testing.T) {
		writeErr := errors.New("broken pipe")
		transport := fakeStdioTransport(&stdinFake{err: writeErr})
		// A server request with an id makes route answer it, which writes to stdin.
		line := `{"jsonrpc":"2.0","id":"srv","method":"ping"}` + "\n"
		if err := transport.scanStdout(strings.NewReader(line)); !errors.Is(err, writeErr) {
			t.Fatalf("error = %v, want the write failure", err)
		}
	})

	t.Run("an overlong line maps to the line cap", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		// No newline and far beyond the scanner buffer: the scanner itself reports
		// the token as too long, which must map to the same sentinel as the size check.
		line := strings.Repeat("x", maxStdoutLineBytes+100)
		if err := transport.scanStdout(strings.NewReader(line)); !errors.Is(err, errStdoutLineTooLong) {
			t.Fatalf("error = %v, want errStdoutLineTooLong", err)
		}
	})

	t.Run("a reader error propagates", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		readErr := errors.New("read boom")
		if err := transport.scanStdout(errorReader{err: readErr}); !errors.Is(err, readErr) {
			t.Fatalf("error = %v, want the read failure", err)
		}
	})
}

func TestStdioTransportAnswerServerRequest(t *testing.T) {
	t.Run("ping is answered with an empty result", func(t *testing.T) {
		stdin := &stdinFake{}
		transport := fakeStdioTransport(stdin)
		if err := transport.answerServerRequest(envelope{ID: json.RawMessage(`"srv"`), Method: "ping"}); err != nil {
			t.Fatalf("answerServerRequest: %v", err)
		}
		if got := stdin.String(); !strings.Contains(got, `"result":{}`) {
			t.Fatalf("reply = %q", got)
		}
	})

	t.Run("unsupported methods get a method-not-found error", func(t *testing.T) {
		stdin := &stdinFake{}
		transport := fakeStdioTransport(stdin)
		if err := transport.answerServerRequest(envelope{ID: json.RawMessage(`"srv"`), Method: "sampling/createMessage"}); err != nil {
			t.Fatalf("answerServerRequest: %v", err)
		}
		got := stdin.String()
		if !strings.Contains(got, "-32601") || !strings.Contains(got, "client does not support sampling/createMessage") {
			t.Fatalf("reply = %q", got)
		}
	})

	t.Run("an unencodable id is reported", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		err := transport.answerServerRequest(envelope{ID: json.RawMessage("{{{"), Method: "ping"})
		if err == nil || !strings.Contains(err.Error(), "encode MCP server response") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestStdioTransportStderrAndCloseGuards(t *testing.T) {
	t.Run("withStderr of nil", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		if err := transport.withStderr(nil); err != nil {
			t.Fatalf("withStderr(nil) = %v", err)
		}
	})

	t.Run("withStderr appends the captured tail", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		if _, err := transport.stderr.Write([]byte("boom\n")); err != nil {
			t.Fatal(err)
		}
		sentinel := errors.New("call failed")
		err := transport.withStderr(sentinel)
		if !errors.Is(err, sentinel) || !strings.Contains(err.Error(), "(MCP server stderr: boom)") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("withStderr without a tail returns the error unchanged", func(t *testing.T) {
		transport := fakeStdioTransport(&stdinFake{})
		sentinel := errors.New("call failed")
		if err := transport.withStderr(sentinel); !errors.Is(err, sentinel) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("nil transport close", func(t *testing.T) {
		var transport *stdioTransport
		if err := transport.Close(); err != nil {
			t.Fatalf("Close = %v", err)
		}
	})
}

func TestStdioTailBufferWriteMatrix(t *testing.T) {
	cases := []struct {
		name   string
		limit  int
		writes []string
		want   string
	}{
		{name: "write larger than the limit keeps the tail", limit: 4, writes: []string{"abcdefgh"}, want: "efgh"},
		{name: "write equal to the limit replaces the buffer", limit: 4, writes: []string{"abcd"}, want: "abcd"},
		{name: "accumulated writes trim the front", limit: 4, writes: []string{"ab", "cdef"}, want: "cdef"},
		{name: "small writes accumulate", limit: 8, writes: []string{"ab", "cd"}, want: "abcd"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buffer := &stdioTailBuffer{limit: tc.limit}
			for _, write := range tc.writes {
				n, err := buffer.Write([]byte(write))
				if err != nil || n != len(write) {
					t.Fatalf("Write(%q) = %d, %v", write, n, err)
				}
			}
			if got := buffer.String(); got != tc.want {
				t.Fatalf("buffer = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestSendStdioRejectsToolBeforeLaunch verifies that an unusable tool schema
// fails the stdio call before any session resolution or process launch.
func TestSendStdioRejectsToolBeforeLaunch(t *testing.T) {
	client := NewClient(SenderFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		t.Error("HTTP sender must not be called for a stdio request")
		return HTTPResponse{}, errors.New("unexpected call")
	}))
	t.Cleanup(func() { _ = client.Close() })
	req := runtimeRequest("", methodToolsCall)
	req.Transport = TransportStdio
	req.Stdio = &StdioConfig{SessionID: "session", Command: "some-command"}
	req.MCPName = "demo"
	req.MCPInputSchema = `{"type":"object","properties":{"a":{"type":"string","x-mcp-header":"Bad Header"}}}`
	if _, err := client.Call(t.Context(), req); err == nil || !strings.Contains(err.Error(), "this tool cannot be called") {
		t.Fatalf("error = %v", err)
	}
}

// TestStdioTransportNotificationRoundTripViaHelperProcess drives a real helper
// child through startStdioTransport and proves a notification is written and
// processed, reusing the existing helper-process fixtures.
func TestStdioTransportNotificationRoundTripViaHelperProcess(t *testing.T) {
	root := t.TempDir()
	logPath := filepath.Join(root, "events.jsonl")
	req := stdioTestRequest(t, root, methodToolsList)
	req.Stdio.Env[stdioHelperLogEnv] = logPath
	session := workspace.Session{ID: "session", Project: workspace.Project{RealPath: root}}

	transport, err := startStdioTransport(t.Context(), req, session)
	if err != nil {
		t.Fatalf("startStdioTransport: %v", err)
	}
	response, err := transport.Send(t.Context(), HTTPRequest{Body: `{"jsonrpc":"2.0","method":"notifications/initialized"}`})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if response.StatusCode != 202 {
		t.Fatalf("response = %+v", response)
	}
	waitForStdioHelperEvent(t, logPath, "notifications/initialized")
	if err := transport.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
