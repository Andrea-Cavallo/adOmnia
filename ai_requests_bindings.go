package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
	"github.com/Andrea-Cavallo/adOmnia/internal/ai/requests"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

// AIRequests exposes saved AI connections and requests through thin Wails
// methods. Complex inputs and outputs use their established JSON shapes; no
// method accepts or returns a credential-bearing DTO.
type AIRequests struct {
	connectionStore *connections.Store
	requestStore    *requests.Store
	runner          *requests.Runner
	catalogClient   *http.Client
	stress          *aiStressRegistry

	// The composition root assigns these before the service is used. Environment
	// values and secrets stay in Go and are resolved for each execution.
	resolveEnvironment requests.ValuesResolver
	resolveSecrets     requests.ValuesResolver
}

// NewAIRequests constructs the saved AI facade with a completion-specific
// netpolicy client. Create one per process and share connectionStore with other
// server consumers; the parent registers the service and wires both resolvers.
func NewAIRequests() *AIRequests {
	connectionStore := connections.NewStore()
	return &AIRequests{
		connectionStore: connectionStore,
		requestStore:    requests.NewStore(),
		runner:          requests.NewRunner(connectionStore, requests.NewCompletionHTTPClient()),
		catalogClient:   connections.NewCatalogHTTPClient(),
		stress:          newAIStressRegistry(),
	}
}

// ListConnections returns credential-free metadata for every saved connection.
func (s *AIRequests) ListConnections() (string, error) {
	records, err := s.connectionStore.List()
	if err != nil {
		return "", err
	}
	return marshalAIResponse(records)
}

// GetConnection returns one credential-free connection by ID.
func (s *AIRequests) GetConnection(id string) (string, error) {
	record, err := s.connectionStore.Find(id)
	if err != nil {
		return "", err
	}
	return marshalAIResponse(record)
}

// SaveConnection creates or updates a connection. The input JSON has a
// write-only key field for the OS keyring; only metadata is ever serialized back.
func (s *AIRequests) SaveConnection(inputJSON string) (string, error) {
	var input connections.ConnectionInput
	if err := json.Unmarshal([]byte(inputJSON), &input); err != nil {
		return "", errors.New("invalid AI connection JSON")
	}
	records, err := s.connectionStore.Save(input)
	if err != nil {
		return "", errors.New(connections.RedactKey(err.Error(), input.Key))
	}
	return marshalAIResponse(records)
}

// DeleteConnection removes a connection and its OS keyring credential.
func (s *AIRequests) DeleteConnection(id string) (string, error) {
	records, err := s.connectionStore.Delete(id)
	if err != nil {
		return "", err
	}
	return marshalAIResponse(records)
}

// SetDefaultConnection makes id the only default connection.
func (s *AIRequests) SetDefaultConnection(id string) (string, error) {
	records, err := s.connectionStore.MakeDefault(id)
	if err != nil {
		return "", err
	}
	return marshalAIResponse(records)
}

// GetDefaultConnection returns the default connection's metadata.
func (s *AIRequests) GetDefaultConnection() (string, error) {
	record, err := s.connectionStore.Default()
	if err != nil {
		return "", err
	}
	return marshalAIResponse(record)
}

// GetConnectionMetadata returns supported kinds, default URLs and limits without
// reading or returning any credential.
func (s *AIRequests) GetConnectionMetadata() (string, error) {
	return marshalAIResponse(connections.SupportedMetadata())
}

// GetConnectionModels returns a connection's model catalog. The credential is
// read through the server-side accessor and is never included in the response.
func (s *AIRequests) GetConnectionModels(id string) (string, error) {
	query, err := s.connectionCatalogQuery(id)
	if err != nil {
		return "", err
	}
	client := s.catalogClient
	if client == nil {
		client = connections.NewCatalogHTTPClient()
	}
	models, err := connections.FetchModels(context.Background(), client, query)
	if err != nil {
		return "", err
	}
	return marshalAIResponse(models)
}

// DiscoverLocalModels probes the well-known local OpenAI-compatible runtimes.
func (s *AIRequests) DiscoverLocalModels() (string, error) {
	client := s.catalogClient
	if client == nil {
		client = connections.NewCatalogHTTPClient()
	}
	discovery := connections.DiscoverLocal(context.Background(), client, connections.DefaultLocalCandidates())
	return marshalAIResponse(discovery)
}

func (s *AIRequests) connectionCatalogQuery(id string) (connections.CatalogQuery, error) {
	connection, err := s.connectionStore.Find(id)
	if err != nil {
		return connections.CatalogQuery{}, err
	}
	query := connections.CatalogQuery{Kind: connection.Kind, BaseURL: connection.BaseURL}
	if connection.Kind == connections.KindLocal {
		return query, nil
	}
	key, err := s.connectionStore.Credential(connection.ID)
	if errors.Is(err, connections.ErrCredentialNotFound) {
		return query, nil
	}
	if err != nil {
		return connections.CatalogQuery{}, errors.New(connections.RedactKey(err.Error(), key))
	}
	query.Key = key
	return query, nil
}

// ListRequests returns every saved AI request.
func (s *AIRequests) ListRequests() (string, error) {
	records, err := s.requestStore.List()
	if err != nil {
		return "", err
	}
	return marshalAIResponse(records)
}

// GetRequest returns one saved AI request by ID.
func (s *AIRequests) GetRequest(id string) (string, error) {
	record, err := s.requestStore.Find(id)
	if err != nil {
		return "", err
	}
	return marshalAIResponse(record)
}

// SaveRequest creates or updates a saved AI request. Unsupported streaming,
// OAuth, HTTP-auth, tool payloads and unknown providers are rejected before persistence.
func (s *AIRequests) SaveRequest(inputJSON string) (string, error) {
	input, err := requests.DecodeSavedRequest([]byte(inputJSON))
	if err != nil {
		return "", err
	}
	records, err := s.requestStore.Save(input)
	if err != nil {
		return "", err
	}
	return marshalAIResponse(records)
}

// DeleteRequest removes one saved AI request.
func (s *AIRequests) DeleteRequest(id string) (string, error) {
	records, err := s.requestStore.Delete(id)
	if err != nil {
		return "", err
	}
	return marshalAIResponse(records)
}

// aiExecutionInput contains identifiers only. Environment and secret values are
// resolved by the parent in Go and never appear in this Wails input shape.
type aiExecutionInput struct {
	RequestID     string `json:"requestId"`
	WorkspaceID   string `json:"workspaceId,omitempty"`
	EnvironmentID string `json:"environmentId,omitempty"`
}

// ExecuteRequest executes a saved request with parent-resolved shared values.
// Resolver errors are deliberately generic because third-party secret stores
// can include credential values in their own error text.
func (s *AIRequests) ExecuteRequest(inputJSON string) (string, error) {
	var input aiExecutionInput
	if err := json.Unmarshal([]byte(inputJSON), &input); err != nil {
		return "", errors.New("invalid AI execution JSON")
	}
	if strings.TrimSpace(input.RequestID) == "" {
		return "", errors.New("enter the saved AI request id")
	}
	record, err := s.requestStore.Find(input.RequestID)
	if err != nil {
		return "", err
	}
	target := requests.ResolutionTarget{WorkspaceID: input.WorkspaceID, EnvironmentID: input.EnvironmentID}
	ctx := context.Background()
	scope, err := s.resolveExecutionScope(ctx, target)
	if err != nil {
		return "", err
	}
	completion, err := s.runner.Complete(ctx, record, scope)
	if err != nil {
		return "", err
	}
	return marshalAIResponse(completion)
}

func (s *AIRequests) resolveExecutionScope(ctx context.Context, target requests.ResolutionTarget) (requests.ResolutionScope, error) {
	var scope requests.ResolutionScope
	if s.resolveEnvironment != nil {
		values, err := s.resolveEnvironment(ctx, target)
		if err != nil {
			return requests.ResolutionScope{}, errors.New("could not resolve shared AI environment values")
		}
		scope.Values = values
	}
	if s.resolveSecrets != nil {
		secrets, err := s.resolveSecrets(ctx, target)
		if err != nil {
			return requests.ResolutionScope{}, errors.New("could not resolve shared AI secret values")
		}
		scope.Secrets = secrets
	}
	return scope, nil
}

func marshalAIResponse(value any) (string, error) {
	encoded, err := jsonutil.Marshal(value)
	if err != nil {
		return "", errors.New("could not encode the AI response")
	}
	return string(encoded), nil
}
