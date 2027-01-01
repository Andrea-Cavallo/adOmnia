package client

import (
	"math"
	"strings"
	"testing"
)

// TestSchemaValidatorKeywordMatrix exercises each validation keyword through the
// public text surface and asserts the failure the validator must report.
func TestSchemaValidatorKeywordMatrix(t *testing.T) {
	cases := []struct {
		name   string
		schema string
		data   string
		want   string
	}{
		{name: "minimum rejects a smaller number", schema: `{"type":"number","minimum":5}`, data: `3`, want: "below the minimum 5"},
		{name: "maximum rejects a larger number", schema: `{"type":"number","maximum":5}`, data: `7`, want: "above the maximum 5"},
		{name: "exclusiveMinimum rejects the boundary", schema: `{"exclusiveMinimum":5}`, data: `5`, want: "must be greater than 5"},
		{name: "exclusiveMaximum rejects the boundary", schema: `{"exclusiveMaximum":5}`, data: `5`, want: "must be less than 5"},
		{name: "multipleOf rejects a non multiple", schema: `{"multipleOf":3}`, data: `7`, want: "not a multiple of 3"},
		{name: "multipleOf accepts a multiple", schema: `{"multipleOf":3}`, data: `9`, want: ""},
		{name: "multipleOf ignores a zero step", schema: `{"multipleOf":0}`, data: `7`, want: ""},
		{name: "minLength rejects a short string", schema: `{"minLength":3}`, data: `"ab"`, want: "shorter than 3 characters"},
		{name: "pattern rejects a non matching string", schema: `{"pattern":"^[0-9]+$"}`, data: `"abc"`, want: "does not match ^[0-9]+$"},
		{name: "pattern reports an invalid regular expression", schema: `{"pattern":"("}`, data: `"abc"`, want: "not a valid regular expression"},
		{name: "minItems rejects a short array", schema: `{"minItems":2}`, data: `[1]`, want: "fewer than the required 2"},
		{name: "maxItems rejects a long array", schema: `{"maxItems":1}`, data: `[1,2]`, want: "more than the allowed 1"},
		{name: "uniqueItems rejects duplicates", schema: `{"uniqueItems":true}`, data: `[1,1]`, want: "identical but the array must be unique"},
		{name: "uniqueItems accepts distinct items", schema: `{"uniqueItems":true}`, data: `[1,2]`, want: ""},
		{name: "minProperties rejects a small object", schema: `{"minProperties":2}`, data: `{"a":1}`, want: "fewer than the required 2"},
		{name: "maxProperties rejects a large object", schema: `{"maxProperties":1}`, data: `{"a":1,"b":2}`, want: "more than the allowed 1"},
		{name: "enum rejects an unlisted value", schema: `{"enum":["a","b"]}`, data: `"c"`, want: "not one of the allowed values"},
		{name: "enum accepts a listed value", schema: `{"enum":["a","b"]}`, data: `"a"`, want: ""},
		{name: "const rejects a different value", schema: `{"const":5}`, data: `6`, want: "does not equal the required constant 5"},
		{name: "const accepts the same value", schema: `{"const":5}`, data: `5`, want: ""},
		{name: "type list accepts the first alternative", schema: `{"type":["string","null"]}`, data: `"x"`, want: ""},
		{name: "type list accepts the second alternative", schema: `{"type":["string","null"]}`, data: `null`, want: ""},
		{name: "type list rejects everything else", schema: `{"type":["string","null"]}`, data: `5`, want: "expected one of [string, null], got integer"},
		{name: "type list skips non string entries", schema: `{"type":["string",42]}`, data: `5`, want: "expected one of [string], got integer"},
		{name: "type list accepts an integer as number", schema: `{"type":["number","string"]}`, data: `4`, want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := schemaCheck(t, tc.schema, tc.data)
			joined := strings.Join(errs, " | ")
			if tc.want == "" {
				if len(errs) != 0 {
					t.Fatalf("expected no errors, got %v", errs)
				}
				return
			}
			if !strings.Contains(joined, tc.want) {
				t.Fatalf("errors = %q, want it to mention %q", joined, tc.want)
			}
		})
	}
}

// TestSchemaValidatorArrayKeywords covers tuple items, additionalItems and
// boolean or non-object item schemas.
func TestSchemaValidatorArrayKeywords(t *testing.T) {
	cases := []struct {
		name   string
		schema string
		data   string
		want   string
	}{
		{
			name:   "tuple items validate each position",
			schema: `{"items":[{"type":"string"},{"type":"integer"}]}`,
			data:   `["a","b"]`,
			want:   "/1: expected integer, got string",
		},
		{
			name:   "tuple items ignore missing positions",
			schema: `{"items":[{"type":"string"},{"type":"integer"}]}`,
			data:   `["a"]`,
			want:   "",
		},
		{
			name:   "additionalItems false rejects extra entries",
			schema: `{"items":[{"type":"string"}],"additionalItems":false}`,
			data:   `["a","b"]`,
			want:   "array has 2 items but only 1 are allowed",
		},
		{
			name:   "additionalItems schema validates extra entries",
			schema: `{"items":[{"type":"string"}],"additionalItems":{"type":"integer"}}`,
			data:   `["a","b"]`,
			want:   "/1: expected integer, got string",
		},
		{
			name:   "additionalItems true allows extra entries",
			schema: `{"items":[{"type":"string"}],"additionalItems":true}`,
			data:   `["a","b"]`,
			want:   "",
		},
		{
			name:   "items false rejects every entry",
			schema: `{"items":false}`,
			data:   `[1]`,
			want:   "schema is false, no value is valid",
		},
		{
			name:   "items true accepts every entry",
			schema: `{"items":true}`,
			data:   `[1]`,
			want:   "",
		},
		{
			name:   "items with a non object schema is reported",
			schema: `{"items":"nope"}`,
			data:   `[1]`,
			want:   "schema must be an object or a boolean",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := schemaCheck(t, tc.schema, tc.data)
			joined := strings.Join(errs, " | ")
			if tc.want == "" {
				if len(errs) != 0 {
					t.Fatalf("expected no errors, got %v", errs)
				}
				return
			}
			if !strings.Contains(joined, tc.want) {
				t.Fatalf("errors = %q, want it to mention %q", joined, tc.want)
			}
		})
	}
}

// TestSchemaValidatorObjectKeywords covers patternProperties and the schema form
// of additionalProperties.
func TestSchemaValidatorObjectKeywords(t *testing.T) {
	cases := []struct {
		name   string
		schema string
		data   string
		want   string
	}{
		{
			name:   "patternProperties validates matching keys",
			schema: `{"patternProperties":{"^x-":{"type":"integer"}}}`,
			data:   `{"x-a":1,"x-b":"s"}`,
			want:   "/x-b: expected integer, got string",
		},
		{
			name:   "patternProperties reports an invalid regular expression",
			schema: `{"patternProperties":{"(":{}}}`,
			data:   `{"a":1}`,
			want:   "patternProperties key \"(\" is not a valid regular expression",
		},
		{
			name:   "pattern matched keys are exempt from additionalProperties",
			schema: `{"patternProperties":{"^x-":{}},"additionalProperties":false}`,
			data:   `{"x-a":1}`,
			want:   "",
		},
		{
			name:   "additionalProperties schema validates extra keys",
			schema: `{"additionalProperties":{"type":"string"}}`,
			data:   `{"a":1}`,
			want:   "/a: expected string, got integer",
		},
		{
			name:   "additionalProperties true allows extra keys",
			schema: `{"properties":{"a":{}},"additionalProperties":true}`,
			data:   `{"a":1,"b":2}`,
			want:   "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := schemaCheck(t, tc.schema, tc.data)
			joined := strings.Join(errs, " | ")
			if tc.want == "" {
				if len(errs) != 0 {
					t.Fatalf("expected no errors, got %v", errs)
				}
				return
			}
			if !strings.Contains(joined, tc.want) {
				t.Fatalf("errors = %q, want it to mention %q", joined, tc.want)
			}
		})
	}
}

// TestSchemaValidatorRefResolution covers the local reference matrix: non-local
// refs, missing segments, non-object segments and JSON pointer escapes.
func TestSchemaValidatorRefResolution(t *testing.T) {
	cases := []struct {
		name   string
		schema string
		data   string
		want   string
	}{
		{
			name:   "non local ref is rejected",
			schema: `{"$ref":"other.json#/definitions/x"}`,
			data:   `{}`,
			want:   "is not local",
		},
		{
			name:   "missing segment is reported",
			schema: `{"$ref":"#/definitions/missing","definitions":{}}`,
			data:   `{}`,
			want:   "could not be resolved",
		},
		{
			name:   "segment through a non object is reported",
			schema: `{"$ref":"#/definitions/a/b","definitions":{"a":"text"}}`,
			data:   `{}`,
			want:   "could not be resolved",
		},
		{
			name:   "escaped slash segment resolves",
			schema: `{"$ref":"#/definitions/a~1b","definitions":{"a/b":{"type":"integer"}}}`,
			data:   `"s"`,
			want:   "expected integer, got string",
		},
		{
			name:   "escaped tilde segment resolves",
			schema: `{"$ref":"#/definitions/a~0b","definitions":{"a~b":{"type":"integer"}}}`,
			data:   `"s"`,
			want:   "expected integer, got string",
		},
		{
			name:   "ref to a false schema rejects the value",
			schema: `{"$ref":"#/definitions/flag","definitions":{"flag":false}}`,
			data:   `1`,
			want:   "schema is false, no value is valid",
		},
		{
			name:   "ref to a true schema accepts the value",
			schema: `{"$ref":"#/definitions/flag","definitions":{"flag":true}}`,
			data:   `1`,
			want:   "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errs := schemaCheck(t, tc.schema, tc.data)
			joined := strings.Join(errs, " | ")
			if tc.want == "" {
				if len(errs) != 0 {
					t.Fatalf("expected no errors, got %v", errs)
				}
				return
			}
			if !strings.Contains(joined, tc.want) {
				t.Fatalf("errors = %q, want it to mention %q", joined, tc.want)
			}
		})
	}
}

// TestValidateJSONSchemaAcceptsGoNativeValues covers the public any-typed entry
// point with values that JSON decoding cannot produce.
func TestValidateJSONSchemaAcceptsGoNativeValues(t *testing.T) {
	t.Run("boolean schemas", func(t *testing.T) {
		if errs := ValidateJSONSchema(false, 1); len(errs) != 1 || !strings.Contains(errs[0], "(root): schema is false") {
			t.Fatalf("false schema = %v", errs)
		}
		if errs := ValidateJSONSchema(true, 1); len(errs) != 0 {
			t.Fatalf("true schema = %v", errs)
		}
	})

	t.Run("non object schema", func(t *testing.T) {
		if errs := ValidateJSONSchema("nope", 1); len(errs) != 1 || !strings.Contains(errs[0], "schema must be an object or a boolean") {
			t.Fatalf("string schema = %v", errs)
		}
	})

	t.Run("go native value reports unknown type", func(t *testing.T) {
		errs := ValidateJSONSchema(map[string]any{"type": "string"}, 42)
		if len(errs) != 1 || !strings.Contains(errs[0], "expected string, got unknown") {
			t.Fatalf("errors = %v", errs)
		}
	})

	t.Run("undescribable value falls back to Go formatting", func(t *testing.T) {
		// json.Marshal refuses infinities, so describe must fall back to %v.
		errs := ValidateJSONSchema(map[string]any{"enum": []any{1.0}}, math.Inf(1))
		if len(errs) != 1 || !strings.Contains(errs[0], "+Inf") {
			t.Fatalf("errors = %v", errs)
		}
	})

	t.Run("long values are truncated in messages", func(t *testing.T) {
		errs := schemaCheck(t, `{"enum":["a"]}`, `"`+strings.Repeat("x", 100)+`"`)
		if len(errs) != 1 || !strings.Contains(errs[0], "…") {
			t.Fatalf("errors = %v", errs)
		}
	})
}
