package proxy

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startProxy starts the real interceptor listener through the control API.
func startProxy(t *testing.T, cfg map[string]any) int {
	t.Helper()
	port := freePort(t)
	cfg["port"] = port
	rec := call(t, http.MethodPost, "/proxy/start", cfg)
	if rec.Code != 200 {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	if out := decode(t, rec); out["port"] != float64(port) {
		t.Fatalf("start answered %v", out)
	}
	return port
}

func proxiedClient(port int, roots *x509.CertPool) *http.Client {
	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(proxyURL),
			TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			DisableKeepAlives: true,
		},
	}
}

func TestProxyStartForwardStop(t *testing.T) {
	resetProxyState(t)
	up := echoUpstream(t)
	proxyRules = []ProxyRule{{ID: "1", Type: "intercept", Target: "/never", Enabled: true}}

	port := startProxy(t, map[string]any{
		"settings":      map[string]any{"maxTrafficEntries": 2, "reqBodyLimitKB": 1, "respBodyLimitKB": 1},
		"upstreamProxy": "::not a url",
		"noProxyHosts":  "a.test, b.test\nc.test",
	})
	if strings.Join(noProxyHosts, ",") != "a.test,b.test,c.test" || upstreamProxyURL != nil {
		t.Errorf("upstream config = %v %v", upstreamProxyURL, noProxyHosts)
	}
	if strings.Join(breakpoints, ",") != "/never" {
		t.Errorf("breakpoints not synced from intercept rules: %v", breakpoints)
	}

	client := proxiedClient(port, nil)
	for i := range 3 {
		resp, err := client.Get(fmt.Sprintf("%s/n%d", up.URL, i))
		if err != nil {
			t.Fatalf("request through proxy: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if !strings.HasPrefix(string(body), fmt.Sprintf("GET /n%d", i)) {
			t.Fatalf("proxied body = %q", body)
		}
	}

	out := decode(t, call(t, http.MethodGet, "/proxy/traffic", nil))
	if out["running"] != true || out["port"] != float64(port) || out["count"] != float64(2) {
		t.Fatalf("traffic = %v", out)
	}
	if entries := out["entries"].([]any); entries[1].(map[string]any)["url"] != up.URL+"/n2" {
		t.Errorf("max entries did not keep the newest: %v", entries)
	}

	// Restart with explicit breakpoints and a valid upstream: the old server is shut down.
	port2 := startProxy(t, map[string]any{"breakpoints": []string{"x"}, "upstreamProxy": "http://corp:3128"})
	if upstreamProxyURL == nil || upstreamProxyURL.Host != "corp:3128" || breakpoints[0] != "x" {
		t.Errorf("restart config = %v %v", upstreamProxyURL, breakpoints)
	}
	if _, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond); err == nil && port != port2 {
		t.Error("old listener still accepting after restart")
	}

	if rec := call(t, http.MethodDelete, "/proxy/traffic", nil); rec.Code != 200 || len(trafficSnapshot()) != 0 {
		t.Fatalf("clear traffic = %d, %d left", rec.Code, len(trafficSnapshot()))
	}
	if rec := call(t, http.MethodPost, "/proxy/stop", nil); rec.Code != 200 {
		t.Fatalf("stop = %d", rec.Code)
	}
	if out := decode(t, call(t, http.MethodGet, "/proxy/traffic", nil)); out["running"] != false {
		t.Errorf("still running after stop: %v", out)
	}
	if rec := call(t, http.MethodPost, "/proxy/stop", nil); rec.Code != 200 {
		t.Fatalf("second stop = %d", rec.Code)
	}
}

func TestProxyStartErrors(t *testing.T) {
	resetProxyState(t)
	if rec := call(t, http.MethodGet, "/proxy/start", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("start GET = %d", rec.Code)
	}
	if rec := call(t, http.MethodGet, "/proxy/stop", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("stop GET = %d", rec.Code)
	}
	if rec := call(t, http.MethodPost, "/proxy/start", "{"); rec.Code != http.StatusBadRequest {
		t.Errorf("start bad json = %d", rec.Code)
	}

	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	rec := call(t, http.MethodPost, "/proxy/start", map[string]any{"port": port})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("start on busy port = %d", rec.Code)
	}
	mustContain(t, rec.Body.String(), fmt.Sprintf("cannot listen on port %d", port))
}

func TestHTTPSInterception(t *testing.T) {
	resetProxyState(t)
	Configure(t.TempDir(), nil)
	up := echoUpstream(t)

	if rec := call(t, http.MethodPost, "/proxy/ca/generate", nil); rec.Code != 200 {
		t.Fatalf("generate CA = %d %s", rec.Code, rec.Body.String())
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caCertPEM) {
		t.Fatal("generated CA is not valid PEM")
	}

	target := httptest.NewUnstartedServer(nil) // only to reserve a host:port for the HTTPS URL
	httpsHost := target.Listener.Addr().String()
	target.Close()

	dir := t.TempDir()
	local := filepath.Join(dir, "local.txt")
	if err := os.WriteFile(local, []byte("from disk"), 0o600); err != nil {
		t.Fatal(err)
	}
	mapLocalRules = []mapLocalRule{
		{Pattern: "https://" + httpsHost + "/local", FilePath: local, ContentType: "text/plain"},
		{Pattern: "https://" + httpsHost + "/broken", FilePath: filepath.Join(dir, "nope")},
	}
	mapRemoteRules = []mapRemoteRule{{Pattern: "https://" + httpsHost + "/remote/*", Replacement: up.URL + "/*"}}
	breakpoints = []string{"/drop"}

	httpsEnabled = true
	// The interceptor handler is served directly: behind the /proxy/start ServeMux a
	// CONNECT request (empty path) does not match the "/" pattern and gets a 404.
	proxySrv := httptest.NewServer(http.HandlerFunc(interceptHandler))
	defer proxySrv.Close()
	client := proxiedClient(proxySrv.Listener.Addr().(*net.TCPAddr).Port, roots)
	get := func(path string) (int, string, error) {
		resp, err := client.Get("https://" + httpsHost + path)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body), nil
	}

	if status, body, err := get("/local"); err != nil || status != 200 || body != "from disk" {
		t.Fatalf("https map local = %d %q %v", status, body, err)
	}
	if status, body, err := get("/remote/abc"); err != nil || status != 200 || !strings.HasPrefix(body, "GET /abc") {
		t.Fatalf("https map remote = %d %q %v", status, body, err)
	}
	if e := waitLastEntry(t, func(e trafficEntry) bool { return e.URL == up.URL+"/abc" }); e.Status != 200 {
		t.Errorf("https entry = %+v", e)
	}

	// Broken map-local and an unreachable upstream close the tunnel without a response.
	if _, _, err := get("/broken"); err == nil {
		t.Error("broken map local returned a response")
	}
	mustContain(t, waitLastEntry(t, func(e trafficEntry) bool { return strings.Contains(e.Error, "map-local") }).Error, "map-local")
	if _, _, err := get("/unreachable"); err == nil {
		t.Error("unreachable upstream returned a response")
	}
	if waitLastEntry(t, func(e trafficEntry) bool { return strings.Contains(e.URL, "/unreachable") }).Error == "" {
		t.Error("upstream failure not recorded")
	}

	type result struct {
		status int
		body   string
		err    error
	}
	dropped := make(chan result, 1)
	go func() {
		status, body, err := get("/drop")
		dropped <- result{status, body, err}
	}()
	bp := waitPending(t, 1)[0].(map[string]any)
	call(t, http.MethodPost, "/proxy/breakpoint/resume", map[string]any{"id": bp["id"], "action": "abort"})
	if r := <-dropped; r.err != nil || r.status != http.StatusGatewayTimeout || r.body != "breakpoint aborted" {
		t.Fatalf("https breakpoint abort = %+v", r)
	}

	hostCertCacheMu.RLock()
	_, cached := hostCertCache["127.0.0.1"]
	hostCertCacheMu.RUnlock()
	if !cached {
		t.Error("host certificate not cached")
	}
}

func TestConnectRefusedWithoutHTTPS(t *testing.T) {
	resetProxyState(t)
	rec := httptest.NewRecorder()
	interceptHandler(rec, httptest.NewRequest(http.MethodConnect, "http://example.test:443", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("CONNECT without https = %d", rec.Code)
	}

	httpsEnabled = true
	rec = httptest.NewRecorder() // a recorder cannot be hijacked
	interceptHandler(rec, httptest.NewRequest(http.MethodConnect, "http://example.test:443", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("CONNECT without hijacker = %d", rec.Code)
	}
}

func TestBuildHTTPResponse(t *testing.T) {
	got := string(buildHTTPResponse(299, map[string]string{"X-A": "1"}, []byte("hi")))
	for _, want := range []string{"HTTP/1.1 299 Unknown\r\n", "X-A: 1\r\n", "Content-Length: 2\r\n\r\nhi"} {
		mustContain(t, got, want)
	}
	mustContain(t, string(buildHTTPResponse(404, nil, nil)), "HTTP/1.1 404 Not Found\r\n")
}

func TestCALifecycle(t *testing.T) {
	resetProxyState(t)
	dir := t.TempDir()
	Configure(dir, nil)

	if out := decode(t, call(t, http.MethodGet, "/proxy/ca/status", nil)); out["exists"] != false {
		t.Fatalf("status before generate = %v", out)
	}
	if rec := call(t, http.MethodGet, "/proxy/ca/export", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("export without CA = %d", rec.Code)
	}
	if _, err := getOrCreateHostCert("a.test"); err == nil {
		t.Fatal("host cert created without a CA")
	}
	if rec := call(t, http.MethodGet, "/proxy/ca/generate", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("generate GET = %d", rec.Code)
	}
	if rec := call(t, http.MethodPost, "/proxy/ca/generate", nil); rec.Code != 200 {
		t.Fatalf("generate = %d", rec.Code)
	}
	if out := decode(t, call(t, http.MethodGet, "/proxy/ca/status", nil)); out["exists"] != true {
		t.Fatalf("status after generate = %v", out)
	}
	for _, name := range []string{"adomnia-ca.pem", "adomnia-ca-key.pem"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s not persisted: %v", name, err)
		}
	}

	pemRec := call(t, http.MethodGet, "/proxy/ca/export", nil)
	block, _ := pem.Decode(pemRec.Body.Bytes())
	if pemRec.Code != 200 || block == nil || pemRec.Header().Get("Content-Type") != "application/x-pem-file" {
		t.Fatalf("pem export = %d %v", pemRec.Code, pemRec.Header())
	}
	derRec := call(t, http.MethodGet, "/proxy/ca/export?format=crt", nil)
	cert, err := x509.ParseCertificate(derRec.Body.Bytes())
	if err != nil || !cert.IsCA || cert.Subject.CommonName != "adOmnia Interception CA" {
		t.Fatalf("crt export = %v %v", cert, err)
	}
	mustContain(t, derRec.Header().Get("Content-Disposition"), "adomnia-ca.crt")
	if rec := call(t, http.MethodGet, "/proxy/ca/export?format=p12", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("unsupported export = %d", rec.Code)
	}

	// Host certificates: signed by the CA, cached, host:port accepted.
	hc, err := getOrCreateHostCert("svc.test:443")
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(hc.Certificate[0])
	if leaf.Subject.CommonName != "svc.test" || leaf.CheckSignatureFrom(cert) != nil {
		t.Fatalf("host cert = %v", leaf.Subject)
	}
	again, _ := getOrCreateHostCert("svc.test")
	if again != hc {
		t.Error("host cert not served from cache")
	}

	// AutoLoadCA restores the persisted CA after an in-memory reset.
	caCertPEM, caKeyPEM = nil, nil
	AutoLoadCA()
	if caCertPEM == nil || caKeyPEM == nil {
		t.Fatal("AutoLoadCA did not restore the CA")
	}

	// Broken CA material is reported, never used.
	saved := caCertPEM
	caCertPEM = []byte("not pem")
	hostCertCache = map[string]*cachedHostCert{}
	if _, err := getOrCreateHostCert("x.test"); err == nil {
		t.Error("undecodable CA accepted")
	}
	if rec := call(t, http.MethodGet, "/proxy/ca/export?format=der", nil); rec.Code != http.StatusInternalServerError {
		t.Errorf("der export of broken CA = %d", rec.Code)
	}
	caCertPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("garbage")})
	if _, err := getOrCreateHostCert("x.test"); err == nil {
		t.Error("unparsable CA accepted")
	}
	caCertPEM = saved

	if rec := call(t, http.MethodGet, "/proxy/ca/delete", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("delete GET = %d", rec.Code)
	}
	if rec := call(t, http.MethodPost, "/proxy/ca/delete", nil); rec.Code != 200 {
		t.Fatalf("delete = %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(dir, "adomnia-ca.pem")); !os.IsNotExist(err) {
		t.Fatalf("CA file still on disk: %v", err)
	}
	AutoLoadCA()
	if caCertPEM != nil {
		t.Fatal("AutoLoadCA loaded a deleted CA")
	}
	// Only the certificate on disk, no key: nothing is loaded.
	if err := os.WriteFile(filepath.Join(dir, "adomnia-ca.pem"), saved, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := loadCAFromDisk(); ok {
		t.Fatal("CA loaded without its key")
	}
}

func TestResolveHostIPs(t *testing.T) {
	ips := resolveHostIPs("127.0.0.1")
	if len(ips) != 1 || !ips[0].Equal(net.ParseIP("127.0.0.1")) {
		t.Fatalf("resolveHostIPs(127.0.0.1) = %v", ips)
	}
	if ips := resolveHostIPs("::1"); len(ips) != 1 || !ips[0].Equal(net.IPv6loopback) {
		t.Fatalf("resolveHostIPs(::1) = %v", ips)
	}
}
