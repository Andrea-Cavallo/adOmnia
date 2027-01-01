package ai

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"

	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

type openAIProvider struct {
	// name is the configured provider: several ones speak the OpenAI API.
	name    Provider
	apiKey  string
	model   string
	baseURL string
	client  *http.Client
}

func newOpenAIProvider(name Provider, apiKey, model, baseURL string) *openAIProvider {
	if model == "" {
		model = "gpt-6-sol"
	}
	return &openAIProvider{name: name, apiKey: apiKey, model: model, baseURL: baseURL, client: netpolicy.Client("ai", 0)}
}

func (p *openAIProvider) Name() string { return string(p.name) }

func (p *openAIProvider) Complete(ctx context.Context, req CompletionRequest) (CompletionResponse, error) {
	maxTok := req.MaxTokens
	if maxTok == 0 {
		maxTok = 2048
	}
	messages := []map[string]string{}
	if req.SystemPrompt != "" {
		messages = append(messages, map[string]string{"role": "system", "content": req.SystemPrompt})
	}
	messages = append(messages, map[string]string{"role": "user", "content": req.UserPrompt})

	body := map[string]any{"model": p.model, "messages": messages}
	if strings.HasPrefix(p.model, "gpt-6") || strings.HasPrefix(p.model, "gpt-5") || strings.HasPrefix(p.model, "o1") || strings.HasPrefix(p.model, "o3") || strings.HasPrefix(p.model, "o4") {
		body["max_completion_tokens"] = maxTok
	} else {
		body["max_tokens"] = maxTok
	}
	raw, _ := jsonutil.Marshal(body)
	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		p.baseURL+"/chat/completions", bytes.NewReader(raw))
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("content-type", "application/json")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return CompletionResponse{}, fmt.Errorf("%s http: %w", p.name, err)
	}
	defer resp.Body.Close()

	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.UnmarshalRead(resp.Body, &out); err != nil {
		return CompletionResponse{}, fmt.Errorf("%s decode: %w", p.name, err)
	}
	if out.Error != nil {
		return CompletionResponse{}, fmt.Errorf("%s API: %s", p.name, out.Error.Message)
	}
	text := ""
	if len(out.Choices) > 0 {
		text = out.Choices[0].Message.Content
	}
	return CompletionResponse{
		Text:         text,
		InputTokens:  out.Usage.PromptTokens,
		OutputTokens: out.Usage.CompletionTokens,
	}, nil
}
