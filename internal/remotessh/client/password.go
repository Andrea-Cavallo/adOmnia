package client

import (
	"fmt"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/vault"
)

const passwordsFile = "passwords.json"

// savedPassword belongs to an account on a server: after a change of address or user it is not sent any more.
type savedPassword struct {
	Target string `json:"target"`
	Sealed string `json:"sealed"`
}

func (p Profile) target() string {
	return fmt.Sprintf("%q %q %q %d", p.Alias, strings.ToLower(p.Host), p.User, p.Port)
}

// SetPassword keeps the password of a saved profile, encrypted with the key of this computer; "" forgets it.
func (s *Store) SetPassword(p Profile, password string) error {
	var saved *savedPassword
	if password != "" {
		sealed, _, err := vault.Seal(password)
		if err != nil {
			return err
		}
		saved = &savedPassword{Target: p.target(), Sealed: sealed}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setPasswordLocked(p.ID, saved)
}

func (s *Store) setPasswordLocked(id string, password *savedPassword) error {
	all := map[string]savedPassword{}
	if err := s.read(passwordsFile, &all); err != nil {
		return err
	}
	if _, exists := all[id]; !exists && password == nil {
		return nil
	}
	delete(all, id)
	if password != nil {
		all[id] = *password
	}
	return s.write(passwordsFile, all)
}

func (s *Store) sealedPassword(p Profile) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := map[string]savedPassword{}
	if err := s.read(passwordsFile, &all); err != nil || all[p.ID].Target != p.target() {
		return "", err
	}
	return all[p.ID].Sealed, nil
}

// HasPassword reports whether one is saved for this account.
func (s *Store) HasPassword(p Profile) (bool, error) {
	sealed, err := s.sealedPassword(p)
	return sealed != "", err
}

// Password opens the saved password, "" if there is none. Only the backend may see it.
func (s *Store) Password(p Profile) (string, error) {
	sealed, err := s.sealedPassword(p)
	if err != nil || sealed == "" {
		return "", err
	}
	return vault.Open(sealed)
}
