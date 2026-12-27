package agentmode

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

const (
	providerRequestTimeout   = 60 * time.Second
	providerMaxOutputTokens  = 4096
	maxProviderResponseBytes = 8 << 20
)

// ProviderConnection is the resolved form of a saved AI connection. Credential
// and Secrets are excluded from JSON and must never be copied into events,
// history, logs or authorizer payloads.
type ProviderConnection struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Provider   string   `json:"provider"`
	BaseURL    string   `json:"baseUrl"`
	Model      string   `json:"model"`
	Credential string   `json:"-"`
	Secrets    []string `json:"-"`
}

// ProviderDestination contains only the metadata needed to authorize a call.
// Ref is populated from the service turn scope so History can reload the thread.
type ProviderDestination struct {
	Ref                   ThreadRef `json:"ref"`
	ThreadID              string    `json:"chatId"`
	TurnID                string    `json:"turnId"`
	Step                  int       `json:"step"`
	ConnectionID          string    `json:"connectionId"`
	RequestedConnectionID string    `json:"requestedConnectionId,omitempty"`
	Model                 string    `json:"model"`
	BaseURL               string    `json:"baseUrl"`
	Endpoint              string    `json:"endpoint"`
}

// ConnectionResolver resolves a saved connection or the default when id is
// empty. Implementations read stores and keyrings; the provider never does.
// Errors must not contain credential values.
type ConnectionResolver interface {
	ResolveConnection(ctx context.Context, id string) (ProviderConnection, error)
}

// ProviderAuthorizer applies thread host allowlists and project AI policy
// before any credential header or request body is sent. A denial fails closed.
type ProviderAuthorizer interface {
	AuthorizeProvider(ctx context.Context, destination ProviderDestination) error
}

// ProviderConfig wires the real HTTP provider without coupling it to a store.
// Transport is optional; the default applies adOmnia proxy, CA and offline policy.
type ProviderConfig struct {
	Connections ConnectionResolver
	Authorize   ProviderAuthorizer
	Transport   http.RoundTripper
}

// HTTPProvider executes non-streaming completions through adOmnia's existing
// OpenAI and Anthropic codecs. It emits final deltas synchronously and owns no
// streaming goroutines. Close cancels active resolutions and HTTP calls.
type HTTPProvider struct {
	connections ConnectionResolver
	authorize   ProviderAuthorizer
	http        *httpAdapter
	workers     *workerGroup
}

// NewHTTPProvider constructs a provider with explicit resolution and policy.
func NewHTTPProvider(config ProviderConfig) (*HTTPProvider, error) {
	if config.Connections == nil {
		return nil, errors.New("agent connection resolver is required")
	}
	if config.Authorize == nil {
		return nil, errors.New("agent provider authorizer is required")
	}
	return &HTTPProvider{
		connections: config.Connections,
		authorize:   config.Authorize,
		http:        newHTTPAdapter("ai", config.Transport),
		workers:     newWorkerGroup(),
	}, nil
}

// Complete resolves, authorizes and executes one provider step. The returned
// error is redacted with every secret revealed during resolution.
func (p *HTTPProvider) Complete(ctx context.Context, request ProviderRequest, emit DeltaCallback) (response ProviderResponse, err error) {
	redactor := newAdapterRedactor(nil)
	defer func() {
		if err != nil {
			err = redactedAdapterError(redactor, err)
		}
	}()
	if p == nil || p.connections == nil || p.authorize == nil || p.http == nil {
		return ProviderResponse{}, errors.New("agent HTTP provider is not configured")
	}
	callCtx, done, err := p.workers.begin(ctx)
	if err != nil {
		return ProviderResponse{}, err
	}
	defer done()
	callCtx, cancel := context.WithTimeout(callCtx, providerRequestTimeout)
	defer cancel()

	connection, resolveErr := p.connections.ResolveConnection(callCtx, request.ConnectionID)
	redactor = newAdapterRedactor(connectionSecrets(connection))
	if err := redactor.validate(); err != nil {
		return ProviderResponse{}, err
	}
	if resolveErr != nil {
		return ProviderResponse{}, resolveErr
	}
	destination, err := providerDestination(request, connection)
	if err != nil {
		return ProviderResponse{}, err
	}
	destination.Ref = turnScopeFromContext(callCtx)
	if destination.Ref.ThreadID != "" {
		ref, err := prepareRef(destination.Ref)
		if err != nil || ref.ThreadID != request.ThreadID {
			return ProviderResponse{}, errors.New("provider turn scope does not match the request")
		}
		destination.Ref = ref
	}
	if err := p.authorize.AuthorizeProvider(callCtx, destination); err != nil {
		return ProviderResponse{}, fmt.Errorf("provider destination denied: %w", err)
	}
	httpRequest, err := buildProviderHTTPRequest(callCtx, request, connection, destination)
	if err != nil {
		return ProviderResponse{}, err
	}
	httpResponse, err := p.http.roundTrip(callCtx, httpRequest, maxProviderResponseBytes)
	if err != nil {
		return ProviderResponse{}, err
	}
	if httpResponse.Truncated {
		return ProviderResponse{}, errors.New("provider response exceeds the 8 MiB safety limit")
	}
	if httpResponse.Status < 200 || httpResponse.Status >= 300 {
		return ProviderResponse{}, providerStatusError(httpResponse)
	}
	response, err = decodeProviderResponse(connection.Provider, httpResponse.Body)
	if err != nil {
		return ProviderResponse{}, err
	}
	response = redactProviderResponse(response, redactor)
	if emit != nil {
		if err := emitProviderDeltas(emit, response); err != nil {
			return ProviderResponse{}, err
		}
	}
	return response, nil
}

func connectionSecrets(connection ProviderConnection) []string {
	secrets := make([]string, 0, len(connection.Secrets)+1)
	secrets = append(secrets, connection.Secrets...)
	if connection.Credential != "" {
		secrets = append(secrets, connection.Credential)
	}
	return secrets
}

func providerDestination(request ProviderRequest, connection ProviderConnection) (ProviderDestination, error) {
	if _, err := normalizeThreadID(request.ThreadID); err != nil {
		return ProviderDestination{}, errors.New("provider thread id is invalid")
	}
	if _, err := normalizeTurnID(request.TurnID); err != nil {
		return ProviderDestination{}, errors.New("provider turn id is invalid")
	}
	if request.Step < 0 {
		return ProviderDestination{}, errors.New("provider step must not be negative")
	}
	if strings.TrimSpace(connection.ID) == "" {
		return ProviderDestination{}, errors.New("resolved AI connection has no id")
	}
	if request.ConnectionID != "" && request.ConnectionID != connection.ID {
		return ProviderDestination{}, errors.New("resolved AI connection does not match the thread connection")
	}
	if !connections.IsKnownKind(connection.Kind) {
		return ProviderDestination{}, errors.New("resolved AI connection kind is not supported")
	}
	if connection.Provider != connections.ProviderOpenAI && connection.Provider != connections.ProviderAnthropic {
		return ProviderDestination{}, errors.New("resolved AI connection wire provider is not supported")
	}
	if connection.Credential == "" && connections.NeedsKey(connection.Kind) {
		return ProviderDestination{}, errors.New("the selected AI connection has no API key")
	}
	baseURL, err := connections.NormalizeBaseURL(connection.BaseURL)
	if err != nil {
		return ProviderDestination{}, err
	}
	if strings.Contains(baseURL, "{{") {
		return ProviderDestination{}, errors.New("the AI connection base URL is unresolved")
	}
	model := strings.TrimSpace(request.Model)
	if model == "" {
		model = strings.TrimSpace(connection.Model)
	}
	if model == "" {
		return ProviderDestination{}, errors.New("choose a model for the thread or AI connection")
	}
	if len(model) > 256 || strings.ContainsAny(model, "\r\n\t") {
		return ProviderDestination{}, errors.New("provider model name is invalid or too long")
	}
	endpoint := connections.OpenAIEndpoint(baseURL)
	if connection.Provider == connections.ProviderAnthropic {
		endpoint = connections.AnthropicEndpoint(baseURL)
	}
	if err := validateAdapterURL(endpoint); err != nil {
		return ProviderDestination{}, err
	}
	return ProviderDestination{
		ThreadID: request.ThreadID, TurnID: request.TurnID, Step: request.Step,
		ConnectionID: connection.ID, RequestedConnectionID: request.ConnectionID,
		Model: model, BaseURL: baseURL, Endpoint: endpoint,
	}, nil
}

func providerStatusError(response adapterHTTPResponse) error {
	detail := strings.TrimSpace(connections.ErrorMessage(response.Body))
	if detail != "" {
		return fmt.Errorf("provider answered %d: %s", response.Status, truncateText(detail, maxErrorBytes))
	}
	return fmt.Errorf("provider answered %d %s", response.Status, http.StatusText(response.Status))
}

// Close prevents new completions, cancels active work and releases transport resources.
func (p *HTTPProvider) Close() error {
	if p == nil || p.workers == nil {
		return nil
	}
	return p.workers.close(p.http.Close)
}
