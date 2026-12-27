package requests

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

// recordsKey is the single bbolt key holding the JSON array of records, so
// every mutation is one atomic put through the standard storage helpers.
const recordsKey = "requests"

// Store persists saved AI requests. Create one per process: its mutex
// serializes the read-modify-write cycles against the process-global store.
// Records carry no key material, so the store needs no keyring access.
type Store struct {
	mu sync.Mutex
}

// NewStore returns a ready Store.
func NewStore() *Store { return &Store{} }

// load reads every record through storage.Get. A corrupt payload fails the
// whole list rather than silently dropping requests or echoing raw JSON errors.
func (s *Store) load() ([]SavedRequest, error) {
	raw, err := storage.Get(Bucket, recordsKey)
	if err != nil {
		return nil, fmt.Errorf("reading saved AI requests: %w", err)
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var encoded []jsontext.Value
	if err := json.Unmarshal(raw, &encoded); err != nil {
		return nil, errors.New("saved AI requests are corrupt")
	}
	records := make([]SavedRequest, 0, len(encoded))
	for _, rawRecord := range encoded {
		record, err := DecodeSavedRequest([]byte(rawRecord))
		if err != nil {
			return nil, errors.New("saved AI requests are corrupt")
		}
		records = append(records, record)
	}
	return records, nil
}

func (s *Store) save(records []SavedRequest) error {
	if records == nil {
		records = []SavedRequest{}
	}
	data, err := jsonutil.Marshal(records)
	if err != nil {
		return err
	}
	return storage.Put(Bucket, recordsKey, data)
}

// List returns every saved request as a defensive copy.
func (s *Store) List() ([]SavedRequest, error) {
	s.mu.Lock()
	records, err := s.load()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return cloneRequests(records), nil
}

// Find returns one saved request by id as a defensive copy.
func (s *Store) Find(id string) (SavedRequest, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return SavedRequest{}, ErrNotFound
	}
	s.mu.Lock()
	records, err := s.load()
	s.mu.Unlock()
	if err != nil {
		return SavedRequest{}, err
	}
	for _, record := range records {
		if record.ID == id {
			return cloneRequest(record), nil
		}
	}
	return SavedRequest{}, ErrNotFound
}

// Save creates or updates a request and returns the full list. A new request
// beyond Limit fails; on update, the id selects the record, empty scalar fields
// keep their saved values and non-nil slices replace theirs. Validation runs
// before any write, including rejection of unsupported legacy wire features.
func (s *Store) Save(input SavedRequest) ([]SavedRequest, error) {
	if err := validateSupported(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := s.load()
	if err != nil {
		return nil, err
	}
	if err := validateStoredFeatures(records); err != nil {
		return nil, err
	}
	next, err := planSave(records, input)
	if err != nil {
		return nil, err
	}
	if err := s.save(next); err != nil {
		return nil, fmt.Errorf("saving AI requests: %w", err)
	}
	return cloneRequests(next), nil
}

func validateStoredFeatures(records []SavedRequest) error {
	for _, record := range records {
		if err := validateSupported(record); err != nil {
			return errors.New("a saved AI request uses unsupported features; delete it before saving another request")
		}
	}
	return nil
}

// planSave validates input against the current records and returns the next
// list. It performs no writes.
func planSave(records []SavedRequest, input SavedRequest) ([]SavedRequest, error) {
	candidate, err := buildRecord(records, input)
	if err != nil {
		return nil, err
	}
	next := append([]SavedRequest(nil), records...)
	for i := range next {
		if next[i].ID == candidate.ID {
			next[i] = candidate
			return next, nil
		}
	}
	if len(records) >= Limit {
		return nil, ErrLimit
	}
	return append(next, candidate), nil
}

// buildRecord validates input and produces the next record. On update the
// saved values fill the fields the input leaves empty; the id never changes.
func buildRecord(records []SavedRequest, input SavedRequest) (SavedRequest, error) {
	var record SavedRequest
	id := strings.TrimSpace(input.ID)
	for _, existing := range records {
		if existing.ID == id && id != "" {
			record = existing
			break
		}
	}
	if record.ID == "" {
		if id != "" {
			return SavedRequest{}, ErrNotFound
		}
		newID, err := newID()
		if err != nil {
			return SavedRequest{}, err
		}
		record.ID = newID
	}
	if strings.TrimSpace(input.Name) == "" && strings.TrimSpace(record.Name) == "" {
		return SavedRequest{}, errors.New("enter a name for the request")
	}
	record.Name = inherit(record.Name, input.Name)
	record.ConnectionID = inherit(record.ConnectionID, input.ConnectionID)
	record.Provider = inherit(record.Provider, input.Provider)
	record.Model = inherit(record.Model, input.Model)
	record.System = inherit(record.System, input.System)
	if input.TimeoutSec != 0 {
		record.TimeoutSec = input.TimeoutSec
	}
	if input.Messages != nil {
		record.Messages = input.Messages
	}
	if input.Settings != (connections.Settings{}) {
		record.Settings = input.Settings
	}
	if input.Headers != nil {
		record.Headers = input.Headers
	}
	if input.Variables != nil {
		record.Variables = input.Variables
	}
	if err := validateRecord(record); err != nil {
		return SavedRequest{}, err
	}
	return cloneRequest(record), nil
}

// validateRecord checks the saved shape: variable and header keys must be
// usable, and auth-owned headers are refused because the connection owns them
// (the runner strips them again as defense in depth for older records).
func validateRecord(record SavedRequest) error {
	if err := validateSupported(record); err != nil {
		return err
	}
	for _, variable := range record.Variables {
		if variable.Enabled && strings.TrimSpace(variable.Key) == "" {
			return errors.New("a request variable has no name")
		}
	}
	for _, header := range record.Headers {
		key := strings.TrimSpace(header.Key)
		if header.Enabled && key == "" {
			return errors.New("a request header has no name")
		}
		if header.Enabled && isConnectionHeader(key) {
			return fmt.Errorf("the %s header is managed by the AI connection; remove it from the request", key)
		}
	}
	return nil
}

// inherit keeps the saved value when an update leaves the input field empty.
func inherit(saved, input string) string {
	if trimmed := strings.TrimSpace(input); trimmed != "" {
		return trimmed
	}
	return saved
}

// Delete deletes a request and returns the full list.
func (s *Store) Delete(id string) ([]SavedRequest, error) {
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
	next := make([]SavedRequest, 0, len(records)-1)
	next = append(next, records[:index]...)
	next = append(next, records[index+1:]...)
	if err := s.save(next); err != nil {
		return nil, fmt.Errorf("saving AI requests: %w", err)
	}
	return cloneRequests(next), nil
}

func cloneRequests(records []SavedRequest) []SavedRequest {
	out := make([]SavedRequest, len(records))
	for i, record := range records {
		out[i] = cloneRequest(record)
	}
	return out
}

func cloneRequest(record SavedRequest) SavedRequest {
	out := record
	out.Settings = cloneSettings(record.Settings)
	if record.Messages != nil {
		out.Messages = make([]connections.Message, len(record.Messages))
		for i, message := range record.Messages {
			out.Messages[i] = message
			if message.Blocks != nil {
				out.Messages[i].Blocks = append([]connections.Block{}, message.Blocks...)
			}
		}
	}
	if record.Headers != nil {
		out.Headers = append([]connections.Header{}, record.Headers...)
	}
	if record.Variables != nil {
		out.Variables = append([]Variable{}, record.Variables...)
	}
	return out
}

func cloneSettings(settings connections.Settings) connections.Settings {
	out := settings
	if settings.Temperature != nil {
		value := *settings.Temperature
		out.Temperature = &value
	}
	if settings.TopP != nil {
		value := *settings.TopP
		out.TopP = &value
	}
	return out
}

// newID returns a random 16-hex-character request id, like connection ids.
func newID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generating a request id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
