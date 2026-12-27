package oassync

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
	"golang.org/x/net/http/httpguts"
)

const (
	// MaxURLSourceBytes is the largest response body accepted from a URL source.
	MaxURLSourceBytes = 32 << 20
	// SourceVersionHeader is the preferred response header for a source revision.
	SourceVersionHeader = "X-adOmnia-Spec-Version"

	sourceNetworkCategory = "oassync"
	sourceFetchTimeout    = 30 * time.Second
	maxSourceRedirects    = 10
)

// ErrPinnedVersionUnverified reports that a source cannot prove the requested
// PinnedVersion, so its content must not be treated as the pinned revision.
var ErrPinnedVersionUnverified = errors.New("the pinned version cannot be verified from this source")

// ErrPinnedVersionMismatch reports that the source supplied a different
// revision from Source.PinnedVersion.
var ErrPinnedVersionMismatch = errors.New("the source version does not match the pinned version")

// FetchOptions contains the explicit source controls and replaceable
// boundaries of a fetch. Headers lists explicit rows; only Enabled rows are
// sent. SkipTLSVerification is an opt-in exception for one fetch. Client is
// intended for tests and callers with a configured transport. AllowNetwork
// defaults to adOmnia's netpolicy.Allow; when set, it is called for every
// request, including redirects, before the transport performs network I/O.
type FetchOptions struct {
	Headers             []SourceHeader                    `json:"headers,omitempty"`
	SkipTLSVerification bool                              `json:"skipTlsVerification,omitempty"`
	Client              *http.Client                      `json:"-"`
	AllowNetwork        func(category, host string) error `json:"-"`
}

// SourceDocument is the content and safe metadata read from a source. Location
// is the effective location after redirects, with credentials redacted. Version
// is the supplied source revision; a non-blank PinnedVersion has been verified
// before FetchURL returns successfully.
type SourceDocument struct {
	Content  string `json:"content"`
	Location string `json:"location"`
	Version  string `json:"version,omitempty"`
}

// FetchURL reads an HTTP(S) source with explicit headers, adOmnia network
// policy, bounded redirects and a 32 MiB response cap. TLS verification is only
// disabled when options.SkipTLSVerification is explicitly true. A pin must match
// SourceVersionHeader, X-Spec-Version, or a non-weak ETag response header;
// missing or conflicting metadata is unverified, and a different value mismatches.
// The returned location and errors are redacted; the source descriptor is not modified.
func FetchURL(ctx context.Context, source Source, options FetchOptions) (SourceDocument, error) {
	if ctx == nil {
		return SourceDocument{}, errors.New("the spec fetch context is nil")
	}
	if source.Kind != SourceKindURL {
		return SourceDocument{}, fmt.Errorf("fetching a URL source requires kind %q, got %q", SourceKindURL, source.Kind)
	}
	if err := source.Validate(); err != nil {
		return SourceDocument{}, err
	}
	if err := validateSourceHeaders(options.Headers); err != nil {
		return SourceDocument{}, err
	}
	source.Location = strings.TrimSpace(source.Location)
	safeLocation := redactSourceLocation(source.Location)
	secrets := sourceSecrets(source, options.Headers)
	client, owned, err := sourceHTTPClient(options.SkipTLSVerification, options)
	if err != nil {
		return SourceDocument{}, newSourceFetchError("configuring spec source", safeLocation, err, secrets)
	}
	if owned {
		defer client.CloseIdleConnections()
	}
	fetchContext, cancel := context.WithTimeout(ctx, sourceFetchTimeout)
	defer cancel()
	request, err := newSourceRequest(fetchContext, source, options.Headers)
	if err != nil {
		return SourceDocument{}, newSourceFetchError("creating spec source request", safeLocation, err, secrets)
	}
	client.CheckRedirect = checkSourceRedirect
	response, err := client.Do(request)
	if err != nil {
		closeSourceResponse(response)
		return SourceDocument{}, newSourceFetchError("fetching spec source", safeLocation, err, secrets)
	}
	return readSourceResponse(response, source, secrets)
}

func newSourceRequest(ctx context.Context, source Source, headers []SourceHeader) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source.Location, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json, application/yaml, text/yaml, text/plain;q=0.9, */*;q=0.8")
	for _, header := range headers {
		if !header.Enabled || strings.TrimSpace(header.Key) == "" {
			continue
		}
		request.Header.Set(strings.TrimSpace(header.Key), header.Value)
	}
	return request, nil
}

func readSourceResponse(response *http.Response, source Source, secrets []string) (SourceDocument, error) {
	safeLocation := redactSourceLocation(source.Location)
	if response == nil {
		return SourceDocument{}, newSourceFetchError("fetching spec source", safeLocation, errors.New("the transport returned no response"), secrets)
	}
	if response.Body == nil {
		return SourceDocument{}, newSourceFetchError("fetching spec source", safeLocation, errors.New("the transport returned no response body"), secrets)
	}
	defer closeSourceResponse(response)
	if response.ContentLength > MaxURLSourceBytes {
		return SourceDocument{}, newSourceFetchError("fetching spec source", safeLocation, errSourceTooLarge(), secrets)
	}
	if response.StatusCode >= http.StatusBadRequest {
		status := response.Status
		if status == "" {
			status = fmt.Sprintf("%d %s", response.StatusCode, http.StatusText(response.StatusCode))
		}
		return SourceDocument{}, newSourceFetchError("fetching spec source", safeLocation, fmt.Errorf("the spec URL answered %s", status), secrets)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, MaxURLSourceBytes+1))
	if len(data) > MaxURLSourceBytes {
		return SourceDocument{}, newSourceFetchError("reading spec source", safeLocation, errSourceTooLarge(), secrets)
	}
	if err != nil {
		return SourceDocument{}, newSourceFetchError("reading spec source", safeLocation, err, secrets)
	}
	version, err := responseSourceVersion(response.Header, source.PinnedVersion)
	if err != nil {
		return SourceDocument{}, newSourceFetchError("verifying pinned spec version", safeLocation, err, secrets)
	}
	finalLocation := source.Location
	if response.Request != nil && response.Request.URL != nil {
		finalLocation = response.Request.URL.String()
	}
	return SourceDocument{Content: string(data), Location: redactSourceLocation(finalLocation), Version: version}, nil
}

func errSourceTooLarge() error {
	return fmt.Errorf("the spec is larger than %d MiB", MaxURLSourceBytes/(1024*1024))
}

func validateSourceHeaders(headers []SourceHeader) error {
	for _, header := range headers {
		if !header.Enabled || strings.TrimSpace(header.Key) == "" {
			continue
		}
		key := strings.TrimSpace(header.Key)
		if !httpguts.ValidHeaderFieldName(key) {
			return fmt.Errorf("invalid spec source header name %q", key)
		}
		if !httpguts.ValidHeaderFieldValue(header.Value) {
			return fmt.Errorf("invalid value for spec source header %q", key)
		}
	}
	return nil
}

func sourceHTTPClient(skipTLSVerification bool, options FetchOptions) (*http.Client, bool, error) {
	client := &http.Client{Timeout: sourceFetchTimeout}
	owned := true
	if options.Client != nil {
		clone := *options.Client
		client = &clone
		owned = false
		if client.Timeout == 0 {
			client.Timeout = sourceFetchTimeout
		}
	}
	transport := client.Transport
	useDefaultTransport := transport == nil
	if useDefaultTransport {
		transport = http.DefaultTransport
	}
	if owned || skipTLSVerification || useDefaultTransport {
		base, ok := transport.(*http.Transport)
		if !ok {
			return nil, false, errors.New("the spec source TLS option requires an HTTP transport")
		}
		clone := base.Clone()
		if skipTLSVerification {
			configureSourceTLS(clone, skipTLSVerification)
		}
		if owned || useDefaultTransport {
			if err := netpolicy.Apply(clone); err != nil {
				return nil, false, fmt.Errorf("applying network policy: %w", err)
			}
		}
		transport = clone
	}
	client.Transport = newSourcePolicyTransport(transport, options.AllowNetwork)
	client.Jar = nil
	return client, owned, nil
}

func configureSourceTLS(transport *http.Transport, skipVerification bool) {
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	} else {
		transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	}
	// The fetch options are the explicit, per-fetch opt-in for this exception.
	transport.TLSClientConfig.InsecureSkipVerify = skipVerification // #nosec G402 -- explicit FetchOptions.SkipTLSVerification opt-in
}

// sourcePolicyTransport keeps the raw transport available for idle-connection
// cleanup while netpolicy.Wrap owns the default policy and activity recording.
type sourcePolicyTransport struct {
	base     http.RoundTripper
	idleBase http.RoundTripper
	allow    func(category, host string) error
}

func newSourcePolicyTransport(base http.RoundTripper, allow func(category, host string) error) http.RoundTripper {
	transport := &sourcePolicyTransport{base: base, idleBase: base, allow: allow}
	if allow == nil {
		transport.base = netpolicy.Wrap(sourceNetworkCategory, base)
	}
	return transport
}

func (t *sourcePolicyTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if t.allow != nil {
		if request == nil || request.URL == nil {
			return nil, errors.New("the spec source request has no URL")
		}
		if err := t.allow(sourceNetworkCategory, request.URL.Host); err != nil {
			return nil, err
		}
	}
	return t.base.RoundTrip(request)
}

func (t *sourcePolicyTransport) CloseIdleConnections() {
	if closer, ok := t.idleBase.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

func checkSourceRedirect(next *http.Request, via []*http.Request) error {
	if len(via) >= maxSourceRedirects {
		return fmt.Errorf("stopped after %d spec source redirects", maxSourceRedirects)
	}
	if next == nil || next.URL == nil || next.URL.Host == "" || (next.URL.Scheme != "http" && next.URL.Scheme != "https") {
		return errors.New("the spec source redirected to an invalid HTTP(S) URL")
	}
	next.URL.User = nil
	next.Header.Del("Referer")
	if len(via) == 0 {
		return nil
	}
	original := via[0].URL
	previous := via[len(via)-1].URL
	if !sameSourceOrigin(original, next.URL) || isSourceDowngrade(previous, next.URL) {
		stripSourceCredentials(next)
	}
	return nil
}

func sameSourceOrigin(left, right *url.URL) bool {
	if left == nil || right == nil {
		return false
	}
	return strings.EqualFold(left.Scheme, right.Scheme) &&
		strings.EqualFold(left.Hostname(), right.Hostname()) &&
		effectiveSourcePort(left) == effectiveSourcePort(right)
}

func effectiveSourcePort(value *url.URL) string {
	if port := value.Port(); port != "" {
		return port
	}
	if strings.EqualFold(value.Scheme, "https") {
		return "443"
	}
	return "80"
}

func isSourceDowngrade(previous, next *url.URL) bool {
	return previous != nil && next != nil && strings.EqualFold(previous.Scheme, "https") && !strings.EqualFold(next.Scheme, "https")
}

func stripSourceCredentials(request *http.Request) {
	for key := range request.Header {
		if sensitiveFetchName(key) {
			request.Header.Del(key)
		}
	}
	request.Header.Del("Authorization")
	request.Header.Del("Proxy-Authorization")
	request.Header.Del("Cookie")
	query, err := url.ParseQuery(request.URL.RawQuery)
	if err != nil {
		request.URL.RawQuery = ""
		request.URL.ForceQuery = false
		return
	}
	changed := false
	for key := range query {
		if sensitiveFetchName(key) {
			query.Del(key)
			changed = true
		}
	}
	if changed {
		request.URL.RawQuery = query.Encode()
	}
}

func closeSourceResponse(response *http.Response) {
	if response != nil && response.Body != nil {
		_ = response.Body.Close() // read-only response body
	}
}
