package client

import (
	"encoding/json"
	"strings"
	"testing"
)

func testRequest(method string) HTTPRequest {
	return HTTPRequest{
		URL:       "https://example.test/mcp",
		MCPMethod: method,
		Client:    ClientInfo{Name: "adOmnia", Version: "test"},
	}
}

func prepareTestRequest(t *testing.T, req HTTPRequest) (HTTPRequest, []string) {
	t.Helper()
	prepared, warnings, err := PrepareRequest(req, 1)
	if err != nil {
		t.Fatalf("PrepareRequest: %v", err)
	}
	return prepared, warnings
}

func decodeEnvelope(t *testing.T, req HTTPRequest) map[string]any {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal([]byte(req.Body), &decoded); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	return decoded
}

func envelopeParams(t *testing.T, req HTTPRequest) map[string]any {
	t.Helper()
	envelope := decodeEnvelope(t, req)
	params, ok := envelope["params"].(map[string]any)
	if !ok {
		t.Fatalf("envelope carried no params: %+v", envelope)
	}
	return params
}

func headerValue(rows []KeyValue, name string) string {
	for _, row := range rows {
		if strings.EqualFold(strings.TrimSpace(row.Key), name) {
			return row.Value
		}
	}
	return ""
}

func headerCount(rows []KeyValue, name string) int {
	count := 0
	for _, row := range rows {
		if strings.EqualFold(strings.TrimSpace(row.Key), name) {
			count++
		}
	}
	return count
}

func TestPrepareRequestBuildsEnvelopeAndMirroredHeaders(t *testing.T) {
	req := testRequest(methodToolsCall)
	req.MCPName = "get_weather"
	req.MCPArguments = `{"location":"Seattle"}`
	prepared, _ := prepareTestRequest(t, req)

	if prepared.Method != "POST" || prepared.BodyType != "json" || prepared.BodyFilePath != "" || prepared.FormData != nil {
		t.Fatalf("prepared request = %+v", prepared)
	}
	if got := headerValue(prepared.Headers, "Mcp-Method"); got != methodToolsCall {
		t.Errorf("Mcp-Method = %q", got)
	}
	if got := headerValue(prepared.Headers, "Mcp-Name"); got != "get_weather" {
		t.Errorf("Mcp-Name = %q", got)
	}
	protocol := headerValue(prepared.Headers, "MCP-Protocol-Version")
	if protocol != DefaultProtocolVersion {
		t.Errorf("MCP-Protocol-Version = %q", protocol)
	}
	accept := headerValue(prepared.Headers, "Accept")
	if !strings.Contains(accept, "application/json") || !strings.Contains(accept, "text/event-stream") {
		t.Errorf("Accept = %q", accept)
	}

	envelope := decodeEnvelope(t, prepared)
	if envelope["jsonrpc"] != "2.0" || envelope["id"] != float64(1) || envelope["method"] != methodToolsCall {
		t.Errorf("envelope = %+v", envelope)
	}
	params := envelopeParams(t, prepared)
	if params["name"] != "get_weather" {
		t.Errorf("params.name = %v", params["name"])
	}
	arguments, ok := params["arguments"].(map[string]any)
	if !ok || arguments["location"] != "Seattle" {
		t.Errorf("params.arguments = %+v", params["arguments"])
	}
	meta, ok := params["_meta"].(map[string]any)
	if !ok {
		t.Fatal("params carried no _meta")
	}
	if meta[metaProtocolVersion] != protocol {
		t.Errorf("body protocol = %v, header = %q", meta[metaProtocolVersion], protocol)
	}
	info := meta[metaClientInfo].(map[string]any)
	if info["name"] != "adOmnia" || info["version"] != "test" {
		t.Errorf("clientInfo = %+v", info)
	}
	capabilities := meta[metaClientCaps].(map[string]any)
	if _, declared := capabilities["sampling"]; declared {
		t.Error("the client must not declare sampling without a model")
	}
	if _, declared := capabilities["elicitation"]; !declared {
		t.Error("elicitation capability is missing")
	}
}

func TestPrepareRequestCarriesCursorAndInputResponses(t *testing.T) {
	t.Run("cursor", func(t *testing.T) {
		req := testRequest(methodToolsList)
		req.MCPCursor = " page-1 "
		prepared, _ := prepareTestRequest(t, req)
		if got := envelopeParams(t, prepared)["cursor"]; got != "page-1" {
			t.Errorf("cursor = %v", got)
		}
		if got := headerValue(prepared.Headers, "Mcp-Name"); got != "" {
			t.Errorf("tools/list sent Mcp-Name %q", got)
		}
	})

	t.Run("input responses", func(t *testing.T) {
		req := testRequest(methodToolsCall)
		req.MCPName = "login"
		req.MCPArguments = `{"scope":"repo"}`
		req.MCPInputResponses = `{"github_login":{"action":"accept"}}`
		req.MCPRequestState = " opaque-state "
		prepared, _ := prepareTestRequest(t, req)
		params := envelopeParams(t, prepared)
		if _, ok := params["inputResponses"].(map[string]any)["github_login"]; !ok {
			t.Errorf("inputResponses = %+v", params["inputResponses"])
		}
		if params["requestState"] != "opaque-state" {
			t.Errorf("requestState = %v", params["requestState"])
		}
		if args := params["arguments"].(map[string]any); args["scope"] != "repo" {
			t.Errorf("arguments = %+v", args)
		}
	})
}

func TestPrepareRequestUsesURIForResourceRead(t *testing.T) {
	req := testRequest(methodResourcesRead)
	req.MCPName = "file:///a.txt"
	prepared, _ := prepareTestRequest(t, req)
	params := envelopeParams(t, prepared)
	if params["uri"] != "file:///a.txt" {
		t.Errorf("uri = %v", params["uri"])
	}
	if _, present := params["name"]; present {
		t.Errorf("resources/read used name instead of uri: %+v", params)
	}
	if got := headerValue(prepared.Headers, "Mcp-Name"); got != "file:///a.txt" {
		t.Errorf("Mcp-Name = %q", got)
	}
}

func TestPrepareRequestRefusesInvalidCalls(t *testing.T) {
	missingVersion := testRequest(methodToolsList)
	missingVersion.Client.Version = ""
	badVersion := testRequest(methodToolsList)
	badVersion.MCPProtocolVersion = "2026-07-28\r\nX-Injected: yes"
	trailingJSON := testRequest(methodToolsCall)
	trailingJSON.MCPName = "x"
	trailingJSON.MCPArguments = `{} {}`

	cases := []struct {
		name string
		req  HTTPRequest
		want string
	}{
		{name: "no endpoint", req: HTTPRequest{MCPMethod: methodToolsList}, want: "no MCP endpoint"},
		{name: "no method", req: testRequest(""), want: "choose a method"},
		{name: "unknown method", req: testRequest("sampling/createMessage"), want: "not a supported MCP method"},
		{name: "missing tool name", req: testRequest(methodToolsCall), want: "needs a name"},
		{name: "invalid arguments", req: func() HTTPRequest {
			req := testRequest(methodToolsCall)
			req.MCPName = "x"
			req.MCPArguments = "{oops"
			return req
		}(), want: "not a JSON object"},
		{name: "trailing JSON value", req: trailingJSON, want: "exactly one JSON object"},
		{name: "missing client version", req: missingVersion, want: "client version is required"},
		{name: "header injection in protocol version", req: badVersion, want: "visible ASCII"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := PrepareRequest(tc.req, 1)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestMethodsReturnsAnIndependentSlice(t *testing.T) {
	first := Methods()
	first[0] = "changed"
	if second := Methods(); second[0] != methodDiscover {
		t.Fatalf("Methods shared its backing array: %v", second)
	}
}
