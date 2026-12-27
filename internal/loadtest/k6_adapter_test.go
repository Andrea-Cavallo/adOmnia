package loadtest

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func k6AdapterScenario(workload Workload) Scenario {
	return Scenario{
		Name: "Orders smoke",
		Request: &httpexec.HTTPExecRequest{
			ID: "req-orders", Method: "POST", URL: "https://api.test/orders",
			Headers: map[string]string{"Content-Type": "application/json", "X-Team": "core"},
			Body:    `{"ok":true}`, TimeoutMs: 1500, FollowRedirects: true, MaxRedirects: 4,
		},
		Workload: workload,
	}
}

func TestK6AdapterMapsConstantExecutorsAndGates(t *testing.T) {
	maxError := 1.5
	scenario := k6AdapterScenario(Workload{Executor: ExecutorVUs, VUs: 3, DurationS: 2.5, ThinkTimeMs: 100, ThinkTimeMaxMs: 250})
	scenario.Gates = &Gates{MaxP95Ms: 250, MaxErrorPct: &maxError, MinRPS: 4, AbortOnFail: true}
	plan, err := PlanFromScenario(scenario)
	if err != nil {
		t.Fatal(err)
	}
	executor := plan.Test.Scenarios[0].Executor
	if executor.Type != "constant-vus" || executor.VUs != 3 || executor.DurationMs != 2500 {
		t.Fatalf("executor = %+v", executor)
	}
	step := plan.Test.Scenarios[0].Steps[0]
	if step.ThinkTimeMs != 100 || step.ThinkJitterMs != 150 {
		t.Fatalf("think time = %+v", step)
	}
	wantThresholds := []k6.LoadThreshold{
		{Metric: "http_req_duration", Stat: "p(95)", Op: "<=", Value: 250, AbortOnFail: true},
		{Metric: "http_req_failed", Stat: "rate", Op: "<=", Value: 0.015, AbortOnFail: true},
		{Metric: "http_reqs", Stat: "rate", Op: ">=", Value: 4},
	}
	if !reflect.DeepEqual(plan.Test.Thresholds, wantThresholds) {
		t.Fatalf("thresholds = %+v, want %+v", plan.Test.Thresholds, wantThresholds)
	}
}

func TestK6AdapterFixedThinkTimeHasNoJitter(t *testing.T) {
	scenario := k6AdapterScenario(Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1, ThinkTimeMs: 100})
	plan, err := PlanFromScenario(scenario)
	if err != nil {
		t.Fatal(err)
	}
	step := plan.Test.Scenarios[0].Steps[0]
	if step.ThinkTimeMs != 100 || step.ThinkJitterMs != 0 {
		t.Fatalf("think time = %+v", step)
	}
}

func TestK6AdapterMapsStagesAndFractionalArrivalRates(t *testing.T) {
	t.Run("ramping VUs", func(t *testing.T) {
		scenario := k6AdapterScenario(Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 1.25, TargetVUs: 4}, {DurationS: 2, TargetVUs: 0}}})
		plan, err := PlanFromScenario(scenario)
		if err != nil {
			t.Fatal(err)
		}
		executor := plan.Test.Scenarios[0].Executor
		if executor.Type != "ramping-vus" || !reflect.DeepEqual(executor.Stages, []k6.LoadStage{{DurationMs: 1250, Target: 4}, {DurationMs: 2000, Target: 0}}) {
			t.Fatalf("executor = %+v", executor)
		}
	})
	t.Run("constant arrival rate", func(t *testing.T) {
		scenario := k6AdapterScenario(Workload{Executor: ExecutorArrivalRate, RPS: 2.5, DurationS: 3, MaxVUs: 8})
		plan, err := PlanFromScenario(scenario)
		if err != nil {
			t.Fatal(err)
		}
		executor := plan.Test.Scenarios[0].Executor
		if executor.Type != "constant-arrival-rate" || executor.Rate != 5 || executor.TimeUnitMs != 2000 || executor.DurationMs != 3000 || executor.PreAllocatedVUs != 1 || executor.MaxVUs != 8 {
			t.Fatalf("executor = %+v", executor)
		}
	})
	t.Run("ramping arrival rate", func(t *testing.T) {
		scenario := k6AdapterScenario(Workload{Executor: ExecutorArrivalRate, MaxVUs: 8, Stages: []Stage{{DurationS: 2, TargetRPS: 1.5}, {DurationS: 2, TargetRPS: 3}}})
		plan, err := PlanFromScenario(scenario)
		if err != nil {
			t.Fatal(err)
		}
		executor := plan.Test.Scenarios[0].Executor
		if executor.Type != "ramping-arrival-rate" || executor.TimeUnitMs != 2000 || !reflect.DeepEqual(executor.Stages, []k6.LoadStage{{DurationMs: 2000, Target: 3}, {DurationMs: 2000, Target: 6}}) {
			t.Fatalf("executor = %+v", executor)
		}
	})
}

func TestK6AdapterRejectsWorkloadsItCannotRepresent(t *testing.T) {
	for _, test := range []struct {
		name     string
		workload Workload
	}{
		{name: "probe", workload: Workload{Executor: ExecutorProbe, Count: 2}},
		{name: "iterations", workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 2}},
		{name: "warmup", workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 2, WarmupS: 1}},
		{name: "partial ramp", workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 2, TargetVUs: 2, RampS: new(1.0)}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := PlanFromScenario(k6AdapterScenario(test.workload)); err == nil {
				t.Fatal("expected an explicit unsupported-workload error")
			}
		})
	}
}

func TestK6AdapterMapsRequestTransportAndInput(t *testing.T) {
	scenario := k6AdapterScenario(Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1})
	scenario.Request.URL = "{{baseUrl}}/orders"
	scenario.Request.SkipTLSVerify = true
	scenario.Request.Headers["Authorization"] = "Bearer literal-canary"
	input := FlowInput{
		Vars:    map[string]string{"baseUrl": "https://api.test", "token": "ordinary-canary"},
		Dataset: []map[string]string{{"name": "ada"}, {"name": "grace"}},
	}
	plan, err := PlanFromScenario(scenario, input)
	if err != nil {
		t.Fatal(err)
	}
	request := plan.Requests["req-orders"]
	if request.URL != "{{baseUrl}}/orders" || request.BodyType != "json" || request.Body != `{"ok":true}` || request.TimeoutMs != 1500 {
		t.Fatalf("request mapping = %+v", request)
	}
	if request.VerifyTLS || !plan.Test.Settings.Insecure {
		t.Fatal("TLS skip was not mapped to both request and script settings")
	}
	if request.Redirects == nil || *request.Redirects != 4 {
		t.Fatalf("redirects = %v", request.Redirects)
	}
	if plan.Test.Data == nil || plan.Test.Data.Mode != "per-iteration" || len(plan.Data) != 2 {
		t.Fatalf("dataset mapping = %+v, rows = %+v", plan.Test.Data, plan.Data)
	}
	for _, header := range request.Headers {
		if header.Key == "Authorization" && header.Value == "Bearer literal-canary" {
			t.Fatal("sensitive literal header was left inline")
		}
	}
	for _, variable := range plan.Variables {
		if variable.Name == "baseUrl" && !variable.Secret {
			t.Fatal("FlowInput values without metadata must fail closed as secrets")
		}
	}
}

func TestK6AdapterMapsPlanFlowInputAndRequestSteps(t *testing.T) {
	follow := false
	planInput := Plan{
		Format: PlanFormat, Version: 1, FlowName: "Checkout",
		Graph: Graph{
			Nodes: []Node{
				{ID: "start", Type: "start"},
				{ID: "create-node", Type: "request", Label: "Create order", Config: NodeConfig{
					Request: &requestcontract.Request{
						ID: "req-create", Name: "Create order", Type: "http", Method: "POST", URL: "https://api.test/orders/:id",
						PathParams: []requestcontract.KVRow{{Key: "id", Value: "{{orderId}}", Enabled: true}},
						Params:     []requestcontract.KVRow{{Key: "verbose", Value: "true", Enabled: true}, {Key: "off", Value: "1", Enabled: false}},
						Headers:    []requestcontract.KVRow{{Key: "Content-Type", Value: "application/json", Enabled: true}},
						Bodies:     []requestcontract.Body{{Type: "raw", Raw: `{"item":"{{item}}"}`}},
						Auth:       requestcontract.Auth{Type: "bearer", Token: "{{token}}"},
						Timeout:    2500, Follow: &follow,
					},
					ExpectedStatus: "201",
					Extractions:    []Mapping{{Name: "createdId", Source: "body", Path: "id"}},
				}},
				{ID: "end", Type: "end"},
			},
			Edges: []Edge{{Source: "start", Target: "create-node", Branch: "next"}, {Source: "create-node", Target: "end", Branch: "next"}},
		},
		Config: StressConfig{Mode: "duration", VUs: 2, DurationS: 4, DatasetMode: "per-vu"},
	}
	input := FlowInput{Vars: map[string]string{"orderId": "42", "item": "book", "token": "secret"}, Dataset: []map[string]string{{"item": "book"}}}
	plan, err := PlanFromFlow(planInput, input)
	if err != nil {
		t.Fatal(err)
	}
	scenario := plan.Test.Scenarios[0]
	if len(scenario.Steps) != 1 || scenario.Steps[0].RequestID != "req-create" {
		t.Fatalf("steps = %+v", scenario.Steps)
	}
	step := scenario.Steps[0]
	if len(step.Checks) != 1 || step.Checks[0].Type != "status" || step.Checks[0].Value != "201" {
		t.Fatalf("checks = %+v", step.Checks)
	}
	if len(step.Extract) != 1 || step.Extract[0].From != "json" || step.Extract[0].Path != "$.id" {
		t.Fatalf("extractions = %+v", step.Extract)
	}
	request := plan.Requests["req-create"]
	if request.Method != "POST" || request.TimeoutMs != 2500 || request.BodyType != "json" || len(request.Query) != 1 || len(request.PathParams) != 1 {
		t.Fatalf("request = %+v", request)
	}
	if request.Redirects == nil || *request.Redirects != 0 {
		t.Fatalf("redirects = %v", request.Redirects)
	}
	if plan.Test.Data == nil || plan.Test.Data.Mode != "per-vu" {
		t.Fatalf("dataset mode = %+v", plan.Test.Data)
	}
}

func TestK6AdapterRejectsBrowserEmulationWithoutChangingZeroValue(t *testing.T) {
	workload := Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1}
	if _, err := PlanFromScenario(k6AdapterScenario(workload)); err != nil {
		t.Fatalf("zero-value browser options changed native adaptation: %v", err)
	}
	for _, test := range []struct {
		name   string
		mutate func(*httpexec.HTTPExecRequest)
	}{
		{name: "emulation", mutate: func(request *httpexec.HTTPExecRequest) { request.BrowserEmulation = true }},
		{name: "origin", mutate: func(request *httpexec.HTTPExecRequest) { request.BrowserOrigin = "https://app.test" }},
		{name: "credentials", mutate: func(request *httpexec.HTTPExecRequest) { request.BrowserWithCredentials = true }},
		{name: "CORS", mutate: func(request *httpexec.HTTPExecRequest) { request.BrowserEnforceCORS = true }},
		{name: "CSP", mutate: func(request *httpexec.HTTPExecRequest) { request.BrowserEnforceCSP = true }},
		{name: "policy", mutate: func(request *httpexec.HTTPExecRequest) { request.BrowserCSP = "connect-src 'self'" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			scenario := k6AdapterScenario(workload)
			test.mutate(scenario.Request)
			_, err := PlanFromScenario(scenario)
			if err == nil || !strings.Contains(err.Error(), "native load-test engine") {
				t.Fatalf("browser opt-in error = %v", err)
			}
		})
	}
}

func TestK6AdapterRejectsBranchingAndInvalidDatasetSecrets(t *testing.T) {
	scenario := k6AdapterScenario(Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1})
	scenario.Request = nil
	scenario.Flow = &Flow{Graph: Graph{Nodes: []Node{{ID: "start", Type: "start"}, {ID: "request", Type: "request", Config: NodeConfig{Request: &requestcontract.Request{ID: "r", Method: "GET", URL: "https://api.test"}}}}, Edges: []Edge{{Source: "start", Target: "request", Branch: "next"}, {Source: "start", Target: "request", Branch: "else"}}}}
	if _, err := PlanFromScenario(scenario); err == nil || !strings.Contains(err.Error(), "branching") {
		t.Fatalf("branching error = %v", err)
	}
	scenario = k6AdapterScenario(Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1})
	_, err := PlanFromScenario(scenario, FlowInput{Dataset: []map[string]string{{"token": "vault:ciphertext"}}})
	if err == nil || !strings.Contains(err.Error(), "dataset") {
		t.Fatalf("dataset secret error = %v", err)
	}
}
