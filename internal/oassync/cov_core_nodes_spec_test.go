package oassync

import (
	"bytes"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestCovCoreNodeScalarJSONEncodesYAMLValues(t *testing.T) {
	tests := []struct {
		name string
		node *yaml.Node
		want string
	}{
		{name: "null", node: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, want: "null"},
		{name: "boolean", node: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"}, want: "true"},
		{name: "invalid boolean falls back to string", node: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "not-bool"}, want: `"not-bool"`},
		{name: "JSON integer keeps its text", node: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "-42"}, want: "-42"},
		{name: "hexadecimal integer becomes decimal", node: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "0x10"}, want: "16"},
		{name: "invalid integer falls back to string", node: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "not-int"}, want: `"not-int"`},
		{name: "JSON float keeps its text", node: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: "1e3"}, want: "1e3"},
		{name: "YAML float becomes JSON float", node: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: ".5"}, want: "0.5"},
		{name: "infinite float falls back to string", node: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: ".inf"}, want: `".inf"`},
		{name: "NaN float falls back to string", node: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: ".nan"}, want: `".nan"`},
		{name: "string keeps HTML escaping", node: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "<tag>&"}, want: `"\u003ctag\u003e\u0026"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(nodeScalarJSON(tc.node)); got != tc.want {
				t.Fatalf("nodeScalarJSON() = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestCovCoreNodeJSONFollowsAliasChainsAndDocumentNodes(t *testing.T) {
	text := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "resolved"}
	flag := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"}
	null := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	anchor := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "text"}, text,
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "items"}, {Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{flag, null}},
	}}
	alias := &yaml.Node{Kind: yaml.AliasNode, Alias: &yaml.Node{Kind: yaml.AliasNode, Alias: anchor}}
	document := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{alias}}

	encoded, err := nodeJSON(document)
	if err != nil {
		t.Fatalf("nodeJSON: %v", err)
	}
	if want := `{"text":"resolved","items":[true,null]}`; string(encoded) != want {
		t.Fatalf("nodeJSON = %s, want %s", encoded, want)
	}
	for name, node := range map[string]*yaml.Node{"nil": nil, "empty document": {Kind: yaml.DocumentNode}} {
		t.Run(name, func(t *testing.T) {
			encoded, err := nodeJSON(node)
			if err != nil || string(encoded) != "null" {
				t.Fatalf("nodeJSON = %s, %v, want null", encoded, err)
			}
		})
	}
}

func TestCovCoreWriteNodeJSONEnforcesDepthAndTerminatesAliasCycles(t *testing.T) {
	scalar := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1"}
	var buf bytes.Buffer
	if err := writeNodeJSON(&buf, scalar, maxNodeJSONDepth); err != nil || buf.String() != "1" {
		t.Fatalf("writeNodeJSON at the depth cap = %q, %v", buf.String(), err)
	}
	buf.Reset()
	if err := writeNodeJSON(&buf, scalar, maxNodeJSONDepth+1); err == nil || !strings.Contains(err.Error(), "nested too deeply") {
		t.Fatalf("writeNodeJSON beyond the depth cap = %v", err)
	}

	anchor := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	alias := &yaml.Node{Kind: yaml.AliasNode, Alias: anchor}
	anchor.Content = []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: "self"}, alias}
	if _, err := nodeJSON(alias); err == nil || !strings.Contains(err.Error(), "nested too deeply") {
		t.Fatalf("cyclic alias error = %v", err)
	}
	sequence := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	sequence.Content = []*yaml.Node{sequence}
	if _, err := nodeJSON(sequence); err == nil || !strings.Contains(err.Error(), "nested too deeply") {
		t.Fatalf("cyclic sequence error = %v", err)
	}
}

func TestCovCoreNodeLocalTargetResolvesEscapesAliasesAndCycles(t *testing.T) {
	root := mustParseNode(t, `definitions:
  a/b:
    ~key: &target
      value: resolved
  chain:
    $ref: '#/definitions/a~1b/~0key'
use: &use
  $ref: '#/definitions/chain'
external:
  $ref: 'https://example.test/schema.json'
missing:
  $ref: '#/definitions/absent'
cycleA:
  $ref: '#/definitions/cycleB'
cycleB:
  $ref: '#/definitions/cycleA'
`)
	definitions := nodeMapGet(root, "definitions")
	target := nodeMapGet(nodeMapGet(definitions, "a/b"), "~key")
	use := nodeMapGet(root, "use")
	alias := &yaml.Node{Kind: yaml.AliasNode, Alias: use}
	if got := nodeLocalTarget(root, alias); got != target {
		t.Fatalf("aliased local target = %p, want %p", got, target)
	}
	for _, name := range []string{"external", "missing", "cycleA"} {
		t.Run(name, func(t *testing.T) {
			node := nodeMapGet(root, name)
			if got := nodeLocalTarget(root, node); got != node {
				t.Fatalf("nodeLocalTarget returned %p, want the original node %p", got, node)
			}
		})
	}
	scalar := nodeMapGet(target, "value")
	if got := nodeLocalTarget(root, scalar); got != scalar {
		t.Fatalf("scalar target = %p, want %p", got, scalar)
	}
	if got := nodeLocalTarget(root, nil); got != nil {
		t.Fatalf("nil target = %p, want nil", got)
	}
}

func TestCovCoreResolveRefObjectHandlesEscapesFailuresAndCycles(t *testing.T) {
	target := map[string]any{"value": "resolved"}
	doc := map[string]any{
		"a/b":    map[string]any{"~key": map[string]any{"space key": target}},
		"cycleA": map[string]any{"$ref": "#/cycleB"},
		"cycleB": map[string]any{"$ref": "#/cycleA"},
		"scalar": "value",
	}
	tests := []struct {
		name  string
		value any
		want  map[string]any
	}{
		{name: "plain object", value: target, want: target},
		{name: "escaped pointer", value: map[string]any{"$ref": "#/a~1b/~0key/space%20key"}, want: target},
		{name: "scalar", value: "not an object"},
		{name: "external ref", value: map[string]any{"$ref": "https://example.test/schema.json"}},
		{name: "unknown pointer", value: map[string]any{"$ref": "#/absent"}},
		{name: "invalid escape", value: map[string]any{"$ref": "#/a%zz"}},
		{name: "traversal through scalar", value: map[string]any{"$ref": "#/scalar/child"}},
		{name: "cycle", value: map[string]any{"$ref": "#/cycleA"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveRefObject(doc, tc.value); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("resolveRefObject() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestCovCoreResolveRefObjectEnforcesHopCap(t *testing.T) {
	for _, tc := range []struct {
		hops    int
		wantNil bool
	}{
		{hops: maxRefHops},
		{hops: maxRefHops + 1, wantNil: true},
	} {
		t.Run(strconv.Itoa(tc.hops)+" hops", func(t *testing.T) {
			doc := covCoreRefChain(tc.hops)
			chain := doc["chain"].(map[string]any)
			got := resolveRefObject(doc, chain["0"])
			if tc.wantNil && got != nil {
				t.Fatalf("resolveRefObject accepted %d hops: %#v", tc.hops, got)
			}
			if !tc.wantNil && stringValue(got, "value") != "done" {
				t.Fatalf("resolveRefObject rejected %d hops: %#v", tc.hops, got)
			}
		})
	}
}

func covCoreRefChain(hops int) map[string]any {
	chain := make(map[string]any, hops+1)
	for i := 0; i < hops; i++ {
		chain[strconv.Itoa(i)] = map[string]any{"$ref": "#/chain/" + strconv.Itoa(i+1)}
	}
	chain[strconv.Itoa(hops)] = map[string]any{"value": "done"}
	return map[string]any{"chain": chain}
}

func TestCovCoreResolveDeepResolvesRefsDropsExtensionsAndPreservesCycles(t *testing.T) {
	const nodeRef = "#/components/schemas/Node"
	doc := map[string]any{"components": map[string]any{"schemas": map[string]any{"Node": map[string]any{
		"type":       "object",
		"x-internal": "drop",
		"properties": map[string]any{
			"name": map[string]any{"type": "string"},
			"next": map[string]any{"$ref": nodeRef},
		},
		"tags": []any{map[string]any{"name": "kept", "x-internal": "drop"}},
	}}}}
	stack := map[string]bool{}
	got := resolveDeep(doc, map[string]any{"$ref": nodeRef}, stack, 0)
	want := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name": map[string]any{"type": "string"},
			"next": map[string]any{"$ref": nodeRef},
		},
		"tags": []any{map[string]any{"name": "kept"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("resolveDeep() = %#v, want %#v", got, want)
	}
	if len(stack) != 0 {
		t.Fatalf("resolveDeep leaked stack entries: %v", stack)
	}
	for name, value := range map[string]any{
		"unresolved local ref": map[string]any{"$ref": "#/missing"},
		"external ref":         map[string]any{"$ref": "https://example.test/schema.json", "value": 1, "x-drop": true},
	} {
		t.Run(name, func(t *testing.T) {
			got := resolveDeep(doc, value, map[string]bool{}, 0).(map[string]any)
			if stringValue(got, "$ref") != stringValue(value.(map[string]any), "$ref") {
				t.Fatalf("resolveDeep ref = %#v", got)
			}
			if _, exists := got["x-drop"]; exists {
				t.Fatalf("resolveDeep kept an extension: %#v", got)
			}
		})
	}
}

func TestCovCoreResolveDeepEnforcesDepthCap(t *testing.T) {
	if got := resolveDeep(nil, "leaf", map[string]bool{}, maxResolveDepth); got != "leaf" {
		t.Fatalf("resolveDeep at the depth cap = %#v", got)
	}
	if got := resolveDeep(nil, "leaf", map[string]bool{}, maxResolveDepth+1); got != nil {
		t.Fatalf("resolveDeep beyond the depth cap = %#v, want nil", got)
	}
}
