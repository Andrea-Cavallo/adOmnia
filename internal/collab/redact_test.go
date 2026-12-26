package collab

import (
	jsonv1 "encoding/json"
	"strings"
	"testing"
)

// TestRedactMatchesCamelCaseKeys verifica che i nomi di campo camelCase usati dal
// modello dati frontend (apiKey, clientSecret, accessToken, privateKey, passphrase,
// credential) vengano redatti, mentre i nomi non sensibili restino intatti.
func TestRedactMatchesCamelCaseKeys(t *testing.T) {
	data := jsonv1.RawMessage(`{
		"apiKey": "sk-live-1234567890abcd",
		"clientSecret": "client-secret-value",
		"accessToken": "access-token-value",
		"privateKey": "private-key-value",
		"authToken": "auth-token-value",
		"passphrase": "passphrase-value",
		"credential": "credential-value",
		"signingKey": "signing-key-value",
		"publicName": "keep-me",
		"host": "localhost"
	}`)
	out, _, err := Redact(data)
	if err != nil {
		t.Fatal(err)
	}
	body := string(out)
	for _, secret := range []string{
		"sk-live-1234567890abcd", "client-secret-value", "access-token-value",
		"private-key-value", "auth-token-value", "passphrase-value",
		"credential-value", "signing-key-value",
	} {
		if strings.Contains(body, secret) {
			t.Fatalf("secret %q leaked: %s", secret, body)
		}
	}
	for _, keep := range []string{"keep-me", "localhost"} {
		if !strings.Contains(body, keep) {
			t.Fatalf("non-secret value %q must not be redacted: %s", keep, body)
		}
	}
}
