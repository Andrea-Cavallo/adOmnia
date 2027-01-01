package socketio

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestCovProtocolSecretRedactorHeaderMaskingAndOrdering(t *testing.T) {
	redactor := newSecretRedactor(ConnectRequest{Headers: map[string]string{
		"Authorization": "Bearer header-secret",
		"X-Api-Key":     "header-key",
		"X-Normal":      "visible",
	}})
	headers := http.Header{}
	headers.Add("X-Normal", "header-secret")
	headers.Add("X-Normal", "visible")
	headers.Set("Authorization", "Bearer response-secret")
	headers.Set("X-Api-Key", "response-key")

	rows := redactor.headers(headers)
	if len(rows) != 4 {
		t.Fatalf("header rows = %d; want 4", len(rows))
	}
	for _, row := range rows {
		if sensitiveName(row["key"]) && row["value"] != redactedMarker {
			t.Errorf("sensitive header %q = %q; want redaction marker", row["key"], row["value"])
		}
	}
	if rows[0]["key"] != "Authorization" || rows[1]["key"] != "X-Api-Key" || rows[2]["key"] != "X-Normal" || rows[3]["key"] != "X-Normal" {
		t.Fatalf("headers are not sorted by key: %v", rows)
	}
	if rows[2]["value"] != redactedMarker || rows[3]["value"] != "visible" {
		t.Fatalf("equal-key headers are not sorted by value: %v", rows)
	}
	if leaked := fmt.Sprint(rows); strings.Contains(leaked, "header-secret") || strings.Contains(leaked, "response-secret") || strings.Contains(leaked, "response-key") {
		t.Fatalf("header redaction leaked a secret: %s", leaked)
	}
}

func TestCovProtocolSecretRedactorHeaderValuesAndDuplicates(t *testing.T) {
	redactor := newSecretRedactor(ConnectRequest{Headers: map[string]string{
		"Authorization":       "Bearer token with spaces",
		"Proxy-Authorization": "Basic proxy-secret",
		"X-Api-Key":           "key-only",
	}})
	for _, secret := range []string{"token with spaces", "proxy-secret", "key-only"} {
		if got := redactor.text(secret); got != redactedMarker {
			t.Errorf("text(%q) = %q; want redaction marker", secret, got)
		}
	}
	single := newSecretRedactor(ConnectRequest{Headers: map[string]string{"Authorization": "single-auth"}})
	if got := single.text("single-auth"); got != redactedMarker {
		t.Fatalf("single authorization value = %q", got)
	}

	empty := newSecretRedactor(ConnectRequest{})
	empty.add("")
	empty.add("duplicate")
	empty.add("duplicate")
	empty.addURL(nil)
	if len(empty.secrets) != 1 {
		t.Fatalf("secrets after empty and duplicate additions = %v", empty.secrets)
	}
	if got := empty.text("plain text"); got != "plain text" {
		t.Fatalf("text without secrets = %q", got)
	}
}

func TestCovProtocolSecretRedactorURLUserinfoAndQuery(t *testing.T) {
	target := covProtocolParseURL(t, "wss://user:url-pass@example.com/socket.io/?token=url-secret&room=general&token=second-secret")
	original := target.String()
	redactor := newSecretRedactor(ConnectRequest{URL: original})
	got := redactor.url(target)
	for _, secret := range []string{"url-pass", "user:url-pass", "url-secret", "second-secret"} {
		if strings.Contains(got, secret) {
			t.Errorf("redacted URL leaked %q: %s", secret, got)
		}
	}
	if !strings.Contains(got, "room=general") || !strings.Contains(got, "REDACTED") {
		t.Fatalf("redacted URL lost public query or marker: %s", got)
	}
	if target.String() != original {
		t.Fatalf("redactor mutated target URL: %s", target.String())
	}
	if got := redactor.url(nil); got != "" {
		t.Fatalf("nil URL = %q; want empty", got)
	}

	usernameOnly := covProtocolParseURL(t, "https://user@example.com/?room=general")
	usernameRedactor := newSecretRedactor(ConnectRequest{URL: usernameOnly.String()})
	if got := usernameRedactor.url(usernameOnly); !strings.Contains(got, "example.com") {
		t.Fatalf("username-only URL = %q", got)
	}
}

func TestCovProtocolSecretRedactorEscapedText(t *testing.T) {
	secret := "s3cr3t /+"
	redactor := newSecretRedactor(ConnectRequest{Query: url.Values{"token": {secret}}})
	for _, candidate := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
		if got := redactor.text(candidate); got != redactedMarker {
			t.Errorf("text(%q) = %q; want redaction marker", candidate, got)
		}
	}
}

func TestCovProtocolSensitiveNameVariants(t *testing.T) {
	tests := map[string]bool{
		" Authorization ":     true,
		"proxy-authorization": true,
		"X-Api-Key":           true,
		"accessToken":         true,
		"x_custom_token":      true,
		"clientSecret":        true,
		"password":            true,
		"signature":           true,
		"x_key":               true,
		"monkey":              false,
		"keyboard":            false,
		"normal":              false,
	}
	for name, want := range tests {
		if got := sensitiveName(name); got != want {
			t.Errorf("sensitiveName(%q) = %v; want %v", name, got, want)
		}
	}
}
