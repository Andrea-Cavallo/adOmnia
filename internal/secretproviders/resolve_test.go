package secretproviders

import (
	"context"
	json "encoding/json/v2"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

type fakeSource struct {
	configs []secrets.Config
	trusted bool
}

func (f *fakeSource) Providers(string) ([]secrets.Config, error) { return f.configs, nil }
func (f *fakeSource) Trusted(string, secrets.Config) bool        { return f.trusted }
func (f *fakeSource) Credentials(string, string) secrets.Credentials {
	return func(string) (string, bool) { return "", false }
}

func envResolver(t *testing.T, values map[string]string, trusted bool) *secrets.Resolver {
	t.Helper()
	source := &fakeSource{
		configs: []secrets.Config{{
			ID: "envprod", Type: secrets.TypeEnv,
			CacheTTL: secrets.DefaultCacheTTL, Timeout: secrets.DefaultTimeout,
		}},
		trusted: trusted,
	}
	return secrets.NewResolver(source, secrets.Environment{
		Getenv: func(name string) (string, bool) {
			value, ok := values[name]
			return value, ok
		},
	})
}

func TestResolveTextMarkers(t *testing.T) {
	resolver := envResolver(t, map[string]string{"API_TOKEN": "s3cr3t"}, true)
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	if !strings.HasPrefix(marker, "{{adomniaRef:") {
		t.Fatalf("marker prefix = %q", marker)
	}
	out, err := ResolveTextMarkers(context.Background(), resolver, []string{"default"}, "Bearer "+marker)
	if err != nil {
		t.Fatal(err)
	}
	if out != "Bearer s3cr3t" {
		t.Fatalf("resolved = %q", out)
	}
}

func TestResolveTextMarkersUnknownProvider(t *testing.T) {
	resolver := envResolver(t, map[string]string{"API_TOKEN": "s3cr3t"}, true)
	marker := secrets.Marker(secrets.Ref{Provider: "nope", Path: "API_TOKEN"})
	if _, err := ResolveTextMarkers(context.Background(), resolver, []string{"default"}, marker); err == nil ||
		!strings.Contains(err.Error(), `no secret provider "nope"`) {
		t.Fatalf("error = %v", err)
	}
}

func TestResolveTextMarkersUntrusted(t *testing.T) {
	resolver := envResolver(t, map[string]string{"API_TOKEN": "s3cr3t"}, false)
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	if _, err := ResolveTextMarkers(context.Background(), resolver, []string{"default"}, marker); err == nil {
		t.Fatal("untrusted provider must fail resolution")
	}
}

func TestResolvePayloadMarkers(t *testing.T) {
	tricky := `quo"te\and`
	resolver := envResolver(t, map[string]string{"API_TOKEN": "s3cr3t", "TRICKY": tricky}, true)
	tokenMarker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	trickyMarker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "TRICKY"})

	payload := httpexec.HTTPExecRequest{
		Method: "POST",
		URL:    "http://api.test/items",
		Headers: map[string]string{
			"Authorization": "Bearer " + tokenMarker,
		},
		Body: `{"token":"` + tokenMarker + `","tricky":"` + trickyMarker + `"}`,
	}
	raw, err := jsonutil.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := ResolvePayloadMarkers(context.Background(), resolver, []string{"default"}, string(raw))
	if err != nil {
		t.Fatal(err)
	}
	var got httpexec.HTTPExecRequest
	if err := json.Unmarshal([]byte(resolved), &got); err != nil {
		t.Fatalf("resolved payload is not valid JSON: %v", err)
	}
	if got.Headers["Authorization"] != "Bearer s3cr3t" {
		t.Errorf("header = %q", got.Headers["Authorization"])
	}
	if !strings.Contains(got.Body, `"token":"s3cr3t"`) {
		t.Errorf("body = %q", got.Body)
	}
	if !strings.Contains(got.Body, tricky) {
		t.Errorf("tricky secret must survive JSON re-encoding, body = %q", got.Body)
	}
	if secrets.ContainsMarker(resolved) {
		t.Error("no marker may remain in the resolved payload")
	}
}

func TestResolvePayloadMarkersFastPath(t *testing.T) {
	resolver := envResolver(t, nil, true)
	raw := `{"method":"GET","url":"http://api.test","headers":{},"body":""}`
	out, err := ResolvePayloadMarkers(context.Background(), resolver, nil, raw)
	if err != nil {
		t.Fatal(err)
	}
	if out != raw {
		t.Error("payloads without markers must pass through unchanged")
	}
}

func TestOrderedWorkspacesPrefersDefault(t *testing.T) {
	ordered := orderedWorkspaces([]string{"team-b", "default", "team-a", "team-b"})
	want := []string{"default", "team-b", "team-a"}
	if len(ordered) != len(want) {
		t.Fatalf("ordered = %v", ordered)
	}
	for i := range want {
		if ordered[i] != want[i] {
			t.Fatalf("ordered = %v, want %v", ordered, want)
		}
	}
}
