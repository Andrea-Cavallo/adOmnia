package browserrules

import "net/url"

// Request is the browser-emulation portion of a request. Its JSON names match
// the existing request contract so an adapter can decode it without a migration.
type Request struct {
	BrowserEmulation       bool   `json:"browserEmulation"`
	BrowserOrigin          string `json:"browserOrigin"`
	BrowserWithCredentials bool   `json:"browserWithCredentials"`
	BrowserEnforceCORS     bool   `json:"browserEnforceCORS"`
	BrowserEnforceCSP      bool   `json:"browserEnforceCSP"`
	BrowserCSP             string `json:"browserCSP"`
}

// Cookie is the persisted cookie contract used by same-site rule evaluation.
// Values are never included in rule warnings or errors.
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

// Kind identifies the browser operation whose origin rules are being evaluated.
type Kind int

const (
	// KindFetch applies fetch and CORS origin matching.
	KindFetch Kind = iota
	// KindHandshake applies the WebSocket handshake's CSP self matching.
	KindHandshake
)

// Context is the rule state produced by NewContext.
// Redirect and cookie-jar ownership stay with the caller.
type Context struct {
	Active          bool
	EnforceCORS     bool
	EnforceCSP      bool
	WithCredentials bool
	Origin          string
	OriginURL       *url.URL
	CrossOrigin     bool
	CORSRequested   bool
	CORSTainted     bool
	CrossSiteSeen   bool
	CrossSiteCookie bool
	Kind            Kind
}
