package connections

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/zalando/go-keyring"
)

func TestCovAIStoreRejectsBlankIDsBeforeStorage(t *testing.T) {
	store := NewStore()
	if _, err := store.Find(" \t "); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Find error = %v", err)
	}
	if _, err := store.Delete(""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete error = %v", err)
	}
	if _, err := store.MakeDefault(" \n"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MakeDefault error = %v", err)
	}
	if _, err := store.Credential("  "); err == nil || !strings.Contains(err.Error(), "id is required") {
		t.Fatalf("Credential error = %v", err)
	}
}

func TestCovAIStoreReportsClosedStorageAcrossMethods(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(*Store) error
	}{
		{name: "List", call: func(store *Store) error {
			_, err := store.List()
			return err
		}},
		{name: "Find", call: func(store *Store) error {
			_, err := store.Find("connection-id")
			return err
		}},
		{name: "Default", call: func(store *Store) error {
			_, err := store.Default()
			return err
		}},
		{name: "Save", call: func(store *Store) error {
			_, err := store.Save(ConnectionInput{Kind: KindLocal, BaseURL: "http://127.0.0.1:1234/v1"})
			return err
		}},
		{name: "Delete", call: func(store *Store) error {
			_, err := store.Delete("connection-id")
			return err
		}},
		{name: "MakeDefault", call: func(store *Store) error {
			_, err := store.MakeDefault("connection-id")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storage.Close()
			t.Cleanup(storage.Close)
			if err := tc.call(NewStore()); err == nil || !strings.Contains(err.Error(), "reading AI connections") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestCovAIStoreRejectsCorruptPayloadWithoutEcho(t *testing.T) {
	store := openStore(t)
	const canary = "sk-corrupt-payload-canary"
	raw := []byte(`[{"id":"` + canary + `",`)
	if err := storage.Put(Bucket, recordsKey, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := store.List(); err == nil || err.Error() != "saved AI connections are corrupt" || strings.Contains(err.Error(), canary) {
		t.Fatalf("error = %v", err)
	}
}

func TestCovAIStoreSaveNilWritesEmptyArray(t *testing.T) {
	store := openStore(t)
	if err := store.save(nil); err != nil {
		t.Fatal(err)
	}
	raw, err := storage.Get(Bucket, recordsKey)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "[]" {
		t.Fatalf("stored records = %s, want []", raw)
	}
}

func TestCovAIEnsureOneDefaultHealsLegacyRecords(t *testing.T) {
	records := []record{{ID: "first", Default: true}, {ID: "second", Default: true}, {ID: "third"}}
	ensureOneDefault(records)
	if !records[0].Default || records[1].Default || records[2].Default {
		t.Fatalf("duplicate defaults were not healed: %+v", records)
	}

	records = []record{{ID: "first"}, {ID: "second"}}
	ensureOneDefault(records)
	if !records[0].Default || records[1].Default {
		t.Fatalf("missing default was not promoted: %+v", records)
	}
	ensureOneDefault(nil)
}

func TestCovAIStoreFindMissingAndDefaultLegacyFallback(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	if _, err := store.Find("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Find error = %v", err)
	}
	legacy := []byte(`[
		{"id":"first","kind":"local","baseUrl":"http://127.0.0.1:1234/v1"},
		{"id":"second","kind":"local","baseUrl":"http://127.0.0.1:5678/v1"}
	]`)
	if err := storage.Put(Bucket, recordsKey, legacy); err != nil {
		t.Fatal(err)
	}
	definition, err := store.Default()
	if err != nil || definition.ID != "first" {
		t.Fatalf("Default = %+v, %v", definition, err)
	}
	found, err := store.Find("second")
	if err != nil || found.ID != "second" || found.Label != "Local model" || found.HasKey {
		t.Fatalf("Find = %+v, %v", found, err)
	}
}

func TestCovAICredentialReturnsKeyringFailure(t *testing.T) {
	fakeKeyring(t)
	readErr := errors.New("keyring unavailable")
	previousGet := keyGet
	keyGet = func(service, user string) (string, error) {
		if service != keyringService || user != "connection-id" {
			t.Errorf("keyGet arguments = %q, %q", service, user)
		}
		return "", readErr
	}
	t.Cleanup(func() { keyGet = previousGet })

	if _, err := NewStore().Credential(" connection-id "); !errors.Is(err, readErr) {
		t.Fatalf("Credential error = %v", err)
	}
}

func TestCovAISaveRedactsPreviousKeyringReadFailure(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	const newKey = "sk-new-key-canary"
	const previousKey = "sk-previous-key-canary"
	previousGet, previousSet := keyGet, keySet
	keyGet = func(_, _ string) (string, error) {
		return previousKey, fmt.Errorf("keyring read rejected %s", newKey)
	}
	setCalled := false
	keySet = func(service, user, value string) error {
		setCalled = true
		return previousSet(service, user, value)
	}
	t.Cleanup(func() { keyGet, keySet = previousGet, previousSet })

	_, err := store.Save(ConnectionInput{Kind: KindOpenAI, Key: newKey})
	if err == nil || !strings.Contains(err.Error(), "OS keyring is unavailable") || !strings.Contains(err.Error(), "[your key]") {
		t.Fatalf("error = %v", err)
	}
	if strings.Contains(err.Error(), newKey) || strings.Contains(err.Error(), previousKey) {
		t.Fatalf("error leaked credential material: %v", err)
	}
	if setCalled {
		t.Fatal("key was written after the previous-key read failed")
	}
	if list, listErr := store.List(); listErr != nil || len(list) != 0 {
		t.Fatalf("failed save persisted records: %+v, %v", list, listErr)
	}
}

func TestCovAISaveRollsBackCredentialWhenMetadataWriteFails(t *testing.T) {
	keys := fakeKeyring(t)
	store := openStore(t)
	const key = "sk-rollback-canary"
	previousSet, previousDelete := keySet, keyDelete
	deleted := false
	// Close storage in the keyring seam so the metadata write fails after the credential write.
	keySet = func(service, user, value string) error {
		storage.Close()
		return previousSet(service, user, value)
	}
	keyDelete = func(service, user string) error {
		deleted = true
		return previousDelete(service, user)
	}
	t.Cleanup(func() { keySet, keyDelete = previousSet, previousDelete })

	_, err := store.Save(ConnectionInput{Kind: KindCompatible, BaseURL: "https://provider.test/v1", Key: key})
	if err == nil || !strings.Contains(err.Error(), "saving AI connections") || strings.Contains(err.Error(), key) {
		t.Fatalf("error = %v", err)
	}
	if !deleted || len(keys) != 0 {
		t.Fatalf("new credential was not rolled back: deleted %v, keys %+v", deleted, keys)
	}
}

func TestCovAIRestoreCredentialBranchesAndRedactionNil(t *testing.T) {
	fakeKeyring(t)
	previousSet, previousDelete := keySet, keyDelete
	var restoredValue string
	var deletedID string
	keySet = func(_, _, value string) error {
		restoredValue = value
		return errors.New("best-effort restore failure")
	}
	keyDelete = func(_, user string) error {
		deletedID = user
		return nil
	}
	t.Cleanup(func() { keySet, keyDelete = previousSet, previousDelete })

	restoreCredential("connection-id", "old-key", nil)
	if restoredValue != "old-key" || deletedID != "" {
		t.Fatalf("previous key restore = %q, delete %q", restoredValue, deletedID)
	}
	restoredValue = ""
	restoreCredential("connection-id", "unread-key", keyring.ErrNotFound)
	if restoredValue != "" || deletedID != "connection-id" {
		t.Fatalf("new key rollback = %q, delete %q", restoredValue, deletedID)
	}
	if err := redactConnectionError(nil, "secret"); err != nil {
		t.Fatalf("nil error became %v", err)
	}
	if err := redactConnectionError(errors.New("bad secret"), "secret"); err == nil || err.Error() != "bad [your key]" {
		t.Fatalf("redaction error = %v", err)
	}
}

func TestCovAIDeleteKeyringErrorsPreserveRecordAndRedact(t *testing.T) {
	t.Run("existing credential", func(t *testing.T) {
		fakeKeyring(t)
		store := openStore(t)
		const key = "sk-delete-error-canary"
		saved, err := store.Save(ConnectionInput{Kind: KindOpenAI, Key: key})
		if err != nil {
			t.Fatal(err)
		}
		id := saved[0].ID
		previousDelete := keyDelete
		keyDelete = func(_, _ string) error {
			return fmt.Errorf("keyring delete rejected %s", key)
		}
		t.Cleanup(func() { keyDelete = previousDelete })

		_, err = store.Delete(id)
		if err == nil || !strings.Contains(err.Error(), "[your key]") || strings.Contains(err.Error(), key) {
			t.Fatalf("error = %v", err)
		}
		if _, findErr := store.Find(id); findErr != nil {
			t.Fatalf("record was removed after keyring failure: %v", findErr)
		}
	})

	t.Run("missing credential", func(t *testing.T) {
		fakeKeyring(t)
		store := openStore(t)
		saved, err := store.Save(ConnectionInput{Kind: KindLocal, BaseURL: "http://127.0.0.1:1234/v1"})
		if err != nil {
			t.Fatal(err)
		}
		id := saved[0].ID
		previousDelete := keyDelete
		keyDelete = func(_, _ string) error { return errors.New("keyring delete failed") }
		t.Cleanup(func() { keyDelete = previousDelete })

		_, err = store.Delete(id)
		if err == nil || err.Error() != "removing the API key from the OS keyring failed" {
			t.Fatalf("error = %v", err)
		}
		if _, findErr := store.Find(id); findErr != nil {
			t.Fatalf("record was removed after keyring failure: %v", findErr)
		}
	})
}

func TestCovAIDeleteReportsMetadataWriteFailure(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	saved, err := store.Save(ConnectionInput{Kind: KindLocal, BaseURL: "http://127.0.0.1:1234/v1"})
	if err != nil {
		t.Fatal(err)
	}
	previousDelete := keyDelete
	keyDelete = func(_, _ string) error {
		storage.Close()
		return nil
	}
	t.Cleanup(func() { keyDelete = previousDelete })

	if _, err := store.Delete(saved[0].ID); err == nil || !strings.Contains(err.Error(), "saving AI connections") {
		t.Fatalf("error = %v", err)
	}
}
