package loadtest

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
)

const k6DefaultTimeoutMs = 30000

// PlanFromScenario adapts an adOmnia scenario to the storage-independent k6 plan.
// The optional input supplies variables, dataset rows and transport settings for a
// single-request scenario. Flow scenarios already carry those values in Scenario.Flow;
// a supplied input overrides their non-nil fields. Iteration-limited, probe, warm-up,
// APDEX and other workloads that k6.Plan cannot represent are rejected explicitly.
//
// FlowInput.Vars has no secret metadata. Its values are therefore marked secret and
// externalized by default; linked references remain external even with InlineSecrets.
// Dataset rows must be non-secret: k6.Plan has no per-cell secret channel, so linked
// dataset references are rejected instead of being written into JavaScript.
func PlanFromScenario(s Scenario, inputs ...FlowInput) (k6.Plan, error) {
	if len(inputs) > 1 {
		return k6.Plan{}, errors.New("k6 adaptation accepts at most one flow input")
	}
	targets := 0
	for _, set := range []bool{s.Request != nil, s.Flow != nil, s.Grpc != nil} {
		if set {
			targets++
		}
	}
	if targets != 1 {
		return k6.Plan{}, errors.New("k6 adaptation needs exactly one request, flow or gRPC target")
	}
	if s.Grpc != nil {
		return k6.Plan{}, errors.New("gRPC targets are not supported by the k6 HTTP adapter")
	}
	var input FlowInput
	if len(inputs) == 1 {
		input = inputs[0]
	}
	if s.Request != nil {
		builder, err := newK6Adapter(input, "shared")
		if err != nil {
			return k6.Plan{}, err
		}
		return builder.requestScenario(s)
	}
	flowInput := FlowInput{Vars: s.Flow.Vars, Dataset: s.Flow.Dataset, Transport: s.Flow.Transport}
	if len(inputs) == 1 {
		flowInput = mergeK6FlowInput(flowInput, input)
	}
	builder, err := newK6Adapter(flowInput, s.Flow.DatasetMode)
	if err != nil {
		return k6.Plan{}, err
	}
	return builder.flowScenario(s)
}

// PlanFromFlow adapts a versioned adOmnia Flow Stress plan and its runtime input to
// k6.Plan. It uses Plan.Scenario first so format, graph and native workload validation
// stay identical to the Go engine. Only a reachable, linear HTTP flow can be represented
// by k6's ordered steps; branching and other unsupported semantics return an error.
func PlanFromFlow(p Plan, input FlowInput) (k6.Plan, error) {
	scenario, err := p.Scenario(input)
	if err != nil {
		return k6.Plan{}, fmt.Errorf("adapt stress plan: %w", err)
	}
	return PlanFromScenario(scenario)
}

func mergeK6FlowInput(base, override FlowInput) FlowInput {
	if override.Vars != nil {
		base.Vars = override.Vars
	}
	if override.Dataset != nil {
		base.Dataset = override.Dataset
	}
	if override.Transport != nil {
		base.Transport = override.Transport
	}
	return base
}

type k6Adapter struct {
	plan      k6.Plan
	variables map[string]int
	// secretNames maps each distinct secret to its generated variable name.
	secretNames map[secretNameKey]string
	transport   *Transport
	insecure    bool
}

func newK6Adapter(input FlowInput, datasetMode string) (*k6Adapter, error) {
	b := &k6Adapter{
		plan: k6.Plan{
			Requests: map[string]k6.Request{},
			Data:     cloneK6Data(input.Dataset),
		},
		variables:   map[string]int{},
		secretNames: map[secretNameKey]string{},
		transport:   input.Transport,
		insecure:    input.Transport != nil && input.Transport.SkipTLSVerify,
	}
	if err := validateK6Dataset(input.Dataset); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(input.Vars))
	for name := range input.Vars {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		value := input.Vars[name]
		b.setVariable(k6.Variable{Name: name, Value: value, Secret: true, Linked: isK6LinkedValue(value)})
	}
	if len(input.Dataset) > 0 {
		mode := "per-iteration"
		switch datasetMode {
		case "per-vu":
			mode = "per-vu"
		case "random":
			mode = "random"
		case "", "shared", "per-iteration":
		default:
			return nil, fmt.Errorf("unknown dataset mode %q", datasetMode)
		}
		b.plan.Test.Data = &k6.LoadDataSource{Path: "data.json", Mode: mode}
	}
	return b, nil
}

func cloneK6Data(rows []map[string]string) []map[string]string {
	if rows == nil {
		return nil
	}
	out := make([]map[string]string, len(rows))
	for i, row := range rows {
		out[i] = make(map[string]string, len(row))
		maps.Copy(out[i], row)
	}
	return out
}

func (b *k6Adapter) setVariable(variable k6.Variable) {
	name := strings.TrimSpace(variable.Name)
	if name == "" {
		return
	}
	variable.Name = name
	if index, ok := b.variables[name]; ok {
		b.plan.Variables[index] = variable
		return
	}
	b.variables[name] = len(b.plan.Variables)
	b.plan.Variables = append(b.plan.Variables, variable)
}

func (b *k6Adapter) requestScenario(s Scenario) (k6.Plan, error) {
	request := *s.Request
	if b.transport != nil {
		request.SkipTLSVerify = request.SkipTLSVerify || b.transport.SkipTLSVerify
		if request.ClientCertPEM == "" {
			request.ClientCertPEM = b.transport.ClientCertPEM
			request.ClientCertPassphrase = b.transport.ClientCertPassphrase
		}
		if len(request.HostsMap) == 0 {
			request.HostsMap = b.transport.HostsMap
		}
	}
	id := strings.TrimSpace(request.ID)
	if id == "" {
		id = "request"
	}
	mapped, err := b.mapExecRequest(request, id)
	if err != nil {
		return k6.Plan{}, err
	}
	b.plan.Requests[id] = mapped
	name := strings.TrimSpace(s.Name)
	if name == "" {
		name = strings.TrimSpace(mapped.Method + " " + mapped.URL)
	}
	steps := []k6.LoadStep{{ID: "request", RequestID: id, Name: name}}
	return b.finish(name, "adomnia-request", s.Workload, s.Gates, steps)
}

func (b *k6Adapter) flowScenario(s Scenario) (k6.Plan, error) {
	steps, err := b.mapFlow(s.Flow)
	if err != nil {
		return k6.Plan{}, err
	}
	name := strings.TrimSpace(s.Name)
	if name == "" {
		name = "adOmnia flow"
	}
	return b.finish(name, "adomnia-flow", s.Workload, s.Gates, steps)
}

func (b *k6Adapter) finish(name, id string, workload Workload, gates *Gates, steps []k6.LoadStep) (k6.Plan, error) {
	if len(steps) == 0 {
		return k6.Plan{}, errors.New("k6 export needs at least one HTTP request step")
	}
	executor, err := k6Executor(workload)
	if err != nil {
		return k6.Plan{}, err
	}
	if err := applyK6ThinkTime(steps, workload); err != nil {
		return k6.Plan{}, err
	}
	thresholds, err := k6Thresholds(gates)
	if err != nil {
		return k6.Plan{}, err
	}
	if strings.TrimSpace(name) == "" {
		name = "adOmnia load test"
	}
	b.plan.Test.ID = id
	b.plan.Test.Name = name
	b.plan.Test.Scenarios = []k6.LoadScenario{{ID: "main", Name: name, Executor: executor, Steps: steps}}
	b.plan.Test.Thresholds = thresholds
	b.plan.Test.Settings.Insecure = b.insecure
	return b.plan, nil
}

func k6Executor(w Workload) (k6.LoadExecutor, error) {
	if w.Seed != 0 {
		return k6.LoadExecutor{}, errors.New("a fixed random seed has no k6.Plan representation")
	}
	if w.WarmupIterations != 0 || w.WarmupS != 0 {
		return k6.LoadExecutor{}, errors.New("warm-up exclusion has no k6.Plan representation")
	}
	if w.ThinkTimeMs < 0 || w.ThinkTimeMs > maxThinkTimeMs || w.ThinkTimeMaxMs < 0 || w.ThinkTimeMaxMs > maxThinkTimeMs || w.ThinkTimeMaxMs != 0 && w.ThinkTimeMaxMs < w.ThinkTimeMs {
		return k6.LoadExecutor{}, errors.New("think time is outside the adOmnia supported range")
	}
	switch w.Executor {
	case ExecutorVUs:
		return k6VUsExecutor(w)
	case ExecutorArrivalRate:
		return k6ArrivalExecutor(w)
	case ExecutorProbe:
		return k6.LoadExecutor{}, errors.New("probe workloads need an iteration count, which k6.Plan cannot represent")
	default:
		return k6.LoadExecutor{}, fmt.Errorf("unknown workload executor %q", w.Executor)
	}
}

func k6VUsExecutor(w Workload) (k6.LoadExecutor, error) {
	if w.Iterations != 0 {
		return k6.LoadExecutor{}, errors.New("iteration-limited VU workloads have no k6.Plan representation")
	}
	if len(w.Stages) == 0 {
		if w.VUs < 1 || w.VUs > MaxVUs {
			return k6.LoadExecutor{}, fmt.Errorf("virtual users must be between 1 and %d", MaxVUs)
		}
		duration, err := k6DurationMilliseconds(w.DurationS)
		if err != nil || duration <= 0 {
			return k6.LoadExecutor{}, errors.New("a constant VU workload needs a positive duration")
		}
		return k6.LoadExecutor{Type: "constant-vus", VUs: w.VUs, DurationMs: duration}, nil
	}
	stages, err := k6VUSstages(w.Stages)
	if err != nil {
		return k6.LoadExecutor{}, err
	}
	return k6.LoadExecutor{Type: "ramping-vus", Stages: stages}, nil
}

func k6VUSstages(input []Stage) ([]k6.LoadStage, error) {
	out := make([]k6.LoadStage, 0, len(input))
	total := 0.0
	for i, stage := range input {
		if err := checkK6Stage(stage.DurationS, stage.RampS, stage.Unmeasured); err != nil {
			return nil, fmt.Errorf("stage %d: %w", i+1, err)
		}
		if stage.TargetVUs < 0 || stage.TargetVUs > MaxVUs {
			return nil, fmt.Errorf("stage %d: target VUs must be between 0 and %d", i+1, MaxVUs)
		}
		duration, err := k6DurationMilliseconds(stage.DurationS)
		if err != nil || duration <= 0 {
			return nil, fmt.Errorf("stage %d: duration must be positive", i+1)
		}
		total += stage.DurationS
		out = append(out, k6.LoadStage{DurationMs: duration, Target: stage.TargetVUs})
	}
	if len(out) == 0 || total > MaxDurationS {
		return nil, errors.New("stages need a positive total duration within the adOmnia limit")
	}
	return out, nil
}

func k6ArrivalExecutor(w Workload) (k6.LoadExecutor, error) {
	if w.MaxVUs < 1 || w.MaxVUs > MaxVUs {
		return k6.LoadExecutor{}, fmt.Errorf("the VU pool must be between 1 and %d", MaxVUs)
	}
	rates := []float64{w.RPS}
	if len(w.Stages) > 0 {
		rates = rates[:0]
		for _, stage := range w.Stages {
			rates = append(rates, stage.TargetRPS)
		}
	}
	timeUnit, err := k6RateTimeUnit(rates)
	if err != nil {
		return k6.LoadExecutor{}, err
	}
	executor := k6.LoadExecutor{TimeUnitMs: timeUnit, PreAllocatedVUs: 1, MaxVUs: w.MaxVUs}
	if len(w.Stages) == 0 {
		if w.RPS <= 0 {
			return k6.LoadExecutor{}, errors.New("a constant arrival workload needs a positive rate")
		}
		duration, durationErr := k6DurationMilliseconds(w.DurationS)
		if durationErr != nil || duration <= 0 {
			return k6.LoadExecutor{}, errors.New("a constant arrival workload needs a positive duration")
		}
		executor.Type = "constant-arrival-rate"
		executor.Rate = k6ScaledRate(w.RPS, timeUnit)
		executor.DurationMs = duration
		return executor, nil
	}
	stages := make([]k6.LoadStage, 0, len(w.Stages))
	total, peak := 0.0, 0.0
	for i, stage := range w.Stages {
		if err := checkK6Stage(stage.DurationS, stage.RampS, stage.Unmeasured); err != nil {
			return k6.LoadExecutor{}, fmt.Errorf("stage %d: %w", i+1, err)
		}
		duration, durationErr := k6DurationMilliseconds(stage.DurationS)
		if durationErr != nil || duration <= 0 {
			return k6.LoadExecutor{}, fmt.Errorf("stage %d: duration must be positive", i+1)
		}
		total += stage.DurationS
		peak = max(peak, stage.TargetRPS)
		stages = append(stages, k6.LoadStage{DurationMs: duration, Target: k6ScaledRate(stage.TargetRPS, timeUnit)})
	}
	if total > MaxDurationS || peak <= 0 {
		return k6.LoadExecutor{}, errors.New("arrival stages need a positive rate and a bounded total duration")
	}
	executor.Type = "ramping-arrival-rate"
	executor.Stages = stages
	return executor, nil
}

func checkK6Stage(duration float64, ramp *float64, unmeasured bool) error {
	if unmeasured {
		return errors.New("unmeasured stages have no k6.Plan representation")
	}
	if duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		return errors.New("duration must be positive")
	}
	if ramp != nil && (*ramp < 0 || *ramp > duration) {
		return errors.New("the ramp must fit inside the stage")
	}
	if ramp != nil && *ramp != duration {
		return errors.New("only a ramp spanning the whole stage maps to k6")
	}
	return nil
}

func k6DurationMilliseconds(seconds float64) (int, error) {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 || seconds > MaxDurationS {
		return 0, errors.New("duration is outside the supported range")
	}
	return int(math.Round(seconds * 1000)), nil
}

func k6RateTimeUnit(rates []float64) (int, error) {
	if len(rates) == 0 {
		return 0, errors.New("an arrival workload needs a rate")
	}
	for _, rate := range rates {
		if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 || rate > MaxRPS {
			return 0, errors.New("arrival rate is outside the supported range")
		}
	}
	// k6 stores an integer rate and a time unit. Scaling by a small denominator
	// preserves fractional rates such as 2.5 req/s as 5 iterations per 2 s.
	for denominator := 1; denominator <= 1000; denominator++ {
		matches := true
		for _, rate := range rates {
			scaled := rate * float64(denominator)
			rounded := math.Round(scaled)
			if math.Abs(scaled-rounded) > 1e-7 || rate > 0 && rounded < 1 {
				matches = false
				break
			}
		}
		if matches {
			return denominator * 1000, nil
		}
	}
	return 0, errors.New("arrival rate cannot be represented exactly by k6 integer rates")
}

func k6ScaledRate(rate float64, timeUnitMs int) int {
	return int(math.Round(rate * float64(timeUnitMs) / 1000))
}

func applyK6ThinkTime(steps []k6.LoadStep, w Workload) error {
	if len(steps) == 0 || w.ThinkTimeMs == 0 && w.ThinkTimeMaxMs == 0 {
		return nil
	}
	jitter := 0
	if w.ThinkTimeMaxMs > 0 {
		jitter = w.ThinkTimeMaxMs - w.ThinkTimeMs
	}
	if jitter < 0 {
		return errors.New("think-time jitter cannot be negative")
	}
	// adOmnia waits between flow iterations, not between graph nodes. Putting the
	// wait on the final step preserves that boundary for a linear flow.
	steps[len(steps)-1].ThinkTimeMs = w.ThinkTimeMs
	steps[len(steps)-1].ThinkJitterMs = jitter
	return nil
}

func k6Thresholds(gates *Gates) ([]k6.LoadThreshold, error) {
	if gates == nil {
		return nil, nil
	}
	if gates.MinApdex != 0 {
		return nil, errors.New("APDEX gates have no k6.Plan representation")
	}
	if gates.ApdexTMs < 0 || math.IsNaN(gates.ApdexTMs) || math.IsInf(gates.ApdexTMs, 0) {
		return nil, errors.New("APDEX T is outside the supported range")
	}
	// Native gates fail above a maximum or below a minimum, so inclusive
	// operators preserve the boundary behavior in k6.
	out := []k6.LoadThreshold{}
	if gates.MaxP95Ms != 0 {
		if gates.MaxP95Ms < 0 || math.IsNaN(gates.MaxP95Ms) || math.IsInf(gates.MaxP95Ms, 0) {
			return nil, errors.New("p95 gate is outside the supported range")
		}
		out = append(out, k6.LoadThreshold{Metric: "http_req_duration", Stat: "p(95)", Op: "<=", Value: gates.MaxP95Ms, AbortOnFail: gates.AbortOnFail})
	}
	if gates.MaxErrorPct != nil {
		value := *gates.MaxErrorPct
		if value < 0 || value > 100 || math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, errors.New("error-rate gate must be between 0 and 100 percent")
		}
		out = append(out, k6.LoadThreshold{Metric: "http_req_failed", Stat: "rate", Op: "<=", Value: value / 100, AbortOnFail: gates.AbortOnFail})
	}
	if gates.MinRPS != 0 {
		if gates.MinRPS < 0 || math.IsNaN(gates.MinRPS) || math.IsInf(gates.MinRPS, 0) {
			return nil, errors.New("throughput gate is outside the supported range")
		}
		out = append(out, k6.LoadThreshold{Metric: "http_reqs", Stat: "rate", Op: ">=", Value: gates.MinRPS})
	}
	return out, nil
}
