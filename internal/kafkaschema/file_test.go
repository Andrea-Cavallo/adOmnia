package kafkaschema

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func schemaFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, source := range files {
		target := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func openFile(t *testing.T, name string) *File {
	t.Helper()
	file, err := OpenSchemaFile(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestProtoFileResolvesImportsFromParentFolders(t *testing.T) {
	root := schemaFiles(t, map[string]string{
		"proto/shop/order.proto":   `syntax="proto3"; package shop; import "shop/money.proto"; import "local.proto"; import "google/protobuf/timestamp.proto"; message Order { message Nested {} int64 id=1; Money total=2; Local local=3; google.protobuf.Timestamp at=4; }`,
		"proto/shop/money.proto":   `syntax="proto3"; package shop; message Money { int64 units=1; }`,
		"proto/shop/local.proto":   `syntax="proto3"; package shop; message Local { string name=1; }`,
		"proto/shop/several.proto": `syntax="proto3"; message A { int64 id=1; } message B { string name=1; int64 extra=2; }`,
		"proto/shop/broken.proto":  `syntax="proto3"; import "nowhere.proto"; message A {}`,
	})
	order := openFile(t, filepath.Join(root, "proto/shop/order.proto"))
	const text = `{"id":"17","total":{"units":"5"},"local":{"name":"x"},"at":"2024-12-21T10:00:00Z"}`
	payload, err := order.EncodePayload(text, "")
	if err != nil {
		t.Fatal(err)
	}
	if payload[0] == 0 {
		t.Error("a file schema added a registry header")
	}
	for name, data := range map[string][]byte{"bare": payload, "framed": frame(t, 42, []int{0}, payload)} {
		result, err := order.DecodePayload(data, "")
		if err != nil || string(result.JSON) != text || result.Info != (Info{Type: "PROTOBUF", Message: "shop.Order", File: "order.proto"}) {
			t.Errorf("%s: %s %+v %v", name, result.JSON, result.Info, err)
		}
	}
	several := openFile(t, filepath.Join(root, "proto/shop/several.proto"))
	if _, err := several.DecodePayload([]byte{8, 1}, ""); err == nil || !strings.Contains(err.Error(), "choose A or B") {
		t.Errorf("%v", err)
	}
	if details, err := several.DescribeSchema(""); err != nil || len(details.Messages) != 2 || details.Example != "" {
		t.Errorf("%+v %v", details, err)
	}
	mixed, err := several.EncodePayload(`{"name":"x","extra":1}`, "B")
	if err != nil {
		t.Fatal(err)
	}
	if result, err := several.DecodePayload(append(mixed, 24, 1), "B"); err != nil || result.Mismatch != "B has no field 3" {
		t.Errorf("%+v %v", result, err)
	}
	if _, err := OpenSchemaFile(t.Context(), filepath.Join(root, "proto/shop/broken.proto")); err == nil || !strings.Contains(err.Error(), "nowhere.proto") {
		t.Errorf("%v", err)
	}
}

func TestAvroFileFindsTypesInSiblingFiles(t *testing.T) {
	root := schemaFiles(t, map[string]string{
		"[v1]/order.avsc":   `{"type":"record","name":"Order","namespace":"shop","fields":[{"name":"id","type":"long"},{"name":"lines","type":{"type":"array","items":"Line"}}]}`,
		"[v1]/line.avsc":    `{"type":"record","name":"Line","namespace":"shop","fields":[{"name":"price","type":["null","shop.money.Money"]}]}`,
		"[v1]/money.avsc":   `{"type":"record","name":"shop.money.Money","fields":[{"name":"units","type":"int"}]}`,
		"[v1]/other.avsc":   `not json`,
		"[v1]/missing.avsc": `{"type":"record","name":"M","fields":[{"name":"x","type":"Nowhere"}]}`,
		"[v1]/loop.avsc":    `{"type":"record","name":"L","fields":[{"name":"x","type":"L2"}]}`,
		"[v1]/loop2.avsc":   `{"type":"record","name":"L2","fields":[{"name":"x","type":"L3"}]}`,
		"[v1]/loop3.avsc":   `{"type":"record","name":"L3","fields":[{"name":"x","type":["null","L2"]}]}`,
	})
	order := openFile(t, filepath.Join(root, "[v1]/order.avsc"))
	for _, text := range []string{`{"id":17,"lines":[{"price":{"units":5}},{"price":null}]}`, `{"id":0,"lines":[]}`} {
		payload, err := order.EncodePayload(text, "")
		if err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string][]byte{"bare": payload, "framed": frame(t, 42, nil, payload)} {
			if result, err := order.DecodePayload(data, ""); err != nil || string(result.JSON) != text {
				t.Errorf("%s: %s %v", name, result.JSON, err)
			}
		}
		again, err := order.EncodePayload(text, "")
		if err != nil || !bytes.Equal(payload, again) {
			t.Errorf("%v", err)
		}
	}
	for file, want := range map[string]string{"missing": "type Nowhere is not defined", "loop": "refers back to itself", "other": "invalid character", "absent": "does not exist"} {
		if _, err := OpenSchemaFile(t.Context(), filepath.Join(root, "[v1]", file+".avsc")); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", file, err)
		}
	}
	if _, err := OpenSchemaFile(t.Context(), filepath.Join(root, "schema.json")); err == nil {
		t.Error("a JSON file was taken for Avro")
	}
}

func TestAvroFileKeepsBareValuesThatStartWithZero(t *testing.T) {
	root := schemaFiles(t, map[string]string{"zeros.avsc": `{"type":"record","name":"Z","fields":[{"name":"a","type":"int"},{"name":"b","type":"int"},{"name":"c","type":"int"},{"name":"d","type":"int"},{"name":"e","type":"int"},{"name":"f","type":"int"}]}`})
	file := openFile(t, filepath.Join(root, "zeros.avsc"))
	const text = `{"a":0,"b":0,"c":0,"d":0,"e":3,"f":4}`
	payload, err := file.EncodePayload(text, "")
	if err != nil {
		t.Fatal(err)
	}
	if result, err := file.DecodePayload(payload, ""); err != nil || string(result.JSON) != text {
		t.Errorf("%s %v", result.JSON, err)
	}
}
