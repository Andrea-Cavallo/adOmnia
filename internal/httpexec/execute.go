// Package httpexec executes HTTP requests for the frontend with full control of the transport: per-request cookie jars, cancellation and DNS overrides from the hosts map.
package httpexec

import (
	"bytes"
	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"

	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/browserrules"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/psd2"
)

// inFlight tracks cancel functions for running requests, keyed by the
// frontend-supplied request id, so a request can be aborted mid-flight.
var inFlight sync.Map   // map[string]context.CancelFunc
var cookieJars sync.Map // map[string]http.CookieJar

// maxCookieJars bounds the jars keyed by frontend-supplied ids: beyond this count the
// oldest-stored jars are dropped (sync.Map has no age, so eviction is arbitrary but bounded).
const maxCookieJars = 256

func ClearCookieJar(id string) {
	if id != "" {
		cookieJars.Delete(id)
	}
}

func getCookieJar(id string) http.CookieJar {
	if id == "" {
		return nil
	}
	if existing, ok := cookieJars.Load(id); ok {
		return existing.(http.CookieJar)
	}
	jar := newTrackedCookieJar()
	actual, loaded := cookieJars.LoadOrStore(id, jar)
	if !loaded {
		count := 0
		cookieJars.Range(func(_, _ any) bool { count++; return true })
		if count > maxCookieJars {
			evict := count - maxCookieJars
			cookieJars.Range(func(key, _ any) bool {
				if evict <= 0 {
					return false
				}
				cookieJars.Delete(key)
				evict--
				return true
			})
		}
	}
	return actual.(http.CookieJar)
}

// Cancel aborts an in-flight request by id. No-op if the id is unknown.
func Cancel(id string) {
	if id == "" {
		return
	}
	if v, ok := inFlight.Load(id); ok {
		if cancel, ok := v.(context.CancelFunc); ok {
			cancel()
		}
	}
}

// HTTPExecRequest is the payload sent by the frontend to ExecuteHTTP.
type HTTPExecRequest struct {
	ID      string            `json:"id,omitempty"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	// BodyBase64 is a binary body (file uploads); it wins over Body.
	BodyBase64      string `json:"bodyBase64,omitempty"`
	TimeoutMs       int    `json:"timeoutMs"`
	FollowRedirects bool   `json:"followRedirects"`
	MaxRedirects    int    `json:"maxRedirects,omitzero"`
	// StripAuthOnRedirect drops Authorization/Cookie on cross-host redirects. Nil (option
	// not sent) means true: stripping is the default, the caller must opt out explicitly.
	StripAuthOnRedirect  *bool               `json:"stripAuthOnRedirect,omitzero"`
	SkipTLSVerify        bool                `json:"skipTlsVerify"`
	ClientCertPEM        string              `json:"clientCertPem,omitempty"`
	ClientCertPassphrase string              `json:"clientCertPassphrase,omitempty"`
	HostsMap             []HostMapEntry      `json:"hostsMap,omitempty"`
	CookieJarID          string              `json:"cookieJarId,omitempty"`
	PSD2                 *psd2.RequestConfig `json:"psd2,omitempty"`
	// Browser emulation is opt-in: when every Browser* field is zero the send
	// path is unchanged. Setting any of them makes the send enforce the
	// browserrules origin/CORS/CSP/cookie rules like a browser fetch. The JSON
	// names match browserrules.Request so the frontend contract stays aligned.
	BrowserEmulation       bool   `json:"browserEmulation,omitzero"`
	BrowserOrigin          string `json:"browserOrigin,omitempty"`
	BrowserWithCredentials bool   `json:"browserWithCredentials,omitzero"`
	BrowserEnforceCORS     bool   `json:"browserEnforceCORS,omitzero"`
	BrowserEnforceCSP      bool   `json:"browserEnforceCSP,omitzero"`
	BrowserCSP             string `json:"browserCSP,omitempty"`
}

// HTTPExecResponse is the result returned by ExecuteHTTP.
type HTTPExecResponse struct {
	Status      int               `json:"status"`
	StatusText  string            `json:"statusText"`
	Headers     map[string]string `json:"headers"`
	Body        string            `json:"body"`
	BodyBase64  string            `json:"bodyBase64,omitempty"`
	ContentType string            `json:"contentType"`
	Ms          int64             `json:"ms"`
	Size        int               `json:"size"`
	Error       *HTTPExecError    `json:"error,omitempty"`
	// BodyTruncated is set when the batch aggregate budget dropped this body.
	BodyTruncated bool `json:"bodyTruncated,omitempty"`
	// Warnings carries browser-emulation warnings (SameSite cookie decisions,
	// mixed content, Local Network Access). Empty when browser emulation is off.
	Warnings []string `json:"warnings,omitempty"`
	// BrowserHiddenHeaders lists the response headers page script could not read
	// under the emulated CORS policy. Empty when browser emulation is off.
	BrowserHiddenHeaders []string `json:"browserHiddenHeaders,omitempty"`
}

// HTTPExecError carries a stable code and a human-readable message.
type HTTPExecError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// hookTransform applies a plugin transformation to the JSON of a request or of
// a response before it is parsed or returned.
type hookTransform func(eventType, payloadJSON string) (string, error)

// Execute executes an HTTP request via Go's net/http, bypassing browser
// CORS/header/redirect/TLS restrictions. Browser rules are opt-in: setting any
// Browser* field on the request makes the send path enforce them like a fetch.
func Execute(reqJSON string) string {
	var req HTTPExecRequest
	if err := json.Unmarshal([]byte(reqJSON), &req); err != nil {
		return mustJSON(HTTPExecResponse{Error: &HTTPExecError{Code: "PARSE_ERR", Message: err.Error()}})
	}
	return mustJSON(executeHTTPRequest(context.Background(), req))
}

// ExecuteWithHooks applies plugin transformations immediately before the
// request and immediately after the response. Hook failures are surfaced as a
// normal execution error instead of silently bypassing an enabled plugin.
func ExecuteWithHooks(reqJSON string, transform func(eventType, payloadJSON string) (string, error)) string {
	var req HTTPExecRequest
	if err := json.Unmarshal([]byte(reqJSON), &req); err != nil {
		return mustJSON(HTTPExecResponse{Error: &HTTPExecError{Code: "PARSE_ERR", Message: err.Error()}})
	}
	return mustJSON(executeWithTransform(context.Background(), req, transform))
}

// executeWithTransform runs one request through the plugin hooks, if any. The
// batch executor uses it too, so a plugin sees every request of a batch.
func executeWithTransform(ctx context.Context, req HTTPExecRequest, transform hookTransform) HTTPExecResponse {
	if transform == nil {
		return executeHTTPRequest(ctx, req)
	}
	for _, eventType := range []string{"onSend", "onRequest"} {
		transformed, err := transformValue(transform, eventType, req)
		if err != nil {
			return HTTPExecResponse{Error: &HTTPExecError{Code: "PLUGIN_HOOK_ERR", Message: err.Error()}}
		}
		next, ok := transformed.(HTTPExecRequest)
		if !ok {
			return HTTPExecResponse{Error: &HTTPExecError{Code: "PLUGIN_HOOK_ERR", Message: "plugin returned an invalid request"}}
		}
		req = next
	}
	response := executeHTTPRequest(ctx, req)
	transformed, err := transformValue(transform, "onResponse", response)
	if err != nil {
		return HTTPExecResponse{Error: &HTTPExecError{Code: "PLUGIN_HOOK_ERR", Message: err.Error()}}
	}
	next, ok := transformed.(HTTPExecResponse)
	if !ok {
		return HTTPExecResponse{Error: &HTTPExecError{Code: "PLUGIN_HOOK_ERR", Message: "plugin returned an invalid response"}}
	}
	return next
}

// transformValue round-trips one value through a hook: hooks speak JSON text.
func transformValue(transform hookTransform, eventType string, value any) (any, error) {
	raw, err := jsonutil.Marshal(value)
	if err != nil {
		return nil, err
	}
	out, err := transform(eventType, string(raw))
	if err != nil {
		return nil, err
	}
	switch value.(type) {
	case HTTPExecRequest:
		var next HTTPExecRequest
		if err := json.Unmarshal([]byte(out), &next); err != nil {
			return nil, err
		}
		return next, nil
	default:
		var next HTTPExecResponse
		if err := json.Unmarshal([]byte(out), &next); err != nil {
			return nil, err
		}
		return next, nil
	}
}

func mustJSON(v any) string {
	b, _ := jsonutil.Marshal(v)
	return string(b)
}

func executeHTTPRequest(parent context.Context, req HTTPExecRequest) HTTPExecResponse {
	client, transport, execErr := buildClient(&req)
	if execErr != nil {
		return HTTPExecResponse{Error: execErr}
	}
	// Each call owns its transport (TLS, hosts map and PSD2 differ per request),
	// so the idle sockets must be released here instead of waiting for the GC.
	defer transport.CloseIdleConnections()
	resp, _ := send(parent, client, req, true)
	return resp
}

// send performs req with client and reads the whole body (50 MB cap). The duration is the
// time to the last body byte, in full precision; HTTPExecResponse.Ms carries it in ms.
func send(parent context.Context, client *http.Client, req HTTPExecRequest, withBase64 bool) (HTTPExecResponse, time.Duration) {
	timeoutMs := req.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = 30000
	}

	ctx, cancel := context.WithTimeout(parent, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	// Register for external cancellation (Cancel button) while the request runs.
	if req.ID != "" {
		inFlight.Store(req.ID, cancel)
		defer inFlight.Delete(req.ID)
	}

	var bodyReader io.Reader
	if req.Body != "" {
		bodyReader = strings.NewReader(req.Body)
	}
	if req.BodyBase64 != "" {
		data, err := base64.StdEncoding.DecodeString(req.BodyBase64)
		if err != nil {
			return HTTPExecResponse{Error: &HTTPExecError{Code: "PARSE_ERR", Message: "the binary body is not valid base64"}}, 0
		}
		bodyReader = bytes.NewReader(data)
	}

	method := strings.ToUpper(req.Method)
	httpReq, err := http.NewRequestWithContext(ctx, method, req.URL, bodyReader)
	if err != nil {
		return HTTPExecResponse{Error: &HTTPExecError{Code: "INVALID_URL", Message: err.Error()}}, 0
	}

	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}

	browser, browserErr := newBrowserSend(&req, httpReq, client)
	if browserErr != nil {
		return HTTPExecResponse{Error: browserErr}, 0
	}
	if browser != nil {
		client = browser.client
		httpReq = browser.trackRemoteAddr(httpReq)
		if browser.ctx.EnforceCORS && browserrules.NeedsCORSPreflight(httpReq) {
			preflightStart := time.Now()
			preflightResp, msg, err := browser.ensurePreflight(ctx, httpReq)
			if err != nil {
				elapsed := time.Since(preflightStart)
				return HTTPExecResponse{Ms: elapsed.Milliseconds(), Error: &HTTPExecError{Code: "CORS_ERR", Message: "CORS preflight failed: " + err.Error()}}, elapsed
			}
			if msg != "" {
				elapsed := time.Since(preflightStart)
				resp := HTTPExecResponse{Ms: elapsed.Milliseconds(), Error: &HTTPExecError{Code: "CORS_ERR", Message: msg}}
				if preflightResp != nil {
					resp.Status = preflightResp.StatusCode
					resp.StatusText = strings.TrimPrefix(preflightResp.Status, fmt.Sprintf("%d ", preflightResp.StatusCode))
					resp.Headers = flattenHeaders(preflightResp.Header)
				}
				return resp, elapsed
			}
		}
	}

	start := time.Now()
	httpResp, err := client.Do(httpReq)
	elapsed := time.Since(start)

	if err != nil {
		if block, ok := errors.AsType[*browserBlockError](err); ok {
			resp := HTTPExecResponse{Ms: elapsed.Milliseconds(), Error: &HTTPExecError{Code: block.code, Message: block.msg}}
			if browser != nil {
				resp.Warnings = browser.warnings.snapshot()
			}
			return resp, elapsed
		}
		code := "CONN_ERR"
		switch ctx.Err() {
		case context.DeadlineExceeded:
			code = "TIMEOUT"
		case context.Canceled:
			code = "CANCELED"
		}
		msg := err.Error()
		if code == "CANCELED" {
			msg = "Request cancelled"
		}
		return HTTPExecResponse{Ms: elapsed.Milliseconds(), Error: &HTTPExecError{Code: code, Message: msg}}, elapsed
	}
	defer httpResp.Body.Close()

	if browser != nil && browser.ctx.EnforceCORS {
		if msg := browserrules.CheckCORSResponse(httpResp, browser.ctx); msg != "" {
			resp := HTTPExecResponse{
				Status:     httpResp.StatusCode,
				StatusText: strings.TrimPrefix(httpResp.Status, fmt.Sprintf("%d ", httpResp.StatusCode)),
				Headers:    flattenHeaders(httpResp.Header),
				Ms:         elapsed.Milliseconds(),
				Error:      &HTTPExecError{Code: "CORS_ERR", Message: msg},
			}
			browser.applyWarnings(&resp, httpResp, client)
			return resp, elapsed
		}
	}

	limited := io.LimitReader(httpResp.Body, 50<<20) // 50 MB response cap
	bodyBytes, err := io.ReadAll(limited)
	elapsed = time.Since(start)

	if err != nil {
		return HTTPExecResponse{Ms: elapsed.Milliseconds(), Error: &HTTPExecError{Code: "READ_ERR", Message: err.Error()}}, elapsed
	}

	statusText := strings.TrimPrefix(httpResp.Status, fmt.Sprintf("%d ", httpResp.StatusCode))

	resp := HTTPExecResponse{
		Status:      httpResp.StatusCode,
		StatusText:  statusText,
		Headers:     flattenHeaders(httpResp.Header),
		Body:        string(bodyBytes),
		ContentType: httpResp.Header.Get("Content-Type"),
		Ms:          elapsed.Milliseconds(),
		Size:        len(bodyBytes),
	}
	if withBase64 {
		resp.BodyBase64 = base64.StdEncoding.EncodeToString(bodyBytes)
	}
	if browser != nil {
		browser.applyWarnings(&resp, httpResp, client)
	}
	return resp, elapsed
}

// flattenHeaders joins multi-value response headers the way the frontend
// contract expects them.
func flattenHeaders(header http.Header) map[string]string {
	out := make(map[string]string, len(header))
	for k, vs := range header {
		out[k] = strings.Join(vs, ", ")
	}
	return out
}

// buildClient prepares the transport and client for req: PSD2 headers and QWAC, mTLS, hosts
// map, adOmnia's proxy/CA policy and the redirect rules. Execute builds one per call; the load
// test Client builds one and reuses it, so both send with the same configuration.
func buildClient(req *HTTPExecRequest) (*http.Client, *http.Transport, *HTTPExecError) {
	transport, execErr := buildTransport(req)
	if execErr != nil {
		return nil, nil, execErr
	}
	return newClient(transport, req), transport, nil
}

// buildTransport applies PSD2 (headers and QWAC), mTLS, the hosts map and the proxy/CA policy.
func buildTransport(req *HTTPExecRequest) (*http.Transport, *HTTPExecError) {
	tlsCfg := &tls.Config{InsecureSkipVerify: req.SkipTLSVerify} //nolint:gosec
	if err := preparePSD2(req, tlsCfg); err != nil {
		return nil, &HTTPExecError{Code: "PSD2_ERR", Message: err.Error()}
	}

	// mTLS: load a client certificate when a PEM path is configured.
	if strings.TrimSpace(req.ClientCertPEM) != "" && (req.PSD2 == nil || !req.PSD2.Enabled) {
		cert, err := loadClientCert(req.ClientCertPEM, req.ClientCertPassphrase)
		if err != nil {
			return nil, &HTTPExecError{Code: "MTLS_ERR", Message: err.Error()}
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}

	transport := &http.Transport{
		TLSClientConfig: tlsCfg,
		DialContext:     buildDialerWithHosts(req.HostsMap),
	}
	// Proxy e CA aziendali di adOmnia; le richieste dell'utente non sono bloccate dal modo offline.
	if err := netpolicy.Apply(transport); err != nil {
		return nil, &HTTPExecError{Code: "NETWORK_SETTINGS", Message: err.Error()}
	}
	if netroute.ID() != "" {
		transport.Proxy = nil // the proxy belongs to the network of this computer, the request starts from the server
	}
	return transport, nil
}

// newClient wraps transport with req's cookie jar and redirect rules.
func newClient(transport *http.Transport, req *HTTPExecRequest) *http.Client {
	return &http.Client{Transport: transport, Jar: getCookieJar(req.CookieJarID), CheckRedirect: checkRedirect(req, nil)}
}

// checkRedirect builds the redirect policy for req: the adOmnia credential
// stripping plus, when browser is non-nil, the browser redirect rules (origin
// taint, method replay, CORS/CSP re-checks and preflight on the hop).
func checkRedirect(req *HTTPExecRequest, browser *browserSend) func(r *http.Request, via []*http.Request) error {
	maxRedirects := req.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = 10
	}
	// StripAuthOnRedirect defaults to true unless the caller explicitly opted out.
	stripAuth := req.StripAuthOnRedirect == nil || *req.StripAuthOnRedirect
	return func(r *http.Request, via []*http.Request) error {
		if !req.FollowRedirects {
			return http.ErrUseLastResponse
		}
		if len(via) >= maxRedirects {
			return http.ErrUseLastResponse
		}
		if len(via) > 0 {
			original := via[0].URL
			// F-a657cee3be: credentials never survive a change of scheme (https->http
			// downgrade) or port, even on the same host and even when stripping was
			// opted out; the option additionally covers host changes.
			if r.URL.Scheme != original.Scheme || r.URL.Port() != original.Port() ||
				(stripAuth && !strings.EqualFold(r.URL.Hostname(), original.Hostname())) {
				r.Header.Del("Authorization")
				r.Header.Del("Cookie")
			}
		}
		if browser != nil {
			return browser.followRedirect(r, via)
		}
		return nil
	}
}

func preparePSD2(req *HTTPExecRequest, tlsCfg *tls.Config) error {
	if req.PSD2 == nil || !req.PSD2.Enabled {
		return nil
	}
	builder := psd2.BerlinHeaderBuilder{}
	built, err := builder.Build(psd2.HeaderBuildInput{Operation: req.PSD2.Operation, Headers: req.Headers})
	if err != nil {
		return err
	}
	req.Headers = built.Headers
	if err := builder.Validate(psd2.HeaderBuildInput{Operation: req.PSD2.Operation, Headers: req.Headers}); err != nil {
		return err
	}
	if strings.TrimSpace(req.PSD2.QWACPath) == "" {
		return fmt.Errorf("QWAC certificate is required for PSD2 mTLS")
	}
	manager := psd2.FileCertificateManager{}
	qwac, err := manager.Load(req.PSD2.QWACPath, req.PSD2.QWACPassword)
	if err != nil {
		return fmt.Errorf("load QWAC: %w", err)
	}
	tlsCfg.Certificates = []tls.Certificate{qwac.TLS}
	if !req.PSD2.Sign {
		return nil
	}
	qseal, err := manager.Load(req.PSD2.QSEALPath, req.PSD2.QSEALPassword)
	if err != nil {
		return fmt.Errorf("load QSEAL: %w", err)
	}
	parsedURL, err := url.Parse(req.URL)
	if err != nil {
		return fmt.Errorf("parse request URL for signing: %w", err)
	}
	target := parsedURL.EscapedPath()
	if target == "" {
		target = "/"
	}
	if parsedURL.RawQuery != "" {
		target += "?" + parsedURL.RawQuery
	}
	result, err := (psd2.RSASigner{}).Sign(psd2.SignInput{Method: req.Method, Target: target, Body: []byte(req.Body), Headers: req.Headers, Credential: qseal, KeyID: req.PSD2.KeyID})
	if err != nil {
		return err
	}
	req.Headers[psd2.HeaderDigest] = result.Digest
	req.Headers[psd2.HeaderSignature] = result.Signature
	req.Headers[psd2.HeaderSignatureCertificate] = result.SignatureCertificate
	return nil
}

// loadClientCert reads a PEM file containing a certificate and private key for
// mutual TLS. An encrypted private key is decrypted with the given passphrase.
func loadClientCert(path, passphrase string) (tls.Certificate, error) {
	pemData, err := os.ReadFile(path)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("read client certificate: %w", err)
	}

	var certPEM, keyPEM []byte
	decrypted := false
	rest := pemData
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		switch {
		case strings.Contains(block.Type, "CERTIFICATE"):
			certPEM = append(certPEM, pem.EncodeToMemory(block)...)
		case strings.Contains(block.Type, "PRIVATE KEY"):
			if x509.IsEncryptedPEMBlock(block) { //nolint:staticcheck // legacy encrypted PEM support
				if passphrase == "" {
					return tls.Certificate{}, fmt.Errorf("client certificate key is encrypted but no passphrase was provided")
				}
				plain, derr := x509.DecryptPEMBlock(block, []byte(passphrase)) //nolint:staticcheck
				if derr != nil {
					return tls.Certificate{}, fmt.Errorf("decrypt client certificate key: %w", derr)
				}
				block = &pem.Block{Type: block.Type, Bytes: plain}
				decrypted = true
			}
			keyPEM = append(keyPEM, pem.EncodeToMemory(block)...)
		}
	}

	if len(certPEM) == 0 || len(keyPEM) == 0 {
		return tls.Certificate{}, fmt.Errorf("client certificate PEM must contain both a CERTIFICATE and a PRIVATE KEY block")
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil && decrypted {
		// Legacy PEM encryption has no integrity check: a wrong passphrase can pass the padding
		// check by chance (about 1 in 256) and only fail here, as an unreadable key.
		return tls.Certificate{}, fmt.Errorf("decrypt client certificate key: wrong passphrase or damaged key: %w", err)
	}
	return cert, err
}
