package ai

type ollamaProvider struct {
	*openAIProvider
}

func newOllamaProvider(model, baseURL string) *ollamaProvider {
	if model == "" {
		model = "qwen3.5"
	}
	return &ollamaProvider{
		openAIProvider: newOpenAIProvider(ProviderOllama, "ollama", model, baseURL+"/v1"),
	}
}
