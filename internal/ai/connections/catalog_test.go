package connections

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseCatalogSortsRecommendedFirstAndFlagsWeakTools(t *testing.T) {
	body := []byte(`{"data":[
		{"id":"meta/tiny","name":"Tiny","supported_parameters":["temperature"]},
		{"id":"anthropic/claude-sonnet-4.5","name":"Claude Sonnet","supported_parameters":["tools","temperature"]},
		{"id":"mistral/medium","name":"Medium","supported_parameters":["tools"]}
	]}`)
	models, err := ParseCatalog(body, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 {
		t.Fatalf("models = %d, want 3", len(models))
	}
	ids := []string{models[0].ID, models[1].ID, models[2].ID}
	if strings.Join(ids, ",") != "anthropic/claude-sonnet-4.5,mistral/medium,meta/tiny" {
		t.Fatalf("model order = %v", ids)
	}
	if !models[0].Recommended || models[0].WeakTools {
		t.Fatalf("recommended model flags wrong: %+v", models[0])
	}
	if !models[2].WeakTools || models[1].WeakTools {
		t.Fatalf("weak tools flags wrong: %+v", models)
	}
}

func TestParseCatalogDedupesAndFallsBackToModelsKey(t *testing.T) {
	body := []byte(`{"models":[
		{"id":"llama3.2:3b"},
		{"id":"llama3.2:3b"},
		{"id":"  "},
		{"name":"no id"}
	]}`)
	models, err := ParseCatalog(body, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "llama3.2:3b" || models[0].Name != "llama3.2:3b" {
		t.Fatalf("models = %+v", models)
	}
}

func TestParseCatalogTextOnlyDropsNonTextModalities(t *testing.T) {
	body := []byte(`{"data":[
		{"id":"text-model","architecture":{"output_modalities":["text"]}},
		{"id":"image-model","architecture":{"output_modalities":["image"]}},
		{"id":"no-architecture"}
	]}`)
	models, err := ParseCatalog(body, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 {
		t.Fatalf("models = %+v, want the text model and the one without architecture", models)
	}
	for _, m := range models {
		if m.ID == "image-model" {
			t.Fatalf("image-only model survived the text-only filter: %+v", models)
		}
	}
}

func TestParseCatalogRejectsNonList(t *testing.T) {
	if _, err := ParseCatalog([]byte(`<html>gateway page</html>`), false); err == nil {
		t.Fatal("non-JSON answer must fail")
	}
	if _, err := ParseCatalog([]byte(`{"data":"not-a-list"}`), false); err == nil {
		t.Fatal("wrong-shaped answer must fail")
	}
}

func TestParseCatalogReadsContextWindow(t *testing.T) {
	body := []byte(`{"data":[
		{"id":"a","context_length":128000},
		{"id":"b","max_input_tokens":64000},
		{"id":"c","context_length":1000,"max_input_tokens":2000}
	]}`)
	models, err := ParseCatalog(body, false)
	if err != nil {
		t.Fatal(err)
	}
	windows := map[string]int{}
	for _, m := range models {
		windows[m.ID] = m.ContextWindow
	}
	if windows["a"] != 128000 || windows["b"] != 64000 || windows["c"] != 1000 {
		t.Fatalf("context windows = %v", windows)
	}
}

func TestFetchModelsSendsAnthropicHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("x-api-key") != "sk-ant-good" || r.Header.Get("anthropic-version") == "" || r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-3-haiku-old","display_name":"Old"},{"id":"claude-sonnet-4-5","display_name":"Claude Sonnet 4.5"}]}`))
	}))
	defer server.Close()

	models, err := FetchModels(context.Background(), server.Client(), CatalogQuery{Kind: KindAnthropic, BaseURL: server.URL + "/v1", Key: "sk-ant-good"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(models) != 2 || models[0].ID != "claude-sonnet-4-5" || !models[0].Recommended || models[0].Name != "Claude Sonnet 4.5" {
		t.Fatalf("models = %+v", models)
	}

	_, err = FetchModels(context.Background(), server.Client(), CatalogQuery{Kind: KindAnthropic, BaseURL: server.URL + "/v1", Key: "sk-ant-bad"})
	if err == nil || !strings.Contains(err.Error(), "not accepted") || !strings.Contains(err.Error(), "invalid x-api-key") {
		t.Fatalf("bad key error = %v", err)
	}
}

func TestFetchModelsChecksOpenRouterKeyAndAttribution(t *testing.T) {
	var sawKeyCheck bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("HTTP-Referer") == "" || r.Header.Get("X-Title") != "adOmnia" {
			t.Errorf("missing attribution headers on %s", r.URL.Path)
		}
		switch r.URL.Path {
		case "/api/v1/key":
			sawKeyCheck = true
			if r.Header.Get("Authorization") != "Bearer sk-or-v1-good" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"code":401,"message":"No auth credentials found"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":{"label":"adomnia"}}`))
		case "/api/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"meta/tiny","name":"Tiny","supported_parameters":["temperature"]},{"id":"anthropic/claude-sonnet-4.5","name":"Claude Sonnet","supported_parameters":["tools","temperature"]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	models, err := FetchModels(context.Background(), server.Client(), CatalogQuery{Kind: KindOpenRouter, BaseURL: server.URL + "/api/v1", Key: "sk-or-v1-good"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !sawKeyCheck {
		t.Fatal("OpenRouter key was not checked")
	}
	if len(models) != 2 || models[0].ID != "anthropic/claude-sonnet-4.5" || !models[1].WeakTools {
		t.Fatalf("models = %+v", models)
	}

	_, err = FetchModels(context.Background(), server.Client(), CatalogQuery{Kind: KindOpenRouter, BaseURL: server.URL + "/api/v1", Key: "sk-or-v1-bad"})
	if err == nil || !strings.Contains(err.Error(), "not accepted") {
		t.Fatalf("bad key error = %v", err)
	}
}

func TestFetchModelsExplainsAMissingModelList(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	_, err := FetchModels(context.Background(), server.Client(), CatalogQuery{Kind: KindCompatible, BaseURL: server.URL})
	if err == nil || !strings.Contains(err.Error(), "no model list") {
		t.Fatalf("error = %v", err)
	}
}

func TestFetchModelsHidesTheKeyInProviderErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"type":"invalid_request_error","message":"Incorrect API key provided: ` + key + `."}}`))
	}))
	defer server.Close()
	_, err := FetchModels(context.Background(), server.Client(), CatalogQuery{Kind: KindOpenAI, BaseURL: server.URL, Key: "fdsfsd-typo"})
	if err == nil || strings.Contains(err.Error(), "fdsfsd-typo") || !strings.Contains(err.Error(), "[your key]") {
		t.Fatalf("error = %v", err)
	}
}

func TestDiscoverLocalFindsOllamaAndItsToolModels(t *testing.T) {
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"llama3.2:3b"},{"id":"qwen3-coder:30b"}]}`))
		case "/api/show":
			var body struct {
				Model string `json:"model"`
			}
			_ = json.UnmarshalRead(r.Body, &body)
			if body.Model == "qwen3-coder:30b" {
				_, _ = w.Write([]byte(`{"capabilities":["completion","tools"]}`))
				return
			}
			_, _ = w.Write([]byte(`{"capabilities":["completion"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ollama.Close()

	discovery := DiscoverLocal(context.Background(), ollama.Client(), []LocalCandidate{
		{Name: "Ollama", Root: ollama.URL, Ollama: true},
		{Name: "LM Studio", Root: "http://127.0.0.1:1"},
	})
	if len(discovery.Servers) != 1 {
		t.Fatalf("servers = %+v", discovery.Servers)
	}
	server := discovery.Servers[0]
	if server.Name != "Ollama" || server.BaseURL != ollama.URL+"/v1" {
		t.Fatalf("server = %+v", server)
	}
	if len(server.Models) != 2 || server.Models[0].ID != "qwen3-coder:30b" || server.Models[0].WeakTools || !server.Models[1].WeakTools {
		t.Fatalf("models = %+v", server.Models)
	}
}

func TestDiscoverLocalReturnsEmptyWhenNothingRuns(t *testing.T) {
	discovery := DiscoverLocal(context.Background(), http.DefaultClient, []LocalCandidate{
		{Name: "Ollama", Root: "http://127.0.0.1:1", Ollama: true},
		{Name: "LM Studio", Root: "http://127.0.0.1:1"},
	})
	if len(discovery.Servers) != 0 {
		t.Fatalf("servers = %+v", discovery.Servers)
	}
	if discovery.Servers == nil {
		t.Fatal("Servers must be an empty array, not null, for JSON compatibility")
	}
}

func TestRedactKey(t *testing.T) {
	cases := []struct {
		message string
		key     string
		want    string
	}{
		{"Incorrect API key provided: sk-secret-123.", "sk-secret-123", "Incorrect API key provided: [your key]."},
		{"no key here", "sk-secret-123", "no key here"},
		{"short key ab", "ab", "short key [your key]"},
		{"unknown", "k", "unknown"},
		{"key k", "k", "key [your key]"},
		{"empty key", "", "empty key"},
		{"the key is sk-secret-123 here", "  sk-secret-123  ", "the key is [your key] here"},
	}
	for _, tc := range cases {
		if got := RedactKey(tc.message, tc.key); got != tc.want {
			t.Errorf("RedactKey(%q, %q) = %q, want %q", tc.message, tc.key, got, tc.want)
		}
	}
}
