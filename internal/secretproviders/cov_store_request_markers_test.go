package secretproviders

import (
	"context"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

// nilContext is the nil context the guards under test must reject; a literal nil trips SA1012.
var nilContext context.Context

func covStoreAssertMarkerTargets(t *testing.T, got []requestMarkerTarget, wantLabels, wantValues []string) {
	t.Helper()
	if len(got) != len(wantLabels) || len(got) != len(wantValues) {
		t.Fatalf("target count = %d, want labels %v and values %v", len(got), wantLabels, wantValues)
	}
	for index := range got {
		if got[index].label != wantLabels[index] {
			t.Errorf("target %d label = %q, want %q", index, got[index].label, wantLabels[index])
		}
		if got[index].target == nil {
			t.Errorf("target %d has a nil value pointer", index)
			continue
		}
		if *got[index].target != wantValues[index] {
			t.Errorf("target %d value = %q, want %q", index, *got[index].target, wantValues[index])
		}
	}
}

func TestCovStoreAppendBodyTargetsSelectsOnlyActiveSupportedFields(t *testing.T) {
	tests := []struct {
		name       string
		req        requestcontract.Request
		wantLabels []string
		wantValues []string
	}{
		{name: "negative active index", req: requestcontract.Request{ActiveBodyIdx: -1, Bodies: []requestcontract.Body{{Type: "raw", Raw: "ignored"}}}},
		{name: "active index beyond bodies", req: requestcontract.Request{ActiveBodyIdx: 1, Bodies: []requestcontract.Body{{Type: "raw", Raw: "ignored"}}}},
		{
			name: "raw active body",
			req: requestcontract.Request{ActiveBodyIdx: 1, Bodies: []requestcontract.Body{
				{Type: "raw", Raw: "inactive"},
				{Type: "raw", Raw: "active-raw"},
			}},
			wantLabels: []string{"body"}, wantValues: []string{"active-raw"},
		},
		{
			name: "urlencoded enabled form rows",
			req: requestcontract.Request{Bodies: []requestcontract.Body{{Type: "urlencoded", Form: []requestcontract.KVRow{
				{Key: "form-key", Value: "form-value", Enabled: true},
				{Key: "disabled-key", Value: "disabled-value", Enabled: false},
			}}}},
			wantLabels: []string{"form name", "form value"}, wantValues: []string{"form-key", "form-value"},
		},
		{
			name: "formdata enabled form rows",
			req: requestcontract.Request{Bodies: []requestcontract.Body{{Type: "formdata", Form: []requestcontract.KVRow{
				{Key: "upload-key", Value: "upload-value", Enabled: true},
			}}}},
			wantLabels: []string{"form name", "form value"}, wantValues: []string{"upload-key", "upload-value"},
		},
		{
			name: "graphql fields",
			req: requestcontract.Request{Bodies: []requestcontract.Body{{
				Type: "graphql", Raw: "query-body", GraphqlVariables: "variables-body", GraphqlOperationName: "operation-body",
			}}},
			wantLabels: []string{"GraphQL query", "GraphQL variables", "GraphQL operation name"},
			wantValues: []string{"query-body", "variables-body", "operation-body"},
		},
		{name: "unknown body type", req: requestcontract.Request{Bodies: []requestcontract.Body{{Type: "binary", Raw: "ignored"}}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := appendBodyTargets(nil, &test.req)
			covStoreAssertMarkerTargets(t, got, test.wantLabels, test.wantValues)
		})
	}
}

func TestCovStoreAppendAuthTargetsSelectsExactFields(t *testing.T) {
	base := requestcontract.Auth{
		Token: "token", Username: "username", Password: "password",
		OAuth2TokenURL: "token-url", OAuth2ClientID: "client-id", OAuth2ClientSecret: "client-secret",
		OAuth2Scope: "scope", OAuth2RefreshToken: "refresh-token",
		AWSAccessKeyID: "access-key", AWSSecretKey: "secret-key", AWSRegion: "region",
		AWSService: "service", AWSSessionToken: "session-token",
	}
	tests := []struct {
		name       string
		authType   string
		wantLabels []string
		wantValues []string
	}{
		{name: "bearer", authType: "bearer", wantLabels: []string{"bearer token"}, wantValues: []string{"token"}},
		{name: "basic", authType: "basic", wantLabels: []string{"basic auth username", "basic auth password"}, wantValues: []string{"username", "password"}},
		{name: "api key", authType: "apikey", wantLabels: []string{"API key name", "API key"}, wantValues: []string{"username", "token"}},
		{
			name: "oauth2", authType: "oauth2",
			wantLabels: []string{
				"OAuth2 token URL", "OAuth2 client ID", "OAuth2 client secret", "OAuth2 scope",
				"OAuth2 refresh token", "OAuth2 username", "OAuth2 password",
			},
			wantValues: []string{"token-url", "client-id", "client-secret", "scope", "refresh-token", "username", "password"},
		},
		{
			name: "aws4", authType: "aws4",
			wantLabels: []string{"AWS4 access key", "AWS4 secret key", "AWS4 region", "AWS4 service", "AWS4 session token"},
			wantValues: []string{"access-key", "secret-key", "region", "service", "session-token"},
		},
		{name: "unsupported auth", authType: "digest"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			auth := base
			auth.Type = test.authType
			got := appendAuthTargets(nil, &auth)
			covStoreAssertMarkerTargets(t, got, test.wantLabels, test.wantValues)
		})
	}
}

func TestCovStoreResolveRequestMarkersGuardsAndFastPaths(t *testing.T) {
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	if err := ResolveRequestMarkers(context.Background(), nil, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "needs a request") {
		t.Fatalf("nil request error = %v", err)
	}

	t.Run("unreferenced marker variable and disabled fields are ignored", func(t *testing.T) {
		req := &requestcontract.Request{
			URL: "https://example.test",
			Headers: []requestcontract.KVRow{
				{Key: "X-Disabled", Value: marker, Enabled: false},
			},
			Bodies:        []requestcontract.Body{{Type: "raw", Raw: marker}},
			ActiveBodyIdx: -1,
		}
		vars := map[string]string{"unused": marker}
		if err := ResolveRequestMarkers(nilContext, nil, nil, req, vars); err != nil {
			t.Fatalf("marker-free active targets returned an error: %v", err)
		}
		if vars["unused"] != marker || req.Headers[0].Value != marker || req.Bodies[0].Raw != marker {
			t.Error("fast path modified ignored markers")
		}
	})

	t.Run("referenced plain variable needs no resolver", func(t *testing.T) {
		req := &requestcontract.Request{URL: "https://example.test/{{token}}"}
		vars := map[string]string{"token": "plain"}
		if err := ResolveRequestMarkers(nilContext, nil, nil, req, vars); err != nil {
			t.Fatalf("plain referenced variable returned an error: %v", err)
		}
	})

	t.Run("marker needs context", func(t *testing.T) {
		req := &requestcontract.Request{URL: marker}
		resolver := envResolver(t, map[string]string{"API_TOKEN": "secret"}, true)
		if err := ResolveRequestMarkers(nilContext, resolver, nil, req, nil); err == nil || !strings.Contains(err.Error(), "needs a context") {
			t.Fatalf("nil context error = %v", err)
		}
	})

	t.Run("marker needs resolver", func(t *testing.T) {
		req := &requestcontract.Request{URL: marker}
		if err := ResolveRequestMarkers(context.Background(), nil, nil, req, nil); err == nil || !strings.Contains(err.Error(), "needs a resolver") {
			t.Fatalf("nil resolver error = %v", err)
		}
	})
}

func TestCovStoreResolveRequestMarkersWrapsVariableAndTargetErrors(t *testing.T) {
	resolver := envResolver(t, map[string]string{"API_TOKEN": "secret"}, true)
	missing := secrets.Marker(secrets.Ref{Provider: "missing", Path: "API_TOKEN"})
	t.Run("variable", func(t *testing.T) {
		req := &requestcontract.Request{URL: "https://example.test/{{token}}"}
		vars := map[string]string{"token": missing}
		err := ResolveRequestMarkers(context.Background(), resolver, []string{"default"}, req, vars)
		if err == nil || !strings.Contains(err.Error(), "variable token:") {
			t.Fatalf("variable resolution error = %v", err)
		}
	})
	t.Run("request target", func(t *testing.T) {
		req := &requestcontract.Request{URL: missing}
		err := ResolveRequestMarkers(context.Background(), resolver, []string{"default"}, req, nil)
		if err == nil || !strings.Contains(err.Error(), "URL:") {
			t.Fatalf("target resolution error = %v", err)
		}
	})
}

func TestCovStoreResolveRequestMarkersSkipsPlainVariablesDuringResolution(t *testing.T) {
	resolver := envResolver(t, map[string]string{"API_TOKEN": "secret"}, true)
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	req := &requestcontract.Request{URL: "https://example.test/{{plain}}/{{token}}"}
	vars := map[string]string{"plain": "value", "token": marker}
	if err := ResolveRequestMarkers(context.Background(), resolver, []string{"default"}, req, vars); err != nil {
		t.Fatal(err)
	}
	if vars["plain"] != "value" || vars["token"] != "secret" {
		t.Errorf("resolved variables = %v, want plain value and resolved token", vars)
	}
}
