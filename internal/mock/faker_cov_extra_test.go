package mock

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestFakerCovExtraFormatsAndScalars(t *testing.T) {
	cases := []struct {
		name   string
		schema map[string]any
		check  func(t *testing.T, v any)
	}{
		{
			name:   "date",
			schema: map[string]any{"type": "string", "format": "date"},
			check: func(t *testing.T, v any) {
				s, _ := v.(string)
				if !strings.Contains(s, "T") {
					t.Fatalf("expected RFC3339 date, got %v", v)
				}
			},
		},
		{
			name:   "uri",
			schema: map[string]any{"type": "string", "format": "uri"},
			check: func(t *testing.T, v any) {
				s, _ := v.(string)
				if !strings.HasPrefix(s, "https://example.") {
					t.Fatalf("expected example url, got %v", v)
				}
			},
		},
		{
			name:   "name",
			schema: map[string]any{"type": "string", "format": "name"},
			check: func(t *testing.T, v any) {
				s, _ := v.(string)
				if !strings.Contains(s, " ") {
					t.Fatalf("expected full name, got %v", v)
				}
			},
		},
		{
			name:   "boolean",
			schema: map[string]any{"type": "boolean"},
			check: func(t *testing.T, v any) {
				if _, ok := v.(bool); !ok {
					t.Fatalf("expected bool, got %T", v)
				}
			},
		},
		{
			name:   "null",
			schema: map[string]any{"type": "null"},
			check: func(t *testing.T, v any) {
				if v != nil {
					t.Fatalf("expected nil, got %v", v)
				}
			},
		},
		{
			name:   "const",
			schema: map[string]any{"const": "fixed"},
			check: func(t *testing.T, v any) {
				if v != "fixed" {
					t.Fatalf("expected fixed, got %v", v)
				}
			},
		},
		{
			name:   "number",
			schema: map[string]any{"type": "number", "minimum": 2, "maximum": 3},
			check: func(t *testing.T, v any) {
				f, ok := v.(float64)
				if !ok || f < 2 || f > 3 {
					t.Fatalf("expected bounded float, got %v", v)
				}
			},
		},
		{
			name:   "integer reversed bounds int64",
			schema: map[string]any{"type": "integer", "minimum": int64(50), "maximum": int64(10)},
			check: func(t *testing.T, v any) {
				n, ok := v.(float64)
				if !ok || n < 10 || n > 50 {
					t.Fatalf("expected bounded number, got %v", v)
				}
			},
		},
		{
			name:   "type union string",
			schema: map[string]any{"type": []any{123, "null", "string"}},
			check: func(t *testing.T, v any) {
				if _, ok := v.(string); !ok {
					t.Fatalf("expected string from union type, got %T", v)
				}
			},
		},
		{
			name:   "default implicit object",
			schema: map[string]any{"properties": map[string]any{"a": map[string]any{"const": 1}}},
			check: func(t *testing.T, v any) {
				m, ok := v.(map[string]any)
				if !ok {
					t.Fatalf("expected object, got %T", v)
				}
				_ = m
			},
		},
		{
			name:   "default implicit items",
			schema: map[string]any{"items": map[string]any{"const": "x"}},
			check: func(t *testing.T, v any) {
				if _, ok := v.([]any); !ok {
					t.Fatalf("expected array, got %T", v)
				}
			},
		},
		{
			name:   "string min longer than max",
			schema: map[string]any{"type": "string", "minLength": 12, "maxLength": 2},
			check: func(t *testing.T, v any) {
				s, ok := v.(string)
				if !ok {
					t.Fatalf("expected string, got %T", v)
				}
				_ = s
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := GenerateFromSchema(tc.schema)
			if err != nil {
				t.Fatal(err)
			}
			var v any
			if err := json.Unmarshal([]byte(raw), &v); err != nil {
				t.Fatalf("invalid json %q: %v", raw, err)
			}
			tc.check(t, v)
		})
	}
}

func TestFakerCovExtraArraysAndObjects(t *testing.T) {
	empty, err := GenerateFromSchema(map[string]any{"type": "array", "minItems": 0, "maxItems": 0})
	if err != nil {
		t.Fatal(err)
	}
	if empty != "[]" {
		t.Fatalf("expected empty array, got %s", empty)
	}

	negMax, err := GenerateFromSchema(map[string]any{"type": "array", "minItems": 0, "maxItems": -3})
	if err != nil {
		t.Fatal(err)
	}
	if negMax != "[]" {
		t.Fatalf("expected empty array for negative max, got %s", negMax)
	}

	reversed, err := GenerateFromSchema(map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 2, "maxItems": 1})
	if err != nil {
		t.Fatal(err)
	}
	var arr []any
	if err := json.Unmarshal([]byte(reversed), &arr); err != nil {
		t.Fatal(err)
	}
	if len(arr) < 1 || len(arr) > 2 {
		t.Fatalf("unexpected array len: %d", len(arr))
	}

	noItems, err := GenerateFromSchema(map[string]any{"type": "array", "minItems": 2, "maxItems": 2})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(noItems), &arr); err != nil {
		t.Fatal(err)
	}
	if len(arr) != 2 {
		t.Fatalf("expected 2 generated strings, got %d", len(arr))
	}

	obj, err := GenerateFromSchema(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"weird": "not-a-schema",
			"ok":    map[string]any{"const": "yes"},
		},
		"required": []any{42, "ok"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(obj), &out); err != nil {
		t.Fatal(err)
	}
	if out["ok"] != "yes" {
		t.Fatalf("expected required ok, got %#v", out)
	}
	if _, exists := out["weird"]; exists {
		t.Fatalf("non-map property should be skipped, got %#v", out)
	}
}

func TestFakerCovExtraDepthAndHelpers(t *testing.T) {
	// Nest arrays well beyond maxSchemaDepth to hit the depth guard.
	schema := map[string]any{"const": "leaf"}
	for range maxSchemaDepth + 3 {
		schema = map[string]any{"type": "array", "items": schema, "minItems": 1, "maxItems": 1}
	}
	raw, err := GenerateFromSchema(schema)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "[") {
		t.Fatalf("expected array json, got %s", raw)
	}

	if schemaType(map[string]any{"type": []any{1, "null"}}) != "" {
		t.Fatal("expected empty schema type when only null/non-string present")
	}
	if schemaType(map[string]any{"type": 12}) != "" {
		t.Fatal("expected empty schema type for non-string type")
	}
	if got := intValue(int(7), 0); got != 7 {
		t.Fatalf("intValue int = %d", got)
	}
	if got := intValue(int64(8), 0); got != 8 {
		t.Fatalf("intValue int64 = %d", got)
	}
	if got := intValue(float64(9.9), 0); got != 9 {
		t.Fatalf("intValue float = %d", got)
	}
	if got := intValue("x", 5); got != 5 {
		t.Fatalf("intValue fallback = %d", got)
	}
	if got := numberValue(int(2), 0); got != 2 {
		t.Fatalf("numberValue int = %v", got)
	}
	if got := numberValue(int64(3), 0); got != 3 {
		t.Fatalf("numberValue int64 = %v", got)
	}
	if got := numberValue("bad", 4.5); got != 4.5 {
		t.Fatalf("numberValue fallback = %v", got)
	}
	if got := stringValue(123); got != "" {
		t.Fatalf("stringValue non-string = %q", got)
	}
	if v, err := generateSchemaValue(map[string]any{"type": "string"}, maxSchemaDepth+1); err != nil || v != nil {
		t.Fatalf("expected nil at max depth, got %v err %v", v, err)
	}
	if _, err := GenerateFromSchema(map[string]any{"type": "string", "minLength": 1, "maxLength": 1}); err != nil {
		t.Fatal(err)
	}
	// Non-empty enum as []string isn't recognized as []any; falls back to string generation.
	if _, err := GenerateFromSchema(map[string]any{"enum": []string{"a"}}); err != nil {
		t.Fatal(err)
	}
}
