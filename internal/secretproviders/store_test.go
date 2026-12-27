package secretproviders

import (
	"errors"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

// fakeKeyring replaces the OS keyring with an in-memory map for the test.
func fakeKeyring(t *testing.T) map[string]string {
	t.Helper()
	store := map[string]string{}
	prevGet, prevSet, prevDelete := keyGet, keySet, keyDelete
	keyGet = func(service, user string) (string, error) {
		value, ok := store[service+"/"+user]
		if !ok {
			return "", errors.New("not found")
		}
		return value, nil
	}
	keySet = func(service, user, value string) error {
		store[service+"/"+user] = value
		return nil
	}
	keyDelete = func(service, user string) error {
		delete(store, service+"/"+user)
		return nil
	}
	t.Cleanup(func() { keyGet, keySet, keyDelete = prevGet, prevSet, prevDelete })
	return store
}

func openStore(t *testing.T) *Store {
	t.Helper()
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	return NewStore()
}

func TestSaveListAndTrustDefaults(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)

	if _, err := store.SaveProvider("default", map[string]any{"id": "envprod", "type": "env"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveProvider("default", map[string]any{"id": "cmd", "type": "command", "command": []any{"pass", "show"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveProvider("default", map[string]any{"id": "Bad ID", "type": "env"}, nil); err == nil {
		t.Fatal("invalid provider id must be rejected")
	}

	configs, err := store.Providers("default")
	if err != nil {
		t.Fatal(err)
	}
	if len(configs) != 2 {
		t.Fatalf("providers = %d, want 2", len(configs))
	}
	for _, config := range configs {
		wantTrusted := config.Type != secrets.TypeCommand
		if store.Trusted("default", config) != wantTrusted {
			t.Errorf("provider %s trusted = %v, want %v", config.ID, store.Trusted("default", config), wantTrusted)
		}
	}

	records, err := store.ListRecords("default")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("records = %d, want 2", len(records))
	}

	if err := store.SetTrusted("default", "cmd", true); err != nil {
		t.Fatal(err)
	}
	configs, _ = store.Providers("default")
	for _, config := range configs {
		if config.ID == "cmd" && !store.Trusted("default", config) {
			t.Error("command provider must be trusted after SetTrusted")
		}
	}
}

func TestCredentialsLiveInKeyringAndDeleteCleansUp(t *testing.T) {
	keyring := fakeKeyring(t)
	store := openStore(t)

	if _, err := store.SaveProvider("team-a", map[string]any{"id": "vault-prod", "type": "env"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.SetCredential("team-a", "vault-prod", "token", "s3cr3t"); err != nil {
		t.Fatal(err)
	}
	if problem := secrets.CredentialProblem("token", "has spaces"); problem == "" {
		t.Fatal("CredentialProblem must reject spaces")
	}
	if err := store.SetCredential("team-a", "vault-prod", "token", "has spaces"); err == nil {
		t.Fatal("SetCredential must validate values")
	}

	credentials := store.Credentials("team-a", "vault-prod")
	value, ok := credentials("token")
	if !ok || value != "s3cr3t" {
		t.Fatalf("credentials(token) = %q, %v", value, ok)
	}
	if _, ok := credentials("missing"); ok {
		t.Fatal("missing credential must not resolve")
	}
	if len(keyring) != 1 {
		t.Fatalf("keyring entries = %d, want 1", len(keyring))
	}

	workspaces, err := store.Workspaces()
	if err != nil {
		t.Fatal(err)
	}
	if len(workspaces) != 1 || workspaces[0] != "team-a" {
		t.Fatalf("workspaces = %v", workspaces)
	}

	if err := store.DeleteProvider("team-a", "vault-prod"); err != nil {
		t.Fatal(err)
	}
	if len(keyring) != 0 {
		t.Fatal("DeleteProvider must remove the keyring credentials")
	}
	if _, ok := store.Credentials("team-a", "vault-prod")("token"); ok {
		t.Fatal("deleted provider credentials must not resolve")
	}
	records, err := store.ListRecords("team-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Fatalf("records after delete = %d", len(records))
	}
}

func TestRemoveCredential(t *testing.T) {
	keyring := fakeKeyring(t)
	store := openStore(t)
	if _, err := store.SaveProvider("default", map[string]any{"id": "op", "type": "env"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.SetCredential("default", "op", "token", "abc"); err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveCredential("default", "op", "token"); err != nil {
		t.Fatal(err)
	}
	if len(keyring) != 0 {
		t.Fatal("RemoveCredential must delete the keyring entry")
	}
	if _, ok := store.Credentials("default", "op")("token"); ok {
		t.Fatal("removed credential must not resolve")
	}
}

func TestNormalizeWorkspace(t *testing.T) {
	if got := NormalizeWorkspace("  "); got != "default" {
		t.Errorf("empty workspace = %q", got)
	}
	if got := NormalizeWorkspace(" team-b "); got != "team-b" {
		t.Errorf("padded workspace = %q", got)
	}
	if !strings.HasPrefix(recordKey("", "p"), "default/") {
		t.Error("record key must use the normalized workspace")
	}
}
