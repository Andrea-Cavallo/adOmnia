package connections

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"strings"
	"testing"
)

func covAIAnthropicObject(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal(body, &object); err != nil {
		t.Fatalf("decode request body: %v\n%s", err, body)
	}
	return object
}

func covAIAnthropicMap(t *testing.T, value any) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("value has type %T, want an object", value)
	}
	return object
}

func covAIAnthropicList(t *testing.T, value any) []any {
	t.Helper()
	list, ok := value.([]any)
	if !ok {
		t.Fatalf("value has type %T, want an array", value)
	}
	return list
}

func TestCovAIAnthropicRequestCachesSystemToolsAndLastTextBlock(t *testing.T) {
	req := Request{
		Model:  "claude-test",
		System: "Be precise",
		Messages: []Message{
			{Role: "user", Blocks: []Block{{Type: BlockText, Text: "Question"}}},
			{Role: "assistant", Blocks: []Block{
				{Type: BlockThinking, Text: "first thought", Signature: "sig-1"},
				{Type: BlockRedacted, Data: "redacted"},
				{Type: BlockText, Text: "Answer"},
				{Type: BlockThinking, Text: "last thought", Signature: "sig-2"},
			}},
		},
		Settings: Settings{CachePrompt: true, Stream: true},
	}
	tools := []Tool{
		{Name: "first", Schema: jsontext.Value(`{"properties":{}}`)},
		{Name: "second", Description: "Second tool", Schema: jsontext.Value(`not json`)},
	}

	encoded, headers, err := BuildAnthropicRequest(req, tools)
	if err != nil {
		t.Fatal(err)
	}
	body := covAIAnthropicObject(t, encoded)
	if !strings.Contains(string(encoded), `"max_tokens":8192`) || body["stream"] != true {
		t.Fatalf("default request fields are wrong: %s", encoded)
	}
	if len(headers) != 1 || headers[0].Value != anthropicVersion || !headers[0].Enabled {
		t.Fatalf("headers = %+v", headers)
	}

	system := covAIAnthropicList(t, body["system"])
	if len(system) != 1 {
		t.Fatalf("system = %#v", system)
	}
	systemBlock := covAIAnthropicMap(t, system[0])
	if systemBlock["text"] != "Be precise" || covAIAnthropicMap(t, systemBlock["cache_control"])["type"] != "ephemeral" {
		t.Fatalf("cached system block = %#v", systemBlock)
	}

	toolList := covAIAnthropicList(t, body["tools"])
	if len(toolList) != 2 {
		t.Fatalf("tools = %#v", toolList)
	}
	firstTool := covAIAnthropicMap(t, toolList[0])
	if _, ok := firstTool["description"]; ok {
		t.Fatalf("empty description was emitted: %#v", firstTool)
	}
	if _, ok := firstTool["cache_control"]; ok {
		t.Fatalf("only the last tool should be cached: %#v", firstTool)
	}
	if got := covAIAnthropicMap(t, firstTool["input_schema"])["type"]; got != "object" {
		t.Fatalf("missing schema type was not defaulted: %#v", firstTool)
	}
	secondTool := covAIAnthropicMap(t, toolList[1])
	if secondTool["description"] != "Second tool" || covAIAnthropicMap(t, secondTool["cache_control"])["type"] != "ephemeral" {
		t.Fatalf("second tool = %#v", secondTool)
	}
	schema := covAIAnthropicMap(t, secondTool["input_schema"])
	if schema["type"] != "object" || covAIAnthropicMap(t, schema["properties"]) == nil {
		t.Fatalf("invalid schema did not use the empty object default: %#v", schema)
	}

	messages := covAIAnthropicList(t, body["messages"])
	if len(messages) != 2 {
		t.Fatalf("messages = %#v", messages)
	}
	firstContent := covAIAnthropicList(t, covAIAnthropicMap(t, messages[0])["content"])
	if _, ok := covAIAnthropicMap(t, firstContent[0])["cache_control"]; ok {
		t.Fatalf("an earlier message was cached: %#v", firstContent[0])
	}
	lastContent := covAIAnthropicList(t, covAIAnthropicMap(t, messages[1])["content"])
	if len(lastContent) != 4 {
		t.Fatalf("assistant content = %#v", lastContent)
	}
	for _, index := range []int{0, 1, 3} {
		if _, ok := covAIAnthropicMap(t, lastContent[index])["cache_control"]; ok {
			t.Fatalf("thinking block %d should not be cached: %#v", index, lastContent[index])
		}
	}
	text := covAIAnthropicMap(t, lastContent[2])
	if text["type"] != BlockText || covAIAnthropicMap(t, text["cache_control"])["type"] != "ephemeral" {
		t.Fatalf("last text block was not cached: %#v", text)
	}
}

func TestCovAIAnthropicRequestPlainSystemAndMaxTokens(t *testing.T) {
	for _, tc := range []struct {
		name      string
		maxTokens int
		want      string
	}{
		{name: "explicit positive limit", maxTokens: 128, want: `"max_tokens":128`},
		{name: "negative limit uses default", maxTokens: -5, want: `"max_tokens":8192`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			encoded, _, err := BuildAnthropicRequest(Request{
				Model:    "claude-test",
				System:   "Plain system",
				Settings: Settings{MaxTokens: tc.maxTokens},
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			body := covAIAnthropicObject(t, encoded)
			if body["system"] != "Plain system" || !strings.Contains(string(encoded), tc.want) {
				t.Fatalf("body = %s", encoded)
			}
		})
	}

	encoded, _, err := BuildAnthropicRequest(Request{System: " \t\n "}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := covAIAnthropicObject(t, encoded)["system"]; ok {
		t.Fatalf("whitespace-only system was emitted: %s", encoded)
	}
}

func TestCovAIAnthropicRequestHeaderDeduplicationHonorsEnabledState(t *testing.T) {
	for _, tc := range []struct {
		name       string
		header     Header
		wantHeader bool
	}{
		{name: "disabled header does not suppress default", header: Header{Key: " Anthropic-Version ", Enabled: false}, wantHeader: true},
		{name: "enabled header is case insensitive", header: Header{Key: " Anthropic-Version ", Enabled: true}, wantHeader: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, headers, err := BuildAnthropicRequest(Request{Headers: []Header{tc.header}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(headers) == 1; got != tc.wantHeader {
				t.Fatalf("headers = %+v, want default present %v", headers, tc.wantHeader)
			}
		})
	}
}

func TestCovAIAnthropicRequestRejectsInvalidSamplingJSON(t *testing.T) {
	temperature := math.NaN()
	body, headers, err := BuildAnthropicRequest(Request{Settings: Settings{Temperature: &temperature}}, nil)
	if err == nil {
		t.Fatal("NaN temperature must fail JSON encoding")
	}
	if body != nil || headers != nil {
		t.Fatalf("failed build returned body %s and headers %+v", body, headers)
	}
}

func TestCovAIAnthropicRequestFiltersBlocksByRoleAndContent(t *testing.T) {
	req := Request{Messages: []Message{
		{Role: "user", Blocks: []Block{
			{Type: BlockImage, MediaType: "image/png", Data: "aW1hZ2U="},
			{Type: BlockImage, MediaType: "image/png"},
			{Type: BlockText, Text: "user text"},
			{Type: BlockText},
			{Type: BlockThinking, Text: "not allowed", Signature: "sig"},
			{Type: BlockRedacted, Data: "not allowed"},
			{Type: BlockToolUse, ID: "call-user", Name: "not_allowed", Input: `{}`},
			{Type: BlockToolResult, ID: "call-ok", Text: "result"},
			{Type: BlockToolResult, ID: "call-bad", Text: "failed", IsError: true},
			{Type: "future_block", Text: "ignored"},
		}},
		{Role: "assistant", Blocks: []Block{
			{Type: BlockImage, MediaType: "image/png", Data: "aW1hZ2U="},
			{Type: BlockText, Text: "assistant text"},
			{Type: BlockThinking, Text: "signed", Signature: "sig"},
			{Type: BlockRedacted, Data: "redacted"},
			{Type: BlockRedacted},
			{Type: BlockToolUse, ID: "call-assistant", Name: "lookup", Input: `{"q":"adOmnia"}`},
		}},
	}}

	encoded, _, err := BuildAnthropicRequest(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	messages := covAIAnthropicList(t, covAIAnthropicObject(t, encoded)["messages"])
	if len(messages) != 2 {
		t.Fatalf("messages = %#v", messages)
	}
	userContent := covAIAnthropicList(t, covAIAnthropicMap(t, messages[0])["content"])
	if len(userContent) != 4 {
		t.Fatalf("user content = %#v", userContent)
	}
	image := covAIAnthropicMap(t, userContent[0])
	source := covAIAnthropicMap(t, image["source"])
	if image["type"] != BlockImage || source["type"] != "base64" || source["media_type"] != "image/png" || source["data"] != "aW1hZ2U=" {
		t.Fatalf("image block = %#v", image)
	}
	normalResult := covAIAnthropicMap(t, userContent[2])
	if normalResult["type"] != BlockToolResult || normalResult["tool_use_id"] != "call-ok" {
		t.Fatalf("normal tool result = %#v", normalResult)
	}
	if _, ok := normalResult["is_error"]; ok {
		t.Fatalf("successful result marked as error: %#v", normalResult)
	}
	errorResult := covAIAnthropicMap(t, userContent[3])
	if errorResult["is_error"] != true || covAIAnthropicList(t, errorResult["content"])[0].(map[string]any)["text"] != "failed" {
		t.Fatalf("error tool result = %#v", errorResult)
	}

	assistantContent := covAIAnthropicList(t, covAIAnthropicMap(t, messages[1])["content"])
	if len(assistantContent) != 4 {
		t.Fatalf("assistant content = %#v", assistantContent)
	}
	wantTypes := []string{BlockText, BlockThinking, BlockRedacted, BlockToolUse}
	for index, want := range wantTypes {
		if got := covAIAnthropicMap(t, assistantContent[index])["type"]; got != want {
			t.Errorf("assistant block %d type = %v, want %q", index, got, want)
		}
	}
}

func TestCovAIAnthropicCacheMarkerFindsEarlierCacheableBlock(t *testing.T) {
	messages := []anthropicMessage{
		{Role: "user", Content: []anthropicContent{{"type": BlockText, "text": "earlier"}}},
		{Role: "assistant", Content: []anthropicContent{{"type": BlockThinking, "thinking": "only thinking"}}},
	}
	anthropicMarkLastMessage(messages)
	if _, ok := messages[1].Content[0]["cache_control"]; ok {
		t.Fatal("thinking-only message received a cache marker")
	}
	marker := covAIAnthropicMap(t, messages[0].Content[0]["cache_control"])
	if marker["type"] != "ephemeral" {
		t.Fatalf("earlier cache marker = %#v", marker)
	}
	anthropicMarkLastMessage(nil)
}

func TestCovAIAnthropicResponseRejectsMalformedAndUndescribableErrors(t *testing.T) {
	if _, err := DecodeAnthropicResponse([]byte(`not json`)); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("invalid JSON error = %v", err)
	}
	if _, err := DecodeAnthropicResponse([]byte(`{"type":"error","error":{}}`)); err == nil || err.Error() != "the provider answered with an error" {
		t.Fatalf("undescribable provider error = %v", err)
	}
}

func TestCovAIAnthropicResponseDecodesRedactionAndDefaultsToolInput(t *testing.T) {
	body := []byte(`{"type":"message","content":[
		{"type":"redacted_thinking","data":"redacted"},
		{"type":"tool_use","id":"call-null","name":"null_input","input":null},
		{"type":"tool_use","id":"call-missing","name":"missing_input"},
		{"type":"future_block","text":"ignored"}
	]}`)
	out, err := DecodeAnthropicResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Blocks) != 3 {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	if out.Blocks[0].Type != BlockRedacted || out.Blocks[0].Data != "redacted" {
		t.Fatalf("redacted block = %+v", out.Blocks[0])
	}
	for _, block := range out.Blocks[1:] {
		if block.Type != BlockToolUse || block.Input != "{}" {
			t.Errorf("tool input was not defaulted: %+v", block)
		}
	}
}

func TestCovAIAnthropicResponseCapsContentBlocks(t *testing.T) {
	body := []byte(`{"type":"message","content":[` +
		strings.Repeat(`{"type":"text","text":"x"},`, maxAnthropicBlocks) +
		`{"type":"text","text":"beyond limit"}]}`)
	out, err := DecodeAnthropicResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Blocks) != maxAnthropicBlocks {
		t.Fatalf("decoded %d blocks, want cap %d", len(out.Blocks), maxAnthropicBlocks)
	}
	if got := out.Blocks[len(out.Blocks)-1].Text; got != "x" {
		t.Fatalf("block beyond cap was decoded: %q", got)
	}
}
