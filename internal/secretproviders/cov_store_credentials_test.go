package secretproviders

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

func covStoreCredentialMapKey(workspaceID, providerID, name string) string {
	return keyringService + "/" + credentialUser(workspaceID, providerID, name)
}

func covStoreSaveEnvProvider(t *testing.T, store *Store, workspaceID, providerID string) {
	t.Helper()
	if _, err := store.SaveProvider(workspaceID, map[string]any{"id": providerID, "type": "env"}, nil); err != nil {
		t.Fatalf("save environment provider: %v", err)
	}
}

func TestCovStoreSetCredentialsSortsWritesAndMaintainsNames(t *testing.T) {
	keyring := fakeKeyring(t)
	store := openStore(t)
	covStoreSaveEnvProvider(t, store, "default", "provider")

	baseSet := keySet
	var writes []string
	keySet = func(service, user, value string) error {
		writes = append(writes, user)
		return baseSet(service, user, value)
	}
	if err := store.SetCredentials("default", "provider", map[string]string{
		"z": "last", "a": "first", "middle": "center",
	}); err != nil {
		t.Fatal(err)
	}
	wantWrites := []string{
		credentialUser("default", "provider", "a"),
		credentialUser("default", "provider", "middle"),
		credentialUser("default", "provider", "z"),
	}
	if !slices.Equal(writes, wantWrites) {
		t.Fatalf("keyring write order = %v, want %v", writes, wantWrites)
	}
	rec, err := store.loadRecord("default", "provider")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rec.CredentialNames, []string{"a", "middle", "z"}) {
		t.Fatalf("credential names = %v, want sorted names", rec.CredentialNames)
	}

	if err := store.SetCredentials("default", "provider", map[string]string{"a": "updated", "new": "value"}); err != nil {
		t.Fatal(err)
	}
	rec, err = store.loadRecord("default", "provider")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rec.CredentialNames, []string{"a", "middle", "z", "new"}) {
		t.Errorf("credential names after update = %v, want existing names plus new", rec.CredentialNames)
	}
	if got := keyring[covStoreCredentialMapKey("default", "provider", "a")]; got != "updated" {
		t.Errorf("updated credential = %q, want updated", got)
	}

	if err := store.RemoveCredential("default", "provider", "middle"); err != nil {
		t.Fatal(err)
	}
	rec, err = store.loadRecord("default", "provider")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rec.CredentialNames, []string{"a", "z", "new"}) {
		t.Errorf("credential names after removal = %v", rec.CredentialNames)
	}
	if _, ok := keyring[covStoreCredentialMapKey("default", "provider", "middle")]; ok {
		t.Error("removed credential remains in the fake keyring")
	}

	writeCount := len(writes)
	if err := store.SetCredentials("default", "provider", map[string]string{"bad": "has spaces"}); err == nil {
		t.Fatal("SetCredentials accepted an invalid value")
	}
	if len(writes) != writeCount {
		t.Error("invalid SetCredentials performed keyring writes")
	}
	if err := store.SetCredentials("default", "provider", map[string]string{}); err != nil {
		t.Fatalf("empty SetCredentials must be a no-op: %v", err)
	}
	if len(writes) != writeCount {
		t.Error("empty SetCredentials performed keyring writes")
	}
}

func TestCovStoreUpdateCredentialNamesFiltersAndDeduplicates(t *testing.T) {
	rec := record{CredentialNames: []string{"keep", "remove", "also"}}
	updates := []credentialUpdate{
		{name: "remove", remove: true},
		{name: "keep", value: "new"},
		{name: "added", value: "one"},
		{name: "added", value: "two"},
		{name: "missing", remove: true},
	}
	updateCredentialNames(&rec, updates)
	if want := []string{"keep", "also", "added"}; !slices.Equal(rec.CredentialNames, want) {
		t.Fatalf("CredentialNames = %v, want %v", rec.CredentialNames, want)
	}
}

func TestCovStoreUpdateCredentialsRollsBackWhenSetFails(t *testing.T) {
	keyring := fakeKeyring(t)
	store := openStore(t)
	covStoreSaveEnvProvider(t, store, "default", "provider")
	if err := store.SetCredentials("default", "provider", map[string]string{
		"a": "old-a", "b": "old-b", "gone": "old-gone",
	}); err != nil {
		t.Fatal(err)
	}

	setFailure := errors.New("injected set failure")
	baseSet := keySet
	var attempts []string
	keySet = func(service, user, value string) error {
		attempts = append(attempts, value)
		if user == credentialUser("default", "provider", "b") && value == "new-b" {
			return setFailure
		}
		return baseSet(service, user, value)
	}
	updates := []credentialUpdate{
		{name: "a", value: "new-a"},
		{name: "b", value: "new-b"},
		{name: "c", value: "new-c"},
	}
	err := store.updateCredentials("default", "provider", updates)
	if !errors.Is(err, setFailure) {
		t.Fatalf("update error = %v, want injected set failure", err)
	}
	if slices.Contains(attempts, "new-c") {
		t.Error("updates after the failed write were attempted")
	}
	for name, want := range map[string]string{"a": "old-a", "b": "old-b", "gone": "old-gone"} {
		if got := keyring[covStoreCredentialMapKey("default", "provider", name)]; got != want {
			t.Errorf("credential %s after rollback = %q, want %q", name, got, want)
		}
	}
	if _, ok := keyring[covStoreCredentialMapKey("default", "provider", "c")]; ok {
		t.Error("unapplied credential c exists after rollback")
	}
	rec, loadErr := store.loadRecord("default", "provider")
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if !slices.Equal(rec.CredentialNames, []string{"a", "b", "gone"}) {
		t.Errorf("credential names changed after rollback: %v", rec.CredentialNames)
	}
}

func TestCovStoreUpdateCredentialsRollsBackWhenDeleteFails(t *testing.T) {
	keyring := fakeKeyring(t)
	store := openStore(t)
	covStoreSaveEnvProvider(t, store, "default", "provider")
	if err := store.SetCredentials("default", "provider", map[string]string{"a": "old-a", "b": "old-b"}); err != nil {
		t.Fatal(err)
	}

	deleteFailure := errors.New("injected delete failure")
	baseDelete := keyDelete
	failDelete := true
	keyDelete = func(service, user string) error {
		if failDelete && user == credentialUser("default", "provider", "b") {
			failDelete = false
			return deleteFailure
		}
		return baseDelete(service, user)
	}
	err := store.updateCredentials("default", "provider", []credentialUpdate{
		{name: "a", value: "new-a"},
		{name: "b", remove: true},
	})
	if !errors.Is(err, deleteFailure) {
		t.Fatalf("update error = %v, want injected delete failure", err)
	}
	for name, want := range map[string]string{"a": "old-a", "b": "old-b"} {
		if got := keyring[covStoreCredentialMapKey("default", "provider", name)]; got != want {
			t.Errorf("credential %s after rollback = %q, want %q", name, got, want)
		}
	}
	rec, loadErr := store.loadRecord("default", "provider")
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if !slices.Equal(rec.CredentialNames, []string{"a", "b"}) {
		t.Errorf("credential names changed after delete rollback: %v", rec.CredentialNames)
	}
}

func TestCovStoreUpdateCredentialsJoinsKeyringFailures(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	covStoreSaveEnvProvider(t, store, "default", "provider")

	setFailure := errors.New("injected set failure")
	deleteFailure := errors.New("injected delete failure")
	keyGet = func(string, string) (string, error) { return "", keyring.ErrNotFound }
	keySet = func(string, string, string) error { return setFailure }
	keyDelete = func(string, string) error { return deleteFailure }

	err := store.SetCredential("default", "provider", "token", "new")
	if !errors.Is(err, setFailure) || !errors.Is(err, deleteFailure) {
		t.Fatalf("update error = %v, want both set and rollback delete failures", err)
	}
	rec, loadErr := store.loadRecord("default", "provider")
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if len(rec.CredentialNames) != 0 {
		t.Errorf("failed update changed credential names: %v", rec.CredentialNames)
	}
}

func TestCovStoreRemoveCredentialIgnoresKeyringNotFound(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	covStoreSaveEnvProvider(t, store, "default", "provider")
	baseDelete := keyDelete
	keyDelete = func(service, user string) error {
		if err := baseDelete(service, user); err != nil {
			return err
		}
		return keyring.ErrNotFound
	}
	if err := store.RemoveCredential("default", "provider", "missing"); err != nil {
		t.Fatalf("RemoveCredential returned keyring.ErrNotFound: %v", err)
	}
}

func TestCovStoreUpdateCredentialsRejectsCorruptProviderRecord(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	covStoreSaveEnvProvider(t, store, "default", "provider")
	covStoreWriteRawRecord(t, "default", "provider", []byte("{broken"))
	writeCalled := false
	keySet = func(string, string, string) error {
		writeCalled = true
		return nil
	}
	err := store.SetCredential("default", "provider", "token", "new")
	if err == nil || !strings.Contains(err.Error(), "record is corrupt") {
		t.Fatalf("SetCredential error = %v, want corrupt-record failure", err)
	}
	if writeCalled {
		t.Error("corrupt provider record allowed a keyring write")
	}
}
