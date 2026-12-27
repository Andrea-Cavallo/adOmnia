package oassync

import (
	jsonv1 "encoding/json"
	"strings"
	"testing"
)

func TestSourceValidate(t *testing.T) {
	cases := []struct {
		name    string
		source  Source
		wantErr string
	}{
		{name: "file", source: Source{Kind: SourceKindFile, Location: "openapi.yaml"}},
		{name: "file pinned", source: Source{Kind: SourceKindFile, Location: "./specs/openapi.yaml", PinnedVersion: "1.2.3"}},
		{name: "url", source: Source{Kind: SourceKindURL, Location: "https://api.test/openapi.json"}},
		{name: "url pinned", source: Source{Kind: SourceKindURL, Location: "http://localhost:8080/spec.yaml", PinnedVersion: "abc123"}},
		{name: "empty location", source: Source{Kind: SourceKindFile}, wantErr: "the spec source location is empty"},
		{name: "blank location", source: Source{Kind: SourceKindURL, Location: "   "}, wantErr: "the spec source location is empty"},
		{name: "unknown kind", source: Source{Kind: "git", Location: "https://github.com/acme/contracts"}, wantErr: "unsupported spec source kind"},
		{name: "no kind", source: Source{Location: "openapi.yaml"}, wantErr: "unsupported spec source kind"},
		{name: "ftp url", source: Source{Kind: SourceKindURL, Location: "ftp://api.test/spec.yaml"}, wantErr: "is not an http(s) address"},
		{name: "schemeless url", source: Source{Kind: SourceKindURL, Location: "api.test/spec.yaml"}, wantErr: "is not an http(s) address"},
		{name: "hostless url", source: Source{Kind: SourceKindURL, Location: "https://"}, wantErr: "is not an http(s) address"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.source.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestSourceJSONRoundTrip(t *testing.T) {
	original := Source{Kind: SourceKindURL, Location: "https://api.test/spec.json", PinnedVersion: "1.2.3"}
	data, err := jsonv1.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"kind":"url"`, `"location":"https://api.test/spec.json"`, `"pinnedVersion":"1.2.3"`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("marshaled source %s misses %s", data, want)
		}
	}
	var decoded Source
	if err := jsonv1.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded != original {
		t.Fatalf("round trip = %+v, want %+v", decoded, original)
	}

	// Additive: a descriptor without pinnedVersion still decodes.
	var additive Source
	if err := jsonv1.Unmarshal([]byte(`{"kind":"file","location":"openapi.yaml"}`), &additive); err != nil {
		t.Fatal(err)
	}
	if additive.Kind != SourceKindFile || additive.Location != "openapi.yaml" || additive.PinnedVersion != "" {
		t.Fatalf("additive decode = %+v", additive)
	}
}
