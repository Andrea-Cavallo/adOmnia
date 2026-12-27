package httpexec

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/browserrules"
)

// Browser emulation is opt-in per request: when none of the Browser* fields is
// set, newBrowserSend returns nil and the send path behaves exactly as before.

// browserPreflights is the cross-request CORS preflight cache, the same role the
// cookie jars play for cookies: browsers reuse a successful preflight for its
// Max-Age, so emulated sends must too. It is bounded (1024 entries) and
// lock-protected inside browserrules.PreflightCache. Deliberate package-level
// state, like cookieJars: Execute is a stateless binding, so the cache cannot
// live on a per-call object.
var browserPreflights = browserrules.NewPreflightCache()

// ClearPreflightCache drops every cached CORS preflight response.
func ClearPreflightCache() { browserPreflights.Reset() }

// browserBlockError aborts a send or a redirect hop because a browser would
// have blocked it. The send path maps it to the matching HTTPExecError code.
type browserBlockError struct {
	code string
	msg  string
}

func (e *browserBlockError) Error() string { return e.code + ": " + e.msg }

// cookieWarnings collects the SameSite decision warnings of one send,
// deduplicated. Cookie values never appear in the messages (browserrules
// guarantees it).
type cookieWarnings struct {
	mu   sync.Mutex
	seen map[string]struct{}
	list []string
}

func (w *cookieWarnings) add(msg string) {
	if w == nil || msg == "" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.seen == nil {
		w.seen = make(map[string]struct{})
	}
	if _, exists := w.seen[msg]; exists {
		return
	}
	w.seen[msg] = struct{}{}
	w.list = append(w.list, msg)
}

func (w *cookieWarnings) snapshot() []string {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.list) == 0 {
		return nil
	}
	return append([]string(nil), w.list...)
}

// metaCookieJar is implemented by jars that keep cookie metadata for the
// SameSite rules (trackedCookieJar).
type metaCookieJar interface {
	CookiesWithMeta(u *url.URL) []browserrules.Cookie
}

// receiveOnlyJar stores response cookies but never adds cookies to a request.
// A browser treats an explicit Cookie header as the whole cookie set, so an
// emulated send that carries one must not merge jar cookies into it.
type receiveOnlyJar struct {
	jar http.CookieJar
}

func (j receiveOnlyJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if j.jar != nil {
		j.jar.SetCookies(u, cookies)
	}
}

func (j receiveOnlyJar) Cookies(*url.URL) []*http.Cookie { return nil }

// browserCookieJar applies the browser credential and SameSite rules to a jar:
// cookies are withheld on cross-site sends unless SameSite=None; Secure, and
// cross-site Set-Cookie values are ignored, with a warning per decision.
type browserCookieJar struct {
	jar      http.CookieJar
	state    *browserrules.Context
	warnings *cookieWarnings
}

// omit reports whether credentials must not travel at all: a tainted
// cross-origin send without credentials mode carries no cookies, like fetch.
func (j *browserCookieJar) omit() bool {
	return j.state != nil && j.state.Active && j.state.CORSTainted && !j.state.WithCredentials
}

func (j *browserCookieJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if j.omit() || j.jar == nil {
		return
	}
	if j.state == nil || !j.state.Active {
		j.jar.SetCookies(u, cookies)
		return
	}
	crossSite := j.state.IsCrossSite(u)
	allowed := make([]*http.Cookie, 0, len(cookies))
	for _, cookie := range cookies {
		if cookie == nil {
			continue
		}
		meta := browserrules.Cookie{Name: cookie.Name, Secure: cookie.Secure, SameSite: sameSiteName(cookie.SameSite)}
		if reason := browserrules.CheckCookieReceive(&meta, u, crossSite); reason != "" {
			j.warnings.add(reason)
			continue
		}
		allowed = append(allowed, cookie)
	}
	if len(allowed) > 0 {
		j.jar.SetCookies(u, allowed)
	}
}

func (j *browserCookieJar) Cookies(u *url.URL) []*http.Cookie {
	if j.omit() || j.jar == nil {
		return nil
	}
	if _, receiveOnly := j.jar.(receiveOnlyJar); receiveOnly {
		return nil
	}
	if j.state == nil || !j.state.Active {
		return j.jar.Cookies(u)
	}
	metaJar, ok := j.jar.(metaCookieJar)
	if !ok {
		return j.jar.Cookies(u)
	}
	crossSite := j.state.IsCrossSite(u)
	candidates := metaJar.CookiesWithMeta(u)
	allowed := make([]*http.Cookie, 0, len(candidates))
	for _, cookie := range candidates {
		if reason := browserrules.CheckCookieSend(cookie, u, crossSite); reason != "" {
			j.warnings.add(reason)
			continue
		}
		if cookie.Secure && (u == nil || !browserrules.IsSecureCookieScheme(u.Scheme)) {
			continue
		}
		allowed = append(allowed, &http.Cookie{Name: cookie.Name, Value: cookie.Value})
	}
	return allowed
}

// browserSend is the per-send browser emulation state: the rule context
// (mutated by redirect hops), the warning collector and the cloned client every
// emulated send runs on. It owns no goroutines.
type browserSend struct {
	rules    browserrules.Request
	ctx      browserrules.Context
	warnings *cookieWarnings
	client   *http.Client

	mu         sync.Mutex
	remoteAddr string
}

// browserRulesOf converts the additive request fields into the browserrules
// contract; the JSON names of both match, so the wire format needs no adapter.
func browserRulesOf(req *HTTPExecRequest) browserrules.Request {
	return browserrules.Request{
		BrowserEmulation:       req.BrowserEmulation,
		BrowserOrigin:          req.BrowserOrigin,
		BrowserWithCredentials: req.BrowserWithCredentials,
		BrowserEnforceCORS:     req.BrowserEnforceCORS,
		BrowserEnforceCSP:      req.BrowserEnforceCSP,
		BrowserCSP:             req.BrowserCSP,
	}
}

// newBrowserSend prepares the emulated send for req. It returns nil when
// browser emulation is not active, leaving the client and the headers
// untouched. Otherwise it normalizes the origin onto httpReq's headers,
// enforces CSP and mixed-content blocking, and returns a cloned client whose
// cookie jar and redirect policy apply the browser rules.
func newBrowserSend(req *HTTPExecRequest, httpReq *http.Request, client *http.Client) (*browserSend, *HTTPExecError) {
	rules := browserRulesOf(req)
	ruleCtx, err := browserrules.NewContext(rules, httpReq.Header, httpReq.URL, browserrules.KindFetch)
	if err != nil {
		return nil, &HTTPExecError{Code: "BROWSER_ERR", Message: err.Error()}
	}
	if !ruleCtx.Active {
		return nil, nil
	}
	bs := &browserSend{rules: rules, ctx: ruleCtx, warnings: &cookieWarnings{}}
	if msg := browserrules.CheckCSP(rules, httpReq.URL, ruleCtx); msg != "" {
		return nil, &HTTPExecError{Code: "CSP_ERR", Message: msg}
	}
	if msg := browserrules.CheckMixedContent(httpReq.URL, ruleCtx); msg != "" {
		return nil, &HTTPExecError{Code: "BROWSER_ERR", Message: msg}
	}
	cloned := *client
	bs.client = &cloned
	bs.client.CheckRedirect = checkRedirect(req, bs)
	jar := client.Jar
	switch {
	case ruleCtx.CrossOrigin && !ruleCtx.WithCredentials:
		// A cross-origin send without credentials mode carries no credentials:
		// neither an explicit Cookie header nor jar cookies, and response
		// cookies are not stored either.
		httpReq.Header.Del("Cookie")
		jar = nil
	case jar != nil:
		if httpReq.Header.Get("Cookie") != "" {
			jar = receiveOnlyJar{jar: jar}
		}
		jar = &browserCookieJar{jar: jar, state: &bs.ctx, warnings: bs.warnings}
	}
	bs.client.Jar = jar
	return bs, nil
}

// trackRemoteAddr records the remote address of the connection the send opens,
// for the Local Network Access warnings. Redirect requests inherit the context,
// so the trace keeps working across hops.
func (bs *browserSend) trackRemoteAddr(req *http.Request) *http.Request {
	trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		bs.mu.Lock()
		bs.remoteAddr = info.Conn.RemoteAddr().String()
		bs.mu.Unlock()
	}}
	return req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
}

func (bs *browserSend) remote() string {
	bs.mu.Lock()
	defer bs.mu.Unlock()
	return bs.remoteAddr
}

// applyWarnings attaches the collected SameSite warnings, the mixed-content and
// Local Network Access warnings, and the response headers page script could not
// read under the emulated CORS policy.
func (bs *browserSend) applyWarnings(resp *HTTPExecResponse, httpResp *http.Response, client *http.Client) {
	resp.Warnings = bs.warnings.snapshot()
	if httpResp == nil || httpResp.Request == nil {
		return
	}
	resp.Warnings = append(resp.Warnings, browserrules.CollectNetworkWarnings(httpResp.Request.URL, bs.remote(), proxiedRequest(client, httpResp.Request), bs.ctx)...)
	resp.BrowserHiddenHeaders = browserrules.FindHiddenResponseHeaders(httpResp.Header, bs.ctx)
}

// followRedirect applies the browser redirect rules to one hop: CORS validation
// of the redirect response, method replay, origin taint, CSP and mixed-content
// checks on the target, and a preflight when the hop needs one. It mutates
// bs.ctx, so later hops and the cookie jar see the taint.
func (bs *browserSend) followRedirect(next *http.Request, via []*http.Request) error {
	ruleCtx := &bs.ctx
	if !ruleCtx.Active {
		return nil
	}
	prev := via[len(via)-1]
	if ruleCtx.EnforceCORS && next.Response != nil {
		if msg := browserrules.CheckCORSOrigin(next.Response.Header, *ruleCtx); msg != "" {
			return &browserBlockError{code: "CORS_ERR", msg: "redirect " + msg}
		}
	}
	if err := restoreBrowserRedirectMethod(next, prev); err != nil {
		return err
	}
	if err := bs.checkRedirectCredentials(next); err != nil {
		return err
	}
	bs.taintOrigin(next, prev)
	if msg := browserrules.CheckCSP(bs.rules, next.URL, *ruleCtx); msg != "" {
		return &browserBlockError{code: "CSP_ERR", msg: msg}
	}
	if msg := browserrules.CheckMixedContent(next.URL, *ruleCtx); msg != "" {
		return &browserBlockError{code: "BROWSER_ERR", msg: msg}
	}
	return bs.preflightRedirect(next)
}

// checkRedirectCredentials refuses a redirect target that carries credentials
// in the URL once the send is cross-origin: browsers will not follow it.
func (bs *browserSend) checkRedirectCredentials(next *http.Request) error {
	ruleCtx := &bs.ctx
	if ruleCtx.Origin == "" || next.URL.User == nil {
		return nil
	}
	if ruleCtx.CORSTainted || ruleCtx.OriginURL == nil || !browserrules.OriginsMatch(ruleCtx.OriginURL, next.URL) {
		return &browserBlockError{code: "CORS_ERR", msg: fmt.Sprintf("redirect to %s carries credentials in the URL; browsers refuse to follow it", redactedURLOrigin(next.URL))}
	}
	return nil
}

// preflightRedirect runs a preflight for a redirect hop that needs one.
func (bs *browserSend) preflightRedirect(next *http.Request) error {
	if !bs.ctx.EnforceCORS || !browserrules.NeedsCORSPreflight(next) {
		return nil
	}
	_, msg, err := bs.ensurePreflight(next.Context(), next)
	if err != nil {
		return &browserBlockError{code: "CORS_ERR", msg: "CORS preflight failed: " + err.Error()}
	}
	if msg != "" {
		return &browserBlockError{code: "CORS_ERR", msg: msg}
	}
	return nil
}

// taintOrigin updates the origin state for a redirect hop, mirroring browser
// fetch: the origin becomes "null" after a cross-origin hop away from it,
// Authorization never survives a cross-origin hop, and a tainted send without
// credentials mode drops cookies.
func (bs *browserSend) taintOrigin(next, prev *http.Request) {
	ruleCtx := &bs.ctx
	if ruleCtx.Origin == "" {
		return
	}
	crossFromPrev := !browserrules.OriginsMatch(prev.URL, next.URL)
	if crossFromPrev && ruleCtx.OriginURL != nil && !browserrules.OriginsMatch(ruleCtx.OriginURL, prev.URL) {
		ruleCtx.Origin = "null"
	}
	if crossFromPrev {
		next.Header.Del("Authorization")
	}
	if ruleCtx.OriginURL == nil || !browserrules.OriginsMatch(ruleCtx.OriginURL, next.URL) {
		ruleCtx.CORSTainted = true
	}
	if ruleCtx.OriginURL == nil || !browserrules.CookieSitesMatch(ruleCtx.OriginURL, next.URL) {
		ruleCtx.CrossSiteSeen = true
	}
	if ruleCtx.Origin == "null" || ruleCtx.CrossSiteSeen {
		ruleCtx.CrossSiteCookie = true
	}
	ruleCtx.EnforceCORS = ruleCtx.CORSRequested && ruleCtx.CORSTainted
	next.Header.Set("Origin", ruleCtx.Origin)
	next.Header.Set("Sec-Fetch-Site", ruleCtx.FetchSite())
	if ruleCtx.CORSTainted && !ruleCtx.WithCredentials {
		next.Header.Del("Cookie")
	}
}

// restoreBrowserRedirectMethod aligns Go's redirect method rewriting with the
// fetch spec: on 301/302 only POST becomes GET, other methods keep method and
// body; when the method does become GET the content headers go away.
func restoreBrowserRedirectMethod(next, prev *http.Request) error {
	if next.Method == prev.Method {
		return nil
	}
	status := 0
	if next.Response != nil {
		status = next.Response.StatusCode
	}
	if (status == http.StatusMovedPermanently || status == http.StatusFound) && prev.Method != http.MethodPost {
		next.Method = prev.Method
		return replayRedirectBody(next, prev)
	}
	for _, name := range []string{"Content-Encoding", "Content-Language", "Content-Location", "Content-Type"} {
		next.Header.Del(name)
	}
	return nil
}

// replayRedirectBody copies a reusable request body onto a redirect hop.
func replayRedirectBody(next, prev *http.Request) error {
	if prev.GetBody != nil {
		bodyCopy, err := prev.GetBody()
		if err != nil {
			return err
		}
		next.Body = bodyCopy
		next.GetBody = prev.GetBody
		next.ContentLength = prev.ContentLength
		return nil
	}
	if prev.Body != nil && prev.Body != http.NoBody {
		return fmt.Errorf("cannot replay request body through redirect: body is not reusable")
	}
	return nil
}

// ensurePreflight returns the cached preflight verdict when one covers the
// request, otherwise runs the preflight and caches a successful response.
func (bs *browserSend) ensurePreflight(ctx context.Context, actualReq *http.Request) (*http.Response, string, error) {
	requestHeaders := browserrules.FindCORSPreflightHeaders(actualReq.Header)
	key := browserrules.NewPreflightKey(bs.ctx.Origin, actualReq.URL, bs.ctx.WithCredentials)
	if browserPreflights.Covers(key, actualReq.Method, requestHeaders, bs.ctx) {
		return nil, "", nil
	}
	resp, msg, err := bs.runPreflight(ctx, actualReq, requestHeaders)
	if err != nil || msg != "" {
		return resp, msg, err
	}
	if resp != nil {
		browserPreflights.Store(key, resp)
	}
	return resp, "", nil
}

// runPreflight sends the OPTIONS preflight a browser would send before the
// actual request: no cookie jar, no redirects, same transport (proxy, TLS and
// hosts map included).
func (bs *browserSend) runPreflight(ctx context.Context, actualReq *http.Request, requestHeaders []string) (*http.Response, string, error) {
	preflightReq, err := http.NewRequestWithContext(ctx, http.MethodOptions, actualReq.URL.String(), nil) // #nosec G704 -- API client: the user chooses the target URL
	if err != nil {
		return nil, "", err
	}
	preflightReq.Header.Set("Origin", bs.ctx.Origin)
	preflightReq.Header.Set("Access-Control-Request-Method", actualReq.Method)
	if len(requestHeaders) > 0 {
		preflightReq.Header.Set("Access-Control-Request-Headers", strings.Join(requestHeaders, ", "))
	}
	preflightReq.Header.Set("User-Agent", actualReq.Header.Get("User-Agent"))
	preflightReq.Header.Set("Accept", "*/*")
	preflightReq.Header.Set("Sec-Fetch-Dest", "empty")
	preflightReq.Header.Set("Sec-Fetch-Mode", "cors")
	preflightReq.Header.Set("Sec-Fetch-Site", actualReq.Header.Get("Sec-Fetch-Site"))

	preflightClient := *bs.client
	preflightClient.Jar = nil
	preflightClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := preflightClient.Do(preflightReq) // #nosec G704 -- same user-chosen URL as the actual request
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if msg := browserrules.CheckCORSPreflight(resp, actualReq.Method, requestHeaders, bs.ctx); msg != "" {
		return resp, msg, nil
	}
	return resp, "", nil
}

// proxiedRequest reports whether the transport would send req through a proxy;
// the Local Network Access warnings use it to distrust the remote address.
func proxiedRequest(client *http.Client, req *http.Request) bool {
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport.Proxy == nil {
		return false
	}
	proxyURL, err := transport.Proxy(req)
	return err == nil && proxyURL != nil
}

func redactedURLOrigin(u *url.URL) string {
	if u == nil {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}
