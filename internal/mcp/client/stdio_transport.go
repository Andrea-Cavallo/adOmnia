package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const (
	maxStdoutLineBytes = 16 * 1024 * 1024
	maxStderrBytes     = 64 * 1024
	stdioCloseGrace    = 500 * time.Millisecond
	stdioKillWait      = 2 * time.Second
	stdioWaitDelay     = 2 * time.Second
)

var errStdoutLineTooLong = errors.New("MCP stdout line exceeds the 16 MiB limit")

type stdioPending struct {
	lines []string
	err   error
	done  chan struct{}
}

// stdioTransport owns one child and correlates its newline-delimited JSON-RPC messages.
type stdioTransport struct {
	command *exec.Cmd
	stdin   io.WriteCloser
	stderr  *stdioTailBuffer

	writeMu sync.Mutex
	mu      sync.Mutex
	pending map[string]*stdioPending
	closed  bool
	termErr error

	done      chan struct{}
	closeOnce sync.Once
	closeErr  error
}

func startStdioTransport(ctx context.Context, req HTTPRequest, session workspace.Session) (*stdioTransport, error) {
	if ctx == nil {
		return nil, fmt.Errorf("MCP stdio context is nil")
	}
	if req.Stdio == nil {
		return nil, fmt.Errorf("MCP stdio configuration is required")
	}
	config := *req.Stdio
	if err := validateStdioConfig(&config); err != nil {
		return nil, err
	}
	directory, err := stdioWorkingDirectory(session, &config)
	if err != nil {
		return nil, err
	}
	command := procutil.CommandContext(ctx, config.Command, config.Args...)
	procutil.ConfigureChild(command)
	command.Dir = directory
	command.Env = stdioEnvironment(config.Env)
	command.WaitDelay = stdioWaitDelay
	command.Cancel = func() error { return procutil.KillTree(command) }

	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("open MCP stdio stdin: %w", err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		_ = stdin.Close() // best-effort cleanup after pipe setup fails
		return nil, fmt.Errorf("open MCP stdio stdout: %w", err)
	}
	stderr := &stdioTailBuffer{limit: maxStderrBytes}
	command.Stderr = stderr
	if err := command.Start(); err != nil {
		_ = stdin.Close()  // best-effort cleanup after a failed start
		_ = stdout.Close() // best-effort cleanup after a failed start
		return nil, fmt.Errorf("start MCP stdio process: %w", err)
	}
	transport := &stdioTransport{
		command: command,
		stdin:   stdin,
		stderr:  stderr,
		pending: make(map[string]*stdioPending),
		done:    make(chan struct{}),
	}
	go transport.readLoop(stdout)
	return transport, nil
}

func compactStdioMessage(body string) (envelope, []byte, error) {
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(body)); err != nil {
		return envelope{}, nil, fmt.Errorf("encode MCP stdio message: %w", err)
	}
	var message envelope
	if err := json.Unmarshal(compact.Bytes(), &message); err != nil {
		return envelope{}, nil, fmt.Errorf("decode MCP stdio message: %w", err)
	}
	if message.JSONRPC != "2.0" || message.Method == "" {
		return envelope{}, nil, fmt.Errorf("MCP stdio message is not a JSON-RPC request")
	}
	return message, compact.Bytes(), nil
}

func hasStdoutResponseID(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed != "" && trimmed != "null"
}

// Send writes one request and waits for its correlated response or caller cancellation.
func (t *stdioTransport) Send(ctx context.Context, req HTTPRequest) (response HTTPResponse, err error) {
	if t == nil {
		return HTTPResponse{}, fmt.Errorf("MCP stdio transport is nil")
	}
	secrets := collectRequestSecrets(req, nil)
	defer func() {
		response.Stderr = redactRuntimeMessage(t.stderr.String(), secrets)
		if err != nil {
			err = t.withStderr(redactRuntimeError(err, secrets))
			err = redactRuntimeError(err, secrets)
			if response.Error == "" {
				response.Error = err.Error()
			}
		}
		response.Error = redactRuntimeMessage(response.Error, secrets)
		if response.Headers == nil {
			response.Headers = []KeyValue{}
		}
	}()
	if ctx == nil {
		return HTTPResponse{}, fmt.Errorf("MCP stdio context is nil")
	}
	message, raw, err := compactStdioMessage(req.Body)
	if err != nil {
		return HTTPResponse{}, err
	}
	if !hasStdoutResponseID(message.ID) {
		if err := t.writeLine(raw); err != nil {
			return HTTPResponse{}, err
		}
		return HTTPResponse{StatusCode: 202, Status: "202 Accepted", Headers: []KeyValue{}}, nil
	}
	key, ok := rpcIDKey(message.ID)
	if !ok {
		return HTTPResponse{}, fmt.Errorf("MCP stdio request has an invalid JSON-RPC id")
	}
	pending := &stdioPending{done: make(chan struct{})}
	if err := t.addPending(key, pending); err != nil {
		return HTTPResponse{}, err
	}
	defer t.removePending(key, pending)
	if err := t.writeLine(raw); err != nil {
		return HTTPResponse{}, err
	}
	select {
	case <-pending.done:
		return t.pendingResponse(ctx, pending)
	case <-ctx.Done():
		select {
		case <-pending.done:
			return t.pendingResponse(ctx, pending)
		default:
			return HTTPResponse{}, ctx.Err()
		}
	}
}

func (t *stdioTransport) addPending(key string, pending *stdioPending) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return fmt.Errorf("MCP stdio transport is closed")
	}
	if t.termErr != nil {
		return t.termErr
	}
	if _, exists := t.pending[key]; exists {
		return fmt.Errorf("MCP stdio request id is already in flight")
	}
	t.pending[key] = pending
	return nil
}

func (t *stdioTransport) removePending(key string, pending *stdioPending) {
	t.mu.Lock()
	if t.pending[key] == pending {
		delete(t.pending, key)
	}
	t.mu.Unlock()
}

func (t *stdioTransport) pendingResponse(ctx context.Context, pending *stdioPending) (HTTPResponse, error) {
	if pending.err != nil {
		if ctx.Err() != nil {
			return HTTPResponse{Error: ctx.Err().Error()}, ctx.Err()
		}
		return HTTPResponse{Error: pending.err.Error()}, pending.err
	}
	body := strings.Join(pending.lines, "\n")
	return HTTPResponse{
		StatusCode: 200,
		Status:     "200 OK",
		Headers:    []KeyValue{{Key: "Content-Type", Value: "application/json", Enabled: true}},
		Body:       body,
		Size:       int64(len(body)),
	}, nil
}

func (t *stdioTransport) writeLine(raw []byte) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	t.mu.Lock()
	closed := t.closed
	t.mu.Unlock()
	if closed {
		return fmt.Errorf("MCP stdio transport is closed")
	}
	line := append(raw, '\n')
	written, err := t.stdin.Write(line)
	if err != nil {
		return fmt.Errorf("write MCP stdio stdin: %w", err)
	}
	if written != len(line) {
		return fmt.Errorf("write MCP stdio stdin: %w", io.ErrShortWrite)
	}
	return nil
}

func (t *stdioTransport) readLoop(stdout io.Reader) {
	scanErr := t.scanStdout(stdout)
	// Stdout can never carry another response after this point, so reap the owned tree before Wait.
	_ = procutil.KillTree(t.command)
	waitErr := t.command.Wait()
	terminal := terminalStdioError(scanErr, waitErr)
	t.mu.Lock()
	t.termErr = terminal
	pending := make([]*stdioPending, 0, len(t.pending))
	for key, waiter := range t.pending {
		pending = append(pending, waiter)
		delete(t.pending, key)
	}
	for _, waiter := range pending {
		waiter.err = terminal
		close(waiter.done)
	}
	t.mu.Unlock()
	close(t.done)
}

func (t *stdioTransport) scanStdout(stdout io.Reader) error {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), maxStdoutLineBytes+2)
	for scanner.Scan() {
		if len(scanner.Bytes()) > maxStdoutLineBytes {
			return errStdoutLineTooLong
		}
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		if err := t.route(scanner.Bytes()); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		if strings.Contains(err.Error(), "token too long") {
			return errStdoutLineTooLong
		}
		return err
	}
	return nil
}

func terminalStdioError(scanErr, waitErr error) error {
	if scanErr != nil {
		return fmt.Errorf("read MCP stdio stdout: %w", scanErr)
	}
	if waitErr != nil {
		return fmt.Errorf("MCP stdio server exited: %w", waitErr)
	}
	return fmt.Errorf("MCP stdio server closed stdout")
}

func (t *stdioTransport) route(raw []byte) error {
	var message envelope
	if err := json.Unmarshal(raw, &message); err != nil || message.JSONRPC != "2.0" {
		return nil
	}
	if message.Method != "" {
		if hasStdoutResponseID(message.ID) {
			return t.answerServerRequest(message)
		}
		t.mu.Lock()
		for _, pending := range t.pending {
			pending.lines = append(pending.lines, string(raw))
		}
		t.mu.Unlock()
		return nil
	}
	key, ok := rpcIDKey(message.ID)
	if !ok {
		return nil
	}
	t.mu.Lock()
	pending := t.pending[key]
	if pending != nil {
		pending.lines = append(pending.lines, string(raw))
		delete(t.pending, key)
		close(pending.done)
	}
	t.mu.Unlock()
	return nil
}

func (t *stdioTransport) answerServerRequest(message envelope) error {
	reply := map[string]any{"jsonrpc": "2.0", "id": message.ID}
	if message.Method == "ping" {
		reply["result"] = map[string]any{}
	} else {
		reply["error"] = map[string]any{"code": -32601, "message": "client does not support " + message.Method}
	}
	raw, err := json.Marshal(reply)
	if err != nil {
		return fmt.Errorf("encode MCP server response: %w", err)
	}
	return t.writeLine(raw)
}

func (t *stdioTransport) withStderr(err error) error {
	if err == nil {
		return nil
	}
	if tail := strings.TrimSpace(t.stderr.String()); tail != "" {
		return fmt.Errorf("%w (MCP server stderr: %s)", err, tail)
	}
	return err
}

// Close closes stdin, then kills and reaps the owned process tree if grace expires.
func (t *stdioTransport) Close() error {
	if t == nil {
		return nil
	}
	t.closeOnce.Do(func() {
		t.mu.Lock()
		t.closed = true
		t.mu.Unlock()
		t.writeMu.Lock()
		_ = t.stdin.Close() // Wait and the kill below own any resulting process error.
		t.writeMu.Unlock()
		select {
		case <-t.done:
			return
		case <-time.After(stdioCloseGrace):
		}
		killErr := procutil.KillTree(t.command)
		select {
		case <-t.done:
			// The process exited while tree termination was running, so its error is stale.
		case <-time.After(stdioKillWait):
			if killErr != nil {
				t.closeErr = fmt.Errorf("stop MCP stdio process tree: %w", killErr)
			} else {
				t.closeErr = fmt.Errorf("MCP stdio process did not exit after shutdown")
			}
		}
	})
	return t.closeErr
}

type stdioTailBuffer struct {
	mu    sync.Mutex
	limit int
	data  []byte
}

func (b *stdioTailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(p) >= b.limit {
		b.data = append(b.data[:0], p[len(p)-b.limit:]...)
		return len(p), nil
	}
	if extra := len(b.data) + len(p) - b.limit; extra > 0 {
		copy(b.data, b.data[extra:])
		b.data = b.data[:len(b.data)-extra]
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

func (b *stdioTailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data)
}
