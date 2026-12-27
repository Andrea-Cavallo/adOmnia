package connections

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/zalando/go-keyring"
)

// Bucket is the bbolt bucket holding saved connection metadata; API keys live
// in the OS keyring, never here.
const Bucket = "aiconnections"

// Limit is the maximum number of saved connections.
const Limit = 10

// keyringService is the only OS keyring service name used for saved AI
// connection credentials. Other packages receive credentials through Store.Credential.
const keyringService = "adomnia.aiconnections"

// recordsKey is the single bbolt key holding the JSON array of records, so
// every mutation is one atomic put.
const recordsKey = "connections"

// These indirections are a deliberate test seam, as in internal/vault/seal.go.
// Production always uses the OS keyring; tests replace them before concurrent use.
var keyGet = keyring.Get
var keySet = keyring.Set
var keyDelete = keyring.Delete

// ErrNotFound is returned when no saved connection has the given id.
var ErrNotFound = errors.New("this AI connection no longer exists")

// ErrNoDefault is returned when execution needs a connection but none is saved.
var ErrNoDefault = errors.New("no AI connection saved yet")

// ErrCredentialNotFound reports that the OS keyring has no credential for a
// saved connection. It keeps keyring error knowledge inside this package.
var ErrCredentialNotFound = errors.New("AI connection credential not found")

// ErrLimit is returned when saving a new connection beyond Limit.
var ErrLimit = fmt.Errorf("you can keep up to %d AI connections; remove one to add another", Limit)

// Store persists saved AI connections. Create one per process: its mutex
// serializes the read-modify-write cycles against the process-global store.
type Store struct {
	mu sync.Mutex
}

// NewStore returns a ready Store.
func NewStore() *Store { return &Store{} }

// load reads every record. A corrupt payload fails the whole list rather than
// silently dropping connections. The JSON error is intentionally not wrapped:
// decoder errors can contain fragments of a legacy record with key material.
func (s *Store) load() ([]record, error) {
	raw, err := storage.Get(Bucket, recordsKey)
	if err != nil {
		return nil, fmt.Errorf("reading AI connections: %w", err)
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var records []record
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, errors.New("saved AI connections are corrupt")
	}
	return records, nil
}

func (s *Store) save(records []record) error {
	if records == nil {
		records = []record{}
	}
	data, err := jsonutil.Marshal(records)
	if err != nil {
		return err
	}
	return storage.Put(Bucket, recordsKey, data)
}

// ensureOneDefault keeps the invariant that at most one connection is the
// default and that a non-empty list always has one, healing payloads written
// before the invariant existed.
func ensureOneDefault(records []record) {
	found := false
	for i := range records {
		if records[i].Default {
			if found {
				records[i].Default = false
			}
			found = true
		}
	}
	if !found && len(records) > 0 {
		records[0].Default = true
	}
}

// Credential returns the API key for server-side execution only. The value
// must never be added to a Wails DTO, persisted record, log message, or result.
// ErrCredentialNotFound lets runners distinguish a missing credential from an
// unavailable OS keyring without importing the keyring package.
func (s *Store) Credential(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", errors.New("AI connection id is required")
	}
	value, err := keyGet(keyringService, id)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrCredentialNotFound
	}
	if err != nil {
		return "", err
	}
	return value, nil
}

// hasKey derives key presence from the keyring on every read so a view never
// claims a key that is gone; the key value itself is discarded immediately.
func (s *Store) hasKey(id string) bool {
	value, err := s.Credential(id)
	return err == nil && strings.TrimSpace(value) != ""
}

// view builds the public connection: metadata plus the derived HasKey.
func (s *Store) view(r record) ConnectionInfo {
	return ConnectionInfo{
		ID:       r.ID,
		Kind:     r.Kind,
		Label:    r.label(),
		BaseURL:  r.BaseURL,
		Model:    r.Model,
		HasKey:   s.hasKey(r.ID),
		Default:  r.Default,
		Provider: ProviderFor(r.Kind),
	}
}

func (s *Store) views(records []record) []ConnectionInfo {
	out := make([]ConnectionInfo, 0, len(records))
	for _, r := range records {
		out = append(out, s.view(r))
	}
	return out
}

// List returns every saved connection, metadata only.
func (s *Store) List() ([]ConnectionInfo, error) {
	s.mu.Lock()
	records, err := s.load()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return s.views(records), nil
}

// Find returns one saved connection by id, without its credential.
func (s *Store) Find(id string) (ConnectionInfo, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return ConnectionInfo{}, ErrNotFound
	}
	s.mu.Lock()
	records, err := s.load()
	s.mu.Unlock()
	if err != nil {
		return ConnectionInfo{}, err
	}
	for _, r := range records {
		if r.ID == id {
			return s.view(r), nil
		}
	}
	return ConnectionInfo{}, ErrNotFound
}

// Default returns the default connection, falling back to the first saved one
// for payloads that predate the one-default invariant.
func (s *Store) Default() (ConnectionInfo, error) {
	s.mu.Lock()
	records, err := s.load()
	s.mu.Unlock()
	if err != nil {
		return ConnectionInfo{}, err
	}
	for _, r := range records {
		if r.Default {
			return s.view(r), nil
		}
	}
	if len(records) > 0 {
		return s.view(records[0]), nil
	}
	return ConnectionInfo{}, ErrNoDefault
}

// Save creates or updates a connection and returns the full metadata list. A
// new connection beyond Limit fails; on update, empty input fields keep their
// saved values, the kind cannot change, and the key is replaced only when
// ConnectionInput.Key is non-empty. Credential errors are flattened and
// redacted because keyring implementations can include supplied values in errors.
func (s *Store) Save(input ConnectionInput) ([]ConnectionInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := s.load()
	if err != nil {
		return nil, err
	}
	next, target, err := planSave(records, input)
	if err != nil {
		// Preserve control-flow sentinels, but redact other validation errors:
		// a malformed kind or URL can itself contain the supplied credential.
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrLimit) {
			return nil, err
		}
		return nil, redactConnectionError(err, input.Key)
	}
	key := strings.TrimSpace(input.Key)
	if err := validateConnectionMetadata(next, key); err != nil {
		return nil, err
	}
	if key == "" && NeedsKey(target.Kind) && !s.hasKey(target.ID) {
		return nil, errors.New("enter the API key")
	}
	var previousKey string
	var previousErr error
	if key != "" {
		previousKey, previousErr = keyGet(keyringService, target.ID)
		if previousErr != nil && !errors.Is(previousErr, keyring.ErrNotFound) {
			return nil, redactConnectionError(fmt.Errorf("the OS keyring is unavailable; unlock it before saving the key: %w", previousErr), key, previousKey)
		}
		if err := keySet(keyringService, target.ID, key); err != nil {
			return nil, redactConnectionError(fmt.Errorf("the OS keyring is unavailable; unlock it before saving the key: %w", err), key)
		}
	}
	ensureOneDefault(next)
	if err := s.save(next); err != nil {
		if key != "" {
			restoreCredential(target.ID, previousKey, previousErr)
		}
		return nil, redactConnectionError(fmt.Errorf("saving AI connections: %w", err), key, previousKey)
	}
	return s.views(next), nil
}

func validateConnectionMetadata(records []record, key string) error {
	if key == "" {
		return nil
	}
	for _, record := range records {
		for _, value := range []string{record.ID, record.Kind, record.Label, record.BaseURL, record.Model} {
			if RedactKey(value, key) != value {
				return errors.New("the API key must not be repeated in connection metadata")
			}
		}
	}
	return nil
}

// restoreCredential is best-effort rollback after a failed metadata write.
// The original save error remains the useful error returned to the caller.
func restoreCredential(id, previousKey string, previousErr error) {
	if previousErr == nil && previousKey != "" {
		_ = keySet(keyringService, id, previousKey) // best-effort rollback of the previous key
		return
	}
	_ = keyDelete(keyringService, id) // best-effort rollback of a newly created key
}

func redactConnectionError(err error, keys ...string) error {
	if err == nil {
		return nil
	}
	return errors.New(RedactKeys(err.Error(), keys))
}

// planSave validates input against the current records and returns the next
// list plus the record it writes. It performs no writes.
func planSave(records []record, input ConnectionInput) (next []record, target record, err error) {
	id := strings.TrimSpace(input.ID)
	if id == "" {
		if len(records) >= Limit {
			return nil, record{}, ErrLimit
		}
		rec, err := buildRecord(input, nil)
		if err != nil {
			return nil, record{}, err
		}
		return append(records, rec), rec, nil
	}
	for i := range records {
		if records[i].ID != id {
			continue
		}
		rec, err := buildRecord(input, &records[i])
		if err != nil {
			return nil, record{}, err
		}
		next = append([]record(nil), records...)
		next[i] = rec
		return next, rec, nil
	}
	return nil, record{}, ErrNotFound
}

// buildRecord validates input and produces the next record. existing is nil
// for a new connection; on update, empty input fields inherit the saved values
// and the kind cannot change.
func buildRecord(input ConnectionInput, existing *record) (record, error) {
	kind := strings.TrimSpace(input.Kind)
	var rec record
	if existing != nil {
		if kind == "" {
			kind = existing.Kind
		}
		if existing.Kind != kind {
			return record{}, errors.New("the type of a saved AI connection cannot change; add a new connection instead")
		}
		rec = *existing
	} else {
		id, err := newID()
		if err != nil {
			return record{}, err
		}
		rec.ID = id
	}
	if !IsKnownKind(kind) {
		return record{}, fmt.Errorf("unknown AI connection type %q", kind)
	}
	rec.Kind = kind
	rec.Label = inherit(rec.Label, input.Label)
	rec.Model = inherit(rec.Model, input.Model)
	base := inherit(rec.BaseURL, input.BaseURL)
	if base == "" {
		base = BaseURLFor(kind)
	}
	normalized, err := NormalizeBaseURL(base)
	if err != nil {
		return record{}, err
	}
	rec.BaseURL = normalized
	return rec, nil
}

// Delete deletes a connection and its keyring entry and returns the full
// metadata list. Removing the default promotes the next connection.
func (s *Store) Delete(id string) ([]ConnectionInfo, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := s.load()
	if err != nil {
		return nil, err
	}
	index := -1
	for i := range records {
		if records[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return nil, ErrNotFound
	}
	credential, _ := s.Credential(id)
	if err := keyDelete(keyringService, id); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		if credential == "" {
			return nil, errors.New("removing the API key from the OS keyring failed")
		}
		return nil, redactConnectionError(fmt.Errorf("removing the API key from the OS keyring: %w", err), credential)
	}
	next := make([]record, 0, len(records)-1)
	next = append(next, records[:index]...)
	next = append(next, records[index+1:]...)
	ensureOneDefault(next)
	if err := s.save(next); err != nil {
		return nil, fmt.Errorf("saving AI connections: %w", err)
	}
	return s.views(next), nil
}

// MakeDefault marks id as the only default connection and returns the full list.
func (s *Store) MakeDefault(id string) ([]ConnectionInfo, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := s.load()
	if err != nil {
		return nil, err
	}
	found := false
	for i := range records {
		records[i].Default = records[i].ID == id
		found = found || records[i].Default
	}
	if !found {
		return nil, ErrNotFound
	}
	if err := s.save(records); err != nil {
		return nil, fmt.Errorf("saving AI connections: %w", err)
	}
	return s.views(records), nil
}

// newID returns a random 16-hex-character connection id.
func newID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generating a connection id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
