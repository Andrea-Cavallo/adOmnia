package client

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

const (
	// DefaultMaxSessions bounds the number of endpoint entries retained by a Client.
	DefaultMaxSessions = 128
	// DefaultRequestTimeout bounds a call when the request and its context set no deadline.
	DefaultRequestTimeout = 30 * time.Second
)

// ErrClientClosed is returned when a call is started after Client.Close.
var ErrClientClosed = errors.New("MCP client is closed")

// Sender performs one exchange for a prepared MCP request.
// Implementations must honor ctx and must not retain req after Send returns.
// Senders return raw successful payloads for protocol decoding; Client redacts
// them before returning responses to its callers.
type Sender interface {
	Send(ctx context.Context, req HTTPRequest) (HTTPResponse, error)
}

// SenderFunc adapts a function to Sender.
type SenderFunc func(context.Context, HTTPRequest) (HTTPResponse, error)

// Send calls f with the supplied context and request.
func (f SenderFunc) Send(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
	if f == nil {
		return HTTPResponse{}, fmt.Errorf("MCP sender is nil")
	}
	return f(ctx, req)
}

// SessionResolver returns the current Code Studio session for an authorized stdio launch.
type SessionResolver func(sessionID string) (workspace.Session, error)

// ClientOptions configures a Client. Zero values select the defaults.
type ClientOptions struct {
	// MaxSessions is the maximum number of retained endpoint entries.
	MaxSessions int
	// Timeout is the default per-call timeout; HTTPRequest.TimeoutMs overrides it.
	Timeout time.Duration
	// Secrets are additional values masked from returned responses and errors.
	Secrets []string
	// ResolveSession supplies live project trust for stdio. A nil resolver denies process launches.
	ResolveSession SessionResolver
}

type requestCancel struct {
	seq    uint64
	cancel context.CancelFunc
}

// Client owns MCP request IDs, cancellation, and the bounded session registry.
// Construct it with NewClient; its zero value is also ready for use.
type Client struct {
	sender         Sender
	sessions       *SessionRegistry
	timeout        time.Duration
	secrets        []string
	resolveSession SessionResolver

	mu         sync.Mutex
	nextID     int
	requestSeq uint64
	cancels    map[string]requestCancel
	calls      map[uint64]context.CancelFunc
	active     sync.WaitGroup
	closed     bool
	closeOnce  sync.Once
	closeErr   error
}

// NewClient creates an MCP runtime using sender. A nil sender selects HTTPSender.
func NewClient(sender Sender, options ...ClientOptions) *Client {
	opts := ClientOptions{MaxSessions: DefaultMaxSessions, Timeout: DefaultRequestTimeout}
	if len(options) > 0 {
		if options[0].MaxSessions != 0 {
			opts.MaxSessions = options[0].MaxSessions
		}
		if options[0].Timeout != 0 {
			opts.Timeout = options[0].Timeout
		}
		opts.Secrets = append([]string(nil), options[0].Secrets...)
		opts.ResolveSession = options[0].ResolveSession
	}
	if opts.MaxSessions < 0 {
		opts.MaxSessions = DefaultMaxSessions
	}
	if opts.Timeout < 0 {
		opts.Timeout = DefaultRequestTimeout
	}
	if sender == nil {
		sender = NewHTTPSender(nil)
	}
	return &Client{
		sender:         sender,
		sessions:       NewSessionRegistry(opts.MaxSessions),
		timeout:        opts.Timeout,
		secrets:        append([]string(nil), opts.Secrets...),
		resolveSession: opts.ResolveSession,
		nextID:         1,
		cancels:        make(map[string]requestCancel),
		calls:          make(map[uint64]context.CancelFunc),
	}
}

func (c *Client) ensureInitialized() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if c.sender == nil {
		c.sender = NewHTTPSender(nil)
	}
	if c.sessions == nil {
		c.sessions = NewSessionRegistry(DefaultMaxSessions)
	}
	if c.timeout == 0 {
		c.timeout = DefaultRequestTimeout
	}
	if c.nextID == 0 {
		c.nextID = 1
	}
	if c.cancels == nil {
		c.cancels = make(map[string]requestCancel)
	}
	if c.calls == nil {
		c.calls = make(map[uint64]context.CancelFunc)
	}
}

// Send performs a call and returns its portable JSON-compatible response.
// Use Call when the caller also needs a Go error.
func (c *Client) Send(ctx context.Context, req HTTPRequest) MCPResponse {
	response, _ := c.Call(ctx, req)
	return response
}

// Call performs one stateless or session-backed MCP call. JSON-RPC error responses
// are returned in MCPResponse with a nil Go error; local, transport, and handshake
// failures return both a response and an error.
func (c *Client) Call(ctx context.Context, req HTTPRequest) (response MCPResponse, err error) {
	if c == nil {
		err = fmt.Errorf("MCP client is nil")
		response.Error = err.Error()
		return NormalizeMCPResponse(response), err
	}
	c.ensureInitialized()
	state := &callState{secrets: c.requestSecrets(req)}
	finalize := func() {
		if err != nil {
			err = redactRuntimeError(err, state.secrets)
			if response.Error == "" {
				response.Error = err.Error()
			}
		}
		response = NormalizeMCPResponse(response)
		RedactResponse(&response, state.secrets)
	}
	if ctx == nil {
		err = fmt.Errorf("MCP call context is nil")
		finalize()
		return response, err
	}
	timeout, err := c.requestTimeout(req)
	if err != nil {
		finalize()
		return response, err
	}
	callCtx, cancel, seq, err := c.beginCall(ctx, req.RequestID)
	if err != nil {
		finalize()
		return response, err
	}
	defer func() {
		cancel()
		c.endCall(req.RequestID, seq)
	}()
	// Finalize before releasing the active call so Close waits for redaction too.
	defer finalize()
	if timeout > 0 {
		var timeoutCancel context.CancelFunc
		callCtx, timeoutCancel = context.WithTimeout(callCtx, timeout)
		defer timeoutCancel()
	}
	if err := callCtx.Err(); err != nil {
		return response, err
	}
	return c.send(callCtx, req, state)
}

type callState struct {
	secrets []string
}

func cloneSlice[T any](values []T) []T {
	if values == nil {
		return nil
	}
	return append([]T{}, values...)
}

func cloneMCPResponse(response MCPResponse) MCPResponse {
	cloned := response
	cloned.HTTP.Headers = cloneSlice(response.HTTP.Headers)
	cloned.SupportedVersions = cloneSlice(response.SupportedVersions)
	cloned.Capabilities = cloneSlice(response.Capabilities)
	cloned.Content = cloneSlice(response.Content)
	cloned.Tools = cloneSlice(response.Tools)
	cloned.Resources = cloneSlice(response.Resources)
	cloned.Prompts = cloneSlice(response.Prompts)
	cloned.Notifications = cloneSlice(response.Notifications)
	cloned.Warnings = cloneSlice(response.Warnings)
	return cloned
}

func stateSecrets(state *callState) []string {
	if state == nil {
		return nil
	}
	return state.secrets
}

func mergeFlightSecrets(state *callState, flight *handshakeFlight) {
	if state == nil || flight == nil {
		return
	}
	state.secrets = compactStrings(append(state.secrets, flight.secrets...))
	if flight.session != nil && flight.session.id != "" {
		state.secrets = compactStrings(append(state.secrets, flight.session.id))
	}
}

func (c *Client) requestTimeout(req HTTPRequest) (time.Duration, error) {
	if req.TimeoutMs < 0 {
		return 0, fmt.Errorf("MCP timeout must not be negative")
	}
	if req.TimeoutMs == 0 {
		return c.timeout, nil
	}
	const maxDuration = time.Duration(1<<63 - 1)
	if time.Duration(req.TimeoutMs) > maxDuration/time.Millisecond {
		return 0, fmt.Errorf("MCP timeout is too large")
	}
	return time.Duration(req.TimeoutMs) * time.Millisecond, nil
}

func (c *Client) beginCall(parent context.Context, requestID string) (context.Context, context.CancelFunc, uint64, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, nil, 0, ErrClientClosed
	}
	ctx, cancel := context.WithCancel(parent)
	c.active.Add(1)
	c.requestSeq++
	if c.requestSeq == 0 {
		c.requestSeq++
	}
	seq := c.requestSeq
	c.calls[seq] = cancel
	if requestID == "" {
		c.mu.Unlock()
		return ctx, cancel, seq, nil
	}
	previous := c.cancels[requestID].cancel
	c.cancels[requestID] = requestCancel{seq: seq, cancel: cancel}
	c.mu.Unlock()
	if previous != nil {
		previous()
	}
	return ctx, cancel, seq, nil
}

func (c *Client) endCall(requestID string, seq uint64) {
	c.mu.Lock()
	delete(c.calls, seq)
	if requestID != "" && seq != 0 {
		if current, ok := c.cancels[requestID]; ok && current.seq == seq {
			delete(c.cancels, requestID)
		}
	}
	c.mu.Unlock()
	c.active.Done()
}

// Cancel aborts the in-flight call registered with requestID. Unknown IDs are a no-op.
func (c *Client) Cancel(requestID string) {
	if c == nil || requestID == "" {
		return
	}
	c.mu.Lock()
	current, ok := c.cancels[requestID]
	if ok {
		delete(c.cancels, requestID)
	}
	c.mu.Unlock()
	if ok {
		current.cancel()
	}
}

// Close cancels active calls, waits for their owners to exit, and releases idle HTTP connections.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		pending := make([]context.CancelFunc, 0, len(c.calls))
		for _, cancel := range c.calls {
			pending = append(pending, cancel)
		}
		c.calls = make(map[uint64]context.CancelFunc)
		c.cancels = make(map[string]requestCancel)
		sender := c.sender
		sessions := c.sessions
		c.mu.Unlock()
		for _, cancel := range pending {
			cancel()
		}
		c.active.Wait()
		if sessions != nil {
			sessions.Close()
		}
		if closer, ok := sender.(interface{ Close() error }); ok {
			c.closeErr = closer.Close()
		} else if closer, ok := sender.(interface{ CloseIdleConnections() }); ok {
			closer.CloseIdleConnections()
		}
	})
	return c.closeErr
}

// SessionCount returns the number of endpoint entries currently retained.
func (c *Client) SessionCount() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	sessions := c.sessions
	c.mu.Unlock()
	if sessions == nil {
		return 0
	}
	return sessions.Len()
}

func (c *Client) nextRequestID() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.nextID <= 0 {
		c.nextID = 1
	}
	id := c.nextID
	c.nextID++
	return id
}

func (c *Client) roundTrip(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
	c.mu.Lock()
	sender := c.sender
	c.mu.Unlock()
	if sender == nil {
		return HTTPResponse{}, fmt.Errorf("MCP sender is nil")
	}
	response, err := sender.Send(ctx, req)
	if err != nil && response.Error == "" {
		response.Error = err.Error()
	}
	return response, err
}

func (c *Client) requestSecrets(req HTTPRequest) []string {
	return collectRequestSecrets(req, c.secrets)
}

func collectRequestSecrets(req HTTPRequest, configured []string) []string {
	values := append([]string(nil), configured...)
	values = append(values, req.SecretEnvironmentValues...)
	if req.Stdio != nil {
		for name, value := range req.Stdio.Env {
			if isSensitiveHeader(name) {
				values = append(values, value)
			}
		}
	}
	for _, row := range req.Headers {
		if row.Value != "" && isSensitiveHeader(row.Key) {
			values = appendHeaderSecretValues(values, row.Value)
		}
	}
	parsed, parseErr := url.Parse(req.URL)
	if parseErr == nil {
		if parsed.User != nil {
			values = append(values, parsed.User.Username())
			if password, ok := parsed.User.Password(); ok {
				values = append(values, password)
			}
		}
		for key, entries := range parsed.Query() {
			if !isSensitiveHeader(key) {
				continue
			}
			values = append(values, entries...)
		}
	}
	return compactStrings(values)
}

func appendHeaderSecretValues(values []string, text string) []string {
	values = append(values, text)
	fields := strings.Fields(text)
	if len(fields) > 1 {
		values = append(values, fields[len(fields)-1])
	}
	for part := range strings.SplitSeq(text, ";") {
		_, value, ok := strings.Cut(part, "=")
		if ok && strings.TrimSpace(value) != "" {
			values = append(values, strings.TrimSpace(value))
		}
	}
	return values
}

func rememberRequestSecrets(state *callState, req HTTPRequest) {
	if state == nil {
		return
	}
	state.secrets = compactStrings(append(state.secrets, collectRequestSecrets(req, nil)...))
}

func compactStrings(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func isSensitiveHeader(name string) bool {
	lowered := strings.ToLower(strings.TrimSpace(name))
	switch lowered {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "x-auth-token", "mcp-session-id",
		"key", "api_key", "apikey", "access_key", "auth", "credential", "credentials", "signature", "sig":
		return true
	}
	return strings.HasPrefix(lowered, "mcp-param-") ||
		strings.Contains(lowered, "token") ||
		strings.Contains(lowered, "secret") ||
		strings.Contains(lowered, "password")
}

type runtimeRedactedError struct {
	message string
	cause   error
}

func (e *runtimeRedactedError) Error() string { return e.message }
func (e *runtimeRedactedError) Unwrap() error { return e.cause }

func redactRuntimeMessage(text string, secrets []string) string {
	variants := make([]string, 0, len(secrets)*3)
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		variants = append(variants, secret, url.QueryEscape(secret), url.PathEscape(secret))
	}
	return RedactSecrets(text, variants)
}

func redactRuntimeError(err error, secrets []string) error {
	if err == nil {
		return nil
	}
	message := redactRuntimeMessage(err.Error(), secrets)
	if message == err.Error() {
		return err
	}
	return &runtimeRedactedError{message: message, cause: err}
}
