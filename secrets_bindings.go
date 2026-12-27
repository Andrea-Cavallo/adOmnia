package main

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
	"github.com/Andrea-Cavallo/adOmnia/internal/secretproviders"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

// SecretsService exposes the external secret-manager providers (internal/secrets)
// to the frontend. Provider configs live in
// the local bbolt store, credentials in the OS keyring; see internal/secretproviders.
type SecretsService struct {
	store    *secretproviders.Store
	resolver *secrets.Resolver
}

func NewSecretsService() *SecretsService {
	store := secretproviders.NewStore()
	return &SecretsService{
		store:    store,
		resolver: secrets.NewResolver(store, secrets.SystemEnvironment()),
	}
}

// ConfigureSecretsBrowser connects an interactive Vault OIDC flow to the
// desktop's browser opener. It is standalone so the function value stays out of
// the Wails binding contract; the parent supplies the actual UI opener.
func ConfigureSecretsBrowser(service *SecretsService, open func(string) error) error {
	if service == nil || service.resolver == nil {
		return fmt.Errorf("secrets service is not initialized")
	}
	service.resolver.SetBrowserOpener(open)
	return nil
}

func (s *SecretsService) ListProviders(workspaceID string) (string, error) {
	records, err := s.store.ListRecords(workspaceID)
	if err != nil {
		return "", err
	}
	data, err := jsonutil.Marshal(records)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (s *SecretsService) SaveProvider(workspaceID string, configJSON string) (string, error) {
	var raw map[string]any
	if err := json.Unmarshal([]byte(configJSON), &raw); err != nil {
		return "", fmt.Errorf("invalid provider config JSON: %w", err)
	}
	config, err := s.store.SaveProvider(workspaceID, raw, nil)
	if err != nil {
		return "", err
	}
	s.resolver.ForgetProvider(secretproviders.NormalizeWorkspace(workspaceID), config.ID)
	records, err := s.store.ListRecords(workspaceID)
	if err != nil {
		return "", err
	}
	for _, record := range records {
		if record.ID == config.ID {
			data, err := jsonutil.Marshal(record)
			if err != nil {
				return "", err
			}
			return string(data), nil
		}
	}
	return "", fmt.Errorf("provider %q saved but not listed", config.ID)
}

func (s *SecretsService) DeleteProvider(workspaceID, providerID string) error {
	if err := s.store.DeleteProvider(workspaceID, providerID); err != nil {
		return err
	}
	s.resolver.ForgetProvider(secretproviders.NormalizeWorkspace(workspaceID), providerID)
	return nil
}

func (s *SecretsService) SetProviderTrusted(workspaceID, providerID string, trusted bool) error {
	if err := s.store.SetTrusted(workspaceID, providerID, trusted); err != nil {
		return err
	}
	s.resolver.ForgetProvider(secretproviders.NormalizeWorkspace(workspaceID), providerID)
	return nil
}

func (s *SecretsService) SetProviderCredential(workspaceID, providerID, name, value string) error {
	if err := s.store.SetCredential(workspaceID, providerID, name, value); err != nil {
		return err
	}
	s.resolver.ForgetProvider(secretproviders.NormalizeWorkspace(workspaceID), providerID)
	return nil
}

func (s *SecretsService) RemoveProviderCredential(workspaceID, providerID, name string) error {
	if err := s.store.RemoveCredential(workspaceID, providerID, name); err != nil {
		return err
	}
	s.resolver.ForgetProvider(secretproviders.NormalizeWorkspace(workspaceID), providerID)
	return nil
}

func (s *SecretsService) CheckProvider(workspaceID, providerID string) (string, error) {
	status, err := s.resolver.Check(context.Background(), secretproviders.NormalizeWorkspace(workspaceID), providerID)
	if err != nil {
		return "", err
	}
	data, err := jsonutil.Marshal(status)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// ConnectProvider performs the portable KeePassXC association flow and saves
// the returned ID and key as one credential transaction. Other provider types
// return the resolver's unsupported-connection error.
func (s *SecretsService) ConnectProvider(workspaceID, providerID string) (string, error) {
	workspaceID = secretproviders.NormalizeWorkspace(workspaceID)
	credentials, err := s.resolver.Associate(context.Background(), workspaceID, providerID)
	if err != nil {
		return "", err
	}
	associationID := strings.TrimSpace(credentials["associationId"])
	associationKey := strings.TrimSpace(credentials["associationKey"])
	if associationID == "" || associationKey == "" {
		return "", fmt.Errorf("KeePassXC returned an incomplete association")
	}
	if err := s.store.SetCredentials(workspaceID, providerID, map[string]string{
		"associationId":  associationID,
		"associationKey": associationKey,
	}); err != nil {
		return "", err
	}
	s.resolver.ForgetProvider(workspaceID, providerID)
	data, err := jsonutil.Marshal(secrets.Status{Detail: "Connected to KeePassXC as " + associationID})
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (s *SecretsService) ResolveSecretValue(workspaceID, providerID, path, field, version string) (string, error) {
	ref := secrets.Ref{Provider: providerID, Path: path, Field: field, Version: version}
	return s.resolver.Value(context.Background(), secretproviders.NormalizeWorkspace(workspaceID), ref)
}

func (s *SecretsService) ResolveSecretMarkers(workspaceID, text string) (string, error) {
	workspaces, err := s.markerWorkspaces(workspaceID)
	if err != nil {
		return "", err
	}
	return secretproviders.ResolveTextMarkers(context.Background(), s.resolver, workspaces, text)
}

func (s *SecretsService) markerWorkspaces(workspaceID string) ([]string, error) {
	workspaces, err := s.store.Workspaces()
	if err != nil {
		return nil, err
	}
	return append(workspaces, secretproviders.NormalizeWorkspace(workspaceID)), nil
}

func (s *SecretsService) ClearSecretsCache() int {
	count := s.resolver.ClearCache()
	s.store.ClearPassworkSessions()
	return count
}

// ResolvePayloadMarkers is wired into App.ExecuteHTTP: it resolves
// {{adomniaRef:...}} markers in the outgoing request payload across all
// workspaces that have providers.
func (s *SecretsService) ResolvePayloadMarkers(payloadJSON string) (string, error) {
	workspaces, err := s.markerWorkspaces("default")
	if err != nil {
		return "", err
	}
	return secretproviders.ResolvePayloadMarkers(context.Background(), s.resolver, workspaces, payloadJSON)
}

// ResolveBatchPayloadMarkers resolves either ExecuteHTTPBatch wire shape. The
// parent batch executor must return SECRET_RESOLVE_ERR without sending on error.
func (s *SecretsService) ResolveBatchPayloadMarkers(batchJSON string) (string, error) {
	workspaces, err := s.markerWorkspaces("default")
	if err != nil {
		return "", err
	}
	return secretproviders.ResolveBatchPayloadMarkers(context.Background(), s.resolver, workspaces, batchJSON)
}

// ResolveHeadlessBatchMarkers adapts a structured batch to the same resolver.
func ResolveHeadlessBatchMarkers(ctx context.Context, service *SecretsService, workspaceID string, batch *httpexec.BatchRequest) error {
	workspaces, err := service.markerWorkspaces(workspaceID)
	if err != nil {
		return err
	}
	return secretproviders.ResolveBatchMarkers(ctx, service.resolver, workspaces, batch)
}

// ResolveHeadlessRequestMarkers adapts the service to headless.MarkerHooks.
// It is a standalone function so context and function values do not become part
// of the Wails binding surface.
func ResolveHeadlessRequestMarkers(ctx context.Context, service *SecretsService, workspaceID string, req *requestcontract.Request, vars map[string]string) error {
	workspaces, err := service.markerWorkspaces(workspaceID)
	if err != nil {
		return err
	}
	return secretproviders.ResolveRequestMarkers(ctx, service.resolver, workspaces, req, vars)
}

// ResolveHeadlessPayloadMarkers adapts the service to payload-level batch and
// headless hooks without serializing secrets into an intermediate JSON string.
func ResolveHeadlessPayloadMarkers(ctx context.Context, service *SecretsService, workspaceID string, payload *httpexec.HTTPExecRequest) error {
	workspaces, err := service.markerWorkspaces(workspaceID)
	if err != nil {
		return err
	}
	return secretproviders.ResolveHTTPRequestMarkers(ctx, service.resolver, workspaces, payload)
}
