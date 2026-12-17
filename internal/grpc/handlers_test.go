package grpc

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"google.golang.org/grpc/metadata"
)

func postJSON(t *testing.T, handler http.HandlerFunc, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	switch value := body.(type) {
	case string:
		reader = bytes.NewReader([]byte(value))
	default:
		data, err := jsonutil.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	recorder := httptest.NewRecorder()
	handler(recorder, httptest.NewRequest(http.MethodPost, "/", reader))
	return recorder
}

func TestHandlersRejectWrongMethodAndBadJSON(t *testing.T) {
	handlers := map[string]http.HandlerFunc{
		"reflect":       grpcReflectHandler,
		"describe":      grpcDescribeHandler,
		"stream":        grpcStreamHandler,
		"invoke":        grpcInvokeHandler,
		"parseProto":    grpcParseProtoHandler,
		"parseProtoset": grpcParseProtosetHandler,
		"descriptors":   grpcDescriptorsHandler,
		"mockStart":     grpcMockStartHandler,
		"mockStop":      grpcMockStopHandler,
		"mockRules":     grpcMockRulesHandler,
		"mockClear":     grpcMockClearHitsHandler,
		"streamSend":    grpcStreamSendHandler,
		"streamClose":   grpcStreamCloseHandler,
	}
	for name, handler := range handlers {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			handler(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
			if recorder.Code != http.StatusMethodNotAllowed {
				t.Fatalf("GET: status %d", recorder.Code)
			}
			if name == "mockStop" || name == "mockClear" {
				return // no body to parse
			}
			if got := postJSON(t, handler, "{bad"); got.Code != http.StatusBadRequest {
				t.Fatalf("bad JSON: status %d", got.Code)
			}
		})
	}
}

func TestHandlersRequireTheirFields(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		body    any
		want    string
	}{
		{"reflect address", grpcReflectHandler, map[string]any{}, "address required"},
		{"describe address", grpcDescribeHandler, map[string]any{"message_type": "x"}, "address required"},
		{"describe type", grpcDescribeHandler, map[string]any{"address": "127.0.0.1:1"}, "message_type required"},
		{"stream fields", grpcStreamHandler, map[string]any{"address": "127.0.0.1:1"}, "address, service and method required"},
		{"invoke service", grpcInvokeHandler, map[string]any{"address": "127.0.0.1:1"}, "service required"},
		{"invoke method", grpcInvokeHandler, map[string]any{"address": "127.0.0.1:1", "service": "s"}, "method required"},
		{"invoke address", grpcInvokeHandler, map[string]any{}, "address required"},
		{"parse proto empty", grpcParseProtoHandler, map[string]any{}, "source or files required"},
		{"parse protoset empty", grpcParseProtosetHandler, map[string]any{}, "base64 required"},
		{"parse protoset garbage", grpcParseProtosetHandler, map[string]any{"base64": "!!"}, "decode protoset"},
		{"mock start no service", grpcMockStartHandler, map[string]any{"descriptors": map[string]any{"kind": "proto", "files": map[string]string{"a.proto": `syntax = "proto3"; message A {}`}}}, "no service"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := postJSON(t, tc.handler, tc.body)
			if got.Code != http.StatusBadRequest || !strings.Contains(got.Body.String(), tc.want) {
				t.Fatalf("status %d body %q, want 400 with %q", got.Code, got.Body.String(), tc.want)
			}
		})
	}
}

func TestReflectHandlerListsServicesAndSchemas(t *testing.T) {
	address := startGrpcStreamingTestServer(t)
	got := postJSON(t, grpcReflectHandler, map[string]any{"address": address, "metadata": map[string]string{"x-a": "1"}})
	if got.Code != http.StatusOK {
		t.Fatalf("status %d: %s", got.Code, got.Body.String())
	}
	var response grpcReflectResponse
	if err := json.Unmarshal(got.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Services) != 1 || response.Services[0].Name != "grpc.testing.TestService" {
		t.Fatalf("reflection service must be skipped, got %+v", response.Services)
	}
	methods := map[string]grpcMethodInfo{}
	for _, m := range response.Services[0].Methods {
		methods[m.Name] = m
	}
	if full := methods["FullDuplexCall"]; !full.ClientStreaming || !full.ServerStreaming {
		t.Fatalf("FullDuplexCall flags wrong: %+v", full)
	}
	if unary := methods["UnaryCall"]; unary.InputType != "grpc.testing.SimpleRequest" || unary.ClientStreaming {
		t.Fatalf("UnaryCall wrong: %+v", unary)
	}
	// Schemas come from the service's own file; its imported messages are described on demand.
	if len(response.Files) != 1 || response.Files[0] != "grpc/testing/test.proto" {
		t.Fatalf("files = %v", response.Files)
	}

	noReflection := postJSON(t, grpcReflectHandler, map[string]any{"address": startServerWithoutReflection(t)})
	if noReflection.Code != http.StatusBadGateway {
		t.Fatalf("a server without reflection: status %d", noReflection.Code)
	}
	bad := postJSON(t, grpcReflectHandler, map[string]any{"address": "no-port"})
	if bad.Code != http.StatusBadGateway || !strings.Contains(bad.Body.String(), "invalid gRPC address") {
		t.Fatalf("invalid address: %d %s", bad.Code, bad.Body.String())
	}
}

func TestDescribeHandlerViaReflectionAndOffline(t *testing.T) {
	address := startGrpcStreamingTestServer(t)
	got := postJSON(t, grpcDescribeHandler, map[string]any{"address": address, "message_type": "grpc.testing.SimpleRequest"})
	if got.Code != http.StatusOK {
		t.Fatalf("status %d: %s", got.Code, got.Body.String())
	}
	var response grpcDescribeResponse
	if err := json.Unmarshal(got.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range response.Fields {
		names[f.Name] = true
	}
	if !names["payload"] || !names["responseSize"] {
		t.Fatalf("SimpleRequest fields missing: %+v", response.Fields)
	}

	protoset := map[string]any{"kind": "protoset", "protoset_path": writeProtoset(t)}
	offline := postJSON(t, grpcDescribeHandler, map[string]any{"message_type": "grpc.testing.Payload", "descriptors": protoset})
	if offline.Code != http.StatusOK || !strings.Contains(offline.Body.String(), `"body"`) {
		t.Fatalf("offline describe: %d %s", offline.Code, offline.Body.String())
	}
	// A message only reachable through an import is still found.
	imported := postJSON(t, grpcDescribeHandler, map[string]any{"message_type": "grpc.testing.Empty", "descriptors": protoset})
	if imported.Code != http.StatusOK {
		t.Fatalf("imported message: %d %s", imported.Code, imported.Body.String())
	}
	missing := postJSON(t, grpcDescribeHandler, map[string]any{"message_type": "no.Such", "descriptors": protoset})
	if missing.Code != http.StatusBadGateway || !strings.Contains(missing.Body.String(), "not in the loaded descriptors") {
		t.Fatalf("missing message: %d %s", missing.Code, missing.Body.String())
	}
	badAddress := postJSON(t, grpcDescribeHandler, map[string]any{"address": "noport", "message_type": "x"})
	if badAddress.Code != http.StatusBadGateway {
		t.Fatalf("bad address: %d", badAddress.Code)
	}
}

func streamEvents(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	recorder := postJSON(t, grpcStreamHandler, body)
	var events []map[string]any
	for line := range bytes.SplitSeq(bytes.TrimSpace(recorder.Body.Bytes()), []byte("\n")) {
		var event map[string]any
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatalf("line %q: %v", line, err)
		}
		events = append(events, event)
	}
	return events
}

func TestStreamHandlerFailures(t *testing.T) {
	address := startGrpcStreamingTestServer(t)
	base := func(method string) map[string]any {
		return map[string]any{"address": address, "service": "grpc.testing.TestService", "method": method, "timeout_ms": 2000}
	}
	tests := []struct {
		name   string
		body   map[string]any
		status string
		error  string
	}{
		{"bad address", map[string]any{"address": "noport", "service": "s", "method": "m"}, "UNAVAILABLE", "invalid gRPC address"},
		{"unknown method", base("Nope"), "NOT_FOUND", "not found"},
		{"unary is not streaming", base("UnaryCall"), "INVALID_ARGUMENT", "not server-streaming"},
		{"interactive needs client stream", func() map[string]any { b := base("UnaryCall"); b["interactive"] = true; return b }(), "INVALID_ARGUMENT", "interactive streams"},
		{"bad message", func() map[string]any {
			b := base("FullDuplexCall")
			b["messages"] = []any{map[string]any{"unknown_field": 1}}
			return b
		}(), "INVALID_ARGUMENT", "unmarshal message 1"},
		{"unimplemented server stream", base("StreamingOutputCall"), "Unimplemented", ""},
		{"client stream needs interactive", base("StreamingInputCall"), "INVALID_ARGUMENT", "not server-streaming"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			events := streamEvents(t, tc.body)
			last := events[len(events)-1]
			if last["type"] != "complete" || last["status"] != tc.status || !strings.Contains(fmt.Sprint(last["error"]), tc.error) {
				t.Fatalf("last event %+v, want status %s error %q", last, tc.status, tc.error)
			}
		})
	}
}

func TestStreamControlUnknownSessionAndBadMessage(t *testing.T) {
	got := postJSON(t, grpcStreamSendHandler, map[string]any{"id": "missing"})
	if got.Code != http.StatusNotFound {
		t.Fatalf("unknown session: %d", got.Code)
	}
	got = postJSON(t, grpcStreamCloseHandler, map[string]any{"id": "missing"})
	if got.Code != http.StatusNotFound {
		t.Fatalf("unknown session close: %d", got.Code)
	}
}

func TestWriteStreamControlReportsStatus(t *testing.T) {
	recorder := httptest.NewRecorder()
	writeStreamControl(recorder, fmt.Errorf("plain failure"))
	if recorder.Code != http.StatusBadGateway || !strings.Contains(recorder.Body.String(), `"ok":false`) || !strings.Contains(recorder.Body.String(), "plain failure") {
		t.Fatalf("got %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestInvokeHandlerReportsGrpcFailuresAsJSON(t *testing.T) {
	address := startGrpcStreamingTestServer(t)
	tests := []struct {
		name   string
		body   map[string]any
		status string
	}{
		{"bad payload", map[string]any{"address": address, "service": "grpc.testing.TestService", "method": "UnaryCall", "payload": map[string]any{"nope": 1}}, "INVALID_ARGUMENT"},
		{"unknown service", map[string]any{"address": address, "service": "no.Service", "method": "X"}, "NOT_FOUND"},
		{"unimplemented", map[string]any{"address": address, "service": "grpc.testing.TestService", "method": "EmptyCall"}, "Unimplemented"},
		{"unavailable", map[string]any{"address": "noport", "service": "s", "method": "m"}, "UNAVAILABLE"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := postJSON(t, grpcInvokeHandler, tc.body)
			var response CallResponse
			if err := json.Unmarshal(got.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if got.Code != http.StatusOK || response.Status != tc.status || response.Error == "" {
				t.Fatalf("got %d %+v, want status %s", got.Code, response, tc.status)
			}
		})
	}
	if got := Call(context.Background(), CallRequest{}); got.Status != "INVALID_ARGUMENT" {
		t.Fatalf("empty call request: %+v", got)
	}
}

func TestMockHTTPEndpointsLifecycle(t *testing.T) {
	protoPath, importRoot := writeEchoProtos(t)
	descriptors := map[string]any{"kind": "proto", "proto_paths": []string{protoPath}, "import_paths": []string{importRoot}}
	started := postJSON(t, grpcMockStartHandler, map[string]any{"descriptors": descriptors, "rules": []any{}})
	if started.Code != http.StatusOK {
		t.Fatalf("start: %d %s", started.Code, started.Body.String())
	}
	t.Cleanup(StopMock)
	var startResponse struct {
		Port int `json:"port"`
	}
	if err := json.Unmarshal(started.Body.Bytes(), &startResponse); err != nil || startResponse.Port == 0 {
		t.Fatalf("port: %s %v", started.Body.String(), err)
	}

	rules := postJSON(t, grpcMockRulesHandler, []MockRule{{ID: "r", Enabled: true, Method: "Say", Response: `{"text":"rule"}`}})
	if rules.Code != http.StatusOK {
		t.Fatalf("rules: %d", rules.Code)
	}
	call := Call(context.Background(), CallRequest{
		Address: fmt.Sprintf("127.0.0.1:%d", startResponse.Port), Service: "demo.v1.Echo", Method: "Say",
		Payload: []byte(`{}`), TimeoutMs: 2000,
	})
	if call.Status != "OK" || !strings.Contains(fmt.Sprint(call.Response), "rule") {
		t.Fatalf("new rules must apply to the next call: %+v", call)
	}

	statusRecorder := httptest.NewRecorder()
	grpcMockStatusHandler(statusRecorder, httptest.NewRequest(http.MethodGet, "/", nil))
	var state MockStatus
	if err := json.Unmarshal(statusRecorder.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if !state.Running || len(state.Hits) != 1 || state.Hits[0].RuleID != "r" || len(state.Services) != 1 {
		t.Fatalf("state %+v", state)
	}

	info := mockServiceInfo(state.Services).GetServiceInfo()
	if methods := info["demo.v1.Echo"].Methods; len(methods) != 3 {
		t.Fatalf("service info methods: %+v", methods)
	}

	if got := postJSON(t, grpcMockClearHitsHandler, map[string]any{}); got.Code != http.StatusOK {
		t.Fatalf("clear: %d", got.Code)
	}
	if hits := MockState().Hits; len(hits) != 0 {
		t.Fatalf("hits after clear: %v", hits)
	}
	if got := postJSON(t, grpcMockStopHandler, map[string]any{}); got.Code != http.StatusOK {
		t.Fatalf("stop: %d", got.Code)
	}
	if MockState().Running {
		t.Fatal("mock still running after stop")
	}
}

func TestNewUUIDIsVersion4(t *testing.T) {
	seen := map[string]bool{}
	for range 20 {
		id := newUUID()
		if len(id) != 36 || id[14] != '4' || !strings.ContainsRune("89ab", rune(id[19])) {
			t.Fatalf("not a v4 UUID: %s", id)
		}
		if seen[id] {
			t.Fatalf("duplicate UUID %s", id)
		}
		seen[id] = true
	}
}

func TestNormalizeDefaultValue(t *testing.T) {
	tests := []struct {
		in   any
		want any
	}{
		{int64(-5), "-5"},
		{uint64(18446744073709551615), "18446744073709551615"},
		{[]byte(nil), ""},
		{[]byte("hi"), base64.StdEncoding.EncodeToString([]byte("hi"))},
		{true, true},
		{"text", "text"},
	}
	for _, tc := range tests {
		if got := normalizeDefaultValue(tc.in); got != tc.want {
			t.Errorf("normalizeDefaultValue(%#v) = %#v, want %#v", tc.in, got, tc.want)
		}
	}
}

func TestOutgoingContextCarriesMetadata(t *testing.T) {
	base := context.Background()
	if got := outgoingContext(base, nil); got != base {
		t.Fatal("no metadata must return the same context")
	}
	md, ok := metadata.FromOutgoingContext(outgoingContext(base, map[string]string{"Authorization": "Bearer x"}))
	if !ok || md.Get("authorization")[0] != "Bearer x" {
		t.Fatalf("metadata %v", md)
	}
}

// writeCertificate writes a self-signed certificate and its key as PEM files.
func writeCertificate(t *testing.T, dir string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath
}

func TestGrpcTLSConfig(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := writeCertificate(t, dir)
	notPEM := filepath.Join(dir, "garbage.pem")
	if err := os.WriteFile(notPEM, []byte("not a cert"), 0o600); err != nil {
		t.Fatal(err)
	}

	config, err := grpcTLSConfig(certPath, certPath, keyPath)
	if err != nil {
		t.Fatalf("full mTLS config: %v", err)
	}
	if config.RootCAs == nil || len(config.Certificates) != 1 {
		t.Fatalf("config %+v", config)
	}
	if plain, err := grpcTLSConfig("", "", ""); err != nil || plain.RootCAs != nil || len(plain.Certificates) != 0 {
		t.Fatalf("plain TLS: %+v %v", plain, err)
	}

	tests := []struct {
		name               string
		ca, cert, key, err string
	}{
		{"missing CA", filepath.Join(dir, "none.pem"), "", "", "read CA certificate"},
		{"CA not PEM", notPEM, "", "", "not valid PEM"},
		{"cert without key", "", certPath, "", "must be provided together"},
		{"bad key pair", "", notPEM, notPEM, "load client certificate"},
	}
	for _, tc := range tests {
		if _, err := grpcTLSConfig(tc.ca, tc.cert, tc.key); err == nil || !strings.Contains(err.Error(), tc.err) {
			t.Errorf("%s: want %q, got %v", tc.name, tc.err, err)
		}
	}

	if _, err := dial(Target{Address: "127.0.0.1:1", TLS: true, CACertPath: notPEM}); err == nil {
		t.Error("dial must fail with an invalid CA")
	}
	conn, err := dial(Target{Address: "127.0.0.1:1", TLS: true, CACertPath: certPath})
	if err != nil {
		t.Fatalf("TLS dial is lazy and must succeed: %v", err)
	}
	_ = conn.Close() // test connection, never used
}

func TestConnectionPoolEvictsIdleConnections(t *testing.T) {
	now := time.Now()
	pool := &connectionPool{conns: map[string]*pooledConnection{}, now: func() time.Time { return now }}
	first, err := pool.get(Target{Address: "127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	again, _ := pool.get(Target{Address: "127.0.0.1:1"})
	if again != first {
		t.Fatal("same target must reuse the connection")
	}
	now = now.Add(idleConnectionTimeout + time.Second)
	if _, err := pool.get(Target{Address: "127.0.0.1:2"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := pool.conns[Target{Address: "127.0.0.1:1"}.key()]; ok || len(pool.conns) != 1 {
		t.Fatalf("idle connection not evicted: %d left", len(pool.conns))
	}
	pool.closeAll()
	if len(pool.conns) != 0 {
		t.Fatal("closeAll must empty the pool")
	}
	CloseConnections() // the package pool: must not panic when called repeatedly
	CloseConnections()
}
