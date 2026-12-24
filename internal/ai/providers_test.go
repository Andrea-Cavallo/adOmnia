package ai

import (
	"context"
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeOllamaEnv makes the test binary act as `ollama serve` (see TestMain).
const fakeOllamaEnv = "ADOMNIA_TEST_FAKE_OLLAMA"

// runFakeOllama answers /api/version on OLLAMA_HOST for two seconds, then exits,
// so a started fake never outlives the test run.
func runFakeOllama() {
	listener, err := net.Listen("tcp", os.Getenv("OLLAMA_HOST"))
	if err != nil {
		os.Exit(3)
	}
	server := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"version":"0.0.0-test"}`)
	})}
	go func() { _ = server.Serve(listener) }()
	time.Sleep(2 * time.Second)
	_ = server.Close() // fake server shutting down
}

// rewriteTransport sends every request to target, keeping path and query.
type rewriteTransport struct {
	target *url.URL
	seen   *http.Request
}

func (t *rewriteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.seen = r.Clone(r.Context())
	clone := r.Clone(r.Context())
	clone.URL.Scheme, clone.URL.Host = t.target.Scheme, t.target.Host
	return http.DefaultTransport.RoundTrip(clone)
}

func TestGeminiProviderComplete(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.UnmarshalRead(r.Body, &body); err != nil {
			t.Error(err)
		}
		if strings.Contains(r.Header.Get("x-goog-api-key"), "fail") {
			_, _ = io.WriteString(w, `{"error":{"message":"quota exceeded"}}`)
			return
		}
		if strings.Contains(r.Header.Get("x-goog-api-key"), "garbage") {
			_, _ = io.WriteString(w, `<html>`)
			return
		}
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"pong"}]}}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1}}`)
	}))
	t.Cleanup(server.Close)
	target, _ := url.Parse(server.URL)

	provider := newGeminiProvider("k1", "")
	if provider.model != "gemini-3.5-flash" || provider.Name() != "gemini" {
		t.Fatalf("defaults: %+v", provider)
	}
	transport := &rewriteTransport{target: target}
	provider.client = &http.Client{Transport: transport}
	got, err := provider.Complete(context.Background(), CompletionRequest{SystemPrompt: "be brief", UserPrompt: "ping"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "pong" || got.InputTokens != 3 || got.OutputTokens != 1 {
		t.Fatalf("response %+v", got)
	}
	if !strings.HasSuffix(transport.seen.URL.Path, "/models/gemini-3.5-flash:generateContent") {
		t.Fatalf("path %s", transport.seen.URL.Path)
	}
	if strings.Contains(transport.seen.URL.RawQuery, "k1") {
		t.Fatalf("the API key must not travel in the URL query: %s", transport.seen.URL.RawQuery)
	}
	if transport.seen.Header.Get("x-goog-api-key") != "k1" {
		t.Fatalf("the API key must travel in the x-goog-api-key header")
	}
	if _, ok := body["systemInstruction"]; !ok {
		t.Fatalf("system prompt not sent: %v", body)
	}

	for key, want := range map[string]string{"fail": "quota exceeded", "garbage": "gemini decode"} {
		failing := newGeminiProvider(key, "m")
		failing.client = &http.Client{Transport: &rewriteTransport{target: target}}
		if _, err := failing.Complete(context.Background(), CompletionRequest{UserPrompt: "x"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", key, want, err)
		}
	}

	offline := newGeminiProvider("k", "m")
	offline.client = &http.Client{Transport: &rewriteTransport{target: &url.URL{Scheme: "http", Host: "127.0.0.1:1"}}}
	if _, err := offline.Complete(context.Background(), CompletionRequest{UserPrompt: "x"}); err == nil || !strings.Contains(err.Error(), "gemini http") {
		t.Errorf("unreachable: %v", err)
	}
}

func isolateAWS(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIDTEST")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_DEFAULT_PROFILE", "")
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_DEFAULT_REGION", "")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	t.Setenv("AWS_ENDPOINT_URL", "")
	t.Setenv("AWS_ENDPOINT_URL_BEDROCK", "")
	t.Setenv("AWS_ENDPOINT_URL_BEDROCK_RUNTIME", "")
	for _, key := range []string{"HTTPS_PROXY", "HTTP_PROXY", "https_proxy", "http_proxy"} {
		t.Setenv(key, "")
	}
}

func TestBedrockProviderConverse(t *testing.T) {
	isolateAWS(t)
	var path string
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		if err := json.UnmarshalRead(r.Body, &body); err != nil {
			t.Error(err)
		}
		if !strings.Contains(r.Header.Get("Authorization"), "AKIDTEST") {
			t.Errorf("request not signed with the env credentials: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"output":{"message":{"role":"assistant","content":[{"text":"hel"},{"text":"lo"}]}},"usage":{"inputTokens":5,"outputTokens":2,"totalTokens":7},"stopReason":"end_turn","metrics":{"latencyMs":1}}`)
	}))
	t.Cleanup(server.Close)

	provider := newBedrockProvider("  ", " eu-west-1 ", "", server.URL+"/", nil)
	if provider.model != defaultBedrockClaudeModel || provider.endpoint != server.URL || provider.Name() != "amazon-bedrock" {
		t.Fatalf("provider %+v", provider)
	}
	got, err := provider.Complete(context.Background(), CompletionRequest{SystemPrompt: "sys", UserPrompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "hello" || got.InputTokens != 5 || got.OutputTokens != 2 {
		t.Fatalf("response %+v", got)
	}
	if !strings.HasSuffix(path, "/converse") || !strings.Contains(path, defaultBedrockClaudeModel) {
		t.Fatalf("path %s", path)
	}
	if _, ok := body["system"]; !ok {
		t.Fatalf("system prompt missing: %v", body)
	}
	inference, _ := body["inferenceConfig"].(map[string]any)
	if inference["maxTokens"] != float64(4096) {
		t.Fatalf("default max tokens: %v", body["inferenceConfig"])
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Amzn-ErrorType", "AccessDeniedException")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"no access"}`)
	}))
	t.Cleanup(failing.Close)
	_, err = newBedrockProvider("m", "eu-west-1", "", failing.URL, nil).Complete(context.Background(), CompletionRequest{UserPrompt: "hi", MaxTokens: 10})
	if err == nil || !strings.Contains(err.Error(), "amazon bedrock converse failed") {
		t.Fatalf("API error: %v", err)
	}
}

func TestBedrockConfigNeedsRegionAndValidProfile(t *testing.T) {
	isolateAWS(t)
	if _, err := newBedrockProvider("m", "", "", "http://127.0.0.1:1", nil).Complete(context.Background(), CompletionRequest{UserPrompt: "x"}); err == nil || !strings.Contains(err.Error(), "AWS region is missing") {
		t.Fatalf("missing region: %v", err)
	}
	if _, err := loadBedrockConfig(context.Background(), "eu-west-1", "no-such-profile", nil); err == nil || !strings.Contains(err.Error(), "load AWS credentials/profile") {
		t.Fatalf("unknown profile: %v", err)
	}
	cfg, err := loadBedrockConfig(context.Background(), " us-east-1 ", "", nil)
	if err != nil || cfg.Region != "us-east-1" {
		t.Fatalf("region: %q %v", cfg.Region, err)
	}
}

func TestDiscoverBedrockModels(t *testing.T) {
	isolateAWS(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/foundation-models" || r.URL.Query().Get("byProvider") != "Anthropic" {
			t.Errorf("request %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"modelSummaries":[
			{"modelId":"anthropic.claude-a","modelName":"Claude A","providerName":"Anthropic","inputModalities":["TEXT","IMAGE"],"responseStreamingSupported":true},
			{"modelId":"anthropic.claude-b","providerName":"Anthropic"},
			{"modelId":"  "}
		]}`)
	}))
	t.Cleanup(server.Close)
	t.Setenv("AWS_ENDPOINT_URL", server.URL)

	models, err := DiscoverModels(context.Background(), Config{Provider: ProviderAmazonBedrock, AWSRegion: "us-east-1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 {
		t.Fatalf("blank ids must be dropped: %+v", models)
	}
	a := models[0]
	if a.Name != "Claude A" || a.Source != "Amazon Bedrock" || strings.Join(a.Capabilities, ",") != "text,image,streaming" {
		t.Fatalf("model a %+v", a)
	}
	if models[1].Name != "anthropic.claude-b" {
		t.Fatalf("name defaults to id: %+v", models[1])
	}
	filtered, err := DiscoverModels(context.Background(), Config{Provider: ProviderAmazonBedrock, AWSRegion: "us-east-1"}, "claude-b")
	if err != nil || len(filtered) != 1 {
		t.Fatalf("query filter: %+v %v", filtered, err)
	}

	if _, err := DiscoverModels(context.Background(), Config{Provider: ProviderAmazonBedrock}, ""); err == nil {
		t.Fatal("missing region must fail")
	}
}

func TestDiscoveryEndpointDefaultsAndErrors(t *testing.T) {
	tests := []struct {
		cfg  Config
		want string
	}{
		{Config{Provider: ProviderOllama}, "http://localhost:11434/api/tags"},
		{Config{Provider: ProviderHuggingFace}, "https://router.huggingface.co/v1/models"},
		{Config{Provider: ProviderOpenAICompatible, BaseURL: "http://localhost:9/v1/"}, "http://localhost:9/v1/models"},
		{Config{Provider: ProviderOpenAI}, "https://api.openai.com/v1/models"},
		{Config{Provider: ProviderGemini}, "https://generativelanguage.googleapis.com/v1beta/models?pageSize=1000"},
	}
	for _, tc := range tests {
		got, err := discoveryEndpoint(tc.cfg)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q %v, want %q", tc.cfg.Provider, got, err, tc.want)
		}
	}
	if _, err := discoveryEndpoint(Config{Provider: "unknown"}); err == nil {
		t.Error("unknown provider must fail")
	}
	if _, err := DiscoverModels(context.Background(), Config{Provider: "unknown"}, ""); err == nil {
		t.Error("DiscoverModels must propagate the unsupported provider")
	}
}

func TestDiscoverModelsReportsHTTPAndDecodeErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/bad") {
			_, _ = io.WriteString(w, `{"data":"not a list"}`)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)
	if _, err := DiscoverModels(context.Background(), Config{Provider: ProviderOpenAI, BaseURL: server.URL}, ""); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("status error: %v", err)
	}
	if _, err := DiscoverModels(context.Background(), Config{Provider: ProviderOpenAI, BaseURL: server.URL + "/bad"}, ""); err == nil {
		t.Fatal("malformed body must fail")
	}
	if _, err := DiscoverModels(context.Background(), Config{Provider: ProviderOpenAI, BaseURL: "http://127.0.0.1:1"}, ""); err == nil || !strings.Contains(err.Error(), "model discovery failed") {
		t.Fatalf("unreachable: %v", err)
	}
}

func fakeOllamaAPI(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			_, _ = io.WriteString(w, `{"version":"1"}`)
		case "/api/pull":
			var input map[string]any
			_ = json.UnmarshalRead(r.Body, &input)
			if input["model"] == "missing" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, "model not found")
				return
			}
			if input["stream"] != true {
				t.Errorf("pull must stream: %v", input)
			}
			_, _ = io.WriteString(w, "{\"status\":\"pulling\"}\n{\"status\":\"success\"}\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func ollamaPost(handler http.HandlerFunc, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler(recorder, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	return recorder
}

func TestOllamaHandlersValidateInput(t *testing.T) {
	for _, handler := range []http.HandlerFunc{OllamaStartHandler, OllamaPullHandler} {
		recorder := httptest.NewRecorder()
		handler(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
		if recorder.Code != http.StatusMethodNotAllowed || recorder.Header().Get("Allow") != http.MethodPost {
			t.Errorf("GET: %d", recorder.Code)
		}
		if got := ollamaPost(handler, "{bad"); got.Code != http.StatusBadRequest {
			t.Errorf("bad JSON: %d", got.Code)
		}
		if got := ollamaPost(handler, `{"endpoint":"`+strings.Repeat("x", 5000)+`"}`); got.Code != http.StatusBadRequest {
			t.Errorf("oversized body: %d", got.Code)
		}
	}
	tests := []struct {
		handler http.HandlerFunc
		body    string
		code    int
	}{
		{OllamaPullHandler, `{"endpoint":"http://localhost:11434/v1","model":"../etc"}`, http.StatusBadRequest},
		{OllamaPullHandler, `{"endpoint":"https://example.com/v1","model":"llama3"}`, http.StatusBadRequest},
		{OllamaStartHandler, `{"endpoint":"https://example.com/v1"}`, http.StatusBadGateway},
		{OllamaPullHandler, `{"endpoint":"http://127.0.0.1:1/v1","model":"llama3"}`, http.StatusBadGateway},
	}
	for _, tc := range tests {
		if got := ollamaPost(tc.handler, tc.body); got.Code != tc.code {
			t.Errorf("%s: got %d (%s), want %d", tc.body, got.Code, got.Body.String(), tc.code)
		}
	}
}

func TestOllamaHandlersAgainstRunningServer(t *testing.T) {
	server := fakeOllamaAPI(t)
	endpoint := server.URL + "/v1"

	base, err := ollamaBase(endpoint)
	if err != nil || base != server.URL {
		t.Fatalf("base %q %v", base, err)
	}
	started := ollamaPost(OllamaStartHandler, `{"endpoint":"`+endpoint+`"}`)
	if started.Code != http.StatusOK || strings.TrimSpace(started.Body.String()) != `{"started":false}` {
		t.Fatalf("an answering server must not be started again: %d %s", started.Code, started.Body.String())
	}

	pulled := ollamaPost(OllamaPullHandler, `{"endpoint":"`+endpoint+`","model":"llama3:8b"}`)
	if pulled.Code != http.StatusOK || pulled.Header().Get("Content-Type") != "application/x-ndjson" || !strings.Contains(pulled.Body.String(), `"success"`) {
		t.Fatalf("pull: %d %q", pulled.Code, pulled.Body.String())
	}
	missing := ollamaPost(OllamaPullHandler, `{"endpoint":"`+endpoint+`","model":"missing"}`)
	if missing.Code != http.StatusBadGateway || !strings.Contains(missing.Body.String(), "Ollama returned 404") {
		t.Fatalf("missing model: %d %s", missing.Code, missing.Body.String())
	}
}

// freeLoopbackAddress returns a loopback address nothing listens on (right now).
func freeLoopbackAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close() // only needed the port number
	return address
}

func installFakeOllama(t *testing.T) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	// Not t.TempDir: on Windows a running executable cannot be deleted, so the
	// cleanup waits for the fake (which exits by itself) to release the file.
	dir, err := os.MkdirTemp("", "adomnia-fake-ollama-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		deadline := time.Now().Add(10 * time.Second)
		for os.RemoveAll(dir) != nil && time.Now().Before(deadline) {
			time.Sleep(200 * time.Millisecond)
		}
	})
	name := "ollama"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("LOCALAPPDATA", "")
	t.Setenv(fakeOllamaEnv, "1")
}

func TestEnsureOllamaStartsTheServerWhenNothingAnswers(t *testing.T) {
	installFakeOllama(t)
	endpoint := "http://" + freeLoopbackAddress(t) + "/v1"
	started, err := EnsureOllama(context.Background(), endpoint)
	if err != nil || !started {
		t.Fatalf("EnsureOllama = %v, %v; want a started server", started, err)
	}
	base, _ := ollamaBase(endpoint)
	if !ollamaReachable(context.Background(), base) {
		t.Fatal("the started server must answer")
	}
}

func TestEnsureOllamaReportsMissingBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("LOCALAPPDATA", "")
	if _, err := locateOllama(); err == nil {
		// A system-wide install in a fixed location (/usr/local/bin, /Applications)
		// cannot be hidden; the handler test below still covers the running path.
		t.Log("ollama installed system-wide; missing-binary branch not reachable here")
		return
	}
	endpoint := "http://" + freeLoopbackAddress(t) + "/v1"
	got := ollamaPost(OllamaStartHandler, `{"endpoint":"`+endpoint+`"}`)
	if got.Code != http.StatusNotFound || !strings.Contains(got.Body.String(), "Ollama is not installed") {
		t.Fatalf("missing binary: %d %s", got.Code, got.Body.String())
	}
}

func TestClaudeCodeHelpers(t *testing.T) {
	newClaudeFixture(t)
	if dir := DefaultClaudeWorkspaceDir(); dir == "" {
		t.Fatal("default workspace dir should be the working directory")
	}
	if got := claudeWorkspaceDir(" /explicit "); got != "/explicit" {
		t.Fatalf("explicit dir %q", got)
	}
	home := filepath.Join(t.TempDir(), "home")
	inside := filepath.Join(home, ".claude", "settings.json")
	if got := displayClaudePath(inside, home); got != "~/.claude/settings.json" {
		t.Fatalf("display %q", got)
	}
	outside := filepath.Join(t.TempDir(), "x.json")
	if got := displayClaudePath(outside, home); got != outside {
		t.Fatalf("outside home %q", got)
	}
	if got := displayClaudePath(outside, ""); got != outside {
		t.Fatalf("no home %q", got)
	}

	t.Setenv("CLAUDE_CONFIG_DIR", "  ")
	if dir := claudeUserConfigDir(); dir != "" && filepath.Base(dir) != ".claude" {
		t.Fatalf("fallback config dir %q", dir)
	}

	client := ClaudeCodeSettings{}.HTTPClient(3 * time.Second)
	if client == nil || client.Timeout != 3*time.Second {
		t.Fatalf("HTTP client %+v", client)
	}
}
