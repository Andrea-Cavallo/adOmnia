// SameSite scenarios. Cookies are
// seeded through real Set-Cookie responses (the path a server uses) so the
// tracked jar records the SameSite metadata the standard jar drops.

package httpexec

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// sameSiteSeedCookies are the five classification cases: Strict, Lax, no
// SameSite attribute (browsers default to Lax), None without Secure (invalid)
// and None with Secure (the only cross-site sendable one).
func sameSiteSeedCookies() []*http.Cookie {
	return []*http.Cookie{
		{Name: "strict_c", Value: "1", Path: "/", Secure: true, SameSite: http.SameSiteStrictMode},
		{Name: "lax_c", Value: "2", Path: "/", Secure: true, SameSite: http.SameSiteLaxMode},
		{Name: "default_c", Value: "3", Path: "/", Secure: true},
		{Name: "none_insecure", Value: "4", Path: "/", Secure: false, SameSite: http.SameSiteNoneMode},
		{Name: "none_secure", Value: "5", Path: "/", Secure: true, SameSite: http.SameSiteNoneMode},
	}
}

// seedServer builds a test server whose /set endpoint writes the given cookies
// (with permissive CORS headers, so /set can also be the emulated request) and
// whose other paths go to handler.
func seedServer(t *testing.T, tls bool, cookies []*http.Cookie, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		for _, cookie := range cookies {
			http.SetCookie(w, cookie)
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/", handler)
	if tls {
		server := httptest.NewTLSServer(mux)
		t.Cleanup(server.Close)
		return server
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

// seedThroughSet stores the cookies by calling the server's /set endpoint with
// a plain send on the given jar.
func seedThroughSet(t *testing.T, jarID, serverURL string, skipTLS bool) {
	t.Helper()
	req := HTTPExecRequest{Method: http.MethodGet, URL: serverURL + "/set", CookieJarID: jarID, SkipTLSVerify: skipTLS, TimeoutMs: 10000}
	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error != nil {
		t.Fatalf("seed request failed: %+v", resp.Error)
	}
}

func TestCORSEmulationSameSiteFiltersOutgoingCookiesOnCrossSite(t *testing.T) {
	var gotCookieHeader string
	server := seedServer(t, true, sameSiteSeedCookies(), func(w http.ResponseWriter, r *http.Request) {
		gotCookieHeader = r.Header.Get("Cookie")
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.WriteHeader(http.StatusOK)
	})

	jarID := "test-samesite-out"
	defer ClearCookieJar(jarID)
	seedThroughSet(t, jarID, server.URL, true)

	req := browserReq(server.URL + "/check")
	req.SkipTLSVerify = true
	req.CookieJarID = jarID
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true
	req.BrowserWithCredentials = true

	resp := executeOK(t, req)
	if gotCookieHeader != "none_secure=5" {
		t.Fatalf("expected only SameSite=None; Secure cookie cross-site, got Cookie=%q", gotCookieHeader)
	}
	warnings := strings.Join(resp.Warnings, "\n")
	for _, name := range []string{"strict_c", "lax_c", "default_c", "none_insecure"} {
		if !strings.Contains(warnings, name) {
			t.Fatalf("expected SameSite warning for %q, got warnings:\n%s", name, warnings)
		}
	}
	if strings.Contains(warnings, "none_secure") {
		t.Fatalf("did not expect warning for valid SameSite=None; Secure cookie, got:\n%s", warnings)
	}
}

func TestCORSEmulationSameSiteAllowsLaxStrictDefaultOnSameSiteCrossOrigin(t *testing.T) {
	var gotCookieHeader string
	server := seedServer(t, true, sameSiteSeedCookies(), func(w http.ResponseWriter, r *http.Request) {
		gotCookieHeader = r.Header.Get("Cookie")
		w.Header().Set("Access-Control-Allow-Origin", "https://127.0.0.1:5173")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.WriteHeader(http.StatusOK)
	})

	jarID := "test-samesite-same"
	defer ClearCookieJar(jarID)
	seedThroughSet(t, jarID, server.URL, true)

	// Same registrable site as the target (127.0.0.1 over https) but a
	// different port: same-site, cross-origin.
	req := browserReq(server.URL + "/check")
	req.SkipTLSVerify = true
	req.CookieJarID = jarID
	req.BrowserOrigin = "https://127.0.0.1:5173"
	req.BrowserEnforceCORS = true
	req.BrowserWithCredentials = true

	resp := executeOK(t, req)
	for _, expected := range []string{"strict_c=1", "lax_c=2", "default_c=3", "none_secure=5"} {
		if !strings.Contains(gotCookieHeader, expected) {
			t.Fatalf("expected %q on same-site cross-origin request, got Cookie=%q", expected, gotCookieHeader)
		}
	}
	if strings.Contains(gotCookieHeader, "none_insecure") {
		t.Fatalf("SameSite=None without Secure must be blocked even same-site, got Cookie=%q", gotCookieHeader)
	}
	warnings := strings.Join(resp.Warnings, "\n")
	if !strings.Contains(warnings, "none_insecure") {
		t.Fatalf("expected SameSite=None without Secure warning, got:\n%s", warnings)
	}
}

func TestCORSEmulationSameSiteBlocksCrossSiteSetCookie(t *testing.T) {
	setCookies := []*http.Cookie{
		{Name: "strict_set", Value: "1", Path: "/", Secure: true, SameSite: http.SameSiteStrictMode},
		{Name: "lax_set", Value: "2", Path: "/", Secure: true, SameSite: http.SameSiteLaxMode},
		{Name: "default_set", Value: "3", Path: "/", Secure: true},
		{Name: "none_insecure_set", Value: "4", Path: "/", Secure: false, SameSite: http.SameSiteNoneMode},
		{Name: "none_secure_set", Value: "5", Path: "/", Secure: true, SameSite: http.SameSiteNoneMode},
	}
	var gotCookieHeader string
	server := seedServer(t, true, setCookies, func(w http.ResponseWriter, r *http.Request) {
		gotCookieHeader = r.Header.Get("Cookie")
		// Echo the request origin so both the cross-site and the same-site
		// origins pass the CORS check.
		w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.WriteHeader(http.StatusOK)
	})

	jarID := "test-samesite-set"
	defer ClearCookieJar(jarID)

	newReq := func(origin, path string) HTTPExecRequest {
		req := browserReq(server.URL + path)
		req.SkipTLSVerify = true
		req.CookieJarID = jarID
		req.BrowserOrigin = origin
		req.BrowserEnforceCORS = true
		req.BrowserWithCredentials = true
		return req
	}

	// Cross-site response: only none_secure_set may be stored.
	resp := executeOK(t, newReq("https://app.example.com", "/set"))
	warnings := strings.Join(resp.Warnings, "\n")
	for _, name := range []string{"strict_set", "lax_set", "default_set", "none_insecure_set"} {
		if !strings.Contains(warnings, name) {
			t.Fatalf("expected Set-Cookie SameSite warning for %q, got:\n%s", name, warnings)
		}
	}
	executeOK(t, newReq("https://app.example.com", "/check"))
	if gotCookieHeader != "none_secure_set=5" {
		t.Fatalf("expected only none_secure_set stored from cross-site response, got Cookie=%q", gotCookieHeader)
	}

	// Same-site response: Strict, Lax and default cookies are stored too;
	// SameSite=None without Secure stays blocked.
	executeOK(t, newReq("https://127.0.0.1:5173", "/set"))
	executeOK(t, newReq("https://127.0.0.1:5173", "/check"))
	for _, expected := range []string{"strict_set=1", "lax_set=2", "default_set=3", "none_secure_set=5"} {
		if !strings.Contains(gotCookieHeader, expected) {
			t.Fatalf("expected %q stored on same-site response, got Cookie=%q", expected, gotCookieHeader)
		}
	}
	if strings.Contains(gotCookieHeader, "none_insecure_set") {
		t.Fatalf("SameSite=None without Secure must not be stored even same-site, got Cookie=%q", gotCookieHeader)
	}
}

func TestCORSEmulationSameSiteSchemeMismatchIsCrossSite(t *testing.T) {
	var gotCookieHeader string
	seed := []*http.Cookie{
		{Name: "lax_c", Value: "1", Path: "/", Secure: true, SameSite: http.SameSiteLaxMode},
		{Name: "none_secure", Value: "2", Path: "/", Secure: true, SameSite: http.SameSiteNoneMode},
	}
	server := seedServer(t, true, seed, func(w http.ResponseWriter, r *http.Request) {
		gotCookieHeader = r.Header.Get("Cookie")
		w.Header().Set("Access-Control-Allow-Origin", "http://127.0.0.1:5173")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.WriteHeader(http.StatusOK)
	})

	jarID := "test-samesite-scheme"
	defer ClearCookieJar(jarID)
	seedThroughSet(t, jarID, server.URL, true)

	// http origin against an https target: the cookie scheme differs, so the
	// request is cross-site even though the host matches.
	req := browserReq(server.URL + "/check")
	req.SkipTLSVerify = true
	req.CookieJarID = jarID
	req.BrowserOrigin = "http://127.0.0.1:5173"
	req.BrowserEnforceCORS = true
	req.BrowserWithCredentials = true

	executeOK(t, req)
	if gotCookieHeader != "none_secure=2" {
		t.Fatalf("scheme mismatch (http -> https) is cross-site and must withhold Lax cookie, got Cookie=%q", gotCookieHeader)
	}
}

func TestCORSEmulationSameSitePlainHTTPBlocksNoneSecure(t *testing.T) {
	var gotCookieHeader string
	seed := []*http.Cookie{
		{Name: "req_none", Value: "1", Path: "/", Secure: true, SameSite: http.SameSiteNoneMode},
	}
	server := seedServer(t, false, seed, func(w http.ResponseWriter, r *http.Request) {
		gotCookieHeader = r.Header.Get("Cookie")
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		http.SetCookie(w, &http.Cookie{Name: "resp_none", Value: "v", Path: "/", Secure: true, SameSite: http.SameSiteNoneMode})
		w.WriteHeader(http.StatusOK)
	})

	jarID := "test-samesite-http"
	defer ClearCookieJar(jarID)
	seedThroughSet(t, jarID, server.URL, false)

	req := browserReq(server.URL + "/check")
	req.CookieJarID = jarID
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true
	req.BrowserWithCredentials = true

	resp := executeOK(t, req)
	if gotCookieHeader != "" {
		t.Fatalf("SameSite=None; Secure must not be sent over plain HTTP, got %q", gotCookieHeader)
	}
	warnings := strings.Join(resp.Warnings, "\n")
	if !strings.Contains(warnings, "req_none") || !strings.Contains(warnings, "resp_none") {
		t.Fatalf("expected HTTPS requirement warnings for both cookies, got:\n%s", warnings)
	}
	// The Secure Set-Cookie over plain HTTP must not have been stored: the
	// tracked jar still holds only the seeded cookie. (White-box: storage is
	// not observable over plain http because Secure cookies never send there.)
	jar, ok := getCookieJar(jarID).(*trackedCookieJar)
	if !ok {
		t.Fatal("expected a tracked cookie jar")
	}
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	stored := jar.CookiesWithMeta(target)
	if len(stored) != 1 || stored[0].Name != "req_none" {
		t.Fatalf("SameSite=None; Secure Set-Cookie over plain HTTP must be ignored, got %+v", stored)
	}
}

func TestCORSEmulationSameSiteCrossOriginRedirectTaintsCookies(t *testing.T) {
	var finalCookies string
	seed := []*http.Cookie{
		{Name: "lax_c", Value: "1", Path: "/", Secure: true, SameSite: http.SameSiteLaxMode},
		{Name: "none_secure", Value: "2", Path: "/", Secure: true, SameSite: http.SameSiteNoneMode},
	}
	serverB := seedServer(t, true, seed, func(w http.ResponseWriter, r *http.Request) {
		finalCookies = r.Header.Get("Cookie")
		w.Header().Set("Access-Control-Allow-Origin", "null")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.WriteHeader(http.StatusOK)
	})
	var serverA = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		http.Redirect(w, r, serverB.URL+"/final", http.StatusFound)
	}))
	defer serverA.Close()

	jarID := "test-samesite-redir"
	defer ClearCookieJar(jarID)
	seedThroughSet(t, jarID, serverB.URL, true)

	originURL, err := url.Parse(serverA.URL)
	if err != nil {
		t.Fatal(err)
	}
	// The origin shares the target's host and scheme but not its port:
	// cross-origin, same-site at the start; the redirect to server B taints it.
	req := browserReq(serverA.URL + "/start")
	req.SkipTLSVerify = true
	req.CookieJarID = jarID
	req.BrowserOrigin = fmt.Sprintf("https://%s:5173", originURL.Hostname())
	req.BrowserEnforceCORS = true
	req.BrowserWithCredentials = true

	executeOK(t, req)
	if finalCookies != "none_secure=2" {
		t.Fatalf("cross-origin redirect chain taints origin to null and must block Lax cookie, got Cookie=%q", finalCookies)
	}
}

func TestNonBrowserRequestIgnoresSameSite(t *testing.T) {
	var gotCookieHeader string
	seed := []*http.Cookie{
		{Name: "strict_c", Value: "1", Path: "/", SameSite: http.SameSiteStrictMode},
	}
	server := seedServer(t, false, seed, func(w http.ResponseWriter, r *http.Request) {
		gotCookieHeader = r.Header.Get("Cookie")
		http.SetCookie(w, &http.Cookie{Name: "strict_resp", Value: "2", Path: "/", SameSite: http.SameSiteStrictMode})
		w.WriteHeader(http.StatusOK)
	})

	jarID := "test-non-browser"
	defer ClearCookieJar(jarID)
	seedThroughSet(t, jarID, server.URL, false)

	req := browserReq(server.URL + "/check")
	req.CookieJarID = jarID

	resp := executeOK(t, req)
	if gotCookieHeader != "strict_c=1" {
		t.Fatalf("normal request without browser emulation must send Strict cookies, got %q", gotCookieHeader)
	}
	if len(resp.Warnings) != 0 {
		t.Fatalf("did not expect warnings without browser emulation, got %v", resp.Warnings)
	}
	if len(resp.BrowserHiddenHeaders) != 0 {
		t.Fatalf("did not expect hidden headers without browser emulation, got %v", resp.BrowserHiddenHeaders)
	}
}
