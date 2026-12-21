package otlp

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandleHTTPCov(t *testing.T) {
	receiver := NewReceiver()
	defer receiver.Stop()

	// Non-POST is rejected.
	rec := httptest.NewRecorder()
	receiver.handleHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/traces", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d", rec.Code)
	}

	// Invalid gzip body.
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", strings.NewReader("not gzip"))
	req.Header.Set("Content-Encoding", "gzip")
	rec = httptest.NewRecorder()
	receiver.handleHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid gzip body") {
		t.Fatalf("bad gzip = %d %q", rec.Code, rec.Body.String())
	}

	// Invalid JSON payload.
	req = httptest.NewRequest(http.MethodPost, "/v1/traces", strings.NewReader("{bad"))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	receiver.handleHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid OTLP payload") {
		t.Fatalf("bad json = %d %q", rec.Code, rec.Body.String())
	}

	// Invalid protobuf payload.
	req = httptest.NewRequest(http.MethodPost, "/v1/traces", strings.NewReader("not protobuf"))
	req.Header.Set("Content-Type", "application/x-protobuf")
	rec = httptest.NewRecorder()
	receiver.handleHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad protobuf = %d %q", rec.Code, rec.Body.String())
	}

	// Valid gzipped JSON payload.
	body := `{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"orders"}}]},"scopeSpans":[{"spans":[{"traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174","name":"GET /orders","kind":2,"startTimeUnixNano":"1700000000000000000","endTimeUnixNano":"1700000000010000000"}]}]}]}`
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(compressed.Bytes()))
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	rec = httptest.NewRecorder()
	receiver.handleHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" || rec.Body.String() != "{}" {
		t.Fatalf("gzip json = %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	if traces, spans := receiver.Store().Counts(); traces != 1 || spans != 1 {
		t.Fatalf("counts = %d %d", traces, spans)
	}

	// Valid protobuf response returns the protobuf content type.
	req = httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(nil))
	rec = httptest.NewRecorder()
	receiver.handleHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/x-protobuf" {
		t.Fatalf("empty protobuf = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	// Status reports running/addresses/error fields.
	status := receiver.Status()
	if status.Running {
		t.Fatal("receiver without Start must not report running")
	}
}
