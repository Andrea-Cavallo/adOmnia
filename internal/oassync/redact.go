package oassync

import (
	"net/url"
	"regexp"
	"strings"
)

// baseURLKeyPattern matches the variable keys MapServers generates.
var baseURLKeyPattern = regexp.MustCompile(`^baseUrl\d*$`)

// RedactURL strips the userinfo from raw and replaces the value of every
// sensitive query key (token, api-key, password, ...) with a {{placeholder}},
// so a spec server URL never carries credentials into variables or logs.
// URLs that parse without a host, or carry nothing sensitive, are returned
// unchanged.
func RedactURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return raw
	}
	changed := parsed.User != nil
	parsed.User = nil
	values := parsed.Query()
	for key := range values {
		if sensitiveName(key) {
			values.Set(key, secretPlaceholder(key))
			changed = true
		}
	}
	if !changed {
		return raw
	}
	parsed.RawQuery = strings.ReplaceAll(strings.ReplaceAll(values.Encode(), "%7B", "{"), "%7D", "}")
	return parsed.String()
}

// Redacted returns a copy of the mapping with every base URL variable value
// passed through RedactURL. The receiver is not modified; redaction happens at
// the boundary before the mapping is persisted or shown, like the import
// pass it ports.
func (m ServerMapping) Redacted() ServerMapping {
	out := ServerMapping{Variables: redactRows(m.Variables), Operations: make(map[string]OperationServers, len(m.Operations))}
	for operation, servers := range m.Operations {
		servers.Alternatives = redactRows(servers.Alternatives)
		out.Operations[operation] = servers
	}
	return out
}

func redactRows(rows []ServerVariable) []ServerVariable {
	if rows == nil {
		return nil
	}
	out := make([]ServerVariable, len(rows))
	for i, row := range rows {
		out[i] = row
		if baseURLKeyPattern.MatchString(row.Key) {
			out[i].Value = RedactURL(row.Value)
		}
	}
	return out
}

// sensitiveName reports whether a key names a credential: authorization,
// cookie, anything containing token or api-key, and the common secret names.
func sensitiveName(key string) bool {
	if credentialName(key) {
		return true
	}
	key = strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.ToLower(key))
	switch key {
	case "password", "passwd", "clientsecret", "secret", "secretkey", "privatekey", "jwt", "accesstoken", "refreshtoken", "sessionid":
		return true
	}
	return false
}

func credentialName(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	return lower == "authorization" || lower == "cookie" || strings.Contains(lower, "token") || strings.Contains(lower, "api-key") || strings.Contains(lower, "apikey")
}

// secretPlaceholder renders a {{name}} template for a sensitive key, keeping
// only alphanumerics so the result is a valid variable name.
func secretPlaceholder(key string) string {
	var name strings.Builder
	for _, ch := range key {
		if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' {
			name.WriteRune(ch)
		} else {
			name.WriteByte('_')
		}
	}
	return "{{" + defaultString(name.String(), "importSecret") + "}}"
}
