package mock

import (
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useMockConfig installs cfg as the live mock configuration with an empty hit log
// and restores the previous state when the test ends.
func useMockConfig(t *testing.T, cfg mockServerConfig) {
	t.Helper()
	mockCfgMu.Lock()
	prev := mockCfg
	mockCfg = cfg
	mockCfgMu.Unlock()
	mockHitsMu.Lock()
	prevHits := mockHits
	mockHits = nil
	mockHitsMu.Unlock()
	t.Cleanup(func() {
		mockCfgMu.Lock()
		mockCfg = prev
		mockCfgMu.Unlock()
		mockHitsMu.Lock()
		mockHits = prevHits
		mockHitsMu.Unlock()
	})
}

func serveMock(r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mockRequestHandler(rec, r)
	return rec
}

func lastHit(t *testing.T) mockHitEntry {
	t.Helper()
	mockHitsMu.Lock()
	defer mockHitsMu.Unlock()
	if len(mockHits) == 0 {
		t.Fatal("no hit recorded")
	}
	return mockHits[len(mockHits)-1]
}

func TestMockRequestHandlerRouting(t *testing.T) {
	useMockConfig(t, mockServerConfig{
		Endpoints: []mockEndpoint{
			{ID: "users", Path: "/users/:id", Method: "GET", Responses: []mockResponse{
				{ID: "r1", Name: "ok", Status: 0, Body: `{"id":1}`, IsActive: true},
			}},
			{ID: "text", Path: "/text", Method: "*", Responses: []mockResponse{
				{ID: "t1", Body: "plain", Headers: map[string]string{"X-Custom": "1"}, Status: 202, IsActive: true},
			}},
			{ID: "typed", Path: "/typed", Method: "GET", Responses: []mockResponse{
				{ID: "y1", Body: "{not json really", Headers: map[string]string{"Content-Type": "application/xml"}, IsActive: true},
			}},
			{ID: "inactive", Path: "/inactive", Method: "GET", Responses: []mockResponse{{ID: "i1", Body: "x"}}},
			{ID: "cond", Path: "/cond", Method: "POST", Responses: []mockResponse{
				{ID: "c1", Body: "admin", IsActive: true, Conditions: []mockCondition{{Source: "body_jsonpath", Field: "role", Operator: "eq", Value: "admin"}}},
			}},
			{ID: "slow", Path: "/slow", Method: "GET", Responses: []mockResponse{{ID: "s1", Body: "late", IsActive: true, DelayMs: 1}}},
		},
		DefaultResponseDelayMs: 1,
	})

	cases := []struct {
		name, method, path, body string
		status                   int
		respBody, contentType    string
		hitReason                string
	}{
		{"path param json", "GET", "/users/42/", "", 200, `{"id":1}`, "application/json", ""},
		{"wildcard method text", "DELETE", "/text", "", 202, "plain", "text/plain", ""},
		{"explicit content type kept", "GET", "/typed", "", 200, "{not json really", "application/xml", ""},
		{"no endpoint", "GET", "/missing", "", 404, `{"error":"no matching mock endpoint"}`, "application/json", "No endpoint matched this method and path"},
		{"method mismatch", "POST", "/users/1", "", 404, `{"error":"no matching mock endpoint"}`, "application/json", "No endpoint matched this method and path"},
		{"no active response", "GET", "/inactive", "", 404, `{"error":"no active response for endpoint"}`, "application/json", "No active response is configured"},
		{"condition miss", "POST", "/cond", `{"role":"user"}`, 404, `{"error":"no matching condition"}`, "application/json", "No response conditions matched this request"},
		{"condition hit", "POST", "/cond", `{"role":"admin"}`, 200, "admin", "text/plain", ""},
		{"endpoint delay then default delay", "GET", "/slow", "", 200, "late", "text/plain", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveMock(httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
			if rec.Code != tc.status || rec.Body.String() != tc.respBody {
				t.Fatalf("got %d %q, want %d %q", rec.Code, rec.Body.String(), tc.status, tc.respBody)
			}
			if ct := rec.Header().Get("Content-Type"); ct != tc.contentType {
				t.Errorf("content type = %q, want %q", ct, tc.contentType)
			}
			hit := lastHit(t)
			if hit.Status != tc.status || hit.Reason != tc.hitReason {
				t.Errorf("hit = %+v", hit)
			}
		})
	}
	if hit := lastHit(t); hit.EndpointID != "slow" || hit.ResponseID != "s1" || !hit.Matched {
		t.Errorf("matched hit details = %+v", hit)
	}
}

func TestMockRequestHandlerCORSAndAuth(t *testing.T) {
	useMockConfig(t, mockServerConfig{
		CorsHeadersAuto: true,
		Password:        "s3cret",
		Endpoints:       []mockEndpoint{{ID: "a", Path: "/a", Method: "GET", Responses: []mockResponse{{ID: "r", Body: "ok", IsActive: true}}}},
	})

	rec := serveMock(httptest.NewRequest(http.MethodOptions, "/a", nil))
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("preflight = %d %v", rec.Code, rec.Header())
	}
	if lastHit(t).Reason != "CORS preflight" {
		t.Errorf("preflight hit = %+v", lastHit(t))
	}

	rec = serveMock(httptest.NewRequest(http.MethodGet, "/a", nil))
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "unauthorized") {
		t.Fatalf("missing auth = %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Error("CORS headers missing on the 401")
	}

	req := httptest.NewRequest(http.MethodGet, "/a", nil)
	req.Header.Set("X-Mock-Auth", "s3cret")
	if rec := serveMock(req); rec.Code != 200 || rec.Body.String() != "ok" {
		t.Fatalf("authorized = %d %q", rec.Code, rec.Body.String())
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func TestMockRequestHandlerUnreadableBody(t *testing.T) {
	useMockConfig(t, mockServerConfig{
		Endpoints: []mockEndpoint{{ID: "a", Path: "/a", Method: "POST", Responses: []mockResponse{{ID: "r", Body: "ok", IsActive: true}}}},
	})
	rec := serveMock(httptest.NewRequest(http.MethodPost, "/a", failingReader{}))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("unreadable body = %d %q", rec.Code, rec.Body.String())
	}
	if hit := lastHit(t); hit.Reason != "Request body could not be read" || hit.EndpointID != "a" {
		t.Errorf("hit = %+v", hit)
	}
	if body, err := readAndRestoreBody(&http.Request{}); body != nil || err != nil {
		t.Errorf("nil body = %v %v", body, err)
	}
}

func TestRenderMockResponseBody(t *testing.T) {
	cases := []struct {
		name string
		resp mockResponse
		ok   func(string) bool
	}{
		{"static", mockResponse{Body: "static"}, func(s string) bool { return s == "static" }},
		{"schema mode without schema", mockResponse{GenerationMode: "schema", BodySchema: "  ", Body: "fallback"}, func(s string) bool { return s == "fallback" }},
		{"invalid schema", mockResponse{GenerationMode: "schema", BodySchema: "{", Body: "fallback"}, func(s string) bool { return s == "fallback" }},
		{"schema", mockResponse{GenerationMode: "schema", BodySchema: `{"type":"object","required":["n"],"properties":{"n":{"const":7}}}`}, func(s string) bool { return s == `{"n":7}` }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := tc.resp
			if got := renderMockResponseBody(&resp); !tc.ok(got) {
				t.Fatalf("renderMockResponseBody = %q", got)
			}
		})
	}
}

func TestPickResponseModes(t *testing.T) {
	ep := &mockEndpoint{Mode: "round_robin", Responses: []mockResponse{
		{ID: "a", IsActive: true}, {ID: "skip"}, {ID: "b", IsActive: true},
	}}
	var order []string
	for range 4 {
		order = append(order, pickResponse(ep).ID)
	}
	if strings.Join(order, ",") != "a,b,a,b" {
		t.Fatalf("round robin = %v", order)
	}

	ep.Mode = "random"
	seen := map[string]bool{}
	for range 200 {
		seen[pickResponse(ep).ID] = true
	}
	if !seen["a"] || !seen["b"] || seen["skip"] {
		t.Fatalf("random picked %v", seen)
	}

	ep.Mode = ""
	if pickResponse(ep).ID != "a" {
		t.Fatal("first_active did not pick the first active response")
	}
	if pickResponse(&mockEndpoint{Responses: []mockResponse{{ID: "off"}}}) != nil {
		t.Fatal("inactive response picked")
	}
}

func TestEvaluateConditionOperators(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/x?flag=on&empty=", nil)
	req.Header.Set("X-Tenant", "acme-eu")
	params := map[string]string{"id": "42"}
	body := []byte(`{"user":{"name":"Ada","age":36,"admin":true,"tags":["a"],"none":null}}`)

	cases := []struct {
		cond mockCondition
		want bool
	}{
		{mockCondition{Source: "query", Field: "flag", Operator: "exists"}, true},
		{mockCondition{Source: "query", Field: "empty", Operator: "exists"}, true},
		{mockCondition{Source: "query", Field: "nope", Operator: "not_exists"}, true},
		{mockCondition{Source: "header", Field: "X-Tenant", Operator: "contains", Value: "acme"}, true},
		{mockCondition{Source: "header", Field: "X-Tenant", Operator: "not_contains", Value: "us"}, true},
		{mockCondition{Source: "header", Field: "X-Missing", Operator: "not_contains", Value: "us"}, true},
		{mockCondition{Source: "header", Field: "X-Tenant", Operator: "neq", Value: "other"}, true},
		{mockCondition{Source: "header", Field: "X-Tenant", Operator: "regex", Value: "^acme-(eu|us)$"}, true},
		{mockCondition{Source: "header", Field: "X-Tenant", Operator: "regex", Value: "("}, false},
		{mockCondition{Source: "header", Field: "X-Missing", Operator: "regex", Value: "."}, false},
		{mockCondition{Source: "path_param", Field: "id", Operator: "eq", Value: "42"}, true},
		{mockCondition{Source: "body_jsonpath", Field: "$.user.name", Operator: "eq", Value: "Ada"}, false},
		{mockCondition{Source: "body_jsonpath", Field: ".user.name", Operator: "eq", Value: "Ada"}, true},
		{mockCondition{Source: "body_jsonpath", Field: "user.age", Operator: "eq", Value: "36"}, true},
		{mockCondition{Source: "body_jsonpath", Field: "user.admin", Operator: "eq", Value: "true"}, true},
		{mockCondition{Source: "body_jsonpath", Field: "user.tags", Operator: "eq", Value: `["a"]`}, true},
		{mockCondition{Source: "body_jsonpath", Field: "user.none", Operator: "exists"}, false},
		{mockCondition{Source: "body_jsonpath", Field: "user.name.first", Operator: "exists"}, false},
		{mockCondition{Source: "body_jsonpath", Field: "user.missing", Operator: "exists"}, false},
		{mockCondition{Source: "cookie", Field: "x", Operator: "not_exists"}, true},
		{mockCondition{Source: "query", Field: "flag", Operator: "bogus"}, false},
	}
	for _, tc := range cases {
		if got := evaluateCondition(req, tc.cond, params, body); got != tc.want {
			t.Errorf("evaluateCondition(%+v) = %v, want %v", tc.cond, got, tc.want)
		}
	}
	for _, bad := range [][]byte{nil, []byte("not json")} {
		if _, ok := extractJSONPath(bad, "a"); ok {
			t.Errorf("extractJSONPath(%q) matched", bad)
		}
	}
	if _, ok := extractJSONPath(body, " "); ok {
		t.Error("blank path matched")
	}
}

func TestMatchPathParams(t *testing.T) {
	cases := []struct {
		pattern, path string
		ok            bool
		params        map[string]string
	}{
		{"/users", "users/", true, map[string]string{}},
		{"/users/{id}/orders/:order", "/users/7/orders/9", true, map[string]string{"id": "7", "order": "9"}},
		{"/files/*", "/files/readme", true, map[string]string{}},
		{"/Users/:id", "/users/1", true, map[string]string{"id": "1"}},
		{"/a/b", "/a/c", false, nil},
		{"/a/b", "/a/b/c", false, nil},
		{"/static/:kind/{name}/**", "/static/img/logo/2024/x.png", true, map[string]string{"kind": "img", "name": "logo"}},
		{"/static/*/**", "/static/img", true, map[string]string{}},
		{"/static/**", "/other/x/y", false, nil},
		{"/a/:b/c/**", "/a", false, nil},
	}
	for _, tc := range cases {
		params, ok := matchPathParams(tc.pattern, tc.path)
		if ok != tc.ok {
			t.Errorf("matchPathParams(%q, %q) ok = %v", tc.pattern, tc.path, ok)
			continue
		}
		if !tc.ok {
			continue
		}
		if len(params) != len(tc.params) {
			t.Errorf("matchPathParams(%q, %q) = %v, want %v", tc.pattern, tc.path, params, tc.params)
		}
		for k, v := range tc.params {
			if params[k] != v {
				t.Errorf("matchPathParams(%q, %q)[%s] = %q, want %q", tc.pattern, tc.path, k, params[k], v)
			}
		}
	}
	params := map[string]string{}
	collectPathParams(params, []string{"", ":a", ":b"}, []string{"", "1"})
	if params["a"] != "1" || len(params) != 1 {
		t.Errorf("collectPathParams with a short request = %v", params)
	}
	if normalizePath("") != "/" || normalizePath("x/") != "/x" {
		t.Error("normalizePath")
	}
}

func TestMockHitsHandlerAndFileLog(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AppData", dir)         // Windows
	t.Setenv("XDG_CONFIG_HOME", dir) // Linux
	t.Setenv("HOME", dir)            // macOS (Library/Application Support)
	useMockConfig(t, mockServerConfig{LogHitsToFile: true})

	serveMock(httptest.NewRequest(http.MethodGet, "/nothing", nil))

	rec := httptest.NewRecorder()
	mockHitsHandler(rec, httptest.NewRequest(http.MethodGet, "/mock/hits", nil))
	var hits []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &hits); err != nil || len(hits) != 1 || hits[0]["path"] != "/nothing" {
		t.Fatalf("hits = %s (%v)", rec.Body.String(), err)
	}

	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(configDir, "adomnia", "mock-hits.jsonl"))
	if err != nil {
		t.Fatalf("hit log file: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], `"path":"/nothing"`) {
		t.Fatalf("hit log = %q", data)
	}
}

func TestMockHitLogKeepsLast500(t *testing.T) {
	useMockConfig(t, mockServerConfig{})
	for range 505 {
		recordHitDetailed("GET", "/x", false, "", 404, mockHitDetails{})
	}
	mockHitsMu.Lock()
	n := len(mockHits)
	mockHitsMu.Unlock()
	if n != 500 {
		t.Fatalf("hit log length = %d", n)
	}
	running, port := Running()
	mockSrvMu.Lock()
	wantRunning, wantPort := mockSrv != nil, mockSrvPort
	mockSrvMu.Unlock()
	if running != wantRunning || port != wantPort {
		t.Fatalf("Running() = %v %d, want %v %d", running, port, wantRunning, wantPort)
	}
}

func TestMockPreviewSchemaHandler(t *testing.T) {
	cases := []struct {
		name, method, body string
		status             int
		check              func(string) bool
	}{
		{"ok", http.MethodPost, `{"schema":"{\"type\":\"array\",\"minItems\":3,\"maxItems\":3,\"items\":{\"type\":\"integer\",\"minimum\":5,\"maximum\":5}}"}`, 200, func(s string) bool { return s == "[5,5,5]" }},
		{"bad request json", http.MethodPost, `{`, 400, nil},
		{"bad schema json", http.MethodPost, `{"schema":"{"}`, 400, nil},
		{"wrong method", http.MethodGet, ``, 405, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			mockPreviewSchemaHandler(rec, httptest.NewRequest(tc.method, "/mock/preview-schema", strings.NewReader(tc.body)))
			if rec.Code != tc.status {
				t.Fatalf("status = %d %q", rec.Code, rec.Body.String())
			}
			if tc.check != nil && !tc.check(rec.Body.String()) {
				t.Fatalf("body = %q", rec.Body.String())
			}
		})
	}
}

func TestSetPersistConfig(t *testing.T) {
	called := false
	SetPersistConfig(func([]byte) error { called = true; return nil })
	t.Cleanup(func() { SetPersistConfig(nil) })
	if persistConfig == nil {
		t.Fatal("persist function not installed")
	}
	_ = persistConfig(nil)
	if !called {
		t.Fatal("installed persist function not used")
	}
}

func TestRecordedResponsesRequireAuthEvenWithoutPassword(t *testing.T) {
	// A recorded response replays real API traffic, which can hold sensitive data:
	// with no password set it must not be served to anonymous callers.
	useMockConfig(t, mockServerConfig{
		Endpoints: []mockEndpoint{
			{ID: "rec-1", Path: "/api/me", Method: "GET", Responses: []mockResponse{
				{ID: "rec-1720000000", Name: "recorded", Status: 200, Body: `{"token":"real-secret"}`, IsActive: true},
			}},
		},
	})
	rec := serveMock(httptest.NewRequest(http.MethodGet, "/api/me", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("recorded response without password = %d, want 401", rec.Code)
	}

	// Once a password is set, the recorded response is served to authenticated callers only.
	useMockConfig(t, mockServerConfig{
		Password: "pw",
		Endpoints: []mockEndpoint{
			{ID: "rec-1", Path: "/api/me", Method: "GET", Responses: []mockResponse{
				{ID: "rec-1720000000", Name: "recorded", Status: 200, Body: `{"token":"real-secret"}`, IsActive: true},
			}},
		},
	})
	anon := serveMock(httptest.NewRequest(http.MethodGet, "/api/me", nil))
	if anon.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous request = %d, want 401", anon.Code)
	}
	auth := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	auth.Header.Set("X-Mock-Auth", "pw")
	ok := serveMock(auth)
	if ok.Code != http.StatusOK || !strings.Contains(ok.Body.String(), "real-secret") {
		t.Fatalf("authenticated request = %d %q", ok.Code, ok.Body.String())
	}

	// Hand-written (not recorded) endpoints keep working without a password.
	useMockConfig(t, mockServerConfig{
		Endpoints: []mockEndpoint{
			{ID: "users", Path: "/users", Method: "GET", Responses: []mockResponse{
				{ID: "r1", Status: 200, Body: `{"id":1}`, IsActive: true},
			}},
		},
	})
	plain := serveMock(httptest.NewRequest(http.MethodGet, "/users", nil))
	if plain.Code != http.StatusOK {
		t.Fatalf("hand-written endpoint without password = %d, want 200", plain.Code)
	}
}
