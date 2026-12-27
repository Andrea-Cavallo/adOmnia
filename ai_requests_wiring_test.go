package main

import (
	"context"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/requests"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

const testResolverEnvironmentsJSON = `{
  "environments": [
    {
      "id": "env-1",
      "name": "Dev",
      "variables": [
        {"id": "v1", "key": "baseUrl", "value": "https://api.example.com", "enabled": true},
        {"id": "v2", "key": "literal", "value": "keep-me", "enabled": true, "type": "secret"},
        {"id": "v3", "key": "vaulted", "value": "vault:ciphertext", "enabled": true},
        {"id": "v4", "key": "marked", "value": "Bearer {{adomniaRef:prov/path#field}}", "enabled": true},
        {"id": "v5", "key": "off", "value": "disabled", "enabled": false}
      ]
    },
    {
      "id": "env-2",
      "name": "Prod",
      "variables": [
        {"id": "v6", "key": "baseUrl", "value": "https://prod.example.com", "enabled": true}
      ]
    }
  ],
  "activeEnvId": "env-2"
}`

func seedResolverEnvironments(t *testing.T) {
	t.Helper()
	openMainTestStorage(t)
	if err := storage.Put("environments", "all", []byte(testResolverEnvironmentsJSON)); err != nil {
		t.Fatalf("seed environments: %v", err)
	}
}

func TestSelectDesktopEnvironment(t *testing.T) {
	file := desktopEnvironmentsFile{
		Environments: []desktopEnvironment{{ID: "env-1"}, {ID: "env-2"}},
		ActiveEnvID:  "env-2",
	}
	selected, err := selectDesktopEnvironment(file, "env-1")
	if err != nil || selected == nil || selected.ID != "env-1" {
		t.Errorf("by id: selected=%v err=%v", selected, err)
	}
	selected, err = selectDesktopEnvironment(file, "")
	if err != nil || selected == nil || selected.ID != "env-2" {
		t.Errorf("active fallback: selected=%v err=%v", selected, err)
	}
	selected, err = selectDesktopEnvironment(desktopEnvironmentsFile{}, "")
	if err != nil || selected != nil {
		t.Errorf("empty file: selected=%v err=%v, want nil/nil", selected, err)
	}
	if _, err := selectDesktopEnvironment(file, "missing"); err == nil {
		t.Error("unknown id: want error")
	}
}

func TestIsSecretEnvValue(t *testing.T) {
	cases := []struct {
		variable desktopEnvVariable
		want     bool
	}{
		{desktopEnvVariable{Value: "plain"}, false},
		{desktopEnvVariable{Value: "vault:abc"}, true},
		{desktopEnvVariable{Value: "Bearer {{adomniaRef:x}}"}, true},
		{desktopEnvVariable{Value: "literal", Type: "secret"}, true},
		{desktopEnvVariable{Value: "  vault:abc  "}, true},
	}
	for _, c := range cases {
		if got := isSecretEnvValue(c.variable); got != c.want {
			t.Errorf("isSecretEnvValue(%+v) = %v, want %v", c.variable, got, c.want)
		}
	}
}

func TestResolveEnvironmentReturnsPlainValuesOnly(t *testing.T) {
	seedResolverEnvironments(t)
	svc := newWiredAIRequests(nil)
	values, err := svc.resolveEnvironment(context.Background(), requests.ResolutionTarget{EnvironmentID: "env-1"})
	if err != nil {
		t.Fatalf("resolve environment: %v", err)
	}
	if len(values) != 1 || values["baseUrl"] != "https://api.example.com" {
		t.Errorf("values = %v, want only the plain enabled baseUrl", values)
	}

	// Empty selection falls back to the active environment.
	values, err = svc.resolveEnvironment(context.Background(), requests.ResolutionTarget{})
	if err != nil {
		t.Fatalf("resolve active environment: %v", err)
	}
	if len(values) != 1 || values["baseUrl"] != "https://prod.example.com" {
		t.Errorf("active values = %v, want prod baseUrl", values)
	}

	// No environment at all is not an error.
	if err := storage.Put("environments", "all", []byte(`{"environments":[],"activeEnvId":null}`)); err != nil {
		t.Fatal(err)
	}
	values, err = svc.resolveEnvironment(context.Background(), requests.ResolutionTarget{})
	if err != nil || len(values) != 0 {
		t.Errorf("no environment: values=%v err=%v, want empty/nil", values, err)
	}
}

func TestResolveSecrets(t *testing.T) {
	seedResolverEnvironments(t)
	svc := newWiredAIRequests(nil)

	// The literal secret variable resolves as-is; the vault reference fails
	// while the vault is locked; the marker fails without a secrets service.
	_, err := svc.resolveSecrets(context.Background(), requests.ResolutionTarget{EnvironmentID: "env-1"})
	if err == nil {
		t.Fatal("want an error while the vault is locked")
	}

	// Without the vault reference, the literal secret is returned for redaction.
	if err := storage.Put("environments", "all", []byte(`{
	  "environments": [{"id": "env-1", "name": "Dev", "variables": [
	    {"id": "v2", "key": "literal", "value": "keep-me", "enabled": true, "type": "secret"}
	  ]}],
	  "activeEnvId": "env-1"
	}`)); err != nil {
		t.Fatal(err)
	}
	secrets, err := svc.resolveSecrets(context.Background(), requests.ResolutionTarget{EnvironmentID: "env-1"})
	if err != nil {
		t.Fatalf("resolve secrets: %v", err)
	}
	if len(secrets) != 1 || secrets["literal"] != "keep-me" {
		t.Errorf("secrets = %v, want the literal secret", secrets)
	}

	// A marker variable without a secrets service is an error, not a silent pass.
	if err := storage.Put("environments", "all", []byte(`{
	  "environments": [{"id": "env-1", "name": "Dev", "variables": [
	    {"id": "v4", "key": "marked", "value": "{{adomniaRef:prov/path#field}}", "enabled": true}
	  ]}],
	  "activeEnvId": "env-1"
	}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.resolveSecrets(context.Background(), requests.ResolutionTarget{EnvironmentID: "env-1"}); err == nil {
		t.Error("marker without secrets service: want error")
	}
}
