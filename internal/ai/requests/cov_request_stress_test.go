package requests

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

func TestCovRequestStressValidatesContextAndRunner(t *testing.T) {
	cfg := StressConfig{Runs: 1, Concurrency: 1}
	if _, err := (&Runner{}).Stress(nilContext, SavedRequest{}, ResolutionScope{}, cfg, nil); err == nil || !strings.Contains(err.Error(), "stress context is required") {
		t.Fatalf("nil context error = %v", err)
	}
	var runner *Runner
	if _, err := runner.Stress(t.Context(), SavedRequest{}, ResolutionScope{}, cfg, nil); err == nil || !strings.Contains(err.Error(), "AI runner is required") {
		t.Fatalf("nil runner error = %v", err)
	}
}

func TestCovRequestAggregateStressHandlesBlankErrorsAndReportedCost(t *testing.T) {
	result := aggregateStress(StressStateDone, []stressSample{
		{latencyMs: 10, hasUsage: true, usage: connections.Usage{Input: 1, Output: 2, CacheRead: 3, Reasoning: 4, Cost: 1.25}},
		{latencyMs: 20, hasUsage: true, usage: connections.Usage{Input: 5, Output: 6, CacheRead: 7, Reasoning: 8, Cost: 2.75}},
		{latencyMs: 30},
		{err: errors.New(" \n")},
		{err: errors.New("boom")},
		{err: errors.New("boom")},
	}, 1500*time.Millisecond)

	if result.State != StressStateDone || result.Runs != 6 || result.Succeeded != 3 || result.Failed != 3 || result.DurationMs != 1500 {
		t.Errorf("aggregate counts = %+v", result)
	}
	wantLatency := LatencyStats{Min: 10, Max: 30, Mean: 20, P50: 20, P90: 30, P95: 30, P99: 30}
	if result.LatencyMs != wantLatency {
		t.Errorf("latency = %+v, want %+v", result.LatencyMs, wantLatency)
	}
	wantTokens := TokenTotals{Input: 6, Output: 8, CacheRead: 10, Reasoning: 12, Cost: 4, HasCost: true}
	if result.Tokens != wantTokens {
		t.Errorf("tokens = %+v, want %+v", result.Tokens, wantTokens)
	}
	if len(result.Errors) != 2 || result.Errors[0] != (StressError{Message: "boom", Count: 2}) || result.Errors[1] != (StressError{Message: "request failed", Count: 1}) {
		t.Errorf("errors = %+v, want sorted boom and blank-error groups", result.Errors)
	}
}
