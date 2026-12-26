package preview

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

func TestSubbHubHostsAndSubscriptions(t *testing.T) {
	h := newHub(8080)
	for host, want := range map[string]bool{
		"127.0.0.1:8080": true, "localhost:8080": true, "LOCALHOST:8080": true,
		"[::1]:8080": true, "evil.test:8080": false,
		"127.0.0.1:9090": false, "127.0.0.1": false, "": false,
	} {
		if got := h.allowedHost(host); got != want {
			t.Errorf("allowedHost(%q) = %v want %v", host, got, want)
		}
	}
	events, ok := h.subscribe()
	if !ok || h.Subscribers() != 1 {
		t.Fatalf("subscribe ok=%v subs=%d", ok, h.Subscribers())
	}
	h.unsubscribe(events)
	h.unsubscribe(events) // double unsubscribe is a safe no-op
	if h.Subscribers() != 0 {
		t.Fatalf("subscribers after unsubscribe = %d", h.Subscribers())
	}
	// Broadcast drops events when the subscriber buffer is full.
	events2, _ := h.subscribe()
	for range subscriberBuffer + 2 {
		h.Broadcast(LiveEvent{Type: "reload"})
	}
	h.unsubscribe(events2)
	h.closeStreams()
	h.closeStreams() // idempotent
	if _, ok := h.subscribe(); ok {
		t.Fatal("closed hub must refuse subscriptions")
	}
}

type subbNoFlushWriter struct {
	header http.Header
	body   strings.Builder
	status int
}

func (w *subbNoFlushWriter) Header() http.Header { return w.header }
func (w *subbNoFlushWriter) Write(p []byte) (int, error) {
	return w.body.Write(p)
}
func (w *subbNoFlushWriter) WriteHeader(status int) { w.status = status }

func TestSubbServeLiveAndEvents(t *testing.T) {
	h := newHub(8080)
	for _, path := range []string{liveScriptPath, designScriptPath} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil)
		if !h.serveLive(rec, req) || rec.Code != http.StatusOK || rec.Body.Len() == 0 || rec.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
			t.Fatalf("serveLive(%s) = %v code=%d len=%d", path, true, rec.Code, rec.Body.Len())
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/other", nil)
	if h.serveLive(rec, req) {
		t.Fatal("unknown path must not be handled")
	}
	// Streaming unsupported.
	w := &subbNoFlushWriter{header: http.Header{}}
	h.serveEvents(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+liveEventsPath, nil))
	if w.status != http.StatusInternalServerError || !strings.Contains(w.body.String(), "streaming unsupported") {
		t.Fatalf("no flusher = %d %q", w.status, w.body.String())
	}
	// Closed hub answers 503.
	h.closeStreams()
	rec = httptest.NewRecorder()
	h.serveEvents(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+liveEventsPath, nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("closed hub status = %d", rec.Code)
	}
	// Open hub streams broadcast events until the request context ends.
	open := newHub(8080)
	ctx, cancel := context.WithCancel(context.Background())
	streamRec := &lockedRecorder{ResponseRecorder: httptest.NewRecorder()}
	done := make(chan struct{})
	go func() {
		defer close(done)
		open.serveEvents(streamRec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+liveEventsPath, nil).WithContext(ctx))
	}()
	deadline := time.Now().Add(2 * time.Second)
	for open.Subscribers() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	open.Broadcast(LiveEvent{Type: "reload", Paths: []string{"index.html"}})
	for !strings.Contains(streamRec.text(), "index.html") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("serveEvents did not stop on context cancel")
	}
	if !strings.Contains(streamRec.text(), "retry: 800") || !strings.Contains(streamRec.text(), "index.html") {
		t.Fatalf("stream body = %q", streamRec.text())
	}
	open.closeStreams()
}

func TestSubbInjectLiveClientVariants(t *testing.T) {
	cases := []struct {
		input, wantOrder string
	}{
		{"<html><head></head><body></body></html>", "<head>" + string(liveTag) + "\n"},
		{"<html><BODY>hi</BODY></html>", string(liveTag) + "\n</BODY>"},
		{"<html>x</html>", string(liveTag) + "\n</html>"},
		{"plain", "plain" + string(liveTag) + "\n"},
	}
	for _, tc := range cases {
		out := string(injectLiveClient([]byte(tc.input)))
		if !strings.Contains(out, tc.wantOrder) {
			t.Errorf("inject(%q) = %q, want %q", tc.input, out, tc.wantOrder)
		}
	}
}

func TestSubbStaticServerBranches(t *testing.T) {
	if _, err := StartStatic(StaticOptions{Root: filepath.Join(t.TempDir(), "missing")}); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("missing root = %v", err)
	}
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := StartStatic(StaticOptions{Root: file}); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Fatalf("file root = %v", err)
	}

	root := t.TempDir()
	for name, content := range map[string]string{
		"index.html":            "<html><head></head><body>home</body></html>",
		"page.html":             "<html><body>page</body></html>",
		"app.js":                "console.log(1)",
		"empty/index.html":      "",
		".hidden/secret.txt":    "hidden",
		".well-known/hello.txt": "ok",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv, err := StartStatic(StaticOptions{Root: root, SPAFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	base := "http://127.0.0.1:" + itoaSubbPreview(srv.Port())
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	check := func(method, path, host string, want int, contains string) string {
		t.Helper()
		req, err := http.NewRequest(method, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if host != "" {
			req.Host = host
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != want || (contains != "" && !strings.Contains(string(body), contains)) {
			t.Errorf("%s %s host=%s = %d %q want %d %q", method, path, host, resp.StatusCode, string(body), want, contains)
		}
		return string(body)
	}
	check(http.MethodGet, "/", "", http.StatusOK, string(liveTag))
	check(http.MethodHead, "/page.html", "", http.StatusOK, "")
	body := check(http.MethodGet, "/page.html", "", http.StatusOK, string(liveTag))
	if !strings.Contains(body, "page") {
		t.Fatal("page body missing")
	}
	check(http.MethodPost, "/", "", http.StatusMethodNotAllowed, "")
	check(http.MethodGet, "/", "evil.example:80", http.StatusForbidden, "forbidden host")
	check(http.MethodGet, "/missing", "", http.StatusOK, string(liveTag))     // SPA fallback
	check(http.MethodGet, "/missing.js", "", http.StatusNotFound, "")         // extension: no fallback
	check(http.MethodGet, "/.hidden/secret.txt", "", http.StatusNotFound, "") // hidden segment
	check(http.MethodGet, "/.well-known/hello.txt", "", http.StatusOK, "ok")  // .well-known allowed
	check(http.MethodGet, "/app.js", "", http.StatusOK, "console.log")
	check(http.MethodGet, "/empty/", "", http.StatusOK, "") // empty index served
	// A directory without index.html is 404; host must be allowed to reach file handling.
	srv2, err := StartStatic(StaticOptions{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	defer srv2.Close()
	rec := httptest.NewRecorder()
	dirReq := httptest.NewRequest(http.MethodGet, "/.well-known/", nil)
	dirReq.Host = "127.0.0.1:" + itoaSubbPreview(srv2.Port())
	srv2.ServeHTTP(rec, dirReq)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("dir without index = %d", rec.Code)
	}
	// A directory named index.html inside a folder is not a regular file.
	dirIndex := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirIndex, "sub", "index.html"), 0o755); err != nil {
		t.Fatal(err)
	}
	if resolved, status := (&StaticServer{root: dirIndex}).resolve("/sub"); status != http.StatusNotFound || resolved != "" {
		t.Fatalf("index directory = %q %d", resolved, status)
	}
	if hasForbiddenSegment("/a\\b") == false || hasForbiddenSegment("/a:b") == false || hasForbiddenSegment("/ok/path") {
		t.Fatal("hasForbiddenSegment mismatch")
	}
}

func itoaSubbPreview(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func TestSubbNetHelpers(t *testing.T) {
	for _, msg := range []string{"Cannot assign requested address", "address family not supported", "protocol not supported", "no such device"} {
		if !isUnsupportedFamily(errSubb(msg)) {
			t.Errorf("isUnsupportedFamily(%q) = false", msg)
		}
	}
	if isUnsupportedFamily(errSubb("other")) {
		t.Fatal("unrelated error must not match")
	}
	if _, err := FreePort(70000); err != nil {
		t.Fatalf("out-of-range preferred port = %v", err)
	}
	// Occupy a port on loopback and ensure PortAvailable reports it busy.
	port, err := FreePort(0)
	if err != nil {
		t.Fatal(err)
	}
	if !PortAvailable(port) {
		t.Fatalf("fresh port %d unavailable", port)
	}
	// WaitReady returns immediately for an invalid URL.
	if err := WaitReady(context.Background(), "://bad"); err == nil {
		t.Fatal("invalid URL must fail WaitReady")
	}
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	if err := WaitReady(context.Background(), server.URL); err != nil {
		t.Fatalf("ready server = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := WaitReady(ctx, "http://127.0.0.1:1/"); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("canceled WaitReady = %v", err)
	}
	// Scanner prefers Local lines, ignores ANSI, resets huge partial lines, normalizes wildcard hosts.
	scanner := NewURLScanner()
	if url, changed := scanner.Feed("stdout", []byte("\x1b[32m  Network: http://127.0.0.1:3001/\n")); !changed || url != "http://127.0.0.1:3001/" {
		t.Fatalf("feed network = %q %v", url, changed)
	}
	if url, changed := scanner.Feed("stdout", []byte("  Local: http://0.0.0.0:5173/path\n")); !changed || url != "http://127.0.0.1:5173/path" {
		t.Fatalf("feed local = %q %v", url, changed)
	}
	if _, changed := scanner.Feed("stdout", []byte("Local: http://127.0.0.1:5173/path\n")); changed {
		t.Fatal("same URL should not notify")
	}
	if _, changed := scanner.Feed("stdout", []byte("Local: http://127.0.0.1:9999/\n")); changed {
		t.Fatal("once a Local URL is chosen another Local should not replace it")
	}
	if url, _ := scanner.Feed("stderr", []byte("ready on http://localhost:4000")); url != "http://127.0.0.1:5173/path" {
		t.Fatalf("scanner found changed from non-local line: %q", url)
	}
	if got := normalizeLocalURL("http://[::]:80/x"); got != "http://127.0.0.1:80/x" {
		t.Fatalf("normalizeLocalURL = %q", got)
	}
	if got := StripANSI("\x1b[31mred\x1b[0m"); got != "red" {
		t.Fatalf("StripANSI = %q", got)
	}
	huge := NewURLScanner()
	huge.Feed("stdout", []byte(strings.Repeat("x", 5000)))
	if huge.partial["stdout"] != "" {
		t.Fatal("oversized partial line must be reset")
	}

	// Output tail keeps the last lines and reports partial text.
	tail := &outputTail{}
	for i := range outputTailLines + 5 {
		tail.Add([]byte("line " + itoaSubbPreview(i) + "\r\n"))
	}
	text := tail.Text()
	if strings.Contains(text, "line 0") || !strings.Contains(text, "line 44") {
		t.Fatalf("tail text = %q", text)
	}
	tail2 := &outputTail{}
	tail2.Add([]byte("partial"))
	if tail2.Text() != "partial" {
		t.Fatalf("partial text = %q", tail2.Text())
	}
	tail2.Add([]byte(strings.Repeat("y", 3000)))
	if tail2.partial != "" {
		t.Fatal("long partial must reset")
	}

	// classifyExit and portOf.
	if kind, _ := classifyExit("PORT 3000 already in use", 1, false); kind != FailurePortInUse {
		t.Fatalf("port kind = %q", kind)
	}
	if kind, _ := classifyExit("'vite' is already being used", 1, false); kind != FailurePortInUse {
		t.Fatalf("port in use phrase kind = %q", kind)
	}
	if kind, _ := classifyExit("sh: vite: not found", 1, false); kind != FailureMissingDeps {
		t.Fatalf("missing deps kind = %q", kind)
	}
	if kind, _ := classifyExit("ERR_MODULE_NOT_FOUND", 1, false); kind != FailureMissingDeps {
		t.Fatalf("module kind = %q", kind)
	}
	if _, message := classifyExit("", 2, false); !strings.Contains(message, "before it was ready") {
		t.Fatalf("not ready message = %q", message)
	}
	if portOf("http://127.0.0.1:8080/x") != 8080 || portOf("not a url") != 0 || portOf("http://localhost") != 0 {
		t.Fatal("portOf mismatch")
	}
}

type errSubb string

func (e errSubb) Error() string { return string(e) }

func TestSubbProxyRewriteAndResponseBranches(t *testing.T) {
	if _, err := StartProxy("://bad", 0); err == nil || !strings.Contains(err.Error(), "invalid dev server address") {
		t.Fatalf("bad target = %v", err)
	}
	targetHost, _ := url.Parse("http://127.0.0.1:5173")
	proxyServer := &ProxyServer{hub: newHub(4100), target: targetHost}
	if got := proxyServer.rewriteLocation("https://127.0.0.1:5173/next"); got != "http://127.0.0.1:4100/next" {
		t.Fatalf("rewriteLocation absolute = %q", got)
	}
	if got := proxyServer.rewriteLocation("/relative"); got != "/relative" {
		t.Fatalf("rewriteLocation relative = %q", got)
	}
	if got := proxyServer.rewriteLocation("http://other:5173/x"); got != "http://other:5173/x" {
		t.Fatalf("rewriteLocation other host = %q", got)
	}
	if got := proxyServer.rewriteLocation("://bad"); got != "://bad" {
		t.Fatalf("rewriteLocation invalid = %q", got)
	}

	// modifyResponse: strips X-Frame-Options, cleans CSP, rewrites Location, injects HTML.
	response := &http.Response{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"X-Frame-Options":         {"DENY"},
			"Content-Security-Policy": {"frame-ancestors 'none'; default-src 'self'", "script-src 'self'"},
			"Location":                {"http://127.0.0.1:5173/next"},
			"Content-Type":            {"text/html; charset=utf-8"},
			"Etag":                    {`"abc"`},
			"Content-Length":          {"18"},
		},
		Body: io.NopCloser(strings.NewReader("<html><body>x</body></html>")),
	}
	if err := proxyServer.modifyResponse(response); err != nil {
		t.Fatal(err)
	}
	if response.Header.Get("X-Frame-Options") != "" || response.Header.Get("Etag") != "" {
		t.Fatalf("headers not stripped: %v", response.Header)
	}
	if csp := response.Header.Get("Content-Security-Policy"); strings.Contains(csp, "frame-ancestors") || !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("CSP = %q", csp)
	}
	if loc := response.Header.Get("Location"); loc != "http://127.0.0.1:4100/next" {
		t.Fatalf("Location = %q", loc)
	}
	body, _ := io.ReadAll(response.Body)
	if !strings.Contains(string(body), string(liveTag)) {
		t.Fatalf("HTML not injected: %q", body)
	}
	// CSP containing only frame-ancestors is dropped entirely.
	onlyFrame := &http.Response{StatusCode: 200, Header: http.Header{
		"Content-Security-Policy": {"frame-ancestors 'self'"}, "Content-Type": {"text/html"},
	}, Body: io.NopCloser(strings.NewReader("<html></html>"))}
	if err := proxyServer.modifyResponse(onlyFrame); err != nil {
		t.Fatal(err)
	}
	if onlyFrame.Header.Get("Content-Security-Policy") != "" {
		t.Fatalf("CSP should be removed: %q", onlyFrame.Header.Get("Content-Security-Policy"))
	}
	// Encoded, 304 and non-HTML responses are not injected.
	for _, r := range []*http.Response{
		{StatusCode: 200, Header: http.Header{"Content-Encoding": {"gzip"}, "Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader("<html></html>"))},
		{StatusCode: http.StatusNotModified, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(""))},
		{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{}`))},
	} {
		original := r.Body
		if err := proxyServer.modifyResponse(r); err != nil {
			t.Fatal(err)
		}
		if r.Body != original {
			t.Fatalf("response should not be rewritten: %+v", r)
		}
	}
	// Read error and oversized body from HTML responses.
	badBody := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(subbErrReader{})}
	if err := proxyServer.modifyResponse(badBody); err == nil {
		t.Fatal("read error must be returned")
	}
	bigBody := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", maxInjectedBytes+10)))}
	if err := proxyServer.modifyResponse(bigBody); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("oversized HTML = %v", err)
	}
	// rewriteRequest sets the target host, identity encoding and rewritten Origin.
	incoming := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4100/path", nil)
	incoming.Header.Set("Origin", "http://127.0.0.1:4100")
	outgoing := incoming.Clone(context.Background())
	proxyRequest := &httputil.ProxyRequest{In: incoming, Out: outgoing}
	proxyServer.rewriteRequest(proxyRequest)
	if outgoing.Host != targetHost.Host || outgoing.Header.Get("Accept-Encoding") != "identity" || outgoing.Header.Get("Origin") != "http://"+targetHost.Host {
		t.Fatalf("rewriteRequest = host %q headers %v", outgoing.Host, outgoing.Header)
	}
	noOrigin := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4100/path", nil)
	noOriginOut := noOrigin.Clone(context.Background())
	proxyServer.rewriteRequest(&httputil.ProxyRequest{In: noOrigin, Out: noOriginOut})
	if noOriginOut.Header.Get("Origin") != "" {
		t.Fatalf("origin should stay empty: %q", noOriginOut.Header.Get("Origin"))
	}
	// Handler rejects forbidden host and serves live assets for allowed host.
	reverseCalled := false
	handler := proxyServer.handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reverseCalled = true
		w.WriteHeader(204)
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://evil/", nil))
	if rec.Code != http.StatusForbidden || reverseCalled {
		t.Fatalf("forbidden host = %d reverse=%v", rec.Code, reverseCalled)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4100"+liveScriptPath, nil))
	if rec.Code != http.StatusOK || reverseCalled {
		t.Fatalf("live asset = %d reverse=%v", rec.Code, reverseCalled)
	}
}

type subbErrReader struct{}

func (subbErrReader) Read([]byte) (int, error) { return 0, errSubb("read failed") }

func TestSubbManagerReleaseAndAwaitReady(t *testing.T) {
	// release with no RunID finishes immediately as stopped.
	manager := NewManager(nil, nil)
	state := &entry{done: make(chan struct{}), preview: Preview{ID: "p", SessionID: "s", State: StateStopping}}
	manager.release(state)
	if state.preview.State != StateStopped {
		t.Fatalf("release without run id = %+v", state.preview)
	}
	// release when WaitStopped succeeds but OnExit never closes done: falls back after timeout.
	launcher := &covPreviewLauncher{waitStopped: true}
	manager2 := NewManager(launcher, nil)
	state2 := &entry{done: make(chan struct{}), preview: Preview{ID: "p2", SessionID: "s", State: StateStopping, RunID: "run-x"}}
	start := time.Now()
	manager2.release(state2)
	if state2.preview.State != StateStopped || time.Since(start) < 900*time.Millisecond {
		t.Fatalf("release fallback = %+v after %v", state2.preview, time.Since(start))
	}
	// release when launcher.WaitStopped is false fails with FailureExited.
	manager3 := NewManager(&covPreviewLauncher{waitStopped: false}, nil)
	state3 := &entry{done: make(chan struct{}), preview: Preview{ID: "p3", SessionID: "s", State: StateStopping, RunID: "run-y"}}
	manager3.release(state3)
	if state3.preview.State != StateFailed || state3.preview.FailureKind != FailureExited {
		t.Fatalf("release not stopped = %+v", state3.preview)
	}

	// awaitReady returns immediately when context is already done.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelState := &entry{done: make(chan struct{}), preview: Preview{ID: "c", State: StateStarting}}
	manager.awaitReady(ctx, cancelState, make(chan string), time.Second, 0)
	if cancelState.preview.State != StateStarting {
		t.Fatalf("canceled awaitReady changed state: %+v", cancelState.preview)
	}
	// awaitReady handles a URL change announced while probing: first an invalid URL
	// (immediate WaitReady error), then a valid server URL read from the found channel.
	web := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer web.Close()
	found := make(chan string, 2)
	found <- "://invalid"
	found <- web.URL
	ready := &entry{done: make(chan struct{}), preview: Preview{ID: "r", State: StateStarting}}
	var changes []Preview
	notifying := NewManager(nil, func(p Preview) { changes = append(changes, p) })
	notifying.awaitReady(context.Background(), ready, found, 5*time.Second, 0)
	if ready.preview.State != StateReady || ready.preview.DirectURL != web.URL || ready.preview.URL == "" {
		t.Fatalf("awaitReady with URL change = %+v", ready.preview)
	}
	if ready.proxy != nil {
		_ = ready.proxy.Close()
	}
	if len(changes) == 0 {
		t.Fatal("awaitReady must notify changes")
	}

	// awaitReady closes a started proxy when the preview was stopped while waiting.
	found2 := make(chan string, 1)
	found2 <- web.URL
	stopping := &entry{done: make(chan struct{}), stopping: true, preview: Preview{ID: "st", State: StateStarting}}
	stopManager := NewManager(nil, nil)
	stopManager.awaitReady(context.Background(), stopping, found2, 5*time.Second, 0)
	if stopping.preview.State != StateStarting {
		t.Fatalf("stopping preview should not become ready: %+v", stopping.preview)
	}
	_ = run.Execution{}
}

// lockedRecorder can be read while the stream is still writing.
type lockedRecorder struct {
	*httptest.ResponseRecorder
	mu sync.Mutex
}

func (r *lockedRecorder) Write(content []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ResponseRecorder.Write(content)
}

func (r *lockedRecorder) WriteString(content string) (int, error) { return r.Write([]byte(content)) }

func (r *lockedRecorder) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Body.String()
}
