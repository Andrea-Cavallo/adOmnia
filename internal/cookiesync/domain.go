package cookiesync

import (
	"math"
	"net"
	"net/url"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/publicsuffix"
)

// NormalizeDomains converts pasted URLs and hostnames to sorted, unique domains.
// Invalid entries are ignored and the result is capped at MaxDomains.
func NormalizeDomains(input []string) []string {
	seen := make(map[string]struct{}, len(input))
	out := make([]string, 0, len(input))
	for _, candidate := range input {
		domain := normalizeDomain(candidate)
		if domain == "" {
			continue
		}
		if _, exists := seen[domain]; exists {
			continue
		}
		seen[domain] = struct{}{}
		out = append(out, domain)
		if len(out) >= MaxDomains {
			break
		}
	}
	sort.Strings(out)
	return out
}

// SyncableDomains returns the normalized allowlist, excluding public suffixes
// that cannot safely represent a cookie owner such as co.uk or github.io.
func SyncableDomains(input []string) []string {
	normalized := NormalizeDomains(input)
	out := make([]string, 0, len(normalized))
	for _, domain := range normalized {
		if IsSyncableDomain(domain) {
			out = append(out, domain)
		}
	}
	return out
}

// IsSyncableDomain reports whether domain can own cookies in the allowlist.
func IsSyncableDomain(domain string) bool {
	domain = normalizeDomain(domain)
	if domain == "" {
		return false
	}
	if domain == "localhost" || net.ParseIP(domain) != nil {
		return true
	}
	if !strings.Contains(domain, ".") {
		return false
	}
	suffix, _ := publicsuffix.PublicSuffix(domain)
	return suffix != domain
}

// DomainAllowed reports whether domain equals or is a subdomain of one of the
// normalized allowlist entries. A suffix without a dot boundary never matches.
func DomainAllowed(domain string, allowed []string) bool {
	domain = strings.Trim(strings.ToLower(strings.TrimSpace(domain)), ".")
	if domain == "" {
		return false
	}
	for _, candidate := range allowed {
		candidate = strings.Trim(strings.ToLower(strings.TrimSpace(candidate)), ".")
		if candidate == "" {
			continue
		}
		if domain == candidate || strings.HasSuffix(domain, "."+candidate) {
			return true
		}
	}
	return false
}

func normalizeDomain(input string) string {
	value := strings.ToLower(strings.TrimSpace(input))
	if value == "" || strings.ContainsAny(value, " \t\r\n\\\"'") {
		return ""
	}
	if strings.Contains(value, "://") {
		parsed, err := url.Parse(value)
		if err != nil || parsed.Hostname() == "" || parsed.User != nil {
			return ""
		}
		value = strings.ToLower(parsed.Hostname())
	}
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "*.")
	value = strings.Trim(value, ".")
	if host, port, err := net.SplitHostPort(value); err == nil {
		if !validPort(port) {
			return ""
		}
		value = host
	}
	if index := strings.IndexAny(value, "/?#"); index >= 0 {
		value = value[:index]
	}
	value = strings.Trim(strings.TrimSpace(value), ".")
	value = strings.TrimPrefix(value, "*.")
	value = strings.Trim(value, ".")
	if value == "" || strings.ContainsAny(value, " \t\r\n/\\?#@\"'") {
		return ""
	}
	if strings.HasPrefix(value, "[") || strings.HasSuffix(value, "]") {
		value = strings.TrimPrefix(strings.TrimSuffix(value, "]"), "[")
	}
	if net.ParseIP(value) != nil {
		return value
	}
	if value != "localhost" && !strings.Contains(value, ".") {
		return ""
	}
	for label := range strings.SplitSeq(value, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return ""
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' {
				return ""
			}
		}
	}
	return value
}

func normalizeWorkspaceID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "__default__"
	}
	return id
}

func cloneStrings(values []string) []string {
	return append([]string{}, values...)
}

func containsString(values []string, want string) bool {
	return slices.Contains(values, want)
}

func sanitizeLabel(value string) string {
	value = strings.TrimSpace(value)
	var out strings.Builder
	for _, r := range value {
		if r < 32 || r == 127 {
			continue
		}
		if out.Len()+utf8.RuneLen(r) > 64 {
			break
		}
		out.WriteRune(r)
	}
	return strings.TrimSpace(out.String())
}

func normalizeSameSite(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "no_restriction", "none":
		return "none"
	case "lax":
		return "lax"
	case "strict":
		return "strict"
	default:
		return ""
	}
}

func cookieFromWire(raw wireCookie) Cookie {
	cookie := Cookie{
		Name:     strings.TrimSpace(raw.Name),
		Value:    raw.Value,
		Domain:   strings.Trim(strings.ToLower(strings.TrimSpace(raw.Domain)), "."),
		Path:     strings.TrimSpace(raw.Path),
		Secure:   raw.Secure,
		HTTPOnly: raw.HTTPOnly,
		SameSite: normalizeSameSite(raw.SameSite),
		HostOnly: raw.HostOnly,
		Session:  raw.Session,
	}
	if cookie.Path == "" {
		cookie.Path = "/"
	} else if !strings.HasPrefix(cookie.Path, "/") {
		cookie.Path = "/" + cookie.Path
	}
	switch {
	case raw.ExpiresAt > 0:
		cookie.ExpiresAt = raw.ExpiresAt
	case raw.ExpirationDate > 0 && !math.IsInf(raw.ExpirationDate, 0) && !math.IsNaN(raw.ExpirationDate) && raw.ExpirationDate < float64(math.MaxInt64/1000):
		cookie.ExpiresAt = int64(raw.ExpirationDate * 1000)
	}
	if cookie.ExpiresAt <= 0 {
		cookie.Session = true
		cookie.ExpiresAt = 0
	}
	return cookie
}

func validCookie(cookie Cookie) bool {
	return cookie.Name != "" && cookie.Domain != "" && !strings.ContainsAny(cookie.Name, "\r\n\x00") && !strings.ContainsAny(cookie.Domain, "\r\n\x00")
}
