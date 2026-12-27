package cookiesync

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

const testLocalVaultPrefix = "vault:local:v1:test-"

type fakeProtectedVault struct {
	mu            sync.Mutex
	key           []byte
	sealErr       error
	plaintextSeal bool
	sealCalls     int
}

func newFakeProtectedVault() *fakeProtectedVault {
	return &fakeProtectedVault{key: bytes.Repeat([]byte{0x42}, 32)}
}

func (v *fakeProtectedVault) seal(plaintext string) (string, bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.sealCalls++
	if v.sealErr != nil {
		return "", false, v.sealErr
	}
	if v.plaintextSeal {
		return plaintext, false, nil
	}
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return "", false, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", false, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", false, err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), []byte(testLocalVaultPrefix))
	return testLocalVaultPrefix + base64.RawStdEncoding.EncodeToString(sealed), false, nil
}

func (v *fakeProtectedVault) open(ref string) (string, error) {
	if !strings.HasPrefix(ref, testLocalVaultPrefix) {
		return "", errors.New("unknown test vault reference")
	}
	data, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(ref, testLocalVaultPrefix))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize()+gcm.Overhead() {
		return "", errors.New("short test vault payload")
	}
	plaintext, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], []byte(testLocalVaultPrefix))
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

func (v *fakeProtectedVault) calls() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.sealCalls
}

func (v *fakeProtectedVault) setSealFailure(err error) {
	v.mu.Lock()
	v.sealErr = err
	v.mu.Unlock()
}

func (v *fakeProtectedVault) setPlaintextSeal(enabled bool) {
	v.mu.Lock()
	v.plaintextSeal = enabled
	v.mu.Unlock()
}

func openLocalStoreTestDB(t *testing.T) {
	t.Helper()
	storage.Close()
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatalf("open test storage: %v", err)
	}
	t.Cleanup(storage.Close)
}

func newTestLocalStore(t *testing.T) (*LocalStore, *fakeProtectedVault) {
	t.Helper()
	openLocalStoreTestDB(t)
	protected := newFakeProtectedVault()
	store := NewLocalStore()
	store.seal = protected.seal
	store.open = protected.open
	return store, protected
}

func TestLocalStoreMigratesLegacyPlaintextAndPreservesSettings(t *testing.T) {
	store, protected := newTestLocalStore(t)
	legacy := `{"version":16,"appearance":{"theme":"dark"},"cookieSync":{"enabled":true,"port":3210,"domains":["example.com"],"token":"legacy-pairing-secret"},"future":{"keep":[1,2,3]}}`
	if err := storage.Put(PreferencesBucket, legacySettingsKey, []byte(legacy)); err != nil {
		t.Fatal(err)
	}
	preferences, err := store.LoadPreferences(t.Context())
	if err != nil {
		t.Fatalf("load legacy preferences: %v", err)
	}
	if !preferences.Enabled || preferences.Port != 3210 || strings.Join(preferences.Domains, ",") != "example.com" {
		t.Fatalf("legacy preferences = %+v", preferences)
	}
	token, err := store.LoadToken(t.Context())
	if err != nil || token != "legacy-pairing-secret" {
		t.Fatalf("migrated token = %q, err = %v", token, err)
	}
	if got := protected.calls(); got != 1 {
		t.Fatalf("legacy migration sealed the token %d times, want once", got)
	}
	canonical, err := storage.Get(PreferencesBucket, PreferencesKey)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(canonical, []byte(token)) || !bytes.Contains(canonical, []byte(`"tokenEncrypted":"vault:`)) {
		t.Fatalf("canonical record is not protected: %s", canonical)
	}
	settings, err := storage.Get(PreferencesBucket, legacySettingsKey)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(settings, []byte(token)) || !bytes.Contains(settings, []byte(`"future":{"keep":[1,2,3]}`)) {
		t.Fatalf("legacy settings were not scrubbed and preserved: %s", settings)
	}
	if !bytes.Contains(settings, []byte(`"appearance":{"theme":"dark"}`)) {
		t.Fatalf("unrelated settings changed: %s", settings)
	}

	reopened := NewLocalStore()
	reopened.seal = protected.seal
	reopened.open = protected.open
	again, err := reopened.LoadToken(t.Context())
	if err != nil || again != token {
		t.Fatalf("protected token after reopen = %q, err = %v", again, err)
	}
	if got := protected.calls(); got != 1 {
		t.Fatalf("protected reload resealed the token %d times", got)
	}
	if err := reopened.SavePreferences(t.Context(), Preferences{Enabled: false, Port: 3211, Domains: []string{"app.example.com"}}); err != nil {
		t.Fatalf("save preferences with protected token: %v", err)
	}
	afterPreferences, err := reopened.LoadToken(t.Context())
	if err != nil || afterPreferences != token {
		t.Fatalf("token changed during preference save: %q, err = %v", afterPreferences, err)
	}
}

func TestLocalStoreMigrationScrubsCaseVariantTokenFields(t *testing.T) {
	store, _ := newTestLocalStore(t)
	settings := `{"cookieSync":{"Enabled":true,"Token":"case-variant-secret"},"version":16}`
	if err := storage.Put(PreferencesBucket, legacySettingsKey, []byte(settings)); err != nil {
		t.Fatal(err)
	}
	token, err := store.LoadToken(t.Context())
	if err != nil || token != "case-variant-secret" {
		t.Fatalf("case-variant legacy token = %q, %v", token, err)
	}
	stored, err := storage.Get(PreferencesBucket, legacySettingsKey)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte(token)) || bytes.Contains(stored, []byte(`"Token"`)) {
		t.Fatalf("case-variant plaintext remained in settings: %s", stored)
	}
}

func TestServiceHydrationMigratesLocalStoreToken(t *testing.T) {
	store, _ := newTestLocalStore(t)
	legacy := `{"enabled":true,"port":3210,"domains":["example.com"],"token":"service-legacy-secret"}`
	settings := `{"cookieSync":` + legacy + `,"version":16}`
	if err := storage.Put(PreferencesBucket, legacySettingsKey, []byte(settings)); err != nil {
		t.Fatal(err)
	}
	service := NewService(Dependencies{Store: store})
	status := service.Status(t.Context())
	if status.Error != "" || !status.Enabled || status.Port != 3210 {
		t.Fatalf("hydrated status = %+v", status)
	}
	if err := service.Close(context.Background()); err != nil {
		t.Fatalf("close service: %v", err)
	}
	canonical, err := storage.Get(PreferencesBucket, PreferencesKey)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(canonical, []byte("service-legacy-secret")) || !bytes.Contains(canonical, []byte(`"tokenEncrypted":"vault:`)) {
		t.Fatalf("service hydration left an unsafe token record: %s", canonical)
	}
}

func TestLocalStoreClosedDatabaseDoesNotSealToken(t *testing.T) {
	store, protected := newTestLocalStore(t)
	storage.Close()
	if err := store.SaveToken(t.Context(), "unused-secret"); err == nil {
		t.Fatal("SaveToken succeeded with closed storage")
	}
	if got := protected.calls(); got != 0 {
		t.Fatalf("closed storage caused %d vault operations", got)
	}
}

func TestLocalStoreNeverFallsBackToPlaintextWhenProtectionFails(t *testing.T) {
	store, protected := newTestLocalStore(t)
	if err := store.SavePreferences(t.Context(), Preferences{Enabled: true, Port: 3199, Domains: []string{"example.com"}}); err != nil {
		t.Fatal(err)
	}
	before, err := storage.Get(PreferencesBucket, PreferencesKey)
	if err != nil {
		t.Fatal(err)
	}
	protected.setSealFailure(errors.New("keychain locked"))
	if err := store.SaveToken(t.Context(), "new-plaintext-secret"); err == nil {
		t.Fatal("SaveToken succeeded while the vault was unavailable")
	}
	after, err := storage.Get(PreferencesBucket, PreferencesKey)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) || bytes.Contains(after, []byte("new-plaintext-secret")) {
		t.Fatalf("failed protection changed storage: before=%s after=%s", before, after)
	}

	protected.setSealFailure(nil)
	protected.setPlaintextSeal(true)
	if err := store.SaveToken(t.Context(), "another-plaintext-secret"); err == nil {
		t.Fatal("SaveToken accepted an unprotected vault result")
	}
	after, err = storage.Get(PreferencesBucket, PreferencesKey)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) || bytes.Contains(after, []byte("another-plaintext-secret")) {
		t.Fatalf("plaintext fallback reached storage: %s", after)
	}
}

func TestLocalStoreRejectsUnknownProtectedFormatInsteadOfPlaintextFallback(t *testing.T) {
	store, _ := newTestLocalStore(t)
	raw := []byte(`{"enabled":true,"tokenEncrypted":"legacy-ciphertext","token":"plaintext-fallback"}`)
	if err := storage.Put(PreferencesBucket, PreferencesKey, raw); err != nil {
		t.Fatal(err)
	}
	if token, err := store.LoadToken(t.Context()); err == nil || token != "" {
		t.Fatalf("LoadToken returned %q, %v for an unknown protected format", token, err)
	}
}

func TestLocalStoreConcurrentPreferencesTokensAndReads(t *testing.T) {
	store, _ := newTestLocalStore(t)
	if err := store.SaveToken(t.Context(), "initial-token"); err != nil {
		t.Fatal(err)
	}
	const workers = 8
	const iterations = 12
	errorsChannel := make(chan error, workers*iterations*3)
	var wait sync.WaitGroup
	for worker := range workers {
		wait.Add(1)
		go func(worker int) {
			defer wait.Done()
			for iteration := range iterations {
				token := fmt.Sprintf("token-%d-%d", worker, iteration)
				if err := store.SaveToken(context.Background(), token); err != nil {
					errorsChannel <- err
				}
				preferences := Preferences{Enabled: true, Port: 3199 + worker, Domains: []string{fmt.Sprintf("d%d.example.com", worker)}}
				if err := store.SavePreferences(context.Background(), preferences); err != nil {
					errorsChannel <- err
				}
				if _, err := store.LoadToken(context.Background()); err != nil {
					errorsChannel <- err
				}
			}
		}(worker)
	}
	wait.Wait()
	close(errorsChannel)
	for err := range errorsChannel {
		t.Errorf("concurrent store operation: %v", err)
	}
	canonical, err := storage.Get(PreferencesBucket, PreferencesKey)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(canonical, []byte(`"tokenEncrypted":"vault:`)) || bytes.Contains(canonical, []byte(`"token":"`)) {
		t.Fatalf("concurrent writes produced an unsafe record: %s", canonical)
	}
}
