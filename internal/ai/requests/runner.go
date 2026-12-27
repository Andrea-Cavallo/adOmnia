package requests

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

// Runner runs saved AI requests against saved connections, non-streaming. It
// holds no mutable call state and starts no goroutines: the caller's context
// owns each call.
type Runner struct {
	connections   *connections.Store
	client        *http.Client
	credentialFor func(connectionID string) (string, error)
}

// NewCompletionHTTPClient returns the netpolicy-aware client for model
// completion calls. The outer client deadline allows the longest saved request;
// Runner.Complete applies the request's own deadline through its context.
func NewCompletionHTTPClient() *http.Client {
	return netpolicy.Client("ai", maxTimeoutSec*time.Second)
}

// NewRunner returns a ready Runner. store selects the connection and supplies
// its server-side credential accessor. A nil client selects the completion
// client, never the short catalog client; tests can inject a local client.
func NewRunner(store *connections.Store, client *http.Client) *Runner {
	if client == nil {
		client = NewCompletionHTTPClient()
	}
	runner := &Runner{connections: store, client: client}
	if store != nil {
		runner.credentialFor = store.Credential
	}
	return runner
}

// Complete runs one saved request and redacts the connection key and environment
// secrets from the completion and from any error. The error chain is
// intentionally flattened so an unredacted cause cannot be unwrapped by a caller.
func (r *Runner) Complete(ctx context.Context, req SavedRequest, env ResolutionScope) (Completion, error) {
	completion, secrets, err := r.complete(ctx, req, env)
	if err != nil {
		return Completion{}, errors.New(redactText(err.Error(), secrets))
	}
	return redactCompletion(completion, secrets), nil
}

// complete runs the request and returns the secret values gathered along the
// way (environment secrets first, the connection key once retrieved) so Complete
// can redact every exit path.
func (r *Runner) complete(ctx context.Context, req SavedRequest, env ResolutionScope) (Completion, []string, error) {
	secrets := secretValues(env)
	if ctx == nil {
		return Completion{}, secrets, errors.New("completion context is required")
	}
	if err := validateSupported(req); err != nil {
		return Completion{}, secrets, err
	}
	if message := lengthError(req); message != "" {
		return Completion{}, secrets, errors.New(message)
	}
	resolved, err := resolveTemplates(req, env)
	if err != nil {
		return Completion{}, secrets, err
	}
	if message := lengthError(resolved); message != "" {
		return Completion{}, secrets, errors.New(message)
	}
	connection, err := r.selectConnection(resolved.ConnectionID)
	if err != nil {
		return Completion{}, secrets, err
	}
	if err := validateConnection(connection); err != nil {
		return Completion{}, secrets, err
	}
	if resolved.Provider != "" && !strings.EqualFold(strings.TrimSpace(resolved.Provider), connection.Provider) {
		return Completion{}, secrets, errors.New("the request provider does not match the selected AI connection")
	}
	normalizedBaseURL, err := connections.NormalizeBaseURL(connection.BaseURL)
	if err != nil {
		return Completion{}, secrets, err
	}
	connection.BaseURL = normalizedBaseURL
	model := strings.TrimSpace(resolved.Model)
	if model == "" {
		model = strings.TrimSpace(connection.Model)
	}
	if model == "" {
		return Completion{}, secrets, errors.New("choose a model for this request or for the selected AI connection")
	}
	key, secrets, err := r.credentialForConnection(connection, secrets)
	if err != nil {
		return Completion{}, secrets, err
	}
	completion, err := r.roundTrip(ctx, resolved, connection, key, model)
	if err != nil {
		return Completion{}, secrets, err
	}
	return completion, secrets, nil
}

// credentialForConnection reads credentials only for runtimes that can use
// them. Local models stay usable when the OS keyring is locked or unavailable.
func (r *Runner) credentialForConnection(connection connections.ConnectionInfo, secrets []string) (string, []string, error) {
	if connection.Kind == connections.KindLocal {
		return "", secrets, nil
	}
	if r.credentialFor == nil {
		return "", secrets, errors.New("AI connection credential accessor is not configured")
	}
	key, err := r.credentialFor(connection.ID)
	rawKey := key
	if rawKey != "" {
		secrets = append(secrets, rawKey)
	}
	key = strings.TrimSpace(key)
	if key != "" && key != rawKey {
		secrets = append(secrets, key)
	}
	if err != nil && !errors.Is(err, connections.ErrCredentialNotFound) {
		return "", secrets, fmt.Errorf("reading the AI connection API key: %w", err)
	}
	if key == "" && connections.NeedsKey(connection.Kind) {
		return "", secrets, errors.New("the selected AI connection has no API key; add it in the connection settings")
	}
	return key, secrets, nil
}

// selectConnection resolves the request's connection: the named one, or the
// default when the request names none.
func (r *Runner) selectConnection(id string) (connections.ConnectionInfo, error) {
	if r.connections == nil {
		return connections.ConnectionInfo{}, errors.New("AI connection store is not configured")
	}
	if strings.TrimSpace(id) == "" {
		return r.connections.Default()
	}
	connection, err := r.connections.Find(id)
	if errors.Is(err, connections.ErrNotFound) {
		return connections.ConnectionInfo{}, errors.New("the AI connection this request uses no longer exists; pick another one in the request or in the connection settings")
	}
	if err != nil {
		return connections.ConnectionInfo{}, err
	}
	return connection, nil
}

func validateConnection(connection connections.ConnectionInfo) error {
	if !connections.IsKnownKind(connection.Kind) {
		return errors.New("the saved AI connection type is not supported")
	}
	switch connection.Provider {
	case connections.ProviderOpenAI, connections.ProviderAnthropic:
		return nil
	default:
		return errors.New("the saved AI connection provider is not supported")
	}
}

// lengthError enforces the preserved size caps before anything is sent.
func lengthError(req SavedRequest) string {
	if utf8.RuneCountInString(req.System) > maxSystemChars {
		return fmt.Sprintf("the system prompt is longer than %d characters; shorten it before sending", maxSystemChars)
	}
	for _, message := range req.Messages {
		if message.Role != "user" {
			continue
		}
		for _, block := range message.Blocks {
			if block.Type == connections.BlockText && utf8.RuneCountInString(block.Text) > maxPromptChars {
				return fmt.Sprintf("a message is longer than %d characters; shorten it before sending", maxPromptChars)
			}
		}
	}
	return ""
}

// roundTrip builds the provider request with the connections codecs, sends it
// under a bounded context timeout and decodes the answer.
func (r *Runner) roundTrip(ctx context.Context, req SavedRequest, connection connections.ConnectionInfo, key, model string) (Completion, error) {
	started := time.Now()
	timeout := timeoutFor(req.TimeoutSec)
	requestContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	httpRequest, err := r.buildHTTPRequest(requestContext, req, connection, key, model)
	if err != nil {
		return Completion{}, err
	}
	client := r.client
	if client == nil {
		client = NewCompletionHTTPClient()
	}
	response, err := client.Do(httpRequest)
	if err != nil {
		switch {
		case errors.Is(requestContext.Err(), context.DeadlineExceeded):
			return Completion{}, fmt.Errorf("the provider did not answer within %s; raise the request timeout", timeout)
		case errors.Is(requestContext.Err(), context.Canceled):
			return Completion{}, errors.New("cancelled")
		default:
			return Completion{}, fmt.Errorf("could not reach %s: %w", httpRequest.URL.Host, err)
		}
	}
	defer func() {
		_ = response.Body.Close() // best-effort close after the bounded response read
	}()
	body, err := io.ReadAll(io.LimitReader(response.Body, responseLimitBytes+1))
	if err != nil {
		return Completion{}, fmt.Errorf("could not read the answer of %s: %w", httpRequest.URL.Host, err)
	}
	if len(body) > responseLimitBytes {
		return Completion{}, errors.New("the provider answer is too large")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Completion{}, statusError(response.StatusCode, body)
	}
	decoded, err := decodeResponse(connection.Provider, body)
	if err != nil {
		return Completion{}, err
	}
	return Completion{
		Blocks:       decoded.Blocks,
		Text:         connections.TextOf(decoded.Blocks),
		Stop:         decoded.Stop,
		RawStop:      decoded.RawStop,
		Model:        decoded.Model,
		Usage:        decoded.Usage,
		HasUsage:     decoded.HasUsage,
		ConnectionID: connection.ID,
		DurationMs:   time.Since(started).Milliseconds(),
	}, nil
}

// buildHTTPRequest assembles the outgoing POST: the codec body for the
// connection's provider, the connection's authentication and attribution
// headers, the request's own headers (auth-owned ones stripped) and the
// codec's extra headers.
func (r *Runner) buildHTTPRequest(ctx context.Context, req SavedRequest, connection connections.ConnectionInfo, key, model string) (*http.Request, error) {
	headers := connections.RequestHeaders(connection.Kind, key)
	for _, header := range req.Headers {
		name := strings.TrimSpace(header.Key)
		if !header.Enabled || name == "" || isConnectionHeader(name) {
			continue
		}
		headers.Set(name, header.Value)
	}
	headers.Set("Content-Type", "application/json")
	codecRequest := connections.Request{
		Model:    model,
		System:   req.System,
		Messages: req.Messages,
		Settings: req.Settings,
		BaseURL:  connection.BaseURL,
		Headers:  headerList(headers),
	}
	codecRequest.Settings.Stream = false
	var (
		body     []byte
		extra    []connections.Header
		endpoint string
		err      error
	)
	switch connection.Provider {
	case connections.ProviderAnthropic:
		endpoint = connections.AnthropicEndpoint(connection.BaseURL)
		body, extra, err = connections.BuildAnthropicRequest(codecRequest, nil)
	case connections.ProviderOpenAI:
		endpoint = connections.OpenAIEndpoint(connection.BaseURL)
		body, extra, err = connections.BuildOpenAIRequest(codecRequest, nil)
	default:
		return nil, errors.New("the saved AI connection provider is not supported")
	}
	if err != nil {
		return nil, fmt.Errorf("building the request: %w", err)
	}
	for _, header := range extra {
		if headers.Get(header.Key) == "" {
			headers.Set(header.Key, header.Value)
		}
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("building the request: %w", err)
	}
	httpRequest.Header = headers
	return httpRequest, nil
}

// headerList flattens an http.Header into the codec's header list so the
// builders see the headers already set and do not duplicate them.
func headerList(headers http.Header) []connections.Header {
	out := make([]connections.Header, 0, len(headers))
	for key, values := range headers {
		for _, value := range values {
			out = append(out, connections.Header{Key: key, Value: value, Enabled: true})
		}
	}
	return out
}

// decodeResponse decodes a 2xx answer with the explicit provider codec.
func decodeResponse(provider string, body []byte) (connections.Response, error) {
	switch provider {
	case connections.ProviderAnthropic:
		return connections.DecodeAnthropicResponse(body)
	case connections.ProviderOpenAI:
		return connections.DecodeOpenAIResponse(body)
	default:
		return connections.Response{}, errors.New("the saved AI connection provider is not supported")
	}
}

// statusError turns a non-2xx answer into an actionable message, carrying the
// provider's own error text when it has one. Complete owns secret redaction.
func statusError(status int, body []byte) error {
	detail := strings.TrimSpace(connections.ErrorMessage(body))
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		if detail != "" {
			return fmt.Errorf("the API key was not accepted: %s", detail)
		}
		return errors.New("the API key was not accepted")
	}
	if detail != "" {
		return fmt.Errorf("the provider answered %d: %s", status, detail)
	}
	return fmt.Errorf("the provider answered %d %s", status, http.StatusText(status))
}

// timeoutFor bounds one completion: the request's timeout when set, the default
// otherwise, never above maxTimeoutSec.
func timeoutFor(seconds int) time.Duration {
	if seconds <= 0 {
		seconds = defaultTimeoutSec
	}
	if seconds > maxTimeoutSec {
		seconds = maxTimeoutSec
	}
	return time.Duration(seconds) * time.Second
}
