package oassync

import (
	"bytes"
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// maxNodeJSONDepth caps writeNodeJSON recursion on pathological documents.
const maxNodeJSONDepth = 512

// ParseSpecNode parses a spec document, JSON or YAML, into its yaml node tree.
// YAML is a superset of JSON, so one decoder covers both. The returned node is
// the document root (the mapping under the document node).
func ParseSpecNode(data []byte) (*yaml.Node, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("could not read it as JSON or YAML: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, errors.New("the file is empty")
	}
	return doc.Content[0], nil
}

// SpecKind returns "openapi", "swagger", "asyncapi" or "" for a document root.
func SpecKind(root *yaml.Node) string {
	root = nodeDeref(root)
	if root == nil || root.Kind != yaml.MappingNode {
		return ""
	}
	switch {
	case nodeMapGet(root, "openapi") != nil:
		return "openapi"
	case nodeMapGet(root, "swagger") != nil:
		return "swagger"
	case nodeMapGet(root, "asyncapi") != nil:
		return "asyncapi"
	}
	return ""
}

// nodeDeref follows yaml aliases to the anchored node.
func nodeDeref(node *yaml.Node) *yaml.Node {
	for node != nil && node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	return node
}

// nodeMapGet returns the value of key in a mapping node, dereferenced, or nil.
func nodeMapGet(node *yaml.Node, key string) *yaml.Node {
	node = nodeDeref(node)
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return nodeDeref(node.Content[i+1])
		}
	}
	return nil
}

// nodeScalar returns the trimmed scalar value of key in a mapping node, "" when
// the key is absent or not a scalar.
func nodeScalar(node *yaml.Node, key string) string {
	value := nodeMapGet(node, key)
	if value == nil || value.Kind != yaml.ScalarNode {
		return ""
	}
	return strings.TrimSpace(value.Value)
}

// nodeLocalTarget follows local "#/..." refs from node, staying on the node
// itself when a ref is external, cyclic or unresolvable.
func nodeLocalTarget(root, node *yaml.Node) *yaml.Node {
	seen := map[string]bool{}
	node = nodeDeref(node)
	for node != nil && node.Kind == yaml.MappingNode {
		ref := nodeScalar(node, "$ref")
		if !strings.HasPrefix(ref, "#/") || seen[ref] {
			return node
		}
		seen[ref] = true
		target := nodeDeref(root)
		for part := range strings.SplitSeq(ref[2:], "/") {
			target = nodeMapGet(target, strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~"))
			if target == nil {
				return node
			}
		}
		node = target
	}
	return node
}

// nodeJSON encodes a yaml node as compact JSON, following aliases.
func nodeJSON(node *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	if err := writeNodeJSON(&buf, node, 0); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeNodeJSON(buf *bytes.Buffer, node *yaml.Node, depth int) error {
	if depth > maxNodeJSONDepth {
		return errors.New("the spec is nested too deeply")
	}
	node = nodeDeref(node)
	if node == nil {
		buf.WriteString("null")
		return nil
	}
	switch node.Kind {
	case yaml.DocumentNode:
		if len(node.Content) == 0 {
			buf.WriteString("null")
			return nil
		}
		return writeNodeJSON(buf, node.Content[0], depth+1)
	case yaml.MappingNode:
		buf.WriteByte('{')
		for i := 0; i+1 < len(node.Content); i += 2 {
			if i > 0 {
				buf.WriteByte(',')
			}
			key, err := jsonv1.Marshal(nodeDeref(node.Content[i]).Value)
			if err != nil {
				return err
			}
			buf.Write(key)
			buf.WriteByte(':')
			if err := writeNodeJSON(buf, node.Content[i+1], depth+1); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	case yaml.SequenceNode:
		buf.WriteByte('[')
		for i, child := range node.Content {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeNodeJSON(buf, child, depth+1); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	default:
		buf.Write(nodeScalarJSON(node))
	}
	return nil
}

// nodeScalarJSON encodes a scalar node as JSON. encoding/json v1 is kept here
// on purpose: the text feeds schema payload sources and must stay byte-identical
// to the port, HTML escaping included.
func nodeScalarJSON(node *yaml.Node) []byte {
	switch node.ShortTag() {
	case "!!null":
		return []byte("null")
	case "!!bool":
		var value bool
		if err := node.Decode(&value); err == nil {
			return []byte(strconv.FormatBool(value))
		}
	case "!!int":
		if jsonv1.Valid([]byte(node.Value)) {
			return []byte(node.Value)
		}
		var value int64
		if err := node.Decode(&value); err == nil {
			return []byte(strconv.FormatInt(value, 10))
		}
	case "!!float":
		if jsonv1.Valid([]byte(node.Value)) {
			return []byte(node.Value)
		}
		var value float64
		if err := node.Decode(&value); err == nil && !math.IsInf(value, 0) && !math.IsNaN(value) {
			return []byte(strconv.FormatFloat(value, 'g', -1, 64))
		}
	}
	// node.Value is a string here, and a string never fails to marshal.
	encoded, _ := jsonv1.Marshal(node.Value)
	return encoded
}
