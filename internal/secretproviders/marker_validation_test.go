package secretproviders

import (
	"context"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

func TestResolveTextMarkersRejectsMalformedMarkers(t *testing.T) {
	resolver := envResolver(t, map[string]string{"API_TOKEN": "s3cr3t"}, true)
	valid := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	for _, text := range []string{
		"{{adomniaRef:not-json}}",
		"prefix " + valid + " suffix {{adomniaRef:broken}}",
		"{{adomniaRef:}}",
	} {
		t.Run(text, func(t *testing.T) {
			if _, err := ResolveTextMarkers(context.Background(), resolver, []string{"default"}, text); err == nil {
				t.Fatalf("malformed marker was accepted: %q", text)
			} else if strings.Contains(err.Error(), "s3cr3t") {
				t.Fatalf("resolution error exposed a secret: %v", err)
			}
		})
	}
}

func TestResolveTextMarkersDoesNotResolveSecretContentsRecursively(t *testing.T) {
	nested := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	resolver := envResolver(t, map[string]string{"API_TOKEN": "outer", "NESTED": nested}, true)
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "NESTED"})
	resolved, err := ResolveTextMarkers(context.Background(), resolver, []string{"default"}, marker)
	if err != nil {
		t.Fatal(err)
	}
	if resolved != nested {
		t.Fatalf("secret contents were resolved recursively: %q", resolved)
	}
}
