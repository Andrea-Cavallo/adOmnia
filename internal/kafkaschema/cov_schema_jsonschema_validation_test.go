package kafkaschema

import (
	"errors"
	"strings"
	"testing"
)

func covSchemaJSONCodec(t *testing.T, schema string, refs ...reference) codec {
	t.Helper()
	compiled, err := jsonSchemaCodec(schema, refs)
	if err != nil {
		t.Fatalf("jsonSchemaCodec() error: %v", err)
	}
	return compiled
}

func TestCovSchemaJSONSchemaResolvesLocalReferences(t *testing.T) {
	compiled := covSchemaJSONCodec(t,
		`{"$id":"https://schema-registry.invalid/schemas/root.json","type":"object","required":["item"],"properties":{"item":{"$ref":"defs/item.json"}}}`,
		reference{name: "defs/item.json", schema: `{"type":"object","required":["sku"],"properties":{"sku":{"type":"integer"}}}`},
	)
	const input = ` { "item": { "sku": 1 } } `
	encoded, err := compiled.encode(input, "")
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded.payload) != input {
		t.Fatalf("encode payload = %q, want original input %q", encoded.payload, input)
	}
	result, err := compiled.decode(message{body: []byte(input)})
	if err != nil {
		t.Fatal(err)
	}
	if result.Mismatch != "" || string(result.JSON) != `{"item":{"sku":1}}` {
		t.Fatalf("decode result = %+v", result)
	}

	bad, err := compiled.decode(message{body: []byte(`{"item":{}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bad.Mismatch, "item") || !strings.Contains(bad.Mismatch, "sku") {
		t.Fatalf("mismatch = %q, want nested item and sku", bad.Mismatch)
	}
	if _, err := compiled.encode(`{"item":{}}`, ""); err == nil || !strings.Contains(err.Error(), "sku") {
		t.Fatalf("encode() error = %v, want sku validation failure", err)
	}
}

func TestCovSchemaJSONSchemaAcceptsBooleanDocuments(t *testing.T) {
	t.Run("true accepts and compacts JSON", func(t *testing.T) {
		compiled := covSchemaJSONCodec(t, `true`)
		if _, err := compiled.encode(` {"a":1} `, ""); err != nil {
			t.Fatal(err)
		}
		result, err := compiled.decode(message{body: []byte(` {"a":1} `)})
		if err != nil || result.Mismatch != "" || string(result.JSON) != `{"a":1}` {
			t.Fatalf("decode result = %+v, error %v", result, err)
		}
	})
	t.Run("false reports a mismatch", func(t *testing.T) {
		compiled := covSchemaJSONCodec(t, `false`)
		result, err := compiled.decode(message{body: []byte(`{}`)})
		if err != nil {
			t.Fatal(err)
		}
		if result.Mismatch == "" {
			t.Fatal("false schema accepted an object")
		}
		if _, err := compiled.encode(`{}`, ""); err == nil {
			t.Fatal("false schema encoded an object")
		}
	})
}

func TestCovSchemaJSONSchemaRejectsInvalidSchemas(t *testing.T) {
	tests := []struct {
		name   string
		schema string
		refs   []reference
		want   string
	}{
		{name: "malformed root", schema: `{`, want: "unexpected EOF"},
		{name: "invalid root keyword", schema: `{"type":"unknown"}`, want: "not valid against metaschema"},
		{name: "null root", schema: `null`, want: "jsonschema"},
		{name: "metaschema resource collision", schema: `{"$id":"https://json-schema.org/draft/2020-12/schema"}`, want: "already exists"},
		{name: "malformed reference", schema: `{}`, refs: []reference{{name: "bad.json", schema: `{`}}, want: "reference bad.json"},
		{name: "invalid reference URL", schema: `{}`, refs: []reference{{name: "%", schema: `true`}}, want: "reference %"},
		{name: "duplicate reference resource", schema: `{}`, refs: []reference{{name: "dup.json", schema: `true`}, {name: "dup.json", schema: `true`}}, want: "already exists"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := jsonSchemaCodec(test.schema, test.refs); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("jsonSchemaCodec() error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestCovSchemaJSONSchemaRejectsMalformedPayloads(t *testing.T) {
	compiled := covSchemaJSONCodec(t, `{}`)
	for _, input := range []string{`{`, `{} {}`} {
		if _, err := compiled.decode(message{body: []byte(input)}); err == nil {
			t.Errorf("decode(%q) accepted malformed JSON", input)
		}
		if _, err := compiled.encode(input, ""); err == nil {
			t.Errorf("encode(%q) accepted malformed JSON", input)
		}
	}
	if _, err := compiled.decode(message{body: []byte(`{`)}); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("decode() error = %v, want readable JSON error", err)
	}
}

func TestCovSchemaJSONSchemaFormatsMismatchCauses(t *testing.T) {
	if got := DescribeSchemaMismatch(errors.New("plain failure")); got != "plain failure" {
		t.Fatalf("DescribeSchemaMismatch() = %q", got)
	}

	t.Run("anyOf uses readable separator", func(t *testing.T) {
		compiled := covSchemaJSONCodec(t, `{"anyOf":[{"type":"string"},{"type":"integer"}]}`)
		result, err := compiled.decode(message{body: []byte(`true`)})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result.Mismatch, " or ") || strings.Contains(result.Mismatch, "; ") {
			t.Fatalf("mismatch = %q, want anyOf causes separated by or", result.Mismatch)
		}
	})

	t.Run("duplicate causes are emitted once", func(t *testing.T) {
		compiled := covSchemaJSONCodec(t, `{"anyOf":[{"type":"string"},{"type":"string"}]}`)
		result, err := compiled.decode(message{body: []byte(`true`)})
		if err != nil {
			t.Fatal(err)
		}
		if result.Mismatch == "" || strings.Contains(result.Mismatch, " or ") || strings.Contains(result.Mismatch, "; ") {
			t.Fatalf("mismatch = %q, want one deduplicated cause", result.Mismatch)
		}
	})
}
