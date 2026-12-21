package otlp

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
)

func TestRegisterHandlersCov(t *testing.T) {
	// Use a fresh receiver swapped in for the process-wide one, restoring it after the test.
	original := receiver
	receiver = NewReceiver()
	t.Cleanup(func() {
		receiver.Stop()
		receiver = original
	})
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	resp, err := http.Get(server.URL + "/otlp/status")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("status = %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	resp.Body.Close()

	// Non-POST methods are rejected by mutating endpoints.
	for _, path := range []string{"/otlp/start", "/otlp/stop", "/otlp/clear", "/otlp/import"} {
		resp, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("GET %s = %d, want 405", path, resp.StatusCode)
		}
	}

	// Start on a disabled-port configuration then stop.
	resp, err = http.Post(server.URL+"/otlp/start", "application/json", strings.NewReader(`{"httpPort":-1,"grpcPort":-1}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("start disabled ports = %d", resp.StatusCode)
	}
	// Starting again while already started is idempotent (returns 200) and ignores invalid JSON.
	resp, err = http.Post(server.URL+"/otlp/start", "application/json", strings.NewReader(`not json`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// Import valid spans.
	saved := `{"spans":[{"traceId":"abc","spanId":"def","name":"op","service":"svc","kind":"internal","startMs":1,"durationMs":2}]}`
	resp, err = http.Post(server.URL+"/otlp/import", "application/json", strings.NewReader(saved))
	if err != nil {
		t.Fatal(err)
	}
	body := new(bytes.Buffer)
	_, _ = body.ReadFrom(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(body.String(), `"added":1`) {
		t.Fatalf("import = %d %s", resp.StatusCode, body)
	}
	// Importing the same trace again adds nothing.
	resp, _ = http.Post(server.URL+"/otlp/import", "application/json", strings.NewReader(saved))
	body.Reset()
	_, _ = body.ReadFrom(resp.Body)
	resp.Body.Close()
	if !strings.Contains(body.String(), `"added":0`) {
		t.Fatalf("duplicate import = %s", body)
	}
	// Bad imports.
	for _, payload := range []string{`{bad`, `{"spans":[]}`, `{"spans":[]`, `{"spans":[` + strings.Repeat(`{"traceId":"a","spanId":"b"},`, maxImportSpans+1) + `{"traceId":"a","spanId":"b"}]}`} {
		resp, err := http.Post(server.URL+"/otlp/import", "application/json", strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("bad import status = %d for payload length %d", resp.StatusCode, len(payload))
		}
	}

	// Traces list, map, lens, trace, clear endpoints.
	for _, path := range []string{"/otlp/traces?limit=5", "/otlp/traces?limit=bad", "/otlp/map", "/otlp/lens", "/otlp/trace?id=abc"} {
		resp, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Errorf("GET %s = %d", path, resp.StatusCode)
		}
	}
	resp, err = http.Post(server.URL+"/otlp/clear", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("clear = %d", resp.StatusCode)
	}
	if traces, spans := receiver.Store().Counts(); traces != 0 || spans != 0 {
		t.Fatalf("after clear: traces=%d spans=%d", traces, spans)
	}

	// POST /otlp/stop and process-wide Shutdown.
	resp, err = http.Post(server.URL+"/otlp/stop", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("stop = %d", resp.StatusCode)
	}
	Shutdown()
}

func TestAnyValueAndConvertCov(t *testing.T) {
	cases := []struct {
		value *commonpb.AnyValue
		want  string
	}{
		{nil, ""},
		{&commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "text"}}, "text"},
		{&commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: -42}}, "-42"},
		{&commonpb.AnyValue{Value: &commonpb.AnyValue_DoubleValue{DoubleValue: 1.5}}, "1.5"},
		{&commonpb.AnyValue{Value: &commonpb.AnyValue_BoolValue{BoolValue: true}}, "true"},
		{&commonpb.AnyValue{Value: &commonpb.AnyValue_BytesValue{BytesValue: []byte{1, 2}}}, base64.StdEncoding.EncodeToString([]byte{1, 2})},
		{&commonpb.AnyValue{Value: &commonpb.AnyValue_ArrayValue{ArrayValue: &commonpb.ArrayValue{Values: []*commonpb.AnyValue{
			{Value: &commonpb.AnyValue_StringValue{StringValue: "a"}},
			{Value: &commonpb.AnyValue_IntValue{IntValue: 1}},
		}}}}, `["a","1"]`},
		{&commonpb.AnyValue{Value: &commonpb.AnyValue_KvlistValue{KvlistValue: &commonpb.KeyValueList{Values: []*commonpb.KeyValue{
			{Key: "k", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "v"}}},
		}}}}, `{"k":"v"}`},
	}
	for _, tc := range cases {
		if got := anyValue(tc.value); got != tc.want {
			t.Errorf("anyValue = %q, want %q", got, tc.want)
		}
	}

	// Long strings are truncated with the ellipsis suffix.
	long := strings.Repeat("x", maxAttributeValue+10)
	attrs := attributes([]*commonpb.KeyValue{{Key: "long", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: long}}}})
	if len(attrs["long"]) <= maxAttributeValue || !strings.HasPrefix(attrs["long"], strings.Repeat("x", maxAttributeValue)) {
		t.Fatalf("truncated attr len = %d", len(attrs["long"]))
	}
	if attributes(nil) != nil {
		t.Fatal("empty attributes should be nil")
	}
	if spans := Convert(&coltracepb.ExportTraceServiceRequest{}); len(spans) != 0 {
		t.Fatalf("empty convert = %+v", spans)
	}
}

func TestTraceServiceExportNilRequestCov(t *testing.T) {
	service := traceService{store: NewStore(10)}
	if _, err := service.Export(t.Context(), nil); err == nil {
		t.Fatal("nil export request must fail")
	}
	if _, err := service.Export(t.Context(), &coltracepb.ExportTraceServiceRequest{}); err != nil {
		t.Fatalf("empty request export: %v", err)
	}
}

func TestStoreClearAndImportCov(t *testing.T) {
	store := NewStore(10)
	store.Add([]Span{{TraceID: "t", SpanID: "1", Service: "a"}})
	store.Clear()
	if traces, spans := store.Counts(); traces != 0 || spans != 0 {
		t.Fatalf("clear counts = %d %d", traces, spans)
	}
	added := store.Import([]Span{
		{TraceID: "", SpanID: "x"},
		{TraceID: "t2", SpanID: ""},
		{TraceID: "t2", SpanID: "2"},
	})
	if added != 1 {
		t.Fatalf("import added = %d", added)
	}
	if added := store.Import([]Span{{TraceID: "t2", SpanID: "3"}}); added != 0 {
		t.Fatalf("existing trace must be skipped, added = %d", added)
	}
}
