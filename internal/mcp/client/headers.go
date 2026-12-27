package client

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

const base64Prefix = "=?base64?"
const base64Suffix = "?="

func headerValueNeedsEncoding(value string) bool {
	if value == "" {
		return false
	}
	if strings.HasPrefix(value, base64Prefix) && strings.HasSuffix(value, base64Suffix) {
		return true
	}
	if strings.TrimSpace(value) != value {
		return true
	}
	for i := 0; i < len(value); i++ {
		if value[i] < 0x20 || value[i] > 0x7E {
			return true
		}
	}
	return false
}

// EncodeHeaderValue protects derived header values with a reversible base64 sentinel when needed.
func EncodeHeaderValue(value string) string {
	if !headerValueNeedsEncoding(value) {
		return value
	}
	return base64Prefix + base64.StdEncoding.EncodeToString([]byte(value)) + base64Suffix
}

// DecodeHeaderValue reverses EncodeHeaderValue and leaves malformed or ordinary values unchanged.
func DecodeHeaderValue(value string) string {
	if !strings.HasPrefix(value, base64Prefix) || !strings.HasSuffix(value, base64Suffix) {
		return value
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(value, base64Prefix), base64Suffix)
	decoded, err := base64.StdEncoding.DecodeString(inner)
	if err != nil {
		return value
	}
	return string(decoded)
}

// IsHTTPToken reports whether value is a valid RFC 9110 field-name token.
func IsHTTPToken(value string) bool {
	if value == "" {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

func isProtocolVersion(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] < 0x21 || value[i] > 0x7E {
			return false
		}
	}
	return true
}

type headerParam struct {
	header string
	path   []string
	kind   string
}

func schemaPrimitiveKind(property map[string]any) string {
	switch declared := property["type"].(type) {
	case string:
		switch declared {
		case "string", "integer", "boolean":
			return declared
		}
	case []any:
		found := ""
		for _, entry := range declared {
			name, ok := entry.(string)
			if !ok || name == "null" {
				continue
			}
			switch name {
			case "string", "integer", "boolean":
				if found != "" && found != name {
					return ""
				}
				found = name
			default:
				return ""
			}
		}
		return found
	}
	return ""
}

func collectHeaderParams(schema map[string]any, path []string, out *[]headerParam, seen map[string]string) error {
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		return nil
	}
	names := make([]string, 0, len(properties))
	for name := range properties {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		property, ok := properties[name].(map[string]any)
		if !ok {
			continue
		}
		next := append(append([]string{}, path...), name)
		if raw, present := property["x-mcp-header"]; present {
			header, ok := raw.(string)
			if !ok || header == "" {
				return fmt.Errorf("x-mcp-header on %q must be a non-empty string", strings.Join(next, "."))
			}
			if !IsHTTPToken(header) {
				return fmt.Errorf("x-mcp-header %q on %q is not a valid HTTP header name", header, strings.Join(next, "."))
			}
			lowered := strings.ToLower(header)
			if previous, clash := seen[lowered]; clash {
				return fmt.Errorf("x-mcp-header %q is used by both %q and %q", header, previous, strings.Join(next, "."))
			}
			kind := schemaPrimitiveKind(property)
			if kind == "" {
				return fmt.Errorf("x-mcp-header %q on %q must name a string, integer or boolean", header, strings.Join(next, "."))
			}
			seen[lowered] = strings.Join(next, ".")
			*out = append(*out, headerParam{header: header, path: next, kind: kind})
		}
		if err := collectHeaderParams(property, next, out, seen); err != nil {
			return err
		}
	}
	return nil
}

func unreachableAnnotation(node any, inProperties bool) bool {
	switch typed := node.(type) {
	case map[string]any:
		for key, value := range typed {
			if key == "x-mcp-header" && !inProperties {
				return true
			}
			if key == "properties" {
				if nested, ok := value.(map[string]any); ok {
					for _, property := range nested {
						if unreachableAnnotation(property, true) {
							return true
						}
					}
					continue
				}
			}
			if key == "x-mcp-header" {
				continue
			}
			if unreachableAnnotation(value, false) {
				return true
			}
		}
	case []any:
		for _, entry := range typed {
			if unreachableAnnotation(entry, false) {
				return true
			}
		}
	}
	return false
}

// ToolRejection returns why a tool's header annotations are unsafe or unsupported, or an empty string when accepted.
func ToolRejection(inputSchemaJSON string) string {
	trimmed := strings.TrimSpace(inputSchemaJSON)
	if trimmed == "" {
		return ""
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(trimmed), &schema); err != nil {
		return "its input schema is not a JSON object"
	}
	var params []headerParam
	if err := collectHeaderParams(schema, nil, &params, map[string]string{}); err != nil {
		return err.Error()
	}
	if unreachableAnnotation(schema, false) {
		return "an x-mcp-header annotation sits somewhere the specification does not allow it to be read from"
	}
	return ""
}

func valueAtPath(arguments map[string]any, path []string) (any, bool) {
	var current any = arguments
	for _, segment := range path {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[segment]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func integerHeaderValue(number *big.Rat) (string, bool) {
	if number == nil || !number.IsInt() || !number.Num().IsInt64() {
		return "", false
	}
	return number.Num().String(), true
}

func paramHeaderValue(value any, kind string) (string, bool) {
	switch kind {
	case "string":
		text, ok := value.(string)
		return text, ok
	case "boolean":
		flag, ok := value.(bool)
		if !ok {
			return "", false
		}
		return strconv.FormatBool(flag), true
	case "integer":
		switch number := value.(type) {
		case float64:
			return integerHeaderValue(new(big.Rat).SetFloat64(number))
		case json.Number:
			parsed, ok := new(big.Rat).SetString(number.String())
			if !ok {
				return "", false
			}
			return integerHeaderValue(parsed)
		}
	}
	return "", false
}

func paramHeaders(inputSchemaJSON string, arguments map[string]any) ([]KeyValue, error) {
	trimmed := strings.TrimSpace(inputSchemaJSON)
	if trimmed == "" || len(arguments) == 0 {
		return nil, nil
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(trimmed), &schema); err != nil {
		return nil, nil
	}
	var params []headerParam
	if err := collectHeaderParams(schema, nil, &params, map[string]string{}); err != nil {
		return nil, err
	}
	rows := make([]KeyValue, 0, len(params))
	for _, param := range params {
		value, found := valueAtPath(arguments, param.path)
		if !found || value == nil {
			continue
		}
		text, ok := paramHeaderValue(value, param.kind)
		if !ok {
			continue
		}
		rows = append(rows, KeyValue{
			Key:     "Mcp-Param-" + param.header,
			Value:   EncodeHeaderValue(text),
			Enabled: true,
		})
	}
	return rows, nil
}

func protocolHeaders(req HTTPRequest) ([]KeyValue, error) {
	rows := []KeyValue{
		{Key: "Accept", Value: "application/json, text/event-stream", Enabled: true},
		{Key: "MCP-Protocol-Version", Value: protocolVersion(req), Enabled: true},
		{Key: "Mcp-Method", Value: req.MCPMethod, Enabled: true},
	}
	if methodNeedsName(req.MCPMethod) {
		rows = append(rows, KeyValue{
			Key:     "Mcp-Name",
			Value:   EncodeHeaderValue(strings.TrimSpace(req.MCPName)),
			Enabled: true,
		})
	}
	if req.MCPMethod == methodToolsCall {
		arguments, err := decodeJSONObject(req.MCPArguments, "the arguments")
		if err != nil {
			return nil, err
		}
		params, err := paramHeaders(req.MCPInputSchema, arguments)
		if err != nil {
			return nil, err
		}
		rows = append(rows, params...)
	}
	return rows, nil
}

func warningHeaderName(name string) string {
	trimmed := strings.TrimSpace(name)
	if IsHTTPToken(trimmed) {
		return http.CanonicalHeaderKey(trimmed)
	}
	return fmt.Sprintf("%q", trimmed)
}

func applyHeaders(existing []KeyValue, protocol []KeyValue) ([]KeyValue, []string) {
	owned := make(map[string]bool, len(protocol))
	for _, row := range protocol {
		owned[strings.ToLower(row.Key)] = true
	}
	kept := make([]KeyValue, 0, len(existing)+len(protocol))
	var replaced []string
	for _, row := range existing {
		key := strings.ToLower(strings.TrimSpace(row.Key))
		if owned[key] || strings.HasPrefix(key, "mcp-") {
			if row.Enabled && row.Key != "" {
				replaced = append(replaced, warningHeaderName(row.Key))
			}
			continue
		}
		kept = append(kept, row)
	}
	kept = append(kept, protocol...)

	var warnings []string
	if len(replaced) > 0 {
		sort.Strings(replaced)
		warnings = append(warnings, fmt.Sprintf(
			"MCP reserves %s, so the header you set was removed or replaced.",
			strings.Join(replaced, ", ")))
	}
	return kept, warnings
}
