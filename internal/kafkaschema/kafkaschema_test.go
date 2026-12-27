package kafkaschema

import (
	"context"
	"encoding/base64"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/avro"
	"github.com/twmb/franz-go/pkg/sr"
	"github.com/twmb/franz-go/pkg/sr/srfake"
	"google.golang.org/protobuf/encoding/protowire"
)

func frame(t *testing.T, id int, index []int, payload []byte) []byte {
	t.Helper()
	out, err := confluent.AppendEncode(nil, id, index)
	if err != nil {
		t.Fatal(err)
	}
	return append(out, payload...)
}

func testRegistry(t *testing.T, opts ...srfake.Option) (*srfake.Registry, Config) {
	t.Helper()
	fake := srfake.New(opts...)
	t.Cleanup(fake.Close)
	return fake, Config{URL: fake.URL()}
}

func open(t *testing.T, cfg Config) *Registry {
	t.Helper()
	registry, err := NewSchemaRegistry(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

func register(t *testing.T, fake *srfake.Registry, subject string, schema sr.Schema) int {
	t.Helper()
	id, _, err := fake.RegisterSchema(subject, schema)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

const addressSchema = `{"type":"record","name":"Address","namespace":"shop","fields":[{"name":"city","type":"string"},{"name":"next","type":["null","Address"]}]}`

const orderSchema = `{"type":"record","name":"Order","namespace":"shop","fields":[
{"name":"id","type":"long"},
{"name":"total","type":{"type":"bytes","logicalType":"decimal","precision":10,"scale":2}},
{"name":"at","type":{"type":"long","logicalType":"timestamp-millis"}},
{"name":"day","type":{"type":"int","logicalType":"date"}},
{"name":"clock","type":{"type":"int","logicalType":"time-millis"}},
{"name":"raw","type":"bytes"},
{"name":"mac","type":{"type":"fixed","name":"Mac","size":3}},
{"name":"state","type":{"type":"enum","name":"State","symbols":["NEW","PAID"]}},
{"name":"note","type":["null","string"]},
{"name":"mix","type":["null","string","long"]},
{"name":"rate","type":"double"},
{"name":"tags","type":{"type":"map","values":"int"}},
{"name":"addr","type":"shop.Address"},
{"name":"previous","type":["null","State"]}]}`

func TestAvroDecodesToReadableJSONInSchemaOrder(t *testing.T) {
	fake, cfg := testRegistry(t)
	register(t, fake, "address", sr.Schema{Schema: addressSchema, Type: sr.TypeAvro})
	id := register(t, fake, "orders-value", sr.Schema{Schema: orderSchema, Type: sr.TypeAvro, References: []sr.SchemaReference{{Name: "shop.Address", Subject: "address", Version: 1}}})
	var cache avro.SchemaCache
	if _, err := cache.Parse(addressSchema); err != nil {
		t.Fatal(err)
	}
	schema, err := cache.Parse(orderSchema)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := schema.Encode(map[string]any{
		"id": int64(9007199254740993), "total": big.NewRat(1234, 100),
		"at": time.Date(2024, 12, 21, 10, 0, 0, 5e6, time.UTC), "day": time.Date(2024, 12, 21, 0, 0, 0, 0, time.UTC),
		"clock": 90 * time.Minute, "raw": []byte{0xff, 1}, "mac": []byte{1, 2, 3}, "state": "PAID", "note": "<hi>",
		"mix": map[string]any{"long": int64(5)}, "rate": 1234567.5, "tags": map[string]any{"b": 2, "a": 1},
		"addr": map[string]any{"city": "Oslo", "next": map[string]any{"city": "Bergen", "next": nil}}, "previous": "NEW",
	})
	if err != nil {
		t.Fatal(err)
	}
	result, framed, err := open(t, cfg).DecodePayload(t.Context(), frame(t, id, nil, payload), nil, "orders-value")
	if err != nil || !framed {
		t.Fatalf("framed %v, error %v", framed, err)
	}
	want := `{"id":9007199254740993,"total":"12.34","at":"2024-12-21T10:00:00.005Z","day":"2024-12-21","clock":"01:30:00","raw":"/wE=","mac":"AQID","state":"PAID","note":"<hi>","mix":{"long":5},"rate":1234567.5,"tags":{"a":1,"b":2},"addr":{"city":"Oslo","next":{"city":"Bergen","next":null}},"previous":"NEW"}`
	if string(result.JSON) != want {
		t.Errorf("got  %s\nwant %s", result.JSON, want)
	}
	if want := (Info{ID: id, Subject: "orders-value", Version: 1, Type: "AVRO", Message: "shop.Order"}); result.Info != want {
		t.Errorf("info %+v, want %+v", result.Info, want)
	}
}

func TestProtobufDecodesNestedMessagesReferencesAndDefaults(t *testing.T) {
	fake, cfg := testRegistry(t)
	register(t, fake, "money", sr.Schema{Schema: `syntax="proto3"; package shop; message Money { int64 units=1; }`, Type: sr.TypeProtobuf})
	id := register(t, fake, "orders-value", sr.Schema{Schema: `syntax="proto3"; package shop;
import "money.proto"; import "confluent/meta.proto"; import "confluent/type/decimal.proto"; import "google/protobuf/timestamp.proto";
message Ignored {}
message Order { option (confluent.message_meta).doc = "x"; message Line { int64 sku=1; Money price=2; string note=3; google.protobuf.Timestamp at=4; confluent.type.Decimal tax=5; } }`,
		Type: sr.TypeProtobuf, References: []sr.SchemaReference{{Name: "money.proto", Subject: "money", Version: 1}}})
	payload := protowire.AppendVarint(protowire.AppendTag(nil, 1, protowire.VarintType), 9007199254740993)
	payload = protowire.AppendBytes(protowire.AppendTag(payload, 2, protowire.BytesType), protowire.AppendVarint(protowire.AppendTag(nil, 1, protowire.VarintType), 5))
	registry := open(t, cfg)
	result, _, err := registry.DecodePayload(t.Context(), frame(t, id, []int{1, 0}, payload), nil, "orders-value")
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"sku":"9007199254740993","price":{"units":"5"},"note":""}`; string(result.JSON) != want {
		t.Errorf("got %s, want %s", result.JSON, want)
	}
	if result.Info.Message != "shop.Order.Line" || result.Info.Type != "PROTOBUF" {
		t.Errorf("info %+v", result.Info)
	}
	if _, _, err := registry.DecodePayload(t.Context(), frame(t, id, []int{7}, payload), nil, ""); err == nil || !strings.Contains(err.Error(), "no message at index") {
		t.Errorf("unknown index: %v", err)
	}
}

func TestJSONSchemaReportsMismatchAndKeepsTheMessage(t *testing.T) {
	fake, cfg := testRegistry(t)
	register(t, fake, "item", sr.Schema{Schema: `{"type":"object","required":["sku"]}`, Type: sr.TypeJSON})
	id := register(t, fake, "orders-value", sr.Schema{Schema: `{"$schema":"http://json-schema.org/draft-07/schema#","properties":{"item":{"$ref":"item.json"}}}`, Type: sr.TypeJSON, References: []sr.SchemaReference{{Name: "item.json", Subject: "item", Version: 1}}})
	registry := open(t, cfg)
	good, _, err := registry.DecodePayload(t.Context(), frame(t, id, nil, []byte(`{"item": {"sku": 1}}`)), nil, "")
	if err != nil || good.Mismatch != "" || string(good.JSON) != `{"item":{"sku":1}}` {
		t.Fatalf("%s %q %v", good.JSON, good.Mismatch, err)
	}
	bad, _, err := registry.DecodePayload(t.Context(), frame(t, id, nil, []byte(`{"item":{}}`)), nil, "")
	if err != nil || bad.Mismatch != "item: missing property 'sku'" || string(bad.JSON) != `{"item":{}}` {
		t.Fatalf("%s %q %v", bad.JSON, bad.Mismatch, err)
	}
}

func TestUnframedDataIsLeftAlone(t *testing.T) {
	_, cfg := testRegistry(t)
	registry := open(t, cfg)
	for _, data := range [][]byte{nil, {}, []byte(`{"id":1}`), {0, 0, 0, 0}, {0, 0, 0, 0, 0, 0, 0, 42}} {
		if _, framed, err := registry.DecodePayload(t.Context(), data, nil, ""); framed || err != nil {
			t.Errorf("%v: framed %v, error %v", data, framed, err)
		}
	}
}

func TestSchemasAreFetchedOnceAndFailuresAreRemembered(t *testing.T) {
	fake := srfake.NewRegistry()
	id := register(t, fake, "names-value", sr.Schema{Schema: `"string"`, Type: sr.TypeAvro})
	var schemaCalls atomic.Int32
	status := atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/schemas/ids/") && !strings.HasSuffix(req.URL.Path, "/versions") {
			schemaCalls.Add(1)
		}
		if code := int(status.Load()); code != 0 {
			w.WriteHeader(code)
			return
		}
		fake.Handler().ServeHTTP(w, req)
	}))
	defer server.Close()
	registry := open(t, Config{URL: server.URL})
	for range 1000 {
		result, _, err := registry.DecodePayload(t.Context(), frame(t, id, nil, []byte{4, 'h', 'i'}), nil, "")
		if err != nil || string(result.JSON) != `"hi"` {
			t.Fatalf("%s %v", result.JSON, err)
		}
	}
	if schemaCalls.Load() != 1 {
		t.Errorf("fetched the schema %d times", schemaCalls.Load())
	}
	schemaCalls.Store(0)
	for range 100 {
		if _, _, err := registry.DecodePayload(t.Context(), frame(t, 999, nil, nil), nil, ""); err == nil || !strings.Contains(err.Error(), "999 is not in this Schema Registry") {
			t.Fatal(err)
		}
	}
	if schemaCalls.Load() != 1 {
		t.Errorf("asked for a missing schema %d times", schemaCalls.Load())
	}
	schemaCalls.Store(0)
	status.Store(http.StatusUnauthorized)
	for i := range 100 {
		if _, _, err := registry.DecodePayload(t.Context(), frame(t, 2000+i, nil, nil), nil, ""); err == nil || !strings.Contains(err.Error(), "401") {
			t.Fatal(err)
		}
	}
	if schemaCalls.Load() != 1 {
		t.Errorf("asked a registry that rejects the sign-in %d times", schemaCalls.Load())
	}
}

func TestBrokenPayloadsNameTheProblem(t *testing.T) {
	fake, cfg := testRegistry(t)
	id := register(t, fake, "numbers-value", sr.Schema{Schema: `"long"`, Type: sr.TypeAvro})
	registry := open(t, cfg)
	if _, framed, err := registry.DecodePayload(t.Context(), frame(t, id, nil, []byte{0x80}), nil, ""); !framed || err == nil {
		t.Errorf("truncated: framed %v, error %v", framed, err)
	}
	if _, _, err := registry.DecodePayload(t.Context(), frame(t, id, nil, []byte{2, 2}), nil, ""); err == nil || !strings.Contains(err.Error(), "extra bytes: 1") {
		t.Errorf("trailing bytes: %v", err)
	}
}

func TestRegistryAuthenticationAndCancellation(t *testing.T) {
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("key:secret"))
	_, cfg := testRegistry(t, srfake.WithAuth(want))
	if _, err := open(t, cfg).ListSubjects(t.Context()); err == nil {
		t.Error("an anonymous client was accepted")
	}
	cfg.Auth, cfg.User, cfg.Password = "basic", "key", "secret"
	registry := open(t, cfg)
	if _, err := registry.ListSubjects(t.Context()); err != nil {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := registry.DecodePayload(ctx, frame(t, 5, nil, nil), nil, ""); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	if registry.down.err != nil || len(registry.failed) != 0 {
		t.Error("a cancelled lookup was remembered as a failure")
	}
}

func TestRegistryRejectsBadSettings(t *testing.T) {
	for _, cfg := range []Config{{URL: "localhost:8081"}, {URL: "ftp://host"}, {URL: "http://host", Auth: "basic"}, {URL: "http://host", Auth: "bearer"}, {URL: "http://host", Auth: "magic"}} {
		if _, err := NewSchemaRegistry(cfg); err == nil {
			t.Errorf("%+v was accepted", cfg)
		}
	}
}

func TestHeaderCarriesTheProtobufMessageIndex(t *testing.T) {
	fake, cfg := testRegistry(t)
	id := register(t, fake, "orders-value", sr.Schema{Schema: `syntax="proto3"; message Ignored {} message Order { message Line { int64 sku=1; } }`, Type: sr.TypeProtobuf})
	registry := open(t, cfg)
	result, framed, err := registry.DecodePayload(t.Context(), []byte{8, 7}, frame(t, id, []int{1, 0}, nil), "")
	if err != nil || !framed || string(result.JSON) != `{"sku":"7"}` || result.Info.Message != "Order.Line" {
		t.Errorf("%s %+v %v", result.JSON, result.Info, err)
	}
	if result, _, err = registry.DecodePayload(t.Context(), []byte{}, frame(t, id, nil, nil), ""); err != nil || result.Info.Message != "Ignored" {
		t.Errorf("a header without an index: %+v %v", result.Info, err)
	}
}

func TestGUIDHeaderSelectsTheSchema(t *testing.T) {
	const guid = "2f1c2a52-3f0a-4a5e-9a39-0f4c5d2f7b11"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/schemas/guids/"+guid {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"schema":"\"string\"","guid":"` + guid + `"}`))
	}))
	defer server.Close()
	header := []byte{1, 0x2f, 0x1c, 0x2a, 0x52, 0x3f, 0x0a, 0x4a, 0x5e, 0x9a, 0x39, 0x0f, 0x4c, 0x5d, 0x2f, 0x7b, 0x11}
	result, framed, err := open(t, Config{URL: server.URL}).DecodePayload(t.Context(), []byte{4, 'h', 'i'}, header, "")
	if err != nil || !framed || string(result.JSON) != `"hi"` || result.Info.GUID != guid {
		t.Fatalf("%s %+v %v %v", result.JSON, result.Info, framed, err)
	}
}

func TestUnreachableRegistryIsNamedOnce(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	_, _, err := open(t, Config{URL: server.URL}).DecodePayload(t.Context(), frame(t, 5, nil, nil), nil, "")
	if err == nil || !strings.HasPrefix(err.Error(), "could not reach the Schema Registry: dial tcp") || strings.Contains(err.Error(), "/schemas/ids") {
		t.Errorf("%v", err)
	}
}
