package agentmode

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Andrea-Cavallo/adOmnia/internal/airedact"
)

const (
	maxPromptBytes          = 200_000
	maxSystemPromptBytes    = 50_000
	maxTextBlockBytes       = 256 * 1024
	maxToolInputBytes       = 64 * 1024
	maxDeltaBytes           = 64 * 1024
	maxWarningBytes         = 2 * 1024
	maxErrorBytes           = 2 * 1024
	maxCostCurrencyBytes    = 32
	maxBlockTypeBytes       = 64
	maxBlockIDBytes         = 128
	maxBlockNameBytes       = 128
	maxSignatureBytes       = 4 * 1024
	maxBlocksPerMessage     = 128
	maxToolCallsPerStep     = 32
	maxToolDefinitions      = 64
	maxToolDescriptionBytes = 4 * 1024
	maxToolSchemaBytes      = 64 * 1024
	maxConversationMessages = 512
	maxConversationBytes    = 4 * 1024 * 1024
	maxTurnOutputBytes      = 4 * 1024 * 1024
	maxSecrets              = 128
	maxSecretBytes          = 4 * 1024
)

var errOutputLimit = errors.New("agent output exceeds the runtime safety limit")

func normalizeSecrets(values []string) []string {
	rawValues := make([]string, 0, maxSecrets)
	seen := make(map[string]struct{}, maxSecrets)
	for _, value := range values {
		if value == "" || len(value) > maxSecretBytes || value == "[secret]" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		if len(rawValues) >= maxSecrets {
			break
		}
		seen[value] = struct{}{}
		rawValues = append(rawValues, value)
	}
	unique := make(map[string]struct{}, len(rawValues)*2)
	for _, value := range rawValues {
		unique[value] = struct{}{}
		encoded, err := jsonv1.Marshal(value)
		if err == nil && len(encoded) >= 2 {
			unique[string(encoded[1:len(encoded)-1])] = struct{}{}
		}
	}
	ordered := make([]string, 0, len(unique))
	for value := range unique {
		ordered = append(ordered, value)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if len(ordered[i]) == len(ordered[j]) {
			return ordered[i] < ordered[j]
		}
		return len(ordered[i]) > len(ordered[j])
	})
	return ordered
}

func cleanPrompt(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New("agent prompt must be valid UTF-8")
	}
	prompt := strings.TrimSpace(raw)
	if prompt == "" {
		return "", errors.New("agent prompt is required")
	}
	if len(prompt) > maxPromptBytes {
		return "", fmt.Errorf("agent prompt exceeds %d bytes", maxPromptBytes)
	}
	return prompt, nil
}

func cleanSystemPrompt(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New("agent system prompt must be valid UTF-8")
	}
	if len(raw) > maxSystemPromptBytes {
		return "", fmt.Errorf("agent system prompt exceeds %d bytes", maxSystemPromptBytes)
	}
	return raw, nil
}

func (r *TurnRuntime) redactText(text string) string {
	text = strings.ToValidUTF8(text, "\uFFFD")
	if r != nil {
		for _, secret := range r.secrets {
			if secret != "" {
				text = strings.ReplaceAll(text, secret, "[secret]")
			}
		}
	}
	return airedact.Redact(text)
}

func (r *TurnRuntime) cleanText(text string, limit int) string {
	return truncateText(r.redactText(text), limit)
}

func (r *TurnRuntime) cleanToolResultText(text string) string {
	return boundToolResultText(r.redactText(text))
}

func (r *TurnRuntime) safeError(err error) string {
	if err == nil {
		return ""
	}
	message := r.cleanText(err.Error(), maxErrorBytes)
	if message == "" {
		return "agent turn failed"
	}
	return message
}

func truncateText(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(text) <= limit {
		return text
	}
	const marker = "\n[truncated]"
	if limit <= len(marker) {
		return marker[:limit]
	}
	cut := limit - len(marker)
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + marker
}

func (r *TurnRuntime) sanitizeMessage(message Message) (Message, error) {
	role := strings.TrimSpace(r.cleanText(message.Role, maxBlockTypeBytes))
	if strings.TrimSpace(role) == "" {
		return Message{}, errors.New("agent message role is required")
	}
	blocks, err := r.sanitizeBlocks(message.Blocks)
	if err != nil {
		return Message{}, err
	}
	return Message{Role: role, Blocks: blocks}, nil
}

func (r *TurnRuntime) sanitizeBlocks(blocks []ContentBlock) ([]ContentBlock, error) {
	if len(blocks) > maxBlocksPerMessage {
		return nil, errOutputLimit
	}
	out := make([]ContentBlock, 0, len(blocks))
	total := 0
	for _, original := range blocks {
		block := ContentBlock{
			Type:      strings.TrimSpace(r.cleanText(original.Type, maxBlockTypeBytes)),
			ID:        r.cleanText(original.ID, maxBlockIDBytes),
			Name:      r.cleanText(original.Name, maxBlockNameBytes),
			Input:     r.cleanText(original.Input, maxToolInputBytes),
			IsError:   original.IsError,
			Signature: r.cleanText(original.Signature, maxSignatureBytes),
		}
		if block.Type == toolResultBlock {
			block.Text = r.cleanToolResultText(original.Text)
		} else {
			block.Text = r.cleanText(original.Text, maxTextBlockBytes)
		}
		if strings.TrimSpace(block.Type) == "" {
			return nil, errors.New("agent content block type is required")
		}
		total += contentBlockSize(block)
		if total > maxTurnOutputBytes {
			return nil, errOutputLimit
		}
		out = append(out, block)
	}
	return out, nil
}

func contentBlockSize(block ContentBlock) int {
	return len(block.Type) + len(block.Text) + len(block.ID) + len(block.Name) +
		len(block.Input) + len(block.Signature)
}

func messageSize(message Message) int {
	total := len(message.Role)
	for _, block := range message.Blocks {
		total += contentBlockSize(block)
	}
	return total
}

func (r *TurnRuntime) conversation(previous []Turn, input Message) ([]Message, error) {
	out := make([]Message, 0, 16)
	total := 0
	appendMessage := func(message Message) error {
		if len(out) >= maxConversationMessages {
			return errors.New("agent conversation exceeds the runtime message limit")
		}
		clean, err := r.sanitizeMessage(message)
		if err != nil {
			return err
		}
		total += messageSize(clean)
		if total > maxConversationBytes {
			return errors.New("agent conversation exceeds the runtime byte limit")
		}
		out = append(out, clean)
		return nil
	}
	for _, turn := range previous {
		for _, message := range turn.Messages {
			if err := appendMessage(message); err != nil {
				return nil, err
			}
		}
	}
	if err := appendMessage(input); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *TurnRuntime) toolDefinitions(ctx context.Context, ref ThreadRef) ([]ToolDefinition, map[string]ToolDefinition, error) {
	if r.tools == nil {
		return []ToolDefinition{}, map[string]ToolDefinition{}, nil
	}
	definitions, err := r.tools.ListTools(ctx, ref)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, nil, err
		}
		return nil, nil, fmt.Errorf("%w: list read-only tools: %s", ErrToolCall, r.cleanText(err.Error(), maxErrorBytes))
	}
	if len(definitions) > maxToolDefinitions {
		return nil, nil, errOutputLimit
	}
	out := make([]ToolDefinition, 0, len(definitions))
	byName := make(map[string]ToolDefinition, len(definitions))
	for _, definition := range definitions {
		name, err := normalizeIdentifier(definition.Name, "tool name")
		if err != nil {
			return nil, nil, errors.New("read-only tool name is invalid")
		}
		if _, exists := byName[name]; exists {
			return nil, nil, errors.New("read-only tool names must be unique")
		}
		schema := r.cleanText(definition.InputSchema, maxToolSchemaBytes)
		if schema != "" && !jsonv1.Valid([]byte(schema)) {
			return nil, nil, errors.New("read-only tool input schema must be valid JSON")
		}
		clean := ToolDefinition{
			Name: name, Description: r.cleanText(definition.Description, maxToolDescriptionBytes), InputSchema: schema,
		}
		out = append(out, clean)
		byName[name] = clean
	}
	return out, byName, nil
}
