package k6

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ExitThresholdsFailed is the exit code k6 returns when a threshold fails.
const ExitThresholdsFailed = 99

var (
	progressLine  = regexp.MustCompile(`running \(([^)]*)\), (\d+)/(\d+) VUs, (\d+) complete and (\d+) interrupted iterations`)
	dashboardLine = regexp.MustCompile(`web dashboard: (https?://\S+)`)
)

// ParseProgress parses one k6 console progress line. Invalid and overflowing numbers are
// rejected rather than being reported as zero-valued progress.
func ParseProgress(line string) (LoadRunProgress, bool) {
	match := progressLine.FindStringSubmatch(line)
	if match == nil {
		return LoadRunProgress{}, false
	}
	elapsed, err := time.ParseDuration(strings.TrimSpace(match[1]))
	if err != nil {
		return LoadRunProgress{}, false
	}
	vus, err := strconv.Atoi(match[2])
	if err != nil {
		return LoadRunProgress{}, false
	}
	maxVUs, err := strconv.Atoi(match[3])
	if err != nil {
		return LoadRunProgress{}, false
	}
	complete, err := strconv.ParseInt(match[4], 10, 64)
	if err != nil {
		return LoadRunProgress{}, false
	}
	interrupted, err := strconv.ParseInt(match[5], 10, 64)
	if err != nil {
		return LoadRunProgress{}, false
	}
	return LoadRunProgress{
		ElapsedMs:   elapsed.Milliseconds(),
		VUs:         vus,
		MaxVUs:      maxVUs,
		Iterations:  complete,
		Interrupted: interrupted,
	}, true
}

// ParseDashboardURL extracts an HTTP(S) k6 web-dashboard URL from a console line.
func ParseDashboardURL(line string) string {
	if match := dashboardLine.FindStringSubmatch(line); match != nil {
		return match[1]
	}
	return ""
}

type summaryMetric map[string]jsontext.Value

func (m summaryMetric) number(key string) (float64, bool) {
	raw, ok := m[key]
	if !ok {
		return 0, false
	}
	var value float64
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return 0, false
	}
	return value, true
}

func (m summaryMetric) value(key string) float64 {
	value, _ := m.number(key)
	return value
}

func (m summaryMetric) count(key string) int64 {
	return int64(m.value(key))
}

func (m summaryMetric) failedThreshold(expression string) (bool, bool) {
	raw, ok := m["thresholds"]
	if !ok {
		return false, false
	}
	var thresholds map[string]bool
	if err := json.Unmarshal([]byte(raw), &thresholds); err != nil {
		return false, false
	}
	failed, ok := thresholds[expression]
	return failed, ok
}

// ApplySummary applies a k6 summary-export document to result. Existing interrupted-iteration
// progress is preserved because it is not present in the summary document.
func ApplySummary(result *LoadRunResult, data []byte, test LoadTest, steps []ExportStep) error {
	if result == nil {
		return errors.New("k6 summary: nil result")
	}
	var summary struct {
		Metrics map[string]summaryMetric `json:"metrics"`
	}
	if err := json.Unmarshal(data, &summary); err != nil {
		return fmt.Errorf("k6 summary: %w", err)
	}
	metric := func(name string) summaryMetric {
		if found, ok := summary.Metrics[name]; ok {
			return found
		}
		return summaryMetric{}
	}
	duration := metric("http_req_duration")
	failed := metric("http_req_failed")
	checks := metric("checks")
	result.Totals = LoadRunTotals{
		Requests:     metric("http_reqs").count("count"),
		RPS:          metric("http_reqs").value("rate"),
		Avg:          duration.value("avg"),
		Med:          duration.value("med"),
		P95:          duration.value("p(95)"),
		P99:          duration.value("p(99)"),
		Max:          duration.value("max"),
		FailedRate:   failed.value("value"),
		FailedCount:  failed.count("passes"),
		ChecksPassed: checks.count("passes"),
		ChecksFailed: checks.count("fails"),
		Iterations:   metric("iterations").count("count"),
		Interrupted:  result.Totals.Interrupted,
		MaxVUs:       int(metric("vus_max").value("max")),
	}
	tags := applySummarySteps(result, metric, steps)
	applySummaryThresholds(result, metric, tags, test.Thresholds)
	return nil
}

func applySummarySteps(result *LoadRunResult, metric func(string) summaryMetric, steps []ExportStep) map[string]string {
	tags := make(map[string]string, len(steps))
	result.Steps = make([]LoadRunStep, 0, len(steps))
	for _, step := range steps {
		tags[step.StepID] = step.Tag
		stepDuration := metric("http_req_duration{step:" + step.Tag + "}")
		stepChecks := metric("checks{step:" + step.Tag + "}")
		result.Steps = append(result.Steps, LoadRunStep{
			StepID:       step.StepID,
			Tag:          step.Tag,
			Requests:     metric("http_reqs{step:" + step.Tag + "}").count("count"),
			Med:          stepDuration.value("med"),
			P95:          stepDuration.value("p(95)"),
			P99:          stepDuration.value("p(99)"),
			FailedRate:   metric("http_req_failed{step:" + step.Tag + "}").value("value"),
			ChecksRate:   stepChecks.value("value"),
			ChecksPassed: stepChecks.count("passes"),
			ChecksFailed: stepChecks.count("fails"),
		})
	}
	return tags
}

func applySummaryThresholds(result *LoadRunResult, metric func(string) summaryMetric, tags map[string]string, thresholds []LoadThreshold) {
	result.Thresholds = make([]LoadRunThreshold, 0, len(thresholds))
	for _, threshold := range thresholds {
		tag := ""
		if threshold.Step != "" {
			tag = tags[threshold.Step]
			if tag == "" {
				continue
			}
		}
		source := metric(ThresholdKey(threshold, tag))
		expression := ThresholdExpression(threshold)
		failedThreshold, known := source.failedThreshold(expression)
		statKey := threshold.Stat
		if statKey == "rate" {
			statKey = "value"
		}
		actual, hasActual := source.number(statKey)
		result.Thresholds = append(result.Thresholds, LoadRunThreshold{
			Metric:     threshold.Metric,
			StepID:     threshold.Step,
			Expression: expression,
			Ok:         known && !failedThreshold,
			Actual:     actual,
			HasActual:  hasActual,
		})
	}
}

// RunStatus maps a process result to the stable runner-facing status string.
func RunStatus(exitCode int, stopped bool, runErr error) string {
	switch {
	case runErr != nil:
		return "error"
	case exitCode == 0:
		return "passed"
	case exitCode == ExitThresholdsFailed:
		return "failed"
	case stopped:
		return "stopped"
	default:
		return "error"
	}
}

// PlannedDurationMs returns the first flow's configured duration, summing stages when present.
func PlannedDurationMs(test LoadTest) int64 {
	if len(test.Scenarios) == 0 {
		return 0
	}
	executor := test.Scenarios[0].Executor
	if len(executor.Stages) > 0 {
		var total int64
		for _, stage := range executor.Stages {
			total += int64(stage.DurationMs)
		}
		return total
	}
	return int64(executor.DurationMs)
}
