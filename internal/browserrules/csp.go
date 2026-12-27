package browserrules

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// CheckCSP returns a blocking reason when connect-src, or default-src as
// its fallback, does not allow the target for the protected browser origin.
func CheckCSP(req Request, target *url.URL, ctx Context) string {
	if !req.BrowserEnforceCSP {
		return ""
	}
	policy := strings.TrimSpace(req.BrowserCSP)
	if policy == "" {
		return "CSP emulation requires a Content-Security-Policy value"
	}
	if ctx.OriginURL == nil {
		return "CSP emulation requires an http:// or https:// browser Origin"
	}
	sources, directive := cspSourcesForConnect(policy)
	if sources == nil {
		return ""
	}
	if cspSourcesAllow(sources, target, ctx.OriginURL) {
		return ""
	}
	return fmt.Sprintf("request to %s violates %s %s for origin %s", urlOrigin(target), directive, strings.Join(sources, " "), ctx.Origin)
}

func cspSourcesForConnect(policy string) ([]string, string) {
	directives := parseCSPDirectives(policy)
	if sources, ok := directives["connect-src"]; ok {
		return sources, "connect-src"
	}
	if sources, ok := directives["default-src"]; ok {
		return sources, "default-src"
	}
	return nil, ""
}

func parseCSPDirectives(policy string) map[string][]string {
	directives := make(map[string][]string)
	for rawDirective := range strings.SplitSeq(policy, ";") {
		fields := strings.Fields(strings.TrimSpace(rawDirective))
		if len(fields) == 0 {
			continue
		}
		name := strings.ToLower(fields[0])
		if _, exists := directives[name]; exists {
			continue
		}
		directives[name] = fields[1:]
	}
	return directives
}

func cspSourcesAllow(sources []string, target, protectedOrigin *url.URL) bool {
	for _, source := range sources {
		if strings.EqualFold(strings.TrimSpace(source), "'none'") {
			return false
		}
	}
	for _, source := range sources {
		if cspSourceAllows(strings.TrimSpace(source), target, protectedOrigin) {
			return true
		}
	}
	return false
}

func cspSourceAllows(source string, target, protectedOrigin *url.URL) bool {
	if source == "" || target == nil || protectedOrigin == nil {
		return false
	}
	lower := strings.ToLower(source)
	if lower == "'none'" {
		return false
	}
	if source == "*" {
		return target.Scheme == "http" || target.Scheme == "https" || target.Scheme == "ws" || target.Scheme == "wss"
	}
	if lower == "'self'" {
		return cspSelfMatches(protectedOrigin, target)
	}
	if strings.HasPrefix(source, "'") {
		return false
	}
	if strings.HasSuffix(source, ":") && !strings.Contains(source, "://") {
		return cspSchemeMatches(strings.TrimSuffix(source, ":"), target.Scheme)
	}

	sourceScheme := protectedOrigin.Scheme
	sourceHostPort := source
	if strings.HasPrefix(source, "//") {
		source = protectedOrigin.Scheme + ":" + source
	}
	if strings.Contains(source, "://") {
		scheme, rest, ok := strings.Cut(source, "://")
		if !ok || scheme == "" || rest == "" {
			return false
		}
		sourceScheme = strings.ToLower(scheme)
		sourceHostPort = cutCSPPath(rest)
		if sourceHostPort == "" {
			return false
		}
	} else {
		sourceHostPort = cutCSPPath(sourceHostPort)
	}
	if !cspSchemeMatches(sourceScheme, target.Scheme) {
		return false
	}
	sourceHost, sourcePort := splitCSPHostPort(sourceHostPort)
	if sourceHost == "" || !cspHostMatches(sourceHost, target.Hostname()) {
		return false
	}
	if sourcePort == "*" {
		return true
	}
	targetPort := effectivePort(target)
	if sourcePort != "" {
		return targetPort == sourcePort
	}
	return targetPort == defaultPort(target.Scheme)
}

func cutCSPPath(source string) string {
	for _, separator := range []string{"/", "?", "#"} {
		if before, _, found := strings.Cut(source, separator); found {
			return before
		}
	}
	return source
}

func splitCSPHostPort(hostPort string) (string, string) {
	hostPort = strings.TrimSpace(hostPort)
	if hostPort == "" {
		return "", ""
	}
	if host, port, err := net.SplitHostPort(hostPort); err == nil {
		return strings.Trim(host, "[]"), port
	}
	if strings.HasPrefix(hostPort, "[") {
		if end := strings.Index(hostPort, "]"); end >= 0 {
			host := hostPort[1:end]
			rest := hostPort[end+1:]
			if strings.HasPrefix(rest, ":") {
				return host, rest[1:]
			}
			return host, ""
		}
	}
	if i := strings.LastIndex(hostPort, ":"); i > 0 && !strings.Contains(hostPort[:i], ":") {
		return hostPort[:i], hostPort[i+1:]
	}
	return hostPort, ""
}

func cspHostMatches(pattern, host string) bool {
	pattern = strings.ToLower(strings.Trim(pattern, "[]"))
	host = strings.ToLower(strings.Trim(host, "[]"))
	if pattern == "*" {
		return true
	}
	if after, ok := strings.CutPrefix(pattern, "*."); ok {
		base := after
		if base == "" || strings.HasPrefix(base, ".") {
			return false
		}
		suffix := "." + base
		return strings.HasSuffix(host, suffix) && host != base
	}
	return pattern == host
}

func cspSchemeMatches(source, target string) bool {
	source = strings.ToLower(source)
	target = strings.ToLower(target)
	if source == target {
		return true
	}
	if source == "http" && target == "https" {
		return true
	}
	return source == "ws" && target == "wss"
}
