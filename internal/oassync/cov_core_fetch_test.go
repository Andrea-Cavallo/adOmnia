package oassync

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"
)

// nilContext is the nil context the guards under test must reject; a literal nil trips SA1012.
var nilContext context.Context

type covCoreTrackingBody struct {
	reader io.Reader
	closed bool
	reads  int
}

func (b *covCoreTrackingBody) Read(data []byte) (int, error) {
	b.reads++
	return b.reader.Read(data)
}

func (b *covCoreTrackingBody) Close() error {
	b.closed = true
	return nil
}

func covCoreHTTPResponse(request *http.Request, status int, content string) *http.Response {
	return &http.Response{
		StatusCode:    status,
		Header:        make(http.Header),
		Body:          io.NopCloser(strings.NewReader(content)),
		ContentLength: int64(len(content)),
		Request:       request,
	}
}

func TestCovCoreFetchURLValidatesOptionsBeforeTransport(t *testing.T) {
	if _, err := FetchURL(nilContext, Source{}, FetchOptions{}); err == nil || !strings.Contains(err.Error(), "context is nil") {
		t.Fatalf("nil context error = %v", err)
	}
	tests := []struct {
		name    string
		source  Source
		headers []SourceHeader
		skipTLS bool
		wantErr string
	}{
		{name: "wrong kind", source: Source{Kind: SourceKindFile, Location: "spec.yaml"}, wantErr: "requires kind"},
		{name: "empty location", source: Source{Kind: SourceKindURL}, wantErr: "location is empty"},
		{name: "invalid scheme", source: Source{Kind: SourceKindURL, Location: "ftp://example.test/spec"}, wantErr: "not an http(s) address"},
		{name: "invalid header name", source: Source{Kind: SourceKindURL, Location: "https://example.test/spec"}, headers: []SourceHeader{{Key: "Bad Header", Value: "x", Enabled: true}}, wantErr: "invalid spec source header name"},
		{name: "invalid header value", source: Source{Kind: SourceKindURL, Location: "https://example.test/spec"}, headers: []SourceHeader{{Key: "X-Test", Value: "bad\nvalue", Enabled: true}}, wantErr: "invalid value"},
		{name: "TLS option with custom transport", source: Source{Kind: SourceKindURL, Location: "https://example.test/spec"}, skipTLS: true, wantErr: "TLS option requires an HTTP transport"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: fetchRoundTripFunc(func(request *http.Request) (*http.Response, error) {
				calls++
				return covCoreHTTPResponse(request, http.StatusOK, fetchTestDocument), nil
			})}
			options := FetchOptions{
				Headers: tc.headers, SkipTLSVerification: tc.skipTLS, Client: client,
				AllowNetwork: func(_, _ string) error { return nil },
			}
			if _, err := FetchURL(t.Context(), tc.source, options); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("FetchURL error = %v, want it to contain %q", err, tc.wantErr)
			}
			if calls != 0 {
				t.Fatalf("transport called %d times for invalid options", calls)
			}
		})
	}
	if _, err := newSourceRequest(t.Context(), Source{Location: "://bad"}, nil); err == nil {
		t.Fatal("newSourceRequest accepted a malformed URL")
	}
}

func TestCovCoreFetchURLUsesFakeTransportAndClonesClientOptions(t *testing.T) {
	var method string
	var header http.Header
	var policyCategory, policyHost string
	client := &http.Client{Transport: fetchRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		method = request.Method
		header = request.Header.Clone()
		response := covCoreHTTPResponse(request, http.StatusOK, fetchTestDocument)
		response.Header.Set(SourceVersionHeader, "v2")
		return response, nil
	})}
	options := FetchOptions{
		Headers: []SourceHeader{
			{Key: " X-Normal ", Value: " kept ", Enabled: true},
			{Key: "X-Disabled", Value: "bad\nvalue", Enabled: false},
			{Key: "", Value: "bad\nvalue", Enabled: true},
			{Key: "   ", Value: "bad\nvalue", Enabled: true},
		},
		Client: client,
		AllowNetwork: func(category, host string) error {
			policyCategory, policyHost = category, host
			return nil
		},
	}
	source := Source{Kind: SourceKindURL, Location: " https://user:pass@example.test:8443/spec.json?token=url-secret ", PinnedVersion: "v2"}
	document, err := FetchURL(t.Context(), source, options)
	if err != nil {
		t.Fatalf("FetchURL: %v", err)
	}
	if document.Content != fetchTestDocument || document.Version != "v2" {
		t.Fatalf("document = %+v", document)
	}
	for _, secret := range []string{"user", "pass", "url-secret"} {
		if strings.Contains(document.Location, secret) {
			t.Errorf("location kept %q: %s", secret, document.Location)
		}
	}
	if !strings.Contains(document.Location, "token={{token}}") {
		t.Errorf("redacted location = %s", document.Location)
	}
	if method != http.MethodGet || !strings.Contains(header.Get("Accept"), "application/json") || header.Get("X-Normal") != " kept " {
		t.Fatalf("request = %s, headers = %v", method, header)
	}
	if header.Get("X-Disabled") != "" {
		t.Fatalf("disabled header was sent: %v", header)
	}
	if policyCategory != sourceNetworkCategory || policyHost != "example.test:8443" {
		t.Fatalf("policy call = %q, %q", policyCategory, policyHost)
	}
	if client.Timeout != 0 || client.CheckRedirect != nil {
		t.Fatalf("caller client was mutated: %+v", client)
	}
	if source.Location[0] != ' ' {
		t.Fatal("FetchURL mutated the source descriptor")
	}
}

func TestCovCoreSourcePolicyTransportValidatesRequestAndAllowance(t *testing.T) {
	calls := 0
	base := fetchRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls++
		return covCoreHTTPResponse(request, http.StatusOK, fetchTestDocument), nil
	})
	transport := newSourcePolicyTransport(base, func(_, _ string) error { return nil })
	if _, err := transport.RoundTrip(nil); err == nil || !strings.Contains(err.Error(), "no URL") {
		t.Fatalf("nil request error = %v", err)
	}
	if _, err := transport.RoundTrip(&http.Request{}); err == nil || !strings.Contains(err.Error(), "no URL") {
		t.Fatalf("nil URL error = %v", err)
	}
	cause := errors.New("policy denied")
	transport = newSourcePolicyTransport(base, func(category, host string) error {
		if category != sourceNetworkCategory || host != "example.test:8443" {
			t.Errorf("policy call = %q, %q", category, host)
		}
		return cause
	})
	request := &http.Request{URL: &url.URL{Scheme: "https", Host: "example.test:8443"}}
	if _, err := transport.RoundTrip(request); !errors.Is(err, cause) {
		t.Fatalf("policy error = %v", err)
	}
	if calls != 0 {
		t.Fatalf("base transport called %d times", calls)
	}
}

func TestCovCoreReadSourceResponseFailuresAndFinalLocation(t *testing.T) {
	source := Source{Kind: SourceKindURL, Location: "https://example.test/start"}
	if _, err := readSourceResponse(nil, source, nil); err == nil || !strings.Contains(err.Error(), "no response") {
		t.Fatalf("nil response error = %v", err)
	}
	if _, err := readSourceResponse(&http.Response{}, source, nil); err == nil || !strings.Contains(err.Error(), "no response body") {
		t.Fatalf("nil body error = %v", err)
	}
	t.Run("declared size cap", func(t *testing.T) {
		body := &covCoreTrackingBody{reader: strings.NewReader("x")}
		response := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: body, ContentLength: MaxURLSourceBytes + 1}
		if _, err := readSourceResponse(response, source, nil); err == nil || !strings.Contains(err.Error(), "32 MiB") {
			t.Fatalf("size cap error = %v", err)
		}
		if !body.closed || body.reads != 0 {
			t.Fatalf("body = %+v", body)
		}
	})
	for _, tc := range []struct {
		name       string
		status     string
		wantStatus string
	}{
		{name: "fallback status", wantStatus: "503 Service Unavailable"},
		{name: "supplied status", status: "503 custom status", wantStatus: "503 custom status"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &covCoreTrackingBody{reader: strings.NewReader("")}
			response := &http.Response{StatusCode: http.StatusServiceUnavailable, Status: tc.status, Header: make(http.Header), Body: body}
			if _, err := readSourceResponse(response, source, nil); err == nil || !strings.Contains(err.Error(), tc.wantStatus) {
				t.Fatalf("status error = %v", err)
			}
			if !body.closed {
				t.Fatal("error response body was not closed")
			}
		})
	}
	t.Run("read failure", func(t *testing.T) {
		cause := errors.New("read failed")
		body := &covCoreTrackingBody{reader: iotest.ErrReader(cause)}
		response := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: body}
		if _, err := readSourceResponse(response, source, nil); !errors.Is(err, cause) {
			t.Fatalf("read error = %v", err)
		}
		if !body.closed {
			t.Fatal("failed response body was not closed")
		}
	})
	t.Run("effective location", func(t *testing.T) {
		request := &http.Request{URL: &url.URL{
			Scheme: "https", Host: "example.test", Path: "/final", RawQuery: "token=secret&keep=yes",
			User: url.UserPassword("user", "pass"),
		}}
		document, err := readSourceResponse(covCoreHTTPResponse(request, http.StatusOK, "ok"), source, nil)
		if err != nil {
			t.Fatalf("readSourceResponse: %v", err)
		}
		for _, secret := range []string{"user", "pass", "secret"} {
			if strings.Contains(document.Location, secret) {
				t.Errorf("location kept %q: %s", secret, document.Location)
			}
		}
		if !strings.Contains(document.Location, "token={{token}}") || !strings.Contains(document.Location, "keep=yes") {
			t.Fatalf("location = %s", document.Location)
		}
	})
}

func TestCovCoreSourceOriginComparison(t *testing.T) {
	parse := func(raw string) *url.URL {
		t.Helper()
		value, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	for _, tc := range []struct {
		name        string
		left, right string
		want        bool
	}{
		{name: "HTTPS default port", left: "https://EXAMPLE.test/a", right: "https://example.test:443/b", want: true},
		{name: "HTTP default port", left: "http://example.test", right: "http://example.test:80", want: true},
		{name: "scheme", left: "https://example.test", right: "http://example.test"},
		{name: "port", left: "https://example.test:444", right: "https://example.test"},
		{name: "host", left: "https://one.example.test", right: "https://two.example.test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameSourceOrigin(parse(tc.left), parse(tc.right)); got != tc.want {
				t.Fatalf("sameSourceOrigin = %v, want %v", got, tc.want)
			}
		})
	}
	if sameSourceOrigin(nil, parse("https://example.test")) || sameSourceOrigin(parse("https://example.test"), nil) {
		t.Fatal("nil origin compared equal")
	}
	for raw, want := range map[string]string{"https://example.test": "443", "http://example.test": "80", "https://example.test:8443": "8443"} {
		if got := effectiveSourcePort(parse(raw)); got != want {
			t.Errorf("effectiveSourcePort(%q) = %q, want %q", raw, got, want)
		}
	}
	if !isSourceDowngrade(parse("https://example.test"), parse("http://example.test")) || isSourceDowngrade(parse("http://example.test"), parse("https://example.test")) {
		t.Fatal("HTTPS downgrade detection is incorrect")
	}
	if isSourceDowngrade(nil, parse("http://example.test")) || isSourceDowngrade(parse("https://example.test"), nil) {
		t.Fatal("nil downgrade compared true")
	}
}

func TestCovCoreCheckSourceRedirectValidatesAndStripsCredentials(t *testing.T) {
	if err := checkSourceRedirect(nil, make([]*http.Request, maxSourceRedirects)); err == nil || !strings.Contains(err.Error(), "stopped after 10") {
		t.Fatalf("redirect cap error = %v", err)
	}
	for name, request := range map[string]*http.Request{
		"nil request": nil,
		"nil URL":     {},
		"empty host":  {URL: &url.URL{Scheme: "https"}},
		"bad scheme":  {URL: &url.URL{Scheme: "ftp", Host: "example.test"}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := checkSourceRedirect(request, nil); err == nil || !strings.Contains(err.Error(), "invalid HTTP(S) URL") {
				t.Fatalf("redirect error = %v", err)
			}
		})
	}
	parse := func(raw string) *url.URL {
		t.Helper()
		value, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	first := &http.Request{URL: parse("https://user:pass@example.test/final"), Header: http.Header{"Referer": []string{"secret"}}}
	if err := checkSourceRedirect(first, nil); err != nil {
		t.Fatalf("first redirect: %v", err)
	}
	if first.URL.User != nil || first.Header.Get("Referer") != "" {
		t.Fatalf("first redirect = %+v", first)
	}
	original := &http.Request{URL: parse("https://example.test/start")}
	previous := &http.Request{URL: parse("https://example.test/previous")}
	sameOrigin := &http.Request{
		URL:    parse("https://example.test:443/final?token=keep&normal=yes"),
		Header: http.Header{"Authorization": []string{"keep"}, "Referer": []string{"drop"}},
	}
	if err := checkSourceRedirect(sameOrigin, []*http.Request{original, previous}); err != nil {
		t.Fatalf("same-origin redirect: %v", err)
	}
	if sameOrigin.Header.Get("Authorization") != "keep" || sameOrigin.URL.Query().Get("token") != "keep" || sameOrigin.Header.Get("Referer") != "" {
		t.Fatalf("same-origin redirect = %+v", sameOrigin)
	}
	crossOrigin := &http.Request{
		URL: parse("https://other.test/final?token=drop&api_key=drop&keep=yes"),
		Header: http.Header{
			"Authorization": []string{"drop"}, "Proxy-Authorization": []string{"drop"}, "Cookie": []string{"drop"},
			"X-API-Key": []string{"drop"}, "X-Normal": []string{"keep"},
		},
	}
	if err := checkSourceRedirect(crossOrigin, []*http.Request{original, previous}); err != nil {
		t.Fatalf("cross-origin redirect: %v", err)
	}
	for _, name := range []string{"Authorization", "Proxy-Authorization", "Cookie", "X-API-Key"} {
		if crossOrigin.Header.Get(name) != "" {
			t.Errorf("redirect kept %s", name)
		}
	}
	if crossOrigin.Header.Get("X-Normal") != "keep" || crossOrigin.URL.Query().Get("token") != "" || crossOrigin.URL.Query().Get("api_key") != "" || crossOrigin.URL.Query().Get("keep") != "yes" {
		t.Fatalf("cross-origin redirect = %+v", crossOrigin)
	}
	malformed := &http.Request{URL: &url.URL{Scheme: "https", Host: "other.test", RawQuery: "token=secret%zz", ForceQuery: true}}
	stripSourceCredentials(malformed)
	if malformed.URL.RawQuery != "" || malformed.URL.ForceQuery {
		t.Fatalf("malformed query = %+v", malformed.URL)
	}
}

func TestCovCoreFetchURLChecksFakeRedirectsWithoutNetwork(t *testing.T) {
	calls := 0
	policyCalls := 0
	var redirected *http.Request
	client := &http.Client{Transport: fetchRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls++
		switch calls {
		case 1:
			response := covCoreHTTPResponse(request, http.StatusFound, "")
			response.Header.Set("Location", "http://example.test/final?token=redirect-secret&keep=yes")
			return response, nil
		case 2:
			redirected = request
			return covCoreHTTPResponse(request, http.StatusOK, fetchTestDocument), nil
		default:
			t.Fatalf("unexpected request %d", calls)
			return nil, errors.New("unexpected request")
		}
	})}
	options := FetchOptions{
		Headers: []SourceHeader{
			{Key: "Authorization", Value: "Bearer secret", Enabled: true},
			{Key: "Cookie", Value: "session=secret", Enabled: true},
			{Key: "X-API-Key", Value: "secret", Enabled: true},
			{Key: "X-Normal", Value: "keep", Enabled: true},
		},
		Client: client,
		AllowNetwork: func(_, _ string) error {
			policyCalls++
			return nil
		},
	}
	document, err := FetchURL(t.Context(), Source{Kind: SourceKindURL, Location: "https://example.test/start"}, options)
	if err != nil {
		t.Fatalf("FetchURL: %v", err)
	}
	if calls != 2 || policyCalls != 2 || redirected == nil || document.Content != fetchTestDocument {
		t.Fatalf("calls = %d, policy = %d, document = %+v", calls, policyCalls, document)
	}
	for _, name := range []string{"Authorization", "Cookie", "X-API-Key", "Referer"} {
		if redirected.Header.Get(name) != "" {
			t.Errorf("redirect kept %s: %q", name, redirected.Header.Get(name))
		}
	}
	if redirected.Header.Get("X-Normal") != "keep" || redirected.URL.Query().Get("token") != "" || redirected.URL.Query().Get("keep") != "yes" {
		t.Fatalf("redirected request = %+v", redirected)
	}
	if strings.Contains(document.Location, "redirect-secret") {
		t.Fatalf("location leaked a credential: %s", document.Location)
	}
}

func TestCovCoreSourceHTTPClientConfiguresTLSAndClones(t *testing.T) {
	transport := &http.Transport{}
	configureSourceTLS(transport, true)
	if transport.TLSClientConfig == nil || transport.TLSClientConfig.MinVersion != tls.VersionTLS12 || !transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatalf("new TLS config = %+v", transport.TLSClientConfig)
	}
	existing := &tls.Config{MinVersion: tls.VersionTLS13}
	transport = &http.Transport{TLSClientConfig: existing}
	configureSourceTLS(transport, false)
	if transport.TLSClientConfig == existing || transport.TLSClientConfig.MinVersion != tls.VersionTLS13 || transport.TLSClientConfig.InsecureSkipVerify || existing.InsecureSkipVerify {
		t.Fatalf("cloned TLS config = %+v, original = %+v", transport.TLSClientConfig, existing)
	}
	original := &http.Client{Transport: fetchRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		return covCoreHTTPResponse(request, http.StatusOK, fetchTestDocument), nil
	})}
	clone, owned, err := sourceHTTPClient(false, FetchOptions{Client: original, AllowNetwork: func(_, _ string) error { return nil }})
	if err != nil {
		t.Fatalf("sourceHTTPClient: %v", err)
	}
	if owned || clone == original || clone.Timeout != sourceFetchTimeout || original.Timeout != 0 || clone.Jar != nil {
		t.Fatalf("clone = %+v, owned = %v, original = %+v", clone, owned, original)
	}
	if _, ok := clone.Transport.(*sourcePolicyTransport); !ok {
		t.Fatalf("clone transport = %T", clone.Transport)
	}
}
