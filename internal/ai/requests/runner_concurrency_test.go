package requests

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

func TestRunnerKeepsConcurrentCompletionsIndependent(t *testing.T) {
	openStorage(t)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(openAIResponse))
	}))
	defer server.Close()
	seedConnections(t, wireRecord{ID: "conn-concurrent", Kind: connections.KindOpenAI, BaseURL: server.URL + "/v1", Model: "gpt-test-1", Default: true})

	runner := NewRunner(connections.NewStore(), server.Client())
	var credentialCalls atomic.Int32
	runner.credentialFor = func(string) (string, error) {
		credentialCalls.Add(1)
		return openAITestKey, nil
	}
	request := SavedRequest{
		ConnectionID: "conn-concurrent",
		Messages:     []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "hello"}}}},
	}
	const callers = 12
	errors := make([]error, callers)
	var wait sync.WaitGroup
	for i := range callers {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			completion, err := runner.Complete(t.Context(), request, ResolutionScope{})
			if err == nil && completion.Text != "Hello World" {
				t.Errorf("completion text = %q", completion.Text)
			}
			errors[index] = err
		}(i)
	}
	wait.Wait()
	for i, err := range errors {
		if err != nil {
			t.Errorf("completion %d: %v", i, err)
		}
	}
	if got := hits.Load(); got != callers {
		t.Fatalf("provider hits = %d, want %d", got, callers)
	}
	if got := credentialCalls.Load(); got != callers {
		t.Fatalf("credential calls = %d, want %d", got, callers)
	}
}
