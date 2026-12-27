package secretproviders

import (
	"context"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

func TestResolveRequestMarkersBeforePayloadBuild(t *testing.T) {
	resolver := envResolver(t, map[string]string{"API_TOKEN": "s3cr3t"}, true)
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	req := requestcontract.Request{
		Method: "POST",
		URL:    "http://example.test/" + marker,
		Headers: []requestcontract.KVRow{
			{Key: "Authorization", Value: "Bearer " + marker, Enabled: true},
		},
		Bodies: []requestcontract.Body{{Type: "raw", Raw: `{"token":"` + marker + `"}`}},
		Auth:   requestcontract.Auth{Type: "bearer", Token: marker},
		Scripts: requestcontract.Scripts{
			Pre: marker,
		},
	}
	vars := map[string]string{"unused": secrets.Marker(secrets.Ref{Provider: "missing", Path: "UNUSED"})}
	if err := ResolveRequestMarkers(context.Background(), resolver, []string{"default"}, &req, vars); err != nil {
		t.Fatal(err)
	}
	if req.Scripts.Pre != marker {
		t.Fatal("script source must not be rewritten")
	}
	if strings.Contains(vars["unused"], "s3cr3t") {
		t.Fatal("unused variable was resolved")
	}
	payload, skip, err := requestcontract.BuildHTTPPayload(req, requestcontract.Options{Vars: vars, DefaultTime: 30000})
	if err != nil || skip != "" {
		t.Fatalf("build resolved payload: skip=%q err=%v", skip, err)
	}
	if payload.Headers["Authorization"] != "Bearer s3cr3t" || !strings.Contains(payload.Body, "s3cr3t") || strings.Contains(payload.URL, "adomniaRef") {
		t.Fatalf("resolved payload = %+v", payload)
	}
}

func TestResolveRequestMarkersUsesReferencedVariables(t *testing.T) {
	resolver := envResolver(t, map[string]string{"API_TOKEN": "s3cr3t"}, true)
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	req := requestcontract.Request{Method: "GET", URL: "http://example.test", Headers: []requestcontract.KVRow{{Key: "X-Token", Value: "{{token}}", Enabled: true}}}
	vars := map[string]string{"token": marker}
	if err := ResolveRequestMarkers(context.Background(), resolver, []string{"default"}, &req, vars); err != nil {
		t.Fatal(err)
	}
	if vars["token"] != "s3cr3t" {
		t.Fatalf("referenced variable = %q", vars["token"])
	}
}

func TestResolveRequestMarkersHonorsCancellation(t *testing.T) {
	resolver := envResolver(t, map[string]string{"API_TOKEN": "s3cr3t"}, true)
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	req := requestcontract.Request{Method: "GET", URL: "http://example.test/" + marker}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ResolveRequestMarkers(ctx, resolver, []string{"default"}, &req, nil); err == nil {
		t.Fatal("cancelled resolution succeeded")
	}
}
