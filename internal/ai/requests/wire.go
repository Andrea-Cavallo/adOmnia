package requests

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

const (
	unsupportedStreaming = "streaming execution is not supported; turn Stream off for this request"
	unsupportedOAuth     = "OAuth authentication is not supported for saved AI requests"
	unsupportedTools     = "tools are not supported for saved AI requests"
	unsupportedProvider  = "the requested AI provider is not supported"
)

// DecodeSavedRequest decodes the stable saved-request JSON shape and marks
// recognized but unsupported wire features. Raw OAuth, HTTP and tool payloads
// are deliberately discarded; only a fixed rejection reason is retained.
func DecodeSavedRequest(data []byte) (SavedRequest, error) {
	var req SavedRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return SavedRequest{}, errors.New("invalid saved AI request JSON")
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return SavedRequest{}, errors.New("invalid saved AI request JSON")
	}
	req.unsupportedFeature = unsupportedWireFeature(fields)
	return req, nil
}

// validateSupported rejects features before credential lookup or network I/O.
// Tool blocks are checked as well as tool declarations because a saved
// conversation can otherwise smuggle a tool call into an otherwise plain request.
func validateSupported(req SavedRequest) error {
	if req.Settings.Stream {
		return errors.New(unsupportedStreaming)
	}
	if req.unsupportedFeature != "" {
		return errors.New(req.unsupportedFeature)
	}
	if !knownProvider(req.Provider) {
		return errors.New(unsupportedProvider)
	}
	for _, message := range req.Messages {
		for _, block := range message.Blocks {
			if block.Type == connections.BlockToolUse || block.Type == connections.BlockToolResult {
				return errors.New(unsupportedTools)
			}
		}
	}
	return nil
}

func unsupportedWireFeature(fields map[string]jsontext.Value) string {
	if wireFlag(wireValue(fields, "stream")) || wireNonEmpty(wireValue(fields, "turnId")) {
		return unsupportedStreaming
	}
	if feature := unsupportedAuth(wireValue(fields, "auth")); feature != "" {
		return feature
	}
	if hasWireValue(wireValue(fields, "oauth")) {
		return unsupportedOAuth
	}
	if hasWireValue(wireValue(fields, "oauth2")) {
		return unsupportedOAuth
	}
	if feature := unsupportedHTTP(wireValue(fields, "http")); feature != "" {
		return feature
	}
	if hasWireValue(wireValue(fields, "tools")) || hasWireValue(wireValue(fields, "toolServers")) || wirePositive(wireValue(fields, "maxSteps")) {
		return unsupportedTools
	}
	return ""
}

func knownProvider(provider string) bool {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "", connections.ProviderOpenAI, connections.ProviderAnthropic:
		return true
	}
	return false
}

func unsupportedHTTP(raw jsontext.Value) string {
	if !hasWireValue(raw) {
		return ""
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return "HTTP overrides are not supported for saved AI requests"
	}
	if feature := unsupportedAuth(wireValue(fields, "auth")); feature != "" {
		return feature
	}
	if hasWireValue(wireValue(fields, "oauth")) || hasWireValue(wireValue(fields, "oauth2")) {
		return unsupportedOAuth
	}
	if hasWireValue(wireValue(fields, "tools")) || hasWireValue(wireValue(fields, "toolServers")) {
		return unsupportedTools
	}
	return "HTTP overrides are not supported for saved AI requests"
}

func unsupportedAuth(raw jsontext.Value) string {
	if !hasWireValue(raw) {
		return ""
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return unsupportedOAuth
	}
	var kind string
	if rawKind := wireValue(fields, "type"); rawKind != nil {
		if err := json.Unmarshal(rawKind, &kind); err != nil {
			return "request authentication is managed by the AI connection"
		}
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	if strings.Contains(kind, "oauth") || hasWireValue(wireValue(fields, "oauth")) || hasWireValue(wireValue(fields, "oauth2")) {
		return unsupportedOAuth
	}
	// Even non-OAuth request auth is owned by the connection. Accept only an
	// explicit, empty none object so a token cannot be silently discarded.
	if kind == "none" && len(fields) == 1 {
		return ""
	}
	return "request authentication is managed by the AI connection"
}

func wireFlag(raw jsontext.Value) bool {
	if !hasWireValue(raw) {
		return false
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return true
	}
	return value
}

func wirePositive(raw jsontext.Value) bool {
	if !hasWireValue(raw) {
		return false
	}
	var value float64
	if err := json.Unmarshal(raw, &value); err != nil {
		return true
	}
	return value > 0
}

func wireNonEmpty(raw jsontext.Value) bool {
	if !hasWireValue(raw) {
		return false
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return true
	}
	return strings.TrimSpace(value) != ""
}

// hasWireValue distinguishes an absent/empty optional feature from a real
// payload. Invalid optional values fail closed by returning true.
func hasWireValue(raw jsontext.Value) bool {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return false
	}
	switch trimmed[0] {
	case '{':
		var value map[string]jsontext.Value
		if err := json.Unmarshal(raw, &value); err != nil {
			return true
		}
		return len(value) > 0
	case '[':
		var value []jsontext.Value
		if err := json.Unmarshal(raw, &value); err != nil {
			return true
		}
		return len(value) > 0
	case '"':
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return true
		}
		return value != ""
	case 't', 'f':
		var value bool
		if err := json.Unmarshal(raw, &value); err != nil {
			return true
		}
		return value
	default:
		var value float64
		if err := json.Unmarshal(raw, &value); err != nil {
			return true
		}
		return value != 0
	}
}

// wireValue mirrors encoding/json's case-insensitive field matching for the
// raw feature check, so case variants cannot bypass fail-closed validation.
func wireValue(fields map[string]jsontext.Value, name string) jsontext.Value {
	for key, value := range fields {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return nil
}
