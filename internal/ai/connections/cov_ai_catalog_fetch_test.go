package connections

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// nilContext is the nil context the guards under test must reject; a literal nil trips SA1012.
var nilContext context.Context

const covAIMixedModalityCatalog = `{"data":[
	{"id":"text-model","architecture":{"output_modalities":["text"]}},
	{"id":"image-model","architecture":{"output_modalities":["image"]}}
]}`

func TestCovAIParseCatalogNameArchitectureAndWeakToolEdges(t *testing.T) {
	body := []byte(`{"data":[
		{"id":" claude-sonnet-display ","display_name":" Display ","supported_parameters":[],"context_length":-1,"max_input_tokens":123,"architecture":{"output_modalities":"text"}},
		{"id":"name-fallback","name":" Name ","display_name":" ","supported_parameters":[" Tools "]},
		{"id":"nil-parameters"},
		{"id":"duplicate"},
		{"id":" duplicate "},
		{"id":"image-model","architecture":{"output_modalities":["image"]}},
		{"name":"missing id"}
	]}`)
	models, err := ParseCatalog(body, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 4 {
		t.Fatalf("models = %+v", models)
	}
	byID := make(map[string]Model, len(models))
	for _, model := range models {
		byID[model.ID] = model
	}
	display := byID["claude-sonnet-display"]
	if display.Name != "Display" || !display.WeakTools || display.Recommended || display.ContextWindow != 123 {
		t.Fatalf("display model = %+v", display)
	}
	fallback := byID["name-fallback"]
	if fallback.Name != "Name" || fallback.WeakTools {
		t.Fatalf("name fallback = %+v", fallback)
	}
	if byID["nil-parameters"].WeakTools || byID["nil-parameters"].Name != "nil-parameters" {
		t.Fatalf("nil parameters model = %+v", byID["nil-parameters"])
	}
	if _, ok := byID["duplicate"]; !ok {
		t.Fatalf("trimmed duplicate was not retained once: %+v", models)
	}
	if _, ok := byID["image-model"]; ok {
		t.Fatalf("image-only model survived text filtering: %+v", models)
	}
}

func TestCovAIFetchModelsValidatesBeforeTransport(t *testing.T) {
	calls := 0
	client := covAINoDialClient(t, &calls)
	if _, err := FetchModels(nilContext, client, CatalogQuery{}); err == nil || !strings.Contains(err.Error(), "context is required") {
		t.Fatalf("nil context error = %v", err)
	}
	for _, tc := range []struct {
		name  string
		query CatalogQuery
		want  string
	}{
		{name: "unknown kind", query: CatalogQuery{Kind: "gemini", BaseURL: "https://provider.test/v1"}, want: "type is not supported"},
		{name: "missing base URL", query: CatalogQuery{Kind: KindCompatible}, want: "enter the base URL"},
		{name: "invalid base URL", query: CatalogQuery{Kind: KindCompatible, BaseURL: "ftp://provider.test"}, want: "not an http or https URL"},
		{name: "missing cloud key", query: CatalogQuery{Kind: KindOpenAI, BaseURL: "https://provider.test/v1"}, want: "enter the API key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := FetchModels(t.Context(), client, tc.query); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want text %q", err, tc.want)
			}
		})
	}
	if calls != 0 {
		t.Fatalf("transport called %d times for invalid queries", calls)
	}
}

func TestCovAIFetchModelsNormalizesQueryBeforeRequest(t *testing.T) {
	client := &http.Client{Transport: covAIRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != "https://provider.test/v1/models" || request.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("request URL/headers = %s, %+v", request.URL, request.Header)
		}
		return covAIResponse(http.StatusOK, io.NopCloser(strings.NewReader(`{"data":[]}`))), nil
	})}
	models, err := FetchModels(t.Context(), client, CatalogQuery{
		Kind:    KindCompatible,
		BaseURL: " https://provider.test/v1/models/ ",
		Key:     " secret ",
	})
	if err != nil || len(models) != 0 || models == nil {
		t.Fatalf("models = %+v, error = %v", models, err)
	}
}

func TestCovAIFetchModelsNilClientUsesCatalogClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"local-model"}]}`))
	}))
	defer server.Close()

	models, err := FetchModels(t.Context(), nil, CatalogQuery{Kind: KindLocal, BaseURL: server.URL + "/v1"})
	if err != nil || len(models) != 1 || models[0].ID != "local-model" {
		t.Fatalf("models = %+v, error = %v", models, err)
	}
}

func TestCovAIFetchModelsRouterAIChecksCreditsAndFiltersModalities(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		creditsCalls := 0
		modelCalls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer secret" {
				t.Errorf("authorization = %q", r.Header.Get("Authorization"))
			}
			switch r.URL.Path {
			case "/api/v1/credits":
				creditsCalls++
				_, _ = w.Write([]byte(`{}`))
			case "/api/v1/models":
				modelCalls++
				_, _ = w.Write([]byte(covAIMixedModalityCatalog))
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()

		models, err := FetchModels(t.Context(), server.Client(), CatalogQuery{Kind: KindRouterAI, BaseURL: server.URL + "/api/v1", Key: " secret "})
		if err != nil || len(models) != 1 || models[0].ID != "text-model" {
			t.Fatalf("models = %+v, error = %v", models, err)
		}
		if creditsCalls != 1 || modelCalls != 1 {
			t.Fatalf("credits/models calls = %d/%d", creditsCalls, modelCalls)
		}
	})

	t.Run("credits failure stops before models", func(t *testing.T) {
		modelCalled := false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/credits":
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"message":"denied"}`))
			case "/api/v1/models":
				modelCalled = true
				_, _ = w.Write([]byte(covAIMixedModalityCatalog))
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()

		_, err := FetchModels(t.Context(), server.Client(), CatalogQuery{Kind: KindRouterAI, BaseURL: server.URL + "/api/v1", Key: "secret"})
		if err == nil || !strings.Contains(err.Error(), "not accepted") || !strings.Contains(err.Error(), "denied") {
			t.Fatalf("error = %v", err)
		}
		if modelCalled {
			t.Fatal("model list was requested after credits failed")
		}
	})
}

func TestCovAIFetchModelsRouterAIHostFiltersCompatibleCatalog(t *testing.T) {
	client := &http.Client{Transport: covAIRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != "https://routerai.ru/api/v1/models" {
			t.Errorf("URL = %s", request.URL)
		}
		return covAIResponse(http.StatusOK, io.NopCloser(strings.NewReader(covAIMixedModalityCatalog))), nil
	})}
	models, err := FetchModels(t.Context(), client, CatalogQuery{Kind: KindCompatible, BaseURL: "https://routerai.ru/api/v1"})
	if err != nil || len(models) != 1 || models[0].ID != "text-model" {
		t.Fatalf("models = %+v, error = %v", models, err)
	}
}

func TestCovAIFetchModelsOpenRouterKeyPathFallback(t *testing.T) {
	t.Run("legacy path succeeds", func(t *testing.T) {
		var paths []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			switch r.URL.Path {
			case "/api/v1/key":
				http.NotFound(w, r)
			case "/api/v1/auth/key":
				_, _ = w.Write([]byte(`{}`))
			case "/api/v1/models":
				_, _ = w.Write([]byte(`{"data":[]}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()

		if _, err := FetchModels(t.Context(), server.Client(), CatalogQuery{Kind: KindOpenRouter, BaseURL: server.URL + "/api/v1", Key: "secret"}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(paths, ","); got != "/api/v1/key,/api/v1/auth/key,/api/v1/models" {
			t.Fatalf("paths = %s", got)
		}
	})

	t.Run("both key paths missing", func(t *testing.T) {
		var paths []string
		modelCalled := false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			if r.URL.Path == "/api/v1/models" {
				modelCalled = true
			}
			http.NotFound(w, r)
		}))
		defer server.Close()

		_, err := FetchModels(t.Context(), server.Client(), CatalogQuery{Kind: KindOpenRouter, BaseURL: server.URL + "/api/v1", Key: "secret"})
		if err == nil || !strings.Contains(err.Error(), "could not check this key") {
			t.Fatalf("error = %v", err)
		}
		if modelCalled || strings.Join(paths, ",") != "/api/v1/key,/api/v1/auth/key" {
			t.Fatalf("paths = %v, model called = %v", paths, modelCalled)
		}
	})
}

func TestCovAIDiscoverLocalRejectsInvalidModelList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	}))
	defer server.Close()
	discovery := DiscoverLocal(t.Context(), server.Client(), []LocalCandidate{{Name: "Broken", Root: server.URL}})
	if len(discovery.Servers) != 0 || discovery.Servers == nil {
		t.Fatalf("discovery = %+v", discovery)
	}
}

func TestCovAIMarkOllamaToolSupportLeavesFailedProbesUntouched(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Model string `json:"model"`
		}
		if err := json.UnmarshalRead(r.Body, &input); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		switch input.Model {
		case "http-error":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"failed"}`))
		case "bad-json":
			_, _ = w.Write([]byte(`not json`))
		case "missing":
			_, _ = w.Write([]byte(`{}`))
		case "tools":
			_, _ = w.Write([]byte(`{"capabilities":["completion","Tools"]}`))
		case "no-tools":
			_, _ = w.Write([]byte(`{"capabilities":["completion"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	models := []Model{
		{ID: "http-error", Recommended: true},
		{ID: "bad-json", Recommended: true},
		{ID: "missing", Recommended: true},
		{ID: "tools", Recommended: true},
		{ID: "no-tools", Recommended: true},
	}
	markOllamaToolSupport(t.Context(), server.Client(), server.URL, models)
	byID := make(map[string]Model, len(models))
	for _, model := range models {
		byID[model.ID] = model
	}
	for _, id := range []string{"http-error", "bad-json", "missing"} {
		if model := byID[id]; !model.Recommended || model.WeakTools {
			t.Errorf("failed probe changed %s: %+v", id, model)
		}
	}
	if model := byID["tools"]; model.Recommended || model.WeakTools {
		t.Errorf("tools model = %+v", model)
	}
	if model := byID["no-tools"]; model.Recommended || !model.WeakTools {
		t.Errorf("no-tools model = %+v", model)
	}
}

func TestCovAIMarkOllamaToolSupportCapsCapabilityProbes(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()

	models := make([]Model, localCapabilityLimit+1)
	for index := range models {
		models[index].ID = fmt.Sprintf("model-%02d", index)
	}
	markOllamaToolSupport(t.Context(), server.Client(), server.URL, models)
	if got := calls.Load(); got != localCapabilityLimit {
		t.Fatalf("capability calls = %d, want %d", got, localCapabilityLimit)
	}
}
