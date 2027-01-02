package kafkaschema

import (
	"strings"
	"testing"
)

func covSchemaAvroCodec(t *testing.T, schema string, refs ...reference) codec {
	t.Helper()
	compiled, err := avroCodec(schema, refs)
	if err != nil {
		t.Fatalf("avroCodec() error: %v", err)
	}
	return compiled
}

func covSchemaAvroRoundTrip(t *testing.T, compiled codec, input string) string {
	t.Helper()
	encoded, err := compiled.encode(input, "")
	if err != nil {
		t.Fatalf("encode(%s) error: %v", input, err)
	}
	result, err := compiled.decode(message{body: encoded.payload})
	if err != nil {
		t.Fatalf("decode(encode(%s)) error: %v", input, err)
	}
	return string(result.JSON)
}

func TestCovSchemaAvroRejectsInvalidContainerShapes(t *testing.T) {
	const record = `{"type":"record","name":"Item","fields":[{"name":"value","type":"int"}]}`
	tests := []struct {
		name   string
		schema string
		input  string
		want   string
	}{
		{name: "root error has no field prefix", schema: `"int"`, input: `"wrong"`, want: "expected a whole number, got a string"},
		{name: "null kind", schema: `"boolean"`, input: `null`, want: "expected a boolean, got null"},
		{name: "boolean kind", schema: `"null"`, input: `true`, want: "expected null, got a boolean"},
		{name: "array kind", schema: `"boolean"`, input: `[]`, want: "expected a boolean, got an array"},
		{name: "object kind", schema: `"int"`, input: `{}`, want: "expected a whole number, got an object"},
		{name: "record requires object", schema: record, input: `[]`, want: "expected an object for Item, got an array"},
		{name: "array requires array", schema: `{"type":"array","items":"int"}`, input: `{}`, want: "expected an array, got an object"},
		{name: "array error includes index", schema: `{"type":"array","items":"int"}`, input: `[0,"bad"]`, want: "[1]: expected a whole number, got a string"},
		{name: "map requires object", schema: `{"type":"map","values":"int"}`, input: `[]`, want: "expected an object, got an array"},
		{name: "map error includes key", schema: `{"type":"map","values":"int"}`, input: `{"key":"bad"}`, want: "key: expected a whole number, got a string"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			compiled := covSchemaAvroCodec(t, test.schema)
			if _, err := compiled.encode(test.input, ""); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("encode() error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestCovSchemaAvroRejectsInvalidScalarValues(t *testing.T) {
	const enum = `{"type":"enum","name":"State","symbols":["NEW","PAID"]}`
	const fixed = `{"type":"fixed","name":"Mac","size":3}`
	const textRecord = `{"type":"record","name":"Text","fields":[{"name":"value","type":"string"}]}`
	const uuidRecord = `{"type":"record","name":"UUIDValue","fields":[{"name":"value","type":{"type":"string","logicalType":"uuid"}}]}`
	tests := []struct {
		name   string
		schema string
		input  string
		want   string
	}{
		{name: "boolean rejects number", schema: `"boolean"`, input: `0`, want: "expected a boolean, got a number"},
		{name: "integer rejects boolean", schema: `"int"`, input: `true`, want: "expected a whole number, got a boolean"},
		{name: "long rejects overflow", schema: `"long"`, input: `9223372036854775808`, want: "9223372036854775808 is not a whole number that fits long"},
		{name: "double rejects boolean", schema: `"double"`, input: `true`, want: "expected a number, got a boolean"},
		{name: "double rejects overflow", schema: `"double"`, input: `1e9999`, want: "1e9999 does not fit double"},
		{name: "nested string rejects number", schema: textRecord, input: `{"value":1}`, want: "value: expected a string, got a number"},
		{name: "enum rejects number", schema: enum, input: `1`, want: "expected one of NEW, PAID, got a number"},
		{name: "enum rejects unknown symbol", schema: enum, input: `"OLD"`, want: `"OLD" is not one of NEW, PAID`},
		{name: "bytes reject number", schema: `"bytes"`, input: `1`, want: "expected a base64 string, got a number"},
		{name: "bytes reject invalid base64", schema: `"bytes"`, input: `"%%"`, want: "expected a base64 string"},
		{name: "fixed rejects invalid base64", schema: fixed, input: `"%%"`, want: "expected a base64 string"},
		{name: "fixed rejects wrong size", schema: fixed, input: `"AQI="`, want: "expected 3 bytes, got 2"},
		{name: "uuid rejects number", schema: uuidRecord, input: `{"value":1}`, want: "value: expected a UUID, got a number"},
		{name: "time rejects boolean", schema: `{"type":"long","logicalType":"timestamp-millis"}`, input: `true`, want: "expected a date or time, got a boolean"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			compiled := covSchemaAvroCodec(t, test.schema)
			if _, err := compiled.encode(test.input, ""); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("encode() error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestCovSchemaAvroRoundTripsSpecialFloats(t *testing.T) {
	for _, schema := range []string{`"float"`, `"double"`} {
		for _, input := range []string{`"NaN"`, `"Infinity"`, `"-Infinity"`} {
			t.Run(schema+"_"+input, func(t *testing.T) {
				compiled := covSchemaAvroCodec(t, schema)
				if got := covSchemaAvroRoundTrip(t, compiled, input); got != input {
					t.Fatalf("round trip = %s, want %s", got, input)
				}
			})
		}
	}
}

func TestCovSchemaAvroRoundTripsLogicalValues(t *testing.T) {
	tests := []struct {
		name   string
		schema string
		input  string
		want   string
	}{
		{name: "pre epoch date text", schema: `{"type":"int","logicalType":"date"}`, input: `"1969-12-31"`, want: `"1969-12-31"`},
		{name: "date epoch number", schema: `{"type":"int","logicalType":"date"}`, input: `0`, want: `"1970-01-01"`},
		{name: "timestamp millis", schema: `{"type":"long","logicalType":"timestamp-millis"}`, input: `"2024-12-21T10:00:00.123Z"`, want: `"2024-12-21T10:00:00.123Z"`},
		{name: "timestamp micros", schema: `{"type":"long","logicalType":"timestamp-micros"}`, input: `"2024-12-21T10:00:00.123456Z"`, want: `"2024-12-21T10:00:00.123456Z"`},
		{name: "timestamp nanos", schema: `{"type":"long","logicalType":"timestamp-nanos"}`, input: `"2024-12-21T10:00:00.123456789Z"`, want: `"2024-12-21T10:00:00.123456789Z"`},
		{name: "timestamp epoch number", schema: `{"type":"long","logicalType":"timestamp-millis"}`, input: `0`, want: `"1970-01-01T00:00:00Z"`},
		{name: "local timestamp millis", schema: `{"type":"long","logicalType":"local-timestamp-millis"}`, input: `"2024-12-21T10:00:00.123"`, want: `"2024-12-21T10:00:00.123"`},
		{name: "local timestamp micros", schema: `{"type":"long","logicalType":"local-timestamp-micros"}`, input: `"2024-12-21T10:00:00.123456"`, want: `"2024-12-21T10:00:00.123456"`},
		{name: "local timestamp nanos", schema: `{"type":"long","logicalType":"local-timestamp-nanos"}`, input: `"2024-12-21T10:00:00.123456789"`, want: `"2024-12-21T10:00:00.123456789"`},
		{name: "time millis", schema: `{"type":"int","logicalType":"time-millis"}`, input: `"23:59:59.999"`, want: `"23:59:59.999"`},
		{name: "time micros", schema: `{"type":"long","logicalType":"time-micros"}`, input: `"23:59:59.999999"`, want: `"23:59:59.999999"`},
		{name: "time micros numeric", schema: `{"type":"long","logicalType":"time-micros"}`, input: `1000000`, want: `"00:00:01"`},
		{name: "decimal json number", schema: `{"type":"bytes","logicalType":"decimal","precision":10,"scale":2}`, input: `12.34`, want: `"12.34"`},
		{name: "big decimal string", schema: `{"type":"bytes","logicalType":"big-decimal"}`, input: `"0.1234567890123456789"`, want: `"0.1234567890123456789"`},
		{name: "big decimal json number", schema: `{"type":"bytes","logicalType":"big-decimal"}`, input: `0.1234567890123456789`, want: `"0.1234567890123456789"`},
		{name: "duration defaults missing parts", schema: `{"type":"fixed","name":"Span","size":12,"logicalType":"duration"}`, input: `{"days":2}`, want: `{"months":0,"days":2,"milliseconds":0}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			compiled := covSchemaAvroCodec(t, test.schema)
			if got := covSchemaAvroRoundTrip(t, compiled, test.input); got != test.want {
				t.Fatalf("round trip = %s, want %s", got, test.want)
			}
		})
	}
}

func TestCovSchemaAvroRejectsInvalidLogicalValues(t *testing.T) {
	const decimal = `{"type":"bytes","logicalType":"decimal","precision":10,"scale":2}`
	const duration = `{"type":"fixed","name":"Span","size":12,"logicalType":"duration"}`
	tests := []struct {
		name   string
		schema string
		input  string
		want   string
	}{
		{name: "decimal rejects boolean", schema: decimal, input: `true`, want: "expected a decimal number, got a boolean"},
		{name: "decimal rejects rational syntax", schema: decimal, input: `"1/2"`, want: `"1/2" is not a decimal number`},
		{name: "decimal rejects text", schema: decimal, input: `"nope"`, want: `"nope" is not a decimal number`},
		{name: "decimal rejects excessive input", schema: decimal, input: `"` + strings.Repeat("1", 401) + `"`, want: "is not a decimal number"},
		{name: "decimal rejects excess scale", schema: decimal, input: `1.234`, want: "1.234 has more than 2 decimal places"},
		{name: "duration rejects array", schema: duration, input: `[]`, want: "expected {\"months\": 0, \"days\": 0, \"milliseconds\": 0}, got an array"},
		{name: "duration rejects unknown part", schema: duration, input: `{"unknown":1}`, want: "unknown: expected months, days and milliseconds as whole numbers"},
		{name: "duration rejects negative part", schema: duration, input: `{"months":-1}`, want: "months: expected months, days and milliseconds as whole numbers"},
		{name: "duration rejects fractional part", schema: duration, input: `{"days":1.5}`, want: "days: expected months, days and milliseconds as whole numbers"},
		{name: "duration rejects overflow", schema: duration, input: `{"milliseconds":4294967296}`, want: "milliseconds: expected months, days and milliseconds as whole numbers"},
		{name: "duration rejects null part", schema: duration, input: `{"months":null}`, want: "months: expected months, days and milliseconds as whole numbers"},
		{name: "timestamp rejects excess precision", schema: `{"type":"long","logicalType":"timestamp-micros"}`, input: `"2024-12-21T10:00:00.1234567Z"`, want: "is more precise than timestamp-micros"},
		{name: "local timestamp rejects zone", schema: `{"type":"long","logicalType":"local-timestamp-millis"}`, input: `"2024-12-21T10:00:00Z"`, want: "expected a value such as"},
		{name: "date rejects timestamp", schema: `{"type":"int","logicalType":"date"}`, input: `"2024-12-21T10:00:00Z"`, want: "expected a value such as"},
		{name: "time rejects date", schema: `{"type":"int","logicalType":"time-millis"}`, input: `"2024-12-21"`, want: "expected a value such as"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			compiled := covSchemaAvroCodec(t, test.schema)
			if _, err := compiled.encode(test.input, ""); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("encode() error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestCovSchemaAvroUnionValidationAndTags(t *testing.T) {
	tests := []struct {
		name   string
		schema string
		input  string
		want   string
	}{
		{name: "null rejected by non nullable union", schema: `["string","long"]`, input: `null`, want: "null is not allowed; expected string or long"},
		{name: "tagged branch reports inner error", schema: `["null","string","long"]`, input: `{"string":true}`, want: "expected a string, got a boolean"},
		{name: "single value branch returns its error", schema: `["null","string"]`, input: `1`, want: "expected a string, got a number"},
		{name: "multiple branches report expected types", schema: `["null","string","long"]`, input: `true`, want: "expected string or long"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			compiled := covSchemaAvroCodec(t, test.schema)
			if _, err := compiled.encode(test.input, ""); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("encode() error = %v, want substring %q", err, test.want)
			}
		})
	}

	compiled := covSchemaAvroCodec(t, `["null","string","long"]`)
	for _, input := range []string{`5`, `{"long":5}`} {
		if got := covSchemaAvroRoundTrip(t, compiled, input); got != `{"long":5}` {
			t.Errorf("round trip(%s) = %s, want tagged long", input, got)
		}
	}
}

func TestCovSchemaAvroRejectsInvalidSchemas(t *testing.T) {
	if _, err := avroCodec(`{"type":"record"`, nil); err == nil {
		t.Error("invalid root schema was accepted")
	}
	if _, err := avroCodec(`"string"`, []reference{{name: "broken.avsc", schema: `{`}}); err == nil || !strings.Contains(err.Error(), "reference broken.avsc") {
		t.Errorf("invalid reference error = %v", err)
	}
}

func TestCovSchemaAvroExamplesHandleRecursion(t *testing.T) {
	const recursive = `{"type":"record","name":"Node","fields":[{"name":"next","type":"Node"}]}`
	t.Run("required recursion has no finite example", func(t *testing.T) {
		compiled := covSchemaAvroCodec(t, recursive)
		if _, err := compiled.example(""); err == nil || !strings.Contains(err.Error(), "Node contains itself") {
			t.Fatalf("example() error = %v", err)
		}
	})

	tests := []struct {
		name   string
		schema string
		want   string
	}{
		{name: "null scalar", schema: `"null"`, want: "null"},
		{name: "array falls back to empty", schema: `{"type":"array","items":` + recursive + `}`, want: "[]"},
		{name: "map falls back to empty", schema: `{"type":"map","values":` + recursive + `}`, want: "{}"},
		{name: "nullable union falls back to null", schema: `["null",` + recursive + `]`, want: "null"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			compiled := covSchemaAvroCodec(t, test.schema)
			example, err := compiled.example("")
			if err != nil {
				t.Fatal(err)
			}
			if example != test.want {
				t.Fatalf("example() = %s, want %s", example, test.want)
			}
			if got := covSchemaAvroRoundTrip(t, compiled, example); got != test.want {
				t.Fatalf("example round trip = %s, want %s", got, test.want)
			}
		})
	}

	t.Run("non nullable recursive union reports failure", func(t *testing.T) {
		schema := `[{"type":"record","name":"A","fields":[{"name":"next","type":"A"}]},{"type":"record","name":"B","fields":[{"name":"next","type":"B"}]}]`
		compiled := covSchemaAvroCodec(t, schema)
		if _, err := compiled.example(""); err == nil || !strings.Contains(err.Error(), "contains itself") {
			t.Fatalf("example() error = %v", err)
		}
	})
}
