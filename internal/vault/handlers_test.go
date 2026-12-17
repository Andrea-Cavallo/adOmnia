package vault

import (
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/zalando/go-keyring"
)

func serveVault(t *testing.T, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(method, target, strings.NewReader(body)))
	return recorder
}

func decodeVault(t *testing.T, recorder *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not JSON (%d): %q: %v", recorder.Code, recorder.Body.String(), err)
	}
	return out
}

func jsonBody(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// isolateConfigDir points os.UserConfigDir at a fresh directory on every platform.
func isolateConfigDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return configDir
}

func TestVaultHandlersRejectBadRequests(t *testing.T) {
	t.Cleanup(lockVault)
	cases := []struct {
		name   string
		method string
		target string
		body   string
		status int
	}{
		{"unlock GET", http.MethodGet, "/vault/unlock", "", http.StatusMethodNotAllowed},
		{"unlock bad JSON", http.MethodPost, "/vault/unlock", "{", http.StatusBadRequest},
		{"unlock empty passphrase", http.MethodPost, "/vault/unlock", `{"passphrase":""}`, http.StatusBadRequest},
		{"encrypt GET", http.MethodGet, "/vault/encrypt", "", http.StatusMethodNotAllowed},
		{"encrypt bad JSON", http.MethodPost, "/vault/encrypt", "{", http.StatusBadRequest},
		{"encrypt missing passphrase", http.MethodPost, "/vault/encrypt", `{"plaintext":"x"}`, http.StatusBadRequest},
		{"decrypt GET", http.MethodGet, "/vault/decrypt", "", http.StatusMethodNotAllowed},
		{"decrypt bad JSON", http.MethodPost, "/vault/decrypt", "{", http.StatusBadRequest},
		{"decrypt missing ciphertext", http.MethodPost, "/vault/decrypt", `{"passphrase":"p"}`, http.StatusBadRequest},
		{"decrypt locked", http.MethodPost, "/vault/decrypt", `{"ciphertext":"abc"}`, http.StatusLocked},
		{"decrypt bad base64", http.MethodPost, "/vault/decrypt", `{"ciphertext":"!!!","passphrase":"p"}`, http.StatusBadRequest},
		{"export GET", http.MethodGet, "/vault/export", "", http.StatusMethodNotAllowed},
		{"export bad JSON", http.MethodPost, "/vault/export", "{", http.StatusBadRequest},
		{"export empty passphrase", http.MethodPost, "/vault/export", `{}`, http.StatusBadRequest},
		{"import GET", http.MethodGet, "/vault/import", "", http.StatusMethodNotAllowed},
		{"import bad JSON", http.MethodPost, "/vault/import", "{", http.StatusBadRequest},
		{"import bad data", http.MethodPost, "/vault/import", `{"data":"%%%","passphrase":"p"}`, http.StatusBadRequest},
	}
	lockVault()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := serveVault(t, tc.method, tc.target, tc.body); got.Code != tc.status {
				t.Fatalf("status = %d, want %d (%q)", got.Code, tc.status, got.Body.String())
			}
		})
	}
}

func TestVaultEncryptDecryptUnlockAndLockFlow(t *testing.T) {
	t.Cleanup(lockVault)
	lockVault()

	if out := decodeVault(t, serveVault(t, http.MethodGet, "/vault/status", "")); out["unlocked"] != false {
		t.Fatalf("initial status = %v", out)
	}

	encrypted := decodeVault(t, serveVault(t, http.MethodPost, "/vault/encrypt",
		jsonBody(t, map[string]string{"plaintext": "api-key-123", "passphrase": "correct horse"})))
	ciphertext, _ := encrypted["ciphertext"].(string)
	if encrypted["ok"] != true || ciphertext == "" || strings.Contains(ciphertext, "api-key-123") {
		t.Fatalf("encrypt = %v", encrypted)
	}

	// Explicit passphrase decrypts while the vault is locked.
	plain := decodeVault(t, serveVault(t, http.MethodPost, "/vault/decrypt",
		jsonBody(t, map[string]string{"ciphertext": ciphertext, "passphrase": "correct horse"})))
	if plain["plaintext"] != "api-key-123" {
		t.Fatalf("decrypt with passphrase = %v", plain)
	}
	wrong := serveVault(t, http.MethodPost, "/vault/decrypt",
		jsonBody(t, map[string]string{"ciphertext": ciphertext, "passphrase": "wrong"}))
	if wrong.Code != http.StatusBadRequest || strings.Contains(wrong.Body.String(), "api-key") {
		t.Fatalf("wrong passphrase = %d %q", wrong.Code, wrong.Body.String())
	}

	// Unlocking keeps the derived identity, so the passphrase is no longer needed.
	if out := decodeVault(t, serveVault(t, http.MethodPost, "/vault/unlock", `{"passphrase":"correct horse"}`)); out["ok"] != true {
		t.Fatalf("unlock = %v", out)
	}
	if out := decodeVault(t, serveVault(t, http.MethodGet, "/vault/status", "")); out["unlocked"] != true {
		t.Fatalf("status after unlock = %v", out)
	}
	unlocked := decodeVault(t, serveVault(t, http.MethodPost, "/vault/decrypt", jsonBody(t, map[string]string{"ciphertext": ciphertext})))
	if unlocked["plaintext"] != "api-key-123" {
		t.Fatalf("decrypt with unlocked identity = %v", unlocked)
	}
	garbage := serveVault(t, http.MethodPost, "/vault/decrypt", jsonBody(t, map[string]string{"ciphertext": "!!"}))
	if garbage.Code != http.StatusBadRequest {
		t.Fatalf("unlocked decrypt of garbage = %d", garbage.Code)
	}

	if out := decodeVault(t, serveVault(t, http.MethodPost, "/vault/lock", "")); out["ok"] != true {
		t.Fatalf("lock = %v", out)
	}
	if got := serveVault(t, http.MethodPost, "/vault/decrypt", jsonBody(t, map[string]string{"ciphertext": ciphertext})); got.Code != http.StatusLocked {
		t.Fatalf("decrypt after lock = %d", got.Code)
	}
}

func TestVaultExportImportRoundTripThroughStorage(t *testing.T) {
	if storage.DB() == nil {
		// No store opened yet in this process: import must refuse instead of panicking.
		data, err := encryptWithAge(`{"collections/x":"1"}`, "pw")
		if err != nil {
			t.Fatal(err)
		}
		got := serveVault(t, http.MethodPost, "/vault/import", jsonBody(t, map[string]string{"data": data, "passphrase": "pw"}))
		if got.Code != http.StatusInternalServerError {
			t.Fatalf("import without storage = %d", got.Code)
		}
	}

	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)

	empty := serveVault(t, http.MethodPost, "/vault/export", `{"passphrase":"pw"}`)
	if empty.Code != http.StatusBadRequest || !strings.Contains(empty.Body.String(), "nothing to export") {
		t.Fatalf("empty export = %d %q", empty.Code, empty.Body.String())
	}

	if err := storage.Put("collections", "tree", []byte(`[{"id":"a"}]`)); err != nil {
		t.Fatal(err)
	}
	if err := storage.Put("environments", "dev", []byte(`{"token":"t"}`)); err != nil {
		t.Fatal(err)
	}
	exported := decodeVault(t, serveVault(t, http.MethodPost, "/vault/export", `{"passphrase":"pw"}`))
	payload, _ := exported["data"].(string)
	if exported["format"] != "adomnia-age" || payload == "" || strings.Contains(payload, "tree") {
		t.Fatalf("export = %v", exported)
	}

	// Import into a fresh store restores every key it recognises.
	storage.Close()
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	imported := decodeVault(t, serveVault(t, http.MethodPost, "/vault/import", jsonBody(t, map[string]string{"data": payload, "passphrase": "pw"})))
	if imported["imported"] != float64(2) {
		t.Fatalf("import = %v", imported)
	}
	if got, _ := storage.Get("environments", "dev"); string(got) != `{"token":"t"}` {
		t.Fatalf("restored value = %q", got)
	}

	// Keys without a bucket prefix or with an unknown bucket are skipped.
	mixed, err := encryptWithAge(`{"noslash":"x","typo/k":"y","hosts/h":"z"}`, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if out := decodeVault(t, serveVault(t, http.MethodPost, "/vault/import", jsonBody(t, map[string]string{"data": mixed, "passphrase": "pw"}))); out["imported"] != float64(1) {
		t.Fatalf("mixed import = %v", out)
	}

	notJSON, err := encryptWithAge("not json", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if got := serveVault(t, http.MethodPost, "/vault/import", jsonBody(t, map[string]string{"data": notJSON, "passphrase": "pw"})); got.Code != http.StatusBadRequest {
		t.Fatalf("non-JSON import = %d", got.Code)
	}
	if got := serveVault(t, http.MethodPost, "/vault/import", jsonBody(t, map[string]string{"data": payload, "passphrase": "nope"})); got.Code != http.StatusBadRequest {
		t.Fatalf("wrong passphrase import = %d", got.Code)
	}
}

func TestOpenLegacyPassphraseReferenceNeedsUnlock(t *testing.T) {
	t.Cleanup(lockVault)
	lockVault()

	ref, err := SealWithPassphrase("legacy-secret", "pw")
	if err != nil {
		t.Fatalf("SealWithPassphrase() error = %v", err)
	}
	if !strings.HasPrefix(ref, "vault:") || strings.Contains(ref, "legacy-secret") {
		t.Fatalf("ref = %q", ref)
	}
	if _, err := Open(ref); err == nil || !strings.Contains(err.Error(), "Unlock Vault") {
		t.Fatalf("Open() while locked error = %v", err)
	}

	serveVault(t, http.MethodPost, "/vault/unlock", `{"passphrase":"pw"}`)
	value, err := Open(ref)
	if err != nil || value != "legacy-secret" {
		t.Fatalf("Open() after unlock = %q, %v", value, err)
	}

	serveVault(t, http.MethodPost, "/vault/unlock", `{"passphrase":"other"}`)
	if _, err := Open(ref); err == nil {
		t.Fatal("Open() succeeded with the wrong identity")
	}
}

func TestOpenPassesPlainValuesAndRejectsMalformedLocalSeals(t *testing.T) {
	isolateConfigDir(t)
	oldGet, oldSet := keyGet, keySet
	t.Cleanup(func() { keyGet, keySet = oldGet, oldSet })
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	keyGet = func(string, string) (string, error) { return key, nil }

	if got, err := Open("plain-value"); err != nil || got != "plain-value" {
		t.Fatalf("Open(plain) = %q, %v", got, err)
	}
	for _, ref := range []string{localPrefix + "***", localPrefix + base64.RawStdEncoding.EncodeToString([]byte("short"))} {
		if _, err := Open(ref); err == nil || !strings.Contains(err.Error(), "invalid sealed credential") {
			t.Fatalf("Open(%q) error = %v", ref, err)
		}
	}
	if ref, fallback, err := Seal(""); ref != "" || fallback || err != nil {
		t.Fatalf("Seal(\"\") = %q, %v, %v", ref, fallback, err)
	}
}

func TestMasterKeyFailureModes(t *testing.T) {
	oldGet, oldSet := keyGet, keySet
	t.Cleanup(func() { keyGet, keySet = oldGet, oldSet })
	notFound := func(string, string) (string, error) { return "", keyring.ErrNotFound }

	cases := []struct {
		name    string
		prepare func(t *testing.T, keyPath string)
		get     func(string, string) (string, error)
		want    string
	}{
		{
			name: "key path is a directory",
			prepare: func(t *testing.T, keyPath string) {
				if err := os.MkdirAll(keyPath, 0o700); err != nil {
					t.Fatal(err)
				}
			},
			get:  notFound,
			want: "unreadable",
		},
		{
			name: "empty key file",
			prepare: func(t *testing.T, keyPath string) {
				writeKeyFile(t, keyPath, nil)
			},
			get:  notFound,
			want: "database encryption key",
		},
		{
			name: "garbage key file",
			prepare: func(t *testing.T, keyPath string) {
				writeKeyFile(t, keyPath, []byte("ADK1-not-a-valid-wrapped-key"))
			},
			get:  notFound,
			want: "database encryption key",
		},
		{
			name: "keychain value is not a key",
			get:  func(string, string) (string, error) { return "not base64!", nil },
			want: "invalid keychain encryption key",
		},
		{
			name: "keychain key has wrong length",
			get: func(string, string) (string, error) {
				return base64.StdEncoding.EncodeToString(make([]byte, 16)), nil
			},
			want: "invalid keychain encryption key",
		},
		{
			name: "keychain locked after first install",
			prepare: func(t *testing.T, keyPath string) {
				writeKeyFile(t, filepath.Join(filepath.Dir(keyPath), "database-keyring.initialized"), []byte("v1\n"))
			},
			get:  func(string, string) (string, error) { return "", errors.New("locked") },
			want: "system keychain unavailable",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			configDir := isolateConfigDir(t)
			keyPath := filepath.Join(configDir, "adomnia", "database-master.key")
			if tc.prepare != nil {
				tc.prepare(t, keyPath)
			}
			keyGet = tc.get
			keySet = func(string, string, string) error { return errors.New("must not create a new key") }
			_, _, err := Seal("secret")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Seal() error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestMasterKeyRejectsWrappedKeyOfWrongLength(t *testing.T) {
	configDir := isolateConfigDir(t)
	oldGet, oldSet := keyGet, keySet
	t.Cleanup(func() { keyGet, keySet = oldGet, oldSet })
	keyGet = func(string, string) (string, error) { return "", keyring.ErrNotFound }

	protected, err := protectKeyFile(make([]byte, 31))
	if err != nil {
		t.Fatal(err)
	}
	writeKeyFile(t, filepath.Join(configDir, "adomnia", "database-master.key"), protected)
	if _, _, err := Seal("secret"); err == nil {
		t.Fatal("Seal() accepted a 31-byte key file")
	}
}

func writeKeyFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
