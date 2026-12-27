package browserrules

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// NewContext normalizes the browser origin, derives rule state, and adds fetch
// metadata to headers. It performs no network or cookie-jar operations.
func NewContext(req Request, headers http.Header, target *url.URL, kind Kind) (Context, error) {
	ctx := Context{
		Active:          browserSecurityActive(req),
		EnforceCORS:     req.BrowserEnforceCORS,
		EnforceCSP:      req.BrowserEnforceCSP,
		WithCredentials: req.BrowserWithCredentials,
		CORSRequested:   req.BrowserEnforceCORS,
		Kind:            kind,
	}
	if !ctx.Active {
		return ctx, nil
	}
	if headers == nil {
		return ctx, fmt.Errorf("browser emulation requires non-nil headers")
	}

	origin := strings.TrimSpace(req.BrowserOrigin)
	if origin == "" {
		origin = strings.TrimSpace(headers.Get("Origin"))
	}
	if origin == "" && (ctx.EnforceCORS || ctx.EnforceCSP) {
		return ctx, fmt.Errorf("browser emulation requires an Origin for CORS/CSP checks")
	}
	if origin != "" {
		normalizedOrigin, originURL, err := ParseOrigin(origin)
		if err != nil {
			return ctx, err
		}
		ctx.Origin = normalizedOrigin
		ctx.OriginURL = originURL
		ctx.CrossOrigin = originURL == nil || !browserOriginMatchesTarget(originURL, target, kind)
		ctx.CORSTainted = ctx.CrossOrigin
		ctx.CrossSiteCookie = originURL == nil || !CookieSitesMatch(originURL, target)
		ctx.CrossSiteSeen = ctx.CrossSiteCookie
		headers.Set("Origin", normalizedOrigin)
	}

	if kind == KindFetch {
		if headers.Get("Accept") == "" {
			headers.Set("Accept", "*/*")
		}
		headers.Set("Sec-Fetch-Dest", "empty")
		headers.Set("Sec-Fetch-Mode", "cors")
		headers.Set("Sec-Fetch-Site", ctx.FetchSite())
	}
	if !ctx.CrossOrigin {
		ctx.EnforceCORS = false
	}
	return ctx, nil
}

// ParseOrigin returns the serialized HTTP(S) origin and its parsed URL.
// The string "null" returns a nil URL, and default HTTP(S) ports are removed.
func ParseOrigin(raw string) (string, *url.URL, error) {
	raw = strings.TrimSpace(raw)
	if strings.EqualFold(raw, "null") {
		return "null", nil, nil
	}
	if raw != "" && !strings.Contains(raw, "://") {
		if strings.HasPrefix(raw, "//") {
			raw = "http:" + raw
		} else {
			raw = "http://" + raw
		}
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", nil, fmt.Errorf("invalid browser Origin %q. Use an origin like https://app.example.com", raw)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", nil, fmt.Errorf("invalid browser Origin %q. Use http:// or https://", raw)
	}
	hostname := strings.ToLower(parsed.Hostname())
	if hostname == "" {
		return "", nil, fmt.Errorf("invalid browser Origin %q. Use an origin like https://app.example.com", raw)
	}
	port := parsed.Port()
	if port != "" && port == defaultPort(scheme) {
		port = ""
	}
	host := hostname
	if strings.Contains(hostname, ":") {
		host = "[" + hostname + "]"
	}
	if port != "" {
		host += ":" + port
	}
	origin := &url.URL{Scheme: scheme, Host: host}
	return origin.String(), origin, nil
}

// OriginsMatch reports whether two URLs have the same scheme, host, and effective port.
func OriginsMatch(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		effectivePort(a) == effectivePort(b)
}

func browserSecurityActive(req Request) bool {
	return req.BrowserEmulation || req.BrowserEnforceCORS || req.BrowserEnforceCSP
}

func browserOriginMatchesTarget(origin, target *url.URL, kind Kind) bool {
	if origin == nil || target == nil {
		return false
	}
	if kind == KindHandshake {
		return cspSelfMatches(origin, target)
	}
	return OriginsMatch(origin, target)
}

// FetchSite returns the Sec-Fetch-Site value for the context: none, same-origin,
// same-site or cross-site. Send paths re-evaluate it after every redirect hop.
func (c Context) FetchSite() string {
	switch {
	case c.Origin == "":
		return "none"
	case c.CrossSiteSeen:
		return "cross-site"
	case c.CORSTainted:
		return "same-site"
	default:
		return "same-origin"
	}
}

func cspSelfMatches(protected, target *url.URL) bool {
	if protected == nil || target == nil {
		return false
	}
	if !strings.EqualFold(protected.Hostname(), target.Hostname()) {
		return false
	}
	if effectivePort(protected) != effectivePort(target) {
		return false
	}
	protectedScheme := strings.ToLower(protected.Scheme)
	targetScheme := strings.ToLower(target.Scheme)
	if protectedScheme == targetScheme {
		return true
	}
	switch protectedScheme {
	case "http":
		return targetScheme == "https" || targetScheme == "ws" || targetScheme == "wss"
	case "https":
		return targetScheme == "wss"
	default:
		return false
	}
}

func effectivePort(u *url.URL) string {
	if u == nil {
		return ""
	}
	if port := u.Port(); port != "" {
		return port
	}
	return defaultPort(u.Scheme)
}

func defaultPort(scheme string) string {
	switch strings.ToLower(scheme) {
	case "http", "ws":
		return "80"
	case "https", "wss":
		return "443"
	default:
		return ""
	}
}

func urlOrigin(u *url.URL) string {
	if u == nil {
		return ""
	}
	origin := &url.URL{Scheme: strings.ToLower(u.Scheme), Host: strings.ToLower(u.Host)}
	return origin.String()
}
