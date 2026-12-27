package oassync

import (
	"strings"
	"testing"
)

func TestParseSpecAcceptsJSONAndYAML(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantErr string
	}{
		{name: "json openapi", content: `{"openapi":"3.0.3","info":{"title":"Pets"},"paths":{}}`},
		{name: "json swagger", content: `{"swagger":"2.0","host":"legacy.test"}`},
		{name: "yaml openapi", content: "openapi: 3.0.3\ninfo:\n  title: Pets\npaths: {}\n"},
		{name: "bom prefixed json", content: "\ufeff" + `{"openapi":"3.0.3"}`},
		{name: "bom prefixed yaml", content: "\ufeffopenapi: 3.0.3\n"},
		{name: "yaml with non-string keys", content: "openapi: 3.0.3\ntrue: yes\n"},
		{name: "empty", content: "", wantErr: "the spec is empty"},
		{name: "blank", content: "  \n \t", wantErr: "the spec is empty"},
		{name: "neither json nor yaml", content: "a\x00b", wantErr: "could not read the spec as JSON or YAML"},
		{name: "yaml scalar", content: "just a string", wantErr: `the document has no "openapi" or "swagger" version field`},
		{name: "json array", content: "[1,2]", wantErr: `the document has no "openapi" or "swagger" version field`},
		{name: "yaml map without version", content: "info:\n  title: Pets\n", wantErr: `the document has no "openapi" or "swagger" version field`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := ParseSpec(tc.content)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSpec: %v", err)
			}
			if doc["openapi"] == nil && doc["swagger"] == nil {
				t.Fatalf("no version field in %v", doc)
			}
		})
	}
}

func TestParseSpecNormalizesYAMLKeys(t *testing.T) {
	doc, err := ParseSpec("openapi: 3.0.3\ntrue: yes\n")
	if err != nil {
		t.Fatalf("ParseSpec: %v", err)
	}
	if got := doc["true"]; got != "yes" {
		t.Fatalf("non-string key not normalized: doc[true] = %v", got)
	}
}
