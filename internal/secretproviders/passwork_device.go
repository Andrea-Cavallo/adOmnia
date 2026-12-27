package secretproviders

import (
	"errors"
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
	"github.com/zalando/go-keyring"
)

const (
	passworkAccessTokenCredential  = "passworkToken"
	passworkRefreshTokenCredential = "passworkRefreshToken"
	passworkMasterKeyCredential    = "passworkMasterKey"
)

var _ secrets.PassworkDeviceSource = (*Store)(nil)

type passworkDeviceEntry struct {
	workspaceID string
	providerID  string
	binding     string
	device      *secrets.PassworkDevice
}

// PassworkDevice returns the cached device for one exact provider binding.
// The portable resolver uses it for token renewal; replacing any part of the
// binding invalidates the entry and makes callbacks from the old device fail.
func (s *Store) PassworkDevice(workspaceID string, config secrets.Config) *secrets.PassworkDevice {
	if config.Type != secrets.TypePasswork || config.ID == "" {
		return nil
	}
	workspaceID = NormalizeWorkspace(workspaceID)
	key := recordKey(workspaceID, config.ID)
	binding := config.Hash()
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	if s.passworkDevices == nil {
		s.passworkDevices = map[string]*passworkDeviceEntry{}
	}
	if existing := s.passworkDevices[key]; existing != nil && existing.binding == binding {
		return existing.device
	}
	entry := &passworkDeviceEntry{workspaceID: workspaceID, providerID: config.ID, binding: binding}
	entry.device = &secrets.PassworkDevice{
		Read: func() secrets.PassworkCredentials { return s.readPassworkDevice(entry) },
		Save: func(previous, next secrets.PassworkCredentials) error {
			return s.savePassworkDevice(entry, previous, next)
		},
		Observe: func(string, []secrets.Entry) bool {
			return s.readPassworkDevice(entry).AccessToken != ""
		},
	}
	s.passworkDevices[key] = entry
	return entry.device
}

func (s *Store) readPassworkDevice(entry *passworkDeviceEntry) secrets.PassworkCredentials {
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	if !s.passworkDeviceCurrent(entry) {
		return secrets.PassworkCredentials{}
	}
	rec, err := s.loadRecord(entry.workspaceID, entry.providerID)
	if err != nil || rec == nil || !rec.Trusted {
		return secrets.PassworkCredentials{}
	}
	config, err := secrets.ParseConfig(rec.Config)
	if err != nil || config.Hash() != entry.binding {
		return secrets.PassworkCredentials{}
	}
	return s.passworkCredentials(entry.workspaceID, entry.providerID)
}

func (s *Store) passworkCredentials(workspaceID, providerID string) secrets.PassworkCredentials {
	accessToken, _ := s.credentialValue(workspaceID, providerID, passworkAccessTokenCredential)
	refreshToken, _ := s.credentialValue(workspaceID, providerID, passworkRefreshTokenCredential)
	masterKey, _ := s.credentialValue(workspaceID, providerID, passworkMasterKeyCredential)
	return secrets.PassworkCredentials{AccessToken: accessToken, RefreshToken: refreshToken, MasterKey: masterKey}
}

func (s *Store) savePassworkDevice(entry *passworkDeviceEntry, previous, next secrets.PassworkCredentials) error {
	if previous.AccessToken == "" || previous.RefreshToken == "" || next.AccessToken == "" || next.RefreshToken == "" {
		return errors.New("passwork session renewal needs complete old and new token pairs")
	}
	if next.AccessToken == previous.AccessToken || next.RefreshToken == previous.RefreshToken || next.MasterKey != previous.MasterKey {
		return errors.New("passwork session renewal returned an invalid token pair")
	}
	for name, value := range map[string]string{
		passworkAccessTokenCredential:  next.AccessToken,
		passworkRefreshTokenCredential: next.RefreshToken,
		passworkMasterKeyCredential:    next.MasterKey,
	} {
		if problem := secrets.CredentialProblem(name, value); problem != "" {
			return fmt.Errorf("passwork session renewal returned an invalid %s", name)
		}
	}

	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	if !s.passworkDeviceCurrent(entry) {
		return errors.New("passwork connection changed before the renewed session could be saved")
	}
	rec, err := s.loadRecord(entry.workspaceID, entry.providerID)
	if err != nil || rec == nil || !rec.Trusted {
		return errors.New("passwork provider is no longer trusted")
	}
	config, err := secrets.ParseConfig(rec.Config)
	if err != nil || config.Hash() != entry.binding {
		return errors.New("passwork provider settings changed before the renewed session could be saved")
	}
	if current := s.passworkCredentials(entry.workspaceID, entry.providerID); current != previous {
		return errors.New("passwork credentials changed before the renewed session could be saved")
	}
	if err := s.writeRenewedPassworkSession(entry, rec, previous, next); err != nil {
		return err
	}
	return nil
}

func (s *Store) writeRenewedPassworkSession(entry *passworkDeviceEntry, rec *record, previous, next secrets.PassworkCredentials) error {
	workspaceID, providerID := entry.workspaceID, entry.providerID
	if err := keySet(keyringService, credentialUser(workspaceID, providerID, passworkAccessTokenCredential), next.AccessToken); err != nil {
		return fmt.Errorf("save renewed Passwork access token: %w", err)
	}
	if err := keySet(keyringService, credentialUser(workspaceID, providerID, passworkRefreshTokenCredential), next.RefreshToken); err != nil {
		rollback := s.restoreCredential(workspaceID, providerID, passworkAccessTokenCredential, previous.AccessToken, true)
		if rollback != nil {
			s.invalidatePassworkDeviceEntry(entry)
		}
		return errors.Join(fmt.Errorf("save renewed Passwork refresh token: %w", err), rollback)
	}
	for _, name := range []string{passworkAccessTokenCredential, passworkRefreshTokenCredential} {
		if !containsCredentialName(rec.CredentialNames, name) {
			rec.CredentialNames = append(rec.CredentialNames, name)
		}
	}
	if err := s.saveRecord(workspaceID, providerID, *rec); err != nil {
		rollback := errors.Join(
			s.restoreCredential(workspaceID, providerID, passworkAccessTokenCredential, previous.AccessToken, true),
			s.restoreCredential(workspaceID, providerID, passworkRefreshTokenCredential, previous.RefreshToken, true),
		)
		if rollback != nil {
			s.invalidatePassworkDeviceEntry(entry)
		}
		return errors.Join(err, rollback)
	}
	return nil
}

func (s *Store) passworkDeviceCurrent(entry *passworkDeviceEntry) bool {
	s.sessionMu.RLock()
	defer s.sessionMu.RUnlock()
	current := s.passworkDevices[recordKey(entry.workspaceID, entry.providerID)]
	return current == entry && current.binding == entry.binding
}

func (s *Store) invalidatePassworkDevice(workspaceID, providerID string) {
	s.sessionMu.Lock()
	delete(s.passworkDevices, recordKey(workspaceID, providerID))
	s.sessionMu.Unlock()
}

func (s *Store) invalidatePassworkDeviceEntry(entry *passworkDeviceEntry) {
	s.sessionMu.Lock()
	key := recordKey(entry.workspaceID, entry.providerID)
	if s.passworkDevices[key] == entry {
		delete(s.passworkDevices, key)
	}
	s.sessionMu.Unlock()
}

// ClearPassworkSessions invalidates all cached Passwork devices. It waits for
// an in-flight credential compare-and-swap before dropping the map entries.
func (s *Store) ClearPassworkSessions() {
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	s.sessionMu.Lock()
	s.passworkDevices = map[string]*passworkDeviceEntry{}
	s.sessionMu.Unlock()
}

func (s *Store) restoreCredential(workspaceID, providerID, name, value string, existed bool) error {
	user := credentialUser(workspaceID, providerID, name)
	if existed && value != "" {
		if err := keySet(keyringService, user, value); err != nil {
			return fmt.Errorf("restore credential %s: %w", name, err)
		}
		return nil
	}
	if err := keyDelete(keyringService, user); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("restore credential %s: %w", name, err)
	}
	return nil
}
