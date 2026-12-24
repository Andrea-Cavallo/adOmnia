package httpexec

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/psd2"
)

// ─── Fixture ────────────────────────────────────────────────────────────────

type certFixture struct {
	certPEM []byte
	keyDER  []byte
}

var (
	fixtureOnce sync.Once
	fixture     certFixture
	fixtureErr  error
)

// testCert genera una sola volta un certificato RSA autofirmato con la sua chiave.
func testCert(t *testing.T) certFixture {
	t.Helper()
	fixtureOnce.Do(func() {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			fixtureErr = err
			return
		}
		template := &x509.Certificate{
			SerialNumber: big.NewInt(1),
			Subject:      pkix.Name{CommonName: "adomnia-test"},
			NotBefore:    time.Now().Add(-time.Hour),
			NotAfter:     time.Now().Add(24 * time.Hour),
		}
		der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
		if err != nil {
			fixtureErr = err
			return
		}
		fixture = certFixture{
			certPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
			keyDER:  x509.MarshalPKCS1PrivateKey(key),
		}
	})
	if fixtureErr != nil {
		t.Fatal(fixtureErr)
	}
	return fixture
}

func writeFile(t *testing.T, name string, parts ...[]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	var data []byte
	for _, part := range parts {
		data = append(data, part...)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func certAndKeyFile(t *testing.T) string {
	f := testCert(t)
	return writeFile(t, "client.pem", f.certPEM, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: f.keyDER}))
}

func encryptedCertFile(t *testing.T, passphrase string) string {
	f := testCert(t)
	block, err := x509.EncryptPEMBlock(rand.Reader, "RSA PRIVATE KEY", f.keyDER, []byte(passphrase), x509.PEMCipherAES256) //nolint:staticcheck // the legacy format is what loadClientCert supports
	if err != nil {
		t.Fatal(err)
	}
	return writeFile(t, "encrypted.pem", f.certPEM, pem.EncodeToMemory(block))
}

func decodeResponse(t *testing.T, raw string) HTTPExecResponse {
	t.Helper()
	var response HTTPExecResponse
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return response
}

func psd2Headers() map[string]string {
	return map[string]string{"Content-Type": "application/json", "PSU-IP-Address": "10.0.0.1"}
}

// ─── Execute ────────────────────────────────────────────────────────────────

func TestExecuteReturnsResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Add("X-Multi", "a")
		w.Header().Add("X-Multi", "b")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(r.Method + ":" + r.Header.Get("X-Test")))
	}))
	defer server.Close()

	response := decodeResponse(t, Execute(marshalRequest(t, HTTPExecRequest{Method: "post", URL: server.URL, Headers: map[string]string{"X-Test": "v"}, Body: "x"})))
	if response.Error != nil || response.Status != http.StatusCreated || response.StatusText != "Created" {
		t.Fatalf("response = %+v", response)
	}
	if response.Body != "POST:v" || response.BodyBase64 == "" || response.Size != 6 || response.ContentType != "text/plain" {
		t.Fatalf("body = %+v", response)
	}
	if response.Headers["X-Multi"] != "a, b" {
		t.Fatalf("multi-value header = %q", response.Headers["X-Multi"])
	}
}

func TestExecuteErrors(t *testing.T) {
	if r := decodeResponse(t, Execute("{")); r.Error == nil || r.Error.Code != "PARSE_ERR" {
		t.Fatalf("parse = %+v", r.Error)
	}
	if r := decodeResponse(t, ExecuteWithHooks("{", nil)); r.Error == nil || r.Error.Code != "PARSE_ERR" {
		t.Fatalf("hooks parse = %+v", r.Error)
	}
	if r := decodeResponse(t, Execute(marshalRequest(t, HTTPExecRequest{Method: "BAD METHOD", URL: "http://127.0.0.1/"}))); r.Error == nil || r.Error.Code != "INVALID_URL" {
		t.Fatalf("invalid = %+v", r.Error)
	}
	// Una porta chiusa: errore di connessione.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if r := decodeResponse(t, Execute(marshalRequest(t, HTTPExecRequest{Method: "GET", URL: "http://" + addr}))); r.Error == nil || r.Error.Code != "CONN_ERR" {
		t.Fatalf("conn = %+v", r.Error)
	}
}

func TestExecuteTimeoutAndCancel(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer close(release)

	timedOut := decodeResponse(t, Execute(marshalRequest(t, HTTPExecRequest{Method: "GET", URL: server.URL, TimeoutMs: 50})))
	if timedOut.Error == nil || timedOut.Error.Code != "TIMEOUT" {
		t.Fatalf("timeout = %+v", timedOut.Error)
	}

	Cancel("")        // id vuoto: no-op
	Cancel("unknown") // id sconosciuto: no-op
	done := make(chan HTTPExecResponse, 1)
	go func() {
		done <- decodeResponse(t, Execute(marshalRequest(t, HTTPExecRequest{ID: "req-cancel", Method: "GET", URL: server.URL, TimeoutMs: 10000})))
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := inFlight.Load("req-cancel"); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("request never registered")
		}
		time.Sleep(10 * time.Millisecond)
	}
	Cancel("req-cancel")
	select {
	case r := <-done:
		if r.Error == nil || r.Error.Code != "CANCELED" || r.Error.Message != "Request cancelled" {
			t.Fatalf("cancel = %+v", r.Error)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop the request")
	}
}

func TestExecuteRedirectRules(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("auth=" + r.Header.Get("Authorization")))
	}))
	defer target.Close()
	// La destinazione con un host diverso (localhost invece di 127.0.0.1).
	targetURL, err := url.Parse(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	otherHost := "http://localhost:" + targetURL.Port() + "/final"

	var hops atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/loop":
			hops.Add(1)
			http.Redirect(w, r, "/loop", http.StatusFound)
		default:
			http.Redirect(w, r, otherHost, http.StatusFound)
		}
	}))
	defer source.Close()

	headers := map[string]string{"Authorization": "Bearer secret"}
	noFollow := decodeResponse(t, Execute(marshalRequest(t, HTTPExecRequest{Method: "GET", URL: source.URL + "/go", Headers: headers})))
	if noFollow.Status != http.StatusFound {
		t.Fatalf("redirects off must return the 302: %+v", noFollow)
	}
	stripped := decodeResponse(t, Execute(marshalRequest(t, HTTPExecRequest{Method: "GET", URL: source.URL + "/go", Headers: headers, FollowRedirects: true, StripAuthOnRedirect: boolPtr(true)})))
	if stripped.Body != "auth=" {
		t.Fatalf("cross-host redirect must drop Authorization: %q", stripped.Body)
	}
	limited := decodeResponse(t, Execute(marshalRequest(t, HTTPExecRequest{Method: "GET", URL: source.URL + "/loop", FollowRedirects: true, MaxRedirects: 2})))
	if limited.Status != http.StatusFound || hops.Load() != 2 {
		t.Fatalf("max redirects: status=%d hops=%d", limited.Status, hops.Load())
	}
}

func TestExecuteWithHooksTransformsRequestAndResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Header.Get("X-Plugin")))
	}))
	defer server.Close()

	var events []string
	raw := ExecuteWithHooks(marshalRequest(t, HTTPExecRequest{Method: "GET", URL: server.URL, Headers: map[string]string{}}), func(eventType, payload string) (string, error) {
		events = append(events, eventType)
		switch eventType {
		case "onRequest":
			var req HTTPExecRequest
			if err := json.Unmarshal([]byte(payload), &req); err != nil {
				return "", err
			}
			req.Headers["X-Plugin"] = "added"
			return marshalRequest(t, req), nil
		case "onResponse":
			var resp HTTPExecResponse
			if err := json.Unmarshal([]byte(payload), &resp); err != nil {
				return "", err
			}
			resp.Body += "+seen"
			out, err := json.Marshal(resp)
			return string(out), err
		}
		return payload, nil
	})
	response := decodeResponse(t, raw)
	if response.Body != "added+seen" || strings.Join(events, ",") != "onSend,onRequest,onResponse" {
		t.Fatalf("body=%q events=%v", response.Body, events)
	}

	cases := []struct {
		name string
		hook func(string, string) (string, error)
	}{
		{"invalid request JSON", func(e, p string) (string, error) {
			if e == "onSend" {
				return "{", nil
			}
			return p, nil
		}},
		{"response hook error", func(e, p string) (string, error) {
			if e == "onResponse" {
				return "", errors.New("nope")
			}
			return p, nil
		}},
		{"invalid response JSON", func(e, p string) (string, error) {
			if e == "onResponse" {
				return "[", nil
			}
			return p, nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := decodeResponse(t, ExecuteWithHooks(marshalRequest(t, HTTPExecRequest{Method: "GET", URL: server.URL}), tc.hook))
			if r.Error == nil || r.Error.Code != "PLUGIN_HOOK_ERR" {
				t.Fatalf("error = %+v", r.Error)
			}
		})
	}
}

func TestBatchWithHooksAndParseError(t *testing.T) {
	var batch BatchResponse
	if err := json.Unmarshal([]byte(ExecuteBatchWithHooks("{", nil)), &batch); err != nil || batch.Error == nil || batch.Error.Code != "PARSE_ERR" {
		t.Fatalf("batch parse = %+v, %v", batch.Error, err)
	}
}

// ─── Hosts map ──────────────────────────────────────────────────────────────

func TestHostsMapRedirectsTheDial(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.Host))
	}))
	defer server.Close()
	port := strings.TrimPrefix(server.URL, "http://127.0.0.1:")

	cases := []struct {
		name    string
		entries []HostMapEntry
	}{
		{"host entry", []HostMapEntry{{Host: "API.Example.Test", IP: "127.0.0.1", Enabled: true}}},
		{"host:port entry wins", []HostMapEntry{
			{Host: "api.example.test", IP: "192.0.2.1", Enabled: true},
			{Host: "api.example.test:" + port, IP: " 127.0.0.1 ", Enabled: true},
			{Host: "ignored.test", IP: "192.0.2.1", Enabled: false},
			{Host: "", IP: "127.0.0.1", Enabled: true},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := decodeResponse(t, Execute(marshalRequest(t, HTTPExecRequest{Method: "GET", URL: "http://api.example.test:" + port + "/", HostsMap: tc.entries, TimeoutMs: 5000})))
			if r.Error != nil || r.Body != "api.example.test:"+port {
				t.Fatalf("response = %+v (the Host header must stay the original name)", r)
			}
		})
	}

	// Indirizzo senza porta: si passa al dialer così com'è (e qui fallisce).
	dial := buildDialerWithHosts(nil)
	if conn, err := dial(context.Background(), "tcp", "no-port"); err == nil {
		_ = conn.Close() // non dovrebbe accadere
		t.Fatal("an address without port must fail to dial")
	}
}

// ─── mTLS ───────────────────────────────────────────────────────────────────

func TestLoadClientCert(t *testing.T) {
	f := testCert(t)
	if _, err := loadClientCert(certAndKeyFile(t), ""); err != nil {
		t.Fatalf("plain PEM: %v", err)
	}
	if _, err := loadClientCert(encryptedCertFile(t, "pw"), "pw"); err != nil {
		t.Fatalf("encrypted PEM: %v", err)
	}
	cases := []struct {
		name, path, pass, want string
	}{
		{"missing file", filepath.Join(t.TempDir(), "nope.pem"), "", "read client certificate"},
		{"no passphrase", encryptedCertFile(t, "pw"), "", "no passphrase"},
		{"wrong passphrase", encryptedCertFile(t, "pw"), "other", "decrypt"},
		{"cert only", writeFile(t, "cert.pem", f.certPEM), "", "must contain both"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := loadClientCert(tc.path, tc.pass); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestBuildTransportMTLS(t *testing.T) {
	req := HTTPExecRequest{ClientCertPEM: certAndKeyFile(t)}
	transport, execErr := buildTransport(&req)
	if execErr != nil || len(transport.TLSClientConfig.Certificates) != 1 {
		t.Fatalf("transport = %v, %+v", transport, execErr)
	}
	bad := HTTPExecRequest{ClientCertPEM: filepath.Join(t.TempDir(), "missing.pem")}
	if _, execErr := buildTransport(&bad); execErr == nil || execErr.Code != "MTLS_ERR" {
		t.Fatalf("bad cert = %+v", execErr)
	}
}

// ─── PSD2 ───────────────────────────────────────────────────────────────────

func TestPreparePSD2(t *testing.T) {
	certPath := certAndKeyFile(t)
	cases := []struct {
		name string
		req  HTTPExecRequest
		want string
	}{
		{"unknown operation", HTTPExecRequest{PSD2: &psd2.RequestConfig{Enabled: true, Operation: "x"}}, "unsupported PSD2 operation"},
		{"missing headers", HTTPExecRequest{PSD2: &psd2.RequestConfig{Enabled: true, Operation: psd2.OperationAISConsent}}, "missing required PSD2 headers"},
		{"missing QWAC", HTTPExecRequest{Headers: psd2Headers(), PSD2: &psd2.RequestConfig{Enabled: true, Operation: psd2.OperationAISConsent}}, "QWAC certificate is required"},
		{"bad QWAC", HTTPExecRequest{Headers: psd2Headers(), PSD2: &psd2.RequestConfig{Enabled: true, Operation: psd2.OperationAISConsent, QWACPath: filepath.Join(t.TempDir(), "x.pem")}}, "load QWAC"},
		{"bad QSEAL", HTTPExecRequest{Headers: psd2Headers(), PSD2: &psd2.RequestConfig{Enabled: true, Operation: psd2.OperationAISConsent, QWACPath: certPath, Sign: true}}, "load QSEAL"},
		{"bad URL", HTTPExecRequest{URL: "http://[::1", Headers: psd2Headers(), PSD2: &psd2.RequestConfig{Enabled: true, Operation: psd2.OperationAISConsent, QWACPath: certPath, QSEALPath: certPath, Sign: true}}, "parse request URL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.req
			if _, execErr := buildTransport(&req); execErr == nil || execErr.Code != "PSD2_ERR" || !strings.Contains(execErr.Message, tc.want) {
				t.Fatalf("err = %+v, want %q", execErr, tc.want)
			}
		})
	}

	signed := HTTPExecRequest{Method: "POST", URL: "https://bank.test/v1/consents?x=1", Body: "{}", Headers: psd2Headers(),
		PSD2: &psd2.RequestConfig{Enabled: true, Operation: psd2.OperationAISConsent, QWACPath: certPath, QSEALPath: certPath, Sign: true, KeyID: "kid"}}
	transport, execErr := buildTransport(&signed)
	if execErr != nil || len(transport.TLSClientConfig.Certificates) != 1 {
		t.Fatalf("signed = %+v", execErr)
	}
	for _, header := range []string{psd2.HeaderRequestID, psd2.HeaderDigest, psd2.HeaderSignature, psd2.HeaderSignatureCertificate} {
		if signed.Headers[header] == "" {
			t.Errorf("missing %s in %v", header, signed.Headers)
		}
	}

	unsigned := HTTPExecRequest{URL: "https://bank.test", Headers: psd2Headers(), PSD2: &psd2.RequestConfig{Enabled: true, Operation: psd2.OperationFCSConfirmation, QWACPath: certPath}}
	if _, execErr := buildTransport(&unsigned); execErr != nil || unsigned.Headers[psd2.HeaderSignature] != "" {
		t.Fatalf("unsigned = %+v, %v", execErr, unsigned.Headers)
	}
}

// ─── Load-test Client and Pool ──────────────────────────────────────────────

func TestClientSendsAndResignsPSD2(t *testing.T) {
	var mu sync.Mutex
	var requestIDs []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requestIDs = append(requestIDs, r.Header.Get(psd2.HeaderRequestID))
		mu.Unlock()
		_, _ = w.Write([]byte("hello"))
	}))
	defer server.Close()

	client, err := NewClient(HTTPExecRequest{Method: "post", URL: server.URL, Body: "{}", Headers: psd2Headers(),
		PSD2: &psd2.RequestConfig{Enabled: true, Operation: psd2.OperationAISConsent, QWACPath: certAndKeyFile(t)}}, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for range 2 {
		out := client.Send(context.Background())
		if out.Status != http.StatusOK || out.Bytes != 5 || out.ErrCode != "" {
			t.Fatalf("outcome = %+v", out)
		}
	}
	if len(requestIDs) != 2 || requestIDs[0] == "" || requestIDs[0] == requestIDs[1] {
		t.Fatalf("every PSD2 send needs a fresh X-Request-ID: %v", requestIDs)
	}
}

func TestClientFailures(t *testing.T) {
	if _, err := NewClient(HTTPExecRequest{ClientCertPEM: filepath.Join(t.TempDir(), "x.pem")}, 0); err == nil {
		t.Fatal("a bad certificate must fail NewClient")
	}

	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer close(release)

	slow, err := NewClient(HTTPExecRequest{Method: "GET", URL: server.URL, TimeoutMs: 50}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	if out := slow.Send(context.Background()); out.ErrCode != "TIMEOUT" {
		t.Fatalf("timeout = %+v", out)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if out := slow.Send(ctx); out.ErrCode != "CANCELED" || !out.Canceled {
		t.Fatalf("canceled = %+v", out)
	}

	invalid, err := NewClient(HTTPExecRequest{Method: "BAD METHOD", URL: server.URL}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if out := invalid.Send(context.Background()); out.ErrCode != "INVALID_URL" {
		t.Fatalf("invalid = %+v", out)
	}

	// PSD2 che fallisce al momento della firma per singola chiamata.
	psd2Client, err := NewClient(HTTPExecRequest{Method: "GET", URL: server.URL, Headers: psd2Headers(),
		PSD2: &psd2.RequestConfig{Enabled: true, Operation: psd2.OperationAISConsent, QWACPath: certAndKeyFile(t)}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	psd2Client.userHeaders = map[string]string{} // senza gli header obbligatori la firma per chiamata fallisce
	if out := psd2Client.Send(context.Background()); out.ErrCode != "PSD2_ERR" {
		t.Fatalf("psd2 = %+v", out)
	}
}

func TestPoolReusesTransportsAndCachesFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.URL.Path))
	}))
	defer server.Close()

	pool := NewPool(2)
	defer pool.Close()
	for _, path := range []string{"/a", "/b"} {
		resp, latency := pool.Execute(context.Background(), HTTPExecRequest{Method: "GET", URL: server.URL + path})
		if resp.Error != nil || resp.Body != path || resp.BodyBase64 != "" || latency < 0 {
			t.Fatalf("pool response = %+v, %v", resp, latency)
		}
	}
	if len(pool.transports) != 1 {
		t.Fatalf("same configuration must share one transport, got %d", len(pool.transports))
	}

	bad := HTTPExecRequest{Method: "GET", URL: server.URL, ClientCertPEM: filepath.Join(t.TempDir(), "x.pem")}
	for range 2 {
		resp, _ := pool.Execute(context.Background(), bad)
		if resp.Error == nil || resp.Error.Code != "MTLS_ERR" {
			t.Fatalf("bad cert = %+v", resp.Error)
		}
	}
	if len(pool.failures) != 1 {
		t.Fatalf("failure must be cached once, got %d", len(pool.failures))
	}

	certPath := certAndKeyFile(t)
	ok, _ := pool.Execute(context.Background(), HTTPExecRequest{Method: "GET", URL: server.URL + "/psd2", Headers: psd2Headers(),
		PSD2: &psd2.RequestConfig{Enabled: true, Operation: psd2.OperationAISConsent, QWACPath: certPath}})
	if ok.Error != nil || ok.Body != "/psd2" {
		t.Fatalf("psd2 pool = %+v", ok)
	}
	failed, _ := pool.Execute(context.Background(), HTTPExecRequest{Method: "GET", URL: server.URL,
		PSD2: &psd2.RequestConfig{Enabled: true, Operation: psd2.OperationAISConsent, QWACPath: certPath}})
	if failed.Error == nil || failed.Error.Code != "PSD2_ERR" {
		t.Fatalf("psd2 without headers = %+v", failed.Error)
	}
}
