package headless

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func okSender(status int, body string) Sender {
	return func(_ context.Context, req httpexec.HTTPExecRequest) (httpexec.HTTPExecResponse, time.Duration) {
		return httpexec.HTTPExecResponse{Status: status, Body: body, Headers: map[string]string{"X-Url": req.URL}}, 5 * time.Millisecond
	}
}

func TestExecutePipelineOutcomes(t *testing.T) {
	base := requestcontract.Request{Method: "get", URL: "http://example.test/items"}
	cases := []struct {
		name    string
		mutate  func(*requestcontract.Request)
		opts    Options
		sent    bool
		skipped string
		errPart string
	}{
		{name: "pass", opts: Options{Send: okSender(200, `{}`)}, sent: true},
		{name: "pre script error", mutate: func(r *requestcontract.Request) { r.Scripts.Pre = "throw new Error('boom')" }, errPart: "boom"},
		{name: "oauth2 interactive", mutate: func(r *requestcontract.Request) {
			r.Auth = requestcontract.Auth{Type: "oauth2", OAuth2GrantType: "authorization_code"}
		}, errPart: "interactive"},
		{name: "unresolved url", mutate: func(r *requestcontract.Request) { r.URL = "http://{{host}}/x" }, skipped: "unresolved URL variables"},
		{name: "invalid url", mutate: func(r *requestcontract.Request) { r.URL = "not a url" }, errPart: "invalid URL"},
		{name: "aws4 missing keys", mutate: func(r *requestcontract.Request) { r.Auth = requestcontract.Auth{Type: "aws4"} }, errPart: "AWS4 access key"},
		{name: "transport error", opts: Options{Send: func(context.Context, httpexec.HTTPExecRequest) (httpexec.HTTPExecResponse, time.Duration) {
			return httpexec.HTTPExecResponse{Error: &httpexec.HTTPExecError{Message: "refused"}}, 0
		}}, sent: true, errPart: "refused"},
		{name: "post script error", mutate: func(r *requestcontract.Request) { r.Scripts.Post = "throw new Error('post')" }, opts: Options{Send: okSender(200, "")}, sent: true, errPart: "post"},
		{name: "test script failure", mutate: func(r *requestcontract.Request) {
			r.Scripts.Tests = "pm.test('code', () => pm.expect(pm.response.code).to.equal(201))"
		}, opts: Options{Send: okSender(200, "")}, sent: true, errPart: "code"},
		{name: "validate failure", opts: Options{Send: okSender(200, ""), Validate: func(httpexec.HTTPExecResponse) string { return "schema mismatch" }}, sent: true, errPart: "schema mismatch"},
		{name: "assertion failure", mutate: func(r *requestcontract.Request) {
			r.Assertions = []requestcontract.Assertion{{Enabled: true, Target: "statusCode", Operator: "eq", Expected: "201"}}
		}, opts: Options{Send: okSender(200, "")}, sent: true, errPart: "statusCode expected 201"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := base
			if tc.mutate != nil {
				tc.mutate(&req)
			}
			got := Execute(context.Background(), req, map[string]string{}, tc.opts)
			if got.Sent != tc.sent || got.Skipped != tc.skipped {
				t.Fatalf("result = %+v", got)
			}
			if tc.errPart == "" && got.Error != "" || !strings.Contains(got.Error, tc.errPart) {
				t.Fatalf("error = %q, want %q", got.Error, tc.errPart)
			}
		})
	}
}

func TestExecuteAdjustsSignsAndSetsJar(t *testing.T) {
	var seen httpexec.HTTPExecRequest
	req := requestcontract.Request{Method: "POST", URL: "https://svc.example.test/a b", Auth: requestcontract.Auth{
		Type: "aws4", AWSAccessKeyID: "AK", AWSSecretKey: "SK", AWSSessionToken: "{{tok}}",
	}}
	got := Execute(context.Background(), req, map[string]string{"tok": "session"}, Options{
		JarID:  "jar-1",
		Adjust: func(p *httpexec.HTTPExecRequest) { p.Headers["X-Adjusted"] = "1" },
		Send: func(_ context.Context, p httpexec.HTTPExecRequest) (httpexec.HTTPExecResponse, time.Duration) {
			seen = p
			return httpexec.HTTPExecResponse{Status: 204}, time.Millisecond
		},
	})
	if got.Error != "" || !got.Sent {
		t.Fatalf("result = %+v", got)
	}
	auth := seen.Headers["Authorization"]
	if seen.CookieJarID != "jar-1" || seen.Headers["x-amz-security-token"] != "session" ||
		!strings.Contains(auth, "us-east-1/execute-api") || !strings.Contains(auth, "x-adjusted") {
		t.Fatalf("payload = %+v", seen)
	}
}

func TestExecuteDefaultSenderHitsServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"path":"` + r.URL.Path + `"}`))
	}))
	defer server.Close()
	vars := map[string]string{}
	got := Execute(context.Background(), requestcontract.Request{Method: "GET", URL: server.URL + "/ping",
		Scripts: requestcontract.Scripts{Post: "pm.environment.set('path', pm.response.json().path)"}}, vars, Options{})
	if got.Error != "" || got.Response.Status != 200 || vars["path"] != "/ping" {
		t.Fatalf("result = %+v vars = %v", got, vars)
	}
}

func TestPrepareAuthOAuth2BecomesBearerAndCaches(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = jsonutil.MarshalWrite(w, map[string]any{"access_token": "cached-token", "expires_in": 3600})
	}))
	defer server.Close()
	req := requestcontract.Request{Auth: requestcontract.Auth{Type: "oauth2", OAuth2TokenURL: server.URL, OAuth2ClientID: "cache-test-client"}}
	for range 2 {
		out, err := PrepareAuth(req, nil)
		if err != nil || out.Auth.Type != "bearer" || out.Auth.Token != "cached-token" {
			t.Fatalf("out = %+v err = %v", out.Auth, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("token endpoint calls = %d, want 1 (cached)", calls.Load())
	}
	aws, err := PrepareAuth(requestcontract.Request{Auth: requestcontract.Auth{Type: "aws4"}}, nil)
	if err != nil || aws.Auth.Type != "none" {
		t.Fatalf("aws = %+v err = %v", aws.Auth, err)
	}
}

func TestRequestOAuth2TokenGrantsAndErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		switch r.Form.Get("grant_type") {
		case "password":
			if r.Form.Get("username") != "u" || r.Form.Get("password") != "p" {
				t.Errorf("form = %v", r.Form)
			}
			_ = jsonutil.MarshalWrite(w, map[string]any{"access_token": "pw"})
		case "refresh_token":
			if r.Form.Get("scope") != "" {
				t.Errorf("refresh must not send scope: %v", r.Form)
			}
			_ = jsonutil.MarshalWrite(w, map[string]any{"access_token": "rt"})
		case "client_credentials":
			switch r.Form.Get("client_id") {
			case "desc":
				_ = jsonutil.MarshalWrite(w, map[string]any{"error": "invalid_client", "error_description": "bad secret"})
			case "code":
				_ = jsonutil.MarshalWrite(w, map[string]any{"error": "invalid_client"})
			case "empty":
				_, _ = w.Write([]byte(`{}`))
			default:
				_, _ = w.Write([]byte(`not json`))
			}
		}
	}))
	defer server.Close()
	cases := []struct {
		auth    requestcontract.Auth
		token   string
		errPart string
	}{
		{auth: requestcontract.Auth{OAuth2GrantType: "password", Username: "u", Password: "p"}, token: "pw"},
		{auth: requestcontract.Auth{OAuth2GrantType: "refresh_token", OAuth2RefreshToken: "r", OAuth2Scope: "s"}, token: "rt"},
		{auth: requestcontract.Auth{OAuth2GrantType: "refresh_token"}, errPart: "refresh token is required"},
		{auth: requestcontract.Auth{OAuth2GrantType: "device_code"}, errPart: "not supported"},
		{auth: requestcontract.Auth{OAuth2ClientID: "desc"}, errPart: "bad secret"},
		{auth: requestcontract.Auth{OAuth2ClientID: "code"}, errPart: "invalid_client"},
		{auth: requestcontract.Auth{OAuth2ClientID: "empty"}, errPart: "no access_token"},
		{auth: requestcontract.Auth{OAuth2ClientID: "garbage"}, errPart: "decode OAuth2 token body"},
	}
	for _, tc := range cases {
		tc.auth.OAuth2TokenURL = server.URL
		token, _, err := requestOAuth2Token(tc.auth, nil)
		if tc.errPart != "" {
			if err == nil || !strings.Contains(err.Error(), tc.errPart) {
				t.Errorf("%+v: err = %v, want %q", tc.auth, err, tc.errPart)
			}
			continue
		}
		if err != nil || token != tc.token {
			t.Errorf("%+v: token = %q err = %v", tc.auth, token, err)
		}
	}
	if _, _, err := requestOAuth2Token(requestcontract.Auth{}, nil); err == nil || !strings.Contains(err.Error(), "token URL") {
		t.Fatalf("missing URL err = %v", err)
	}
	if _, _, err := requestOAuth2Token(requestcontract.Auth{OAuth2TokenURL: "http://127.0.0.1:1/token"}, nil); err == nil {
		t.Fatal("expected transport error")
	}
}

func TestApplyAWS4CanonicalPieces(t *testing.T) {
	payload := httpexec.HTTPExecRequest{Method: "get", URL: "https://h.example.test?b=2&a=1+1&a=0", Headers: map[string]string{"X-B": " v "}}
	if err := ApplyAWS4(&payload, requestcontract.Auth{AWSAccessKeyID: "k", AWSSecretKey: "s"}, nil, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload.Headers["Authorization"], "SignedHeaders=host;x-amz-content-sha256;x-amz-date;x-b") {
		t.Fatalf("auth = %s", payload.Headers["Authorization"])
	}
	bad := httpexec.HTTPExecRequest{URL: "http://[::1", Headers: map[string]string{}}
	if err := ApplyAWS4(&bad, requestcontract.Auth{AWSAccessKeyID: "k", AWSSecretKey: "s"}, nil, time.Now()); err == nil {
		t.Fatal("expected URL error")
	}
	if got := canonicalQuery(map[string][]string{"k": nil, "a b": {"x y"}}); got != "a%20b=x%20y&k=" {
		t.Fatalf("canonicalQuery = %q", got)
	}
	if got := normalizeSecretKey("-api.key-"); got != "API_KEY" {
		t.Fatalf("normalizeSecretKey = %q", got)
	}
	if got := mustJSON(func() {}); got != "{}" {
		t.Fatalf("mustJSON = %q", got)
	}
}

func TestRunScriptExpectations(t *testing.T) {
	resp := &httpexec.HTTPExecResponse{Status: 200, Body: "hello world"}
	cases := []struct {
		src  string
		fail bool
	}{
		{src: "pm.test('c', () => pm.expect(pm.response.text()).to.contain('world'))"},
		{src: "pm.test('c', () => pm.expect(pm.response.text()).to.contain('nope'))", fail: true},
		{src: "pm.test('e', () => pm.expect(undefined).to.exist)", fail: true},
		{src: "pm.test('no callback')", fail: true},
		{src: "adomnia.environment.unset('x')"},
		{src: "syntax error (", fail: true},
	}
	for _, tc := range cases {
		vars := map[string]string{"x": "1"}
		_, err := RunScript(tc.src, vars, resp)
		if (err != nil) != tc.fail {
			t.Errorf("%s: err = %v", tc.src, err)
		}
	}
	vars := map[string]string{"x": "1"}
	if _, err := RunScript("pm.environment.unset('x'); pm.environment.set('y', pm.environment.get('z') + 1)", vars, nil); err != nil || vars["x"] != "" || vars["y"] != "1" {
		t.Fatalf("vars = %v err = %v", vars, err)
	}
}
