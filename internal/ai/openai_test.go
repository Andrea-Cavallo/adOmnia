package ai

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAIProviderUsesCompatibleTokenLimitField(t *testing.T) {
	for _, tc := range []struct{ model, want, unwanted string }{
		{model: "gpt-6-sol", want: "max_completion_tokens", unwanted: "max_tokens"},
		{model: "local/qwen", want: "max_tokens", unwanted: "max_completion_tokens"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.UnmarshalRead(r.Body, &body); err != nil {
					t.Fatal(err)
				}
				if _, ok := body[tc.want]; !ok {
					t.Errorf("missing %s in %#v", tc.want, body)
				}
				if _, ok := body[tc.unwanted]; ok {
					t.Errorf("unexpected %s in %#v", tc.unwanted, body)
				}
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
			}))
			defer server.Close()

			provider := newOpenAIProvider(ProviderOpenAI, "key", tc.model, server.URL)
			if _, err := provider.Complete(context.Background(), CompletionRequest{UserPrompt: "ping", MaxTokens: 12}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestErrorsNameTheConfiguredProvider(t *testing.T) {
	answer := `{"error":{"message":"model not loaded"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(answer))
	}))
	defer server.Close()
	for _, name := range []Provider{ProviderOpenAI, ProviderDeepSeek, ProviderHuggingFace, ProviderOpenAICompatible, ProviderOllama} {
		provider, err := buildProvider(Config{Provider: name, Model: "m", APIKey: "k", BaseURL: server.URL})
		if err != nil {
			t.Fatal(err)
		}
		for body, want := range map[string]string{`{"error":{"message":"model not loaded"}}`: " API: model not loaded", "<html>": " decode: "} {
			answer = body
			_, err = provider.Complete(context.Background(), CompletionRequest{UserPrompt: "ping"})
			if err == nil || !strings.HasPrefix(err.Error(), string(name)+want) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}
