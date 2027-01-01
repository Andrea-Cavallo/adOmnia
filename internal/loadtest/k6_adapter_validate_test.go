package loadtest

import (
	"math"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/grpc"
	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
)

func k6FloatPtr(v float64) *float64 { return &v }

func TestK6ExecutorValidationMatrix(t *testing.T) {
	for _, test := range []struct {
		name     string
		workload Workload
		wantErr  string
	}{
		{name: "fixed seed", workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1, Seed: 7}, wantErr: "fixed random seed"},
		{name: "warmup iterations", workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1, WarmupIterations: 1}, wantErr: "warm-up exclusion"},
		{name: "warmup seconds", workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 2, WarmupS: 1}, wantErr: "warm-up exclusion"},
		{name: "negative think time", workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1, ThinkTimeMs: -1}, wantErr: "think time is outside"},
		{name: "think time above the cap", workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1, ThinkTimeMs: maxThinkTimeMs + 1}, wantErr: "think time is outside"},
		{name: "negative think time max", workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1, ThinkTimeMaxMs: -1}, wantErr: "think time is outside"},
		{name: "think time max above the cap", workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1, ThinkTimeMaxMs: maxThinkTimeMs + 1}, wantErr: "think time is outside"},
		{name: "think time max below min", workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1, ThinkTimeMs: 100, ThinkTimeMaxMs: 50}, wantErr: "think time is outside"},
		{name: "probe executor", workload: Workload{Executor: ExecutorProbe, Count: 2}, wantErr: "probe workloads"},
		{name: "unknown executor", workload: Workload{Executor: "bogus"}, wantErr: `unknown workload executor "bogus"`},
		{name: "iteration-limited VUs", workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 2}, wantErr: "iteration-limited VU workloads"},
		{name: "zero VUs", workload: Workload{Executor: ExecutorVUs, DurationS: 1}, wantErr: "virtual users must be between 1 and"},
		{name: "too many VUs", workload: Workload{Executor: ExecutorVUs, VUs: MaxVUs + 1, DurationS: 1}, wantErr: "virtual users must be between 1 and"},
		{name: "zero duration", workload: Workload{Executor: ExecutorVUs, VUs: 1}, wantErr: "needs a positive duration"},
		{name: "negative duration", workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: -1}, wantErr: "needs a positive duration"},
		{name: "NaN duration", workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: math.NaN()}, wantErr: "needs a positive duration"},
		{name: "arrival pool too small", workload: Workload{Executor: ExecutorArrivalRate, RPS: 1, DurationS: 1}, wantErr: "the VU pool must be between 1 and"},
		{name: "arrival pool too large", workload: Workload{Executor: ExecutorArrivalRate, RPS: 1, DurationS: 1, MaxVUs: MaxVUs + 1}, wantErr: "the VU pool must be between 1 and"},
		{name: "arrival rate negative", workload: Workload{Executor: ExecutorArrivalRate, RPS: -1, DurationS: 1, MaxVUs: 2}, wantErr: "arrival rate is outside the supported range"},
		{name: "arrival rate above the cap", workload: Workload{Executor: ExecutorArrivalRate, RPS: MaxRPS + 1, DurationS: 1, MaxVUs: 2}, wantErr: "arrival rate is outside the supported range"},
		{name: "arrival rate NaN", workload: Workload{Executor: ExecutorArrivalRate, RPS: math.NaN(), DurationS: 1, MaxVUs: 2}, wantErr: "arrival rate is outside the supported range"},
		{name: "arrival rate zero", workload: Workload{Executor: ExecutorArrivalRate, DurationS: 1, MaxVUs: 2}, wantErr: "needs a positive rate"},
		{name: "arrival duration zero", workload: Workload{Executor: ExecutorArrivalRate, RPS: 1, MaxVUs: 2}, wantErr: "needs a positive duration"},
		{name: "arrival stage unmeasured", workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 2, Stages: []Stage{{DurationS: 1, TargetRPS: 1, Unmeasured: true}}}, wantErr: "stage 1: unmeasured stages"},
		{name: "arrival stage negative rate", workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 2, Stages: []Stage{{DurationS: 1, TargetRPS: -1}}}, wantErr: "arrival rate is outside the supported range"},
		{name: "arrival stages all zero", workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 2, Stages: []Stage{{DurationS: 1}, {DurationS: 1}}}, wantErr: "arrival stages need a positive rate and a bounded total duration"},
		{name: "arrival stages total too long", workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 2, Stages: []Stage{{DurationS: MaxDurationS, TargetRPS: 1}, {DurationS: 1, TargetRPS: 1}}}, wantErr: "arrival stages need a positive rate and a bounded total duration"},
		{name: "VU stage unmeasured", workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 1, TargetVUs: 1, Unmeasured: true}}}, wantErr: "stage 1: unmeasured stages"},
		{name: "VU stage zero duration", workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{TargetVUs: 1}}}, wantErr: "stage 1: duration must be positive"},
		{name: "VU stage NaN duration", workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: math.NaN(), TargetVUs: 1}}}, wantErr: "stage 1: duration must be positive"},
		{name: "VU stage negative ramp", workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 2, TargetVUs: 1, RampS: k6FloatPtr(-1)}}}, wantErr: "stage 1: the ramp must fit inside the stage"},
		{name: "VU stage ramp longer than the stage", workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 2, TargetVUs: 1, RampS: k6FloatPtr(3)}}}, wantErr: "stage 1: the ramp must fit inside the stage"},
		{name: "VU stage partial ramp", workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 2, TargetVUs: 1, RampS: k6FloatPtr(1)}}}, wantErr: "stage 1: only a ramp spanning the whole stage"},
		{name: "VU stage negative target", workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 1, TargetVUs: -1}}}, wantErr: "stage 1: target VUs must be between 0 and"},
		{name: "VU stage target above the cap", workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 1, TargetVUs: MaxVUs + 1}}}, wantErr: "stage 1: target VUs must be between 0 and"},
		{name: "VU stage duration above the cap", workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: MaxDurationS + 1, TargetVUs: 1}}}, wantErr: "stage 1: duration must be positive"},
		{name: "VU stages total too long", workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: MaxDurationS, TargetVUs: 1}, {DurationS: 1, TargetVUs: 1}}}, wantErr: "stages need a positive total duration within the adOmnia limit"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := k6Executor(test.workload); err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %v, want %q", err, test.wantErr)
			}
		})
	}
}

func TestK6ExecutorValidShapes(t *testing.T) {
	t.Run("constant VUs", func(t *testing.T) {
		executor, err := k6Executor(Workload{Executor: ExecutorVUs, VUs: 2, DurationS: 1.5})
		if err != nil {
			t.Fatal(err)
		}
		if executor.Type != "constant-vus" || executor.VUs != 2 || executor.DurationMs != 1500 {
			t.Fatalf("executor = %+v", executor)
		}
	})
	t.Run("full-stage ramp maps to ramping VUs", func(t *testing.T) {
		executor, err := k6Executor(Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 2, TargetVUs: 4, RampS: k6FloatPtr(2)}}})
		if err != nil {
			t.Fatal(err)
		}
		if executor.Type != "ramping-vus" || len(executor.Stages) != 1 || executor.Stages[0] != (k6.LoadStage{DurationMs: 2000, Target: 4}) {
			t.Fatalf("executor = %+v", executor)
		}
	})
	t.Run("constant arrival with an integer rate uses a one second unit", func(t *testing.T) {
		executor, err := k6Executor(Workload{Executor: ExecutorArrivalRate, RPS: 5, DurationS: 2, MaxVUs: 3})
		if err != nil {
			t.Fatal(err)
		}
		if executor.Type != "constant-arrival-rate" || executor.Rate != 5 || executor.TimeUnitMs != 1000 || executor.DurationMs != 2000 || executor.PreAllocatedVUs != 1 || executor.MaxVUs != 3 {
			t.Fatalf("executor = %+v", executor)
		}
	})
	t.Run("ramping arrival with integer rates", func(t *testing.T) {
		executor, err := k6Executor(Workload{Executor: ExecutorArrivalRate, MaxVUs: 8, Stages: []Stage{{DurationS: 2, TargetRPS: 1}, {DurationS: 2, TargetRPS: 3}}})
		if err != nil {
			t.Fatal(err)
		}
		want := []k6.LoadStage{{DurationMs: 2000, Target: 1}, {DurationMs: 2000, Target: 3}}
		if executor.Type != "ramping-arrival-rate" || executor.TimeUnitMs != 1000 || len(executor.Stages) != 2 || executor.Stages[0] != want[0] || executor.Stages[1] != want[1] {
			t.Fatalf("executor = %+v", executor)
		}
	})
}

func TestK6StageAndDurationHelpers(t *testing.T) {
	t.Run("stage checks", func(t *testing.T) {
		for _, test := range []struct {
			name       string
			duration   float64
			ramp       *float64
			unmeasured bool
			wantErr    string
		}{
			{name: "plain stage", duration: 2},
			{name: "full ramp", duration: 2, ramp: k6FloatPtr(2)},
			{name: "partial ramp", duration: 2, ramp: k6FloatPtr(1), wantErr: "only a ramp spanning the whole stage"},
			{name: "ramp beyond the stage", duration: 2, ramp: k6FloatPtr(3), wantErr: "the ramp must fit inside the stage"},
			{name: "negative ramp", duration: 2, ramp: k6FloatPtr(-1), wantErr: "the ramp must fit inside the stage"},
			{name: "zero duration", duration: 0, wantErr: "duration must be positive"},
			{name: "negative duration", duration: -1, wantErr: "duration must be positive"},
			{name: "NaN duration", duration: math.NaN(), wantErr: "duration must be positive"},
			{name: "infinite duration", duration: math.Inf(1), wantErr: "duration must be positive"},
			{name: "unmeasured", duration: 2, unmeasured: true, wantErr: "unmeasured stages have no k6.Plan representation"},
		} {
			t.Run(test.name, func(t *testing.T) {
				err := checkK6Stage(test.duration, test.ramp, test.unmeasured)
				if test.wantErr == "" {
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("error = %v, want %q", err, test.wantErr)
				}
			})
		}
	})
	t.Run("empty stage list", func(t *testing.T) {
		if _, err := k6VUSstages(nil); err == nil || !strings.Contains(err.Error(), "positive total duration") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("duration milliseconds", func(t *testing.T) {
		for _, seconds := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1, MaxDurationS + 1} {
			if _, err := k6DurationMilliseconds(seconds); err == nil {
				t.Fatalf("k6DurationMilliseconds(%v) accepted", seconds)
			}
		}
		if got, err := k6DurationMilliseconds(0); err != nil || got != 0 {
			t.Fatalf("zero = %d, %v", got, err)
		}
		if got, err := k6DurationMilliseconds(1.5); err != nil || got != 1500 {
			t.Fatalf("1.5 = %d, %v", got, err)
		}
		if got, err := k6DurationMilliseconds(2.5); err != nil || got != 2500 {
			t.Fatalf("2.5 = %d, %v", got, err)
		}
	})
	t.Run("rate time unit", func(t *testing.T) {
		if _, err := k6RateTimeUnit(nil); err == nil || !strings.Contains(err.Error(), "needs a rate") {
			t.Fatalf("empty rates error = %v", err)
		}
		for _, rates := range [][]float64{{-1}, {MaxRPS + 1}, {math.NaN()}, {math.Inf(1)}} {
			if _, err := k6RateTimeUnit(rates); err == nil || !strings.Contains(err.Error(), "outside the supported range") {
				t.Fatalf("rates %v error = %v", rates, err)
			}
		}
		for _, test := range []struct {
			rates []float64
			want  int
		}{
			{[]float64{5}, 1000},
			{[]float64{0}, 1000},
			{[]float64{2.5}, 2000},
			{[]float64{1, 2.5}, 2000},
			{[]float64{0.001}, 1000000},
		} {
			got, err := k6RateTimeUnit(test.rates)
			if err != nil || got != test.want {
				t.Fatalf("k6RateTimeUnit(%v) = %d, %v, want %d", test.rates, got, err, test.want)
			}
		}
		if _, err := k6RateTimeUnit([]float64{math.Pi}); err == nil || !strings.Contains(err.Error(), "cannot be represented exactly") {
			t.Fatalf("pi error = %v", err)
		}
	})
	t.Run("scaled rate", func(t *testing.T) {
		if got := k6ScaledRate(2.5, 2000); got != 5 {
			t.Fatalf("scaled rate = %d", got)
		}
	})
}

func TestK6ThinkTimeApplication(t *testing.T) {
	steps := func() []k6.LoadStep { return []k6.LoadStep{{ID: "a"}, {ID: "b"}} }
	t.Run("no steps and no think time are no-ops", func(t *testing.T) {
		if err := applyK6ThinkTime(nil, Workload{ThinkTimeMs: 100}); err != nil {
			t.Fatal(err)
		}
		original := steps()
		if err := applyK6ThinkTime(original, Workload{}); err != nil {
			t.Fatal(err)
		}
		if original[1].ThinkTimeMs != 0 || original[1].ThinkJitterMs != 0 {
			t.Fatalf("steps changed: %+v", original)
		}
	})
	t.Run("fixed think time lands on the last step only", func(t *testing.T) {
		original := steps()
		if err := applyK6ThinkTime(original, Workload{ThinkTimeMs: 100}); err != nil {
			t.Fatal(err)
		}
		if original[0].ThinkTimeMs != 0 || original[1].ThinkTimeMs != 100 || original[1].ThinkJitterMs != 0 {
			t.Fatalf("steps = %+v", original)
		}
	})
	t.Run("think time range becomes jitter", func(t *testing.T) {
		original := steps()
		if err := applyK6ThinkTime(original, Workload{ThinkTimeMs: 100, ThinkTimeMaxMs: 250}); err != nil {
			t.Fatal(err)
		}
		if original[1].ThinkTimeMs != 100 || original[1].ThinkJitterMs != 150 {
			t.Fatalf("steps = %+v", original)
		}
	})
	t.Run("inverted range is rejected", func(t *testing.T) {
		if err := applyK6ThinkTime(steps(), Workload{ThinkTimeMs: 250, ThinkTimeMaxMs: 100}); err == nil || !strings.Contains(err.Error(), "jitter cannot be negative") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestK6ThresholdValidationMatrix(t *testing.T) {
	zero := 0.0
	negative := -1.0
	over := 101.0
	half := 1.5
	for _, test := range []struct {
		name    string
		gates   *Gates
		wantErr string
	}{
		{name: "nil gates", gates: nil},
		{name: "empty gates", gates: &Gates{}},
		{name: "min apdex", gates: &Gates{MinApdex: 0.5}, wantErr: "APDEX gates have no k6.Plan representation"},
		{name: "negative apdex T", gates: &Gates{ApdexTMs: -1}, wantErr: "APDEX T is outside the supported range"},
		{name: "NaN apdex T", gates: &Gates{ApdexTMs: math.NaN()}, wantErr: "APDEX T is outside the supported range"},
		{name: "infinite apdex T", gates: &Gates{ApdexTMs: math.Inf(1)}, wantErr: "APDEX T is outside the supported range"},
		{name: "negative p95", gates: &Gates{MaxP95Ms: -1}, wantErr: "p95 gate is outside the supported range"},
		{name: "NaN p95", gates: &Gates{MaxP95Ms: math.NaN()}, wantErr: "p95 gate is outside the supported range"},
		{name: "negative error rate", gates: &Gates{MaxErrorPct: &negative}, wantErr: "error-rate gate must be between 0 and 100 percent"},
		{name: "error rate above 100", gates: &Gates{MaxErrorPct: &over}, wantErr: "error-rate gate must be between 0 and 100 percent"},
		{name: "NaN error rate", gates: &Gates{MaxErrorPct: k6FloatPtr(math.NaN())}, wantErr: "error-rate gate must be between 0 and 100 percent"},
		{name: "negative throughput", gates: &Gates{MinRPS: -1}, wantErr: "throughput gate is outside the supported range"},
		{name: "NaN throughput", gates: &Gates{MinRPS: math.NaN()}, wantErr: "throughput gate is outside the supported range"},
	} {
		t.Run(test.name, func(t *testing.T) {
			thresholds, err := k6Thresholds(test.gates)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("error = %v, want %q", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if test.gates == nil {
				if thresholds != nil {
					t.Fatalf("thresholds = %+v, want nil", thresholds)
				}
				return
			}
			if len(thresholds) != 0 {
				t.Fatalf("thresholds = %+v, want none", thresholds)
			}
		})
	}
	t.Run("a zero error rate is a valid gate", func(t *testing.T) {
		thresholds, err := k6Thresholds(&Gates{MaxErrorPct: &zero})
		if err != nil {
			t.Fatal(err)
		}
		if len(thresholds) != 1 || thresholds[0].Metric != "http_req_failed" || thresholds[0].Value != 0 {
			t.Fatalf("thresholds = %+v", thresholds)
		}
	})
	t.Run("a single p95 gate maps without abort", func(t *testing.T) {
		thresholds, err := k6Thresholds(&Gates{MaxP95Ms: 250})
		if err != nil {
			t.Fatal(err)
		}
		want := k6.LoadThreshold{Metric: "http_req_duration", Stat: "p(95)", Op: "<=", Value: 250}
		if len(thresholds) != 1 || thresholds[0] != want {
			t.Fatalf("thresholds = %+v", thresholds)
		}
	})
	t.Run("error rate divides by 100 and keeps abort", func(t *testing.T) {
		thresholds, err := k6Thresholds(&Gates{MaxErrorPct: &half, AbortOnFail: true})
		if err != nil {
			t.Fatal(err)
		}
		want := k6.LoadThreshold{Metric: "http_req_failed", Stat: "rate", Op: "<=", Value: 0.015, AbortOnFail: true}
		if len(thresholds) != 1 || thresholds[0] != want {
			t.Fatalf("thresholds = %+v", thresholds)
		}
	})
}

func TestK6AdapterInputGuards(t *testing.T) {
	workload := Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1}
	t.Run("at most one flow input", func(t *testing.T) {
		if _, err := PlanFromScenario(k6AdapterScenario(workload), FlowInput{}, FlowInput{}); err == nil || !strings.Contains(err.Error(), "at most one flow input") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("exactly one target", func(t *testing.T) {
		if _, err := PlanFromScenario(Scenario{Workload: workload}); err == nil || !strings.Contains(err.Error(), "exactly one request, flow or gRPC target") {
			t.Fatalf("no target error = %v", err)
		}
		scenario := k6AdapterScenario(workload)
		scenario.Flow = k6MatrixFlow()
		if _, err := PlanFromScenario(scenario); err == nil || !strings.Contains(err.Error(), "exactly one request, flow or gRPC target") {
			t.Fatalf("two targets error = %v", err)
		}
	})
	t.Run("gRPC targets are rejected", func(t *testing.T) {
		scenario := Scenario{Grpc: &grpc.CallRequest{}, Workload: workload}
		if _, err := PlanFromScenario(scenario); err == nil || !strings.Contains(err.Error(), "gRPC targets are not supported") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("flow input merge overrides only the supplied fields", func(t *testing.T) {
		baseTransport := &Transport{SkipTLSVerify: true}
		overrideTransport := &Transport{}
		base := FlowInput{Vars: map[string]string{"a": "1"}, Dataset: []map[string]string{{"d": "1"}}, Transport: baseTransport}
		merged := mergeK6FlowInput(base, FlowInput{})
		if merged.Vars["a"] != "1" || len(merged.Dataset) != 1 || merged.Transport != baseTransport {
			t.Fatalf("empty override changed the base: %+v", merged)
		}
		merged = mergeK6FlowInput(base, FlowInput{Vars: map[string]string{"b": "2"}})
		if merged.Vars["b"] != "2" || merged.Vars["a"] != "" || len(merged.Dataset) != 1 || merged.Transport != baseTransport {
			t.Fatalf("vars override = %+v", merged)
		}
		merged = mergeK6FlowInput(base, FlowInput{Dataset: []map[string]string{{"e": "2"}}})
		if len(merged.Dataset) != 1 || merged.Dataset[0]["e"] != "2" || merged.Vars["a"] != "1" {
			t.Fatalf("dataset override = %+v", merged)
		}
		merged = mergeK6FlowInput(base, FlowInput{Transport: overrideTransport})
		if merged.Transport != overrideTransport || merged.Vars["a"] != "1" {
			t.Fatalf("transport override = %+v", merged)
		}
	})
	t.Run("dataset modes", func(t *testing.T) {
		dataset := []map[string]string{{"a": "1"}}
		for _, test := range []struct{ mode, want string }{
			{"", "per-iteration"},
			{"shared", "per-iteration"},
			{"per-iteration", "per-iteration"},
			{"per-vu", "per-vu"},
			{"random", "random"},
		} {
			builder, err := newK6Adapter(FlowInput{Dataset: dataset}, test.mode)
			if err != nil {
				t.Fatal(err)
			}
			if builder.plan.Test.Data == nil || builder.plan.Test.Data.Mode != test.want {
				t.Fatalf("mode %q = %+v, want %q", test.mode, builder.plan.Test.Data, test.want)
			}
		}
		if _, err := newK6Adapter(FlowInput{Dataset: dataset}, "bogus"); err == nil || !strings.Contains(err.Error(), `unknown dataset mode "bogus"`) {
			t.Fatalf("unknown mode error = %v", err)
		}
	})
	t.Run("input variables are sorted and fail closed as secrets", func(t *testing.T) {
		builder, err := newK6Adapter(FlowInput{Vars: map[string]string{"b": "plain", "a": "vault:x"}}, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(builder.plan.Variables) != 2 {
			t.Fatalf("variables = %+v", builder.plan.Variables)
		}
		first, second := builder.plan.Variables[0], builder.plan.Variables[1]
		if first.Name != "a" || !first.Secret || !first.Linked {
			t.Fatalf("first variable = %+v", first)
		}
		if second.Name != "b" || !second.Secret || second.Linked {
			t.Fatalf("second variable = %+v", second)
		}
	})
	t.Run("setVariable replaces in place and ignores empty names", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		builder.setVariable(k6.Variable{Name: "  ", Value: "x"})
		if len(builder.plan.Variables) != 0 {
			t.Fatalf("empty name registered: %+v", builder.plan.Variables)
		}
		builder.setVariable(k6.Variable{Name: "a", Value: "1"})
		builder.setVariable(k6.Variable{Name: "b", Value: "2"})
		builder.setVariable(k6.Variable{Name: "a", Value: "3"})
		if len(builder.plan.Variables) != 2 || builder.plan.Variables[0].Value != "3" || builder.plan.Variables[1].Value != "2" {
			t.Fatalf("variables = %+v", builder.plan.Variables)
		}
	})
}

func TestK6AdapterScenarioAssembly(t *testing.T) {
	workload := Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1}
	t.Run("request id and name defaults", func(t *testing.T) {
		scenario := Scenario{
			Request:  &httpexec.HTTPExecRequest{Method: "GET", URL: "https://api.test/x", FollowRedirects: true},
			Workload: workload,
		}
		plan, err := PlanFromScenario(scenario)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := plan.Requests["request"]; !ok {
			t.Fatalf("requests = %+v", plan.Requests)
		}
		step := plan.Test.Scenarios[0].Steps[0]
		if step.RequestID != "request" || step.Name != "GET https://api.test/x" || plan.Test.Name != "GET https://api.test/x" {
			t.Fatalf("step = %+v, plan name = %q", step, plan.Test.Name)
		}
		if plan.Test.ID != "adomnia-request" {
			t.Fatalf("plan id = %q", plan.Test.ID)
		}
	})
	t.Run("transport TLS skip reaches the script settings", func(t *testing.T) {
		scenario := k6AdapterScenario(workload)
		plan, err := PlanFromScenario(scenario, FlowInput{Transport: &Transport{SkipTLSVerify: true}})
		if err != nil {
			t.Fatal(err)
		}
		if !plan.Test.Settings.Insecure || plan.Requests["req-orders"].VerifyTLS {
			t.Fatalf("insecure = %t, request = %+v", plan.Test.Settings.Insecure, plan.Requests["req-orders"])
		}
	})
	t.Run("transport certificates are rejected for request scenarios", func(t *testing.T) {
		scenario := k6AdapterScenario(workload)
		_, err := PlanFromScenario(scenario, FlowInput{Transport: &Transport{ClientCertPEM: "pem"}})
		if err == nil || !strings.Contains(err.Error(), "client certificates") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("flow scenario default name", func(t *testing.T) {
		scenario := Scenario{Flow: k6MatrixFlow(), Workload: workload}
		plan, err := PlanFromScenario(scenario)
		if err != nil {
			t.Fatal(err)
		}
		if plan.Test.Name != "adOmnia flow" || plan.Test.ID != "adomnia-flow" {
			t.Fatalf("plan = %+v", plan.Test)
		}
	})
	t.Run("finish rejects an empty step list and defaults the name", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		if _, err := builder.finish("x", "id", workload, nil, nil); err == nil || !strings.Contains(err.Error(), "at least one HTTP request step") {
			t.Fatalf("empty steps error = %v", err)
		}
		plan, err := builder.finish("", "id", workload, nil, []k6.LoadStep{{ID: "s", RequestID: "r"}})
		if err != nil {
			t.Fatal(err)
		}
		if plan.Test.Name != "adOmnia load test" || plan.Test.ID != "id" || len(plan.Test.Scenarios) != 1 {
			t.Fatalf("plan = %+v", plan.Test)
		}
	})
	t.Run("PlanFromFlow wraps plan validation errors", func(t *testing.T) {
		if _, err := PlanFromFlow(Plan{Format: "bogus", Version: 1}, FlowInput{}); err == nil || !strings.Contains(err.Error(), "adapt stress plan") {
			t.Fatalf("error = %v", err)
		}
	})
}
