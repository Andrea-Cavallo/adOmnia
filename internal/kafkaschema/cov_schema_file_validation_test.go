package kafkaschema

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCovSchemaFileValidationAndDescription(t *testing.T) {
	root := schemaFiles(t, map[string]string{
		"order.avsc":    `{"type":"record","name":"Order","fields":[{"name":"id","type":"long"}]}`,
		"several.proto": `syntax="proto3"; message A { int64 id=1; } message B { string name=1; }`,
	})
	avroFile := openFile(t, filepath.Join(root, "order.avsc"))
	if err := avroFile.ValidateSchema(""); err != nil {
		t.Fatalf("ValidateSchema() error: %v", err)
	}
	details, err := avroFile.DescribeSchema("")
	if err != nil {
		t.Fatal(err)
	}
	if details.Type != "AVRO" || len(details.Versions) != 0 || details.Example == "" {
		t.Fatalf("DescribeSchema() = %+v", details)
	}
	if _, err := avroFile.EncodePayload(details.Example, ""); err != nil {
		t.Fatalf("described example does not encode: %v", err)
	}
	if _, err := avroFile.EncodePayload(`{"id":"bad"}`, ""); err == nil || !strings.Contains(err.Error(), "does not match order.avsc") {
		t.Fatalf("EncodePayload() error = %v", err)
	}
	if _, err := avroFile.DecodePayload(frame(t, 42, nil, []byte{0x80}), ""); err == nil {
		t.Fatal("DecodePayload() accepted a truncated framed value")
	}

	protoFile := openFile(t, filepath.Join(root, "several.proto"))
	if err := protoFile.ValidateSchema(""); err == nil || !strings.Contains(err.Error(), "choose A or B") {
		t.Fatalf("ValidateSchema() error = %v", err)
	}
	if err := protoFile.ValidateSchema(" B "); err != nil {
		t.Fatalf("ValidateSchema(B) error: %v", err)
	}
	protoDetails, err := protoFile.DescribeSchema("B")
	if err != nil {
		t.Fatal(err)
	}
	if protoDetails.Type != "PROTOBUF" || len(protoDetails.Messages) != 2 || !strings.Contains(protoDetails.Example, "name") {
		t.Fatalf("DescribeSchema(B) = %+v", protoDetails)
	}
	if _, err := protoFile.EncodePayload(`{}`, ""); err == nil || !strings.Contains(err.Error(), "choose A or B") {
		t.Fatalf("EncodePayload() error = %v", err)
	}
	if _, err := protoFile.DecodePayload([]byte{0, 0, 0, 0, 42, 0x80}, "B"); err == nil || !strings.Contains(err.Error(), "no valid Protobuf message index") {
		t.Fatalf("DecodePayload() error = %v", err)
	}
}

func TestCovSchemaFileRejectsDirectoriesAndOversizedFiles(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "directory.avsc")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	oversized := filepath.Join(root, "oversized.avsc")
	if err := os.WriteFile(oversized, []byte(`"string"`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(oversized, maxSchemaBytes+1); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{directory, oversized} {
		if _, err := OpenSchemaFile(t.Context(), name); err == nil || !strings.Contains(err.Error(), "must be a regular file under 4 MiB") {
			t.Errorf("OpenSchemaFile(%s) error = %v", filepath.Base(name), err)
		}
	}
}

func TestCovSchemaProtoFilesRejectsUnsafeImports(t *testing.T) {
	open := protoFiles(t.TempDir())
	for _, name := range []string{"/absolute.proto", "../outside.proto", "schema.txt"} {
		if _, err := open(name); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("open(%q) error = %v, want os.ErrNotExist", name, err)
		}
	}

	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "bad.proto"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := protoFiles(root)("bad.proto"); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("open(directory) error = %v", err)
	}
}

func TestCovSchemaProtoFileUsesBundledImports(t *testing.T) {
	root := schemaFiles(t, map[string]string{
		"order.proto": `syntax="proto3"; package shop;
			import "confluent/type/decimal.proto";
			message Order { confluent.type.Decimal total=1; }`,
	})
	file := openFile(t, filepath.Join(root, "order.proto"))
	if err := file.ValidateSchema(""); err != nil {
		t.Fatal(err)
	}
	payload, err := file.EncodePayload(`{"total":{"value":"AQI=","precision":3,"scale":1}}`, "")
	if err != nil {
		t.Fatal(err)
	}
	result, err := file.DecodePayload(payload, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(result.JSON), `"precision":3`) || !strings.Contains(string(result.JSON), `"scale":1`) {
		t.Fatalf("DecodePayload() = %s", result.JSON)
	}
}

func TestCovSchemaAvroFileResolvesMapAndSharedSiblingTypes(t *testing.T) {
	root := schemaFiles(t, map[string]string{
		"order.avsc": `{"type":"record","name":"Order","fields":[
			{"name":"items","type":{"type":"map","values":"A"}},
			{"name":"primary","type":{"type":"B"}}]}`,
		"types.avsc": `{"type":"record","name":"A","fields":[
			{"name":"b","type":{"type":"record","name":"B","fields":[{"name":"name","type":"string"}]}}]}`,
	})
	if err := os.Mkdir(filepath.Join(root, "ignored.avsc"), 0o700); err != nil {
		t.Fatal(err)
	}
	file := openFile(t, filepath.Join(root, "order.avsc"))
	const input = `{"items":{"x":{"b":{"name":"nested"}}},"primary":{"name":"direct"}}`
	payload, err := file.EncodePayload(input, "")
	if err != nil {
		t.Fatal(err)
	}
	result, err := file.DecodePayload(payload, "")
	if err != nil {
		t.Fatal(err)
	}
	if string(result.JSON) != input {
		t.Fatalf("round trip = %s, want %s", result.JSON, input)
	}
}

func TestCovSchemaAvroFileLimitsSiblingSearch(t *testing.T) {
	root := t.TempDir()
	rootSchema := filepath.Join(root, "root.avsc")
	if err := os.WriteFile(rootSchema, []byte(`{"type":"record","name":"Root","fields":[{"name":"value","type":"Missing"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range maxSiblingFiles {
		name := filepath.Join(root, fmt.Sprintf("sibling-%03d.avsc", i))
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := OpenSchemaFile(t.Context(), rootSchema); err == nil || !strings.Contains(err.Error(), "more than 500 .avsc files") {
		t.Fatalf("OpenSchemaFile() error = %v", err)
	}
}
