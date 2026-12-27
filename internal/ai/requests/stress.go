package requests

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

// Stress run bounds: enough for a real latency profile of an AI endpoint
// without turning the desktop app into a denial-of-wallet tool.
const (
	StressMaxRuns        = 500
	StressMaxConcurrency = 16
)

// Stress run states reported through StressProgress and StressResult.
const (
	StressStateRunning   = "running"
	StressStateDone      = "done"
	StressStateCancelled = "cancelled"
	StressStateFailed    = "failed"
)

// StressConfig configures one stress run of a saved AI request.
type StressConfig struct {
	Runs        int `json:"runs"`
	Concurrency int `json:"concurrency"`
}

// LatencyStats aggregates the per-run latencies of a stress run in
// milliseconds. Percentiles use the nearest-rank method over the sorted
// samples of completed runs.
type LatencyStats struct {
	Min  int64 `json:"min"`
	Max  int64 `json:"max"`
	Mean int64 `json:"mean"`
	P50  int64 `json:"p50"`
	P90  int64 `json:"p90"`
	P95  int64 `json:"p95"`
	P99  int64 `json:"p99"`
}

// TokenTotals aggregates the provider-reported usage of the successful runs.
// Cost sums only what providers actually report; it is never estimated.
type TokenTotals struct {
	Input     int     `json:"input"`
	Output    int     `json:"output"`
	CacheRead int     `json:"cacheRead"`
	Reasoning int     `json:"reasoning"`
	Cost      float64 `json:"cost,omitempty"`
	HasCost   bool    `json:"hasCost"`
}

// StressError groups identical failure messages with their count.
type StressError struct {
	Message string `json:"message"`
	Count   int    `json:"count"`
}

// StressProgress is a snapshot of an in-flight or finished stress run.
type StressProgress struct {
	State     string `json:"state"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
	Succeeded int    `json:"succeeded"`
	Failed    int    `json:"failed"`
}

// StressResult is the final aggregate of one stress run.
type StressResult struct {
	State      string        `json:"state"`
	Runs       int           `json:"runs"`
	Succeeded  int           `json:"succeeded"`
	Failed     int           `json:"failed"`
	DurationMs int64         `json:"durationMs"`
	LatencyMs  LatencyStats  `json:"latencyMs"`
	Tokens     TokenTotals   `json:"tokens"`
	Errors     []StressError `json:"errors"`
}

// Validate rejects configs outside the supported bounds before any worker
// starts, so a bad plan never reports zero runs as if it had run.
func (c StressConfig) Validate() error {
	if c.Runs < 1 || c.Runs > StressMaxRuns {
		return fmt.Errorf("runs must be between 1 and %d", StressMaxRuns)
	}
	if c.Concurrency < 1 || c.Concurrency > StressMaxConcurrency {
		return fmt.Errorf("concurrency must be between 1 and %d", StressMaxConcurrency)
	}
	if c.Concurrency > c.Runs {
		return errors.New("concurrency cannot exceed runs")
	}
	return nil
}

// stressSample is one executed run.
type stressSample struct {
	latencyMs int64
	err       error
	usage     connections.Usage
	hasUsage  bool
}

// Stress executes a saved AI request Runs times with Concurrency parallel
// workers and aggregates latency, token usage and failures. Every execution
// goes through Complete, so connection resolution, template resolution and
// secret redaction are identical to a single run. Cancelling ctx stops the
// run and returns the partial aggregate with StressStateCancelled; preflight
// failures return an error instead of a result.
func (r *Runner) Stress(ctx context.Context, req SavedRequest, env ResolutionScope, cfg StressConfig, onProgress func(StressProgress)) (StressResult, error) {
	if ctx == nil {
		return StressResult{}, errors.New("stress context is required")
	}
	if err := cfg.Validate(); err != nil {
		return StressResult{}, err
	}
	if r == nil {
		return StressResult{}, errors.New("AI runner is required")
	}

	started := time.Now()
	samples := make([]stressSample, 0, cfg.Runs)
	var mu sync.Mutex
	completed := 0
	succeeded := 0

	progress := func() {
		if onProgress == nil {
			return
		}
		mu.Lock()
		snapshot := StressProgress{
			State:     StressStateRunning,
			Completed: completed,
			Total:     cfg.Runs,
			Succeeded: succeeded,
			Failed:    completed - succeeded,
		}
		mu.Unlock()
		onProgress(snapshot)
	}

	jobs := make(chan struct{})
	var workers sync.WaitGroup
	for i := 0; i < cfg.Concurrency; i++ {
		workers.Go(func() {
			for range jobs {
				if ctx.Err() != nil {
					continue
				}
				began := time.Now()
				completion, err := r.Complete(ctx, req, env)
				sample := stressSample{latencyMs: time.Since(began).Milliseconds(), err: err}
				if err == nil {
					sample.usage = completion.Usage
					sample.hasUsage = completion.HasUsage
				}
				mu.Lock()
				samples = append(samples, sample)
				completed++
				if err == nil {
					succeeded++
				}
				mu.Unlock()
				progress()
			}
		})
	}

sendLoop:
	for i := 0; i < cfg.Runs; i++ {
		select {
		case jobs <- struct{}{}:
		case <-ctx.Done():
			break sendLoop
		}
	}
	close(jobs)
	workers.Wait()

	state := StressStateDone
	if ctx.Err() != nil {
		state = StressStateCancelled
	}
	result := aggregateStress(state, samples, time.Since(started))
	if onProgress != nil {
		onProgress(StressProgress{
			State:     state,
			Completed: result.Runs,
			Total:     cfg.Runs,
			Succeeded: result.Succeeded,
			Failed:    result.Failed,
		})
	}
	return result, nil
}

// aggregateStress builds the final aggregate from the executed samples.
func aggregateStress(state string, samples []stressSample, elapsed time.Duration) StressResult {
	result := StressResult{
		State:      state,
		Runs:       len(samples),
		DurationMs: elapsed.Milliseconds(),
		Errors:     []StressError{},
	}
	latencies := make([]int64, 0, len(samples))
	errorCounts := map[string]int{}
	for _, sample := range samples {
		if sample.err != nil {
			result.Failed++
			message := strings.TrimSpace(sample.err.Error())
			if message == "" {
				message = "request failed"
			}
			errorCounts[message]++
			continue
		}
		result.Succeeded++
		latencies = append(latencies, sample.latencyMs)
		if sample.hasUsage {
			result.Tokens.Input += sample.usage.Input
			result.Tokens.Output += sample.usage.Output
			result.Tokens.CacheRead += sample.usage.CacheRead
			result.Tokens.Reasoning += sample.usage.Reasoning
			if sample.usage.Cost != 0 {
				result.Tokens.Cost += sample.usage.Cost
				result.Tokens.HasCost = true
			}
		}
	}
	if len(latencies) > 0 {
		slices.Sort(latencies)
		var total int64
		for _, latency := range latencies {
			total += latency
		}
		result.LatencyMs = LatencyStats{
			Min:  latencies[0],
			Max:  latencies[len(latencies)-1],
			Mean: total / int64(len(latencies)),
			P50:  nearestRank(latencies, 0.50),
			P90:  nearestRank(latencies, 0.90),
			P95:  nearestRank(latencies, 0.95),
			P99:  nearestRank(latencies, 0.99),
		}
	}
	messages := make([]string, 0, len(errorCounts))
	for message := range errorCounts {
		messages = append(messages, message)
	}
	sort.Strings(messages)
	for _, message := range messages {
		result.Errors = append(result.Errors, StressError{Message: message, Count: errorCounts[message]})
	}
	return result
}

// nearestRank returns the nearest-rank percentile of sorted samples.
func nearestRank(sorted []int64, percentile float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := min(max(int(float64(len(sorted))*percentile+0.5), 1), len(sorted))
	return sorted[rank-1]
}
