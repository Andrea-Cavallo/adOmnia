package jsonutil

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	return mux
}

func do(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	newMux().ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return out
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, bytes.ErrTooLarge }

func TestHandlersRejectBadRequests(t *testing.T) {
	paths := []string{"/json/query", "/json/set", "/json/diff", "/json/human", "/json/stream", "/json/mimetype"}
	for _, p := range paths {
		t.Run("GET "+p, func(t *testing.T) {
			rec := do(t, http.MethodGet, p, "")
			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("status = %d, want 405", rec.Code)
			}
		})
	}
	for _, p := range []string{"/json/query", "/json/set", "/json/diff", "/json/human"} {
		t.Run("invalid body "+p, func(t *testing.T) {
			rec := do(t, http.MethodPost, p, "{not json")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
		})
	}
	for _, p := range []string{"/json/query", "/json/set", "/json/diff"} {
		t.Run("read error "+p, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, p, errReader{})
			rec := httptest.NewRecorder()
			newMux().ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
		})
	}
}

func TestQueryHandler(t *testing.T) {
	doc := `{"a":{"b":[1,2]},"s":"x","n":3,"t":true,"z":null,"o":{}}`
	tests := []struct {
		path, wantType string
		exists         bool
	}{
		{"a.b", "array", true},
		{"a", "object", true},
		{"s", "string", true},
		{"n", "number", true},
		{"t", "boolean", true},
		{"z", "null", true},
		{"missing", "null", false},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			body, _ := json.Marshal(map[string]string{"json": doc, "path": tc.path})
			rec := do(t, http.MethodPost, "/json/query", string(body))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			out := decode(t, rec)
			if out["type"] != tc.wantType || out["exists"] != tc.exists {
				t.Fatalf("got type=%v exists=%v, want %s %v", out["type"], out["exists"], tc.wantType, tc.exists)
			}
		})
	}
	if rec := do(t, http.MethodPost, "/json/query", `{"json":"{}","path":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty path status = %d", rec.Code)
	}
}

func TestSetHandler(t *testing.T) {
	rec := do(t, http.MethodPost, "/json/set", `{"json":"","path":"a.b","value":5}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	out := decode(t, rec)
	res := out["result"].(map[string]any)
	if res["a"].(map[string]any)["b"] != float64(5) {
		t.Fatalf("result = %v", res)
	}
	if rec := do(t, http.MethodPost, "/json/set", `{"json":"{}","path":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty path status = %d", rec.Code)
	}
	// An existing document is modified in place.
	out = decode(t, do(t, http.MethodPost, "/json/set", `{"json":"{\"k\":1}","path":"k","value":"v"}`))
	if out["result"].(map[string]any)["k"] != "v" {
		t.Fatalf("overwrite result = %v", out)
	}
}

func TestDiffHandler(t *testing.T) {
	rec := do(t, http.MethodPost, "/json/diff", `{"left":{"a":1},"right":{"a":1}}`)
	out := decode(t, rec)
	if out["identical"] != true || out["count"] != float64(0) {
		t.Fatalf("identical diff = %v", out)
	}
	rec = do(t, http.MethodPost, "/json/diff", `{"left":{"a":1},"right":{"a":2,"b":3}}`)
	out = decode(t, rec)
	if out["identical"] != false || out["count"] != float64(2) {
		t.Fatalf("diff = %v", out)
	}
}

func TestHumanHandler(t *testing.T) {
	tests := []struct {
		format      string
		bytes, time bool
	}{
		{"", true, true},
		{"all", true, true},
		{"bytes", true, false},
		{"time", false, true},
		{"other", false, false},
	}
	for _, tc := range tests {
		t.Run(tc.format, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{"bytes": 2048, "ms": 1500, "format": tc.format})
			out := decode(t, do(t, http.MethodPost, "/json/human", string(body)))
			_, hasB := out["bytesHuman"]
			_, hasT := out["timeHuman"]
			if hasB != tc.bytes || hasT != tc.time {
				t.Fatalf("out = %v", out)
			}
			if hasB && out["bytesHuman"] != "2.0 kB" {
				t.Fatalf("bytesHuman = %v", out["bytesHuman"])
			}
			if hasT && out["timeHuman"] != "1.5s" {
				t.Fatalf("timeHuman = %v", out["timeHuman"])
			}
		})
	}
}

func TestHumanizeTime(t *testing.T) {
	cases := map[float64]string{0.5: "<1ms", 12.34: "12.3ms", 2500: "2.5s", 90000: "1.5m"}
	for in, want := range cases {
		if got := humanizeTime(in); got != want {
			t.Errorf("humanizeTime(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestTruncateValue(t *testing.T) {
	if got := truncateValue("abc", 5); got != "abc" {
		t.Fatalf("got %q", got)
	}
	if got := truncateValue("abcdef", 3); got != "abc..." {
		t.Fatalf("got %q", got)
	}
}

func TestStreamHandler(t *testing.T) {
	// The root value is always the first structure reported.
	out := decode(t, do(t, http.MethodPost, "/json/stream", `{"a":[1,"x"],"b":null}`))
	structures := out["structures"].([]any)
	if len(structures) == 0 || structures[0].(map[string]any)["type"] != "object" {
		t.Fatalf("structures = %v", out)
	}
	out = decode(t, do(t, http.MethodPost, "/json/stream", `{"a":`))
	if out["valid"] != false || out["count"] != float64(0) {
		t.Fatalf("invalid stream = %v", out)
	}
}

func TestMimeDetectHandler(t *testing.T) {
	if rec := do(t, http.MethodPost, "/json/mimetype", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty status = %d", rec.Code)
	}
	tests := []struct {
		body, flag string
	}{
		{`{"a":1}`, "isJSON"},
		{`<?xml version="1.0"?><a/>`, "isXML"},
		{`<!DOCTYPE html><html><body></body></html>`, "isHTML"},
		{"plain text here", "isText"},
		{"\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR", "isImage"},
	}
	for _, tc := range tests {
		t.Run(tc.flag, func(t *testing.T) {
			out := decode(t, do(t, http.MethodPost, "/json/mimetype", tc.body))
			if out[tc.flag] != true {
				t.Fatalf("%s not set: %v", tc.flag, out)
			}
		})
	}
	out := decode(t, do(t, http.MethodPost, "/json/mimetype", "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	if out["isBinary"] != true {
		t.Fatalf("png not binary: %v", out)
	}
}

func TestDeterministicMarshal(t *testing.T) {
	m := map[string]int{"z": 1, "a": 2, "m": 3}
	const want = `{"a":2,"m":3,"z":1}`
	for range 5 {
		b, err := Marshal(m)
		if err != nil || string(b) != want {
			t.Fatalf("Marshal = %s, %v", b, err)
		}
	}
	var buf bytes.Buffer
	if err := MarshalWrite(&buf, m); err != nil || buf.String() != want {
		t.Fatalf("MarshalWrite = %s, %v", buf.String(), err)
	}
	buf.Reset()
	enc := jsontext.NewEncoder(&buf)
	if err := MarshalEncode(enc, m); err != nil || strings.TrimSpace(buf.String()) != want {
		t.Fatalf("MarshalEncode = %s, %v", buf.String(), err)
	}
	// Deterministic wins over a caller-provided option.
	b, err := Marshal(m, json.Deterministic(false))
	if err != nil || string(b) != want {
		t.Fatalf("Marshal with override = %s, %v", b, err)
	}
}
