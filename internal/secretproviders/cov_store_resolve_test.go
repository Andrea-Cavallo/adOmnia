package secretproviders

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

type covStoreMarkerResolver struct {
	configFunc  func(string, string) (secrets.Config, error)
	resolveFunc func(context.Context, string, []secrets.Ref) (map[secrets.Ref]string, error)
}

func (r *covStoreMarkerResolver) Config(workspaceID, providerID string) (secrets.Config, error) {
	if r.configFunc != nil {
		return r.configFunc(workspaceID, providerID)
	}
	return secrets.Config{ID: providerID, Type: secrets.TypeEnv}, nil
}

func (r *covStoreMarkerResolver) Resolve(ctx context.Context, workspaceID string, refs []secrets.Ref) (map[secrets.Ref]string, error) {
	if r.resolveFunc != nil {
		return r.resolveFunc(ctx, workspaceID, refs)
	}
	return map[secrets.Ref]string{}, nil
}

func covStoreInvalidProvider(providerID string) error {
	return &secrets.Error{Kind: secrets.KindInvalidRef, Provider: providerID, Message: "not in this workspace"}
}

func TestCovStoreResolveTextGuards(t *testing.T) {
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	if got, err := resolveText(nilContext, nil, nil, "plain text"); err != nil || got != "plain text" {
		t.Fatalf("marker-free resolveText = %q, %v", got, err)
	}
	if _, err := resolveText(nilContext, nil, nil, marker); err == nil || !strings.Contains(err.Error(), "needs a context") {
		t.Fatalf("nil context error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := resolveText(ctx, nil, nil, marker); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context error = %v", err)
	}
	if _, err := resolveText(context.Background(), nil, nil, marker); err == nil || !strings.Contains(err.Error(), "needs a resolver") {
		t.Fatalf("nil resolver error = %v", err)
	}
}

func TestCovStoreResolveTextGroupsUniqueRefsByWorkspace(t *testing.T) {
	defaultA := secrets.Ref{Provider: "default-provider", Path: "A"}
	teamA := secrets.Ref{Provider: "team-provider", Path: "A"}
	defaultB := secrets.Ref{Provider: "default-provider", Path: "B"}
	text := strings.Join([]string{
		secrets.Marker(defaultA), secrets.Marker(teamA), secrets.Marker(defaultB), secrets.Marker(defaultA),
	}, "|")
	type resolveCall struct {
		workspaceID string
		refs        []secrets.Ref
	}
	var calls []resolveCall
	resolver := &covStoreMarkerResolver{
		configFunc: func(workspaceID, providerID string) (secrets.Config, error) {
			if workspaceID == "default" && providerID == defaultA.Provider || workspaceID == "team" && providerID == teamA.Provider {
				return secrets.Config{ID: providerID, Type: secrets.TypeEnv}, nil
			}
			return secrets.Config{}, covStoreInvalidProvider(providerID)
		},
		resolveFunc: func(_ context.Context, workspaceID string, refs []secrets.Ref) (map[secrets.Ref]string, error) {
			calls = append(calls, resolveCall{workspaceID: workspaceID, refs: slices.Clone(refs)})
			values := make(map[secrets.Ref]string, len(refs))
			for _, ref := range refs {
				values[ref] = workspaceID + ":" + ref.Path
			}
			return values, nil
		},
	}
	resolved, err := ResolveTextMarkers(context.Background(), resolver, []string{"team", "default", "team"}, text)
	if err != nil {
		t.Fatal(err)
	}
	if want := "default:A|team:A|default:B|default:A"; resolved != want {
		t.Fatalf("resolved text = %q, want %q", resolved, want)
	}
	if len(calls) != 2 {
		t.Fatalf("Resolve calls = %+v, want default and team groups", calls)
	}
	if calls[0].workspaceID != "default" || !slices.Equal(calls[0].refs, []secrets.Ref{defaultA, defaultB}) {
		t.Errorf("default group = %+v, want unique default refs in first-seen order", calls[0])
	}
	if calls[1].workspaceID != "team" || !slices.Equal(calls[1].refs, []secrets.Ref{teamA}) {
		t.Errorf("team group = %+v, want team ref", calls[1])
	}
}

func TestCovStoreResolveTextPropagatesResolverFailures(t *testing.T) {
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	t.Run("config failure", func(t *testing.T) {
		configFailure := errors.New("injected config failure")
		resolver := &covStoreMarkerResolver{configFunc: func(string, string) (secrets.Config, error) {
			return secrets.Config{}, configFailure
		}}
		if _, err := ResolveTextMarkers(context.Background(), resolver, []string{"default"}, marker); !errors.Is(err, configFailure) {
			t.Fatalf("config error = %v, want injected failure", err)
		}
	})
	t.Run("resolve failure", func(t *testing.T) {
		resolveFailure := errors.New("injected resolve failure")
		resolver := &covStoreMarkerResolver{resolveFunc: func(context.Context, string, []secrets.Ref) (map[secrets.Ref]string, error) {
			return nil, resolveFailure
		}}
		if _, err := ResolveTextMarkers(context.Background(), resolver, []string{"default"}, marker); !errors.Is(err, resolveFailure) {
			t.Fatalf("resolve error = %v, want injected failure", err)
		}
	})
	t.Run("missing resolved value", func(t *testing.T) {
		resolver := &covStoreMarkerResolver{}
		_, err := ResolveTextMarkers(context.Background(), resolver, []string{"default"}, marker)
		if err == nil || !strings.Contains(err.Error(), "returned no value") {
			t.Fatalf("missing value error = %v", err)
		}
	})
}

func TestCovStoreResolvePayloadMarkersRejectsInvalidJSON(t *testing.T) {
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	resolver := envResolver(t, nil, true)
	tests := []struct {
		name    string
		payload string
		want    string
	}{
		{name: "malformed object", payload: `{"url":` + marker, want: "cannot decode request payload as an object"},
		{name: "array instead of object", payload: `["` + marker + `"]`, want: "cannot decode request payload as an object"},
		{name: "string instead of object", payload: `"` + marker + `"`, want: "cannot decode request payload as an object"},
		{name: "known field has wrong type", payload: `{"url":123,"future":"` + marker + `"}`, want: "cannot decode request payload:"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ResolvePayloadMarkers(context.Background(), resolver, []string{"default"}, test.payload)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("payload error = %v, want text %q", err, test.want)
			}
		})
	}
}

func TestCovStoreResolvePayloadMarkersPropagatesFieldResolutionErrors(t *testing.T) {
	resolver := envResolver(t, map[string]string{"API_TOKEN": "secret"}, true)
	missing := secrets.Marker(secrets.Ref{Provider: "missing", Path: "API_TOKEN"})
	input := `{"method":"GET","url":"` + missing + `","headers":{},"body":""}`
	_, err := ResolvePayloadMarkers(context.Background(), resolver, []string{"default"}, input)
	if err == nil || !strings.Contains(err.Error(), "URL:") {
		t.Fatalf("payload resolution error = %v, want URL field failure", err)
	}
}

func TestCovStoreResolveHTTPRequestMarkersFieldErrors(t *testing.T) {
	if err := ResolveHTTPRequestMarkers(context.Background(), nil, nil, nil); err == nil || !strings.Contains(err.Error(), "needs an HTTP payload") {
		t.Fatalf("nil payload error = %v", err)
	}
	resolver := envResolver(t, map[string]string{"API_TOKEN": "secret"}, true)
	missing := secrets.Marker(secrets.Ref{Provider: "missing", Path: "API_TOKEN"})
	tests := []struct {
		name   string
		want   string
		change func(*httpexec.HTTPExecRequest)
	}{
		{name: "URL", want: "URL:", change: func(payload *httpexec.HTTPExecRequest) { payload.URL = missing }},
		{name: "headers are sorted", want: "header A:", change: func(payload *httpexec.HTTPExecRequest) {
			payload.Headers = map[string]string{"Z": missing, "A": missing}
		}},
		{name: "body", want: "body:", change: func(payload *httpexec.HTTPExecRequest) { payload.Body = missing }},
		{name: "binary body", want: "bodyBase64: linked secret markers are not supported", change: func(payload *httpexec.HTTPExecRequest) {
			payload.BodyBase64 = missing
		}},
		{name: "certificate passphrase", want: "client certificate passphrase:", change: func(payload *httpexec.HTTPExecRequest) {
			payload.ClientCertPassphrase = missing
		}},
		{name: "certificate", want: "client certificate:", change: func(payload *httpexec.HTTPExecRequest) {
			payload.ClientCertPEM = missing
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			payload := httpexec.HTTPExecRequest{URL: "https://example.test", Headers: map[string]string{}}
			test.change(&payload)
			err := ResolveHTTPRequestMarkers(context.Background(), resolver, []string{"default"}, &payload)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("field error = %v, want text %q", err, test.want)
			}
		})
	}
}

func TestCovStoreResolvePayloadMarkersRetainsUnknownFieldsAndEscapesSecrets(t *testing.T) {
	tricky := `quo"te\and`
	resolver := envResolver(t, map[string]string{
		"API_TOKEN": "secret", "CERT_PASS": tricky, "CERT_PEM": "pem-data",
	}, true)
	tokenMarker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	passMarker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "CERT_PASS"})
	certMarker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "CERT_PEM"})
	input := `{"method":"POST","url":"https://example.test","headers":{"X-Token":"` + tokenMarker + `"},"body":"",` +
		`"clientCertPassphrase":"` + passMarker + `","clientCertPem":"` + certMarker + `","futureField":{"keep":true}}`
	resolved, err := ResolvePayloadMarkers(context.Background(), resolver, []string{"default"}, input)
	if err != nil {
		t.Fatal(err)
	}
	var payload httpexec.HTTPExecRequest
	if err := json.Unmarshal([]byte(resolved), &payload); err != nil {
		t.Fatalf("resolved payload is invalid JSON: %v", err)
	}
	if payload.Headers["X-Token"] != "secret" || payload.ClientCertPassphrase != tricky || payload.ClientCertPEM != "pem-data" {
		t.Errorf("resolved payload fields = %+v", payload)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(resolved), &fields); err != nil {
		t.Fatal(err)
	}
	if got := string(fields["futureField"]); got != `{"keep":true}` {
		t.Errorf("unknown field = %s, want retained object", got)
	}
	if secrets.ContainsMarker(resolved) {
		t.Error("resolved payload still contains a linked secret marker")
	}
}

func TestCovStoreMergeResolvedPayloadFieldsErrors(t *testing.T) {
	if _, err := mergeResolvedPayloadFields(map[string]json.RawMessage{}, []byte("{")); err == nil ||
		!strings.Contains(err.Error(), "cannot encode resolved request payload") {
		t.Fatalf("invalid resolved JSON error = %v", err)
	}
	original := map[string]json.RawMessage{"future": json.RawMessage("{")}
	if _, err := mergeResolvedPayloadFields(original, []byte(`{}`)); err == nil {
		t.Fatal("invalid original raw JSON was marshaled without an error")
	}
}
