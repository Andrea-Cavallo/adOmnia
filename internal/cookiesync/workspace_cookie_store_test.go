package cookiesync

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func workspaceTestCookie(name, domain string) Cookie {
	return Cookie{
		Name: name, Value: name + "-value", Domain: domain, Path: "/",
		Session: true, HostOnly: true,
	}
}

func TestWorkspaceCookieStoreAcceptsLoopbackAndDomainCookies(t *testing.T) {
	for _, test := range []struct {
		name     string
		domain   string
		hostOnly bool
		host     string
	}{
		{name: "localhost", domain: "localhost", hostOnly: true, host: "localhost"},
		{name: "IPv4", domain: "127.0.0.1", hostOnly: true, host: "127.0.0.1"},
		{name: "IPv6", domain: "::1", hostOnly: true, host: "::1"},
		{name: "domain cookie includes subdomains", domain: "example.com", hostOnly: false, host: "app.example.com"},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := NewWorkspaceCookieStore()
			cookie := workspaceTestCookie("sid", test.domain)
			cookie.HostOnly = test.hostOnly
			if _, err := store.ReplaceCookies(t.Context(), "ws-1", []string{test.domain}, []Cookie{cookie}); err != nil {
				t.Fatalf("replace %s cookie: %v", test.domain, err)
			}
			u := workspaceCookieURL(cookie)
			u.Host = test.host
			if test.domain == "::1" {
				u.Host = "[::1]"
			}
			cookies := store.Jar("ws-1").Cookies(u)
			if len(cookies) != 1 || cookies[0].Name != "sid" {
				t.Fatalf("cookies for %s = %+v", test.host, cookies)
			}
		})
	}
}

func TestWorkspaceCookieStoreReplacementIsScopedAndWorkspaceLocal(t *testing.T) {
	store := NewWorkspaceCookieStore()
	now := time.Unix(1700000000, 0)
	store.now = func() time.Time { return now }
	first := workspaceTestCookie("sid", "example.com")
	first.CreatedAt = 123
	other := workspaceTestCookie("keep", "other.test")
	if result, err := store.ReplaceCookies(t.Context(), "ws-1", []string{"example.com", "other.test"}, []Cookie{first, other}); err != nil || result.Accepted != 2 {
		t.Fatalf("initial replacement = %+v, %v", result, err)
	}
	workspaceTwo := workspaceTestCookie("workspace-two", "example.com")
	if _, err := store.ReplaceCookies(t.Context(), "ws-2", []string{"example.com"}, []Cookie{workspaceTwo}); err != nil {
		t.Fatal(err)
	}

	updated := first
	updated.Value = "updated"
	csrf := workspaceTestCookie("csrf", "app.example.com")
	result, err := store.ReplaceCookies(t.Context(), "ws-1", []string{"example.com"}, []Cookie{updated, csrf})
	if err != nil || result.Accepted != 2 || result.Removed != 0 {
		t.Fatalf("scoped update = %+v, %v", result, err)
	}
	cookies := store.snapshot("ws-1")
	if len(cookies) != 3 {
		t.Fatalf("cookies after scoped update = %+v", cookies)
	}
	for _, cookie := range cookies {
		if cookie.Name == "sid" && (cookie.Value != "updated" || cookie.CreatedAt != first.CreatedAt) {
			t.Fatalf("creation metadata was not preserved: %+v", cookie)
		}
	}

	result, err = store.ReplaceCookies(t.Context(), "ws-1", []string{"example.com"}, []Cookie{csrf})
	if err != nil || result.Accepted != 1 || result.Removed != 1 {
		t.Fatalf("authoritative replacement = %+v, %v", result, err)
	}
	cookies = store.snapshot("ws-1")
	if len(cookies) != 2 || cookies[0].Name != "csrf" && cookies[1].Name != "csrf" {
		t.Fatalf("stale scoped cookie survived: %+v", cookies)
	}
	for _, cookie := range cookies {
		if cookie.Name == "sid" {
			t.Fatalf("stale cookie survived: %+v", cookie)
		}
		if cookie.Name == "keep" && cookie.Domain != "other.test" {
			t.Fatalf("out-of-scope cookie changed: %+v", cookie)
		}
	}
	if got := store.snapshot("ws-2"); len(got) != 1 || got[0].Name != "workspace-two" {
		t.Fatalf("another workspace changed: %+v", got)
	}
	jarCookies := store.Jar("ws-1").Cookies(&url.URL{Scheme: "http", Host: "app.example.com", Path: "/"})
	if len(jarCookies) != 1 || jarCookies[0].Name != "csrf" {
		t.Fatalf("live HTTP jar does not reflect replacement: %+v", jarCookies)
	}
	result, err = store.ReplaceCookies(t.Context(), "ws-1", []string{"example.com"}, nil)
	if err != nil || result.Accepted != 0 || result.Removed != 1 {
		t.Fatalf("empty authoritative snapshot = %+v, %v", result, err)
	}
	if got := store.snapshot("ws-1"); len(got) != 1 || got[0].Name != "keep" {
		t.Fatalf("empty snapshot removed out-of-scope state: %+v", got)
	}
}

func TestWorkspaceCookieStoreIncrementalChangesAreAllowlisted(t *testing.T) {
	store := NewWorkspaceCookieStore()
	original := workspaceTestCookie("sid", "example.com")
	if _, err := store.ReplaceCookies(t.Context(), "ws-1", []string{"example.com"}, []Cookie{original}); err != nil {
		t.Fatal(err)
	}
	createdAt := store.snapshot("ws-1")[0].CreatedAt
	outside := workspaceTestCookie("tracker", "ads.example.net")
	changed, err := store.ApplyCookieChange(t.Context(), CookieChange{WorkspaceID: "ws-1", Domains: []string{"example.com"}, Cookie: outside})
	if err != nil || changed || len(store.snapshot("ws-1")) != 1 {
		t.Fatalf("outside change = %v, %v", changed, err)
	}

	updated := original
	updated.Value = "new-value"
	changed, err = store.ApplyCookieChange(t.Context(), CookieChange{WorkspaceID: "ws-1", Domains: []string{"example.com"}, Cookie: updated})
	if err != nil || !changed {
		t.Fatalf("allowed update = %v, %v", changed, err)
	}
	stored := store.snapshot("ws-1")
	if len(stored) != 1 || stored[0].Value != "new-value" || stored[0].CreatedAt != createdAt {
		t.Fatalf("updated cookie = %+v", stored)
	}

	wrongKind := updated
	wrongKind.HostOnly = false
	changed, err = store.ApplyCookieChange(t.Context(), CookieChange{WorkspaceID: "ws-1", Domains: []string{"example.com"}, Cookie: wrongKind, Removed: true})
	if err != nil || changed || len(store.snapshot("ws-1")) != 1 {
		t.Fatalf("mismatched removal = %v, %v", changed, err)
	}
	changed, err = store.ApplyCookieChange(t.Context(), CookieChange{WorkspaceID: "ws-1", Domains: []string{"example.com"}, Cookie: updated, Removed: true})
	if err != nil || !changed || len(store.snapshot("ws-1")) != 0 {
		t.Fatalf("allowed removal = %v, %v", changed, err)
	}
	if _, err := store.ReplaceCookies(t.Context(), "ws-1", []string{"example.com"}, []Cookie{original}); err != nil {
		t.Fatal(err)
	}
	expired := original
	expired.Session = false
	expired.ExpiresAt = time.Now().Add(-time.Hour).UnixMilli()
	changed, err = store.ApplyCookieChange(t.Context(), CookieChange{WorkspaceID: "ws-1", Domains: []string{"example.com"}, Cookie: expired})
	if err != nil || !changed || len(store.snapshot("ws-1")) != 0 {
		t.Fatalf("expired update = %v, %v", changed, err)
	}

	if _, err := store.ReplaceCookies(t.Context(), "ws-1", nil, []Cookie{original}); err == nil {
		t.Fatal("empty authoritative scope was accepted")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := store.ReplaceCookies(canceled, "ws-1", []string{"example.com"}, []Cookie{original}); err == nil {
		t.Fatal("canceled replacement was accepted")
	}
}

func TestWorkspaceCookieStoreRejectsOversizedSnapshotBeforeWriting(t *testing.T) {
	store := NewWorkspaceCookieStore()
	original := workspaceTestCookie("sid", "example.com")
	if _, err := store.ReplaceCookies(t.Context(), "ws-1", []string{"example.com"}, []Cookie{original}); err != nil {
		t.Fatal(err)
	}
	cookies := make([]Cookie, MaxSnapshotCookies+1)
	if _, err := store.ReplaceCookies(t.Context(), "ws-1", []string{"example.com"}, cookies); err == nil {
		t.Fatal("oversized snapshot was accepted")
	}
	if got := store.snapshot("ws-1"); len(got) != 1 || got[0].Name != "sid" {
		t.Fatalf("oversized snapshot changed the jar: %+v", got)
	}
}

func TestWorkspaceCookieStoreSharesLiveHTTPJar(t *testing.T) {
	store := NewWorkspaceCookieStore()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/set":
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "from-response", Path: "/", HttpOnly: true})
			_, _ = w.Write([]byte("set")) // the test client may disconnect before reading
		case "/read":
			_, _ = w.Write([]byte(r.Header.Get("Cookie"))) // the test client may disconnect before reading
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &http.Client{Jar: store.Jar("ws-http")}
	response, err := client.Get(server.URL + "/set")
	if err != nil {
		t.Fatal(err)
	}
	discardTestResponse(t, response)
	response, err = client.Get(server.URL + "/read")
	if err != nil {
		t.Fatal(err)
	}
	body := readTestResponse(t, response)
	if !strings.Contains(string(body), "sid=from-response") {
		t.Fatalf("response cookie was not replayed: %q", body)
	}
	stored := store.snapshot("ws-http")
	if len(stored) != 1 || !stored[0].HostOnly || !stored[0].HTTPOnly {
		t.Fatalf("response metadata = %+v", stored)
	}
	metadata := store.Jar("ws-http").CookiesWithMeta(&url.URL{Scheme: "http", Host: "127.0.0.1", Path: "/"})
	if len(metadata) != 1 || metadata[0].Name != "sid" || !metadata[0].HTTPOnly {
		t.Fatalf("browser-rule metadata = %+v", metadata)
	}

	updated := stored[0]
	updated.Value = "from-browser"
	result, err := store.ReplaceCookies(t.Context(), "ws-http", []string{"127.0.0.1"}, []Cookie{updated})
	if err != nil || result.Accepted != 1 || result.Removed != 0 {
		t.Fatalf("browser replacement of response cookie = %+v, %v", result, err)
	}
	response, err = client.Get(server.URL + "/read")
	if err != nil {
		t.Fatal(err)
	}
	body = readTestResponse(t, response)
	if !strings.Contains(string(body), "sid=from-browser") {
		t.Fatalf("live jar did not receive browser update: %q", body)
	}
}

func discardTestResponse(t *testing.T, response *http.Response) {
	t.Helper()
	if _, err := io.Copy(io.Discard, response.Body); err != nil {
		t.Errorf("drain response body: %v", err)
	}
	if err := response.Body.Close(); err != nil {
		t.Errorf("close response body: %v", err)
	}
}

func readTestResponse(t *testing.T, response *http.Response) []byte {
	t.Helper()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if err := response.Body.Close(); err != nil {
		t.Fatalf("close response body: %v", err)
	}
	return body
}

func TestWorkspaceCookieStoreConcurrentJarAccess(t *testing.T) {
	store := NewWorkspaceCookieStore()
	const workers = 8
	const iterations = 20
	errorsChannel := make(chan error, workers*iterations*2)
	var wait sync.WaitGroup
	for worker := range workers {
		wait.Add(1)
		go func(worker int) {
			defer wait.Done()
			workspaceID := fmt.Sprintf("ws-%d", worker%3)
			jar := store.Jar(workspaceID)
			for iteration := range iterations {
				cookie := workspaceTestCookie(fmt.Sprintf("c-%d-%d", worker, iteration), "example.com")
				if _, err := store.ReplaceCookies(context.Background(), workspaceID, []string{"example.com"}, []Cookie{cookie}); err != nil {
					errorsChannel <- err
				}
				if _, err := store.ApplyCookieChange(context.Background(), CookieChange{WorkspaceID: workspaceID, Domains: []string{"example.com"}, Cookie: cookie}); err != nil {
					errorsChannel <- err
				}
				jar.SetCookies(&url.URL{Scheme: "http", Host: "example.com", Path: "/"}, []*http.Cookie{{Name: "response", Value: "value", Path: "/"}})
				jar.Cookies(&url.URL{Scheme: "http", Host: "example.com", Path: "/"})
				store.snapshot(workspaceID)
			}
		}(worker)
	}
	wait.Wait()
	close(errorsChannel)
	for err := range errorsChannel {
		t.Errorf("concurrent jar operation: %v", err)
	}
}
