package collectionfs

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestExportCollectionBlanksAuthSecretsExceptFullVariableRefs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "collection")
	if err := ExportCollection(root, authExportFixture(), ExportOptions{}); err != nil {
		t.Fatal(err)
	}

	collectionAuth := readAuthPayload(t, filepath.Join(root, "collection.json"))
	for _, key := range []string{"token", "oauth2ClientSecret", "oauth2RefreshToken", "awsSecretKey"} {
		requireAuthBlank(t, collectionAuth, key)
	}
	requireAuthValue(t, collectionAuth, "password", "{{password}}")
	requireAuthValue(t, collectionAuth, "awsSessionToken", "{{session}}")
	requireAuthValue(t, collectionAuth, "username", "user")
	requireAuthValue(t, collectionAuth, "awsAccessKeyId", "AKID")

	requests, err := filepath.Glob(filepath.Join(root, "folders", "*.request.json"))
	if err != nil || len(requests) != 1 {
		t.Fatalf("request files = %v, err = %v", requests, err)
	}
	requestAuth := readAuthPayload(t, requests[0])
	for _, key := range []string{"token", "oauth2ClientSecret", "awsSessionToken"} {
		requireAuthBlank(t, requestAuth, key)
	}
	requireAuthValue(t, requestAuth, "password", "{{password}}")
}

func TestExportCollectionPreserveSecretValuesKeepsAuth(t *testing.T) {
	root := filepath.Join(t.TempDir(), "collection")
	if err := ExportCollection(root, authExportFixture(), ExportOptions{PreserveSecretValues: true}); err != nil {
		t.Fatal(err)
	}
	expectations := map[string][]string{
		filepath.Join(root, "collection.json"):                 {"live-{{token}}", "oauth-secret", "refresh-{{refresh}}", "aws-secret"},
		filepath.Join(root, "folders", "001-req.request.json"): {"request-live-{{token}}", "request-oauth", "request-session"},
	}
	for path, secrets := range expectations {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range secrets {
			if !strings.Contains(string(data), secret) {
				t.Errorf("%s does not preserve %q: %s", path, secret, data)
			}
		}
	}
}

func authExportFixture() Collection {
	return Collection{
		ID:   "col-auth",
		Name: "Auth export",
		Auth: requestcontract.Auth{
			Type:               "oauth2",
			Username:           "user",
			Token:              "live-{{token}}",
			Password:           "{{password}}",
			OAuth2ClientSecret: "oauth-secret",
			OAuth2RefreshToken: "refresh-{{refresh}}",
			AWSAccessKeyID:     "AKID",
			AWSSecretKey:       "aws-secret",
			AWSSessionToken:    "{{session}}",
		},
		Children: []Node{{
			ID: "r1", Name: "Req", Type: "request",
			Raw: []byte(`{"id":"r1","name":"Req","type":"request","method":"GET","url":"https://example.test","auth":{"type":"oauth2","token":"request-live-{{token}}","password":"{{password}}","oauth2ClientSecret":"request-oauth","awsSessionToken":"request-session"}}`),
		}},
	}
}

func readAuthPayload(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Auth map[string]any `json:"auth"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	return payload.Auth
}

func requireAuthBlank(t *testing.T, auth map[string]any, key string) {
	t.Helper()
	if value, exists := auth[key]; exists && value != "" {
		t.Errorf("auth %s = %#v, want blank", key, value)
	}
}

func requireAuthValue(t *testing.T, auth map[string]any, key, want string) {
	t.Helper()
	if got := auth[key]; got != want {
		t.Errorf("auth %s = %#v, want %q", key, got, want)
	}
}
