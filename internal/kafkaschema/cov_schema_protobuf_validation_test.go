package kafkaschema

import (
	"strings"
	"testing"

	"github.com/bufbuild/protocompile"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func covSchemaProtoCodec(t *testing.T, schema string, refs ...reference) codec {
	t.Helper()
	compiled, err := protobufCodec(t.Context(), schema, refs)
	if err != nil {
		t.Fatalf("protobufCodec() error: %v", err)
	}
	return compiled
}

func covSchemaProtoMessage(t *testing.T, source string) protoreflect.MessageDescriptor {
	t.Helper()
	files := map[string]string{"test.proto": source}
	compiler := protocompile.Compiler{Resolver: protocompile.WithStandardImports(&protocompile.SourceResolver{
		Accessor: protocompile.SourceAccessorFromMap(files),
	})}
	compiled, err := compiler.Compile(t.Context(), "test.proto")
	if err != nil {
		t.Fatalf("compile test descriptor: %v", err)
	}
	return compiled[0].Messages().Get(0)
}

func TestCovSchemaProtobufRejectsMalformedWireAndIndexes(t *testing.T) {
	compiled := covSchemaProtoCodec(t, `syntax="proto3"; package shop; message Order { int64 id=1; }`)
	if result, err := compiled.decodeAs([]byte{0x80}, "Order"); err == nil || !strings.Contains(err.Error(), "does not match shop.Order") {
		t.Fatalf("decodeAs() result = %+v, error %v", result, err)
	}
	for _, payload := range []message{{index: []byte{0x80}}, {body: []byte{0x80}}} {
		if _, err := compiled.decode(payload); err == nil || !strings.Contains(err.Error(), "no valid Protobuf message index") {
			t.Errorf("decode(%v) error = %v", payload, err)
		}
	}
	if _, err := compiled.decodeAs(nil, "Missing"); err == nil || !strings.Contains(err.Error(), "no message Missing") {
		t.Errorf("decodeAs(Missing) error = %v", err)
	}
	if _, err := compiled.example("Missing"); err == nil || !strings.Contains(err.Error(), "no message Missing") {
		t.Errorf("example(Missing) error = %v", err)
	}

	empty := covSchemaProtoCodec(t, `syntax="proto3";`)
	if _, err := empty.example(""); err == nil || !strings.Contains(err.Error(), "no message at index") {
		t.Errorf("empty schema example() error = %v", err)
	}
}

func TestCovSchemaProtobufUnknownFieldsAreDistinctAndBounded(t *testing.T) {
	appendField := func(raw []byte, number int) []byte {
		raw = protowire.AppendTag(raw, protowire.Number(number), protowire.VarintType)
		return protowire.AppendVarint(raw, 1)
	}
	var raw []byte
	for _, number := range []int{7, 7, 8, 9, 10, 11, 12} {
		raw = appendField(raw, number)
	}
	if got := unknownFields(raw); got != "7, 8, 9, 10, 11" {
		t.Fatalf("unknownFields() = %q", got)
	}
	truncated := appendField(nil, 3)
	truncated = append(truncated, 0x80)
	if got := unknownFields(truncated); got != "3" {
		t.Fatalf("unknownFields(truncated) = %q, want field 3", got)
	}
	if got := unknownFields([]byte{0x80}); got != "" {
		t.Fatalf("unknownFields(malformed) = %q, want empty", got)
	}

	compiled := covSchemaProtoCodec(t, `syntax="proto3"; package shop; message Order { int64 id=1; }`)
	body := appendField(nil, 7)
	body = appendField(body, 7)
	body = appendField(body, 8)
	result, err := compiled.decodeAs(body, "Order")
	if err != nil {
		t.Fatal(err)
	}
	if result.Mismatch != "shop.Order has no field 7, 8" {
		t.Fatalf("Mismatch = %q", result.Mismatch)
	}
}

func TestCovSchemaProtobufRejectsMalformedAnyDuringJSONConversion(t *testing.T) {
	compiled := covSchemaProtoCodec(t, `syntax="proto3"; package shop;
		import "google/protobuf/any.proto";
		message Order { int64 id=1; }
		message Envelope { google.protobuf.Any payload=1; }`)
	anyBody := protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), []byte("type.googleapis.com/shop.Order"))
	anyBody = protowire.AppendBytes(protowire.AppendTag(anyBody, 2, protowire.BytesType), []byte{0x80})
	body := protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), anyBody)
	result, err := compiled.decodeAs(body, "Envelope")
	if err == nil {
		t.Fatalf("decodeAs() accepted malformed Any: %+v", result)
	}
	if result.Info.Message != "shop.Envelope" {
		t.Fatalf("result info = %+v, want shop.Envelope", result.Info)
	}
}

func TestCovSchemaProtobufPayloadExampleRejectsRequiredRecursion(t *testing.T) {
	descriptor := covSchemaProtoMessage(t, `syntax="proto2"; package shop; message Node { required Node next=1; }`)
	if _, err := ProtobufPayloadExample(descriptor); err == nil {
		t.Fatal("ProtobufPayloadExample() accepted a required recursive field with no value")
	}
}

func TestCovSchemaProtobufPayloadExample(t *testing.T) {
	descriptor := covSchemaProtoMessage(t, `syntax="proto3"; package shop;
		message Order {
			int64 id=1;
			repeated string tags=2;
			optional bool active=3;
			oneof payment { string card=4; int32 cash=5; }
			message Line { string sku=1; }
			repeated Line lines=6;
			map<string, int32> counts=7;
		}`)
	got, err := ProtobufPayloadExample(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"0","tags":[""],"active":false,"card":"","lines":[{"sku":""}],"counts":{"":0}}`
	if got != want {
		t.Fatalf("ProtobufPayloadExample() = %s, want %s", got, want)
	}
}
