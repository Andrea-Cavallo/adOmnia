package connections

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

// OpenAIEndpoint is the chat-completions URL of a base.
func OpenAIEndpoint(base string) string { return Endpoint(base, "/chat/completions") }

// openAIUsesCompletionTokens reports whether the host expects
// max_completion_tokens instead of max_tokens.
func openAIUsesCompletionTokens(base string) bool {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Hostname(), "api.openai.com")
}

// isRouterAIURL reports whether raw points at RouterAI, whose catalog is
// filtered to text-output models.
func isRouterAIURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && strings.EqualFold(u.Hostname(), "routerai.ru")
}

// openAIIsOpenRouter reports whether raw points at OpenRouter, which wants the
// usage include flag in the request body.
func openAIIsOpenRouter(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "openrouter.ai" || strings.HasSuffix(host, ".openrouter.ai")
}

// BuildOpenAIRequest encodes a chat-completions request body. The OpenAI shape
// needs no extra headers beyond authentication, so the header list is nil.
func BuildOpenAIRequest(req Request, tools []Tool) ([]byte, []Header, error) {
	body := map[string]any{
		"model":    req.Model,
		"messages": openAIMessages(req.System, req.Messages),
		"stream":   req.Settings.Stream,
	}
	if req.Settings.Stream {
		body["stream_options"] = map[string]any{"include_usage": true}
	}
	if openAIIsOpenRouter(req.BaseURL) {
		body["usage"] = map[string]any{"include": true}
	}
	if req.Settings.MaxTokens > 0 {
		if openAIUsesCompletionTokens(req.BaseURL) {
			body["max_completion_tokens"] = req.Settings.MaxTokens
		} else {
			body["max_tokens"] = req.Settings.MaxTokens
		}
	}
	if req.Settings.Temperature != nil {
		body["temperature"] = *req.Settings.Temperature
	}
	if req.Settings.TopP != nil {
		body["top_p"] = *req.Settings.TopP
	}
	if len(tools) > 0 {
		list := make([]map[string]any, 0, len(tools))
		for _, tool := range tools {
			function := map[string]any{"name": tool.Name, "parameters": ToolSchema(tool.Schema)}
			if tool.Description != "" {
				function["description"] = tool.Description
			}
			list = append(list, map[string]any{"type": "function", "function": function})
		}
		body["tools"] = list
	}
	encoded, err := jsonutil.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	return encoded, nil, nil
}

// openAIMessages converts the shared messages to the OpenAI chat shape: a
// leading system message, assistant turns with tool_calls, user turns with
// text and images, and tool results as role "tool" messages.
func openAIMessages(system string, messages []Message) []map[string]any {
	out := []map[string]any{}
	if strings.TrimSpace(system) != "" {
		out = append(out, map[string]any{"role": "system", "content": system})
	}
	for _, message := range messages {
		switch message.Role {
		case "assistant":
			text := TextOf(message.Blocks)
			entry := map[string]any{"role": "assistant"}
			var calls []map[string]any
			for _, block := range message.Blocks {
				if block.Type != BlockToolUse {
					continue
				}
				calls = append(calls, map[string]any{
					"id":   block.ID,
					"type": "function",
					"function": map[string]any{
						"name":      block.Name,
						"arguments": string(InputObject(block.Input)),
					},
				})
			}
			if text != "" {
				entry["content"] = text
			} else {
				entry["content"] = nil
			}
			if len(calls) > 0 {
				entry["tool_calls"] = calls
			} else if text == "" {
				continue
			}
			out = append(out, entry)
		default:
			var texts []string
			var images []map[string]any
			for _, block := range message.Blocks {
				switch block.Type {
				case BlockToolResult:
					out = append(out, map[string]any{"role": "tool", "tool_call_id": block.ID, "content": block.Text})
				case BlockImage:
					if block.Data != "" {
						images = append(images, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + block.MediaType + ";base64," + block.Data}})
					}
				case BlockText:
					if block.Text != "" {
						texts = append(texts, block.Text)
					}
				}
			}
			if len(images) > 0 {
				if len(texts) > 0 {
					images = append([]map[string]any{{"type": "text", "text": strings.Join(texts, "\n\n")}}, images...)
				}
				out = append(out, map[string]any{"role": "user", "content": images})
			} else if len(texts) > 0 {
				out = append(out, map[string]any{"role": "user", "content": strings.Join(texts, "\n\n")})
			}
		}
	}
	return out
}

// openAIUsage is the token accounting of an OpenAI-shaped answer.
type openAIUsage struct {
	PromptTokens        int      `json:"prompt_tokens"`
	CompletionTokens    int      `json:"completion_tokens"`
	Cost                *float64 `json:"cost"`
	PromptTokensDetails *struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails *struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

type openAIToolCall struct {
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openAIMessageBody struct {
	Content          *string          `json:"content"`
	Refusal          *string          `json:"refusal"`
	Reasoning        *string          `json:"reasoning"`
	ReasoningContent *string          `json:"reasoning_content"`
	ToolCalls        []openAIToolCall `json:"tool_calls"`
}

type openAIResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message      openAIMessageBody `json:"message"`
		FinishReason *string           `json:"finish_reason"`
	} `json:"choices"`
	Usage *openAIUsage   `json:"usage"`
	Error jsontext.Value `json:"error"`
}

// DecodeOpenAIResponse decodes a non-streaming chat-completions answer into
// blocks, stop reason, model and usage. An error answer returns the provider's
// message as the error.
func DecodeOpenAIResponse(body []byte) (Response, error) {
	var payload openAIResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return Response{}, fmt.Errorf("the response is not valid JSON: %w", err)
	}
	if len(payload.Error) > 0 && string(payload.Error) != "null" {
		if message := ErrorMessage(body); message != "" {
			return Response{}, errors.New(message)
		}
		return Response{}, errors.New("the provider answered with an error")
	}
	var out Response
	out.Model = payload.Model
	applyOpenAIUsage(&out, payload.Usage)
	if len(payload.Choices) == 0 {
		return out, nil
	}
	choice := payload.Choices[0]
	message := choice.Message
	var builder blockBuilder
	if reasoning := openAIReasoning(message); reasoning != "" {
		builder.appendBlock(Block{Type: BlockThinking, Text: reasoning})
	}
	if message.Content != nil && *message.Content != "" {
		builder.appendBlock(Block{Type: BlockText, Text: *message.Content})
	}
	if message.Refusal != nil && *message.Refusal != "" {
		builder.appendBlock(Block{Type: BlockText, Text: *message.Refusal})
		out.RawStop = "refusal"
	}
	for _, call := range message.ToolCalls {
		builder.appendBlock(Block{Type: BlockToolUse, ID: call.ID, Name: call.Function.Name, Input: call.Function.Arguments})
	}
	if choice.FinishReason != nil && out.RawStop != "refusal" {
		out.RawStop = *choice.FinishReason
	}
	out.Blocks = builder.finish()
	out.Stop = openAIStopReason(out.RawStop)
	return out, nil
}

// applyOpenAIUsage maps the OpenAI token accounting onto the shared usage,
// separating cached prompt tokens and reasoning tokens.
func applyOpenAIUsage(out *Response, u *openAIUsage) {
	if u == nil {
		return
	}
	out.HasUsage = true
	cached := 0
	if u.PromptTokensDetails != nil {
		cached = u.PromptTokensDetails.CachedTokens
	}
	out.Usage.Input = u.PromptTokens - cached
	out.Usage.CacheRead = cached
	out.Usage.Output = u.CompletionTokens
	if u.CompletionTokensDetails != nil {
		out.Usage.Reasoning = u.CompletionTokensDetails.ReasoningTokens
	}
	if u.Cost != nil {
		out.Usage.Cost = *u.Cost
	}
}

func openAIReasoning(body openAIMessageBody) string {
	if body.ReasoningContent != nil {
		return *body.ReasoningContent
	}
	if body.Reasoning != nil {
		return *body.Reasoning
	}
	return ""
}

// openAIStopReason maps an OpenAI finish reason to the shared stop reasons.
func openAIStopReason(raw string) string {
	switch raw {
	case "stop":
		return StopEndTurn
	case "length":
		return StopMaxTokens
	case "tool_calls", "function_call":
		return StopToolUse
	case "content_filter":
		return StopContentFilter
	case "refusal":
		return StopRefusal
	}
	return raw
}
