package socketio

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
)

const redactedMarker = "[REDACTED]"

type secretRedactor struct {
	secrets []string
	seen    map[string]struct{}
}

func newSecretRedactor(request ConnectRequest) *secretRedactor {
	redactor := &secretRedactor{seen: make(map[string]struct{})}
	for name, value := range request.Headers {
		if sensitiveName(name) {
			redactor.addHeaderValue(name, value)
		}
	}
	for name, values := range request.Query {
		if sensitiveName(name) {
			for _, value := range values {
				redactor.add(value)
			}
		}
	}
	if parsed, err := url.Parse(request.URL); err == nil {
		redactor.addURL(parsed)
	}
	return redactor
}

func (r *secretRedactor) addHeaderValue(name, value string) {
	r.add(value)
	if !strings.EqualFold(name, "authorization") && !strings.EqualFold(name, "proxy-authorization") {
		return
	}
	parts := strings.Fields(value)
	if len(parts) > 1 {
		r.add(strings.Join(parts[1:], " "))
	}
}

func (r *secretRedactor) addURL(target *url.URL) {
	if target == nil {
		return
	}
	if target.User != nil {
		if password, ok := target.User.Password(); ok {
			r.add(password)
		}
		r.add(target.User.String())
	}
	for name, values := range target.Query() {
		if !sensitiveName(name) {
			continue
		}
		for _, value := range values {
			r.add(value)
		}
	}
}

func (r *secretRedactor) add(value string) {
	if value == "" {
		return
	}
	if _, ok := r.seen[value]; ok {
		return
	}
	r.seen[value] = struct{}{}
	r.secrets = append(r.secrets, value)
}

func (r *secretRedactor) text(value string) string {
	pairs := make([]string, 0, len(r.secrets)*3)
	for _, secret := range r.secrets {
		for _, candidate := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
			if candidate != "" {
				pairs = append(pairs, candidate, redactedMarker)
			}
		}
	}
	if len(pairs) == 0 {
		return value
	}
	return strings.NewReplacer(pairs...).Replace(value)
}

func (r *secretRedactor) headers(headers http.Header) []map[string]string {
	rows := HeadersToList(headers)
	for _, row := range rows {
		name := row["key"]
		if sensitiveName(name) {
			row["value"] = redactedMarker
		} else {
			row["value"] = r.text(row["value"])
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i]["key"] == rows[j]["key"] {
			return rows[i]["value"] < rows[j]["value"]
		}
		return rows[i]["key"] < rows[j]["key"]
	})
	return rows
}

func (r *secretRedactor) url(target *url.URL) string {
	if target == nil {
		return ""
	}
	clone := *target
	query := clone.Query()
	for name := range query {
		if sensitiveName(name) {
			query[name] = []string{redactedMarker}
		}
	}
	clone.RawQuery = query.Encode()
	if clone.User != nil {
		if _, hasPassword := clone.User.Password(); hasPassword {
			clone.User = url.UserPassword(clone.User.Username(), redactedMarker)
		}
	}
	return r.text(DisplayURL(&clone))
}

func sensitiveName(name string) bool {
	normalized := strings.ToLower(strings.TrimSpace(name))
	normalized = strings.ReplaceAll(normalized, "-", "_")
	switch normalized {
	case "authorization", "proxy_authorization", "cookie", "set_cookie", "api_key", "apikey", "x_api_key",
		"auth", "authentication", "authtoken", "key", "sid", "token", "access_token", "accesstoken",
		"auth_token", "x_auth_token", "x_access_token", "x_sidecar_token", "refresh_token", "refreshtoken",
		"id_token", "idtoken", "sessiontoken", "accesskey", "secretkey", "privatekey", "clientsecret",
		"secret", "password", "passwd", "signature", "sig":
		return true
	}
	for part := range strings.SplitSeq(normalized, "_") {
		switch part {
		case "token", "secret", "password", "passwd", "apikey", "signature":
			return true
		}
	}
	return strings.HasSuffix(normalized, "_key")
}
