package cookiesync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	bolt "go.etcd.io/bbolt"
)

// nilContext is the nil context the guards under test must reject; a literal nil trips SA1012.
var nilContext context.Context

func TestCancelledContextRejectsEveryStoreOperation(t *testing.T) {
	store, _ := newTestLocalStore(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := store.LoadPreferences(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("LoadPreferences = %v, want context.Canceled", err)
	}
	if err := store.SavePreferences(ctx, Preferences{Enabled: true, Port: 3199}); !errors.Is(err, context.Canceled) {
		t.Errorf("SavePreferences = %v, want context.Canceled", err)
	}
	if _, err := store.LoadToken(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("LoadToken = %v, want context.Canceled", err)
	}
	if err := store.SaveToken(ctx, "token"); !errors.Is(err, context.Canceled) {
		t.Errorf("SaveToken = %v, want context.Canceled", err)
	}
}

func TestNilContextAndEmptyTokenAreHandled(t *testing.T) {
	store, _ := newTestLocalStore(t)
	preferences, err := store.LoadPreferences(nilContext)
	if err != nil || preferences.Enabled || preferences.Port != 0 || len(preferences.Domains) != 0 {
		t.Fatalf("LoadPreferences(nil) = %+v, %v", preferences, err)
	}
	token, err := store.LoadToken(nilContext)
	if err != nil || token != "" {
		t.Fatalf("LoadToken(nil) = %q, %v", token, err)
	}
}

func TestClosedStorageFailsEveryOperation(t *testing.T) {
	store, _ := newTestLocalStore(t)
	storage.Close()
	if _, err := store.LoadPreferences(t.Context()); err == nil {
		t.Error("LoadPreferences succeeded on closed storage")
	}
	if err := store.SavePreferences(t.Context(), Preferences{Enabled: true, Port: 3199}); err == nil {
		t.Error("SavePreferences succeeded on closed storage")
	}
	if _, err := store.LoadToken(t.Context()); err == nil {
		t.Error("LoadToken succeeded on closed storage")
	}
}

func TestCorruptRecordsFailCleanly(t *testing.T) {
	t.Run("canonical record", func(t *testing.T) {
		store, _ := newTestLocalStore(t)
		if err := storage.Put(PreferencesBucket, PreferencesKey, []byte("{not json")); err != nil {
			t.Fatal(err)
		}
		if _, err := store.LoadPreferences(t.Context()); err == nil || !strings.Contains(err.Error(), "decode cookie sync preferences") {
			t.Fatalf("LoadPreferences = %v", err)
		}
		if _, err := store.LoadToken(t.Context()); err == nil {
			t.Fatal("LoadToken succeeded on a corrupt record")
		}
		if err := store.SavePreferences(t.Context(), Preferences{Enabled: true, Port: 3199}); err == nil {
			t.Fatal("SavePreferences succeeded on a corrupt record")
		}
		if err := store.SaveToken(t.Context(), "token"); err == nil {
			t.Fatal("SaveToken succeeded on a corrupt record")
		}
	})
	t.Run("legacy settings envelope", func(t *testing.T) {
		store, _ := newTestLocalStore(t)
		if err := storage.Put(PreferencesBucket, legacySettingsKey, []byte("{not json")); err != nil {
			t.Fatal(err)
		}
		if _, err := store.LoadPreferences(t.Context()); err == nil || !strings.Contains(err.Error(), "decode adOmnia settings") {
			t.Fatalf("LoadPreferences = %v", err)
		}
	})
	t.Run("legacy cookie sync section", func(t *testing.T) {
		store, _ := newTestLocalStore(t)
		if err := storage.Put(PreferencesBucket, legacySettingsKey, []byte(`{"cookieSync":"not-an-object"}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := store.LoadPreferences(t.Context()); err == nil || !strings.Contains(err.Error(), "decode legacy cookie sync preferences") {
			t.Fatalf("LoadPreferences = %v", err)
		}
	})
}

func TestMissingWorkspaceBucketFailsCleanly(t *testing.T) {
	store, _ := newTestLocalStore(t)
	if err := storage.DB().Update(func(tx *bolt.Tx) error {
		return tx.DeleteBucket([]byte(PreferencesBucket))
	}); err != nil {
		t.Fatalf("delete bucket: %v", err)
	}
	if _, err := store.LoadPreferences(t.Context()); err == nil || !strings.Contains(err.Error(), "storage bucket "+PreferencesBucket+" not found") {
		t.Fatalf("LoadPreferences = %v", err)
	}
	if err := store.SaveToken(t.Context(), "token"); err == nil {
		t.Fatal("SaveToken succeeded without the workspace bucket")
	}
}

func TestSavePreferencesValidatesPortAndPendingTokenMigration(t *testing.T) {
	store, _ := newTestLocalStore(t)
	for _, port := range []int{80, 1023, 65536, -1} {
		if err := store.SavePreferences(t.Context(), Preferences{Port: port}); err == nil || !strings.Contains(err.Error(), "out of range") {
			t.Errorf("SavePreferences port %d = %v, want out-of-range error", port, err)
		}
	}
	for _, port := range []int{0, 1024, 65535} {
		if err := store.SavePreferences(t.Context(), Preferences{Port: port}); err != nil {
			t.Errorf("SavePreferences port %d = %v", port, err)
		}
	}
	// A legacy plaintext token must be migrated before preferences can be saved.
	if err := storage.Put(PreferencesBucket, PreferencesKey, []byte(`{"enabled":true,"token":"legacy-plaintext"}`)); err != nil {
		t.Fatal(err)
	}
	if err := store.SavePreferences(t.Context(), Preferences{Enabled: true, Port: 3199}); err == nil || !strings.Contains(err.Error(), "migrate the legacy cookie sync token") {
		t.Fatalf("SavePreferences with legacy token = %v", err)
	}
	if token, err := store.LoadToken(t.Context()); err != nil || token != "legacy-plaintext" {
		t.Fatalf("LoadToken migration = %q, %v", token, err)
	}
	if err := store.SavePreferences(t.Context(), Preferences{Enabled: true, Port: 3199}); err != nil {
		t.Fatalf("SavePreferences after migration = %v", err)
	}
}

func TestLoadTokenMigrationEdges(t *testing.T) {
	t.Run("legacy plaintext migration fails when the vault is unavailable", func(t *testing.T) {
		store, protected := newTestLocalStore(t)
		settings := `{"cookieSync":{"token":"legacy-secret"},"version":16}`
		if err := storage.Put(PreferencesBucket, legacySettingsKey, []byte(settings)); err != nil {
			t.Fatal(err)
		}
		protected.setSealFailure(errors.New("keychain locked"))
		if _, err := store.LoadToken(t.Context()); err == nil || !strings.Contains(err.Error(), "migrate legacy cookie sync token") {
			t.Fatalf("LoadToken = %v", err)
		}
	})
	t.Run("protected token that cannot be opened", func(t *testing.T) {
		store, _ := newTestLocalStore(t)
		raw := []byte(`{"tokenEncrypted":"` + testLocalVaultPrefix + `!!!not-base64!!!"}`)
		if err := storage.Put(PreferencesBucket, PreferencesKey, raw); err != nil {
			t.Fatal(err)
		}
		if _, err := store.LoadToken(t.Context()); err == nil || !strings.Contains(err.Error(), "open cookie sync token") {
			t.Fatalf("LoadToken = %v", err)
		}
	})
	t.Run("protected token opening to empty plaintext", func(t *testing.T) {
		store, protected := newTestLocalStore(t)
		ref, _, err := protected.seal("")
		if err != nil {
			t.Fatal(err)
		}
		raw := []byte(fmt.Sprintf(`{"tokenEncrypted":%q}`, ref))
		if err := storage.Put(PreferencesBucket, PreferencesKey, raw); err != nil {
			t.Fatal(err)
		}
		if _, err := store.LoadToken(t.Context()); err == nil || !strings.Contains(err.Error(), "empty") {
			t.Fatalf("LoadToken = %v", err)
		}
	})
	t.Run("canonical record inherits the legacy settings token", func(t *testing.T) {
		store, _ := newTestLocalStore(t)
		if err := storage.Put(PreferencesBucket, PreferencesKey, []byte(`{"enabled":true,"port":3210}`)); err != nil {
			t.Fatal(err)
		}
		settings := `{"cookieSync":{"token":"legacy-fallback-secret"},"version":16}`
		if err := storage.Put(PreferencesBucket, legacySettingsKey, []byte(settings)); err != nil {
			t.Fatal(err)
		}
		token, err := store.LoadToken(t.Context())
		if err != nil || token != "legacy-fallback-secret" {
			t.Fatalf("LoadToken = %q, %v", token, err)
		}
		canonical, err := storage.Get(PreferencesBucket, PreferencesKey)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(canonical, []byte(token)) || !bytes.Contains(canonical, []byte(`"tokenEncrypted":"vault:`)) {
			t.Fatalf("canonical record is not protected: %s", canonical)
		}
	})
	t.Run("protected legacy token migration fails when the vault is unavailable", func(t *testing.T) {
		store, protected := newTestLocalStore(t)
		ref, _, err := protected.seal("legacy-protected-secret")
		if err != nil {
			t.Fatal(err)
		}
		if err := storage.Put(PreferencesBucket, PreferencesKey, []byte(`{"enabled":true}`)); err != nil {
			t.Fatal(err)
		}
		settings := fmt.Sprintf(`{"cookieSync":{"tokenEncrypted":%q},"version":16}`, ref)
		if err := storage.Put(PreferencesBucket, legacySettingsKey, []byte(settings)); err != nil {
			t.Fatal(err)
		}
		protected.setSealFailure(errors.New("keychain locked"))
		if _, err := store.LoadToken(t.Context()); err == nil || !strings.Contains(err.Error(), "migrate protected cookie sync token") {
			t.Fatalf("LoadToken = %v", err)
		}
	})
}

func TestSaveTokenValidatesInputAndAbortsOnCancellation(t *testing.T) {
	store, protected := newTestLocalStore(t)
	for _, token := range []string{strings.Repeat("x", maxTokenBytes+1), "bad\rtoken", "bad\ntoken", "bad\x00token"} {
		if err := store.SaveToken(t.Context(), token); err == nil || !strings.Contains(err.Error(), "invalid cookie sync token") {
			t.Errorf("SaveToken(%q) = %v, want invalid-token error", token, err)
		}
	}
	if err := store.SaveToken(t.Context(), "  spaced-token  "); err != nil {
		t.Fatalf("SaveToken with surrounding spaces: %v", err)
	}
	if token, err := store.LoadToken(t.Context()); err != nil || token != "spaced-token" {
		t.Fatalf("LoadToken = %q, %v", token, err)
	}
	if err := store.SaveToken(t.Context(), ""); err != nil {
		t.Fatalf("SaveToken clearing the token: %v", err)
	}
	if token, err := store.LoadToken(t.Context()); err != nil || token != "" {
		t.Fatalf("LoadToken after clear = %q, %v", token, err)
	}

	// A vault that cancels the context mid-seal must abort the write before
	// anything reaches storage.
	ctx, cancel := context.WithCancel(t.Context())
	store.seal = func(token string) (string, bool, error) {
		cancel()
		return protected.seal(token)
	}
	if err := store.SaveToken(ctx, "secret-token"); !errors.Is(err, context.Canceled) {
		t.Fatalf("SaveToken during cancellation = %v, want context.Canceled", err)
	}
	if token, err := store.LoadToken(t.Context()); err != nil || token != "" {
		t.Fatalf("token after cancelled save = %q, %v", token, err)
	}
}

func TestLoadPreferencesIgnoresSettingsWithoutCookieSyncSection(t *testing.T) {
	for _, settings := range []string{`{"version":16}`, `{"cookieSync":null,"version":16}`} {
		store, _ := newTestLocalStore(t)
		if err := storage.Put(PreferencesBucket, legacySettingsKey, []byte(settings)); err != nil {
			t.Fatal(err)
		}
		preferences, err := store.LoadPreferences(t.Context())
		if err != nil || preferences.Enabled || preferences.Port != 0 || len(preferences.Domains) != 0 {
			t.Fatalf("LoadPreferences with settings %s = %+v, %v", settings, preferences, err)
		}
	}
}
