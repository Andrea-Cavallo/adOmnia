package proxy

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func seedTraffic(t *testing.T) {
	t.Helper()
	recordEntry("http://a.test/1", "GET", map[string]string{"Host": "a.test", "Accept": "*/*"}, "", 200,
		map[string]string{"content-type": "application/json"}, `{"ok":true}`, 5*time.Millisecond, "", false,
		&requestTiming{DNSLookup: 1, TCPConnection: 2, TLSHandshake: 3, RequestSent: 4, Waiting: 5, ResponseRecv: 6})
	recordEntry("http://a.test/2", "POST", map[string]string{"Content-Type": "text/plain", "Connection": "close"}, "it's", 201,
		nil, "created", 7*time.Millisecond, "", true)
}

func TestExportFormats(t *testing.T) {
	resetProxyState(t)
	seedTraffic(t)

	out := decode(t, call(t, http.MethodPost, "/proxy/export", map[string]any{}))
	if data := out["data"].([]any); len(data) != 2 {
		t.Fatalf("json export = %v", out)
	}

	out = decode(t, call(t, http.MethodPost, "/proxy/export", map[string]any{"format": "curl", "ids": []string{"t-2"}}))
	cmds := out["data"].([]any)
	if len(cmds) != 1 {
		t.Fatalf("curl export = %v", cmds)
	}
	want := `curl -X POST -H 'Content-Type: text/plain' -d 'it'\''s' 'http://a.test/2'`
	if cmds[0] != want {
		t.Fatalf("curl = %q\nwant %q", cmds[0], want)
	}
	getCmd := buildCurlCommands(trafficSnapshot()[:1])[0]
	if getCmd != `curl -H 'Accept: */*' 'http://a.test/1'` {
		t.Fatalf("GET curl = %q", getCmd)
	}

	out = decode(t, call(t, http.MethodPost, "/proxy/export", map[string]any{"format": "har"}))
	entries := out["data"].(map[string]any)["log"].(map[string]any)["entries"].([]any)
	first := entries[0].(map[string]any)
	timings := first["timings"].(map[string]any)
	if timings["connect"] != float64(5) || timings["ssl"] != float64(3) || timings["dns"] != float64(1) {
		t.Errorf("HAR timings with trace = %v", timings)
	}
	if mime := first["response"].(map[string]any)["content"].(map[string]any)["mimeType"]; mime != "application/json" {
		t.Errorf("HAR mime type (case-insensitive header) = %v", mime)
	}
	second := entries[1].(map[string]any)
	if second["timings"].(map[string]any)["dns"] != float64(-1) || second["response"].(map[string]any)["statusText"] != "Created" {
		t.Errorf("HAR entry without trace = %v", second)
	}

	if rec := call(t, http.MethodPost, "/proxy/export", map[string]any{"format": "xml"}); rec.Code != http.StatusBadRequest {
		t.Errorf("unsupported format = %d", rec.Code)
	}
	if rec := call(t, http.MethodPost, "/proxy/export", "{"); rec.Code != http.StatusBadRequest {
		t.Errorf("bad json = %d", rec.Code)
	}
	if rec := call(t, http.MethodGet, "/proxy/export", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET export = %d", rec.Code)
	}
}

func TestRecordEntryLimits(t *testing.T) {
	resetProxyState(t)
	proxySettings = proxySettingsState{} // zero limits fall back to the defaults
	recordEntry("u", "GET", map[string]string{"X-Api-Key": "k", "Cookie": "c", "Accept": "a"}, strings.Repeat("r", 40*1024), 200,
		map[string]string{"Set-Cookie": "s"}, strings.Repeat("b", 70*1024), time.Millisecond, "", false)
	e := lastEntry(t)
	if !strings.HasSuffix(e.ReqBody, "…[truncated]") || len(e.ReqBody) != 32*1024+len("…[truncated]") {
		t.Errorf("request body length %d", len(e.ReqBody))
	}
	if len(e.RespBody) != 64*1024+len("…[truncated]") {
		t.Errorf("response body length %d", len(e.RespBody))
	}
	if e.ReqHeaders["X-Api-Key"] != "***redacted***" || e.ReqHeaders["Cookie"] != "***redacted***" || e.ReqHeaders["Accept"] != "a" || e.RespHeaders["Set-Cookie"] != "***redacted***" {
		t.Errorf("masking = %v %v", e.ReqHeaders, e.RespHeaders)
	}
	if truncateBody("short", 10) != "short" {
		t.Error("short body truncated")
	}
}

func TestMatchesGlob(t *testing.T) {
	cases := []struct {
		url, pattern string
		want         bool
	}{
		{"http://a.test/x", "", false},
		{"http://a.test/users/1", "/users", true},
		{"http://a.test/users/1", "/orders", false},
		{"http://a.test/v1/users/1", "http://a.test/*/users/*", true},
		{"http://a.test/v1/orders/1", "http://a.test/*/users/*", false},
		{"anything", "*", true},
	}
	for _, tc := range cases {
		if got := matchesGlob(tc.url, tc.pattern); got != tc.want {
			t.Errorf("matchesGlob(%q, %q) = %v", tc.url, tc.pattern, got)
		}
	}
	if !matchesAnyPattern("http://x/y", []string{"nope", "/y"}) || matchesAnyPattern("http://x/y", nil) {
		t.Error("matchesAnyPattern")
	}
	if (&forwardError{message: "m"}).Error() != "m" {
		t.Error("forwardError.Error")
	}
}

func TestMapAndThrottleHandlers(t *testing.T) {
	resetProxyState(t)
	type endpoint struct {
		path  string
		body  any
		check func(t *testing.T, get map[string]any)
	}
	endpoints := []endpoint{
		{"/proxy/map/local", map[string]any{"rules": []map[string]string{{"pattern": "/a", "filePath": "f"}}}, func(t *testing.T, got map[string]any) {
			if rules := got["rules"].([]any); len(rules) != 1 || rules[0].(map[string]any)["filePath"] != "f" {
				t.Errorf("local rules = %v", got)
			}
		}},
		{"/proxy/map/remote", map[string]any{"rules": []map[string]string{{"pattern": "/a", "replacement": "/b"}}}, func(t *testing.T, got map[string]any) {
			if rules := got["rules"].([]any); len(rules) != 1 || rules[0].(map[string]any)["replacement"] != "/b" {
				t.Errorf("remote rules = %v", got)
			}
		}},
		{"/proxy/throttle", map[string]any{"latencyMs": 15, "bandwidthKbps": 64}, func(t *testing.T, got map[string]any) {
			cfg := got["config"].(map[string]any)
			if cfg["latencyMs"] != float64(15) || cfg["bandwidthKbps"] != float64(64) {
				t.Errorf("throttle = %v", got)
			}
		}},
	}
	for _, ep := range endpoints {
		t.Run(ep.path, func(t *testing.T) {
			if ep.path != "/proxy/throttle" {
				if got := decode(t, call(t, http.MethodGet, ep.path, nil)); len(got["rules"].([]any)) != 0 {
					t.Fatalf("initial rules = %v", got)
				}
			}
			if rec := call(t, http.MethodPost, ep.path, ep.body); rec.Code != 200 {
				t.Fatalf("POST = %d", rec.Code)
			}
			ep.check(t, decode(t, call(t, http.MethodGet, ep.path, nil)))
			if rec := call(t, http.MethodPost, ep.path, "{"); rec.Code != http.StatusBadRequest {
				t.Errorf("bad json = %d", rec.Code)
			}
			if rec := call(t, http.MethodDelete, ep.path, nil); rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("DELETE = %d", rec.Code)
			}
		})
	}
}

func TestRepeatHandler(t *testing.T) {
	resetProxyState(t)
	up := echoUpstream(t)
	recordEntry(up.URL+"/again", "POST", map[string]string{"X-Test": "r", "Host": "ignored"}, "body", 200, nil, "", 0, "", false)
	recordEntry("http://127.0.0.1:1/down", "GET", nil, "", 0, nil, "", 0, "", false)
	recordEntry("http://x/", "BAD METHOD", nil, "", 0, nil, "", 0, "", false)

	out := decode(t, call(t, http.MethodPost, "/proxy/repeat", map[string]any{"id": "t-1"}))
	if out["status"] != float64(200) || out["body"] != "POST /again body x-test=r" || out["originalId"] != "t-1" {
		t.Fatalf("repeat = %v", out)
	}
	if e := lastEntry(t); e.URL != up.URL+"/again" || e.ID != "t-4" {
		t.Errorf("repeat not recorded: %+v", e)
	}

	cases := []struct {
		name   string
		method string
		body   any
		status int
	}{
		{"wrong method", http.MethodGet, nil, http.StatusMethodNotAllowed},
		{"bad json", http.MethodPost, "{", http.StatusBadRequest},
		{"missing id", http.MethodPost, map[string]any{}, http.StatusBadRequest},
		{"unknown id", http.MethodPost, map[string]any{"id": "t-99"}, http.StatusNotFound},
		{"upstream down", http.MethodPost, map[string]any{"id": "t-2"}, http.StatusBadGateway},
		{"invalid method", http.MethodPost, map[string]any{"id": "t-3"}, http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec := call(t, tc.method, "/proxy/repeat", tc.body); rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
		})
	}
}

func TestProxyRules(t *testing.T) {
	resetProxyState(t)
	var persisted []byte
	Configure(t.TempDir(), func(data []byte) error { persisted = data; return nil })

	rules := []ProxyRule{
		{ID: "net", Type: "block", Target: "10.0.0.0/8", Enabled: true},
		{ID: "host", Type: "allow", Target: "10.1.0.0/16", Enabled: true},
		{ID: "re", Type: "intercept", Target: "/^api\\./", Enabled: true},
		{ID: "badre", Type: "block", Target: "/([/", Enabled: true},
		{ID: "wild", Type: "allow", Target: "*.corp.test", Enabled: true},
		{ID: "exact", Type: "block", Target: "evil.test", Enabled: true},
		{ID: "off", Type: "intercept", Target: "off.test", Enabled: false},
		{ID: "dup", Type: "intercept", Target: "/^api\\./", Enabled: true},
	}
	rec := call(t, http.MethodPut, "/proxy/rules", map[string]any{"action": "set", "rules": rules})
	if rec.Code != 200 || decode(t, rec)["count"] != float64(len(rules)) {
		t.Fatalf("set rules = %d %s", rec.Code, rec.Body.String())
	}
	var saved []ProxyRule
	if err := json.Unmarshal(persisted, &saved); err != nil || len(saved) != len(rules) {
		t.Fatalf("rules not persisted: %v %v", saved, err)
	}
	if strings.Join(breakpoints, ",") != "/^api\\./" {
		t.Errorf("intercept rules -> breakpoints = %v", breakpoints)
	}

	test := func(target string) map[string]any {
		return decode(t, call(t, http.MethodGet, "/proxy/rules/test?target="+target, nil))
	}
	cases := []struct {
		target                  string
		ip, domain, re          bool
		ipRule, domRule, reRule string
	}{
		{"10.1.2.3", true, false, false, "allow", "", ""},
		{"10.9.9.9", true, false, false, "block", "", ""},
		{"192.168.1.1", false, false, false, "", "", ""},
		{"api.example", false, false, true, "", "", "intercept"},
		{"svc.corp.test", false, true, false, "", "allow", ""},
		{"corp.test", false, true, false, "", "allow", ""},
		{"evil.test", false, true, false, "", "block", ""},
		{"off.test", false, false, false, "", "", ""},
	}
	for _, tc := range cases {
		got := test(tc.target)
		if got["ipMatch"] != tc.ip || got["domainMatch"] != tc.domain || got["regexMatch"] != tc.re ||
			got["ipRule"] != tc.ipRule || got["domainRule"] != tc.domRule || got["regexRule"] != tc.reRule {
			t.Errorf("test(%s) = %v", tc.target, got)
		}
	}
	if rec := call(t, http.MethodGet, "/proxy/rules/test", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("test without target = %d", rec.Code)
	}

	if rec := call(t, http.MethodPost, "/proxy/rules", nil); decode(t, rec)["count"] != float64(len(rules)) {
		t.Errorf("POST to /proxy/rules must read: %s", rec.Body.String())
	}
	call(t, http.MethodPut, "/proxy/rules", map[string]any{"action": "delete", "id": "net"})
	if got := decode(t, call(t, http.MethodGet, "/proxy/rules", nil)); got["count"] != float64(len(rules)-1) {
		t.Errorf("after delete = %v", got["count"])
	}
	if got := test("10.9.9.9"); got["ipMatch"] != false {
		t.Errorf("deleted CIDR still matches: %v", got)
	}
	call(t, http.MethodPut, "/proxy/rules", map[string]any{"rules": rules[:1]})
	if got := decode(t, call(t, http.MethodGet, "/proxy/rules", nil)); got["count"] != float64(1) {
		t.Errorf("default action replaces rules: %v", got["count"])
	}
	call(t, http.MethodPut, "/proxy/rules", map[string]any{"action": "clear"})
	if got := decode(t, call(t, http.MethodGet, "/proxy/rules", nil)); got["count"] != float64(0) {
		t.Errorf("after clear = %v", got["count"])
	}
	if rec := call(t, http.MethodPut, "/proxy/rules", "{"); rec.Code != http.StatusBadRequest {
		t.Errorf("bad json = %d", rec.Code)
	}

	r := httptest.NewRecorder()
	proxyRulesPutHandler(r, httptest.NewRequest(http.MethodGet, "/proxy/rules", nil))
	if r.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET on put handler = %d", r.Code)
	}

	proxyLogMu.Lock()
	proxyLog = []proxyMatchLog{{Target: "x", RuleType: "block", Matched: true}}
	proxyLogMu.Unlock()
	t.Cleanup(func() { proxyLogMu.Lock(); proxyLog = nil; proxyLogMu.Unlock() })
	if got := decode(t, call(t, http.MethodGet, "/proxy/rules/log", nil)); got["count"] != float64(1) {
		t.Errorf("rules log = %v", got)
	}
	if ok, _ := matchIP("not-an-ip"); ok {
		t.Error("matchIP accepted a non-IP")
	}
}
