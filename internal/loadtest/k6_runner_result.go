package loadtest

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
)

func mapK6NativeResult(details k6.LoadRunResult, scenario Scenario, plan k6.Plan) (Result, error) {
	totals := details.Totals
	requests, err := k6NativeCount(totals.Requests)
	if err != nil {
		return Result{}, fmt.Errorf("invalid k6 request count: %w", err)
	}
	failed, err := k6NativeCount(totals.FailedCount)
	if err != nil {
		return Result{}, fmt.Errorf("invalid k6 failed count: %w", err)
	}
	if failed > requests {
		return Result{}, errors.New("invalid k6 summary: failed requests exceed total requests")
	}
	iterations, err := k6NativeCount(totals.Iterations)
	if err != nil {
		return Result{}, fmt.Errorf("invalid k6 iteration count: %w", err)
	}
	if totals.MaxVUs < 0 || details.FinishedAt < details.StartedAt {
		return Result{}, errors.New("invalid k6 summary: negative VUs or run duration")
	}
	if err := validateK6Totals(totals); err != nil {
		return Result{}, err
	}
	gateFailures, abortReason := k6GateFailures(details.Thresholds, plan.Test.Thresholds)
	durationMs := float64(details.FinishedAt - details.StartedAt)
	result := Result{
		Name: details.LoadTestName, Executor: scenario.Workload.Executor,
		StartedAt: time.UnixMilli(details.StartedAt).UTC().Format(time.RFC3339Nano),
		EndedAt:   time.UnixMilli(details.FinishedAt).UTC().Format(time.RFC3339Nano),
		Aborted:   details.Status == "stopped" || abortReason != "", AbortReason: abortReason,
		Manifest: newManifest(scenario), TotalRequests: requests, Successful: requests - failed, Failed: failed,
		Iterations: iterations, MaxVUs: totals.MaxVUs, TotalTimeMs: durationMs, MeasuredTimeMs: durationMs,
		AvgMs: totals.Avg, MaxMs: totals.Max, P50Ms: totals.Med, P95Ms: totals.P95, P99Ms: totals.P99,
		Throughput: totals.RPS, ErrorRate: totals.FailedRate * 100,
		StatusCodes: map[int]int{}, GateFailures: gateFailures,
	}
	steps, err := k6NativeSteps(details.Steps, plan)
	if err != nil {
		return Result{}, err
	}
	result.Steps = steps
	// k6 summaries do not expose native timelines, status codes, APDEX samples or dropped arrivals.
	return result, nil
}

func k6NativeCount(value int64) (int, error) {
	maximum := int64(^uint(0) >> 1)
	if value < 0 || value > maximum {
		return 0, errors.New("count is outside the native integer range")
	}
	return int(value), nil
}

func validateK6Totals(totals k6.LoadRunTotals) error {
	metrics := []struct {
		name  string
		value float64
	}{
		{"rate", totals.RPS}, {"average", totals.Avg}, {"median", totals.Med},
		{"p95", totals.P95}, {"p99", totals.P99}, {"maximum", totals.Max},
	}
	for _, metric := range metrics {
		if metric.value < 0 || math.IsNaN(metric.value) || math.IsInf(metric.value, 0) {
			return fmt.Errorf("invalid k6 summary: %s is outside the supported range", metric.name)
		}
	}
	if totals.FailedRate < 0 || totals.FailedRate > 1 || math.IsNaN(totals.FailedRate) || math.IsInf(totals.FailedRate, 0) {
		return errors.New("invalid k6 summary: failed rate is outside the supported range")
	}
	return nil
}

func k6NativeSteps(steps []k6.LoadRunStep, plan k6.Plan) ([]StepResult, error) {
	out := make([]StepResult, 0, len(steps))
	for _, step := range steps {
		count, err := k6NativeCount(step.Requests)
		if err != nil {
			return nil, fmt.Errorf("invalid k6 step request count: %w", err)
		}
		// Summary counts are float64 values, so larger ratios cannot be mapped exactly.
		if count > 1<<53 {
			return nil, fmt.Errorf("invalid k6 step %q request count exceeds exact failed-ratio mapping", step.StepID)
		}
		if step.FailedRate < 0 || step.FailedRate > 1 || math.IsNaN(step.FailedRate) || math.IsInf(step.FailedRate, 0) {
			return nil, fmt.Errorf("invalid k6 step %q failed rate", step.StepID)
		}
		for _, value := range []float64{step.Med, step.P95, step.P99} {
			if value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
				return nil, fmt.Errorf("invalid k6 step %q latency", step.StepID)
			}
		}
		errorsCount := int(math.Round(step.FailedRate * float64(count)))
		out = append(out, StepResult{
			ID: step.StepID, Step: k6NativeStepName(step, plan), Count: count, Errors: errorsCount,
			ErrorPct: step.FailedRate * 100, P50Ms: step.Med, P95Ms: step.P95, P99Ms: step.P99,
			StatusCodes: map[string]int{},
		})
	}
	return out, nil
}

func k6NativeStepName(step k6.LoadRunStep, plan k6.Plan) string {
	for _, scenario := range plan.Test.Scenarios {
		for _, candidate := range scenario.Steps {
			if candidate.ID != step.StepID {
				continue
			}
			if candidate.Name != "" {
				return candidate.Name
			}
			if request := plan.Requests[candidate.RequestID]; request.Name != "" {
				return request.Name
			}
		}
	}
	return step.Tag
}

func k6GateFailures(observed []k6.LoadRunThreshold, configured []k6.LoadThreshold) ([]string, string) {
	abortOnFail := map[string]bool{}
	for _, threshold := range configured {
		key := threshold.Metric + "\x00" + threshold.Step + "\x00" + k6.ThresholdExpression(threshold)
		abortOnFail[key] = threshold.AbortOnFail
	}
	var failures []string
	abortReason := ""
	for _, threshold := range observed {
		if threshold.Ok {
			continue
		}
		metric := threshold.Metric
		if threshold.StepID != "" {
			metric += "{step:" + threshold.StepID + "}"
		}
		failure := metric + " " + threshold.Expression
		if threshold.HasActual {
			failure += " (actual " + strconv.FormatFloat(threshold.Actual, 'f', -1, 64) + ")"
		}
		failures = append(failures, failure)
		key := threshold.Metric + "\x00" + threshold.StepID + "\x00" + threshold.Expression
		if abortReason == "" && abortOnFail[key] {
			abortReason = failure
		}
	}
	return failures, abortReason
}
