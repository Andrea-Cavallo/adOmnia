package proxy

import (
	"context"
	"errors"
	"fmt"
	"io"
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
)

// echoUpstream answers with the method, body and one header it received.
func echoUpstream(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Upstream", "yes")
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "%s %s %s x-test=%s", r.Method, r.URL.RequestURI(), body, r.Header.Get("X-Test"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestInterceptForwardsAndRecordsTraffic(t *testing.T) {
	resetProxyState(t)
	up := echoUpstream(t)

	// Origin-form request (no host in the URL): the interceptor rebuilds the URL from Host.
	req := httptest.NewRequest(http.MethodPost, "/items?q=1", strings.NewReader("payload"))
	req.Host = strings.TrimPrefix(up.URL, "http://")
	req.Header.Set("X-Test", "abc")
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Proxy-Connection", "keep-alive")
	rec := httptest.NewRecorder()
	interceptHandler(rec, req)

	if rec.Code != http.StatusOK || rec.Body.String() != "POST /items?q=1 payload x-test=abc" {
		t.Fatalf("forwarded response = %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Upstream") != "yes" {
		t.Error("upstream headers not copied to the client")
	}
	e := lastEntry(t)
	if e.URL != up.URL+"/items?q=1" || e.Method != http.MethodPost || e.Status != 200 || e.ReqBody != "payload" {
		t.Errorf("entry = %+v", e)
	}
	if e.ReqHeaders["Authorization"] != "***redacted***" {
		t.Errorf("authorization not masked: %q", e.ReqHeaders["Authorization"])
	}
	if e.Timing == nil || e.Error != "" || e.Matched {
		t.Errorf("timing/error/matched = %+v %q %v", e.Timing, e.Error, e.Matched)
	}
}

func TestInterceptMapLocal(t *testing.T) {
	resetProxyState(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "users.json")
	if err := os.WriteFile(file, []byte(`[{"id":1}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	mapLocalRules = []mapLocalRule{
		{Pattern: "http://api.test/missing*", FilePath: filepath.Join(dir, "nope.json")},
		{Pattern: "http://api.test/users*", FilePath: file},
	}

	rec := httptest.NewRecorder()
	interceptHandler(rec, httptest.NewRequest(http.MethodGet, "http://api.test/users/1", nil))
	if rec.Code != 200 || rec.Body.String() != `[{"id":1}]` {
		t.Fatalf("map local = %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "application/octet-stream" || rec.Header().Get("X-Map-Local") != file {
		t.Errorf("map local headers = %v", rec.Header())
	}

	rec = httptest.NewRecorder()
	interceptHandler(rec, httptest.NewRequest(http.MethodGet, "http://api.test/missing", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("missing file = %d", rec.Code)
	}
	mustContain(t, lastEntry(t).Error, "map-local file read error")
}

func TestSafeReadFileRejectsTraversal(t *testing.T) {
	if _, err := safeReadFile("a/../../etc/passwd"); err == nil || !strings.Contains(err.Error(), "traversal") {
		t.Fatalf("safeReadFile traversal = %v", err)
	}
}

func TestInterceptMapRemoteRewritesTarget(t *testing.T) {
	resetProxyState(t)
	up := echoUpstream(t)
	mapRemoteRules = []mapRemoteRule{{Pattern: "http://prod.test/*", Replacement: up.URL + "/*"}}

	rec := httptest.NewRecorder()
	interceptHandler(rec, httptest.NewRequest(http.MethodGet, "http://prod.test/v1/users", nil))
	if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "GET /v1/users") {
		t.Fatalf("map remote = %d %q", rec.Code, rec.Body.String())
	}
	if lastEntry(t).URL != up.URL+"/v1/users" {
		t.Errorf("recorded URL = %q", lastEntry(t).URL)
	}
}

func TestInterceptRefusalsAndUpstreamErrors(t *testing.T) {
	resetProxyState(t)
	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()

	cases := []struct {
		name   string
		req    func() *http.Request
		status int
		errMsg string
	}{
		{"non-http scheme", func() *http.Request {
			return httptest.NewRequest(http.MethodGet, "ftp://example.test/file", nil)
		}, http.StatusBadGateway, "only http and https"},
		{"invalid method", func() *http.Request {
			r := httptest.NewRequest(http.MethodGet, "http://example.test/", nil)
			r.Method = "BAD METHOD"
			return r
		}, http.StatusBadGateway, "invalid method"},
		{"upstream down", func() *http.Request {
			return httptest.NewRequest(http.MethodGet, closedURL+"/x", nil)
		}, http.StatusBadGateway, "connect"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			interceptHandler(rec, tc.req())
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (%q)", rec.Code, tc.status, rec.Body.String())
			}
			mustContain(t, lastEntry(t).Error, tc.errMsg)
		})
	}
}

func TestInterceptThrottleSlowsAndChunksResponses(t *testing.T) {
	resetProxyState(t)
	big := strings.Repeat("x", 2048)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, big)
	}))
	defer up.Close()
	proxyThrottle = throttleConfig{LatencyMs: 20, BandwidthKbps: 8} // 1 KiB chunks, 100ms apart

	start := time.Now()
	rec := httptest.NewRecorder()
	interceptHandler(rec, httptest.NewRequest(http.MethodGet, up.URL, nil))
	elapsed := time.Since(start)
	if rec.Body.String() != big {
		t.Fatalf("throttled body length %d", rec.Body.Len())
	}
	if elapsed < 200*time.Millisecond {
		t.Fatalf("throttle not applied: %v", elapsed)
	}
	if !rec.Flushed {
		t.Error("throttled writer was not flushed between chunks")
	}
}

// waitPending polls until n breakpoints are pending and returns them.
func waitPending(t *testing.T, n int) []any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec := call(t, http.MethodGet, "/proxy/breakpoint/pending", nil)
		out := decode(t, rec)
		if pending, _ := out["pending"].([]any); len(pending) == n {
			return pending
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %d pending breakpoint(s)", n)
	return nil
}

func TestBreakpointResumeWithEdits(t *testing.T) {
	resetProxyState(t)
	up := echoUpstream(t)
	if rec := call(t, http.MethodPost, "/proxy/breakpoints", map[string]any{"breakpoints": []string{"/edit-me"}}); rec.Code != 200 {
		t.Fatalf("set breakpoints = %d", rec.Code)
	}

	rec := httptest.NewRecorder()
	var wg sync.WaitGroup
	wg.Go(func() {
		interceptHandler(rec, httptest.NewRequest(http.MethodGet, up.URL+"/edit-me", strings.NewReader("original")))
	})

	pending := waitPending(t, 1)
	bp := pending[0].(map[string]any)
	if bp["method"] != "GET" || bp["body"] != "original" {
		t.Fatalf("pending breakpoint = %v", bp)
	}
	resume := call(t, http.MethodPost, "/proxy/breakpoint/resume", map[string]any{
		"id":      bp["id"],
		"method":  "PUT",
		"url":     up.URL + "/edited",
		"headers": map[string]string{"X-Test": "edited"},
		"body":    "changed",
	})
	if resume.Code != 200 {
		t.Fatalf("resume = %d %s", resume.Code, resume.Body.String())
	}
	wg.Wait()
	if rec.Body.String() != "PUT /edited changed x-test=edited" {
		t.Fatalf("edited request reached upstream as %q", rec.Body.String())
	}
	if !lastEntry(t).Matched {
		t.Error("breakpoint entry not flagged as matched")
	}
}

func TestBreakpointDropAndResumeErrors(t *testing.T) {
	resetProxyState(t)
	breakpoints = []string{"drop.test"}

	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		interceptHandler(rec, httptest.NewRequest(http.MethodGet, "http://drop.test/", nil))
	}()
	bp := waitPending(t, 1)[0].(map[string]any)
	if r := call(t, http.MethodPost, "/proxy/breakpoint/resume", map[string]any{"id": bp["id"], "action": "drop"}); r.Code != 200 {
		t.Fatalf("drop = %d", r.Code)
	}
	<-done
	if rec.Code != http.StatusGatewayTimeout || lastEntry(t).Error != "breakpoint aborted" {
		t.Fatalf("dropped request = %d, entry %+v", rec.Code, lastEntry(t))
	}

	cases := []struct {
		name   string
		method string
		body   any
		status int
	}{
		{"wrong method", http.MethodGet, nil, http.StatusMethodNotAllowed},
		{"invalid json", http.MethodPost, "{", http.StatusBadRequest},
		{"missing id", http.MethodPost, map[string]any{}, http.StatusBadRequest},
		{"unknown id", http.MethodPost, map[string]any{"id": "bp-nope"}, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if r := call(t, tc.method, "/proxy/breakpoint/resume", tc.body); r.Code != tc.status {
				t.Fatalf("status = %d, want %d", r.Code, tc.status)
			}
		})
	}
	if r := call(t, http.MethodPost, "/proxy/breakpoint/pending", nil); r.Code != http.StatusMethodNotAllowed {
		t.Errorf("pending POST = %d", r.Code)
	}
	if r := call(t, http.MethodGet, "/proxy/breakpoints", nil); r.Code != http.StatusMethodNotAllowed {
		t.Errorf("breakpoints GET = %d", r.Code)
	}
	if r := call(t, http.MethodPost, "/proxy/breakpoints", "nope"); r.Code != http.StatusBadRequest {
		t.Errorf("breakpoints bad json = %d", r.Code)
	}
}

func TestBreakpointResumeConflictWhenNobodyWaits(t *testing.T) {
	resetProxyState(t)
	// A pending entry whose buffered channel is already full: nobody reads it.
	ch := make(chan breakpointResume, 1)
	ch <- breakpointResume{}
	pendingBreakpointsMu.Lock()
	pendingBreakpoints["bp-stale"] = &pendingBreakpoint{ID: "bp-stale", resumeCh: ch}
	pendingBreakpointsMu.Unlock()

	if r := call(t, http.MethodPost, "/proxy/breakpoint/resume", map[string]any{"id": "bp-stale"}); r.Code != http.StatusConflict {
		t.Fatalf("stale resume = %d", r.Code)
	}
}

func TestWaitForBreakpointContextAndClear(t *testing.T) {
	resetProxyState(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, _, _, aborted, err := waitForBreakpoint(ctx, "GET", "http://x/", nil, nil)
	if !aborted || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled wait = %v %v", aborted, err)
	}

	type result struct {
		aborted bool
		err     error
	}
	res := make(chan result, 1)
	go func() {
		_, _, _, _, aborted, err := waitForBreakpoint(context.Background(), "GET", "http://x/", nil, nil)
		res <- result{aborted, err}
	}()
	waitPending(t, 1)
	clearPendingBreakpoints()
	if r := <-res; !r.aborted || r.err != nil {
		t.Fatalf("cleared wait = %+v", r)
	}
	pendingBreakpointsMu.Lock()
	left := len(pendingBreakpoints)
	pendingBreakpointsMu.Unlock()
	if left != 0 {
		t.Fatalf("%d breakpoints still pending", left)
	}
}

func TestUpstreamProxyFor(t *testing.T) {
	resetProxyState(t)
	req := func(raw string) *http.Request { return httptest.NewRequest(http.MethodGet, raw, nil) }
	if u, err := upstreamProxyFor(req("http://a.test/")); u != nil || err != nil {
		t.Fatalf("no upstream configured = %v %v", u, err)
	}
	upstreamProxyURL, _ = url.Parse("http://corp-proxy:3128")
	noProxyHosts = []string{"", "internal.test"}
	cases := map[string]bool{
		"http://a.test/":             true,
		"http://internal.test/":      false,
		"http://api.internal.test/x": false,
		"http://notinternal.test/":   true,
	}
	for raw, wantProxy := range cases {
		u, err := upstreamProxyFor(req(raw))
		if err != nil || (u != nil) != wantProxy {
			t.Errorf("upstreamProxyFor(%s) = %v, %v; want proxy=%v", raw, u, err, wantProxy)
		}
	}
	if upstreamTransport().Proxy == nil {
		t.Error("upstream transport has no proxy func")
	}
}

func TestInterceptEnforcesProxyRulesBeforeForwarding(t *testing.T) {
	resetProxyState(t)
	var hits atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "proxied %s", r.URL.Path)
	}))
	t.Cleanup(up.Close)
	upHost, _, _ := net.SplitHostPort(strings.TrimPrefix(up.URL, "http://"))

	setRules := func(rules ...ProxyRule) {
		proxyRulesMu.Lock()
		proxyRules = rules
		proxyRulesMu.Unlock()
		buildCIDRTable(snapshotProxyRules())
	}
	get := func(target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		interceptHandler(rec, httptest.NewRequest(http.MethodGet, target, nil))
		return rec
	}

	// A block rule on the destination host refuses the forward.
	setRules(ProxyRule{ID: "b1", Type: "block", Target: upHost, Enabled: true})
	if rec := get(up.URL + "/items"); rec.Code != http.StatusForbidden {
		t.Fatalf("blocked host = %d, want 403", rec.Code)
	}
	if hits.Load() != 0 {
		t.Fatalf("blocked request reached the upstream %d times", hits.Load())
	}

	// With no rules the same request is forwarded.
	setRules()
	if rec := get(up.URL + "/items"); rec.Code != http.StatusOK {
		t.Fatalf("unruled request = %d, want 200", rec.Code)
	}

	// An allow rule listing the host still forwards.
	setRules(ProxyRule{ID: "a1", Type: "allow", Target: upHost, Enabled: true})
	if rec := get(up.URL + "/items"); rec.Code != http.StatusOK {
		t.Fatalf("allowlisted host = %d, want 200", rec.Code)
	}

	// An allowlist that does not list the host refuses it.
	setRules(ProxyRule{ID: "a2", Type: "allow", Target: "example.com", Enabled: true})
	if rec := get(up.URL + "/items"); rec.Code != http.StatusForbidden {
		t.Fatalf("host outside the allowlist = %d, want 403", rec.Code)
	}

	// A disabled rule does not apply.
	setRules(ProxyRule{ID: "b2", Type: "block", Target: upHost, Enabled: false})
	if rec := get(up.URL + "/items"); rec.Code != http.StatusOK {
		t.Fatalf("disabled block rule = %d, want 200", rec.Code)
	}
}

func TestTargetRuleDecision(t *testing.T) {
	resetProxyState(t)
	setRules := func(rules ...ProxyRule) {
		proxyRulesMu.Lock()
		proxyRules = rules
		proxyRulesMu.Unlock()
		buildCIDRTable(snapshotProxyRules())
	}

	setRules()
	if got := targetRuleDecision("example.com"); got != "" {
		t.Fatalf("no rules: decision = %q, want \"\"", got)
	}

	setRules(ProxyRule{ID: "b1", Type: "block", Target: "10.0.0.0/8", Enabled: true})
	if got := targetRuleDecision("10.1.2.3"); got != "block" {
		t.Fatalf("CIDR block: decision = %q, want block", got)
	}
	if got := targetRuleDecision("192.168.1.1"); got != "" {
		t.Fatalf("outside CIDR: decision = %q, want \"\"", got)
	}

	setRules(ProxyRule{ID: "b2", Type: "block", Target: "*.internal", Enabled: true})
	if got := targetRuleDecision("api.internal"); got != "block" {
		t.Fatalf("wildcard block: decision = %q, want block", got)
	}
	if got := targetRuleDecision("api.internal:443"); got != "block" {
		t.Fatalf("wildcard block with port: decision = %q, want block", got)
	}

	setRules(ProxyRule{ID: "b3", Type: "block", Target: `/evil\.example/`, Enabled: true})
	if got := targetRuleDecision("www.evil.example"); got != "block" {
		t.Fatalf("regex block: decision = %q, want block", got)
	}

	setRules(ProxyRule{ID: "a1", Type: "allow", Target: "example.com", Enabled: true})
	if got := targetRuleDecision("example.com"); got != "allow" {
		t.Fatalf("allowlisted: decision = %q, want allow", got)
	}
	if got := targetRuleDecision("other.com"); got != "block" {
		t.Fatalf("allowlist miss: decision = %q, want block", got)
	}

	// Block wins over allow on the same host.
	setRules(
		ProxyRule{ID: "a2", Type: "allow", Target: "example.com", Enabled: true},
		ProxyRule{ID: "b4", Type: "block", Target: "example.com", Enabled: true},
	)
	if got := targetRuleDecision("example.com"); got != "block" {
		t.Fatalf("block over allow: decision = %q, want block", got)
	}
}
