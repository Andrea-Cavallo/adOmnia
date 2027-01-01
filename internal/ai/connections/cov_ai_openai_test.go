package connections

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"strings"
	"testing"
)

func covAIOpenAIObject(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal(body, &object); err != nil {
		t.Fatalf("decode body: %v\n%s", err, body)
	}
	return object
}

func covAIOpenAIMap(t *testing.T, value any) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("value has type %T, want an object", value)
	}
	return object
}

func covAIOpenAIList(t *testing.T, value any) []any {
	t.Helper()
	list, ok := value.([]any)
	if !ok {
		t.Fatalf("value has type %T, want an array", value)
	}
	return list
}

func TestCovAIOpenAIRequestHostRouting(t *testing.T) {
	for _, tc := range []struct {
		name            string
		baseURL         string
		wantCompletion  bool
		wantRouterUsage bool
	}{
		{name: "OpenAI host", baseURL: "https://api.openai.com/v1", wantCompletion: true},
		{name: "OpenAI host case and port insensitive", baseURL: "https://API.OPENAI.COM:443/v1", wantCompletion: true},
		{name: "OpenAI lookalike host", baseURL: "https://api.openai.com.example.test/v1"},
		{name: "OpenRouter host", baseURL: "https://openrouter.ai/api/v1", wantRouterUsage: true},
		{name: "OpenRouter subdomain", baseURL: "https://team.openrouter.ai/api/v1", wantRouterUsage: true},
		{name: "OpenRouter lookalike host", baseURL: "https://openrouter.ai.example.test/api/v1"},
		{name: "malformed URL falls back safely", baseURL: "://"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			encoded, _, err := BuildOpenAIRequest(Request{BaseURL: tc.baseURL, Settings: Settings{MaxTokens: 32}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			body := string(encoded)
			if got := strings.Contains(body, `"max_completion_tokens":32`); got != tc.wantCompletion {
				t.Errorf("max_completion_tokens presence = %v, want %v: %s", got, tc.wantCompletion, body)
			}
			if got := strings.Contains(body, `"max_tokens":32`); got == tc.wantCompletion {
				t.Errorf("max_tokens presence = %v, completion tokens %v: %s", got, tc.wantCompletion, body)
			}
			if got := strings.Contains(body, `"usage":{"include":true}`); got != tc.wantRouterUsage {
				t.Errorf("OpenRouter usage presence = %v, want %v: %s", got, tc.wantRouterUsage, body)
			}
		})
	}
}

func TestCovAIOpenAIRouterAIDetectionRejectsLookalikes(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{raw: "https://routerai.ru/api/v1", want: true},
		{raw: " https://ROUTERAI.RU:443/api/v1 ", want: true},
		{raw: "https://team.routerai.ru/api/v1", want: false},
		{raw: "https://routerai.ru.example.test/api/v1", want: false},
		{raw: "://", want: false},
	} {
		if got := isRouterAIURL(tc.raw); got != tc.want {
			t.Errorf("isRouterAIURL(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestCovAIOpenAIRequestSamplingAndToolDefaults(t *testing.T) {
	temperature := 0.25
	topP := 0.9
	encoded, headers, err := BuildOpenAIRequest(Request{
		Model: "test-model",
		Settings: Settings{
			Temperature: &temperature,
			TopP:        &topP,
			MaxTokens:   -1,
		},
	}, []Tool{{Name: "lookup", Schema: jsontext.Value(`null`)}})
	if err != nil {
		t.Fatal(err)
	}
	if headers != nil {
		t.Fatalf("headers = %+v, want nil", headers)
	}
	body := string(encoded)
	for _, want := range []string{`"temperature":0.25`, `"top_p":0.9`} {
		if !strings.Contains(body, want) {
			t.Errorf("body %s misses %s", body, want)
		}
	}
	if strings.Contains(body, "max_tokens") || strings.Contains(body, "max_completion_tokens") {
		t.Fatalf("non-positive max tokens was emitted: %s", body)
	}
	tools := covAIOpenAIList(t, covAIOpenAIObject(t, encoded)["tools"])
	function := covAIOpenAIMap(t, covAIOpenAIMap(t, tools[0])["function"])
	if function["name"] != "lookup" {
		t.Fatalf("tool function = %#v", function)
	}
	if _, ok := function["description"]; ok {
		t.Fatalf("empty description was emitted: %#v", function)
	}
	parameters := covAIOpenAIMap(t, function["parameters"])
	if parameters["type"] != "object" || covAIOpenAIMap(t, parameters["properties"]) == nil {
		t.Fatalf("null schema did not use the object default: %#v", parameters)
	}
}

func TestCovAIOpenAIRequestRejectsInvalidSamplingJSON(t *testing.T) {
	temperature := math.Inf(1)
	body, headers, err := BuildOpenAIRequest(Request{Settings: Settings{Temperature: &temperature}}, nil)
	if err == nil {
		t.Fatal("infinite temperature must fail JSON encoding")
	}
	if body != nil || headers != nil {
		t.Fatalf("failed build returned body %s and headers %+v", body, headers)
	}
}

func TestCovAIOpenAIRequestMessageShapes(t *testing.T) {
	req := Request{
		System: " \t ",
		Messages: []Message{
			{Role: "assistant", Blocks: []Block{{Type: BlockToolUse, ID: "call-1", Name: "lookup", Input: "not json"}}},
			{Role: "assistant"},
			{Role: "assistant", Blocks: []Block{{Type: BlockThinking, Text: "thinking only"}}},
			{Role: "user", Blocks: []Block{
				{Type: BlockText, Text: "one"},
				{Type: BlockText, Text: "two"},
				{Type: BlockImage, MediaType: "image/png", Data: "aW1hZ2U="},
				{Type: BlockImage, MediaType: "image/png"},
				{Type: "future_block"},
			}},
			{Role: "user", Blocks: []Block{{Type: BlockImage, MediaType: "image/jpeg", Data: "anBlZw=="}}},
			{Role: "user", Blocks: []Block{{Type: BlockImage, MediaType: "image/jpeg"}}},
			{Role: "tool", Blocks: []Block{{Type: BlockToolResult, ID: "call-1", Text: "result"}}},
		},
	}
	encoded, _, err := BuildOpenAIRequest(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	messages := covAIOpenAIList(t, covAIOpenAIObject(t, encoded)["messages"])
	if len(messages) != 4 {
		t.Fatalf("messages = %#v", messages)
	}

	assistant := covAIOpenAIMap(t, messages[0])
	if assistant["role"] != "assistant" || assistant["content"] != nil {
		t.Fatalf("tool-only assistant = %#v", assistant)
	}
	calls := covAIOpenAIList(t, assistant["tool_calls"])
	function := covAIOpenAIMap(t, covAIOpenAIMap(t, calls[0])["function"])
	if function["arguments"] != "{}" {
		t.Fatalf("invalid tool arguments were not defaulted: %#v", function)
	}

	mixed := covAIOpenAIList(t, covAIOpenAIMap(t, messages[1])["content"])
	if len(mixed) != 2 || covAIOpenAIMap(t, mixed[0])["text"] != "one\n\ntwo" {
		t.Fatalf("mixed user content = %#v", mixed)
	}
	imageURL := covAIOpenAIMap(t, covAIOpenAIMap(t, mixed[1])["image_url"])["url"]
	if imageURL != "data:image/png;base64,aW1hZ2U=" {
		t.Fatalf("image URL = %#v", imageURL)
	}
	imageOnly := covAIOpenAIList(t, covAIOpenAIMap(t, messages[2])["content"])
	if len(imageOnly) != 1 || covAIOpenAIMap(t, imageOnly[0])["type"] != "image_url" {
		t.Fatalf("image-only content = %#v", imageOnly)
	}
	tool := covAIOpenAIMap(t, messages[3])
	if tool["role"] != "tool" || tool["tool_call_id"] != "call-1" || tool["content"] != "result" {
		t.Fatalf("tool result message = %#v", tool)
	}
}

func TestCovAIOpenAIResponseRejectsUndescribableError(t *testing.T) {
	if _, err := DecodeOpenAIResponse([]byte(`{"error":{}}`)); err == nil || err.Error() != "the provider answered with an error" {
		t.Fatalf("error = %v", err)
	}
}

func TestCovAIOpenAIResponseWithoutChoicesKeepsModelAndUsage(t *testing.T) {
	body := []byte(`{"model":"model-x","error":null,"usage":{"prompt_tokens":10,"completion_tokens":4,"cost":0.25}}`)
	out, err := DecodeOpenAIResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if out.Model != "model-x" || out.Stop != "" || len(out.Blocks) != 0 {
		t.Fatalf("response = %+v", out)
	}
	if !out.HasUsage || out.Usage.Input != 10 || out.Usage.Output != 4 || out.Usage.Cost != 0.25 {
		t.Fatalf("usage = %+v", out.Usage)
	}
}

func TestCovAIOpenAIResponseReasoningFallbackAndToolDefaults(t *testing.T) {
	body := []byte(`{"choices":[{"message":{
		"content":"",
		"refusal":"",
		"reasoning":"fallback thought",
		"tool_calls":[{"function":{"name":"lookup","arguments":""}}]
	}}]}`)
	out, err := DecodeOpenAIResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if out.RawStop != "" || out.Stop != "" {
		t.Fatalf("missing finish reason produced %q/%q", out.RawStop, out.Stop)
	}
	if len(out.Blocks) != 2 || out.Blocks[0].Type != BlockThinking || out.Blocks[0].Text != "fallback thought" {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	tool := out.Blocks[1]
	if tool.Type != BlockToolUse || tool.ID != "call_1" || tool.Input != "{}" {
		t.Fatalf("tool defaults = %+v", tool)
	}
}

func TestCovAIOpenAIResponseStopReasonMappings(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{raw: "stop", want: StopEndTurn},
		{raw: "length", want: StopMaxTokens},
		{raw: "tool_calls", want: StopToolUse},
		{raw: "function_call", want: StopToolUse},
		{raw: "content_filter", want: StopContentFilter},
		{raw: "refusal", want: StopRefusal},
		{raw: "future_reason", want: "future_reason"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			body := []byte(`{"choices":[{"message":{"content":"x"},"finish_reason":"` + tc.raw + `"}]}`)
			out, err := DecodeOpenAIResponse(body)
			if err != nil {
				t.Fatal(err)
			}
			if out.Stop != tc.want || out.RawStop != tc.raw {
				t.Fatalf("stop = %q, raw = %q; want %q/%q", out.Stop, out.RawStop, tc.want, tc.raw)
			}
		})
	}
}
