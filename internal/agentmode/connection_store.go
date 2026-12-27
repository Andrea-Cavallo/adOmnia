package agentmode

import (
	"context"
	"errors"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

// ConnectionStore is the saved-connection surface needed by SavedConnectionResolver.
// connections.Store implements it without exposing credentials to JSON or history.
type ConnectionStore interface {
	Find(id string) (connections.ConnectionInfo, error)
	Default() (connections.ConnectionInfo, error)
	Credential(id string) (string, error)
}

// SavedConnectionResolver resolves metadata and credentials through ConnectionStore.
type SavedConnectionResolver struct {
	store ConnectionStore
}

// NewSavedConnectionResolver constructs the connections.Store adapter.
func NewSavedConnectionResolver(store ConnectionStore) (*SavedConnectionResolver, error) {
	if store == nil {
		return nil, errors.New("agent connection store is required")
	}
	return &SavedConnectionResolver{store: store}, nil
}

// ResolveConnection selects the named or default connection. Local models do
// not touch the keyring. Raw and trimmed credentials are both retained only in
// the process-local redaction set when trimming changes the value.
func (r *SavedConnectionResolver) ResolveConnection(ctx context.Context, id string) (ProviderConnection, error) {
	if ctx == nil {
		return ProviderConnection{}, errors.New("connection resolution context is required")
	}
	if err := ctx.Err(); err != nil {
		return ProviderConnection{}, err
	}
	var info connections.ConnectionInfo
	var err error
	if strings.TrimSpace(id) == "" {
		info, err = r.store.Default()
	} else {
		info, err = r.store.Find(id)
	}
	if err != nil {
		return ProviderConnection{}, err
	}
	resolved := ProviderConnection{
		ID: info.ID, Kind: info.Kind, Provider: info.Provider, BaseURL: info.BaseURL, Model: info.Model,
	}
	if info.Kind == connections.KindLocal {
		return resolved, nil
	}
	rawCredential, credentialErr := r.store.Credential(info.ID)
	resolved.Credential = strings.TrimSpace(rawCredential)
	if rawCredential != "" {
		resolved.Secrets = []string{rawCredential}
	}
	if credentialErr != nil && !errors.Is(credentialErr, connections.ErrCredentialNotFound) {
		return resolved, credentialErr
	}
	if err := ctx.Err(); err != nil {
		return resolved, err
	}
	return resolved, nil
}
