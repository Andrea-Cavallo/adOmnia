package hubagent

import (
	"slices"
	"strings"
	"testing"
)

func covControlsSortedNames(names []string) []string {
	sorted := slices.Clone(names)
	slices.Sort(sorted)
	return sorted
}

func TestCovControlsCodexServerParserEdges(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		want      []string
		wantError bool
	}{
		{name: "names and duplicates", input: `[{"name":"zeta"},{"name":"alpha","enabled":false},{"name":"alpha"}]`, want: []string{"zeta", "alpha", "alpha"}},
		{name: "empty list", input: `[]`, want: []string{}},
		{name: "null list", input: `null`, want: []string{}},
		{name: "malformed JSON", input: `[`, wantError: true},
		{name: "object instead of list", input: `{"name":"rea"}`, wantError: true},
		{name: "wrong name type", input: `[{"name":42}]`, wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			names, err := codexServers([]byte(test.input))
			if test.wantError {
				if err == nil {
					t.Fatalf("codexServers(%s) accepted malformed input", test.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("codexServers(%s): %v", test.input, err)
			}
			if !slices.Equal(names, test.want) {
				t.Errorf("codexServers(%s) = %v, want %v", test.input, names, test.want)
			}
		})
	}
}

func TestCovControlsOpenCodeServerParserV1V2Edges(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		want      []string
		wantError bool
	}{
		{
			name:  "v1 object",
			input: `{"mcp":{"zeta":{},"alpha":{}}}`,
			want:  []string{"alpha", "zeta"},
		},
		{
			name:  "v1 nested servers",
			input: `{"mcp":{"servers":{"nested":{}}}}`,
			want:  []string{"nested"},
		},
		{
			name:  "v2 sources",
			input: `[{"info":{"mcp":{"servers":{"zeta":{}}}}},{"info":{"mcp":{"servers":{"alpha":{}}}}}]`,
			want:  []string{"alpha", "zeta"},
		},
		{
			name:  "v2 mixed legacy and nested sources",
			input: `[{"info":{"mcp":{"legacy":{}}}},{"info":{"mcp":{"servers":{"nested":{}}}}}]`,
			want:  []string{"legacy", "nested"},
		},
		{
			name:  "invalid sources are ignored",
			input: `[null,42,"bad",{}, {"info":null},{"info":{"mcp":[]}},{"info":{"mcp":{"servers":{}}}}]`,
			want:  []string{},
		},
		{name: "scalar config", input: `42`, want: []string{}},
		{name: "empty object", input: `{}`, want: []string{}},
		{name: "wrong mcp shape", input: `{"mcp":[]}`, want: []string{}},
		{name: "malformed JSON", input: `{"mcp":`, wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			names, err := openCodeServers([]byte(test.input))
			if test.wantError {
				if err == nil {
					t.Fatalf("openCodeServers(%s) accepted malformed input", test.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("openCodeServers(%s): %v", test.input, err)
			}
			if got := covControlsSortedNames(names); !slices.Equal(got, test.want) {
				t.Errorf("openCodeServers(%s) = %v, want %v", test.input, got, test.want)
			}
		})
	}
}

func TestCovControlsServerNamePatternEdges(t *testing.T) {
	valid := []string{"a", "A_1", "server-name", strings.Repeat("a", 64)}
	for _, name := range valid {
		if !serverName.MatchString(name) {
			t.Errorf("serverName rejected %q", name)
		}
	}
	invalid := []string{"", "bad.name", "bad name", "bad/name", strings.Repeat("a", 65)}
	for _, name := range invalid {
		if serverName.MatchString(name) {
			t.Errorf("serverName accepted %q", name)
		}
	}
}
