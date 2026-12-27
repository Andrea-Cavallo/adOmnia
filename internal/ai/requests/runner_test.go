package requests

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

const openAITestKey = "sk-test-openai-key-123456"

// openAIResponse is a minimal chat-completions answer.
const openAIResponse = `{
	"id": "chatcmpl-test",
	"model": "gpt-test-1",
	"choices": [{"index": 0, "message": {"role": "assistant", "content": "Hello World"}, "finish_reason": "stop"}],
	"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
}`

func TestCompleteOpenAIRequest(t *testing.T) {
	openStorage(t)
	captured := make(chan capturedRequest, 1)
	server := httptest.NewServer(captureHandler(captured, []byte(openAIResponse)))
	defer server.Close()
	seedConnections(t, wireRecord{ID: "conn-openai", Kind: connections.KindOpenAI, BaseURL: server.URL + "/v1", Model: "gpt-test-1", Default: true})

	store := NewStore()
	saved, err := store.Save(SavedRequest{
		Name:         "greeting",
		ConnectionID: "conn-openai",
		Provider:     connections.ProviderOpenAI,
		System:       "You are helpful",
		Messages: []connections.Message{
			{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "Say {{greeting}}"}}},
		},
		Variables: []Variable{{Key: "greeting", Value: "hello", Enabled: true}},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	runner := newTestRunner(server.Client(), openAITestKey)
	result, err := runner.Complete(t.Context(), saved[0], ResolutionScope{})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}

	got := <-captured
	if got.path != "/v1/chat/completions" {
		t.Errorf("path = %q, want /v1/chat/completions", got.path)
	}
	if auth := got.header.Get("Authorization"); auth != "Bearer "+openAITestKey {
		t.Errorf("Authorization = %q, want the connection key", auth)
	}
	if contentType := got.header.Get("Content-Type"); contentType != "application/json" {
		t.Errorf("Content-Type = %q", contentType)
	}
	body := decodeBody(t, got.body)
	if body["model"] != "gpt-test-1" {
		t.Errorf("model = %v, want the connection model", body["model"])
	}
	if body["stream"] != false {
		t.Errorf("stream = %v, want false (non-streaming runner)", body["stream"])
	}
	messages, ok := body["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages = %v, want system + user", body["messages"])
	}
	system := messages[0].(map[string]any)
	if system["role"] != "system" || system["content"] != "You are helpful" {
		t.Errorf("system message = %v", system)
	}
	user := messages[1].(map[string]any)
	if user["content"] != "Say hello" {
		t.Errorf("user content = %v, want the template resolved from the saved variable", user["content"])
	}

	if result.Text != "Hello World" {
		t.Errorf("Text = %q", result.Text)
	}
	if result.Stop != connections.StopEndTurn || result.RawStop != "stop" {
		t.Errorf("Stop = %q (raw %q)", result.Stop, result.RawStop)
	}
	if result.Model != "gpt-test-1" {
		t.Errorf("Model = %q", result.Model)
	}
	if !result.HasUsage || result.Usage.Input != 10 || result.Usage.Output != 5 {
		t.Errorf("Usage = %+v (has %v)", result.Usage, result.HasUsage)
	}
	if result.ConnectionID != "conn-openai" {
		t.Errorf("ConnectionID = %q", result.ConnectionID)
	}

	// Neither the saved record on disk nor the result JSON may carry the key.
	if raw := rawBucket(t, Bucket, recordsKey); strings.Contains(string(raw), openAITestKey) {
		t.Errorf("saved requests bucket leaks the connection key: %s", raw)
	}
	encoded, err := jsonutil.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), openAITestKey) {
		t.Errorf("result JSON leaks the connection key: %s", encoded)
	}
}

const anthropicTestKey = "sk-ant-test-key-123456"

// anthropicResponse is a minimal messages answer with cache-read usage.
const anthropicResponse = `{
	"id": "msg_test",
	"type": "message",
	"role": "assistant",
	"model": "claude-test-1",
	"content": [{"type": "text", "text": "Hi there"}],
	"stop_reason": "end_turn",
	"usage": {"input_tokens": 3, "output_tokens": 2, "cache_read_input_tokens": 1}
}`

func TestCompleteAnthropicRequest(t *testing.T) {
	openStorage(t)
	captured := make(chan capturedRequest, 1)
	server := httptest.NewServer(captureHandler(captured, []byte(anthropicResponse)))
	defer server.Close()
	seedConnections(t, wireRecord{ID: "conn-anthropic", Kind: connections.KindAnthropic, BaseURL: server.URL + "/v1", Model: "claude-test-1", Default: true})

	runner := newTestRunner(server.Client(), anthropicTestKey)
	result, err := runner.Complete(t.Context(), SavedRequest{
		Name: "anthropic",
		Messages: []connections.Message{
			{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "Hello"}}},
		},
	}, ResolutionScope{})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}

	got := <-captured
	if got.path != "/v1/messages" {
		t.Errorf("path = %q, want /v1/messages", got.path)
	}
	if apiKey := got.header.Get("x-api-key"); apiKey != anthropicTestKey {
		t.Errorf("x-api-key = %q, want the connection key", apiKey)
	}
	if version := got.header.Get("anthropic-version"); version != "2023-06-01" {
		t.Errorf("anthropic-version = %q", version)
	}
	if auth := got.header.Get("Authorization"); auth != "" {
		t.Errorf("Authorization = %q, want none for Anthropic", auth)
	}
	body := decodeBody(t, got.body)
	if body["model"] != "claude-test-1" {
		t.Errorf("model = %v, want the connection model fallback", body["model"])
	}
	if body["max_tokens"] != float64(8192) {
		t.Errorf("max_tokens = %v, want the codec default 8192", body["max_tokens"])
	}
	if body["stream"] != false {
		t.Errorf("stream = %v, want false", body["stream"])
	}

	if result.Text != "Hi there" {
		t.Errorf("Text = %q", result.Text)
	}
	if result.Stop != connections.StopEndTurn {
		t.Errorf("Stop = %q", result.Stop)
	}
	if !result.HasUsage || result.Usage.Input != 3 || result.Usage.Output != 2 || result.Usage.CacheRead != 1 {
		t.Errorf("Usage = %+v (has %v)", result.Usage, result.HasUsage)
	}
}

func TestCompleteUsesDefaultConnection(t *testing.T) {
	openStorage(t)
	capturedA := make(chan capturedRequest, 1)
	capturedB := make(chan capturedRequest, 1)
	serverA := httptest.NewServer(captureHandler(capturedA, []byte(openAIResponse)))
	defer serverA.Close()
	serverB := httptest.NewServer(captureHandler(capturedB, []byte(openAIResponse)))
	defer serverB.Close()
	seedConnections(t,
		wireRecord{ID: "conn-a", Kind: connections.KindOpenAI, BaseURL: serverA.URL + "/v1", Model: "gpt-test-1", Default: true},
		wireRecord{ID: "conn-b", Kind: connections.KindOpenAI, BaseURL: serverB.URL + "/v1", Model: "gpt-test-1"},
	)
	runner := newTestRunner(serverA.Client(), openAITestKey)
	request := SavedRequest{
		Name:     "default-connection",
		Messages: []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "hi"}}}},
	}

	// No ConnectionID: the default connection answers.
	result, err := runner.Complete(t.Context(), request, ResolutionScope{})
	if err != nil {
		t.Fatalf("execute default: %v", err)
	}
	if result.ConnectionID != "conn-a" {
		t.Errorf("ConnectionID = %q, want the default conn-a", result.ConnectionID)
	}
	select {
	case got := <-capturedB:
		t.Errorf("server B was hit for the default connection: %s", got.path)
	default:
	}
	<-capturedA

	// An explicit ConnectionID wins over the default.
	request.ConnectionID = "conn-b"
	result, err = runner.Complete(t.Context(), request, ResolutionScope{})
	if err != nil {
		t.Fatalf("execute explicit: %v", err)
	}
	if result.ConnectionID != "conn-b" {
		t.Errorf("ConnectionID = %q, want conn-b", result.ConnectionID)
	}
	<-capturedB
}

func TestCompleteMissingKey(t *testing.T) {
	openStorage(t)
	captured := make(chan capturedRequest, 1)
	server := httptest.NewServer(captureHandler(captured, []byte(openAIResponse)))
	defer server.Close()
	seedConnections(t,
		wireRecord{ID: "conn-cloud", Kind: connections.KindOpenAI, BaseURL: server.URL + "/v1", Model: "gpt-test-1", Default: true},
		wireRecord{ID: "conn-local", Kind: connections.KindLocal, BaseURL: server.URL + "/v1", Model: "gpt-test-1"},
	)
	runner := newTestRunner(server.Client(), "") // credential miss
	request := SavedRequest{
		Name:         "missing-key",
		ConnectionID: "conn-cloud",
		Messages:     []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "hi"}}}},
	}

	if _, err := runner.Complete(t.Context(), request, ResolutionScope{}); err == nil {
		t.Fatal("cloud connection without a key must fail")
	} else if !strings.Contains(err.Error(), "has no API key") {
		t.Errorf("error = %q, want a missing-key message", err.Error())
	} else if strings.Contains(err.Error(), "sk-") {
		t.Errorf("error leaks key material: %q", err.Error())
	}

	// A local connection needs no key and sends no Authorization header.
	request.ConnectionID = "conn-local"
	if _, err := runner.Complete(t.Context(), request, ResolutionScope{}); err != nil {
		t.Fatalf("local connection without a key: %v", err)
	}
	got := <-captured
	if auth := got.header.Get("Authorization"); auth != "" {
		t.Errorf("Authorization = %q, want none for a keyless local connection", auth)
	}
}

func TestCompleteResolvesTemplatesAndSecrets(t *testing.T) {
	openStorage(t)
	const secret = "supersecret-value-123"
	// The provider echoes the secret back: the result must redact it.
	response := []byte(`{"model": "gpt-test-1", "choices": [{"message": {"role": "assistant", "content": "echo: ` + secret + `"}, "finish_reason": "stop"}]}`)
	captured := make(chan capturedRequest, 1)
	server := httptest.NewServer(captureHandler(captured, response))
	defer server.Close()
	seedConnections(t, wireRecord{ID: "conn-openai", Kind: connections.KindOpenAI, BaseURL: server.URL + "/v1", Model: "gpt-test-1", Default: true})

	runner := newTestRunner(server.Client(), openAITestKey)
	request := SavedRequest{
		Name: "templates",
		Messages: []connections.Message{
			{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "Hello {{name}}, token {{token}}"}}},
		},
		Variables: []Variable{{Key: "name", Value: "Saved", Enabled: true}},
	}
	env := ResolutionScope{
		Values:  map[string]string{"name": "World"}, // environment overlays the saved variable
		Secrets: map[string]string{"token": secret},
	}
	result, err := runner.Complete(t.Context(), request, env)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}

	got := <-captured
	body := decodeBody(t, got.body)
	messages := body["messages"].([]any)
	user := messages[len(messages)-1].(map[string]any)
	if user["content"] != "Hello World, token "+secret {
		t.Errorf("user content = %v, want environment values and secrets resolved into the request", user["content"])
	}
	if strings.Contains(result.Text, secret) {
		t.Errorf("result Text leaks the secret: %q", result.Text)
	}
	if !strings.Contains(result.Text, "[your key]") {
		t.Errorf("result Text = %q, want the redaction placeholder", result.Text)
	}
	encoded, err := jsonutil.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), secret) {
		t.Errorf("result JSON leaks the secret: %s", encoded)
	}

	// An unresolvable reference fails before anything is sent.
	request.Messages[0].Blocks[0].Text = "Hello {{missing}}"
	_, err = runner.Complete(t.Context(), request, env)
	if err == nil || !strings.Contains(err.Error(), "unresolved variable") {
		t.Errorf("error = %v, want an unresolved-variable message", err)
	}
	if err != nil && strings.Contains(err.Error(), secret) {
		t.Errorf("error leaks the secret: %q", err.Error())
	}
}

func TestCompleteRedactsKeyFromErrors(t *testing.T) {
	openStorage(t)
	runner := newTestRunner(http.DefaultClient, openAITestKey)
	request := SavedRequest{
		Name:     "error-redaction",
		Messages: []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "hi"}}}},
	}

	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"unauthorized echoes the key", http.StatusUnauthorized, `{"error": {"message": "invalid api key ` + openAITestKey + `"}}`, "the API key was not accepted"},
		{"server error echoes the key", http.StatusInternalServerError, `{"error": {"message": "boom ` + openAITestKey + `"}}`, "the provider answered 500"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			seedConnections(t, wireRecord{ID: "conn-openai", Kind: connections.KindOpenAI, BaseURL: server.URL + "/v1", Model: "gpt-test-1", Default: true})

			_, err := runner.Complete(t.Context(), request, ResolutionScope{})
			if err == nil {
				t.Fatal("error answer must fail")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), tc.want)
			}
			if strings.Contains(err.Error(), openAITestKey) {
				t.Errorf("error leaks the connection key: %q", err.Error())
			}
			if !strings.Contains(err.Error(), "[your key]") {
				t.Errorf("error = %q, want the redaction placeholder", err.Error())
			}
		})
	}
}

func TestCompleteStripsConnectionHeaders(t *testing.T) {
	openStorage(t)
	captured := make(chan capturedRequest, 1)
	server := httptest.NewServer(captureHandler(captured, []byte(openAIResponse)))
	defer server.Close()
	seedConnections(t, wireRecord{ID: "conn-openai", Kind: connections.KindOpenAI, BaseURL: server.URL + "/v1", Model: "gpt-test-1", Default: true})

	runner := newTestRunner(server.Client(), openAITestKey)
	_, err := runner.Complete(t.Context(), SavedRequest{
		Name:     "headers",
		Messages: []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "hi"}}}},
		Headers: []connections.Header{
			{Key: "Authorization", Value: "Bearer evil", Enabled: true},
			{Key: "X-Api-Key", Value: "evil", Enabled: true},
			{Key: "X-Custom", Value: "keep", Enabled: true},
			{Key: "X-Disabled", Value: "skip", Enabled: false},
		},
	}, ResolutionScope{})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	got := <-captured
	if auth := got.header.Get("Authorization"); auth != "Bearer "+openAITestKey {
		t.Errorf("Authorization = %q, want the connection credential to win", auth)
	}
	if apiKey := got.header.Get("X-Api-Key"); apiKey != "" {
		t.Errorf("X-Api-Key = %q, want it stripped", apiKey)
	}
	if custom := got.header.Get("X-Custom"); custom != "keep" {
		t.Errorf("X-Custom = %q, want the request header kept", custom)
	}
	if disabled := got.header.Get("X-Disabled"); disabled != "" {
		t.Errorf("X-Disabled = %q, want disabled headers skipped", disabled)
	}
}

func TestCompleteTimeout(t *testing.T) {
	openStorage(t)
	// The server answers slowly, past the request timeout. The sleep is
	// bounded so server.Close does not wait on a connection the client
	// abandoned but kept alive.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(1500 * time.Millisecond)
		_, _ = w.Write([]byte(openAIResponse))
	}))
	defer server.Close()
	seedConnections(t, wireRecord{ID: "conn-openai", Kind: connections.KindOpenAI, BaseURL: server.URL + "/v1", Model: "gpt-test-1", Default: true})

	runner := newTestRunner(server.Client(), openAITestKey)
	request := SavedRequest{
		Name:       "timeout",
		TimeoutSec: 1,
		Messages:   []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "hi"}}}},
	}
	if _, err := runner.Complete(t.Context(), request, ResolutionScope{}); err == nil {
		t.Fatal("a server that never answers must hit the timeout")
	} else if !strings.Contains(err.Error(), "did not answer within") {
		t.Errorf("error = %q, want a timeout message", err.Error())
	}

	// A cancelled parent context cancels the execution.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := runner.Complete(ctx, request, ResolutionScope{}); err == nil {
		t.Fatal("a cancelled context must fail")
	} else if !strings.Contains(err.Error(), "cancelled") {
		t.Errorf("error = %q, want a cancellation message", err.Error())
	}
}

func TestCompleteRejectsInvalidRequests(t *testing.T) {
	openStorage(t)
	seedConnections(t,
		wireRecord{ID: "conn-openai", Kind: connections.KindOpenAI, BaseURL: "http://127.0.0.1:1/v1", Model: "gpt-test-1", Default: true},
		wireRecord{ID: "conn-nomodel", Kind: connections.KindOpenAI, BaseURL: "http://127.0.0.1:1/v1"},
	)
	runner := newTestRunner(http.DefaultClient, openAITestKey)
	message := []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "hi"}}}}

	cases := []struct {
		name    string
		request SavedRequest
		want    string
	}{
		{"streaming is out of scope", SavedRequest{Name: "s", Messages: message, Settings: connections.Settings{Stream: true}}, "streaming execution is not supported"},
		{"connection gone", SavedRequest{Name: "g", ConnectionID: "missing", Messages: message}, "no longer exists"},
		{"model required", SavedRequest{Name: "m", ConnectionID: "conn-nomodel", Messages: message}, "choose a model"},
		{"system prompt cap", SavedRequest{Name: "c", System: strings.Repeat("x", maxSystemChars+1), Messages: message}, "system prompt is longer than"},
		{"message cap", SavedRequest{Name: "c", Messages: []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: strings.Repeat("x", maxPromptChars+1)}}}}}, "a message is longer than"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := runner.Complete(t.Context(), tc.request, ResolutionScope{}); err == nil {
				t.Fatal("must fail")
			} else if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), tc.want)
			}
		})
	}
}
