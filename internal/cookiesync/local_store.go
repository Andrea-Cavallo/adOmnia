package cookiesync

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/Andrea-Cavallo/adOmnia/internal/vault"
	bolt "go.etcd.io/bbolt"
)

const (
	// PreferencesBucket is the existing adOmnia bucket used for cookie sync settings.
	PreferencesBucket = "workspace"
	// PreferencesKey is the standalone cookie sync section in PreferencesBucket.
	PreferencesKey = "cookieSync"

	legacySettingsKey = "settings"
	legacySectionKey  = "cookieSync"
	maxTokenBytes     = 4096
)

// LocalStore persists cookie sync preferences in adOmnia's bbolt storage and
// protects the pairing capability with the same vault used by other local secrets.
// Its zero value is ready to use.
type LocalStore struct {
	seal func(string) (string, bool, error)
	open func(string) (string, error)
}

var _ Store = (*LocalStore)(nil)

// NewLocalStore returns a store backed by the process-local adOmnia storage.
func NewLocalStore() *LocalStore { return &LocalStore{} }

type localRecord struct {
	Enabled        bool     `json:"enabled"`
	Port           int      `json:"port,omitempty"`
	Domains        []string `json:"domains,omitempty"`
	Token          string   `json:"token,omitempty"`
	TokenEncrypted string   `json:"tokenEncrypted,omitempty"`
}

type localRecordState struct {
	record          localRecord
	legacy          localRecord
	canonicalExists bool
	legacyExists    bool
	tokenFromLegacy bool
	settings        map[string]jsonv1.RawMessage
}

func (r localRecord) preferences() Preferences {
	return Preferences{Enabled: r.Enabled, Port: r.Port, Domains: cloneStrings(r.Domains)}
}

func (r *localRecord) setPreferences(preferences Preferences) {
	r.Enabled = preferences.Enabled
	r.Port = preferences.Port
	r.Domains = cloneStrings(preferences.Domains)
}

// LoadPreferences reads only the cookie sync section. The standalone record is
// authoritative once present; the nested settings section is a legacy source.
func (s *LocalStore) LoadPreferences(ctx context.Context) (Preferences, error) {
	if err := contextErr(ctx); err != nil {
		return Preferences{}, err
	}
	db, err := localDatabase()
	if err != nil {
		return Preferences{}, err
	}
	var preferences Preferences
	err = db.View(func(tx *bolt.Tx) error {
		state, err := readLocalRecordState(tx)
		if err != nil {
			return err
		}
		preferences = state.record.preferences()
		return nil
	})
	if err != nil {
		return Preferences{}, fmt.Errorf("load cookie sync preferences: %w", err)
	}
	if err := contextErr(ctx); err != nil {
		return Preferences{}, err
	}
	return preferences, nil
}

// SavePreferences changes only the preference fields and preserves the
// protected token. A legacy plaintext token must be migrated by LoadToken or
// SaveToken first, so this method never rewrites it in plaintext.
func (s *LocalStore) SavePreferences(ctx context.Context, preferences Preferences) error {
	if err := contextErr(ctx); err != nil {
		return err
	}
	if preferences.Port != 0 && (preferences.Port < 1024 || preferences.Port > 65535) {
		return fmt.Errorf("cookie sync port %d is out of range; use 1024-65535", preferences.Port)
	}
	preferences.Domains = SyncableDomains(preferences.Domains)
	db, err := localDatabase()
	if err != nil {
		return err
	}
	err = db.Update(func(tx *bolt.Tx) error {
		state, err := readLocalRecordState(tx)
		if err != nil {
			return err
		}
		if state.record.Token != "" && state.record.TokenEncrypted == "" {
			return errors.New("migrate the legacy cookie sync token before saving preferences")
		}
		state.record.setPreferences(preferences)
		state.record.Token = ""
		return writeLocalRecord(tx, state.record)
	})
	if err != nil {
		return fmt.Errorf("save cookie sync preferences: %w", err)
	}
	return contextErr(ctx)
}

// LoadToken returns the pairing capability and migrates legacy plaintext or
// legacy-located protected values before returning them. A protected value that
// cannot be opened is an error, never a reason to try a plaintext fallback.
func (s *LocalStore) LoadToken(ctx context.Context) (string, error) {
	if err := contextErr(ctx); err != nil {
		return "", err
	}
	db, err := localDatabase()
	if err != nil {
		return "", err
	}
	var value string
	var protected bool
	var migrate bool
	err = db.View(func(tx *bolt.Tx) error {
		state, err := readLocalRecordState(tx)
		if err != nil {
			return err
		}
		value = strings.TrimSpace(state.record.TokenEncrypted)
		if value != "" {
			if !strings.HasPrefix(value, "vault:") {
				return errors.New("unsupported protected cookie sync token format")
			}
			protected = true
			migrate = state.tokenFromLegacy
			return nil
		}
		value = strings.TrimSpace(state.record.Token)
		protected = strings.HasPrefix(value, "vault:")
		migrate = value != ""
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("load cookie sync token: %w", err)
	}
	if value == "" {
		return "", contextErr(ctx)
	}
	if !protected {
		if err := s.SaveToken(ctx, value); err != nil {
			return "", fmt.Errorf("migrate legacy cookie sync token: %w", err)
		}
		return value, contextErr(ctx)
	}
	plaintext, err := s.openToken(value)
	if err != nil {
		return "", fmt.Errorf("open cookie sync token: %w", err)
	}
	plaintext = strings.TrimSpace(plaintext)
	if plaintext == "" {
		return "", errors.New("the protected cookie sync token is empty")
	}
	if migrate {
		if err := s.SaveToken(ctx, plaintext); err != nil {
			return "", fmt.Errorf("migrate protected cookie sync token: %w", err)
		}
	}
	return plaintext, contextErr(ctx)
}

// SaveToken seals every non-empty token before writing it. In particular, a
// vault failure is returned to the caller and never falls back to plaintext.
// The canonical record and legacy settings scrub share one bbolt transaction.
func (s *LocalStore) SaveToken(ctx context.Context, token string) error {
	if err := contextErr(ctx); err != nil {
		return err
	}
	token = strings.TrimSpace(token)
	if len(token) > maxTokenBytes || strings.ContainsAny(token, "\r\n\x00") {
		return errors.New("invalid cookie sync token")
	}
	db, err := localDatabase()
	if err != nil {
		return err
	}
	sealed := ""
	if token != "" {
		sealed, err = s.sealToken(token)
		if err != nil {
			return fmt.Errorf("protect cookie sync token: %w", err)
		}
	}
	if err := contextErr(ctx); err != nil {
		return err
	}
	err = db.Update(func(tx *bolt.Tx) error {
		state, err := readLocalRecordState(tx)
		if err != nil {
			return err
		}
		state.record.Token = ""
		state.record.TokenEncrypted = sealed
		if err := scrubLegacyToken(tx, state.settings); err != nil {
			return err
		}
		return writeLocalRecord(tx, state.record)
	})
	if err != nil {
		return fmt.Errorf("save cookie sync token: %w", err)
	}
	return contextErr(ctx)
}

func (s *LocalStore) sealToken(token string) (string, error) {
	seal := vault.Seal
	if s != nil && s.seal != nil {
		seal = s.seal
	}
	sealed, _, err := seal(token)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(sealed, "vault:") || sealed == token {
		return "", errors.New("the vault returned an unprotected token")
	}
	return sealed, nil
}

func (s *LocalStore) openToken(ref string) (string, error) {
	open := vault.Open
	if s != nil && s.open != nil {
		open = s.open
	}
	return open(ref)
}

func contextErr(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}

func localDatabase() (*bolt.DB, error) {
	db := storage.DB()
	if db == nil || !storage.IsOpen() {
		return nil, errors.New("storage not initialized")
	}
	return db, nil
}

func localBucket(tx *bolt.Tx) (*bolt.Bucket, error) {
	bucket := tx.Bucket([]byte(PreferencesBucket))
	if bucket == nil {
		return nil, fmt.Errorf("storage bucket %s not found", PreferencesBucket)
	}
	return bucket, nil
}

func readLocalRecordState(tx *bolt.Tx) (localRecordState, error) {
	state := localRecordState{}
	bucket, err := localBucket(tx)
	if err != nil {
		return state, err
	}
	if raw := bucket.Get([]byte(PreferencesKey)); len(raw) > 0 {
		if err := json.Unmarshal(raw, &state.record); err != nil {
			return state, fmt.Errorf("decode cookie sync preferences: %w", err)
		}
		state.canonicalExists = true
	}
	rawSettings := bucket.Get([]byte(legacySettingsKey))
	if len(rawSettings) == 0 {
		return state, nil
	}
	// Raw messages retain unrelated settings and their historical JSON types.
	if err := jsonv1.Unmarshal(rawSettings, &state.settings); err != nil {
		return state, fmt.Errorf("decode adOmnia settings for cookie sync migration: %w", err)
	}
	rawSection, ok := state.settings[legacySectionKey]
	if !ok || len(rawSection) == 0 || string(rawSection) == "null" {
		return state, nil
	}
	if err := jsonv1.Unmarshal(rawSection, &state.legacy); err != nil {
		return state, fmt.Errorf("decode legacy cookie sync preferences: %w", err)
	}
	state.legacyExists = true
	if !state.canonicalExists {
		state.record = state.legacy
		state.tokenFromLegacy = state.legacy.Token != "" || state.legacy.TokenEncrypted != ""
	}
	if state.record.Token == "" && state.record.TokenEncrypted == "" && state.legacyExists {
		state.record.Token = state.legacy.Token
		state.record.TokenEncrypted = state.legacy.TokenEncrypted
		state.tokenFromLegacy = state.record.Token != "" || state.record.TokenEncrypted != ""
	}
	return state, nil
}

func writeLocalRecord(tx *bolt.Tx, record localRecord) error {
	bucket, err := localBucket(tx)
	if err != nil {
		return err
	}
	encoded, err := jsonutil.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode cookie sync preferences: %w", err)
	}
	return bucket.Put([]byte(PreferencesKey), encoded)
}

func scrubLegacyToken(tx *bolt.Tx, settings map[string]jsonv1.RawMessage) error {
	rawSection, ok := settings[legacySectionKey]
	if !ok || len(rawSection) == 0 || string(rawSection) == "null" {
		return nil
	}
	var section map[string]jsonv1.RawMessage
	if err := jsonv1.Unmarshal(rawSection, &section); err != nil {
		return fmt.Errorf("decode legacy cookie sync settings for token migration: %w", err)
	}
	hasToken := false
	for key := range section {
		if strings.EqualFold(key, "token") || strings.EqualFold(key, "tokenEncrypted") {
			delete(section, key)
			hasToken = true
		}
	}
	if !hasToken {
		return nil
	}
	encodedSection, err := jsonv1.Marshal(section)
	if err != nil {
		return fmt.Errorf("encode legacy cookie sync settings: %w", err)
	}
	settings[legacySectionKey] = encodedSection
	encodedSettings, err := jsonv1.Marshal(settings)
	if err != nil {
		return fmt.Errorf("encode adOmnia settings after token migration: %w", err)
	}
	bucket, err := localBucket(tx)
	if err != nil {
		return err
	}
	return bucket.Put([]byte(legacySettingsKey), encodedSettings)
}
