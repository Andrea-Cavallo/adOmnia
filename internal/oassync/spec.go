package oassync

import (
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"gopkg.in/yaml.v3"
)

// maxResolveDepth caps how deep resolveDeep follows nested structures, so a
// pathological document cannot exhaust the stack.
const maxResolveDepth = 48

// maxRefHops caps the local "$ref" chains resolveRefObject follows.
const maxRefHops = 32

// operationMethods are the path-item keys that hold an operation, in the order
// the importer iterates them.
var operationMethods = []string{"get", "post", "put", "patch", "delete", "head", "options", "query"}

// OperationKey is the canonical identity of an operation: the upper-case method,
// a space, the path ("GET /pets/{id}"). Diffs and server mappings share it.
func OperationKey(method, path string) string {
	return strings.ToUpper(method) + " " + path
}

// ParseSpec parses an OpenAPI or Swagger document, JSON or YAML, into a plain
// map. JSON is tried first; YAML goes through normalizeYAML so nested mappings
// with non-string keys become map[string]any. The document must carry an
// "openapi" or "swagger" version field.
func ParseSpec(content string) (map[string]any, error) {
	content = strings.TrimPrefix(strings.TrimSpace(content), "\ufeff")
	if content == "" {
		return nil, errors.New("the spec is empty")
	}
	var doc map[string]any
	// encoding/json v1 on purpose: its decode semantics (duplicate keys
	// last-wins, invalid UTF-8 replaced) are the ones the port was written
	// against, and real-world specs rely on them.
	if err := jsonv1.Unmarshal([]byte(content), &doc); err != nil {
		var raw any
		if yamlErr := yaml.Unmarshal([]byte(content), &raw); yamlErr != nil {
			return nil, errors.New("could not read the spec as JSON or YAML")
		}
		doc, _ = normalizeYAML(raw).(map[string]any)
	}
	if doc == nil || (doc["openapi"] == nil && doc["swagger"] == nil) {
		return nil, errors.New(`the document has no "openapi" or "swagger" version field`)
	}
	return doc, nil
}

// normalizeYAML converts the map[any]any trees yaml.v3 decodes into
// map[string]any, recursively.
func normalizeYAML(value any) any {
	switch node := value.(type) {
	case map[string]any:
		for key, child := range node {
			node[key] = normalizeYAML(child)
		}
	case map[any]any:
		out := make(map[string]any, len(node))
		for key, child := range node {
			out[fmt.Sprint(key)] = normalizeYAML(child)
		}
		return out
	case []any:
		for i, child := range node {
			node[i] = normalizeYAML(child)
		}
	}
	return value
}

// resolveRefObject returns value as a map, following local "#/..." refs up to
// maxRefHops hops. It returns nil when the value is not a map or a ref cannot
// be resolved (external ref, cycle, unknown pointer).
func resolveRefObject(doc map[string]any, value any) map[string]any {
	seen := map[string]bool{}
	for {
		obj, _ := value.(map[string]any)
		ref := stringValue(obj, "$ref")
		if ref == "" {
			return obj
		}
		if !strings.HasPrefix(ref, "#/") || seen[ref] || len(seen) >= maxRefHops {
			return nil
		}
		seen[ref] = true
		value = doc
		for part := range strings.SplitSeq(strings.TrimPrefix(ref, "#/"), "/") {
			key, err := url.PathUnescape(part)
			if err != nil {
				// An invalid escape addresses no key: the ref stays unresolved.
				return nil
			}
			key = strings.ReplaceAll(strings.ReplaceAll(key, "~1", "/"), "~0", "~")
			container, _ := value.(map[string]any)
			value = container[key]
		}
	}
}

// resolveDeep resolves local refs recursively for fingerprinting. Keys starting
// with "x-" are dropped (extensions must not cause drift) and a ref already on
// the stack is kept as {"$ref": ...} so recursive schemas terminate.
func resolveDeep(doc map[string]any, value any, stack map[string]bool, depth int) any {
	if depth > maxResolveDepth {
		return nil
	}
	switch node := value.(type) {
	case map[string]any:
		if ref, ok := node["$ref"].(string); ok && strings.HasPrefix(ref, "#/") {
			if stack[ref] {
				return map[string]any{"$ref": ref}
			}
			target := resolveRefObject(doc, map[string]any{"$ref": ref})
			if target == nil {
				return map[string]any{"$ref": ref}
			}
			stack[ref] = true
			resolved := resolveDeep(doc, target, stack, depth+1)
			delete(stack, ref)
			return resolved
		}
		out := make(map[string]any, len(node))
		for key, child := range node {
			if strings.HasPrefix(key, "x-") {
				continue
			}
			out[key] = resolveDeep(doc, child, stack, depth+1)
		}
		return out
	case []any:
		out := make([]any, len(node))
		for i, child := range node {
			out[i] = resolveDeep(doc, child, stack, depth+1)
		}
		return out
	default:
		return value
	}
}
