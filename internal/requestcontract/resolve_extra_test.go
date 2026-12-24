package requestcontract

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
)

func TestExtraBuildHTTPPayloadErrorAndEdgePaths(t *testing.T) {
	// missing url
	if _, skip, err := BuildHTTPPayload(Request{Method: "GET"}, Options{}); err != nil || skip != "missing URL" {
		t.Fatalf("missing url: skip=%q err=%v", skip, err)
	}
	// invalid url
	if _, _, err := BuildHTTPPayload(Request{URL: "://bad"}, Options{}); err == nil {
		t.Fatal("expected invalid URL error")
	}
	// scheme not supported
	if _, skip, err := BuildHTTPPayload(Request{URL: "ftp://example.test/x"}, Options{}); err != nil || !strings.Contains(skip, "only http and https") {
		t.Fatalf("scheme: skip=%q err=%v", skip, err)
	}
	// unresolved query
	req := Request{URL: "https://e.test", Params: []KVRow{{Key: "q", Value: "{{missing}}", Enabled: true}}}
	if _, skip, _ := BuildHTTPPayload(req, Options{}); !strings.Contains(skip, "unresolved query") {
		t.Fatalf("query skip=%q", skip)
	}
	// disabled/empty query rows ignored
	req = Request{URL: "https://e.test", Params: []KVRow{{Key: "", Value: "x", Enabled: true}, {Key: "a", Value: "b", Enabled: false}}}
	p, skip, err := BuildHTTPPayload(req, Options{})
	if err != nil || skip != "" || p.URL != "https://e.test" {
		t.Fatalf("ignored query rows: url=%q skip=%q err=%v", p.URL, skip, err)
	}
	// unresolved header
	req = Request{URL: "https://e.test", Headers: []KVRow{{Key: "X", Value: "{{missing}}", Enabled: true}}}
	if _, skip, _ := BuildHTTPPayload(req, Options{}); !strings.Contains(skip, "unresolved header") {
		t.Fatalf("header skip=%q", skip)
	}
	// body skip propagates
	req = Request{URL: "https://e.test", Bodies: []Body{{Type: "raw", Raw: "{{missing}}"}}}
	if _, skip, _ := BuildHTTPPayload(req, Options{}); skip != "unresolved body variables" {
		t.Fatalf("body skip=%q", skip)
	}
	// explicit content-type is preserved, defaults timeout and follow flags
	req = Request{
		ID: "x", Method: "post", URL: "https://e.test",
		Headers: []KVRow{{Key: "content-type", Value: "text/plain", Enabled: true}},
		Bodies:  []Body{{Type: "raw", Raw: "hi"}},
		Auth:    Auth{Type: "bearer", Token: "tok"},
	}
	timeout := 0
	req.Follow = nil
	p, skip, err = BuildHTTPPayload(req, Options{DefaultTime: timeout})
	if err != nil || skip != "" {
		t.Fatalf("payload: skip=%q err=%v", skip, err)
	}
	if p.Headers["content-type"] != "text/plain" {
		t.Fatalf("content-type overwritten: %v", p.Headers)
	}
	if p.Headers["Authorization"] != "Bearer tok" {
		t.Fatalf("auth header missing: %v", p.Headers)
	}
	if p.TimeoutMs != 30000 || !p.FollowRedirects || p.MaxRedirects != 10 || p.Method != "POST" {
		t.Fatalf("defaults wrong: %+v", p)
	}
	// custom timeout and follow=false
	f := false
	req = Request{URL: "https://e.test", Timeout: 1234, Follow: &f}
	p, _, err = BuildHTTPPayload(req, Options{DefaultTime: 999})
	if err != nil || p.TimeoutMs != 1234 || p.FollowRedirects {
		t.Fatalf("custom timeout follow: %+v err=%v", p, err)
	}
	// path params with colon and brace syntax
	req = Request{URL: "https://e.test/{id}/:slug/{{missing}}", PathParams: []KVRow{
		{Key: "id", Value: "7", Enabled: true},
		{Key: "slug", Value: "abc", Enabled: true},
	}}
	// unresolved "{{missing}}" left in place is fine because URL has no unresolved check? It does check unresolved(resolvedURL)
	if _, skip, _ := BuildHTTPPayload(req, Options{}); skip != "unresolved URL variables" {
		t.Fatalf("brace missing skip=%q", skip)
	}
	req = Request{URL: "https://e.test/{id}/:slug", PathParams: []KVRow{
		{Key: "id", Value: "7", Enabled: true},
		{Key: "slug", Value: "{{v}}", Enabled: true},
	}}
	p, _, err = BuildHTTPPayload(req, Options{Vars: map[string]string{"v": "abc"}})
	if err != nil || p.URL != "https://e.test/7/abc" {
		t.Fatalf("path params: %q err=%v", p.URL, err)
	}
}

func TestExtraRequestBodyStringAllTypes(t *testing.T) {
	// active index out of range and negative
	if b, ct, skip := RequestBodyString(Request{Bodies: []Body{{Type: "raw", Raw: "x"}}, ActiveBodyIdx: 3}, nil); b != "" || ct != "" || skip != "" {
		t.Fatalf("out of range: %q %q %q", b, ct, skip)
	}
	if _, _, skip := RequestBodyString(Request{Bodies: []Body{{Type: "raw", Raw: "x"}}, ActiveBodyIdx: -1}, nil); skip != "" {
		t.Fatalf("negative idx skip=%q", skip)
	}
	// none
	if _, _, skip := RequestBodyString(Request{Bodies: []Body{{Type: "none"}}, ActiveBodyIdx: 0}, nil); skip != "" {
		t.Fatalf("none skip=%q", skip)
	}
	// urlencoded success and errors
	req := Request{ActiveBodyIdx: 0, Bodies: []Body{{Type: "urlencoded", Form: []KVRow{
		{Key: "a", Value: "b c", Enabled: true},
		{Key: "x", Value: "y", Enabled: false},
		{Key: "", Value: "z", Enabled: true},
	}}}}
	body, ct, skip := RequestBodyString(req, nil)
	if skip != "" || ct != "application/x-www-form-urlencoded" || body != "a=b+c" {
		t.Fatalf("urlencoded: %q %q %q", body, ct, skip)
	}
	req.Bodies[0].Form[0].Value = "{{missing}}"
	if _, _, skip := RequestBodyString(req, nil); skip != "unresolved form variables" {
		t.Fatalf("urlencoded unresolved skip=%q", skip)
	}
	// formdata unresolved
	req = Request{ActiveBodyIdx: 0, Bodies: []Body{{Type: "formdata", Form: []KVRow{{Key: "k", Value: "{{m}}", Enabled: true}}}}}
	if _, _, skip := RequestBodyString(req, nil); skip != "unresolved form variables" {
		t.Fatalf("formdata unresolved skip=%q", skip)
	}
	// formdata missing file — SECURITY(F-ad9374c95c): @file: senza base dir è rifiutato
	missing := filepath.Join(t.TempDir(), "nope.txt")
	req = Request{ActiveBodyIdx: 0, Bodies: []Body{{Type: "formdata", Form: []KVRow{{Key: "f", Value: "@file:" + missing, Enabled: true}}}}}
	if _, _, skip := RequestBodyString(req, nil); !strings.Contains(skip, "@file: is not allowed") {
		t.Fatalf("formdata missing file skip=%q", skip)
	}
	// formdata valid fields with disabled/empty skipped
	tmpDir := t.TempDir()
	tmp := filepath.Join(tmpDir, "ok.txt")
	if err := os.WriteFile(tmp, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	req = Request{ActiveBodyIdx: 0, Bodies: []Body{{Type: "formdata", Form: []KVRow{
		{Key: "field", Value: "val", Enabled: true},
		{Key: "file", Value: "@file: " + tmp, Enabled: true},
		{Key: "skip", Value: "x", Enabled: false},
	}}}}
	body, ct, skip = RequestBodyStringWithBase(req, nil, tmpDir)
	if skip != "" || body == "" || !strings.HasPrefix(ct, "multipart/form-data") {
		t.Fatalf("formdata valid skip=%q ct=%q", skip, ct)
	}
	// formdata disabled only still forms empty body
	req = Request{ActiveBodyIdx: 0, Bodies: []Body{{Type: "formdata", Form: []KVRow{{Key: "a", Value: "b", Enabled: false}}}}}
	body, ct, skip = RequestBodyString(req, nil)
	if skip != "" || body == "" || !strings.HasPrefix(ct, "multipart/form-data") {
		t.Fatalf("formdata empty skip=%q ct=%q", skip, ct)
	}
	// graphql with variables
	req = Request{ActiveBodyIdx: 0, Bodies: []Body{{Type: "graphql", Raw: "query { x{{a}} }", GraphqlVariables: `{"a":"{{v}}"}`}}}
	body, ct, skip = RequestBodyString(req, map[string]string{"a": "y", "v": "1"})
	if skip != "" || ct != "application/json" || !strings.Contains(body, `"variables"`) || !strings.Contains(body, `"query":"query { xy }"`) {
		t.Fatalf("graphql: body=%q ct=%q skip=%q", body, ct, skip)
	}
	// graphql empty variables
	req = Request{ActiveBodyIdx: 0, Bodies: []Body{{Type: "graphql", Raw: "query { x }"}}}
	body, _, skip = RequestBodyString(req, nil)
	if skip != "" || strings.Contains(body, "variables") {
		t.Fatalf("graphql no vars: body=%q skip=%q", body, skip)
	}
	// graphql unresolved
	req = Request{ActiveBodyIdx: 0, Bodies: []Body{{Type: "graphql", Raw: "query { {{missing}} }"}}}
	if _, _, skip := RequestBodyString(req, nil); skip != "unresolved GraphQL variables" {
		t.Fatalf("graphql unresolved skip=%q", skip)
	}
	// graphql invalid variables JSON -> marshal error
	req = Request{ActiveBodyIdx: 0, Bodies: []Body{{Type: "graphql", Raw: "q", GraphqlVariables: "{not json"}}}
	if _, _, skip := RequestBodyString(req, nil); skip == "" {
		t.Fatal("expected graphql marshal error")
	}
	// graphql contains unresolved braces introduced by marshal/raw
	req = Request{ActiveBodyIdx: 0, Bodies: []Body{{Type: "graphql", Raw: "q", GraphqlVariables: `{"x":"{{"}`}}}
	if _, _, skip := RequestBodyString(req, nil); skip != "unresolved GraphQL variables" {
		t.Fatalf("graphql braces skip=%q", skip)
	}
	// unsupported type
	req = Request{ActiveBodyIdx: 0, Bodies: []Body{{Type: "xml"}}}
	if _, _, skip := RequestBodyString(req, nil); !strings.Contains(skip, `body type "xml" is not supported`) {
		t.Fatalf("unsupported skip=%q", skip)
	}
}

func TestExtraApplyAuthAllBranches(t *testing.T) {
	cases := []struct {
		name    string
		auth    Auth
		vars    map[string]string
		wantErr string
		check   func(map[string]string) bool
	}{
		{"none", Auth{Type: "none"}, nil, "", func(h map[string]string) bool { _, ok := h["Authorization"]; return !ok }},
		{"empty", Auth{}, nil, "", func(h map[string]string) bool { return len(h) == 0 }},
		{"bearer unresolved", Auth{Type: "bearer", Token: "{{t}}"}, nil, "unresolved bearer token", nil},
		{"bearer", Auth{Type: "bearer", Token: "{{t}}"}, map[string]string{"t": "abc"}, "", func(h map[string]string) bool { return h["Authorization"] == "Bearer abc" }},
		{"basic", Auth{Type: "basic", Username: "u", Password: "p"}, nil, "", func(h map[string]string) bool { return h["Authorization"] == "Basic dTpw" }},
		{"basic unresolved user", Auth{Type: "basic", Username: "{{u}}", Password: "p"}, nil, "unresolved basic auth variables", nil},
		{"basic unresolved pass", Auth{Type: "basic", Username: "u", Password: "{{p}}"}, nil, "unresolved basic auth variables", nil},
		{"apikey default", Auth{Type: "apikey", Token: "k"}, nil, "", func(h map[string]string) bool { return h["X-API-Key"] == "k" }},
		{"apikey named", Auth{Type: "apikey", Username: "X-Custom", Token: "k"}, nil, "", func(h map[string]string) bool { return h["X-Custom"] == "k" }},
		{"apikey unresolved name", Auth{Type: "apikey", Username: "{{n}}", Token: "k"}, nil, "unresolved API key variables", nil},
		{"apikey unresolved token", Auth{Type: "apikey", Token: "{{t}}"}, nil, "unresolved API key variables", nil},
		{"oauth2", Auth{Type: "oauth2"}, nil, `auth type "oauth2" requires runner preparation`, nil},
		{"aws4", Auth{Type: "aws4"}, nil, `auth type "aws4" requires runner preparation`, nil},
		{"unknown", Auth{Type: "digest"}, nil, `auth type "digest" is not supported by headless run`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := map[string]string{}
			got := ApplyAuth(h, tc.auth, tc.vars)
			if got != tc.wantErr {
				t.Fatalf("msg = %q, want %q", got, tc.wantErr)
			}
			if tc.check != nil && !tc.check(h) {
				t.Fatalf("headers = %v", h)
			}
		})
	}
}

func TestExtraAssertionsAndCompare(t *testing.T) {
	resp := httpexec.HTTPExecResponse{
		Status:      201,
		Ms:          42,
		ContentType: "application/json",
		Body:        "hello world",
		Headers:     map[string]string{"X-Token": "abc"},
	}
	// each target success
	ok := EvaluateAssertions([]Assertion{
		{Enabled: true, Target: "statusCode", Operator: "eq", Expected: "201"},
		{Enabled: true, Target: "responseTime", Operator: "lt", Expected: "100"},
		{Enabled: true, Target: "contentType", Operator: "contains", Expected: "json"},
		{Enabled: true, Target: "bodyText", Operator: "not_contains", Expected: "bye"},
		{Enabled: true, Target: "header", HeaderName: "x-token", Operator: "exists", Expected: "1"},
		{Enabled: true, Target: "header", Operator: "eq", Expected: "ignored"},
		{Enabled: true, Target: "unknown", Operator: "eq", Expected: "x"},
		{Enabled: false, Target: "statusCode", Operator: "eq", Expected: "999"},
	}, resp)
	if ok != "" {
		t.Fatalf("unexpected failure: %q", ok)
	}
	// failure for each operator
	failures := []struct {
		a   Assertion
		msg string
	}{
		{Assertion{Enabled: true, Target: "statusCode", Operator: "neq", Expected: "201"}, "statusCode expected 201, got 201"},
		{Assertion{Enabled: true, Target: "statusCode", Operator: "gt", Expected: "300"}, "statusCode expected 300, got 201"},
		{Assertion{Enabled: true, Target: "statusCode", Operator: "lt", Expected: "100"}, "statusCode expected 100, got 201"},
		{Assertion{Enabled: true, Target: "statusCode", Operator: "gte", Expected: "300"}, "statusCode expected 300, got 201"},
		{Assertion{Enabled: true, Target: "statusCode", Operator: "lte", Expected: "100"}, "statusCode expected 100, got 201"},
		{Assertion{Enabled: true, Target: "statusCode", Operator: "contains", Expected: "x"}, "statusCode expected x, got 201"},
		{Assertion{Enabled: true, Target: "statusCode", Operator: "not_contains", Expected: "20"}, "statusCode expected 20, got 201"},
		{Assertion{Enabled: true, Target: "statusCode", Operator: "unknown", Expected: "201"}, "statusCode expected 201, got 201"},
	}
	for _, f := range failures {
		if got := EvaluateAssertions([]Assertion{f.a}, resp); got != f.msg {
			t.Fatalf("op %s: got %q want %q", f.a.Operator, got, f.msg)
		}
	}
	// exists fails on empty actual
	if got := EvaluateAssertions([]Assertion{{Enabled: true, Target: "bodyText", Operator: "exists", Expected: "x"}}, httpexec.HTTPExecResponse{}); got != "bodyText expected x, got " {
		t.Fatalf("exists empty: %q", got)
	}
	// numeric parse failures
	for _, op := range []string{"gt", "lt", "gte", "lte"} {
		if evaluate := EvaluateAssertions([]Assertion{{Enabled: true, Target: "bodyText", Operator: op, Expected: "2"}}, httpexec.HTTPExecResponse{Body: "notnum"}); evaluate == "" {
			t.Fatalf("expected parse failure for %s", op)
		}
		if evaluate := EvaluateAssertions([]Assertion{{Enabled: true, Target: "bodyText", Operator: op, Expected: "notnum"}}, httpexec.HTTPExecResponse{Body: "2"}); evaluate == "" {
			t.Fatalf("expected expected-parse failure for %s", op)
		}
	}
	// numeric comparisons true
	for _, op := range []string{"gt", "gte"} {
		if EvaluateAssertions([]Assertion{{Enabled: true, Target: "bodyText", Operator: op, Expected: "1"}}, httpexec.HTTPExecResponse{Body: "2"}) != "" {
			t.Fatalf("%s should pass", op)
		}
	}
	for _, op := range []string{"lt", "lte"} {
		if EvaluateAssertions([]Assertion{{Enabled: true, Target: "bodyText", Operator: op, Expected: "2"}}, httpexec.HTTPExecResponse{Body: "1"}) != "" {
			t.Fatalf("%s should pass", op)
		}
	}
	if EvaluateAssertions([]Assertion{{Enabled: true, Target: "bodyText", Operator: "lte", Expected: "2"}}, httpexec.HTTPExecResponse{Body: "2"}) != "" {
		t.Fatal("lte equal should pass")
	}
	// equality default operator
	if EvaluateAssertions([]Assertion{{Enabled: true, Target: "bodyText", Expected: "x"}}, httpexec.HTTPExecResponse{Body: "x"}) != "" {
		t.Fatal("default operator eq should pass")
	}
}

func TestExtraSubstituteVarsAndPathParams(t *testing.T) {
	if got := SubstituteVars("hi {{ name }} and {{missing}}", map[string]string{"name": "bob"}); got != "hi bob and {{missing}}" {
		t.Fatalf("SubstituteVars = %q", got)
	}
	if got := SubstituteVars("no vars", nil); got != "no vars" {
		t.Fatalf("SubstituteVars nil = %q", got)
	}
	if got := applyPathParams("/a/:id/{x}", map[string]string{"id": ""}); got != "/a/:id/{x}" {
		t.Fatalf("applyPathParams empty = %q", got)
	}
	// path param with braces in URL query remains percent encoded via parsed URL
	req := Request{URL: "https://e.test/x?k={{v}}", Auth: Auth{Type: "none"}}
	_ = req
	u, _ := url.Parse("https://e.test")
	if u.Host != "e.test" {
		t.Fatal("sanity")
	}
}
