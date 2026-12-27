package connections

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
	"strconv"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

// Block types, identical to the wire values.
const (
	BlockText       = "text"
	BlockImage      = "image"
	BlockThinking   = "thinking"
	BlockRedacted   = "redacted_thinking"
	BlockToolUse    = "tool_use"
	BlockToolResult = "tool_result"
)

// Stop reasons, identical to the wire values.
const (
	StopEndTurn       = "end_turn"
	StopToolUse       = "tool_use"
	StopMaxTokens     = "max_tokens"
	StopStopSequence  = "stop_sequence"
	StopRefusal       = "refusal"
	StopContentFilter = "content_filter"
	StopPauseTurn     = "pause_turn"
)

// Block is one content block of a message: text, thinking, image, tool use or
// tool result. Input holds the raw JSON arguments of a tool use, Data the
// base64 payload of an image or redacted-thinking block.
type Block struct {
	MediaType string `json:"mediaType,omitempty"`
	Type      string `json:"type"`
	Text      string `json:"text,omitempty"`
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Input     string `json:"input,omitempty"`
	IsError   bool   `json:"isError,omitempty"`
	Signature string `json:"signature,omitempty"`
	Data      string `json:"data,omitempty"`
}

// Message is one conversation turn as the codecs consume and produce it.
type Message struct {
	Role   string  `json:"role"`
	Blocks []Block `json:"blocks"`
}

// Usage is the token accounting of one response.
type Usage struct {
	Input      int     `json:"input"`
	Output     int     `json:"output"`
	CacheRead  int     `json:"cacheRead"`
	CacheWrite int     `json:"cacheWrite"`
	Reasoning  int     `json:"reasoning"`
	Cost       float64 `json:"cost,omitempty"`
}

// Response is a decoded non-streaming provider answer.
type Response struct {
	Blocks   []Block `json:"blocks"`
	Stop     string  `json:"stop"`
	RawStop  string  `json:"rawStop,omitempty"`
	Model    string  `json:"model,omitempty"`
	Usage    Usage   `json:"usage"`
	HasUsage bool    `json:"hasUsage"`
}

// Settings are the sampling and prompt options of a request.
type Settings struct {
	Temperature *float64 `json:"temperature,omitempty"`
	TopP        *float64 `json:"topP,omitempty"`
	MaxTokens   int      `json:"maxTokens,omitempty"`
	Stream      bool     `json:"stream"`
	Thinking    string   `json:"thinking,omitempty"`
	CachePrompt bool     `json:"cachePrompt,omitempty"`
}

// Header is one HTTP header of a request.
type Header struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}

// Request is the provider-neutral input of the request builders. BaseURL
// drives the host-specific body decisions; Headers lists the headers the
// caller already set so builders do not duplicate them.
type Request struct {
	Model    string    `json:"model"`
	System   string    `json:"system"`
	Messages []Message `json:"messages"`
	Settings Settings  `json:"settings"`
	BaseURL  string    `json:"baseUrl"`
	Headers  []Header  `json:"headers,omitempty"`
}

// Tool is one function tool the request builders can declare.
type Tool struct {
	Name        string
	Description string
	Schema      jsontext.Value
}

// Endpoint appends suffix to base unless base already ends with it, keeping
// any query string in place.
func Endpoint(base, suffix string) string {
	trimmed := strings.TrimSpace(base)
	query := ""
	if index := strings.IndexByte(trimmed, '?'); index >= 0 {
		trimmed, query = trimmed[:index], trimmed[index:]
	}
	trimmed = strings.TrimRight(trimmed, "/")
	if !strings.HasSuffix(trimmed, suffix) {
		trimmed += suffix
	}
	return trimmed + query
}

// ErrorMessage extracts the provider's error text from an error answer,
// understanding the OpenAI {error:{message}} and Anthropic shapes plus the
// plain {message} and {detail} fallbacks. It returns "" when the body is not
// a recognizable error.
func ErrorMessage(body []byte) string {
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	switch value := payload["error"].(type) {
	case string:
		return value
	case map[string]any:
		message, _ := value["message"].(string)
		kind, _ := value["type"].(string)
		if kind == "" {
			if code, ok := value["code"].(string); ok {
				kind = code
			}
		}
		if kind != "" && message != "" {
			return kind + ": " + message
		}
		if message != "" {
			return message
		}
		return kind
	}
	if message, ok := payload["message"].(string); ok {
		return message
	}
	if detail, ok := payload["detail"].(string); ok {
		return detail
	}
	return ""
}

// ToolSchema returns a valid object schema for a tool, defaulting to an empty
// object schema when the raw schema is missing or invalid.
func ToolSchema(raw jsontext.Value) jsontext.Value {
	var schema map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &schema) != nil || schema == nil {
		return jsontext.Value(`{"type":"object","properties":{}}`)
	}
	if _, ok := schema["type"]; !ok {
		schema["type"] = "object"
	}
	encoded, err := jsonutil.Marshal(schema)
	if err != nil {
		return jsontext.Value(`{"type":"object","properties":{}}`)
	}
	return jsontext.Value(encoded)
}

// InputObject returns the raw tool arguments as JSON, defaulting to {} when
// the input is empty or not valid JSON.
func InputObject(input string) jsontext.Value {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return jsontext.Value(`{}`)
	}
	if jsontext.Value(trimmed).IsValid() {
		return jsontext.Value(trimmed)
	}
	return jsontext.Value(`{}`)
}

// TextOf joins the text blocks of a message.
func TextOf(blocks []Block) string {
	var parts []string
	for _, block := range blocks {
		if block.Type == BlockText && block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.Join(parts, "")
}

var toolNameInvalid = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// SanitizeToolName maps a tool name to the provider-allowed charset
// ([a-zA-Z0-9_-], at most 64 characters), because providers reject other names.
func SanitizeToolName(name string) string {
	clean := strings.Trim(toolNameInvalid.ReplaceAllString(name, "_"), "_")
	if clean == "" {
		clean = "tool"
	}
	if len(clean) > 64 {
		clean = clean[:64]
	}
	return clean
}

// hasHeader reports whether headers already carries an enabled entry for key.
func hasHeader(headers []Header, key string) bool {
	for _, h := range headers {
		if h.Enabled && strings.EqualFold(strings.TrimSpace(h.Key), key) {
			return true
		}
	}
	return false
}

// blockBuilder accumulates decoded blocks and normalizes them on finish.
type blockBuilder struct {
	blocks []Block
}

func (b *blockBuilder) appendBlock(block Block) int {
	b.blocks = append(b.blocks, block)
	return len(b.blocks) - 1
}

// finish drops empty blocks and gives tool uses without arguments or id the
// defaults providers expect.
func (b *blockBuilder) finish() []Block {
	out := make([]Block, 0, len(b.blocks))
	for _, block := range b.blocks {
		if block.Type == "" {
			continue
		}
		if block.Type == BlockToolUse && strings.TrimSpace(block.Input) == "" {
			block.Input = "{}"
		}
		if block.Type == BlockToolUse && strings.TrimSpace(block.ID) == "" {
			block.ID = "call_" + strconv.Itoa(len(out))
		}
		out = append(out, block)
	}
	return out
}
