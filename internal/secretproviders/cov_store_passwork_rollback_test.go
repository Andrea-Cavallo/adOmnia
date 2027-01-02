package secretproviders

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
	"github.com/zalando/go-keyring"
)

func TestCovStorePassworkDeviceSaveAppendsCredentialNames(t *testing.T) {
	keyring := fakeKeyring(t)
	store := openStore(t)
	config := savePassworkTestProvider(t, store, "https://passwork.example.test")
	previous := secrets.PassworkCredentials{AccessToken: "access-old", RefreshToken: "refresh-old", MasterKey: "master"}
	for name, value := range map[string]string{
		passworkAccessTokenCredential:  previous.AccessToken,
		passworkRefreshTokenCredential: previous.RefreshToken,
		passworkMasterKeyCredential:    previous.MasterKey,
	} {
		keyring[covStoreCredentialMapKey("default", config.ID, name)] = value
	}
	device := store.PassworkDevice("default", config)
	next := covStoreNextPassworkSession(previous)
	if err := device.Save(previous, next); err != nil {
		t.Fatalf("save renewed session: %v", err)
	}
	if got := device.Read(); got != next {
		t.Errorf("renewed credentials = %+v, want %+v", got, next)
	}
	rec, err := store.loadRecord("default", config.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{passworkAccessTokenCredential, passworkRefreshTokenCredential} {
		if !slices.Contains(rec.CredentialNames, name) {
			t.Errorf("credential names %v do not contain %s", rec.CredentialNames, name)
		}
	}
	if got := keyring[covStoreCredentialMapKey("default", config.ID, passworkMasterKeyCredential)]; got != previous.MasterKey {
		t.Errorf("master key changed during token renewal to %q", got)
	}
}

func TestCovStorePassworkDeviceSaveAccessTokenFailure(t *testing.T) {
	keyring := fakeKeyring(t)
	store := openStore(t)
	previous := secrets.PassworkCredentials{AccessToken: "access-old", RefreshToken: "refresh-old", MasterKey: "master"}
	config, device := covStoreNewPassworkSession(t, store, previous)
	next := covStoreNextPassworkSession(previous)
	writeFailure := errors.New("injected access-token write failure")
	baseSet := keySet
	keySet = func(service, user, value string) error {
		if user == credentialUser("default", config.ID, passworkAccessTokenCredential) && value == next.AccessToken {
			return writeFailure
		}
		return baseSet(service, user, value)
	}

	err := device.Save(previous, next)
	if !errors.Is(err, writeFailure) || !strings.Contains(err.Error(), "save renewed Passwork access token") {
		t.Fatalf("Save error = %v, want access-token write failure", err)
	}
	for name, want := range map[string]string{
		passworkAccessTokenCredential:  previous.AccessToken,
		passworkRefreshTokenCredential: previous.RefreshToken,
		passworkMasterKeyCredential:    previous.MasterKey,
	} {
		if got := keyring[covStoreCredentialMapKey("default", config.ID, name)]; got != want {
			t.Errorf("credential %s = %q after failed save, want %q", name, got, want)
		}
	}
	if got := store.PassworkDevice("default", config); got != device {
		t.Error("an access-token failure before mutation invalidated the device cache")
	}
}

func TestCovStorePassworkDeviceSaveRefreshTokenFailureRestoresAccessToken(t *testing.T) {
	keyring := fakeKeyring(t)
	store := openStore(t)
	previous := secrets.PassworkCredentials{AccessToken: "access-old", RefreshToken: "refresh-old", MasterKey: "master"}
	config, device := covStoreNewPassworkSession(t, store, previous)
	next := covStoreNextPassworkSession(previous)
	writeFailure := errors.New("injected refresh-token write failure")
	baseSet := keySet
	keySet = func(service, user, value string) error {
		if user == credentialUser("default", config.ID, passworkRefreshTokenCredential) && value == next.RefreshToken {
			return writeFailure
		}
		return baseSet(service, user, value)
	}

	err := device.Save(previous, next)
	if !errors.Is(err, writeFailure) || !strings.Contains(err.Error(), "save renewed Passwork refresh token") {
		t.Fatalf("Save error = %v, want refresh-token write failure", err)
	}
	if got := keyring[covStoreCredentialMapKey("default", config.ID, passworkAccessTokenCredential)]; got != previous.AccessToken {
		t.Errorf("access token after rollback = %q, want %q", got, previous.AccessToken)
	}
	if got := keyring[covStoreCredentialMapKey("default", config.ID, passworkRefreshTokenCredential)]; got != previous.RefreshToken {
		t.Errorf("refresh token after rollback = %q, want %q", got, previous.RefreshToken)
	}
	if got := store.PassworkDevice("default", config); got != device {
		t.Error("successful rollback invalidated the device cache")
	}
}

func TestCovStorePassworkDeviceSaveRefreshTokenRollbackFailureInvalidatesDevice(t *testing.T) {
	keyring := fakeKeyring(t)
	store := openStore(t)
	previous := secrets.PassworkCredentials{AccessToken: "access-old", RefreshToken: "refresh-old", MasterKey: "master"}
	config, device := covStoreNewPassworkSession(t, store, previous)
	next := covStoreNextPassworkSession(previous)
	writeFailure := errors.New("injected refresh-token write failure")
	rollbackFailure := errors.New("injected access-token rollback failure")
	baseSet := keySet
	keySet = func(service, user, value string) error {
		switch {
		case user == credentialUser("default", config.ID, passworkRefreshTokenCredential) && value == next.RefreshToken:
			return writeFailure
		case user == credentialUser("default", config.ID, passworkAccessTokenCredential) && value == previous.AccessToken:
			return rollbackFailure
		default:
			return baseSet(service, user, value)
		}
	}

	err := device.Save(previous, next)
	if !errors.Is(err, writeFailure) || !errors.Is(err, rollbackFailure) {
		t.Fatalf("Save error = %v, want write and rollback failures", err)
	}
	if got := keyring[covStoreCredentialMapKey("default", config.ID, passworkAccessTokenCredential)]; got != next.AccessToken {
		t.Errorf("access token after failed rollback = %q, want unrestored %q", got, next.AccessToken)
	}
	if got := device.Read(); got != (secrets.PassworkCredentials{}) {
		t.Errorf("device remained usable after rollback failure: %+v", got)
	}
	if got := store.PassworkDevice("default", config); got == device {
		t.Error("rollback failure did not invalidate the exact device entry")
	}
}

func TestCovStoreRestoreCredentialBranches(t *testing.T) {
	t.Run("restore existing value", func(t *testing.T) {
		keyring := fakeKeyring(t)
		store := NewStore()
		key := covStoreCredentialMapKey("default", "provider", "token")
		keyring[key] = "new"
		if err := store.restoreCredential("default", "provider", "token", "old", true); err != nil {
			t.Fatal(err)
		}
		if got := keyring[key]; got != "old" {
			t.Errorf("restored value = %q, want old", got)
		}
	})
	t.Run("restore existing value failure", func(t *testing.T) {
		fakeKeyring(t)
		store := NewStore()
		writeFailure := errors.New("injected restore set failure")
		keySet = func(string, string, string) error { return writeFailure }
		err := store.restoreCredential("default", "provider", "token", "old", true)
		if !errors.Is(err, writeFailure) || !strings.Contains(err.Error(), "restore credential token") {
			t.Fatalf("restore error = %v, want wrapped set failure", err)
		}
	})
	t.Run("delete previous missing value", func(t *testing.T) {
		keyring := fakeKeyring(t)
		store := NewStore()
		key := covStoreCredentialMapKey("default", "provider", "token")
		keyring[key] = "new"
		if err := store.restoreCredential("default", "provider", "token", "", false); err != nil {
			t.Fatal(err)
		}
		if _, ok := keyring[key]; ok {
			t.Error("rollback did not delete a previously missing credential")
		}
	})
	t.Run("ignore delete not found", func(t *testing.T) {
		fakeKeyring(t)
		store := NewStore()
		keyDelete = func(string, string) error { return keyring.ErrNotFound }
		if err := store.restoreCredential("default", "provider", "token", "", false); err != nil {
			t.Fatalf("restore returned keyring.ErrNotFound: %v", err)
		}
	})
	t.Run("delete failure", func(t *testing.T) {
		fakeKeyring(t)
		store := NewStore()
		deleteFailure := errors.New("injected restore delete failure")
		keyDelete = func(string, string) error { return deleteFailure }
		err := store.restoreCredential("default", "provider", "token", "", false)
		if !errors.Is(err, deleteFailure) || !strings.Contains(err.Error(), "restore credential token") {
			t.Fatalf("restore error = %v, want wrapped delete failure", err)
		}
	})
}
