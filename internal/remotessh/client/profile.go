package client

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Profile is a saved connection. It holds no secret: keys stay in ssh-agent or on disk.
// Alias, when set, is a Host from ~/.ssh/config and OpenSSH resolves the rest.
type Profile struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Alias        string `json:"alias,omitempty"`
	Host         string `json:"host,omitempty"`
	User         string `json:"user,omitempty"`
	Port         int    `json:"port,omitempty"`
	IdentityFile string `json:"identityFile,omitempty"`
	Group        string `json:"group,omitempty"`
	// Tags and Color (#rrggbb) only help to find the host.
	Tags  []string `json:"tags,omitempty"`
	Color string   `json:"color,omitempty"`
	// TerminalOnly makes SSH Studio ask the server for nothing but terminals.
	TerminalOnly bool `json:"terminalOnly,omitempty"`
}

var colorPattern = regexp.MustCompile(`^(#[0-9a-fA-F]{6})?$`)

// Validate refuses anything ssh could read as an option or a second argument.
func (p Profile) Validate() error {
	if p.Alias == "" && p.Host == "" {
		return &Error{Code: CodeInvalidProfile, Message: "Enter a host or choose an SSH config alias."}
	}
	for label, value := range map[string]string{"alias": p.Alias, "host": p.Host, "user": p.User} {
		if value == "" {
			continue
		}
		if strings.HasPrefix(value, "-") || strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return &Error{Code: CodeInvalidProfile, Message: "The " + label + " cannot start with '-' or contain spaces or control characters."}
		}
	}
	if strings.ContainsAny(p.User, "@:") || strings.ContainsAny(p.Host, "@/") {
		return &Error{Code: CodeInvalidProfile, Message: "Put the user and the host in their own fields."}
	}
	if p.Port < 0 || p.Port > 65535 {
		return &Error{Code: CodeInvalidProfile, Message: "The port must be between 1 and 65535."}
	}
	if strings.IndexFunc(p.IdentityFile, unicode.IsControl) >= 0 || strings.HasPrefix(p.IdentityFile, "-") {
		return &Error{Code: CodeInvalidProfile, Message: "The identity file path is not valid."}
	}
	if !colorPattern.MatchString(p.Color) {
		return &Error{Code: CodeInvalidProfile, Message: "The color must be like #22b8a8."}
	}
	return nil
}

// Destination is what ssh receives as its host argument.
func (p Profile) Destination() string {
	if p.Alias != "" {
		return p.Alias
	}
	return p.Host
}

// Label is the short user-facing name: user@host:port.
func (p Profile) Label() string {
	label := p.Destination()
	if p.User != "" {
		label = p.User + "@" + label
	}
	if p.Port != 0 && p.Port != 22 {
		label += ":" + strconv.Itoa(p.Port)
	}
	return label
}

// sshArgs are the per-profile options; the destination always comes last after "--".
func (p Profile) sshArgs() []string {
	var args []string
	if p.Port != 0 {
		args = append(args, "-p", strconv.Itoa(p.Port))
	}
	if p.User != "" {
		args = append(args, "-l", p.User)
	}
	if p.IdentityFile != "" {
		args = append(args, "-i", p.IdentityFile, "-o", "IdentitiesOnly=yes")
	}
	return args
}

// Recent is an opened remote folder, kept apart from profiles so clearing one never touches the other.
type Recent struct {
	ProfileID string    `json:"profileId"`
	Label     string    `json:"label"`
	Root      string    `json:"root"`
	OpenedAt  time.Time `json:"openedAt"`
}

const maxRecents = 12

// Store persists profiles and recents as two local JSON files. It never contacts a server.
type Store struct {
	mu  sync.Mutex
	dir string
}

// NewStore keeps files in dir (created on first write).
func NewStore(dir string) *Store { return &Store{dir: dir} }

// Profiles returns saved profiles in insertion order.
func (s *Store) Profiles() ([]Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var profiles []Profile
	return profiles, s.read("profiles.json", &profiles)
}

// sameTarget reports whether both profiles reach the same account on the same server. The identity file
// is how to sign in, not where, so typing a host again with another key updates the saved profile.
func (p Profile) sameTarget(o Profile) bool {
	return p.Alias == o.Alias && strings.EqualFold(p.Host, o.Host) && p.User == o.User && p.Port == o.Port
}

// SaveProfile validates and inserts or replaces by ID. Without an ID it reuses the saved profile of the
// same target, so connecting twice to a typed host keeps one entry.
func (s *Store) SaveProfile(p Profile) (Profile, error) {
	if err := p.Validate(); err != nil {
		return Profile{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var profiles []Profile
	if err := s.read("profiles.json", &profiles); err != nil {
		return Profile{}, err
	}
	i := slices.IndexFunc(profiles, func(x Profile) bool { return x.ID == p.ID || (p.ID == "" && x.sameTarget(p)) })
	if p.ID == "" && i >= 0 {
		p.ID = profiles[i].ID
		p.Name = cmp.Or(p.Name, profiles[i].Name)
		p.Group = cmp.Or(p.Group, profiles[i].Group)
		p.Color = cmp.Or(p.Color, profiles[i].Color)
		if p.Tags == nil {
			p.Tags = profiles[i].Tags
		}
		p.TerminalOnly = p.TerminalOnly || profiles[i].TerminalOnly
	}
	p.ID = cmp.Or(p.ID, newID())
	p.Name = cmp.Or(p.Name, p.Label())
	if i >= 0 {
		profiles[i] = p
	} else {
		profiles = append(profiles, p)
	}
	return p, s.write("profiles.json", profiles)
}

// DeleteProfile removes a profile and its saved password; its recents stay until they age out.
func (s *Store) DeleteProfile(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var profiles []Profile
	if err := s.read("profiles.json", &profiles); err != nil {
		return err
	}
	if err := s.setPasswordLocked(id, nil); err != nil {
		return err
	}
	return s.write("profiles.json", slices.DeleteFunc(profiles, func(x Profile) bool { return x.ID == id }))
}

// Recents returns the most recent first.
func (s *Store) Recents() ([]Recent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var recents []Recent
	return recents, s.read("recents.json", &recents)
}

// AddRecent moves (profile, root) to the front and trims the list.
func (s *Store) AddRecent(r Recent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var recents []Recent
	if err := s.read("recents.json", &recents); err != nil {
		return err
	}
	recents = slices.DeleteFunc(recents, func(x Recent) bool { return x.ProfileID == r.ProfileID && x.Root == r.Root })
	recents = append([]Recent{r}, recents...)
	if len(recents) > maxRecents {
		recents = recents[:maxRecents]
	}
	return s.write("recents.json", recents)
}

// Trusted reports whether the user allowed tools in root on that connection. The connection id covers
// user, host, port and verified host key, so another server at the same address starts untrusted.
func (s *Store) Trusted(connectionID, root string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	trusted := map[string][]string{}
	return s.read("trusted.json", &trusted) == nil && slices.Contains(trusted[connectionID], root)
}

// SetTrusted records or revokes that decision.
func (s *Store) SetTrusted(connectionID, root string, allowed bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	trusted := map[string][]string{}
	if err := s.read("trusted.json", &trusted); err != nil {
		return err
	}
	roots := slices.DeleteFunc(trusted[connectionID], func(x string) bool { return x == root })
	if allowed {
		roots = append(roots, root)
	}
	trusted[connectionID] = roots
	return s.write("trusted.json", trusted)
}

// ToolOverrides are the tool paths the user chose on that server (tool name → absolute remote path).
func (s *Store) ToolOverrides(connectionID string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	hosts := map[string]map[string]string{}
	if err := s.read("tools.json", &hosts); err != nil {
		return nil, err
	}
	if hosts[connectionID] == nil {
		return map[string]string{}, nil
	}
	return hosts[connectionID], nil
}

// SetToolOverrides replaces the choices of one server.
func (s *Store) SetToolOverrides(connectionID string, overrides map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	hosts := map[string]map[string]string{}
	if err := s.read("tools.json", &hosts); err != nil {
		return err
	}
	if len(overrides) == 0 {
		delete(hosts, connectionID)
	} else {
		hosts[connectionID] = overrides
	}
	return s.write("tools.json", hosts)
}

// RunConfigurations are the run configurations saved for a folder of that connection.
func (s *Store) RunConfigurations(connectionID, root string) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	hosts := map[string]map[string][]map[string]any{}
	err := s.read("run-configurations.json", &hosts)
	return hosts[connectionID][root], err
}

// SetRunConfigurations replaces them; the caller removes secret values first.
func (s *Store) SetRunConfigurations(connectionID, root string, configs []map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	hosts := map[string]map[string][]map[string]any{}
	if err := s.read("run-configurations.json", &hosts); err != nil {
		return err
	}
	if hosts[connectionID] == nil {
		hosts[connectionID] = map[string][]map[string]any{}
	}
	hosts[connectionID][root] = configs
	return s.write("run-configurations.json", hosts)
}

// Breakpoints are the breakpoints saved for a folder of that connection.
func (s *Store) Breakpoints(connectionID, root string) (savedBreakpoints, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	hosts := map[string]map[string]savedBreakpoints{}
	err := s.read("breakpoints.json", &hosts)
	return hosts[connectionID][root], err
}

// SetBreakpoints replaces them.
func (s *Store) SetBreakpoints(connectionID, root string, saved savedBreakpoints) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	hosts := map[string]map[string]savedBreakpoints{}
	if err := s.read("breakpoints.json", &hosts); err != nil {
		return err
	}
	if hosts[connectionID] == nil {
		hosts[connectionID] = map[string]savedBreakpoints{}
	}
	hosts[connectionID][root] = saved
	return s.write("breakpoints.json", hosts)
}

func (s *Store) read(name string, target any) error {
	data, err := os.ReadFile(filepath.Join(s.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

func (s *Store) write(name string, value any) error {
	data, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, name+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, name))
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // crypto/rand never fails on supported platforms
	return hex.EncodeToString(b)
}
