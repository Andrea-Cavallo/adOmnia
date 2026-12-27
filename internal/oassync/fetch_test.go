package oassync

import (
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

const fetchTestDocument = `{"openapi":"3.0.3","info":{"title":"Pets"},"paths":{}}`

type fetchRoundTripFunc func(*http.Request) (*http.Response, error)

func (f fetchRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestFetchURLSendsExplicitHeadersAndRedactsLocation(t *testing.T) {
	seen := make(chan http.Header, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		seen <- request.Header.Clone()
		_, _ = w.Write([]byte(fetchTestDocument))
	}))
	defer server.Close()

	source := Source{Kind: SourceKindURL, Location: server.URL + "/spec.json?token=url-secret&api_key=key-secret"}
	options := FetchOptions{Headers: []SourceHeader{
		{Key: "Authorization", Value: "Bearer header-secret", Enabled: true},
		{Key: "X-Disabled", Value: "do-not-send", Enabled: false},
		{Key: "X-Normal", Value: "kept", Enabled: true},
	}}
	document, err := FetchURL(t.Context(), source, options)
	if err != nil {
		t.Fatalf("FetchURL: %v", err)
	}
	if document.Content != fetchTestDocument {
		t.Fatalf("content = %q", document.Content)
	}
	header := <-seen
	if header.Get("Authorization") != "Bearer header-secret" || header.Get("X-Normal") != "kept" {
		t.Fatalf("explicit headers = %v", header)
	}
	if header.Get("X-Disabled") != "" || !strings.Contains(header.Get("Accept"), "application/json") {
		t.Fatalf("disabled or Accept header = %v", header)
	}
	for _, secret := range []string{"url-secret", "key-secret", "header-secret"} {
		if strings.Contains(document.Location, secret) {
			t.Fatalf("location kept %q: %s", secret, document.Location)
		}
	}
	if !strings.Contains(document.Location, "token={{token}}") || !strings.Contains(document.Location, "api_key={{api_key}}") {
		t.Fatalf("redacted location = %s", document.Location)
	}
	if got := source.Redacted().Location; strings.Contains(got, "url-secret") || strings.Contains(got, "key-secret") {
		t.Fatalf("Source.Redacted = %s", got)
	}
	if !strings.Contains(source.Location, "url-secret") || source.Location == source.Redacted().Location {
		t.Fatal("Redacted modified the original source")
	}
}

func TestFetchURLCapsResponseBody(t *testing.T) {
	t.Run("declared content length", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", strconv.Itoa(MaxURLSourceBytes+1))
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		_, err := FetchURL(t.Context(), Source{Kind: SourceKindURL, Location: server.URL}, FetchOptions{})
		if err == nil || !strings.Contains(err.Error(), "32 MiB") {
			t.Fatalf("cap error = %v", err)
		}
	})

	t.Run("chunked body", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat("x", MaxURLSourceBytes+1)))
		}))
		defer server.Close()
		document, err := FetchURL(t.Context(), Source{Kind: SourceKindURL, Location: server.URL, PinnedVersion: "v1"}, FetchOptions{})
		if err == nil || !strings.Contains(err.Error(), "32 MiB") || document.Content != "" {
			t.Fatalf("chunked cap result = %+v, %v", document, err)
		}
	})
}

func TestFetchURLPolicyBlocksBeforeNetwork(t *testing.T) {
	var calls atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Store(true)
		_, _ = w.Write([]byte(fetchTestDocument))
	}))
	defer server.Close()
	var category, host string
	options := FetchOptions{
		Client: server.Client(),
		AllowNetwork: func(gotCategory, gotHost string) error {
			category, host = gotCategory, gotHost
			return netpolicy.ErrOffline
		},
	}
	_, err := FetchURL(t.Context(), Source{Kind: SourceKindURL, Location: server.URL}, options)
	if !errors.Is(err, netpolicy.ErrOffline) {
		t.Fatalf("policy error = %v", err)
	}
	if calls.Load() {
		t.Fatal("the server was contacted despite the policy denial")
	}
	if category != sourceNetworkCategory || host == "" {
		t.Fatalf("policy call = %q, %q", category, host)
	}
}

func TestFetchURLRedirectStripsCredentials(t *testing.T) {
	type captured struct {
		header http.Header
		query  url.Values
	}
	seen := make(chan captured, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		seen <- captured{header: request.Header.Clone(), query: request.URL.Query()}
		_, _ = w.Write([]byte(fetchTestDocument))
	}))
	defer target.Close()
	sourceServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		http.Redirect(w, request, target.URL+"/final?token=redirect-secret&keep=yes", http.StatusFound)
	}))
	defer sourceServer.Close()

	sourceURL, parseErr := url.Parse(sourceServer.URL)
	if parseErr != nil {
		t.Fatal(parseErr)
	}
	sourceURL.User = url.UserPassword("redirect-user", "redirect-pass")
	document, err := FetchURL(t.Context(), Source{Kind: SourceKindURL, Location: sourceURL.String() + "/start"}, FetchOptions{Headers: []SourceHeader{
		{Key: "Authorization", Value: "Bearer redirect-secret", Enabled: true},
		{Key: "Cookie", Value: "session=redirect-secret", Enabled: true},
		{Key: "X-API-Key", Value: "redirect-secret", Enabled: true},
		{Key: "X-Normal", Value: "kept", Enabled: true},
	}})
	if err != nil {
		t.Fatalf("FetchURL: %v", err)
	}
	got := <-seen
	for _, name := range []string{"Authorization", "Cookie", "X-API-Key", "Referer"} {
		if got.header.Get(name) != "" {
			t.Errorf("redirect kept %s: %q", name, got.header.Get(name))
		}
	}
	if got.header.Get("X-Normal") != "kept" {
		t.Errorf("ordinary header was not preserved: %v", got.header)
	}
	if got.query.Get("token") != "" || got.query.Get("keep") != "yes" {
		t.Errorf("redirect query = %v", got.query)
	}
	if strings.Contains(document.Location, "redirect-secret") {
		t.Fatalf("redirect location leaked a credential: %s", document.Location)
	}
}

func TestFetchURLLimitsRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		http.Redirect(w, request, "/loop", http.StatusFound)
	}))
	defer server.Close()
	_, err := FetchURL(t.Context(), Source{Kind: SourceKindURL, Location: server.URL}, FetchOptions{})
	if err == nil || !strings.Contains(err.Error(), "redirects") {
		t.Fatalf("redirect cap error = %v", err)
	}
}

func TestFetchURLTLSVerificationIsExplicit(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(fetchTestDocument))
	}))
	defer server.Close()
	source := Source{Kind: SourceKindURL, Location: server.URL}
	if _, err := FetchURL(t.Context(), source, FetchOptions{}); err == nil {
		t.Fatal("default fetch trusted a self-signed certificate")
	}
	document, err := FetchURL(t.Context(), source, FetchOptions{SkipTLSVerification: true})
	if err != nil || document.Content != fetchTestDocument {
		t.Fatalf("explicit TLS exception = %+v, %v", document, err)
	}
}

func TestFetchURLVerifiesPinnedVersion(t *testing.T) {
	cases := []struct {
		name        string
		pin         string
		headers     map[string]string
		wantVersion string
		wantErr     error
	}{
		{name: "matching preferred header", pin: "v2", headers: map[string]string{SourceVersionHeader: "v2"}, wantVersion: "v2"},
		{name: "matching generic header", pin: "v2", headers: map[string]string{"X-Spec-Version": "v2"}, wantVersion: "v2"},
		{name: "matching etag", pin: "v2", headers: map[string]string{"ETag": `"v2"`}, wantVersion: "v2"},
		{name: "mismatch", pin: "v1", headers: map[string]string{SourceVersionHeader: "v2"}, wantErr: ErrPinnedVersionMismatch},
		{name: "missing metadata", pin: "v1", wantErr: ErrPinnedVersionUnverified},
		{name: "weak etag", pin: "v1", headers: map[string]string{"ETag": `W/"v1"`}, wantErr: ErrPinnedVersionUnverified},
		{name: "conflicting metadata", pin: "v1", headers: map[string]string{SourceVersionHeader: "v1", "X-Spec-Version": "v2"}, wantErr: ErrPinnedVersionUnverified},
		{name: "unpinned needs no metadata", wantVersion: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for name, value := range tc.headers {
					w.Header().Set(name, value)
				}
				_, _ = w.Write([]byte(fetchTestDocument))
			}))
			defer server.Close()
			document, err := FetchURL(t.Context(), Source{Kind: SourceKindURL, Location: server.URL, PinnedVersion: tc.pin}, FetchOptions{})
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil || document.Version != tc.wantVersion {
				t.Fatalf("document = %+v, error = %v", document, err)
			}
		})
	}
}

func TestFetchURLRedactsNetworkErrors(t *testing.T) {
	cause := errors.New("transport failed")
	options := FetchOptions{
		Headers: []SourceHeader{{Key: "Authorization", Value: "Bearer header-secret", Enabled: true}},
		Client: &http.Client{Transport: fetchRoundTripFunc(func(request *http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("request to %s with %s: %w", request.URL.String(), request.Header.Get("Authorization"), cause)
		})},
		AllowNetwork: func(_, _ string) error { return nil },
	}
	source := Source{Kind: SourceKindURL, Location: "http://user:pass@example.test/spec.json?token=url-secret"}
	_, err := FetchURL(t.Context(), source, options)
	if !errors.Is(err, cause) {
		t.Fatalf("error chain = %v", err)
	}
	for _, secret := range []string{"user", "pass", "url-secret", "header-secret"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error kept %q: %s", secret, err)
		}
	}
}

func TestFetchURLPolicyChecksRedirectHops(t *testing.T) {
	var targetCalled atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetCalled.Store(true)
		_, _ = w.Write([]byte(fetchTestDocument))
	}))
	defer target.Close()
	sourceServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		http.Redirect(w, request, target.URL, http.StatusFound)
	}))
	defer sourceServer.Close()
	calls := 0
	options := FetchOptions{
		Client: sourceServer.Client(),
		AllowNetwork: func(_, _ string) error {
			calls++
			if calls == 2 {
				return netpolicy.ErrOffline
			}
			return nil
		},
	}
	_, err := FetchURL(t.Context(), Source{Kind: SourceKindURL, Location: sourceServer.URL}, options)
	if !errors.Is(err, netpolicy.ErrOffline) || calls != 2 || targetCalled.Load() {
		t.Fatalf("redirect policy result = %v, calls = %d, target = %v", err, calls, targetCalled.Load())
	}
}

func TestSourceRedactedFailsClosedOnMalformedQuery(t *testing.T) {
	source := Source{Kind: SourceKindURL, Location: "https://user:pass@example.test/spec.json?token=secret%zz"}
	redacted := source.Redacted().Location
	for _, secret := range []string{"user", "pass", "secret", "%zz"} {
		if strings.Contains(redacted, secret) {
			t.Errorf("redacted location kept %q: %s", secret, redacted)
		}
	}
}

func TestFetchOptionsJSONUsesSourceWireNames(t *testing.T) {
	options := FetchOptions{
		Headers:             []SourceHeader{{Key: "Authorization", Value: "value", Enabled: true}},
		SkipTLSVerification: true,
		Client:              &http.Client{},
		AllowNetwork:        func(_, _ string) error { return nil },
	}
	data, err := jsonv1.Marshal(options)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	text := string(data)
	for _, want := range []string{`"headers"`, `"skipTlsVerification"`, `"key":"Authorization"`} {
		if !strings.Contains(text, want) {
			t.Errorf("JSON %s misses %s", text, want)
		}
	}
	for _, unwanted := range []string{"Client", "AllowNetwork"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("JSON %s contains %s", text, unwanted)
		}
	}
}
