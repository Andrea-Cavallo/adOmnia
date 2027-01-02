package requests

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

func covRequestDecodeWire(t *testing.T, payload string) SavedRequest {
	t.Helper()
	req, err := DecodeSavedRequest([]byte(payload))
	if err != nil {
		t.Fatalf("DecodeSavedRequest(%s): %v", payload, err)
	}
	return req
}

func TestCovRequestDecodeSavedRequestRejectsInvalidDocuments(t *testing.T) {
	tests := []struct {
		name    string
		payload string
	}{
		{name: "empty input", payload: ""},
		{name: "malformed object", payload: "{"},
		{name: "trailing data", payload: `{"name":"x"} trailing`},
		{name: "null document", payload: "null"},
		{name: "array document", payload: "[]"},
		{name: "string document", payload: `"request"`},
		{name: "number document", payload: "1"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := DecodeSavedRequest([]byte(test.payload)); err == nil || err.Error() != "invalid saved AI request JSON" {
				t.Fatalf("error = %v, want invalid saved AI request JSON", err)
			}
		})
	}
}

func TestCovRequestWireAllowsEmptyOptionalFeatures(t *testing.T) {
	tests := []struct {
		name    string
		payload string
	}{
		{
			name: "empty values do not enable legacy features",
			payload: `{
				"name":"plain",
				"provider":" OpEnAi ",
				"stream":false,
				"turnId":" ",
				"auth":{"type":" NONE "},
				"oauth":null,
				"oauth2":{},
				"http":{},
				"tools":[],
				"toolServers":null,
				"maxSteps":0
			}`,
		},
		{
			name:    "false zero and negative values remain disabled",
			payload: `{"stream":false,"turnId":"","auth":{},"oauth":false,"oauth2":0,"http":null,"tools":"","toolServers":[],"maxSteps":-2}`,
		},
		{
			name:    "provider matching ignores case and surrounding space",
			payload: `{"provider":"  AnThRoPiC  "}`,
		},
		{
			name:    "empty request uses the default provider",
			payload: `{}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := covRequestDecodeWire(t, test.payload)
			if req.unsupportedFeature != "" {
				t.Fatalf("unsupported feature = %q, want none", req.unsupportedFeature)
			}
			if err := validateSupported(req); err != nil {
				t.Fatalf("validateSupported: %v", err)
			}
		})
	}
}

func TestCovRequestWireRejectsUnsupportedFeaturesFailClosed(t *testing.T) {
	tests := []struct {
		name    string
		payload string
		want    string
	}{
		{name: "stream true", payload: `{"stream":true}`, want: unsupportedStreaming},
		{name: "stream wrong type", payload: `{"stream":"false"}`, want: unsupportedStreaming},
		{name: "stream case variant", payload: `{"StReAm":true}`, want: unsupportedStreaming},
		{name: "turn id", payload: `{"turnId":" abc "}`, want: unsupportedStreaming},
		{name: "turn id wrong type", payload: `{"turnId":42}`, want: unsupportedStreaming},
		{name: "turn id case variant", payload: `{"TURNID":"abc"}`, want: unsupportedStreaming},
		{name: "auth scalar fails closed as oauth", payload: `{"auth":true}`, want: unsupportedOAuth},
		{name: "auth type wrong type", payload: `{"auth":{"type":7}}`, want: "request authentication is managed by the AI connection"},
		{name: "auth basic is connection owned", payload: `{"auth":{"type":"basic"}}`, want: "request authentication is managed by the AI connection"},
		{name: "auth none with payload is not empty", payload: `{"auth":{"type":"none","token":""}}`, want: "request authentication is managed by the AI connection"},
		{name: "auth oauth kind", payload: `{"auth":{"type":"OAuth2"}}`, want: unsupportedOAuth},
		{name: "auth nested oauth", payload: `{"auth":{"oauth":{"token":"x"}}}`, want: unsupportedOAuth},
		{name: "auth key case variant", payload: `{"auth":{"TYPE":"oauth2"}}`, want: unsupportedOAuth},
		{name: "oauth payload", payload: `{"oauth":{"token":"x"}}`, want: unsupportedOAuth},
		{name: "oauth2 payload", payload: `{"oauth2":true}`, want: unsupportedOAuth},
		{name: "http scalar fails closed", payload: `{"http":true}`, want: "HTTP overrides are not supported for saved AI requests"},
		{name: "http auth is connection owned", payload: `{"http":{"auth":{"type":"basic"}}}`, want: "request authentication is managed by the AI connection"},
		{name: "http auth key case variant", payload: `{"http":{"AUTH":{"type":"basic"}}}`, want: "request authentication is managed by the AI connection"},
		{name: "http oauth", payload: `{"http":{"oauth":{"token":"x"}}}`, want: unsupportedOAuth},
		{name: "http oauth2", payload: `{"http":{"oauth2":true}}`, want: unsupportedOAuth},
		{name: "http tools", payload: `{"http":{"tools":[{"name":"x"}]}}`, want: unsupportedTools},
		{name: "http tool servers", payload: `{"http":{"toolServers":[{"name":"x"}]}}`, want: unsupportedTools},
		{name: "http other overrides", payload: `{"http":{"headers":{"X-Test":"y"}}}`, want: "HTTP overrides are not supported for saved AI requests"},
		{name: "tools", payload: `{"tools":[{}]}`, want: unsupportedTools},
		{name: "tools case variant", payload: `{"TOOLS":[{}]}`, want: unsupportedTools},
		{name: "tool servers", payload: `{"toolServers":[{}]}`, want: unsupportedTools},
		{name: "positive max steps", payload: `{"maxSteps":1}`, want: unsupportedTools},
		{name: "max steps wrong type", payload: `{"maxSteps":"1"}`, want: unsupportedTools},
		{name: "tool result block", payload: `{"messages":[{"role":"user","blocks":[{"type":"tool_result","id":"call","text":"bad"}]}]}`, want: unsupportedTools},
		{name: "unknown provider", payload: `{"provider":" gemini "}`, want: unsupportedProvider},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := covRequestDecodeWire(t, test.payload)
			err := validateSupported(req)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
}

func TestCovRequestWireFeaturePrecedenceCannotBeBypassed(t *testing.T) {
	tests := []struct {
		name    string
		payload string
		want    string
	}{
		{
			name:    "streaming wins over oauth",
			payload: `{"stream":true,"oauth":{"token":"x"}}`,
			want:    unsupportedStreaming,
		},
		{
			name:    "connection owned auth wins over later oauth field",
			payload: `{"auth":{"type":"basic"},"oauth":{"token":"x"}}`,
			want:    "request authentication is managed by the AI connection",
		},
		{
			name:    "http auth wins over later tools field",
			payload: `{"http":{"auth":{"type":"basic"}},"tools":[{}]}`,
			want:    "request authentication is managed by the AI connection",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateSupported(covRequestDecodeWire(t, test.payload))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
}

func TestCovRequestHasWireValueFailsClosedForMalformedValues(t *testing.T) {
	tests := []struct {
		name string
		raw  jsontext.Value
		want bool
	}{
		{name: "absent", raw: nil, want: false},
		{name: "whitespace", raw: jsontext.Value(" \n"), want: false},
		{name: "null", raw: jsontext.Value("null"), want: false},
		{name: "empty object", raw: jsontext.Value(`{}`), want: false},
		{name: "object", raw: jsontext.Value(`{"x":1}`), want: true},
		{name: "malformed object", raw: jsontext.Value(`{`), want: true},
		{name: "empty array", raw: jsontext.Value(`[]`), want: false},
		{name: "array", raw: jsontext.Value(`[0]`), want: true},
		{name: "malformed array", raw: jsontext.Value(`[`), want: true},
		{name: "empty string", raw: jsontext.Value(`""`), want: false},
		{name: "string", raw: jsontext.Value(`"x"`), want: true},
		{name: "malformed string", raw: jsontext.Value(`"`), want: true},
		{name: "false", raw: jsontext.Value(`false`), want: false},
		{name: "true", raw: jsontext.Value(`true`), want: true},
		{name: "malformed boolean", raw: jsontext.Value(`tru`), want: true},
		{name: "zero", raw: jsontext.Value(`0`), want: false},
		{name: "negative number", raw: jsontext.Value(`-1`), want: true},
		{name: "malformed number", raw: jsontext.Value(`nope`), want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := hasWireValue(test.raw); got != test.want {
				t.Fatalf("hasWireValue(%q) = %v, want %v", test.raw, got, test.want)
			}
		})
	}
}

func TestCovRequestValidateSupportedRejectsBothToolBlockKinds(t *testing.T) {
	for _, blockType := range []string{connections.BlockToolUse, connections.BlockToolResult} {
		t.Run(blockType, func(t *testing.T) {
			req := SavedRequest{Messages: []connections.Message{{
				Role:   "assistant",
				Blocks: []connections.Block{{Type: blockType}},
			}}}
			if err := validateSupported(req); err == nil || !strings.Contains(err.Error(), unsupportedTools) {
				t.Fatalf("error = %v, want %q", err, unsupportedTools)
			}
		})
	}
}
