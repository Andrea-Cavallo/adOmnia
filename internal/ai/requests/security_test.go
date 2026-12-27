package requests

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func TestSaveRequestRejectsUnsupportedWireFeaturesWithoutPersistingSecrets(t *testing.T) {
	const canary = "sk-wire-canary-123456"
	cases := []struct {
		name    string
		payload string
		want    string
	}{
		{"streaming", `{"name":"x","model":"` + canary + `","settings":{"stream":true}}`, "streaming"},
		{"oauth", `{"name":"x","model":"` + canary + `","oauth":{"clientSecret":"` + canary + `"}}`, "OAuth"},
		{"case variant oauth", `{"name":"x","model":"` + canary + `","OAuth":{"clientSecret":"` + canary + `"}}`, "OAuth"},
		{"nested oauth", `{"name":"x","model":"` + canary + `","auth":{"type":"oauth2","clientSecret":"` + canary + `"}}`, "OAuth"},
		{"request auth", `{"name":"x","model":"` + canary + `","auth":{"type":"basic","token":"` + canary + `"}}`, "managed by the AI connection"},
		{"tools", `{"name":"x","model":"` + canary + `","tools":[{"name":"tool"}]}`, "tools"},
		{"tool servers", `{"name":"x","model":"` + canary + `","toolServers":[{"name":"tool"}]}`, "tools"},
		{"http oauth", `{"name":"x","model":"` + canary + `","http":{"auth":{"type":"oauth2","clientSecret":"` + canary + `"}}}`, "OAuth"},
		{"unknown provider", `{"name":"x","model":"` + canary + `","provider":"gemini"}`, "provider is not supported"},
		{"tool block", `{"name":"x","model":"` + canary + `","messages":[{"role":"assistant","blocks":[{"type":"tool_use","id":"call","name":"tool","input":"{}"}]}]}`, "tools"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			openStorage(t)
			req, err := DecodeSavedRequest([]byte(test.payload))
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			_, err = NewStore().Save(req)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("save error = %v, want %q", err, test.want)
			}
			if strings.Contains(err.Error(), canary) {
				t.Fatalf("error leaks canary: %q", err)
			}
			raw, getErr := storage.Get(Bucket, recordsKey)
			if getErr != nil {
				t.Fatal(getErr)
			}
			if len(raw) != 0 || strings.Contains(string(raw), canary) {
				t.Fatalf("unsupported request was persisted: %s", raw)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestRunnerRejectsUnsupportedBeforeCredentialOrNetwork(t *testing.T) {
	const canary = "sk-unsupported-canary-123456"
	oauthRequest, err := DecodeSavedRequest([]byte(`{"name":"x","oauth":{"clientSecret":"` + canary + `"}}`))
	if err != nil {
		t.Fatal(err)
	}
	toolRequest := SavedRequest{Messages: []connections.Message{{Role: "assistant", Blocks: []connections.Block{{Type: connections.BlockToolUse, Name: "tool"}}}}}
	cases := []struct {
		name string
		req  SavedRequest
		want string
	}{
		{"streaming", SavedRequest{Settings: connections.Settings{Stream: true}}, "streaming"},
		{"oauth", oauthRequest, "OAuth"},
		{"tools", toolRequest, "tools"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("network call made for unsupported request")
				return nil, errors.New("unexpected network call")
			})}
			runner := NewRunner(nil, client)
			runner.credentialFor = func(string) (string, error) {
				t.Fatal("credential accessed for unsupported request")
				return "", nil
			}
			_, err := runner.Complete(t.Context(), test.req, ResolutionScope{})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
			if strings.Contains(err.Error(), canary) {
				t.Fatalf("error leaks canary: %q", err)
			}
		})
	}
}

func TestRunnerRejectsMismatchedProviderBeforeCredential(t *testing.T) {
	openStorage(t)
	seedConnections(t, wireRecord{ID: "conn-openai", Kind: connections.KindOpenAI, BaseURL: "http://127.0.0.1:1/v1", Model: "gpt-test-1", Default: true})
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("network call made for a mismatched provider")
		return nil, errors.New("unexpected network call")
	})}
	runner := NewRunner(connections.NewStore(), client)
	runner.credentialFor = func(string) (string, error) {
		t.Fatal("credential accessed for a mismatched provider")
		return "", nil
	}
	_, err := runner.Complete(t.Context(), SavedRequest{ConnectionID: "conn-openai", Provider: connections.ProviderAnthropic}, ResolutionScope{})
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("mismatched provider error = %v", err)
	}
}

func TestRunnerErrorsDoNotEchoConnectionMetadata(t *testing.T) {
	openStorage(t)
	const canary = "sk-label-canary-123456"
	seedConnections(t, wireRecord{ID: "conn-metadata", Kind: connections.KindOpenAI, Label: canary, BaseURL: "http://127.0.0.1:1/v1", Default: true})
	runner := NewRunner(connections.NewStore(), nil)
	runner.credentialFor = func(string) (string, error) {
		t.Fatal("credential accessed before model validation")
		return "", nil
	}
	_, err := runner.Complete(t.Context(), SavedRequest{ConnectionID: "conn-metadata"}, ResolutionScope{})
	if err == nil || !strings.Contains(err.Error(), "choose a model") {
		t.Fatalf("missing model error = %v", err)
	}
	if strings.Contains(err.Error(), canary) {
		t.Fatalf("error echoes connection metadata: %q", err)
	}
}

func TestLocalCompletionDoesNotNeedKeyring(t *testing.T) {
	openStorage(t)
	captured := make(chan capturedRequest, 1)
	server := httptest.NewServer(captureHandler(captured, []byte(openAIResponse)))
	defer server.Close()
	seedConnections(t, wireRecord{ID: "conn-local", Kind: connections.KindLocal, BaseURL: server.URL + "/v1", Model: "gpt-test-1", Default: true})
	runner := NewRunner(connections.NewStore(), server.Client())
	runner.credentialFor = func(string) (string, error) {
		t.Fatal("local completion accessed the credential accessor")
		return "", nil
	}
	_, err := runner.Complete(t.Context(), SavedRequest{
		ConnectionID: "conn-local",
		Messages:     []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "hi"}}}},
	}, ResolutionScope{})
	if err != nil {
		t.Fatalf("local completion: %v", err)
	}
	got := <-captured
	if got.header.Get("Authorization") != "" || got.header.Get("x-api-key") != "" {
		t.Fatalf("local completion sent credentials: %v", got.header)
	}
}

func TestCompletionRedactionCoversEveryStringField(t *testing.T) {
	const canary = "sk-result-canary-123456"
	completion := Completion{
		Blocks: []connections.Block{{
			MediaType: canary,
			Type:      canary,
			Text:      canary,
			ID:        canary,
			Name:      canary,
			Input:     canary,
			Signature: canary,
			Data:      canary,
		}},
		Text:         canary,
		Stop:         canary,
		RawStop:      canary,
		Model:        canary,
		ConnectionID: canary,
	}
	redacted := redactCompletion(completion, []string{canary})
	encoded, err := jsonutil.Marshal(redacted)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), canary) {
		t.Fatalf("completion JSON leaks canary: %s", encoded)
	}
}

func TestResolutionScopeNeverSerializesValues(t *testing.T) {
	const canary = "sk-scope-canary-123456"
	encoded, err := jsonutil.Marshal(ResolutionScope{
		Values:  map[string]string{"public": canary},
		Secrets: map[string]string{"token": canary},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), canary) || strings.Contains(string(encoded), "public") || strings.Contains(string(encoded), "token") {
		t.Fatalf("resolution scope serialized values: %s", encoded)
	}
}

func TestCompletionClientUsesCompletionTimeout(t *testing.T) {
	client := NewCompletionHTTPClient()
	if client.Timeout != maxTimeoutSec*time.Second {
		t.Fatalf("completion timeout = %s, want %s", client.Timeout, maxTimeoutSec*time.Second)
	}
	if client.Timeout == 20*time.Second {
		t.Fatal("completion client must not use the catalog timeout")
	}
}
