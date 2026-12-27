package browserrules

import (
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// CookieSitesMatch reports whether origin and target have equivalent cookie
// schemes and the same registrable site. Ports do not affect classification.
func CookieSitesMatch(origin, target *url.URL) bool {
	if origin == nil || target == nil {
		return false
	}
	if cookieSiteScheme(origin.Scheme) != cookieSiteScheme(target.Scheme) {
		return false
	}
	originSite := registrableSite(origin.Hostname())
	targetSite := registrableSite(target.Hostname())
	return originSite != "" && originSite == targetSite
}

// IsCrossSite reports whether cookie rules treat target as cross-site.
// Inactive contexts and contexts without an origin return false.
func (c *Context) IsCrossSite(target *url.URL) bool {
	if c == nil || !c.Active || c.Origin == "" {
		return false
	}
	if c.CrossSiteCookie || c.OriginURL == nil || target == nil {
		return true
	}
	return !CookieSitesMatch(c.OriginURL, target)
}

// CheckCookieSend returns why a stored cookie must not be sent, or an
// empty string when it is allowed. The cookie value is never exposed.
func CheckCookieSend(cookie Cookie, target *url.URL, crossSite bool) string {
	sameSite := normalizeSameSite(cookie.SameSite)
	if sameSite == "none" {
		if !cookie.Secure {
			return fmt.Sprintf("SameSite: cookie %q was not sent because SameSite=None requires the Secure attribute.", cookie.Name)
		}
		if crossSite && target != nil && !IsSecureCookieScheme(target.Scheme) {
			return fmt.Sprintf("SameSite: cookie %q was not sent on this cross-site request because SameSite=None; Secure requires HTTPS.", cookie.Name)
		}
		return ""
	}
	if !crossSite {
		return ""
	}
	switch sameSite {
	case "strict":
		return fmt.Sprintf("SameSite: cookie %q was not sent on this cross-site request because its SameSite attribute is Strict (cross-site requests require SameSite=None; Secure).", cookie.Name)
	case "lax":
		return fmt.Sprintf("SameSite: cookie %q was not sent on this cross-site request because its SameSite attribute is Lax (cross-site requests require SameSite=None; Secure).", cookie.Name)
	default:
		return fmt.Sprintf("SameSite: cookie %q was not sent on this cross-site request because it has no SameSite attribute and browsers default it to Lax (cross-site requests require SameSite=None; Secure).", cookie.Name)
	}
}

// CheckCookieReceive returns why a Set-Cookie value must be ignored,
// or an empty string when allowed. Nil and unnamed cookies return no reason.
func CheckCookieReceive(cookie *Cookie, target *url.URL, crossSite bool) string {
	if cookie == nil || cookie.Name == "" {
		return ""
	}
	sameSite := normalizeSameSite(cookie.SameSite)
	if sameSite == "none" {
		if !cookie.Secure {
			return fmt.Sprintf("SameSite: Set-Cookie %q was ignored because SameSite=None requires the Secure attribute.", cookie.Name)
		}
		if target != nil && !IsSecureCookieScheme(target.Scheme) {
			return fmt.Sprintf("SameSite: Set-Cookie %q was ignored because SameSite=None; Secure requires HTTPS.", cookie.Name)
		}
		return ""
	}
	if !crossSite {
		return ""
	}
	switch sameSite {
	case "strict":
		return fmt.Sprintf("SameSite: Set-Cookie %q was ignored on this cross-site response because its SameSite attribute is Strict (cross-site responses require SameSite=None; Secure).", cookie.Name)
	case "lax":
		return fmt.Sprintf("SameSite: Set-Cookie %q was ignored on this cross-site response because its SameSite attribute is Lax (cross-site responses require SameSite=None; Secure).", cookie.Name)
	default:
		return fmt.Sprintf("SameSite: Set-Cookie %q was ignored on this cross-site response because it has no SameSite attribute and browsers default it to Lax (cross-site responses require SameSite=None; Secure).", cookie.Name)
	}
}

func normalizeSameSite(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "strict", "lax", "none":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return ""
	}
}

func cookieSiteScheme(scheme string) string {
	switch strings.ToLower(scheme) {
	case "http", "ws":
		return "http"
	case "https", "wss":
		return "https"
	default:
		return strings.ToLower(scheme)
	}
}

// IsSecureCookieScheme reports whether the URL scheme is a secure context for
// cookies (https or wss). Send paths use it to withhold Secure cookies from
// plain-http requests when they answer from cookie metadata.
func IsSecureCookieScheme(scheme string) bool {
	return cookieSiteScheme(scheme) == "https"
}

func registrableSite(hostname string) string {
	host := strings.ToLower(strings.TrimSuffix(strings.Trim(hostname, "[]"), "."))
	if host == "" {
		return ""
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap().String()
	}
	if site, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return site
	}
	return host
}
