package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"reflect"
	"sort"
	"strings"
)

// MaxResponseBodyBytes is the largest MCP response body accepted by DecodeResponse.
const MaxResponseBodyBytes int64 = 100 * 1024 * 1024

// ReadResponseBody reads at most maxSize bytes and reports whether another byte was present.
func ReadResponseBody(body io.Reader, maxSize int64) ([]byte, bool, error) {
	if body == nil {
		return nil, false, fmt.Errorf("response body reader is nil")
	}
	if maxSize < 0 {
		return nil, false, fmt.Errorf("response body limit must not be negative")
	}
	if maxSize == math.MaxInt64 {
		return nil, false, fmt.Errorf("response body limit is too large")
	}
	bodyBytes, readErr := io.ReadAll(io.LimitReader(body, maxSize+1))
	if readErr != nil {
		readErr = fmt.Errorf("reading MCP response body: %w", readErr)
	}
	if int64(len(bodyBytes)) <= maxSize {
		return bodyBytes, false, readErr
	}
	return bodyBytes[:int(maxSize)], true, readErr
}

// RedactSecrets replaces literal and JSON-escaped secret values, longest first to avoid partial masks.
func RedactSecrets(text string, secrets []string) string {
	if text == "" || len(secrets) == 0 {
		return text
	}
	unique := make(map[string]struct{}, len(secrets))
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		unique[secret] = struct{}{}
		for _, escaped := range jsonEscapedForms(secret) {
			unique[escaped] = struct{}{}
		}
	}
	ordered := make([]string, 0, len(unique))
	for secret := range unique {
		ordered = append(ordered, secret)
	}
	sort.Slice(ordered, func(i, j int) bool { return len(ordered[i]) > len(ordered[j]) })
	for _, secret := range ordered {
		text = strings.ReplaceAll(text, secret, "[secret]")
	}
	return text
}

func jsonEscapedForms(secret string) []string {
	if !strings.ContainsAny(secret, "\"\\<>&\u2028\u2029") && strings.IndexFunc(secret, func(r rune) bool { return r < 0x20 }) < 0 {
		return nil
	}
	forms := make([]string, 0, 2)
	for _, escapeHTML := range []bool{true, false} {
		var buf bytes.Buffer
		encoder := json.NewEncoder(&buf)
		encoder.SetEscapeHTML(escapeHTML)
		if err := encoder.Encode(secret); err != nil {
			continue
		}
		encoded := strings.TrimSuffix(buf.String(), "\n")
		forms = append(forms, encoded[1:len(encoded)-1])
	}
	return forms
}

// RedactResponse masks literal, JSON-escaped, query-escaped, and path-escaped secrets in every response string field.
func RedactResponse(response *MCPResponse, secrets []string) {
	if response == nil {
		return
	}
	variants := make([]string, 0, len(secrets)*3)
	for _, value := range secrets {
		if value == "" {
			continue
		}
		variants = append(variants, value, url.QueryEscape(value), url.PathEscape(value))
	}
	if len(variants) == 0 {
		return
	}
	redactStringValues(reflect.ValueOf(response), variants)
}

func redactStringValues(value reflect.Value, secrets []string) {
	switch value.Kind() {
	case reflect.Pointer:
		if !value.IsNil() {
			redactStringValues(value.Elem(), secrets)
		}
	case reflect.Struct:
		for _, field := range value.Fields() {
			if field.CanSet() {
				redactStringValues(field, secrets)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < value.Len(); i++ {
			if value.Index(i).CanSet() {
				redactStringValues(value.Index(i), secrets)
			}
		}
	case reflect.String:
		if value.CanSet() {
			value.SetString(RedactSecrets(value.String(), secrets))
		}
	}
}
