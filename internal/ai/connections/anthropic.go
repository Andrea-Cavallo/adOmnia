package connections

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

const (
	// anthropicVersion is the Anthropic API version header value.
	anthropicVersion = "2023-06-01"
	// anthropicDefaultMaxTokens is sent when the request sets no limit; the
	// API rejects a messages call without max_tokens.
	anthropicDefaultMaxTokens = 8192
	// anthropicThinkingMinTopP is the lowest top_p Anthropic accepts together
	// with adaptive thinking.
	anthropicThinkingMinTopP = 0.95
	// maxAnthropicBlocks caps the content blocks decoded from one answer.
	maxAnthropicBlocks = 4096
)

// AnthropicEndpoint is the messages URL of a base.
func AnthropicEndpoint(base string) string { return Endpoint(base, "/messages") }

type anthropicContent map[string]any

type anthropicMessage struct {
	Role    string             `json:"role"`
	Content []anthropicContent `json:"content"`
}

// BuildAnthropicRequest encodes a messages request body and the extra headers
// it needs: anthropic-version when the caller did not already set it.
func BuildAnthropicRequest(req Request, tools []Tool) ([]byte, []Header, error) {
	messages := anthropicMessages(req.Messages)
	body := map[string]any{
		"model":    req.Model,
		"messages": messages,
		"stream":   req.Settings.Stream,
	}
	maxTokens := req.Settings.MaxTokens
	if maxTokens <= 0 {
		maxTokens = anthropicDefaultMaxTokens
	}
	body["max_tokens"] = maxTokens
	if strings.TrimSpace(req.System) != "" {
		if req.Settings.CachePrompt {
			body["system"] = []map[string]any{{"type": "text", "text": req.System, "cache_control": anthropicCacheControl()}}
		} else {
			body["system"] = req.System
		}
	}
	thinking := req.Settings.Thinking == "summarized"
	if req.Settings.Temperature != nil && !thinking {
		body["temperature"] = *req.Settings.Temperature
	}
	if req.Settings.TopP != nil && (!thinking || *req.Settings.TopP >= anthropicThinkingMinTopP) {
		body["top_p"] = *req.Settings.TopP
	}
	if thinking {
		body["thinking"] = map[string]any{"type": "adaptive", "display": "summarized"}
	}
	if len(tools) > 0 {
		list := make([]map[string]any, 0, len(tools))
		for _, tool := range tools {
			entry := map[string]any{"name": tool.Name, "input_schema": ToolSchema(tool.Schema)}
			if tool.Description != "" {
				entry["description"] = tool.Description
			}
			list = append(list, entry)
		}
		if req.Settings.CachePrompt {
			list[len(list)-1]["cache_control"] = anthropicCacheControl()
		}
		body["tools"] = list
	}
	if req.Settings.CachePrompt {
		anthropicMarkLastMessage(messages)
	}
	encoded, err := jsonutil.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	var headers []Header
	if !hasHeader(req.Headers, "anthropic-version") {
		headers = append(headers, Header{Key: "anthropic-version", Value: anthropicVersion, Enabled: true})
	}
	return encoded, headers, nil
}

func anthropicCacheControl() map[string]any {
	return map[string]any{"type": "ephemeral"}
}

// anthropicMarkLastMessage adds the ephemeral cache marker to the last
// cacheable block of the last message, skipping thinking blocks.
func anthropicMarkLastMessage(messages []anthropicMessage) {
	for _, message := range slices.Backward(messages) {
		content := message.Content
		for _, c := range slices.Backward(content) {
			switch c["type"] {
			case "thinking", "redacted_thinking":
				continue
			}
			c["cache_control"] = anthropicCacheControl()
			return
		}
	}
}

// anthropicMessages converts the shared messages to the Anthropic shape:
// consecutive same-role turns merge, and a turn whose thinking lost its
// signature drops its tool calls and their results (the API rejects them).
func anthropicMessages(messages []Message) []anthropicMessage {
	out := []anthropicMessage{}
	dropped := map[string]bool{}
	for _, message := range messages {
		role := "user"
		if message.Role == "assistant" {
			role = "assistant"
		}
		broken := role == "assistant" && anthropicHasUnsignedThinking(message.Blocks)
		content := []anthropicContent{}
		for _, block := range message.Blocks {
			if broken && block.Type == BlockToolUse {
				dropped[block.ID] = true
				continue
			}
			if block.Type == BlockToolResult && dropped[block.ID] {
				continue
			}
			if item := anthropicContentFor(role, block); item != nil {
				content = append(content, item)
			}
		}
		if len(content) == 0 {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Content = append(out[n-1].Content, content...)
			continue
		}
		out = append(out, anthropicMessage{Role: role, Content: content})
	}
	return out
}

func anthropicHasUnsignedThinking(blocks []Block) bool {
	for _, block := range blocks {
		if block.Type == BlockThinking && block.Signature == "" {
			return true
		}
	}
	return false
}

func anthropicContentFor(role string, block Block) anthropicContent {
	switch block.Type {
	case BlockImage:
		if role != "user" || block.Data == "" {
			return nil
		}
		return anthropicContent{"type": "image", "source": map[string]string{"type": "base64", "media_type": block.MediaType, "data": block.Data}}
	case BlockText:
		if block.Text == "" {
			return nil
		}
		return anthropicContent{"type": "text", "text": block.Text}
	case BlockThinking:
		if role != "assistant" || block.Signature == "" {
			return nil
		}
		return anthropicContent{"type": "thinking", "thinking": block.Text, "signature": block.Signature}
	case BlockRedacted:
		if role != "assistant" || block.Data == "" {
			return nil
		}
		return anthropicContent{"type": "redacted_thinking", "data": block.Data}
	case BlockToolUse:
		if role != "assistant" {
			return nil
		}
		return anthropicContent{"type": "tool_use", "id": block.ID, "name": block.Name, "input": InputObject(block.Input)}
	case BlockToolResult:
		item := anthropicContent{
			"type":        "tool_result",
			"tool_use_id": block.ID,
			"content":     []map[string]any{{"type": "text", "text": block.Text}},
		}
		if block.IsError {
			item["is_error"] = true
		}
		return item
	}
	return nil
}

type anthropicUsage struct {
	InputTokens              *int `json:"input_tokens"`
	OutputTokens             *int `json:"output_tokens"`
	CacheCreationInputTokens *int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     *int `json:"cache_read_input_tokens"`
}

type anthropicBlock struct {
	Type      string         `json:"type"`
	Text      string         `json:"text"`
	Thinking  string         `json:"thinking"`
	Signature string         `json:"signature"`
	Data      string         `json:"data"`
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Input     jsontext.Value `json:"input"`
}

// DecodeAnthropicResponse decodes a non-streaming messages answer into blocks,
// stop reason, model and usage, processing at most maxAnthropicBlocks content
// blocks. An error answer returns the provider's message as the error.
func DecodeAnthropicResponse(body []byte) (Response, error) {
	var payload struct {
		Type       string           `json:"type"`
		Model      string           `json:"model"`
		Content    []anthropicBlock `json:"content"`
		StopReason string           `json:"stop_reason"`
		Usage      anthropicUsage   `json:"usage"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return Response{}, fmt.Errorf("the response is not valid JSON: %w", err)
	}
	if payload.Type == "error" {
		if message := ErrorMessage(body); message != "" {
			return Response{}, errors.New(message)
		}
		return Response{}, errors.New("the provider answered with an error")
	}
	var out Response
	out.Model = payload.Model
	out.RawStop = payload.StopReason
	applyAnthropicUsage(&out, payload.Usage)
	var builder blockBuilder
	for index, block := range payload.Content {
		if index >= maxAnthropicBlocks {
			break
		}
		switch block.Type {
		case "text":
			builder.appendBlock(Block{Type: BlockText, Text: block.Text})
		case "thinking":
			builder.appendBlock(Block{Type: BlockThinking, Text: block.Thinking, Signature: block.Signature})
		case "redacted_thinking":
			builder.appendBlock(Block{Type: BlockRedacted, Data: block.Data})
		case "tool_use":
			input := string(block.Input)
			if strings.TrimSpace(input) == "" || input == "null" {
				input = "{}"
			}
			builder.appendBlock(Block{Type: BlockToolUse, ID: block.ID, Name: block.Name, Input: input})
		}
	}
	out.Blocks = builder.finish()
	out.Stop = anthropicStopReason(out.RawStop)
	return out, nil
}

// applyAnthropicUsage maps the Anthropic token accounting onto the shared
// usage, including cache creation and cache read tokens.
func applyAnthropicUsage(out *Response, u anthropicUsage) {
	if u.InputTokens != nil {
		out.Usage.Input = *u.InputTokens
		out.HasUsage = true
	}
	if u.OutputTokens != nil {
		out.Usage.Output = *u.OutputTokens
		out.HasUsage = true
	}
	if u.CacheCreationInputTokens != nil {
		out.Usage.CacheWrite = *u.CacheCreationInputTokens
	}
	if u.CacheReadInputTokens != nil {
		out.Usage.CacheRead = *u.CacheReadInputTokens
	}
}

// anthropicStopReason maps an Anthropic stop reason to the shared stop reasons.
func anthropicStopReason(raw string) string {
	switch raw {
	case "end_turn":
		return StopEndTurn
	case "tool_use":
		return StopToolUse
	case "max_tokens", "model_context_window_exceeded":
		return StopMaxTokens
	case "stop_sequence":
		return StopStopSequence
	case "refusal":
		return StopRefusal
	case "pause_turn":
		return StopPauseTurn
	}
	return raw
}
