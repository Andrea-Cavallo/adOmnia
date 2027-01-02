package secretproviders

import (
	"errors"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

func covStoreSeedPassworkCredentials(t *testing.T, store *Store, workspaceID, providerID string, credentials secrets.PassworkCredentials) {
	t.Helper()
	for _, item := range []struct {
		name  string
		value string
	}{
		{name: passworkAccessTokenCredential, value: credentials.AccessToken},
		{name: passworkRefreshTokenCredential, value: credentials.RefreshToken},
		{name: passworkMasterKeyCredential, value: credentials.MasterKey},
	} {
		if item.value == "" {
			continue
		}
		if err := store.SetCredential(workspaceID, providerID, item.name, item.value); err != nil {
			t.Fatalf("seed Passwork credential %s: %v", item.name, err)
		}
	}
}

func covStoreNewPassworkSession(t *testing.T, store *Store, previous secrets.PassworkCredentials) (secrets.Config, *secrets.PassworkDevice) {
	t.Helper()
	config := savePassworkTestProvider(t, store, "https://passwork.example.test")
	covStoreSeedPassworkCredentials(t, store, "default", config.ID, previous)
	device := store.PassworkDevice("default", config)
	if device == nil {
		t.Fatal("PassworkDevice returned nil for a Passwork provider")
	}
	if got := device.Read(); got != previous {
		t.Fatalf("initial Passwork credentials = %+v, want %+v", got, previous)
	}
	return config, device
}

func covStoreNextPassworkSession(previous secrets.PassworkCredentials) secrets.PassworkCredentials {
	return secrets.PassworkCredentials{
		AccessToken:  "access-new",
		RefreshToken: "refresh-new",
		MasterKey:    previous.MasterKey,
	}
}

func covStoreMutatePassworkRecord(t *testing.T, store *Store, config secrets.Config, mutate func(*record)) {
	t.Helper()
	rec, err := store.loadRecord("default", config.ID)
	if err != nil {
		t.Fatal(err)
	}
	mutate(rec)
	covStoreWriteRecord(t, "default", config.ID, *rec)
}

func TestCovStorePassworkDeviceCacheBindingAndObserve(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	previous := secrets.PassworkCredentials{AccessToken: "access-old", RefreshToken: "refresh-old", MasterKey: "master"}
	config, device := covStoreNewPassworkSession(t, store, previous)

	if got := store.PassworkDevice("default", secrets.Config{ID: "env", Type: secrets.TypeEnv}); got != nil {
		t.Error("PassworkDevice returned a device for a non-Passwork provider")
	}
	if got := store.PassworkDevice("default", secrets.Config{Type: secrets.TypePasswork}); got != nil {
		t.Error("PassworkDevice returned a device with an empty provider id")
	}
	if got := store.PassworkDevice(" default ", config); got != device {
		t.Error("equivalent normalized workspace bindings did not reuse the device")
	}
	if !device.Observe("", nil) {
		t.Error("Observe must report an available access token")
	}

	changed := config
	changed.Address = "https://other.example.test"
	changedDevice := store.PassworkDevice("default", changed)
	if changedDevice == device {
		t.Fatal("a changed config hash reused the old device")
	}
	if got := device.Read(); got != (secrets.PassworkCredentials{}) {
		t.Errorf("stale device read = %+v, want empty credentials", got)
	}
	if got := changedDevice.Read(); got != (secrets.PassworkCredentials{}) {
		t.Errorf("device with an unpersisted binding read = %+v, want empty credentials", got)
	}
	if changedDevice.Observe("", nil) {
		t.Error("Observe must be false when the binding cannot read an access token")
	}

	originalDevice := store.PassworkDevice("default", config)
	if originalDevice == device || originalDevice == changedDevice {
		t.Fatal("restoring the original binding reused a stale cache entry")
	}
	if got := originalDevice.Read(); got != previous {
		t.Errorf("original binding credentials = %+v, want %+v", got, previous)
	}

	var zeroStore Store
	zeroDevice := zeroStore.PassworkDevice("default", config)
	if zeroDevice == nil || zeroStore.PassworkDevice("default", config) != zeroDevice {
		t.Error("a zero-value Store did not initialize and reuse its device cache")
	}
}

func TestCovStorePassworkDeviceReadGuards(t *testing.T) {
	previous := secrets.PassworkCredentials{AccessToken: "access-old", RefreshToken: "refresh-old", MasterKey: "master"}
	tests := []struct {
		name   string
		mutate func(*testing.T, *Store, secrets.Config)
	}{
		{
			name: "corrupt record",
			mutate: func(t *testing.T, store *Store, config secrets.Config) {
				covStoreWriteRawRecord(t, "default", config.ID, []byte("{broken"))
			},
		},
		{
			name: "untrusted record",
			mutate: func(t *testing.T, store *Store, config secrets.Config) {
				covStoreMutatePassworkRecord(t, store, config, func(rec *record) { rec.Trusted = false })
			},
		},
		{
			name: "invalid config",
			mutate: func(t *testing.T, store *Store, config secrets.Config) {
				covStoreMutatePassworkRecord(t, store, config, func(rec *record) {
					rec.Config = map[string]any{"id": "Bad ID", "type": "env"}
				})
			},
		},
		{
			name: "changed config binding",
			mutate: func(t *testing.T, store *Store, config secrets.Config) {
				covStoreMutatePassworkRecord(t, store, config, func(rec *record) {
					rec.Config = map[string]any{
						"id": "passwork", "type": "passwork", "address": "https://other.example.test",
						"auth": map[string]any{"method": "token"},
					}
				})
			},
		},
		{
			name: "keyring read failure",
			mutate: func(t *testing.T, _ *Store, _ secrets.Config) {
				keyGet = func(string, string) (string, error) { return "", errors.New("injected read failure") }
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fakeKeyring(t)
			store := openStore(t)
			config, device := covStoreNewPassworkSession(t, store, previous)
			test.mutate(t, store, config)
			if got := device.Read(); got != (secrets.PassworkCredentials{}) {
				t.Fatalf("guarded device read = %+v, want empty credentials", got)
			}
		})
	}
}

func TestCovStorePassworkDeviceSaveValidationGuards(t *testing.T) {
	basePrevious := secrets.PassworkCredentials{AccessToken: "access-old", RefreshToken: "refresh-old", MasterKey: "master"}
	tests := []struct {
		name   string
		want   string
		change func(*secrets.PassworkCredentials, *secrets.PassworkCredentials)
	}{
		{name: "previous access token missing", want: "complete old and new token pairs", change: func(previous, _ *secrets.PassworkCredentials) {
			previous.AccessToken = ""
		}},
		{name: "previous refresh token missing", want: "complete old and new token pairs", change: func(previous, _ *secrets.PassworkCredentials) {
			previous.RefreshToken = ""
		}},
		{name: "next access token missing", want: "complete old and new token pairs", change: func(_, next *secrets.PassworkCredentials) {
			next.AccessToken = ""
		}},
		{name: "next refresh token missing", want: "complete old and new token pairs", change: func(_, next *secrets.PassworkCredentials) {
			next.RefreshToken = ""
		}},
		{name: "access token did not rotate", want: "invalid token pair", change: func(previous, next *secrets.PassworkCredentials) {
			next.AccessToken = previous.AccessToken
		}},
		{name: "refresh token did not rotate", want: "invalid token pair", change: func(previous, next *secrets.PassworkCredentials) {
			next.RefreshToken = previous.RefreshToken
		}},
		{name: "master key changed", want: "invalid token pair", change: func(_, next *secrets.PassworkCredentials) {
			next.MasterKey = "different-master"
		}},
		{name: "invalid next access token", want: "invalid " + passworkAccessTokenCredential, change: func(_, next *secrets.PassworkCredentials) {
			next.AccessToken = "bad access"
		}},
		{name: "invalid next refresh token", want: "invalid " + passworkRefreshTokenCredential, change: func(_, next *secrets.PassworkCredentials) {
			next.RefreshToken = "bad refresh"
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fakeKeyring(t)
			store := openStore(t)
			_, device := covStoreNewPassworkSession(t, store, basePrevious)
			previous := basePrevious
			next := covStoreNextPassworkSession(basePrevious)
			test.change(&previous, &next)
			err := device.Save(previous, next)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Save error = %v, want text %q", err, test.want)
			}
			if got := device.Read(); got != basePrevious {
				t.Errorf("credentials after rejected renewal = %+v, want %+v", got, basePrevious)
			}
		})
	}
}

func TestCovStorePassworkDeviceSaveRejectsInvalidMasterKey(t *testing.T) {
	keyring := fakeKeyring(t)
	store := openStore(t)
	config := savePassworkTestProvider(t, store, "https://passwork.example.test")
	previous := secrets.PassworkCredentials{AccessToken: "access-old", RefreshToken: "refresh-old", MasterKey: "bad master"}
	for name, value := range map[string]string{
		passworkAccessTokenCredential:  previous.AccessToken,
		passworkRefreshTokenCredential: previous.RefreshToken,
		passworkMasterKeyCredential:    previous.MasterKey,
	} {
		keyring[covStoreCredentialMapKey("default", config.ID, name)] = value
	}
	device := store.PassworkDevice("default", config)
	next := covStoreNextPassworkSession(previous)
	err := device.Save(previous, next)
	if err == nil || !strings.Contains(err.Error(), "invalid "+passworkMasterKeyCredential) {
		t.Fatalf("Save error = %v, want invalid master key", err)
	}
}

func TestCovStorePassworkDeviceSaveStateAndCASGuards(t *testing.T) {
	basePrevious := secrets.PassworkCredentials{AccessToken: "access-old", RefreshToken: "refresh-old", MasterKey: "master"}
	tests := []struct {
		name       string
		want       string
		wantAccess string
		mutate     func(*testing.T, *Store, secrets.Config, map[string]string)
	}{
		{
			name: "stale device", want: "connection changed", wantAccess: "access-old",
			mutate: func(_ *testing.T, store *Store, config secrets.Config, _ map[string]string) {
				store.invalidatePassworkDevice("default", config.ID)
			},
		},
		{
			name: "corrupt record", want: "no longer trusted", wantAccess: "access-old",
			mutate: func(t *testing.T, store *Store, config secrets.Config, _ map[string]string) {
				covStoreWriteRawRecord(t, "default", config.ID, []byte("{broken"))
			},
		},
		{
			name: "untrusted record", want: "no longer trusted", wantAccess: "access-old",
			mutate: func(t *testing.T, store *Store, config secrets.Config, _ map[string]string) {
				covStoreMutatePassworkRecord(t, store, config, func(rec *record) { rec.Trusted = false })
			},
		},
		{
			name: "invalid config", want: "settings changed", wantAccess: "access-old",
			mutate: func(t *testing.T, store *Store, config secrets.Config, _ map[string]string) {
				covStoreMutatePassworkRecord(t, store, config, func(rec *record) {
					rec.Config = map[string]any{"id": "Bad ID", "type": "env"}
				})
			},
		},
		{
			name: "changed config", want: "settings changed", wantAccess: "access-old",
			mutate: func(t *testing.T, store *Store, config secrets.Config, _ map[string]string) {
				covStoreMutatePassworkRecord(t, store, config, func(rec *record) {
					rec.Config = map[string]any{
						"id": "passwork", "type": "passwork", "address": "https://other.example.test",
						"auth": map[string]any{"method": "token"},
					}
				})
			},
		},
		{
			name: "concurrent credential change", want: "credentials changed", wantAccess: "access-concurrent",
			mutate: func(_ *testing.T, _ *Store, config secrets.Config, keyring map[string]string) {
				keyring[covStoreCredentialMapKey("default", config.ID, passworkAccessTokenCredential)] = "access-concurrent"
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			keyring := fakeKeyring(t)
			store := openStore(t)
			config, device := covStoreNewPassworkSession(t, store, basePrevious)
			test.mutate(t, store, config, keyring)
			err := device.Save(basePrevious, covStoreNextPassworkSession(basePrevious))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Save error = %v, want text %q", err, test.want)
			}
			if got := keyring[covStoreCredentialMapKey("default", config.ID, passworkAccessTokenCredential)]; got != test.wantAccess {
				t.Errorf("access token after guarded save = %q, want %q", got, test.wantAccess)
			}
			if got := keyring[covStoreCredentialMapKey("default", config.ID, passworkRefreshTokenCredential)]; got != basePrevious.RefreshToken {
				t.Errorf("refresh token after guarded save = %q, want %q", got, basePrevious.RefreshToken)
			}
		})
	}
}

func TestCovStoreClearPassworkSessionsInvalidatesCachedDevices(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	previous := secrets.PassworkCredentials{AccessToken: "access-old", RefreshToken: "refresh-old"}
	config, device := covStoreNewPassworkSession(t, store, previous)
	store.ClearPassworkSessions()
	if len(store.passworkDevices) != 0 {
		t.Fatalf("device cache length after clear = %d, want 0", len(store.passworkDevices))
	}
	if got := device.Read(); got != (secrets.PassworkCredentials{}) {
		t.Errorf("cleared device read = %+v, want empty credentials", got)
	}
	if got := store.PassworkDevice("default", config); got == device {
		t.Error("ClearPassworkSessions allowed the old device to be reused")
	}
}
