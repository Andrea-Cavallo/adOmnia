package mock

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtraRecordRequestSuccessAndError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Custom") != "v" {
			t.Errorf("missing custom header")
		}
		if r.Header.Get("User-Agent") != "adOmnia/record" {
			t.Errorf("unexpected user agent %q", r.Header.Get("User-Agent"))
		}
		w.Header().Set("X-Resp", "ok")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	}))
	defer srv.Close()

	resp, err := recordRequest(srv.URL+"/items?x=1", "post", map[string]string{"X-Custom": "v"}, "body")
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != http.StatusCreated || resp.Body != "created" || resp.Headers["X-Resp"] != "ok" {
		t.Fatalf("resp = %+v", resp)
	}
	if resp.ID == "" || !resp.IsActive || !strings.Contains(resp.Name, "created") && !strings.Contains(resp.Name, "201") {
		t.Fatalf("name/id wrong: %+v", resp)
	}
	if !strings.HasPrefix(resp.Name, "post POST") && !strings.HasPrefix(resp.Name, "post ") {
		t.Fatalf("unexpected name %q", resp.Name)
	}
	// custom User-Agent preserved
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "mine" {
			t.Errorf("custom UA overwritten: %q", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv2.Close()
	if _, err := recordRequest(srv2.URL, "GET", map[string]string{"User-Agent": "mine"}, ""); err != nil {
		t.Fatal(err)
	}
	// invalid URL
	if _, err := recordRequest("://bad", "GET", nil, ""); err == nil || !strings.Contains(err.Error(), "create request") {
		t.Fatalf("invalid url err = %v", err)
	}
	// connection refused
	srv3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url3 := srv3.URL
	srv3.Close()
	if _, err := recordRequest(url3, "GET", nil, ""); err == nil || !strings.Contains(err.Error(), "request failed") {
		t.Fatalf("closed server err = %v", err)
	}
}

func TestExtraTruncateAndExtractPath(t *testing.T) {
	if got := truncateURL("short", 60); got != "short" {
		t.Fatalf("short = %q", got)
	}
	if got := truncateURL("abcdefghijklmnopqrstuvwxyz", 10); got != "abcdefg..." {
		t.Fatalf("truncated = %q", got)
	}
	cases := map[string]string{
		"https://example.test/a/b?x=1": "/a/b?x=1",
		"http://example.test":          "/",
		"http://example.test/":         "/",
		"/already/path":                "/already/path",
		"custom":                       "custom",
	}
	for in, want := range cases {
		if got := extractPath(in); got != want {
			t.Fatalf("extractPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExtraRecordReplayHandler(t *testing.T) {
	// preserve global state
	mockCfgMu.Lock()
	oldEndpoints := append([]mockEndpoint(nil), mockCfg.Endpoints...)
	mockCfg.Endpoints = nil
	mockCfgMu.Unlock()
	oldPersist := persistConfig
	persistCalls := 0
	SetPersistConfig(func(b []byte) error { persistCalls++; return nil })
	defer func() {
		mockCfgMu.Lock()
		mockCfg.Endpoints = oldEndpoints
		mockCfgMu.Unlock()
		persistConfig = oldPersist
	}()

	// non-POST
	rec := httptest.NewRecorder()
	recordReplayHandler(rec, httptest.NewRequest(http.MethodGet, "/mock/record", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d", rec.Code)
	}
	// invalid JSON
	rec = httptest.NewRecorder()
	recordReplayHandler(rec, httptest.NewRequest(http.MethodPost, "/mock/record", strings.NewReader("{")))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid json") {
		t.Fatalf("bad json: %d %s", rec.Code, rec.Body.String())
	}
	// missing url
	rec = httptest.NewRecorder()
	recordReplayHandler(rec, httptest.NewRequest(http.MethodPost, "/mock/record", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "url required") {
		t.Fatalf("url required: %d %s", rec.Code, rec.Body.String())
	}
	// upstream failure
	deadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := deadSrv.URL
	deadSrv.Close()
	reqBody, _ := json.Marshal(map[string]any{"url": deadURL})
	rec = httptest.NewRecorder()
	recordReplayHandler(rec, httptest.NewRequest(http.MethodPost, "/mock/record", strings.NewReader(string(reqBody))))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "record failed") {
		t.Fatalf("record failed: %d %s", rec.Code, rec.Body.String())
	}
	// success with defaults (method GET, path extracted from URL)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("default method not GET: %s", r.Method)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("upstream-body"))
	}))
	defer upstream.Close()
	reqBody, _ = json.Marshal(map[string]any{"url": upstream.URL + "/api/things?q=1"})
	rec = httptest.NewRecorder()
	recordReplayHandler(rec, httptest.NewRequest(http.MethodPost, "/mock/record", strings.NewReader(string(reqBody))))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("record success: %d %s", rec.Code, rec.Body.String())
	}
	if persistCalls != 1 {
		t.Fatalf("persist calls = %d", persistCalls)
	}
	mockCfgMu.Lock()
	if len(mockCfg.Endpoints) != 1 {
		t.Fatalf("endpoint not appended: %d", len(mockCfg.Endpoints))
	}
	ep := mockCfg.Endpoints[0]
	mockCfgMu.Unlock()
	if ep.Path != "/api/things?q=1" || ep.Method != "GET" || len(ep.Responses) != 1 || ep.Responses[0].Body != "upstream-body" {
		t.Fatalf("endpoint = %+v", ep)
	}
	// success with explicit mockPath/mockMethod/body
	var sawBody string
	upstream2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 128)
		n, _ := r.Body.Read(buf)
		sawBody = string(buf[:n])
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream2.Close()
	reqBody, _ = json.Marshal(map[string]any{
		"url": upstream2.URL + "/raw", "method": "POST", "body": "hello",
		"mockPath": "/custom", "mockMethod": "PUT",
	})
	rec = httptest.NewRecorder()
	recordReplayHandler(rec, httptest.NewRequest(http.MethodPost, "/mock/record", strings.NewReader(string(reqBody))))
	if rec.Code != http.StatusOK {
		t.Fatalf("record custom: %d %s", rec.Code, rec.Body.String())
	}
	if sawBody != "hello" {
		t.Fatalf("upstream body = %q", sawBody)
	}
	mockCfgMu.Lock()
	if len(mockCfg.Endpoints) != 2 || mockCfg.Endpoints[1].Path != "/custom" || mockCfg.Endpoints[1].Method != "PUT" {
		t.Fatalf("custom endpoint wrong: %+v", mockCfg.Endpoints)
	}
	mockCfgMu.Unlock()

	// nil persistConfig path (should not panic)
	persistConfig = nil
	rec = httptest.NewRecorder()
	recordReplayHandler(rec, httptest.NewRequest(http.MethodPost, "/mock/record", strings.NewReader(`{"url":"`+upstream.URL+`/x","mockPath":"/x"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("nil persist: %d %s", rec.Code, rec.Body.String())
	}
}
