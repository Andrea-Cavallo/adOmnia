package oassync

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var sourceURLInText = regexp.MustCompile(`https?://[^\s<>"']+`)

// sourceFetchError retains the cause for errors.Is while keeping URL and
// header credentials out of the text shown by callers.
type sourceFetchError struct {
	operation string
	location  string
	cause     error
	secrets   []string
}

func newSourceFetchError(operation, location string, cause error, secrets []string) error {
	if cause == nil {
		return nil
	}
	return &sourceFetchError{operation: operation, location: redactSourceLocation(location), cause: cause, secrets: secrets}
}

func (e *sourceFetchError) Error() string {
	detail := redactSourceText(e.cause.Error(), e.secrets)
	if detail == "" {
		detail = "request failed"
	}
	return fmt.Sprintf("%s %s: %s", e.operation, e.location, detail)
}

func (e *sourceFetchError) Unwrap() error {
	return e.cause
}

// redactSourceLocation is the fetch-boundary variant of RedactURL. It also
// covers underscore spellings such as api_key without changing the older
// ServerMapping redaction contract.
func redactSourceLocation(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	parsed, err := url.Parse(value)
	if err != nil {
		if strings.Contains(value, "://") {
			return "[invalid URL]"
		}
		return value
	}
	if parsed.Host == "" {
		if parsed.Scheme == "http" || parsed.Scheme == "https" {
			return "[invalid URL]"
		}
		return value
	}
	changed := parsed.User != nil
	parsed.User = nil
	query, queryErr := url.ParseQuery(parsed.RawQuery)
	if queryErr != nil {
		// URL.Query silently drops malformed pairs; remove the whole query instead
		// of risking a credential surviving in a diagnostic location.
		parsed.RawQuery = ""
		parsed.ForceQuery = false
		return parsed.String()
	}
	for key := range query {
		if sensitiveFetchName(key) {
			query.Set(key, secretPlaceholder(key))
			changed = true
		}
	}
	if !changed {
		return value
	}
	parsed.RawQuery = strings.ReplaceAll(strings.ReplaceAll(query.Encode(), "%7B", "{"), "%7D", "}")
	return parsed.String()
}

// sensitiveFetchName recognizes credentials carried by explicit source
// headers, redirects and URL query strings. Keep this separate from
// sensitiveName: the latter is part of the existing ServerMapping wire behavior.
func sensitiveFetchName(key string) bool {
	if sensitiveName(key) {
		return true
	}
	normalized := strings.NewReplacer("-", "", "_", "", " ", "", ".", "").Replace(strings.ToLower(strings.TrimSpace(key)))
	switch normalized {
	case "apikey", "auth", "authentication", "key", "proxyauthorization", "accesskey", "secretaccesskey", "sessiontoken", "signature", "xamzsignature", "xapikey":
		return true
	}
	return strings.Contains(normalized, "signature") || strings.Contains(normalized, "credential")
}

func sourceSecrets(source Source, headers []SourceHeader) []string {
	secrets := []string{}
	add := func(value string) {
		if value != "" {
			secrets = append(secrets, value)
		}
	}
	for _, header := range headers {
		if !sensitiveFetchName(header.Key) {
			continue
		}
		add(header.Value)
		for field := range strings.FieldsSeq(header.Value) {
			if !strings.EqualFold(field, "Bearer") && !strings.EqualFold(field, "Basic") {
				add(field)
			}
		}
	}
	parsed, err := url.Parse(strings.TrimSpace(source.Location))
	if err != nil {
		return secrets
	}
	if parsed.User != nil {
		username := parsed.User.Username()
		password, _ := parsed.User.Password()
		add(username)
		add(password)
		add(base64.StdEncoding.EncodeToString([]byte(username + ":" + password)))
	}
	query, queryErr := url.ParseQuery(parsed.RawQuery)
	if queryErr != nil {
		add(parsed.RawQuery)
		return secrets
	}
	for key, values := range query {
		if !sensitiveFetchName(key) {
			continue
		}
		for _, value := range values {
			add(value)
		}
	}
	return secrets
}

func redactSourceText(text string, secrets []string) string {
	text = sourceURLInText.ReplaceAllStringFunc(text, func(candidate string) string {
		suffix := ""
		for len(candidate) > 0 && strings.ContainsRune(".,;)]", rune(candidate[len(candidate)-1])) {
			suffix = candidate[len(candidate)-1:] + suffix
			candidate = candidate[:len(candidate)-1]
		}
		return redactSourceLocation(candidate) + suffix
	})
	return replaceSourceSecrets(text, secrets)
}

func replaceSourceSecrets(text string, secrets []string) string {
	ordered := append([]string(nil), secrets...)
	slices.SortFunc(ordered, func(left, right string) int { return len(right) - len(left) })
	seen := map[string]bool{}
	for _, secret := range ordered {
		for _, candidate := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
			if candidate == "" || seen[candidate] {
				continue
			}
			seen[candidate] = true
			text = strings.ReplaceAll(text, candidate, "{{redacted}}")
		}
	}
	return text
}
