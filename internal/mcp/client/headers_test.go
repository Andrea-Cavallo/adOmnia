package client

import (
	"strings"
	"testing"
)

func TestPrepareRequestMirrorsAnnotatedParameters(t *testing.T) {
	req := testRequest(methodToolsCall)
	req.MCPName = "execute_sql"
	req.MCPInputSchema = `{"type":"object","properties":{
		"region":{"type":"string","x-mcp-header":"Region"},
		"dryRun":{"type":"boolean","x-mcp-header":"DryRun"},
		"attempt":{"type":"integer","x-mcp-header":"Attempt"},
		"decimal":{"type":"integer","x-mcp-header":"Decimal"},
		"large":{"type":"integer","x-mcp-header":"Large"},
		"query":{"type":"string"}
	}}`
	req.MCPArguments = `{"region":"us-west1","dryRun":false,"attempt":3,"decimal":3.0,"large":9007199254740993,"query":"SELECT 1"}`
	prepared, _ := prepareTestRequest(t, req)

	for name, want := range map[string]string{
		"Mcp-Param-Region":  "us-west1",
		"Mcp-Param-DryRun":  "false",
		"Mcp-Param-Attempt": "3",
		"Mcp-Param-Decimal": "3",
		"Mcp-Param-Large":   "9007199254740993",
	} {
		if got := headerValue(prepared.Headers, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if got := headerValue(prepared.Headers, "Mcp-Param-Query"); got != "" {
		t.Errorf("an unannotated parameter was mirrored: %q", got)
	}
}

func TestHeaderValueEncodingRoundTripsUnsafeValues(t *testing.T) {
	values := []string{
		"plain-ASCII_123",
		" leading and trailing ",
		"Hello, 世界",
		"line\nbreak",
		"=?base64?b3JpZ2luYWw=?=",
	}
	for _, value := range values {
		encoded := EncodeHeaderValue(value)
		if got := DecodeHeaderValue(encoded); got != value {
			t.Errorf("DecodeHeaderValue(EncodeHeaderValue(%q)) = %q", value, got)
		}
	}
	if got := EncodeHeaderValue("plain"); got != "plain" {
		t.Errorf("plain value was unnecessarily encoded: %q", got)
	}
	malformed := "=?base64?not-base64?="
	if got := DecodeHeaderValue(malformed); got != malformed {
		t.Errorf("malformed sentinel changed to %q", got)
	}
}

func TestIsHTTPToken(t *testing.T) {
	for _, valid := range []string{"X-API-Key", "Mcp-Param-Region", "!#$%&'*+-.^_`|~"} {
		if !IsHTTPToken(valid) {
			t.Errorf("IsHTTPToken(%q) = false", valid)
		}
	}
	for _, invalid := range []string{"", "Bad Header", "X\nInjected", "Name:Value", "é"} {
		if IsHTTPToken(invalid) {
			t.Errorf("IsHTTPToken(%q) = true", invalid)
		}
	}
}

func TestToolRejectionRefusesInvalidHeaderAnnotations(t *testing.T) {
	cases := []struct {
		name   string
		schema string
		want   string
	}{
		{
			name:   "header name that is not a token",
			schema: `{"type":"object","properties":{"a":{"type":"string","x-mcp-header":"Bad Header"}}}`,
			want:   "not a valid HTTP header name",
		},
		{
			name:   "header name carrying a newline",
			schema: `{"type":"object","properties":{"a":{"type":"string","x-mcp-header":"X\nInjected"}}}`,
			want:   "not a valid HTTP header name",
		},
		{
			name: "two parameters claiming one header",
			schema: `{"type":"object","properties":{
				"a":{"type":"string","x-mcp-header":"Region"},
				"b":{"type":"string","x-mcp-header":"region"}
			}}`,
			want: "is used by both",
		},
		{
			name:   "annotation on a non-primitive",
			schema: `{"type":"object","properties":{"a":{"type":"number","x-mcp-header":"Amount"}}}`,
			want:   "must name a string, integer or boolean",
		},
		{
			name:   "unreachable annotation",
			schema: `{"type":"object","properties":{"a":{"type":"array","items":{"type":"string","x-mcp-header":"Item"}}}}`,
			want:   "does not allow it to be read from",
		},
		{
			name:   "empty annotation",
			schema: `{"type":"object","properties":{"a":{"type":"string","x-mcp-header":""}}}`,
			want:   "must be a non-empty string",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if reason := ToolRejection(tc.schema); !strings.Contains(reason, tc.want) {
				t.Errorf("ToolRejection = %q, want %q", reason, tc.want)
			}
			req := testRequest(methodToolsCall)
			req.MCPName = "bad_tool"
			req.MCPInputSchema = tc.schema
			_, _, err := PrepareRequest(req, 1)
			if err == nil || !strings.Contains(err.Error(), "cannot be called") {
				t.Errorf("PrepareRequest error = %v", err)
			}
		})
	}
}

func TestPrepareRequestRemovesReservedHeaderSmuggling(t *testing.T) {
	req := testRequest(methodToolsCall)
	req.MCPName = "real_tool"
	req.Headers = []KeyValue{
		{Key: " mcp-name ", Value: "spoofed", Enabled: true},
		{Key: "MCP-Protocol-Version", Value: "1900-01-01", Enabled: true},
		{Key: "Mcp-Session-Id", Value: "stolen-session", Enabled: true},
		{Key: "Mcp-Param-Region", Value: "spoofed-region", Enabled: true},
		{Key: "Mcp-Name\r\nX-Injected", Value: "yes", Enabled: true},
		{Key: "Mcp-Disabled", Value: "removed", Enabled: false},
		{Key: "Accept", Value: "text/plain", Enabled: true},
		{Key: "X-Trace", Value: "keep-me", Enabled: true},
	}
	prepared, warnings := prepareTestRequest(t, req)

	if got := headerValue(prepared.Headers, "Mcp-Name"); got != "real_tool" {
		t.Errorf("Mcp-Name = %q", got)
	}
	if count := headerCount(prepared.Headers, "Mcp-Name"); count != 1 {
		t.Errorf("Mcp-Name occurs %d times", count)
	}
	if got := headerValue(prepared.Headers, "MCP-Protocol-Version"); got != DefaultProtocolVersion {
		t.Errorf("protocol version = %q", got)
	}
	for _, name := range []string{"Mcp-Session-Id", "Mcp-Param-Region", "Mcp-Disabled", "X-Injected"} {
		if got := headerValue(prepared.Headers, name); got != "" {
			t.Errorf("reserved header %s survived as %q", name, got)
		}
	}
	if got := headerValue(prepared.Headers, "X-Trace"); got != "keep-me" {
		t.Errorf("unrelated header = %q", got)
	}
	if got := headerValue(prepared.Headers, "Accept"); got != "application/json, text/event-stream" {
		t.Errorf("Accept = %q", got)
	}
	joined := strings.Join(warnings, " ")
	if strings.ContainsAny(joined, "\r\n") {
		t.Errorf("warning contains raw control characters: %q", joined)
	}
	for _, name := range []string{"Mcp-Name", "Mcp-Session-Id", "Mcp-Param-Region", "Accept"} {
		if !strings.Contains(joined, name) {
			t.Errorf("warning %q does not mention %s", joined, name)
		}
	}
}
