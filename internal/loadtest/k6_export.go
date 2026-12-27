package loadtest

import (
	"math"
	"slices"
	"strconv"
	"strings"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
)

// ValidatePlan returns all user-correctable problems in an adapted plan. In
// addition to the k6 package validator it checks resolved run targets, data errors,
// request timeouts and the http_reqs throughput thresholds produced from adOmnia
// gates. Target errors intentionally do not include resolved URLs, which may hold
// secret values.
func ValidatePlan(plan k6.Plan) []string {
	requests := make([]k6.LoadTestRequest, 0, len(plan.Requests))
	for id, request := range plan.Requests {
		requests = append(requests, k6.LoadTestRequest{ID: id, RequestType: request.Type})
	}
	slices.SortFunc(requests, func(a, b k6.LoadTestRequest) int { return strings.Compare(a.ID, b.ID) })

	// http_reqs is valid k6, but the smaller public validator intentionally
	// accepts only its three UI metrics. Validate that extension here rather than
	// weakening the shared validator or dropping the throughput gate.
	standard := plan
	standard.Test.Thresholds = nil
	extended := []k6.LoadThreshold{}
	for _, threshold := range plan.Test.Thresholds {
		if threshold.Metric == "http_reqs" {
			extended = append(extended, threshold)
			continue
		}
		standard.Test.Thresholds = append(standard.Test.Thresholds, threshold)
	}
	problems := k6.Validate(standard.Test, requests)
	problems = append(problems, validateK6ThroughputThresholds(plan.Test, extended)...)
	for id, request := range plan.Requests {
		if request.TimeoutMs < 0 {
			problems = append(problems, "Request "+id+": the request timeout cannot be negative.")
		}
	}
	if err := k6.ValidateTargets(plan); err != nil {
		problems = append(problems, err.Error())
	}
	if plan.DataError != "" {
		problems = append(problems, plan.DataError)
	}
	if err := validateK6Dataset(plan.Data); err != nil {
		problems = append(problems, err.Error())
	}
	return problems
}

func validateK6ThroughputThresholds(test k6.LoadTest, thresholds []k6.LoadThreshold) []string {
	steps := map[string]bool{}
	for _, scenario := range test.Scenarios {
		for _, step := range scenario.Steps {
			steps[step.ID] = true
		}
	}
	problems := []string{}
	for index, threshold := range thresholds {
		number := index + 1
		if threshold.Stat != "rate" {
			problems = append(problems, "Threshold "+strconv.Itoa(number)+": http_reqs supports only the rate stat.")
		}
		switch threshold.Op {
		case "<", "<=", ">", ">=":
		default:
			problems = append(problems, "Threshold "+strconv.Itoa(number)+": unknown comparison "+threshold.Op+".")
		}
		if threshold.Value < 0 || math.IsNaN(threshold.Value) || math.IsInf(threshold.Value, 0) {
			problems = append(problems, "Threshold "+strconv.Itoa(number)+": the limit is out of range.")
		}
		if threshold.Step != "" && !steps[threshold.Step] {
			problems = append(problems, "Threshold "+strconv.Itoa(number)+": applies to a step that is not in the flow.")
		}
	}
	return problems
}

func k6PlanForExport(plan k6.Plan) k6.Plan {
	plan.Variables = slices.Clone(plan.Variables)
	for index := range plan.Variables {
		if plan.Variables[index].Linked {
			plan.Variables[index].Value = ""
		}
	}
	requests := make(map[string]k6.Request, len(plan.Requests))
	for id, request := range plan.Requests {
		request.Variables = slices.Clone(request.Variables)
		for index := range request.Variables {
			if request.Variables[index].Linked {
				request.Variables[index].Value = ""
			}
		}
		requests[id] = request
	}
	plan.Requests = requests
	return plan
}

// ExportPlan validates and generates a k6 script entirely in memory. Validation
// failures use ExportResult.Error, matching the existing export JSON contract;
// no files, processes or network calls are created by this helper. Linked values are
// blanked only in the generation copy, leaving the caller's runtime plan unchanged.
func ExportPlan(plan k6.Plan, options k6.Options) k6.ExportResult {
	if problems := ValidatePlan(plan); len(problems) != 0 {
		return k6.ExportResult{Warnings: []k6.ExportWarning{}, Error: strings.Join(problems, "; ")}
	}
	result := k6.Generate(k6PlanForExport(plan), options)
	if result.Warnings == nil {
		result.Warnings = []k6.ExportWarning{}
	}
	return result
}

// ExportScenario adapts and exports one native scenario. The input is optional
// in PlanFromScenario; pass a zero FlowInput when the scenario is self-contained.
func ExportScenario(s Scenario, input FlowInput, options k6.Options) k6.ExportResult {
	plan, err := PlanFromScenario(s, input)
	if err != nil {
		return k6.ExportResult{Warnings: []k6.ExportWarning{}, Error: err.Error()}
	}
	return ExportPlan(plan, options)
}

// ExportFlow adapts and exports a native Flow Stress plan and its input.
func ExportFlow(p Plan, input FlowInput, options k6.Options) k6.ExportResult {
	plan, err := PlanFromFlow(p, input)
	if err != nil {
		return k6.ExportResult{Warnings: []k6.ExportWarning{}, Error: err.Error()}
	}
	return ExportPlan(plan, options)
}

// ValidateScenario adapts a native scenario and returns its validation problems.
// Adaptation failures are returned as one problem so a binding can use one error path.
func ValidateScenario(s Scenario, input FlowInput) []string {
	plan, err := PlanFromScenario(s, input)
	if err != nil {
		return []string{err.Error()}
	}
	return ValidatePlan(plan)
}

// ValidateFlow adapts a native Flow Stress plan and returns its validation
// problems. Adaptation failures are returned as one problem for binding callers.
func ValidateFlow(p Plan, input FlowInput) []string {
	plan, err := PlanFromFlow(p, input)
	if err != nil {
		return []string{err.Error()}
	}
	return ValidatePlan(plan)
}
