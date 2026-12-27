package oassync

import (
	jsonv1 "encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// nestedMap returns item[key] as a map, or nil when it is not one.
func nestedMap(item map[string]any, key string) map[string]any {
	value, ok := item[key].(map[string]any)
	if !ok {
		return nil
	}
	return value
}

// stringValue returns item[key] as a string, "" for any other type.
func stringValue(item map[string]any, key string) string {
	return stringFromAny(item[key])
}

func stringFromAny(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	default:
		return ""
	}
}

// textValue renders a scalar spec value as text: strings stay as they are,
// booleans and numbers become their JSON text, composite values their JSON
// encoding. encoding/json v1 keeps the text byte-identical to the port.
func textValue(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case jsonv1.Number:
		return v.String()
	default:
		encoded, err := jsonv1.Marshal(v)
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}

// arrayValue returns value as a slice, or nil when it is not one.
func arrayValue(value any) []any {
	items, _ := value.([]any)
	return items
}

// mapSlice returns the map elements of a slice, skipping anything else.
func mapSlice(value any) []map[string]any {
	if values, ok := value.([]map[string]any); ok {
		return values
	}
	values, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]map[string]any, 0, len(values))
	for _, value := range values {
		if mapped, ok := value.(map[string]any); ok {
			result = append(result, mapped)
		}
	}
	return result
}

// defaultString returns fallback when value is empty or blank.
func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// sortedKeys returns the keys of items in sorted order.
func sortedKeys[V any](items map[string]V) []string {
	keys := make([]string, 0, len(items))
	for key := range items {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
