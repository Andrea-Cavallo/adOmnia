package requests

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

// seedStressRequest saves one saved AI request against the seeded default
// connection and returns it.
func seedStressRequest(t *testing.T, store *Store) SavedRequest {
	t.Helper()
	saved, err := store.Save(SavedRequest{
		Name:         "stress-greeting",
		ConnectionID: "conn-openai",
		Provider:     connections.ProviderOpenAI,
		Messages: []connections.Message{
			{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "Say hi"}}},
		},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if len(saved) != 1 {
		t.Fatalf("saved = %d, want 1", len(saved))
	}
	return saved[0]
}

func TestStressAggregatesLatencyAndUsage(t *testing.T) {
	openStorage(t)
	// A small per-call delay keeps the millisecond latencies measurable, like
	// a real provider round trip.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Millisecond)
		_, _ = w.Write([]byte(openAIResponse))
	}))
	defer server.Close()
	seedConnections(t, wireRecord{ID: "conn-openai", Kind: connections.KindOpenAI, BaseURL: server.URL + "/v1", Model: "gpt-test-1", Default: true})

	store := NewStore()
	saved := seedStressRequest(t, store)
	runner := newTestRunner(server.Client(), openAITestKey)

	var progresses []StressProgress
	result, err := runner.Stress(t.Context(), saved, ResolutionScope{}, StressConfig{Runs: 6, Concurrency: 2}, func(p StressProgress) {
		progresses = append(progresses, p)
	})
	if err != nil {
		t.Fatalf("stress: %v", err)
	}
	if result.State != StressStateDone {
		t.Errorf("state = %q, want done", result.State)
	}
	if result.Runs != 6 || result.Succeeded != 6 || result.Failed != 0 {
		t.Errorf("runs=%d succeeded=%d failed=%d, want 6/6/0", result.Runs, result.Succeeded, result.Failed)
	}
	if result.LatencyMs.Min > result.LatencyMs.P50 || result.LatencyMs.P50 > result.LatencyMs.P99 || result.LatencyMs.P99 > result.LatencyMs.Max {
		t.Errorf("latency percentiles out of order: %+v", result.LatencyMs)
	}
	if result.LatencyMs.Mean <= 0 {
		t.Errorf("mean latency = %d, want > 0", result.LatencyMs.Mean)
	}
	// openAIResponse reports prompt_tokens 10 and completion_tokens 5 per run.
	if result.Tokens.Input != 60 || result.Tokens.Output != 30 {
		t.Errorf("tokens = %+v, want input 60 output 30", result.Tokens)
	}
	if result.Tokens.HasCost {
		t.Errorf("cost reported but the fixture carries none: %+v", result.Tokens)
	}
	if len(result.Errors) != 0 {
		t.Errorf("errors = %v, want none", result.Errors)
	}
	if len(progresses) == 0 {
		t.Fatal("no progress callbacks")
	}
	last := progresses[len(progresses)-1]
	if last.State != StressStateDone || last.Completed != 6 || last.Succeeded != 6 {
		t.Errorf("last progress = %+v, want done 6/6", last)
	}
}

func TestStressGroupsFailures(t *testing.T) {
	openStorage(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1)%2 == 0 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"message":"boom"}}`))
			return
		}
		_, _ = w.Write([]byte(openAIResponse))
	}))
	defer server.Close()
	seedConnections(t, wireRecord{ID: "conn-openai", Kind: connections.KindOpenAI, BaseURL: server.URL + "/v1", Model: "gpt-test-1", Default: true})

	store := NewStore()
	saved := seedStressRequest(t, store)
	runner := newTestRunner(server.Client(), openAITestKey)

	result, err := runner.Stress(t.Context(), saved, ResolutionScope{}, StressConfig{Runs: 4, Concurrency: 1}, nil)
	if err != nil {
		t.Fatalf("stress: %v", err)
	}
	if result.State != StressStateDone {
		t.Errorf("state = %q, want done", result.State)
	}
	if result.Succeeded != 2 || result.Failed != 2 {
		t.Errorf("succeeded=%d failed=%d, want 2/2", result.Succeeded, result.Failed)
	}
	if len(result.Errors) != 1 || result.Errors[0].Count != 2 {
		t.Errorf("errors = %+v, want one group of 2", result.Errors)
	}
}

func TestStressValidatesConfig(t *testing.T) {
	runner := &Runner{}
	req := SavedRequest{Name: "x"}
	cases := []StressConfig{
		{Runs: 0, Concurrency: 1},
		{Runs: StressMaxRuns + 1, Concurrency: 1},
		{Runs: 4, Concurrency: 0},
		{Runs: 4, Concurrency: StressMaxConcurrency + 1},
		{Runs: 2, Concurrency: 3},
	}
	for _, cfg := range cases {
		if _, err := runner.Stress(t.Context(), req, ResolutionScope{}, cfg, nil); err == nil {
			t.Errorf("config %+v: want validation error", cfg)
		}
	}
}

func TestStressCancelledContextRunsNothing(t *testing.T) {
	openStorage(t)
	server := httptest.NewServer(captureHandler(make(chan capturedRequest, 8), []byte(openAIResponse)))
	defer server.Close()
	seedConnections(t, wireRecord{ID: "conn-openai", Kind: connections.KindOpenAI, BaseURL: server.URL + "/v1", Model: "gpt-test-1", Default: true})

	store := NewStore()
	saved := seedStressRequest(t, store)
	runner := newTestRunner(server.Client(), openAITestKey)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	result, err := runner.Stress(ctx, saved, ResolutionScope{}, StressConfig{Runs: 5, Concurrency: 2}, nil)
	if err != nil {
		t.Fatalf("stress: %v", err)
	}
	if result.State != StressStateCancelled {
		t.Errorf("state = %q, want cancelled", result.State)
	}
	if result.Runs != 0 {
		t.Errorf("runs = %d, want 0 on a pre-cancelled context", result.Runs)
	}
}

func TestStressCancellationStopsInflightRun(t *testing.T) {
	openStorage(t)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
			_, _ = w.Write([]byte(openAIResponse))
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer close(release)
	seedConnections(t, wireRecord{ID: "conn-openai", Kind: connections.KindOpenAI, BaseURL: server.URL + "/v1", Model: "gpt-test-1", Default: true})

	store := NewStore()
	saved := seedStressRequest(t, store)
	runner := newTestRunner(server.Client(), openAITestKey)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan StressResult, 1)
	go func() {
		result, err := runner.Stress(ctx, saved, ResolutionScope{}, StressConfig{Runs: 10, Concurrency: 2}, nil)
		if err != nil {
			t.Errorf("stress: %v", err)
		}
		done <- result
	}()
	// Let the workers reach the blocking handler, then cancel.
	time.Sleep(150 * time.Millisecond)
	cancel()
	select {
	case result := <-done:
		if result.State != StressStateCancelled {
			t.Errorf("state = %q, want cancelled", result.State)
		}
		if result.Runs >= 10 {
			t.Errorf("runs = %d, want fewer than planned after cancellation", result.Runs)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stress run did not stop after cancellation")
	}
}

func TestNearestRank(t *testing.T) {
	sorted := []int64{10, 20, 30, 40, 50}
	cases := []struct {
		percentile float64
		want       int64
	}{
		{0.50, 30},
		{0.90, 50},
		{0.95, 50},
		{0.99, 50},
		{0.01, 10},
	}
	for _, c := range cases {
		if got := nearestRank(sorted, c.percentile); got != c.want {
			t.Errorf("nearestRank(%v) = %d, want %d", c.percentile, got, c.want)
		}
	}
	if got := nearestRank(nil, 0.5); got != 0 {
		t.Errorf("nearestRank(nil) = %d, want 0", got)
	}
}
