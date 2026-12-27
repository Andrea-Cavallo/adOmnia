package cookiesync

import (
	"context"
	"time"
)

const (
	// DefaultPort is the first loopback port scanned by the extension.
	DefaultPort = 3199
	// MaxMessageBytes bounds one WebSocket message read from an extension.
	MaxMessageBytes = 4 << 20
	// MaxSnapshotBytes bounds one authoritative cookie snapshot.
	MaxSnapshotBytes = 3 << 20
	// MaxSnapshotCookies bounds the number of cookies in one snapshot.
	MaxSnapshotCookies = 5000
	// MaxDomains bounds the normalized allowlist and claimed domain list.
	MaxDomains = 100
)

const (
	maxPairingBodyBytes = 8 << 10
	maxLogEntries       = 50
	maxSessions         = 16
	tokenBytes          = 24
	requestIDBytes      = 16
	pairingTTL          = 2 * time.Minute
	pairingCooldown     = 20 * time.Second
	writeTimeout        = 10 * time.Second
	readTimeout         = 70 * time.Second
	pingInterval        = 25 * time.Second
	shutdownTimeout     = 3 * time.Second
	storeTimeout        = 10 * time.Second
)

// Config describes a bridge start request. Enabled is retained for compatibility
// with the saved settings shape; calling Start explicitly enables the bridge.
type Config struct {
	Enabled     bool     `json:"enabled"`
	Port        int      `json:"port"`
	Domains     []string `json:"domains"`
	WorkspaceID string   `json:"workspaceId,omitempty"`
}

// Preferences is the persistable portion of the cookie sync settings. Tokens
// are deliberately kept behind TokenStore instead of this JSON structure.
type Preferences struct {
	Enabled bool     `json:"enabled"`
	Port    int      `json:"port,omitempty"`
	Domains []string `json:"domains,omitempty"`
}

// PairRequest is the approval prompt shared with the local user interface.
type PairRequest struct {
	ID          string `json:"id"`
	Browser     string `json:"browser"`
	ExtensionID string `json:"extensionId"`
	Code        string `json:"code"`
	RequestedAt int64  `json:"requestedAt"`
	ExpiresAt   int64  `json:"expiresAt"`
}

// Status is the stable JSON status contract returned to the desktop shell.
type Status struct {
	Enabled          bool        `json:"enabled"`
	Running          bool        `json:"running"`
	Port             int         `json:"port"`
	URL              string      `json:"url"`
	PairingCode      string      `json:"pairingCode"`
	Domains          []string    `json:"domains"`
	Paired           bool        `json:"paired"`
	Connected        bool        `json:"connected"`
	Browser          string      `json:"browser"`
	ExtensionVersion string      `json:"extensionVersion,omitempty"`
	Unreadable       []string    `json:"unreadable"`
	LastContactAt    int64       `json:"lastContactAt"`
	LastSyncAt       int64       `json:"lastSyncAt"`
	LastSyncCount    int         `json:"lastSyncCount"`
	SyncedTotal      int         `json:"syncedTotal"`
	Pending          PairRequest `json:"pending"`
	Log              []LogEntry  `json:"log"`
	Error            string      `json:"error,omitempty"`
}

// LogEntry describes a sync event without carrying cookie values or tokens.
type LogEntry struct {
	ID        string `json:"id"`
	Timestamp int64  `json:"timestamp"`
	Browser   string `json:"browser"`
	Domain    string `json:"domain"`
	Accepted  int    `json:"accepted"`
	Skipped   int    `json:"skipped"`
	Removed   int    `json:"removed"`
	Message   string `json:"message"`
}

// Cookie is the local cookie contract used at the store boundary. ExpiresAt is
// Unix milliseconds; CreatedAt and UpdatedAt are maintained by the store.
type Cookie struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	Domain    string `json:"domain"`
	Path      string `json:"path"`
	ExpiresAt int64  `json:"expiresAt"`
	Session   bool   `json:"session"`
	Secure    bool   `json:"secure"`
	HTTPOnly  bool   `json:"httpOnly"`
	SameSite  string `json:"sameSite"`
	HostOnly  bool   `json:"hostOnly"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

// SyncResult reports the changes made by an authoritative snapshot.
type SyncResult struct {
	Accepted int `json:"accepted"`
	Removed  int `json:"removed"`
}

// CookieChange describes one browser cookie update or removal.
type CookieChange struct {
	WorkspaceID string
	Domains     []string
	Cookie      Cookie
	Removed     bool
}

// PreferencesStore loads and saves only the cookie sync settings section. The
// caller owns merging that section into the application's wider preferences.
type PreferencesStore interface {
	LoadPreferences(ctx context.Context) (Preferences, error)
	SavePreferences(ctx context.Context, preferences Preferences) error
}

// TokenStore loads and saves the pairing capability. SaveToken must protect the
// token at rest. LoadToken may return a legacy plaintext token; hydration calls
// SaveToken once so the store can migrate it to its protected representation.
type TokenStore interface {
	LoadToken(ctx context.Context) (string, error)
	SaveToken(ctx context.Context, token string) error
}

// Store combines the local preference and token persistence contracts.
type Store interface {
	PreferencesStore
	TokenStore
}

// CookieStore applies allowlisted browser state to one workspace. ReplaceCookies
// treats domains as authoritative and removes missing cookies only in that scope.
// ApplyCookieChange reports whether one update or removal changed the store.
type CookieStore interface {
	ReplaceCookies(ctx context.Context, workspaceID string, domains []string, cookies []Cookie) (SyncResult, error)
	ApplyCookieChange(ctx context.Context, change CookieChange) (bool, error)
}

// Dependencies contains the local adapters and the desktop-owned event sink.
// Now is a clock seam for hermetic pairing tests; production leaves it nil.
type Dependencies struct {
	Store   Store
	Cookies CookieStore
	Version string
	Emit    func(Status)
	Now     func() time.Time
}
