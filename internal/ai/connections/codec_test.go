package connections

import (
	"encoding/json/jsontext"
	"strings"
	"testing"
)

func TestEndpointKeepsAFullPath(t *testing.T) {
	cases := map[string]string{
		"https://api.deepseek.com/v1":                                              "https://api.deepseek.com/v1/chat/completions",
		"https://api.deepseek.com/v1/":                                             "https://api.deepseek.com/v1/chat/completions",
		"https://api.deepseek.com/v1/chat/completions":                             "https://api.deepseek.com/v1/chat/completions",
		"https://api.deepseek.com":                                                 "https://api.deepseek.com/chat/completions",
		"https://x.openai.azure.com/openai/deployments/gpt?api-version=2024-10-21": "https://x.openai.azure.com/openai/deployments/gpt/chat/completions?api-version=2024-10-21",
		"https://x.test/v1/chat/completions/?api-version=1":                        "https://x.test/v1/chat/completions?api-version=1",
	}
	for in, want := range cases {
		if got := OpenAIEndpoint(in); got != want {
			t.Errorf("OpenAIEndpoint(%q) = %q, want %q", in, got, want)
		}
	}
	if got := AnthropicEndpoint("https://api.anthropic.com/v1"); got != "https://api.anthropic.com/v1/messages" {
		t.Errorf("AnthropicEndpoint = %q", got)
	}
}

func TestErrorMessage(t *testing.T) {
	cases := []struct {
		body string
		want string
	}{
		{`{"error":{"type":"authentication_error","message":"invalid x-api-key"}}`, "authentication_error: invalid x-api-key"},
		{`{"error":{"message":"Incorrect API key provided"}}`, "Incorrect API key provided"},
		{`{"error":{"code":401,"message":"No auth credentials found"}}`, "No auth credentials found"},
		{`{"error":{"code":"401","message":"No auth credentials found"}}`, "401: No auth credentials found"},
		{`{"error":"plain string error"}`, "plain string error"},
		{`{"message":"top-level message"}`, "top-level message"},
		{`{"detail":"top-level detail"}`, "top-level detail"},
		{`{"error":{"type":"only_type"}}`, "only_type"},
		{`not json`, ""},
		{`{"other":1}`, ""},
	}
	for _, tc := range cases {
		if got := ErrorMessage([]byte(tc.body)); got != tc.want {
			t.Errorf("ErrorMessage(%s) = %q, want %q", tc.body, got, tc.want)
		}
	}
}

func TestBuildOpenAIRequestUsesCompletionTokensOnOpenAIHost(t *testing.T) {
	req := Request{Model: "gpt-5", BaseURL: "https://api.openai.com/v1", Settings: Settings{MaxTokens: 256}}
	body, headers, err := BuildOpenAIRequest(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"max_completion_tokens":256`) || strings.Contains(string(body), `"max_tokens"`) {
		t.Fatalf("body %s", body)
	}
	if headers != nil {
		t.Fatalf("OpenAI build must not add headers: %v", headers)
	}

	req.BaseURL = "https://llm.example.com/v1"
	body, _, err = BuildOpenAIRequest(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"max_tokens":256`) {
		t.Fatalf("body %s", body)
	}
}

func TestBuildOpenAIRequestStreamAndOpenRouterFlags(t *testing.T) {
	req := Request{Model: "m", BaseURL: "https://openrouter.ai/api/v1", Settings: Settings{Stream: true}}
	body, _, err := BuildOpenAIRequest(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"stream":true`, `"stream_options":{"include_usage":true}`, `"usage":{"include":true}`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("body %s misses %s", body, want)
		}
	}

	req.Settings.Stream = false
	req.BaseURL = "https://llm.example.com/v1"
	body, _, err = BuildOpenAIRequest(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "stream_options") || strings.Contains(string(body), `"usage"`) {
		t.Fatalf("non-streaming non-OpenRouter body carries stream flags: %s", body)
	}
}

func TestBuildOpenAIRequestMessagesAndTools(t *testing.T) {
	req := Request{
		Model:  "m",
		System: "be helpful",
		Messages: []Message{
			{Role: "user", Blocks: []Block{{Type: BlockText, Text: "Weather?"}}},
			{Role: "assistant", Blocks: []Block{
				{Type: BlockText, Text: "Checking."},
				{Type: BlockToolUse, ID: "call_1", Name: "get_weather", Input: `{"city":"Rome"}`},
			}},
			{Role: "tool", Blocks: []Block{{Type: BlockToolResult, ID: "call_1", Text: "rain"}}},
		},
	}
	tools := []Tool{{Name: "get_weather", Description: "Get weather", Schema: jsontext.Value(`{"type":"object","properties":{"city":{"type":"string"}}}`)}}
	body, _, err := BuildOpenAIRequest(req, tools)
	if err != nil {
		t.Fatal(err)
	}
	// jsonutil.Marshal sorts map keys deterministically, so the expected
	// fragments below follow alphabetical key order.
	for _, want := range []string{
		`{"content":"be helpful","role":"system"}`,
		`{"content":"Weather?","role":"user"}`,
		`"tool_calls":[{"function":{"arguments":"{\"city\":\"Rome\"}","name":"get_weather"},"id":"call_1","type":"function"}]`,
		`{"content":"rain","role":"tool","tool_call_id":"call_1"}`,
		`"tools":[{"function":{"description":"Get weather","name":"get_weather","parameters":{"properties":{"city":{"type":"string"}},"type":"object"}},"type":"function"}]`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("body %s misses %s", body, want)
		}
	}
}

func TestDecodeOpenAIResponse(t *testing.T) {
	body := []byte(`{"model":"gpt-x","choices":[{"message":{"content":"Plain answer","reasoning_content":"thought","tool_calls":[{"id":"call_9","function":{"name":"a","arguments":"{\"x\":1}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":3},"completion_tokens_details":{"reasoning_tokens":1}}}`)
	out, err := DecodeOpenAIResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if out.Model != "gpt-x" || out.Stop != StopToolUse || out.RawStop != "tool_calls" {
		t.Fatalf("out = %+v", out)
	}
	if len(out.Blocks) != 3 {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	if out.Blocks[0].Type != BlockThinking || out.Blocks[0].Text != "thought" {
		t.Fatalf("thinking block = %+v", out.Blocks[0])
	}
	if out.Blocks[1].Type != BlockText || out.Blocks[1].Text != "Plain answer" {
		t.Fatalf("text block = %+v", out.Blocks[1])
	}
	if out.Blocks[2].Type != BlockToolUse || out.Blocks[2].ID != "call_9" || out.Blocks[2].Input != `{"x":1}` {
		t.Fatalf("tool block = %+v", out.Blocks[2])
	}
	if !out.HasUsage || out.Usage.Input != 2 || out.Usage.CacheRead != 3 || out.Usage.Output != 2 || out.Usage.Reasoning != 1 {
		t.Fatalf("usage = %+v", out.Usage)
	}
}

func TestDecodeOpenAIResponseErrorAndRefusal(t *testing.T) {
	if _, err := DecodeOpenAIResponse([]byte(`{"error":{"message":"Incorrect API key provided: sk-bad"}}`)); err == nil || err.Error() != "Incorrect API key provided: sk-bad" {
		t.Fatalf("error answer = %v", err)
	}
	if _, err := DecodeOpenAIResponse([]byte(`not json`)); err == nil {
		t.Fatal("invalid JSON must fail")
	}
	out, err := DecodeOpenAIResponse([]byte(`{"choices":[{"message":{"refusal":"I cannot help with that"},"finish_reason":"stop"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if out.Stop != StopRefusal || len(out.Blocks) != 1 || out.Blocks[0].Text != "I cannot help with that" {
		t.Fatalf("refusal = %+v", out)
	}
}

func TestDecodeOpenAIResponseGiveToolCallsWithoutIDAnID(t *testing.T) {
	out, err := DecodeOpenAIResponse([]byte(`{"choices":[{"message":{"tool_calls":[{"function":{"name":"a","arguments":"{}"}},{"id":"call_x","function":{"name":"b","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Blocks) != 2 || out.Blocks[0].ID == "" || out.Blocks[0].ID == out.Blocks[1].ID || out.Blocks[1].ID != "call_x" {
		t.Fatalf("ids %+v", out.Blocks)
	}
}

func TestBuildAnthropicRequestLeavesOutSamplingThatThinkingRefuses(t *testing.T) {
	req := Request{
		Model:    "claude-sonnet-4-5",
		BaseURL:  "https://api.anthropic.com/v1",
		Messages: []Message{{Role: "user", Blocks: []Block{{Type: BlockText, Text: "hi"}}}},
		Settings: Settings{Temperature: new(0.2), TopP: new(0.5)},
	}
	body, headers, err := BuildAnthropicRequest(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"temperature":0.2`) || !strings.Contains(string(body), `"top_p":0.5`) {
		t.Fatalf("without thinking the settings go out as set: %s", body)
	}
	if len(headers) != 1 || headers[0].Key != "anthropic-version" {
		t.Fatalf("anthropic-version header missing: %v", headers)
	}

	req.Settings.Thinking = "summarized"
	body, _, _ = BuildAnthropicRequest(req, nil)
	if strings.Contains(string(body), "temperature") || strings.Contains(string(body), "top_p") {
		t.Fatalf("thinking with a changed temperature or a low top_p is a 400: %s", body)
	}
	if !strings.Contains(string(body), `"thinking":{"display":"summarized","type":"adaptive"}`) {
		t.Fatalf("thinking block missing: %s", body)
	}
	req.Settings.TopP = new(0.97)
	body, _, _ = BuildAnthropicRequest(req, nil)
	if !strings.Contains(string(body), `"top_p":0.97`) {
		t.Fatalf("a top_p from 0.95 up is allowed with thinking: %s", body)
	}
}

func TestBuildAnthropicRequestDefaultsMaxTokensAndSkipsDuplicateHeader(t *testing.T) {
	req := Request{
		Model:    "m",
		Messages: []Message{{Role: "user", Blocks: []Block{{Type: BlockText, Text: "hi"}}}},
		Headers:  []Header{{Key: "anthropic-version", Value: "2023-06-01", Enabled: true}},
	}
	body, headers, err := BuildAnthropicRequest(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"max_tokens":8192`) {
		t.Fatalf("default max_tokens missing: %s", body)
	}
	if len(headers) != 0 {
		t.Fatalf("anthropic-version must not be duplicated: %v", headers)
	}
}

func TestAnthropicMessagesDropsToolCallsOfATurnThatLostItsThinkingSignature(t *testing.T) {
	messages := []Message{
		{Role: "user", Blocks: []Block{{Type: BlockText, Text: "Weather?"}}},
		{Role: "assistant", Blocks: []Block{
			{Type: BlockThinking, Text: "Need weather."},
			{Type: BlockText, Text: "Checking."},
			{Type: BlockToolUse, ID: "toolu_1", Name: "get_weather", Input: `{}`},
		}},
		{Role: "tool", Blocks: []Block{{Type: BlockToolResult, ID: "toolu_1", Text: "rain"}}},
		{Role: "user", Blocks: []Block{{Type: BlockText, Text: "And tomorrow?"}}},
	}
	out := anthropicMessages(messages)
	if len(out) != 3 {
		t.Fatalf("messages %+v", out)
	}
	for _, message := range out {
		for _, item := range message.Content {
			if item["type"] == "tool_use" || item["type"] == "tool_result" || item["type"] == "thinking" {
				t.Fatalf("broken turn leaked %v", item)
			}
		}
	}
	if out[1].Content[0]["text"] != "Checking." || out[2].Content[0]["text"] != "And tomorrow?" {
		t.Fatalf("text was not kept: %+v", out)
	}
}

func TestAnthropicMessagesMergesConsecutiveRolesAndKeepsSignedThinking(t *testing.T) {
	messages := []Message{
		{Role: "user", Blocks: []Block{{Type: BlockText, Text: "one"}}},
		{Role: "user", Blocks: []Block{{Type: BlockText, Text: "two"}}},
		{Role: "assistant", Blocks: []Block{
			{Type: BlockThinking, Text: "thought", Signature: "sig"},
			{Type: BlockToolUse, ID: "toolu_1", Name: "get_weather", Input: `{"city":"Rome"}`},
		}},
	}
	out := anthropicMessages(messages)
	if len(out) != 2 {
		t.Fatalf("messages %+v", out)
	}
	if len(out[0].Content) != 2 {
		t.Fatalf("consecutive user turns did not merge: %+v", out[0])
	}
	thinking := out[1].Content[0]
	if thinking["type"] != "thinking" || thinking["signature"] != "sig" {
		t.Fatalf("signed thinking was dropped: %+v", thinking)
	}
	toolUse := out[1].Content[1]
	if toolUse["type"] != "tool_use" {
		t.Fatalf("tool use missing: %+v", toolUse)
	}
	if _, ok := toolUse["input"].(jsontext.Value); !ok {
		t.Fatalf("tool input is not raw JSON: %T", toolUse["input"])
	}
}

func TestDecodeAnthropicResponse(t *testing.T) {
	body := []byte(`{"type":"message","model":"claude-x","content":[
		{"type":"thinking","thinking":"thought","signature":"sig"},
		{"type":"text","text":"Answer"},
		{"type":"tool_use","id":"toolu_1","name":"get_weather","input":{"city":"Rome"}}
	],"stop_reason":"tool_use","usage":{"input_tokens":10,"output_tokens":5,"cache_creation_input_tokens":2,"cache_read_input_tokens":3}}`)
	out, err := DecodeAnthropicResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if out.Model != "claude-x" || out.Stop != StopToolUse {
		t.Fatalf("out = %+v", out)
	}
	if len(out.Blocks) != 3 {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	if out.Blocks[0].Type != BlockThinking || out.Blocks[0].Signature != "sig" {
		t.Fatalf("thinking = %+v", out.Blocks[0])
	}
	if out.Blocks[2].Type != BlockToolUse || out.Blocks[2].Input != `{"city":"Rome"}` {
		t.Fatalf("tool use = %+v", out.Blocks[2])
	}
	if !out.HasUsage || out.Usage.Input != 10 || out.Usage.Output != 5 || out.Usage.CacheWrite != 2 || out.Usage.CacheRead != 3 {
		t.Fatalf("usage = %+v", out.Usage)
	}
}

func TestDecodeAnthropicResponseErrorAndStopReasons(t *testing.T) {
	if _, err := DecodeAnthropicResponse([]byte(`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)); err == nil || err.Error() != "overloaded_error: Overloaded" {
		t.Fatalf("error answer = %v", err)
	}
	cases := map[string]string{
		"end_turn":                      StopEndTurn,
		"max_tokens":                    StopMaxTokens,
		"model_context_window_exceeded": StopMaxTokens,
		"stop_sequence":                 StopStopSequence,
		"refusal":                       StopRefusal,
		"pause_turn":                    StopPauseTurn,
		"tool_use":                      StopToolUse,
		"something_new":                 "something_new",
	}
	for raw, want := range cases {
		body := []byte(`{"type":"message","content":[],"stop_reason":"` + raw + `"}`)
		out, err := DecodeAnthropicResponse(body)
		if err != nil {
			t.Fatal(err)
		}
		if out.Stop != want {
			t.Errorf("stop reason %q = %q, want %q", raw, out.Stop, want)
		}
	}
}

func TestToolSchemaAndInputObjectDefaults(t *testing.T) {
	if got := string(ToolSchema(jsontext.Value(nil))); got != `{"type":"object","properties":{}}` {
		t.Errorf("nil schema = %s", got)
	}
	if got := string(ToolSchema(jsontext.Value(`not json`))); got != `{"type":"object","properties":{}}` {
		t.Errorf("invalid schema = %s", got)
	}
	if got := string(ToolSchema(jsontext.Value(`{"properties":{}}`))); !strings.Contains(got, `"type":"object"`) {
		t.Errorf("missing type was not added: %s", got)
	}
	if got := string(InputObject("")); got != `{}` {
		t.Errorf("empty input = %s", got)
	}
	if got := string(InputObject("not json")); got != `{}` {
		t.Errorf("invalid input = %s", got)
	}
	if got := string(InputObject(`{"a":1}`)); got != `{"a":1}` {
		t.Errorf("valid input = %s", got)
	}
}

func TestSanitizeToolName(t *testing.T) {
	cases := map[string]string{
		"files.read":             "files_read",
		"search":                 "search",
		"!!!":                    "tool",
		"a b.c-d_e":              "a_b_c-d_e",
		"trailing_.":             "trailing",
		strings.Repeat("x", 100): strings.Repeat("x", 64),
	}
	for in, want := range cases {
		if got := SanitizeToolName(in); got != want {
			t.Errorf("SanitizeToolName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTextOf(t *testing.T) {
	blocks := []Block{
		{Type: BlockText, Text: "one"},
		{Type: BlockThinking, Text: "skip"},
		{Type: BlockText, Text: "two"},
		{Type: BlockText},
	}
	if got := TextOf(blocks); got != "onetwo" {
		t.Fatalf("TextOf = %q", got)
	}
}
