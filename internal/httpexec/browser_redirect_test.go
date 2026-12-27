// Redirect scenarios for adOmnia's header-based request model, plus the browser-only redirect rules
// (origin taint, method replay, URL-credential refusal).

package httpexec

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestRedirectKeepsAuthorizationOnTheSameHost covers the same-host scenario
// to the emulated send: a same-origin redirect keeps the Authorization header.
func TestRedirectKeepsAuthorizationOnTheSameHost(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/end", http.StatusFound)
			return
		}
		got = r.Header.Get("Authorization")
	}))
	defer server.Close()

	req := browserReq(server.URL + "/start")
	req.BrowserEmulation = true
	req.BrowserOrigin = server.URL
	req.Headers = map[string]string{"Authorization": "Bearer SECRET"}

	executeOK(t, req)
	if got != "Bearer SECRET" {
		t.Fatalf("expected a same-host redirect to keep the header, got %q", got)
	}
}

// TestRedirectToAnotherHostDropsAuthorization ports the cross-host scenarios.
// The hop goes from example.test to sub.example.test (both dialed to the test
// server through the hosts map): Go's client copies Authorization to subdomain
// hops, so the adOmnia policy and the browser rules are what actually decide.
// Default policy strips; the explicit opt-out keeps; browser emulation strips
// again because a cross-origin hop taints the origin — the browser rule wins
// over the opt-out, like a real fetch.
func TestRedirectToAnotherHostDropsAuthorization(t *testing.T) {
	var got string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			target := strings.Replace(server.URL, "127.0.0.1", "sub.example.test", 1) + "/end"
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		got = r.Header.Get("Authorization")
	}))
	defer server.Close()
	port := strings.TrimPrefix(server.URL, "http://127.0.0.1:")
	hosts := []HostMapEntry{
		{Host: "example.test", IP: "127.0.0.1", Enabled: true},
		{Host: "sub.example.test", IP: "127.0.0.1", Enabled: true},
	}

	newReq := func() HTTPExecRequest {
		req := browserReq("http://example.test:" + port + "/start")
		req.HostsMap = hosts
		req.Headers = map[string]string{"Authorization": "Bearer SECRET"}
		return req
	}

	// Default policy: cross-host strips the credentials.
	got = ""
	executeOK(t, newReq())
	if got != "" {
		t.Fatalf("default policy must drop Authorization on a cross-host redirect, got %q", got)
	}

	// Explicit opt-out: the existing adOmnia policy keeps them on a hop Go
	// would copy (same scheme and port, subdomain host).
	got = ""
	optOut := newReq()
	optOut.StripAuthOnRedirect = new(false)
	executeOK(t, optOut)
	if got != "Bearer SECRET" {
		t.Fatalf("opted-out policy must keep Authorization on a subdomain redirect, got %q", got)
	}

	// Browser emulation: the cross-origin hop strips Authorization even when
	// the adOmnia opt-out would keep it.
	got = ""
	emulated := newReq()
	emulated.StripAuthOnRedirect = new(false)
	emulated.BrowserEmulation = true
	emulated.BrowserOrigin = "http://example.test:" + port
	executeOK(t, emulated)
	if got != "" {
		t.Fatalf("browser emulation must strip Authorization on a cross-origin hop even when opted out, got %q", got)
	}
}

// TestRedirectFromHTTPSToHTTPDropsAuthorizationEvenWhenFollowed ports the
// downgrade scenario to an emulated send: the plain-http hop never sees the
// header, and the loopback target stays exempt from mixed-content blocking.
func TestRedirectFromHTTPSToHTTPDropsAuthorizationEvenWhenFollowed(t *testing.T) {
	var got string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("ok"))
	}))
	defer target.Close()
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/final", http.StatusFound)
	}))
	defer source.Close()

	req := browserReq(source.URL + "/start")
	req.SkipTLSVerify = true
	req.BrowserEmulation = true
	req.BrowserOrigin = source.URL
	req.StripAuthOnRedirect = new(false)
	req.Headers = map[string]string{"Authorization": "Bearer SECRET"}

	executeOK(t, req)
	if got != "" {
		t.Fatalf("expected a downgrade to plain HTTP to drop the header, got %q", got)
	}
}

// TestBrowserRedirectRestoresPutOn301 proves method replay: Go rewrites every
// 301/302 to GET, but the fetch spec only rewrites POST, so the emulated send
// restores PUT and replays the body. The non-emulated control keeps Go's
// default, proving the behavior is opt-in.
func TestBrowserRedirectRestoresPutOn301(t *testing.T) {
	type seen struct {
		method string
		body   string
	}
	results := make(chan seen, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/end", http.StatusMovedPermanently)
			return
		}
		body, _ := io.ReadAll(r.Body)
		results <- seen{method: r.Method, body: string(body)}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	newReq := func() HTTPExecRequest {
		req := browserReq(server.URL + "/start")
		req.Method = http.MethodPut
		req.Body = "payload"
		return req
	}

	executeOK(t, newReq())
	if got := <-results; got.method != http.MethodGet {
		t.Fatalf("plain send keeps Go's 301 rewrite, got method %q", got.method)
	}

	emulated := newReq()
	emulated.BrowserEmulation = true
	emulated.BrowserOrigin = server.URL
	executeOK(t, emulated)
	if got := <-results; got.method != http.MethodPut || got.body != "payload" {
		t.Fatalf("emulated send must restore PUT and replay the body on 301, got %+v", got)
	}
}

// TestBrowserRedirectPostBecomesGetOn302 covers the other half of method
// replay: a POST rewritten to GET keeps neither body nor content headers.
// Modern Go already strips the body headers itself, so the emulated send must
// match the plain send here — the observable emulation difference is the
// non-POST method restore in TestBrowserRedirectRestoresPutOn301.
func TestBrowserRedirectPostBecomesGetOn302(t *testing.T) {
	type seen struct {
		method      string
		body        string
		contentType string
	}
	results := make(chan seen, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/end", http.StatusFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		results <- seen{method: r.Method, body: string(body), contentType: r.Header.Get("Content-Type")}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	newReq := func() HTTPExecRequest {
		req := browserReq(server.URL + "/start")
		req.Method = http.MethodPost
		req.Body = `{"a":1}`
		req.Headers = map[string]string{"Content-Type": "application/json"}
		return req
	}

	executeOK(t, newReq())
	if got := <-results; got.method != http.MethodGet || got.body != "" || got.contentType != "" {
		t.Fatalf("plain send: Go rewrites POST to GET without body headers, got %+v", got)
	}

	emulated := newReq()
	emulated.BrowserEmulation = true
	emulated.BrowserOrigin = server.URL
	executeOK(t, emulated)
	if got := <-results; got.method != http.MethodGet || got.body != "" || got.contentType != "" {
		t.Fatalf("emulated send must match: POST becomes GET without body or content headers, got %+v", got)
	}
}

// TestRedirectDoesNotRestoreAuthorizationAfterAnotherHost covers the
// multi-hop API-key scenario for the Authorization header: once a cross-host hop
// strips the credential, a later hop must not see it again (Go recopying the
// initial headers must not resurrect it).
func TestRedirectDoesNotRestoreAuthorizationAfterAnotherHost(t *testing.T) {
	var hops []string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hops = append(hops, r.Header.Get("Authorization"))
		foreign := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
		if len(hops) < 3 {
			http.Redirect(w, r, foreign+"/next", http.StatusFound)
		}
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.Headers = map[string]string{"Authorization": "Bearer SECRET"}

	executeOK(t, req)
	if got := strings.Join(hops, ","); got != "Bearer SECRET,," {
		t.Fatalf("credentials per hop = %q", got)
	}
}

// TestRedirectResponseMustPassCORS proves the redirect response itself is
// checked: a cross-origin hop whose 302 lacks Access-Control-Allow-Origin is
// blocked before the target is ever contacted.
func TestRedirectResponseMustPassCORS(t *testing.T) {
	var reached bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// No CORS headers on the redirect response: a browser blocks the hop.
		http.Redirect(w, r, target.URL+"/end", http.StatusFound)
	}))
	defer source.Close()

	req := browserReq(source.URL + "/start")
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "CORS_ERR" || !strings.Contains(resp.Error.Message, "redirect") {
		t.Fatalf("expected the redirect response to fail CORS, got %+v", resp.Error)
	}
	if reached {
		t.Fatal("the redirect target must not be contacted after a CORS block")
	}
}

// TestRedirectBlocksURLCredentials ports the browser rule that refuses a
// redirect target carrying userinfo once the send is cross-origin, and proves
// the credentials are redacted from the error message.
func TestRedirectBlocksURLCredentials(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
			target := strings.Replace(server.URL, "http://", "http://user:pass@", 1) + "/end"
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL + "/start")
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "CORS_ERR" || !strings.Contains(resp.Error.Message, "carries credentials in the URL") {
		t.Fatalf("expected the userinfo redirect to be refused, got %+v", resp.Error)
	}
	if strings.Contains(resp.Error.Message, "pass") {
		t.Fatalf("the error must redact the URL credentials, got %q", resp.Error.Message)
	}
}
