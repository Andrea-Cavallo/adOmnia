// Package secretproviders persists adOmnia's external secret-manager provider
// configs in the local bbolt store and their credentials in the OS keyring,
// and implements the secrets.Source interface the resolver (internal/secrets)
// needs.
//
// Provider configs never contain secret values: credentials are stored in the
// OS keyring under service "adomnia.secretproviders", one entry per
// workspace/provider/credential-name, following the pattern of
// internal/vault/seal.go.
package secretproviders

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/zalando/go-keyring"
)

const Bucket = "secretproviders"

const keyringService = "adomnia.secretproviders"

// Indirections so tests can replace the OS keyring, like internal/vault/seal.go.
var keyGet = keyring.Get
var keySet = keyring.Set
var keyDelete = keyring.Delete

type record struct {
	Config          map[string]any `json:"config"`
	Trusted         bool           `json:"trusted"`
	CredentialNames []string       `json:"credentialNames,omitempty"`
}

// RecordInfo is one persisted provider as surfaced to the bindings: the raw
// config map, the trust flag and any parse problem.
type RecordInfo struct {
	ID      string         `json:"id"`
	Config  map[string]any `json:"config"`
	Trusted bool           `json:"trusted"`
	Problem string         `json:"problem,omitempty"`
}

// Store owns provider records and their process-local Passwork device cache.
// credentialMu serializes keyring compare-and-swap operations; sessionMu only
// protects the device map and is never held while calling a device callback.
type Store struct {
	credentialMu    sync.Mutex
	sessionMu       sync.RWMutex
	passworkDevices map[string]*passworkDeviceEntry
}

func NewStore() *Store {
	return &Store{passworkDevices: map[string]*passworkDeviceEntry{}}
}

func NormalizeWorkspace(workspaceID string) string {
	if strings.TrimSpace(workspaceID) == "" {
		return "default"
	}
	return strings.TrimSpace(workspaceID)
}

func recordKey(workspaceID, providerID string) string {
	return NormalizeWorkspace(workspaceID) + "/" + providerID
}

func credentialUser(workspaceID, providerID, name string) string {
	return NormalizeWorkspace(workspaceID) + "/" + providerID + "/" + name
}

// credentialValue reads one keyring value. The caller holds credentialMu when
// the read is part of a compare-and-swap or device operation.
func (s *Store) credentialValue(workspaceID, providerID, name string) (string, bool) {
	value, err := keyGet(keyringService, credentialUser(workspaceID, providerID, name))
	if err != nil || value == "" {
		return "", false
	}
	return value, true
}

func (s *Store) loadRecord(workspaceID, providerID string) (*record, error) {
	raw, err := storage.Get(Bucket, recordKey(workspaceID, providerID))
	if err != nil {
		return nil, err
	}
	var rec record
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, fmt.Errorf("provider %q record is corrupt: %w", providerID, err)
	}
	return &rec, nil
}

func (s *Store) saveRecord(workspaceID, providerID string, rec record) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return storage.Put(Bucket, recordKey(workspaceID, providerID), data)
}

// ─── secrets.Source ───────────────────────────────────────────────────────────

func (s *Store) Providers(workspaceID string) ([]secrets.Config, error) {
	keys, err := storage.List(Bucket, NormalizeWorkspace(workspaceID)+"/")
	if err != nil {
		return nil, err
	}
	var configs []secrets.Config
	for _, key := range keys {
		raw, err := storage.Get(Bucket, key)
		if err != nil {
			return nil, err
		}
		var rec record
		if err := json.Unmarshal(raw, &rec); err != nil {
			continue // corrupt record: ListRecords surfaces it
		}
		config, err := secrets.ParseConfig(rec.Config)
		if err != nil {
			continue // invalid record: ListRecords surfaces it
		}
		configs = append(configs, config)
	}
	return configs, nil
}

func (s *Store) Trusted(workspaceID string, config secrets.Config) bool {
	rec, err := s.loadRecord(workspaceID, config.ID)
	if err != nil || rec == nil {
		return false
	}
	return rec.Trusted
}

func (s *Store) Credentials(workspaceID, providerID string) secrets.Credentials {
	workspaceID = NormalizeWorkspace(workspaceID)
	return func(name string) (string, bool) {
		s.credentialMu.Lock()
		defer s.credentialMu.Unlock()
		return s.credentialValue(workspaceID, providerID, name)
	}
}

// ─── management (used by the Wails bindings) ─────────────────────────────────

// ListRecords returns every provider record of a workspace, including ones that
// fail validation, so the frontend can show what is broken.
func (s *Store) ListRecords(workspaceID string) ([]RecordInfo, error) {
	keys, err := storage.List(Bucket, NormalizeWorkspace(workspaceID)+"/")
	if err != nil {
		return nil, err
	}
	out := make([]RecordInfo, 0, len(keys))
	for _, key := range keys {
		raw, err := storage.Get(Bucket, key)
		if err != nil {
			return nil, err
		}
		var rec record
		info := RecordInfo{ID: strings.TrimPrefix(key, NormalizeWorkspace(workspaceID)+"/")}
		if err := json.Unmarshal(raw, &rec); err != nil {
			info.Problem = "corrupt record: " + err.Error()
			out = append(out, info)
			continue
		}
		info.Config = rec.Config
		info.Trusted = rec.Trusted
		if _, err := secrets.ParseConfig(rec.Config); err != nil {
			info.Problem = err.Error()
		}
		out = append(out, info)
	}
	return out, nil
}

// SaveProvider validates and persists a provider config. Trusted defaults to
// true except for command providers, which run arbitrary local commands and
// must be trusted explicitly.
func (s *Store) SaveProvider(workspaceID string, raw map[string]any, trusted *bool) (secrets.Config, error) {
	config, err := secrets.ParseConfig(raw)
	if err != nil {
		return secrets.Config{}, err
	}
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	isTrusted := config.Type != secrets.TypeCommand
	if trusted != nil {
		isTrusted = *trusted
	}
	existing, _ := s.loadRecord(workspaceID, config.ID)
	rec := record{Config: secrets.SanitizeRawConfig(raw), Trusted: isTrusted}
	if existing != nil {
		rec.CredentialNames = existing.CredentialNames
		if trusted == nil {
			rec.Trusted = existing.Trusted
		}
	}
	if err := s.saveRecord(workspaceID, config.ID, rec); err != nil {
		return secrets.Config{}, err
	}
	s.invalidatePassworkDevice(workspaceID, config.ID)
	return config, nil
}

func (s *Store) DeleteProvider(workspaceID, providerID string) error {
	workspaceID = NormalizeWorkspace(workspaceID)
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	rec, err := s.loadRecord(workspaceID, providerID)
	if err != nil {
		return err
	}
	for _, name := range rec.CredentialNames {
		if err := keyDelete(keyringService, credentialUser(workspaceID, providerID, name)); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return fmt.Errorf("remove provider credential %s: %w", name, err)
		}
	}
	if err := storage.Delete(Bucket, recordKey(workspaceID, providerID)); err != nil {
		return err
	}
	s.invalidatePassworkDevice(workspaceID, providerID)
	return nil
}

func (s *Store) SetTrusted(workspaceID, providerID string, trusted bool) error {
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	rec, err := s.loadRecord(workspaceID, providerID)
	if err != nil {
		return err
	}
	rec.Trusted = trusted
	if err := s.saveRecord(workspaceID, providerID, *rec); err != nil {
		return err
	}
	s.invalidatePassworkDevice(workspaceID, providerID)
	return nil
}

func (s *Store) SetCredential(workspaceID, providerID, name, value string) error {
	if problem := secrets.CredentialProblem(name, value); problem != "" {
		return fmt.Errorf("credential %s %s", name, problem)
	}
	return s.updateCredentials(workspaceID, providerID, []credentialUpdate{{name: name, value: value}})
}

// SetCredentials saves a group of credentials as one local transaction. It is
// used for KeePassXC association pairs so readers never observe half a binding.
func (s *Store) SetCredentials(workspaceID, providerID string, values map[string]string) error {
	names := make([]string, 0, len(values))
	for name, value := range values {
		if problem := secrets.CredentialProblem(name, value); problem != "" {
			return fmt.Errorf("credential %s %s", name, problem)
		}
		names = append(names, name)
	}
	sort.Strings(names)
	updates := make([]credentialUpdate, 0, len(names))
	for _, name := range names {
		updates = append(updates, credentialUpdate{name: name, value: values[name]})
	}
	return s.updateCredentials(workspaceID, providerID, updates)
}

func (s *Store) RemoveCredential(workspaceID, providerID, name string) error {
	return s.updateCredentials(workspaceID, providerID, []credentialUpdate{{name: name, remove: true}})
}

type credentialUpdate struct {
	name   string
	value  string
	remove bool
}

type previousCredential struct {
	value   string
	existed bool
}

func (s *Store) updateCredentials(workspaceID, providerID string, updates []credentialUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	workspaceID = NormalizeWorkspace(workspaceID)
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	rec, err := s.loadRecord(workspaceID, providerID)
	if err != nil {
		return err
	}
	previous := make(map[string]previousCredential, len(updates))
	for _, update := range updates {
		value, existed := s.credentialValue(workspaceID, providerID, update.name)
		previous[update.name] = previousCredential{value: value, existed: existed}
	}
	if err := s.applyCredentialUpdates(workspaceID, providerID, updates); err != nil {
		return s.rollbackCredentialUpdates(workspaceID, providerID, updates, previous, err)
	}
	updateCredentialNames(rec, updates)
	if err := s.saveRecord(workspaceID, providerID, *rec); err != nil {
		return s.rollbackCredentialUpdates(workspaceID, providerID, updates, previous, err)
	}
	s.invalidatePassworkDevice(workspaceID, providerID)
	return nil
}

func (s *Store) applyCredentialUpdates(workspaceID, providerID string, updates []credentialUpdate) error {
	for _, update := range updates {
		user := credentialUser(workspaceID, providerID, update.name)
		if update.remove {
			if err := keyDelete(keyringService, user); err != nil && !errors.Is(err, keyring.ErrNotFound) {
				return fmt.Errorf("remove credential %s: %w", update.name, err)
			}
			continue
		}
		if err := keySet(keyringService, user, update.value); err != nil {
			return fmt.Errorf("system keychain unavailable; unlock it before saving credentials: %w", err)
		}
	}
	return nil
}

func updateCredentialNames(rec *record, updates []credentialUpdate) {
	removed := map[string]bool{}
	for _, update := range updates {
		if update.remove {
			removed[update.name] = true
		}
	}
	names := rec.CredentialNames[:0]
	for _, name := range rec.CredentialNames {
		if !removed[name] {
			names = append(names, name)
		}
	}
	rec.CredentialNames = names
	for _, update := range updates {
		if !update.remove && !containsCredentialName(rec.CredentialNames, update.name) {
			rec.CredentialNames = append(rec.CredentialNames, update.name)
		}
	}
}

func (s *Store) rollbackCredentialUpdates(workspaceID, providerID string, updates []credentialUpdate, previous map[string]previousCredential, cause error) error {
	rollback := make([]error, 0, len(updates)+1)
	rollback = append(rollback, cause)
	for _, update := range slices.Backward(updates) {
		old := previous[update.name]
		if err := s.restoreCredential(workspaceID, providerID, update.name, old.value, old.existed); err != nil {
			rollback = append(rollback, err)
		}
	}
	s.invalidatePassworkDevice(workspaceID, providerID)
	return errors.Join(rollback...)
}

func containsCredentialName(names []string, wanted string) bool {
	return slices.Contains(names, wanted)
}

// Workspaces returns every workspace id that has at least one provider record.
func (s *Store) Workspaces() ([]string, error) {
	keys, err := storage.List(Bucket, "")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, key := range keys {
		workspaceID, _, ok := strings.Cut(key, "/")
		if !ok || seen[workspaceID] {
			continue
		}
		seen[workspaceID] = true
		out = append(out, workspaceID)
	}
	return out, nil
}
