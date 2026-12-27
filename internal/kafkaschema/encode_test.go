package kafkaschema

import (
	"bytes"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/sr"
)

const everyAvroType = `{"type":"record","name":"Everything","namespace":"shop","fields":[
{"name":"id","type":"long"},{"name":"small","type":"int"},{"name":"flag","type":"boolean"},
{"name":"ratio","type":"double"},{"name":"single","type":"float"},{"name":"name","type":"string"},
{"name":"raw","type":"bytes"},{"name":"mac","type":{"type":"fixed","name":"Mac","size":3}},
{"name":"state","type":{"type":"enum","name":"State","symbols":["NEW","PAID"]}},
{"name":"total","type":{"type":"bytes","logicalType":"decimal","precision":10,"scale":2}},
{"name":"fixedTotal","type":{"type":"fixed","name":"Dec","size":8,"logicalType":"decimal","precision":10,"scale":3}},
{"name":"day","type":{"type":"int","logicalType":"date"}},
{"name":"at","type":{"type":"long","logicalType":"timestamp-micros"}},
{"name":"local","type":{"type":"long","logicalType":"local-timestamp-millis"}},
{"name":"clock","type":{"type":"int","logicalType":"time-millis"}},
{"name":"uid","type":{"type":"string","logicalType":"uuid"}},
{"name":"span","type":{"type":"fixed","name":"Span","size":12,"logicalType":"duration"}},
{"name":"note","type":["null","string"],"default":null},
{"name":"mix","type":["null","string","long","State"]},
{"name":"tags","type":{"type":"map","values":"long"}},
{"name":"items","type":{"type":"array","items":{"type":"record","name":"Item","fields":[{"name":"sku","type":"string"},{"name":"parent","type":["null","Item"]}]}}},
{"name":"level","type":"int","default":3}]}`

const everyAvroValue = `{"id":9007199254740993,"small":-5,"flag":true,"ratio":0.1,"single":1.5,"name":"<é>","raw":"/wE=","mac":"AQID","state":"PAID","total":"-12.34","fixedTotal":"0.500","day":"2024-02-29","at":"2024-12-21T10:00:00.123456Z","local":"2024-12-21T10:00:00.5","clock":"23:59:59.999","uid":"2f1c2a52-3f0a-4a5e-9a39-0f4c5d2f7b11","span":{"months":1,"days":2,"milliseconds":3},"note":"hi","mix":{"shop.State":"NEW"},"tags":{"a":1},"items":[{"sku":"x","parent":{"sku":"y","parent":null}}],"level":7}`

func TestShownAvroIsSentBackUnchanged(t *testing.T) {
	fake, cfg := testRegistry(t)
	register(t, fake, "orders-value", sr.Schema{Schema: everyAvroType, Type: sr.TypeAvro})
	registry := open(t, cfg)
	selection := Selection{Subject: "orders-value"}
	first, info, err := registry.EncodePayload(t.Context(), "AVRO", everyAvroValue, selection)
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != 1 || info.Message != "shop.Everything" {
		t.Errorf("%+v", info)
	}
	shown, _, err := registry.DecodePayload(t.Context(), first, nil, "orders-value")
	if err != nil || string(shown.JSON) != everyAvroValue {
		t.Fatalf("%v\ngot  %s\nwant %s", err, shown.JSON, everyAvroValue)
	}
	second, _, err := registry.EncodePayload(t.Context(), "AVRO", string(shown.JSON), selection)
	if err != nil || !bytes.Equal(first, second) {
		t.Errorf("%v\n%x\n%x", err, first, second)
	}
	details, err := registry.DescribeSchema(t.Context(), selection)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := registry.EncodePayload(t.Context(), "AVRO", details.Example, selection); err != nil {
		t.Errorf("the example cannot be sent: %v\n%s", err, details.Example)
	}
}

func TestAvroErrorsNameTheField(t *testing.T) {
	fake, cfg := testRegistry(t)
	register(t, fake, "orders-value", sr.Schema{Schema: `{"type":"record","name":"Order","fields":[{"name":"id","type":"int"},
{"name":"total","type":{"type":"bytes","logicalType":"decimal","precision":4,"scale":2},"default":""},
{"name":"at","type":{"type":"long","logicalType":"timestamp-millis"},"default":0},
{"name":"mix","type":["null","string",{"type":"enum","name":"State","symbols":["NEW"]}],"default":null},
{"name":"lines","type":{"type":"array","items":{"type":"record","name":"Line","fields":[{"name":"sku","type":"string"}]}},"default":[]}]}`, Type: sr.TypeAvro})
	registry := open(t, cfg)
	for input, want := range map[string]string{
		`{"id":1,"lines":[{"sku":1}]}`: "lines[0].sku: expected a string, got a number",
		`{}`:                           "id: this field is required",
		`{"id":1,"oops":2}`:            "oops: Order has no such field",
		`{"id":3000000000}`:            "id: 3000000000 is not a whole number that fits int",
		`{"id":1.5}`:                   "id: 1.5 is not a whole number",
		`{"id":1,"total":"1.234"}`:     "total: 1.234 has more than 2 decimal places",
		`{"id":1,"total":"12345.00"}`:  "total",
		`{"id":1,"at":"yesterday"}`:    "at: expected a value such as",
		`{"id":1,"at":"2024-12-21T10:00:00.123456Z"}`: "at: \"2024-12-21T10:00:00.123456Z\" is more precise than",
		`{"id":1,"mix":"NEW"}`:                        "mix: the value fits several types",
		`{"id":1,"mix":5}`:                            "mix: expected string or State",
		`{"id":1} {}`:                                 "must be valid JSON",
		`{"id":`:                                      "must be valid JSON",
	} {
		if _, _, err := registry.EncodePayload(t.Context(), "AVRO", input, Selection{Subject: "orders-value"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", input, err, want)
		}
	}
	framed, _, err := registry.EncodePayload(t.Context(), "AVRO", `{"id":1}`, Selection{Subject: "orders-value"})
	if err != nil {
		t.Fatal(err)
	}
	if shown, _, err := registry.DecodePayload(t.Context(), framed, nil, ""); err != nil || string(shown.JSON) != `{"id":1,"total":"0.00","at":"1970-01-01T00:00:00Z","mix":null,"lines":[]}` {
		t.Errorf("defaults: %s %v", shown.JSON, err)
	}
}

func TestAvroStringKeysNeedNoQuotes(t *testing.T) {
	fake, cfg := testRegistry(t)
	register(t, fake, "orders-key", sr.Schema{Schema: `"string"`, Type: sr.TypeAvro})
	registry := open(t, cfg)
	for input, want := range map[string]string{`o-17`: `"o-17"`, `"o-17"`: `"o-17"`, `17`: `"17"`} {
		framed, _, err := registry.EncodePayload(t.Context(), "AVRO", input, Selection{Subject: "orders-key"})
		if err != nil {
			t.Fatal(err)
		}
		if shown, _, _ := registry.DecodePayload(t.Context(), framed, nil, ""); string(shown.JSON) != want {
			t.Errorf("%s became %s", input, shown.JSON)
		}
	}
}

func TestProtobufIsSentBackUnchanged(t *testing.T) {
	fake, cfg := testRegistry(t)
	register(t, fake, "orders-value", sr.Schema{Schema: `syntax="proto3"; package shop; import "google/protobuf/timestamp.proto"; import "google/protobuf/any.proto"; import "google/protobuf/struct.proto";
message Ignored {}
message Order { message Line { int64 sku=1; Line parent=2; }
 int64 id=1; google.protobuf.Timestamp at=2; repeated Line lines=3; map<string, Line> by=4; oneof pay { string card=5; int32 cash=6; } optional int32 level=7; google.protobuf.Any any=8; google.protobuf.Struct extra=9; bytes raw=10; }`, Type: sr.TypeProtobuf})
	registry := open(t, cfg)
	selection := Selection{Subject: "orders-value", Message: "Order"}
	first, info, err := registry.EncodePayload(t.Context(), "PROTOBUF", `{"id":"9007199254740993","at":"2024-12-21T10:00:00Z","lines":[{"sku":1}],"cash":3,"level":0,"raw":"/wE="}`, selection)
	if err != nil || info.Message != "shop.Order" {
		t.Fatal(info, err)
	}
	shown, _, err := registry.DecodePayload(t.Context(), first, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := registry.EncodePayload(t.Context(), "PROTOBUF", string(shown.JSON), selection)
	if err != nil || !bytes.Equal(first, second) {
		t.Errorf("%v\n%x\n%x", err, first, second)
	}
	nested, _, err := registry.EncodePayload(t.Context(), "PROTOBUF", `{"sku":"7"}`, Selection{Subject: "orders-value", Message: "shop.Order.Line"})
	if err != nil {
		t.Fatal(err)
	}
	if shown, _, _ := registry.DecodePayload(t.Context(), nested, nil, ""); shown.Info.Message != "shop.Order.Line" || string(shown.JSON) != `{"sku":"7"}` {
		t.Errorf("%s %+v", shown.JSON, shown.Info)
	}
	details, err := registry.DescribeSchema(t.Context(), selection)
	if err != nil || strings.Join(details.Messages, " ") != "shop.Ignored shop.Order shop.Order.Line" {
		t.Fatalf("%+v %v", details, err)
	}
	if _, _, err := registry.EncodePayload(t.Context(), "PROTOBUF", details.Example, selection); err != nil || !strings.Contains(details.Example, `"card"`) {
		t.Errorf("the example cannot be sent: %v\n%s", err, details.Example)
	}
	for message, want := range map[string]string{"Order": "unknown field \"oops\"", "Missing": "no message Missing"} {
		if _, _, err := registry.EncodePayload(t.Context(), "PROTOBUF", `{"oops":1}`, Selection{Subject: "orders-value", Message: message}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", message, err)
		}
	}
}

func TestSchemaSelection(t *testing.T) {
	fake, cfg := testRegistry(t)
	register(t, fake, "items-value", sr.Schema{Schema: `{"required":["id"]}`, Type: sr.TypeJSON})
	second := register(t, fake, "items-value", sr.Schema{Schema: `{"required":["id"],"title":"two"}`, Type: sr.TypeJSON})
	registry := open(t, cfg)
	framed, info, err := registry.EncodePayload(t.Context(), "JSON", `{"id": 1}`, Selection{Subject: "items-value"})
	if err != nil || info.ID != second || string(framed[5:]) != `{"id": 1}` {
		t.Errorf("%q %+v %v", framed, info, err)
	}
	if _, info, err := registry.EncodePayload(t.Context(), "JSON", `{"id":1}`, Selection{Subject: "items-value", Version: "1"}); err != nil || info.Version != 1 {
		t.Errorf("%+v %v", info, err)
	}
	for _, test := range []struct{ kind, text, subject, version, want string }{
		{"JSON", `{}`, "items-value", "", "id"},
		{"AVRO", `{}`, "items-value", "", "type JSON Schema, not Avro"},
		{"JSON", `{}`, "items-value", "9", "no version 9 of items-value"},
		{"JSON", `{}`, "missing", "", "no subject missing"},
		{"JSON", `{}`, "items-value", "new", "must be a number or latest"},
	} {
		if _, _, err := registry.EncodePayload(t.Context(), test.kind, test.text, Selection{Subject: test.subject, Version: test.version}); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%+v: %v", test, err)
		}
	}
	details, err := registry.DescribeSchema(t.Context(), Selection{Subject: "items-value"})
	if err != nil || len(details.Versions) != 2 || details.Schema == "" {
		t.Errorf("%+v %v", details, err)
	}
}
