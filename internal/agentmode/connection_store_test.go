package agentmode

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

type fakeConnectionStore struct {
	info            connections.ConnectionInfo
	credential      string
	credentialErr   error
	findID          string
	credentialID    string
	defaultCalls    int
	credentialCalls int
}

func (s *fakeConnectionStore) Find(id string) (connections.ConnectionInfo, error) {
	s.findID = id
	return s.info, nil
}

func (s *fakeConnectionStore) Default() (connections.ConnectionInfo, error) {
	s.defaultCalls++
	return s.info, nil
}

func (s *fakeConnectionStore) Credential(id string) (string, error) {
	s.credentialCalls++
	s.credentialID = id
	return s.credential, s.credentialErr
}

func TestSavedConnectionResolverSelectsNamedAndDefaultConnections(t *testing.T) {
	store := &fakeConnectionStore{
		info: connections.ConnectionInfo{
			ID: "connection-1", Kind: connections.KindOpenAI, Provider: connections.ProviderOpenAI,
			BaseURL: "https://api.example.com/v1", Model: "model",
		},
		credential: "  secret-value\n",
	}
	resolver, err := NewSavedConnectionResolver(store)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := resolver.ResolveConnection(t.Context(), "connection-1")
	if err != nil {
		t.Fatal(err)
	}
	if store.findID != "connection-1" || store.credentialID != "connection-1" || resolved.Credential != "secret-value" {
		t.Fatalf("named resolution = %+v, store=%+v", resolved, store)
	}
	if len(resolved.Secrets) != 1 || resolved.Secrets[0] != store.credential {
		t.Fatalf("raw credential was not retained for redaction: %+v", resolved.Secrets)
	}
	encoded, err := json.Marshal(resolved)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret-value") {
		t.Fatalf("credential serialized: %s", encoded)
	}
	if _, err := resolver.ResolveConnection(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if store.defaultCalls != 1 {
		t.Fatalf("default calls = %d", store.defaultCalls)
	}
}

func TestSavedConnectionResolverLocalSkipsKeyring(t *testing.T) {
	store := &fakeConnectionStore{
		info:          connections.ConnectionInfo{ID: "local-1", Kind: connections.KindLocal, Provider: connections.ProviderOpenAI},
		credentialErr: errors.New("keyring locked"),
	}
	resolver, err := NewSavedConnectionResolver(store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resolver.ResolveConnection(t.Context(), "local-1"); err != nil {
		t.Fatalf("local resolution: %v", err)
	}
	if store.credentialCalls != 0 {
		t.Fatalf("local keyring calls = %d", store.credentialCalls)
	}
}

func TestSavedConnectionResolverReturnsCredentialForErrorRedaction(t *testing.T) {
	store := &fakeConnectionStore{
		info:       connections.ConnectionInfo{ID: "connection-1", Kind: connections.KindOpenAI, Provider: connections.ProviderOpenAI},
		credential: "raw-secret", credentialErr: errors.New("keyring failed"),
	}
	resolver, err := NewSavedConnectionResolver(store)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := resolver.ResolveConnection(t.Context(), "connection-1")
	if err == nil || resolved.Credential != "raw-secret" || len(resolved.Secrets) != 1 {
		t.Fatalf("credential error result = %+v, %v", resolved, err)
	}
}

func TestSavedConnectionResolverHonorsCancelledContext(t *testing.T) {
	store := &fakeConnectionStore{}
	resolver, err := NewSavedConnectionResolver(store)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := resolver.ResolveConnection(ctx, "connection-1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled resolution = %v", err)
	}
	if store.defaultCalls != 0 || store.findID != "" {
		t.Fatal("store was called after cancellation")
	}
}
