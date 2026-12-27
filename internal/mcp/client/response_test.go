package client

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func responseWithBody(contentType, body string) HTTPResponse {
	return HTTPResponse{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Headers:    []KeyValue{{Key: "Content-Type", Value: contentType, Enabled: true}},
		Body:       body,
	}
}

func TestDecodeResponseReadsAStreamedAnswer(t *testing.T) {
	body := ": keep-alive\n\n" +
		"event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progress\":1}}\n\n" +
		"data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progress\":2}}\n\n" +
		"data: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"resultType\":\"complete\",\"content\":[{\"type\":\"text\",\"text\":\"done\"}]}}\n\n"
	resp := DecodeResponse(testRequest(methodToolsCall), responseWithBody("text/event-stream; charset=utf-8", body), nil)
	if resp.Error != "" {
		t.Fatalf("DecodeResponse: %s", resp.Error)
	}
	if len(resp.Notifications) != 2 {
		t.Errorf("notifications = %+v", resp.Notifications)
	}
	if len(resp.Content) != 1 || resp.Content[0].Text != "done" {
		t.Errorf("content = %+v", resp.Content)
	}
	if resp.ResultType != "complete" || resp.ProtocolVersion != DefaultProtocolVersion {
		t.Errorf("result metadata = %+v", resp)
	}
	if resp.HTTP.Body != body {
		t.Error("the raw SSE body was not preserved")
	}
}

func TestParseEventStreamFraming(t *testing.T) {
	frames := ParseEventStream(strings.Join([]string{
		": comment only",
		"",
		"event: message",
		"data: {\"a\":1}",
		"",
		"data: line one",
		"data: line two",
		"",
		"data: {\"b\":2}",
	}, "\r\n"))
	want := []string{`{"a":1}`, "line one\nline two", `{"b":2}`}
	if !reflect.DeepEqual(frames, want) {
		t.Fatalf("frames = %q, want %q", frames, want)
	}
}

func TestDecodeResponseListsToolsAndServerIdentity(t *testing.T) {
	httpResponse := responseWithBody("application/json", `{
		"jsonrpc":"2.0","id":1,"result":{
			"resultType":"complete",
			"tools":[{
				"name":"get_weather","title":"Weather","description":"Current weather",
				"inputSchema":{"type":"object","properties":{"location":{"type":"string"}}},
				"outputSchema":{"type":"object","properties":{"temperature":{"type":"number"}}}
			}],
			"resources":[{"uri":"file:///a.txt","name":"A"}],
			"prompts":[{"name":"welcome","arguments":[{"name":"user"}]}],
			"nextCursor":"page-2","ttlMs":300000,"cacheScope":"public",
			"supportedVersions":["2026-07-28"],
			"capabilities":{"tools":{},"resources":{}},
			"instructions":"Weather utilities.",
			"_meta":{"io.modelcontextprotocol/serverInfo":{"name":"ExampleServer","version":"1.2.3"}}
		}
	}`)
	resp := DecodeResponse(testRequest(methodToolsList), httpResponse, nil)
	if resp.Error != "" {
		t.Fatalf("DecodeResponse: %s", resp.Error)
	}
	if len(resp.Tools) != 1 {
		t.Fatalf("tools = %+v", resp.Tools)
	}
	tool := resp.Tools[0]
	if tool.Name != "get_weather" || tool.Title != "Weather" || tool.Rejected != "" {
		t.Errorf("tool = %+v", tool)
	}
	if !strings.Contains(tool.InputSchema, "location") || !strings.Contains(tool.OutputSchema, "temperature") {
		t.Errorf("schemas were dropped: %+v", tool)
	}
	if len(resp.Resources) != 1 || resp.Resources[0].URI != "file:///a.txt" {
		t.Errorf("resources = %+v", resp.Resources)
	}
	if len(resp.Prompts) != 1 || !strings.Contains(resp.Prompts[0].Arguments, "user") {
		t.Errorf("prompts = %+v", resp.Prompts)
	}
	if resp.NextCursor != "page-2" || resp.TTLMs != 300000 || resp.CacheScope != "public" {
		t.Errorf("paging and caching hints = %+v", resp)
	}
	if resp.ServerName != "ExampleServer" || resp.ServerVersion != "1.2.3" || resp.Instructions != "Weather utilities." {
		t.Errorf("server identity = %+v", resp)
	}
	if !reflect.DeepEqual(resp.SupportedVersions, []string{DefaultProtocolVersion}) {
		t.Errorf("supportedVersions = %v", resp.SupportedVersions)
	}
	if !reflect.DeepEqual(resp.Capabilities, []string{"resources", "tools"}) {
		t.Errorf("capabilities = %v", resp.Capabilities)
	}
}

func TestDecodeResponseReadsResourceContent(t *testing.T) {
	t.Run("contents", func(t *testing.T) {
		httpResponse := responseWithBody("application/json", `{"jsonrpc":"2.0","id":1,"result":{"contents":[{"uri":"file:///a.txt","mimeType":"text/plain","text":"hello"}]}}`)
		resp := DecodeResponse(testRequest(methodResourcesRead), httpResponse, nil)
		if len(resp.Content) != 1 || resp.Content[0].Text != "hello" || resp.Content[0].URI != "file:///a.txt" {
			t.Fatalf("content = %+v", resp.Content)
		}
	})

	t.Run("nested resource", func(t *testing.T) {
		httpResponse := responseWithBody("application/json", `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"resource","resource":{"uri":"file:///b.bin","mimeType":"application/octet-stream","blob":"AAE="}}]}}`)
		resp := DecodeResponse(testRequest(methodToolsCall), httpResponse, nil)
		if len(resp.Content) != 1 || resp.Content[0].Data != "AAE=" || resp.Content[0].URI != "file:///b.bin" {
			t.Fatalf("content = %+v", resp.Content)
		}
	})
}

func TestDecodeResponseCarriesInputRequired(t *testing.T) {
	httpResponse := responseWithBody("application/json", `{
		"jsonrpc":"2.0","id":1,"result":{
			"resultType":"input_required",
			"inputRequests":{"github_login":{"method":"elicitation/create"}},
			"requestState":"opaque-state"
		}
	}`)
	resp := DecodeResponse(testRequest(methodToolsCall), httpResponse, nil)
	if resp.ResultType != "input_required" || !strings.Contains(resp.InputRequests, "github_login") || resp.RequestState != "opaque-state" {
		t.Fatalf("response = %+v", resp)
	}
}

func TestDecodeResponseSurfacesToolAndProtocolErrors(t *testing.T) {
	t.Run("tool execution", func(t *testing.T) {
		httpResponse := responseWithBody("application/json", `{"jsonrpc":"2.0","id":1,"result":{"resultType":"complete","isError":true,"content":[{"type":"text","text":"Invalid departure date"}]}}`)
		resp := DecodeResponse(testRequest(methodToolsCall), httpResponse, nil)
		if !resp.IsError || resp.Error != "" || len(resp.Content) != 1 {
			t.Fatalf("response = %+v", resp)
		}
	})

	t.Run("protocol", func(t *testing.T) {
		httpResponse := responseWithBody("application/json", `{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"Method not found","data":{"supported":["2025-06-18"]}}}`)
		httpResponse.StatusCode = http.StatusNotFound
		resp := DecodeResponse(testRequest(methodPromptsList), httpResponse, nil)
		if resp.RPCErrorCode != -32601 || resp.RPCErrorMessage != "Method not found" || !strings.Contains(resp.RPCErrorData, "2025-06-18") {
			t.Fatalf("response = %+v", resp)
		}
		if resp.HTTP.StatusCode != http.StatusNotFound {
			t.Errorf("HTTP status = %d", resp.HTTP.StatusCode)
		}
	})
}

func TestDecodeResponseRejectsMissingOrInvalidJSONRPC(t *testing.T) {
	for _, body := range []string{
		"",
		"not-json",
		`{"jsonrpc":"1.0","id":1,"result":{}}`,
		`{"jsonrpc":"2.0","id":1,"method":"notifications/progress"}`,
	} {
		resp := DecodeResponse(testRequest(methodToolsList), responseWithBody("application/json", body), nil)
		if resp.Error == "" {
			t.Errorf("body %q was accepted: %+v", body, resp)
		}
	}
}

func TestDecodeResponseValidatesStructuredContent(t *testing.T) {
	req := testRequest(methodToolsCall)
	req.MCPOutputSchema = `{"type":"object","properties":{"temperature":{"type":"number"}},"required":["temperature"]}`

	t.Run("matching", func(t *testing.T) {
		httpResponse := responseWithBody("application/json", `{"jsonrpc":"2.0","id":1,"result":{"structuredContent":{"temperature":22.5}}}`)
		resp := DecodeResponse(req, httpResponse, nil)
		if len(resp.Warnings) != 0 || resp.StructuredContent == "" {
			t.Fatalf("response = %+v", resp)
		}
	})

	t.Run("contradiction", func(t *testing.T) {
		httpResponse := responseWithBody("application/json", `{"jsonrpc":"2.0","id":1,"result":{"structuredContent":{"temperature":"warm"}}}`)
		resp := DecodeResponse(req, httpResponse, nil)
		if !strings.Contains(strings.Join(resp.Warnings, " "), "structuredContent does not match") {
			t.Fatalf("warnings = %v", resp.Warnings)
		}
		if resp.StructuredContent == "" {
			t.Error("structured content was dropped")
		}
	})
}

func TestDecodeResponseRefusesTruncatedOrFailedHTTPBodies(t *testing.T) {
	truncated := responseWithBody("application/json", `{"jsonrpc":"2.0"`)
	truncated.BodyTruncated = true
	resp := DecodeResponse(testRequest(methodToolsList), truncated, nil)
	if !strings.Contains(resp.Error, "truncated") || resp.Result != "" || !resp.HTTP.BodyTruncated {
		t.Fatalf("truncated response = %+v", resp)
	}

	failed := responseWithBody("application/json", "")
	failed.Error = "network failed"
	resp = DecodeResponse(testRequest(methodToolsList), failed, nil)
	if resp.Error != "network failed" {
		t.Fatalf("HTTP error = %q", resp.Error)
	}
}
