package agentmode

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

func buildProviderHTTPRequest(ctx context.Context, request ProviderRequest, connection ProviderConnection, destination ProviderDestination) (*http.Request, error) {
	messages, err := providerMessages(request.Messages)
	if err != nil {
		return nil, err
	}
	tools, err := providerTools(request.Tools)
	if err != nil {
		return nil, err
	}
	headers := connections.RequestHeaders(connection.Kind, connection.Credential)
	headers.Set("Accept", "application/json")
	headers.Set("Content-Type", "application/json")
	codecRequest := connections.Request{
		Model: destination.Model, System: request.SystemPrompt, Messages: messages,
		Settings: connections.Settings{Stream: false, MaxTokens: providerMaxOutputTokens},
		BaseURL:  destination.BaseURL, Headers: providerHeaderList(headers),
	}
	endpoint := connections.OpenAIEndpoint(destination.BaseURL)
	var body []byte
	var extra []connections.Header
	if connection.Provider == connections.ProviderAnthropic {
		endpoint = connections.AnthropicEndpoint(destination.BaseURL)
		body, extra, err = connections.BuildAnthropicRequest(codecRequest, tools)
	} else {
		body, extra, err = connections.BuildOpenAIRequest(codecRequest, tools)
	}
	if err != nil {
		return nil, fmt.Errorf("build provider request: %w", err)
	}
	for _, header := range extra {
		if header.Enabled && headers.Get(header.Key) == "" {
			headers.Set(header.Key, header.Value)
		}
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build provider HTTP request: %w", err)
	}
	httpRequest.Header = headers
	return httpRequest, nil
}

func providerHeaderList(headers http.Header) []connections.Header {
	out := make([]connections.Header, 0, len(headers))
	for key, values := range headers {
		for _, value := range values {
			out = append(out, connections.Header{Key: key, Value: value, Enabled: true})
		}
	}
	return out
}

func providerMessages(messages []Message) ([]connections.Message, error) {
	if len(messages) == 0 {
		return nil, errors.New("provider conversation is empty")
	}
	out := make([]connections.Message, len(messages))
	for index, message := range messages {
		if strings.TrimSpace(message.Role) == "" {
			return nil, errors.New("provider message role is required")
		}
		blocks, err := providerBlocks(message.Blocks, true)
		if err != nil {
			return nil, err
		}
		out[index] = connections.Message{Role: message.Role, Blocks: blocks}
	}
	return out, nil
}

func providerBlocks(blocks []ContentBlock, allowToolResult bool) ([]connections.Block, error) {
	out := make([]connections.Block, 0, len(blocks))
	for _, block := range blocks {
		switch block.Type {
		case connections.BlockText, connections.BlockThinking, connections.BlockToolUse:
		case connections.BlockToolResult:
			if !allowToolResult {
				return nil, errors.New("provider returned a forged tool result")
			}
		default:
			return nil, fmt.Errorf("provider content block %q is not supported by this adapter", block.Type)
		}
		out = append(out, connections.Block{
			Type: block.Type, Text: block.Text, ID: block.ID, Name: block.Name,
			Input: block.Input, IsError: block.IsError, Signature: block.Signature,
		})
	}
	return out, nil
}

func providerTools(definitions []ToolDefinition) ([]connections.Tool, error) {
	out := make([]connections.Tool, 0, len(definitions))
	for _, definition := range definitions {
		name := strings.TrimSpace(definition.Name)
		if name == "" || len(name) > 64 || connections.SanitizeToolName(name) != name {
			return nil, fmt.Errorf("tool name %q is not accepted by the provider", name)
		}
		schema := strings.TrimSpace(definition.InputSchema)
		if schema != "" {
			raw := jsontext.Value(schema)
			if !raw.IsValid() || !strings.HasPrefix(schema, "{") {
				return nil, fmt.Errorf("tool %s input schema must be a JSON object", name)
			}
		}
		out = append(out, connections.Tool{
			Name: name, Description: definition.Description, Schema: jsontext.Value(schema),
		})
	}
	return out, nil
}

func decodeProviderResponse(provider string, body []byte) (ProviderResponse, error) {
	var decoded connections.Response
	var err error
	if provider == connections.ProviderAnthropic {
		decoded, err = connections.DecodeAnthropicResponse(body)
	} else {
		decoded, err = connections.DecodeOpenAIResponse(body)
	}
	if err != nil {
		return ProviderResponse{}, err
	}
	blocks, err := agentBlocksFromProvider(decoded.Blocks)
	if err != nil {
		return ProviderResponse{}, err
	}
	return ProviderResponse{
		Blocks: blocks, StopReason: decoded.Stop,
		Usage: TokenUsage{
			Input: int64(decoded.Usage.Input), Output: int64(decoded.Usage.Output),
			CacheRead: int64(decoded.Usage.CacheRead), CacheWrite: int64(decoded.Usage.CacheWrite),
			Reasoning: int64(decoded.Usage.Reasoning), Cost: decoded.Usage.Cost,
		},
		HasUsage: decoded.HasUsage,
	}, nil
}

func agentBlocksFromProvider(blocks []connections.Block) ([]ContentBlock, error) {
	out := make([]ContentBlock, 0, len(blocks))
	for _, block := range blocks {
		switch block.Type {
		case connections.BlockText, connections.BlockThinking, connections.BlockToolUse:
		default:
			return nil, fmt.Errorf("provider content block %q is not supported by this adapter", block.Type)
		}
		out = append(out, ContentBlock{
			Type: block.Type, Text: block.Text, ID: block.ID, Name: block.Name,
			Input: block.Input, IsError: block.IsError, Signature: block.Signature,
		})
	}
	return out, nil
}

func redactProviderResponse(response ProviderResponse, redactor *adapterRedactor) ProviderResponse {
	response.StopReason = redactor.text(response.StopReason)
	response.Usage.CostCurrency = redactor.text(response.Usage.CostCurrency)
	for index, warning := range response.Warnings {
		response.Warnings[index] = redactor.text(warning)
	}
	for blockIndex, block := range response.Blocks {
		block.Type = redactor.text(block.Type)
		block.Text = redactor.text(block.Text)
		block.ID = redactor.text(block.ID)
		block.Name = redactor.text(block.Name)
		block.Input = redactor.text(block.Input)
		block.Signature = redactor.text(block.Signature)
		response.Blocks[blockIndex] = block
	}
	return response
}

func emitProviderDeltas(emit DeltaCallback, response ProviderResponse) error {
	for index, block := range response.Blocks {
		if err := emit(StreamDelta{
			Index: index, Type: block.Type, Text: block.Text, ID: block.ID,
			Name: block.Name, Input: block.Input, Signature: block.Signature,
		}); err != nil {
			return err
		}
	}
	return nil
}

func validateAdapterURL(raw string) error {
	if strings.TrimSpace(raw) == "" || strings.Contains(raw, "{{") {
		return errors.New("destination URL is unresolved")
	}
	if len(raw) > maxScopeBytes || strings.ContainsAny(raw, "\r\n\t") {
		return errors.New("destination URL is invalid or too long")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return errors.New("destination URL must be an absolute http or https URL")
	}
	if parsed.User != nil {
		return errors.New("destination URL must not contain user information")
	}
	if parsed.Fragment != "" {
		return errors.New("destination URL must not contain a fragment")
	}
	return nil
}
