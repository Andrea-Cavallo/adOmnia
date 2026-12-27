// Package vault is adOmnia's local secret vault: tokens, API keys and passwords are encrypted at rest with age and a passphrase, and the key stays in memory only while the vault is unlocked.
package vault

import (
	"bytes"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"

	"filippo.io/age"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	bolt "go.etcd.io/bbolt"
)

var (
	vaultMu              sync.RWMutex
	vaultUnlocked        bool
	vaultIdentity        age.Identity
	vaultTimeout         = 30 * time.Minute
	vaultTimer           *time.Timer
	vaultTimerGeneration uint64
)

// TimeoutMinutes reports the configured inactivity timeout.
func TimeoutMinutes() int {
	vaultMu.RLock()
	defer vaultMu.RUnlock()
	return int(vaultTimeout.Minutes())
}

// SetTimeoutMinutes updates the inactivity timeout used while unlocked.
func SetTimeoutMinutes(minutes int) {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if minutes < 1 {
		minutes = 1
	}
	if minutes > 120 {
		minutes = 120
	}
	vaultTimeout = time.Duration(minutes) * time.Minute
	if vaultUnlocked {
		resetVaultTimerLocked()
	}
}

func resetVaultTimer() {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if !vaultUnlocked {
		return
	}
	resetVaultTimerLocked()
}

// Caller holds vaultMu. A stopped callback may already be running, so it
// must also check its generation before locking a newly unlocked vault.
func resetVaultTimerLocked() {
	if vaultTimer != nil {
		vaultTimer.Stop()
	}
	vaultTimerGeneration++
	generation := vaultTimerGeneration
	vaultTimer = time.AfterFunc(vaultTimeout, func() {
		expireVaultTimer(generation)
	})
}

func expireVaultTimer(generation uint64) {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if generation != vaultTimerGeneration || !vaultUnlocked {
		return
	}
	lockVaultLocked()
	log.Println("[vault] auto-locked after inactivity")
}

func lockVault() {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	lockVaultLocked()
}

func lockVaultLocked() {
	vaultTimerGeneration++
	vaultUnlocked = false
	vaultIdentity = nil
	if vaultTimer != nil {
		vaultTimer.Stop()
		vaultTimer = nil
	}
}

func encryptWithAge(plaintext, passphrase string) (string, error) {
	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, recipient)
	if err != nil {
		return "", err
	}
	if _, err := w.Write([]byte(plaintext)); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}

	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func decryptWithAge(cipherB64, passphrase string) (string, error) {
	ciphertext, err := base64.StdEncoding.DecodeString(cipherB64)
	if err != nil {
		return "", err
	}

	identity, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return "", err
	}

	r, err := age.Decrypt(bytes.NewReader(ciphertext), identity)
	if err != nil {
		return "", err
	}
	plaintext, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

func decryptWithIdentity(cipherB64 string, identity age.Identity) (string, error) {
	ciphertext, err := base64.StdEncoding.DecodeString(cipherB64)
	if err != nil {
		return "", err
	}
	r, err := age.Decrypt(bytes.NewReader(ciphertext), identity)
	if err != nil {
		return "", err
	}
	plaintext, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

// --- HTTP handlers ---

func vaultStatusHandler(w http.ResponseWriter, r *http.Request) {
	vaultMu.RLock()
	defer vaultMu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{
		"unlocked": vaultUnlocked,
	})
}

func vaultUnlockHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Passphrase string `json:"passphrase"`
	}
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	if req.Passphrase == "" {
		http.Error(w, "passphrase required", http.StatusBadRequest)
		return
	}

	// Derive the identity from the passphrase via scrypt
	identity, err := age.NewScryptIdentity(req.Passphrase)
	if err != nil {
		http.Error(w, "failed to derive key", http.StatusInternalServerError)
		return
	}

	vaultMu.Lock()
	vaultUnlocked = true
	vaultIdentity = identity
	resetVaultTimerLocked()
	vaultMu.Unlock()
	log.Println("[vault] unlocked")

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{"ok": true})
}

func vaultLockHandler(w http.ResponseWriter, r *http.Request) {
	lockVault()
	log.Println("[vault] locked manually")

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{"ok": true})
}

func vaultEncryptHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Plaintext  string `json:"plaintext"`
		Passphrase string `json:"passphrase"`
	}
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	if req.Plaintext == "" || req.Passphrase == "" {
		http.Error(w, "plaintext and passphrase required", http.StatusBadRequest)
		return
	}

	ciphertext, err := encryptWithAge(req.Plaintext, req.Passphrase)
	if err != nil {
		http.Error(w, "encryption failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{
		"ok":         true,
		"ciphertext": ciphertext,
	})
}

// DB-2.11: il sidecar registra qui il controllo che rifiuta la decifrazione dei
// riferimenti usati dalle credenziali database. Quelle si aprono solo in Go:
// `/vault/decrypt` serve le env-var e il pannello Vault, non il database.
var (
	credentialRefMu    sync.RWMutex
	credentialRefCheck func(string) bool
)

// SetCredentialRefGuard registra il controllo sui riferimenti che non devono mai
// tornare al renderer in chiaro.
func SetCredentialRefGuard(check func(string) bool) {
	credentialRefMu.Lock()
	credentialRefCheck = check
	credentialRefMu.Unlock()
}

func blockedCredentialRef(ciphertext string) bool {
	credentialRefMu.RLock()
	check := credentialRefCheck
	credentialRefMu.RUnlock()
	return check != nil && check(ciphertext)
}

func blockedCredentialRefForms(ciphertext string) bool {
	return blockedCredentialRef(ciphertext) || blockedCredentialRef("vault:"+ciphertext)
}

func normalizeCiphertext(ciphertext string) (string, error) {
	decoded, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(decoded), nil
}

func vaultDecryptHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Ciphertext string `json:"ciphertext"`
		Passphrase string `json:"passphrase"`
	}
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	if req.Ciphertext == "" {
		http.Error(w, "ciphertext required", http.StatusBadRequest)
		return
	}

	// Check both stored and renderer forms before decoding, then check the canonical
	// re-encoding too: Go's base64 decoder ignores CR/LF, which must not hide a DB ref.
	if blockedCredentialRefForms(req.Ciphertext) {
		http.Error(w, "database credentials stay in Go: the database runner opens this reference, not the renderer", http.StatusForbidden)
		return
	}
	normalize := func() bool {
		canonical, err := normalizeCiphertext(req.Ciphertext)
		if err != nil {
			http.Error(w, "invalid ciphertext", http.StatusBadRequest)
			return false
		}
		if canonical != req.Ciphertext && blockedCredentialRefForms(canonical) {
			http.Error(w, "database credentials stay in Go: the database runner opens this reference, not the renderer", http.StatusForbidden)
			return false
		}
		req.Ciphertext = canonical
		return true
	}

	var plaintext string
	var err error
	if req.Passphrase != "" {
		if !normalize() {
			return
		}
		plaintext, err = decryptWithAge(req.Ciphertext, req.Passphrase)
	} else {
		vaultMu.RLock()
		unlocked := vaultUnlocked
		identity := vaultIdentity
		vaultMu.RUnlock()
		if !unlocked || identity == nil {
			http.Error(w, "vault is locked", http.StatusLocked)
			return
		}
		if !normalize() {
			return
		}
		plaintext, err = decryptWithIdentity(req.Ciphertext, identity)
		resetVaultTimer()
	}
	if err != nil {
		http.Error(w, "decryption failed: invalid passphrase or corrupted data", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{
		"ok":        true,
		"plaintext": plaintext,
	})
}

// DecryptForServer decrypts one vault reference inside the Go process, for
// server-side resolvers (AI requests, agent tools) that must never see the
// plaintext leave Go. It applies the same credential-ref guard and
// normalization as the /vault/decrypt HTTP handler and requires the vault to
// be unlocked; it never accepts a passphrase.
func DecryptForServer(ciphertext string) (string, error) {
	if blockedCredentialRefForms(ciphertext) {
		return "", errors.New("database credentials stay in Go: this reference cannot be decrypted here")
	}
	canonical, err := normalizeCiphertext(ciphertext)
	if err != nil {
		return "", errors.New("invalid ciphertext")
	}
	if canonical != ciphertext && blockedCredentialRefForms(canonical) {
		return "", errors.New("database credentials stay in Go: this reference cannot be decrypted here")
	}
	vaultMu.RLock()
	unlocked := vaultUnlocked
	identity := vaultIdentity
	vaultMu.RUnlock()
	if !unlocked || identity == nil {
		return "", errors.New("vault is locked")
	}
	plaintext, err := decryptWithIdentity(canonical, identity)
	if err != nil {
		return "", errors.New("decryption failed: corrupted data")
	}
	resetVaultTimer()
	return plaintext, nil
}

// Export workspace encrypted with age passphrase
func vaultExportHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Passphrase string `json:"passphrase"`
	}
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	if req.Passphrase == "" {
		http.Error(w, "passphrase required", http.StatusBadRequest)
		return
	}

	// Gather workspace from bbolt
	export := map[string]string{}
	if storage.DB() != nil {
		_ = storage.DB().View(func(tx *bolt.Tx) error {
			for _, bucket := range storage.Buckets() {
				b := tx.Bucket([]byte(bucket))
				if b == nil {
					continue
				}
				c := b.Cursor()
				for k, v := c.First(); k != nil; k, v = c.Next() {
					export[bucket+"/"+string(k)] = string(v)
				}
			}
			return nil
		})
	}

	if len(export) == 0 {
		http.Error(w, "nothing to export", http.StatusBadRequest)
		return
	}

	jsonData, _ := jsonutil.Marshal(export)
	ciphertext, err := encryptWithAge(string(jsonData), req.Passphrase)
	if err != nil {
		http.Error(w, "encryption failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{
		"ok":     true,
		"format": "adomnia-age",
		"data":   ciphertext,
	})
}

// Import workspace encrypted with age passphrase
func vaultImportHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Data       string `json:"data"`
		Passphrase string `json:"passphrase"`
	}
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	plaintext, err := decryptWithAge(req.Data, req.Passphrase)
	if err != nil {
		http.Error(w, "decryption failed: "+err.Error(), http.StatusBadRequest)
		return
	}

	var data map[string]string
	if err := json.Unmarshal([]byte(plaintext), &data); err != nil {
		http.Error(w, "invalid workspace data", http.StatusBadRequest)
		return
	}

	if storage.DB() == nil {
		http.Error(w, "storage not available", http.StatusInternalServerError)
		return
	}

	imported := 0
	_ = storage.DB().Update(func(tx *bolt.Tx) error {
		for key, val := range data {
			parts := strings.SplitN(key, "/", 2)
			if len(parts) != 2 {
				continue
			}
			b := tx.Bucket([]byte(parts[0]))
			if b == nil {
				continue
			}
			if err := b.Put([]byte(parts[1]), []byte(val)); err != nil {
				return err
			}
			imported++
		}
		return nil
	})

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{"ok": true, "imported": imported})
}

// RegisterHandlers registers local secret vault endpoints.
func RegisterHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/vault/status", vaultStatusHandler)
	mux.HandleFunc("/vault/unlock", vaultUnlockHandler)
	mux.HandleFunc("/vault/lock", vaultLockHandler)
	mux.HandleFunc("/vault/encrypt", vaultEncryptHandler)
	mux.HandleFunc("/vault/decrypt", vaultDecryptHandler)
	mux.HandleFunc("/vault/export", vaultExportHandler)
	mux.HandleFunc("/vault/import", vaultImportHandler)
}
