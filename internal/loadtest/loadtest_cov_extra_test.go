package loadtest

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/grpc"
	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestLoadtestCovExtraFlowValidationHelpers(t *testing.T) {
	badFlows := []*Flow{
		{Graph: Graph{Nodes: []Node{{ID: " ", Type: "start"}, {ID: "r", Type: "request"}}}},
		{Graph: Graph{Nodes: []Node{{ID: "a", Type: "start"}, {ID: "a", Type: "request"}}}},
		{Graph: Graph{Nodes: []Node{{ID: "a", Type: "request"}, {ID: "b", Type: "weird"}}}},
		{Graph: Graph{Nodes: []Node{{ID: "a", Type: "start"}, {ID: "b", Type: "end"}}}},
		{Graph: Graph{Nodes: []Node{{ID: "a", Type: "request"}, {ID: "b", Type: "request"}}, Edges: []Edge{{Source: "a", Target: "b"}, {Source: "b", Target: "a"}}}},
		{Graph: Graph{Nodes: []Node{{ID: "s", Type: "start"}, {ID: "r", Type: "request"}}}, DatasetMode: "bogus"},
	}
	for i, f := range badFlows {
		if err := f.validate(); err == nil {
			t.Errorf("bad flow %d validated", i)
		}
	}
	// Entry fallback when there is no start node: first node with no incoming edge.
	g := Graph{Nodes: []Node{{ID: "a", Type: "request"}, {ID: "b", Type: "request"}}, Edges: []Edge{{Source: "a", Target: "b"}}}
	if g.entry() != "a" {
		t.Fatalf("entry fallback = %q", g.entry())
	}
	if (Graph{}).entry() != "" {
		t.Fatal("empty graph entry must be empty")
	}
	// next prefers exact branch then falls back to next/else.
	g2 := Graph{Edges: []Edge{{Source: "s", Target: "n", Branch: "next"}, {Source: "s", Target: "e", Branch: "else"}, {Source: "s", Target: "t", Branch: "true"}}}
	if g2.next("s", "true") != "t" || g2.next("s", "missing") != "n" || g2.next("x", "next") != "" {
		t.Fatalf("next fallback mismatch")
	}
	g3 := Graph{Edges: []Edge{{Source: "s", Target: "e", Branch: "else"}}}
	if g3.next("s", "missing") != "e" {
		t.Fatal("else fallback not used")
	}

	for _, tc := range []struct {
		expected string
		status   int
		want     bool
	}{
		{"", 204, true}, {"2xx", 200, true}, {"2XX", 299, true}, {"2xx", 300, false},
		{"4xx", 404, true}, {"5xx", 200, false}, {"201", 201, true}, {"201", 200, false},
		{"abc", 200, false}, {"2ax", 200, false},
	} {
		if got := expectedStatus(tc.expected, tc.status); got != tc.want {
			t.Errorf("expectedStatus(%q,%d) = %v, want %v", tc.expected, tc.status, got, tc.want)
		}
	}

	resp := httpexec.HTTPExecResponse{Status: 201, Headers: map[string]string{"X-Trace": "abc"}, Body: `{"data":{"token":"t1","n":5},"arr":[1]}`}
	vars := map[string]string{}
	applyMappings([]Mapping{
		{Name: "", Source: "status"},
		{Name: "st", Source: "status"},
		{Name: "hdr", Source: "header", Path: "x-trace", Fallback: "fb"},
		{Name: "missingHdr", Source: "header", Path: "nope", Fallback: "fb2"},
		{Name: "body", Source: "body", Path: "$.data.token"},
		{Name: "expr", Source: "expression", Path: ".data.n"},
		{Name: "missingBody", Source: "body", Path: "$.data.none", Fallback: "fb3"},
	}, resp, vars)
	if vars["st"] != "201" || vars["hdr"] != "abc" || vars["missingHdr"] != "fb2" || vars["body"] != "t1" || vars["expr"] != "5" || vars["missingBody"] != "fb3" {
		t.Fatalf("mappings = %#v", vars)
	}
	if _, ok := header(resp, "nope"); ok {
		t.Fatal("header should be missing")
	}
	if v, ok := jsonPath(resp.Body, "$"); !ok || v == nil {
		t.Fatalf("root jsonPath = %v %v", v, ok)
	}
	if _, ok := jsonPath("{bad", "$.a"); ok {
		t.Fatal("invalid json path should fail")
	}
	if _, ok := jsonPath(`{"a":1}`, "$.a.b"); ok {
		t.Fatal("path through scalar should fail")
	}
	if _, ok := jsonPath(`{"a":1}`, "$.b"); ok {
		t.Fatal("missing key should fail")
	}

	last := resp
	if evaluateCondition(nil, last, vars) {
		t.Fatal("nil condition must be false")
	}
	checks := []struct {
		c    Condition
		want bool
	}{
		{Condition{Source: "status", Operator: "eq", Value: "201"}, true},
		{Condition{Source: "variable", Path: "body", Operator: "eq", Value: "t1"}, true},
		{Condition{Source: "header", Path: "x-trace", Operator: "contains", Value: "b"}, true},
		{Condition{Source: "body", Path: "$.data.token", Operator: "exists"}, true},
		{Condition{Source: "body", Path: "$.missing", Operator: "not_exists"}, true},
		{Condition{Source: "variable", Path: "body", Operator: "neq", Value: "x"}, true},
		{Condition{Source: "variable", Path: "body", Operator: "neq", Value: "t1"}, false},
		{Condition{Source: "body", Path: "$.data.n", Operator: "gt", Value: "4"}, true},
		{Condition{Source: "body", Path: "$.data.n", Operator: "lt", Value: "4"}, false},
		{Condition{Source: "body", Path: "$.data.n", Operator: "gte", Value: "5"}, true},
		{Condition{Source: "body", Path: "$.data.n", Operator: "lte", Value: "5"}, true},
		{Condition{Source: "body", Path: "$.data.n", Operator: "gt", Value: "notnum"}, false},
		{Condition{Source: "body", Path: "$.data.n", Operator: "lte", Value: "4"}, false},
	}
	for i, tc := range checks {
		c := tc.c
		if got := evaluateCondition(&c, last, vars); got != tc.want {
			t.Errorf("condition %d = %v, want %v (%+v)", i, got, tc.want, c)
		}
	}

	// vars dataset modes and nil vars.
	f := &Flow{Dataset: []map[string]string{{"k": "a"}, {"k": "b"}}, DatasetMode: "per-vu"}
	ft := newFlowTarget(f, nil, 1)
	if v := ft.vars(1, 5); v["k"] != "b" || v["__vu"] != "2" || v["__iteration"] != "6" {
		t.Fatalf("per-vu vars = %#v", v)
	}
	f.DatasetMode = "random"
	if v := ft.vars(0, 0); v["k"] != "a" && v["k"] != "b" {
		t.Fatalf("random vars = %#v", v)
	}
	if v := newFlowTarget(&Flow{}, nil, 1).vars(0, 0); v["__uuid"] == "" {
		t.Fatal("built-ins missing")
	}

	// adjust: nil transport returns early; populated transport merges fields without overwriting.
	ft.adjust(&httpexec.HTTPExecRequest{ID: "x"})
	tr := &Transport{SkipTLSVerify: true, ClientCertPEM: "pem", ClientCertPassphrase: "pw", HostsMap: []httpexec.HostMapEntry{{Host: "a", IP: "b"}}}
	ft2 := newFlowTarget(&Flow{Transport: tr}, nil, 1)
	req := &httpexec.HTTPExecRequest{ID: "x"}
	ft2.adjust(req)
	if req.ID != "" || !req.SkipTLSVerify || req.ClientCertPEM != "pem" || req.ClientCertPassphrase != "pw" || len(req.HostsMap) != 1 {
		t.Fatalf("adjusted request = %+v", req)
	}
	req2 := &httpexec.HTTPExecRequest{ClientCertPEM: "own", HostsMap: []httpexec.HostMapEntry{{Host: "c", IP: "d"}}}
	ft2.adjust(req2)
	if req2.ClientCertPEM != "own" || len(req2.HostsMap) != 1 || req2.HostsMap[0].Host != "c" {
		t.Fatalf("own transport fields overwritten: %+v", req2)
	}
}

func TestLoadtestCovExtraFlowTargetRequestsAndBranches(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("X-Token", "tok")
			_, _ = w.Write([]byte(`{"value":"v1"}`))
		case "/fail":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("bad"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	pool := httpexec.NewPool(4)

	flow := &Flow{Vars: map[string]string{"base": srv.URL}, Graph: Graph{
		Nodes: []Node{
			{ID: "s", Type: "start"},
			{ID: "req", Type: "request", Label: "", Config: NodeConfig{
				Request:     req("GET", "{{base}}/ok"),
				Extractions: []Mapping{{Name: "tok", Source: "header", Path: "X-Token"}},
			}},
			{ID: "ex", Type: "extract", Config: NodeConfig{Extractions: []Mapping{{Name: "val", Source: "body", Path: "$.value"}}}},
			{ID: "cond", Type: "condition", Config: NodeConfig{Condition: &Condition{Source: "variable", Path: "val", Operator: "eq", Value: "v1"}}},
			{ID: "endok", Type: "end"},
			{ID: "endbad", Type: "end", Config: NodeConfig{EndState: "failed"}},
		},
		Edges: []Edge{
			{Source: "s", Target: "req", Branch: "next"},
			{Source: "req", Target: "ex", Branch: "success"},
			{Source: "ex", Target: "cond", Branch: "next"},
			{Source: "cond", Target: "endok", Branch: "true"},
			{Source: "cond", Target: "endbad", Branch: "false"},
		},
	}}
	ft := newFlowTarget(flow, pool, 7)
	samples, failed := ft.iterate(context.Background(), 0, 0)
	if failed || len(samples) != 1 || !samples[0].ok() || samples[0].step != "req" {
		t.Fatalf("happy flow: failed=%v samples=%+v", failed, samples)
	}
	// False branch reaches end with failed state.
	flow.Graph.Nodes[3].Config.Condition.Value = "other"
	samples, failed = ft.iterate(context.Background(), 0, 0)
	if !failed || len(samples) != 1 {
		t.Fatalf("false branch: failed=%v samples=%+v", failed, samples)
	}

	// Missing request on a request node produces a FAILED sample (no HTTP).
	nilReqFlow := &Flow{Graph: Graph{Nodes: []Node{{ID: "r", Type: "request", Label: "No req"}}}}
	ftNil := newFlowTarget(nilReqFlow, pool, 1)
	s, _ := ftNil.request(context.Background(), nilReqFlow.Graph.Nodes[0], map[string]string{}, "jar")
	if s.ok() || s.errCode != "FAILED" {
		t.Fatalf("nil request sample = %+v", s)
	}

	// Delay canceled before sending returns canceled sample.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	delayNode := Node{ID: "d", Type: "request", Config: NodeConfig{Request: req("GET", srv.URL+"/ok"), DelayMs: 100}}
	s, _ = ftNil.request(ctx, delayNode, map[string]string{}, "jar")
	if !s.canceled {
		t.Fatalf("expected canceled sample, got %+v", s)
	}

	// Expected status mismatch classifies as HTTP error with retry exhaustion and HTTP_4xx.
	failFlow := &Flow{Vars: map[string]string{"base": srv.URL}, Graph: Graph{
		Nodes: []Node{
			{ID: "s", Type: "start"},
			{ID: "f", Type: "request", Label: "Fail", Config: NodeConfig{Request: req("GET", "{{base}}/fail"), RetryCount: 1, ExpectedStatus: "200"}},
		},
		Edges: []Edge{{Source: "s", Target: "f", Branch: "next"}},
	}}
	res, err := Run(context.Background(), Scenario{Flow: failFlow, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 2}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Failed != 2 || len(res.ErrorGroups) == 0 || res.ErrorGroups[0].Code != "HTTP_4xx" {
		t.Fatalf("expected HTTP_4xx errors, got failed=%d groups=%+v", res.Failed, res.ErrorGroups)
	}
}

func TestLoadtestCovExtraScenarioValidationAndPlan(t *testing.T) {
	validReq := &httpexec.HTTPExecRequest{Method: "GET", URL: "http://example.test/x"}
	g := &Flow{Graph: Graph{Nodes: []Node{{ID: "r", Type: "request", Config: NodeConfig{Request: req("GET", "http://example.test")}}}}}
	zero := 0.0
	invalid := []Scenario{
		{Request: validReq, Flow: g, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}},
		{Grpc: &grpc.CallRequest{Address: ""}, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}},
		{Request: &httpexec.HTTPExecRequest{URL: ""}, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}},
		{Request: &httpexec.HTTPExecRequest{URL: "{{x}}/y"}, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}},
		{Request: &httpexec.HTTPExecRequest{URL: "ftp://x"}, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}},
		{Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1, ThinkTimeMs: -1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1, ThinkTimeMs: 100, ThinkTimeMaxMs: 50}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1, ThinkTimeMs: 100, ThinkTimeMaxMs: maxThinkTimeMs + 1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorProbe, Count: 0}},
		{Request: validReq, Workload: Workload{Executor: ExecutorProbe, Count: 1, GapMs: -1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorProbe, Count: 1, GapMs: MaxGapMs + 1}},
		{Request: validReq, Workload: Workload{Executor: "bogus"}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1, WarmupIterations: -1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: -1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1, WarmupS: -1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1, WarmupIterations: 1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 0, Iterations: 1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 10, WarmupS: 10}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: MaxDurationS + 1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 0, TargetVUs: 1}}}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 1, TargetVUs: -1}}}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 1, TargetVUs: 1, RampS: new(2.0)}}}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: MaxDurationS, TargetVUs: 1}, {DurationS: 1, TargetVUs: 1}}}},
		{Request: validReq, Workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 0}},
		{Request: validReq, Workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 1, DurationS: 1, RPS: 1, WarmupS: -1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 1, DurationS: 1, RPS: 0}},
		{Request: validReq, Workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 1, DurationS: 0, RPS: 1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 1, DurationS: 1, RPS: 1, WarmupS: 1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 1, Stages: []Stage{{DurationS: 0, TargetRPS: 1}}}},
		{Request: validReq, Workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 1, Stages: []Stage{{DurationS: 1, TargetRPS: -1}}}},
		{Request: validReq, Workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 1, Stages: []Stage{{DurationS: 1, TargetRPS: 1, RampS: new(2.0)}}}},
		{Request: validReq, Workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 1, Stages: []Stage{{DurationS: 1, TargetRPS: 0}}}},
		{Request: validReq, Workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 1, Stages: []Stage{{DurationS: MaxDurationS, TargetRPS: 1}, {DurationS: 1, TargetRPS: 1}}}},
	}
	for i, s := range invalid {
		if err := s.Validate(); err == nil {
			t.Errorf("invalid scenario %d validated", i)
		}
	}
	validScenarios := []Scenario{
		{Grpc: &grpc.CallRequest{Address: "a", Service: "s", Method: "m"}, Workload: Workload{Executor: ExecutorProbe, Count: 1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1, ThinkTimeMs: 0, ThinkTimeMaxMs: 0}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorVUs, Stages: []Stage{{DurationS: 1, TargetVUs: 1}}}},
		{Request: validReq, Workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 1, DurationS: 1, RPS: 1}},
		{Request: validReq, Workload: Workload{Executor: ExecutorArrivalRate, MaxVUs: 1, Stages: []Stage{{DurationS: 1, TargetRPS: 1}}}},
	}
	for i, s := range validScenarios {
		if err := s.Validate(); err != nil {
			t.Errorf("valid scenario %d: %v", i, err)
		}
	}

	// StressConfig.workload modes.
	plan := Plan{Format: PlanFormat, Version: 1, FlowName: "f", Graph: g.Graph, Config: StressConfig{Mode: "iterations", VUs: 2, Iterations: 5}}
	sc, err := plan.Scenario(FlowInput{Vars: map[string]string{"a": "b"}})
	if err != nil || sc.Flow == nil || sc.Workload.Iterations != 5 || sc.Workload.VUs != 2 {
		t.Fatalf("iterations plan: %v %+v", err, sc)
	}
	if _, err := (Plan{Format: "bad"}).Scenario(FlowInput{}); err == nil {
		t.Fatal("bad format must fail")
	}
	// iterations with ramp-up becomes a single stage.
	ramp := StressConfig{Mode: "iterations", VUs: 2, Iterations: 5, RampUpS: 2}
	if w, err := ramp.workload(); err != nil || len(w.Stages) != 1 || w.Stages[0].RampS == nil {
		t.Fatalf("iterations ramp: %v %+v", err, w)
	}
	if _, err := (StressConfig{Mode: "iterations"}).workload(); err == nil {
		t.Fatal("iterations 0 must fail")
	}
	// duration with and without ramp.
	if w, err := (StressConfig{Mode: "duration", VUs: 2, DurationS: 5, RampUpS: 10}).workload(); err != nil || len(w.Stages) != 1 || *w.Stages[0].RampS != 5 {
		t.Fatalf("duration ramp: %v %+v", err, w)
	}
	if w, err := (StressConfig{Mode: "duration", VUs: 2, DurationS: 5}).workload(); err != nil || w.DurationS != 5 || len(w.Stages) != 0 {
		t.Fatalf("duration flat: %v %+v", err, w)
	}
	if _, err := (StressConfig{Mode: "duration", VUs: 2}).workload(); err == nil {
		t.Fatal("duration 0 must fail")
	}
	if _, err := (StressConfig{Mode: "stages"}).workload(); err == nil {
		t.Fatal("stages empty must fail")
	}
	if _, err := (StressConfig{Mode: "stages", Stages: []StressStage{{DurationS: 1, TargetVUs: 0}}}).workload(); err == nil {
		t.Fatal("stages peak 0 must fail")
	}
	if w, err := (StressConfig{Mode: "stages", Stages: []StressStage{{Label: "l", DurationS: 1, TargetVUs: 2, RampS: 1, Measure: true}, {DurationS: 1, TargetVUs: 0}}}).workload(); err != nil || len(w.Stages) != 2 || w.Stages[1].Unmeasured != true {
		t.Fatalf("stages: %v %+v", err, w)
	}
	if w, err := (StressConfig{Mode: "rate", VUs: 5, RPS: 10, DurationS: 3, RampUpS: 2}).workload(); err != nil || w.Executor != ExecutorArrivalRate || len(w.Stages) != 2 || w.WarmupS != 2 {
		t.Fatalf("rate ramp: %v %+v", err, w)
	}
	if w, err := (StressConfig{Mode: "rate", VUs: 5, RPS: 10, DurationS: 3}).workload(); err != nil || w.RPS != 10 || w.DurationS != 3 {
		t.Fatalf("rate flat: %v %+v", err, w)
	}
	if _, err := (StressConfig{Mode: "unknown"}).workload(); err == nil {
		t.Fatal("unknown mode must fail")
	}
	maxErr := 2.5
	plan2 := Plan{Format: PlanFormat, Version: 1, FlowName: "f", Graph: g.Graph, Config: StressConfig{Mode: "iterations", VUs: 1, Iterations: 1, MaxErrorPct: &maxErr, DatasetMode: "random"}}
	sf, err := ScenarioFileOf(plan2)
	if err != nil || sf.Data == nil || sf.Data.Mode != "random" || sf.Gates == nil || *sf.Gates.MaxErrorPct != 2.5 {
		t.Fatalf("ScenarioFileOf: %v %+v", err, sf)
	}
	// ScenarioFileOf error propagates from workload.
	if _, err := ScenarioFileOf(Plan{Graph: g.Graph, Config: StressConfig{Mode: "bad"}}); err == nil {
		t.Fatal("ScenarioFileOf bad config must fail")
	}
	_ = zero
}

func TestLoadtestCovExtraScenarioFileParsing(t *testing.T) {
	wl := Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}
	valid := ScenarioFile{Name: "req", Workload: wl, Target: ScenarioTarget{Kind: "request", Request: &requestcontract.Request{Method: "POST", URL: "http://example.test"}}}
	data, err := valid.Encode()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseScenarioFile(data)
	if err != nil || parsed.Name != "req" {
		t.Fatalf("parse: %v %+v", err, parsed)
	}
	sc, err := parsed.Scenario(FlowInput{Vars: map[string]string{"v": "1"}})
	if err != nil || sc.Flow == nil || sc.Flow.Graph.Nodes[0].Label != "POST http://example.test" {
		t.Fatalf("request scenario: %v %+v", err, sc)
	}
	// Request with a name keeps it.
	named := valid
	named.Target.Request = &requestcontract.Request{Name: "My call", Method: "GET", URL: "http://example.test"}
	sc2, err := named.Scenario(FlowInput{})
	if err != nil || sc2.Flow.Graph.Nodes[0].Label != "My call" {
		t.Fatalf("named request scenario: %v %+v", err, sc2)
	}
	// gRPC target.
	grpcFile := ScenarioFile{Name: "g", Workload: wl, Target: ScenarioTarget{Kind: "grpc", Grpc: &grpc.CallRequest{Address: "a", Service: "s", Method: "m"}}}
	sc3, err := grpcFile.Scenario(FlowInput{})
	if err != nil || sc3.Grpc == nil || sc3.Grpc.Service != "s" {
		t.Fatalf("grpc scenario: %v %+v", err, sc3)
	}
	// Flow target with dataset mode.
	g := Graph{Nodes: []Node{{ID: "r", Type: "request", Config: NodeConfig{Request: req("GET", "http://example.test")}}}}
	flowFile := ScenarioFile{Name: "f", Workload: wl, Target: ScenarioTarget{Kind: "flow", Graph: &g}, Data: &DataRef{Mode: "shared"}}
	sc4, err := flowFile.Scenario(FlowInput{Vars: map[string]string{"a": "b"}})
	if err != nil || sc4.Flow.DatasetMode != "shared" || sc4.Flow.Vars["a"] != "b" {
		t.Fatalf("flow scenario: %v %+v", err, sc4)
	}

	if _, err := ParseScenarioFile([]byte("{bad")); err == nil {
		t.Fatal("bad json must fail")
	}
	if _, err := ParseScenarioFile([]byte(`{"format":"nope","version":1}`)); err == nil {
		t.Fatal("wrong format must fail")
	}
	if _, err := ParseScenarioFile([]byte(`{"format":"adomnia-loadtest","version":2}`)); err == nil {
		t.Fatal("wrong version must fail")
	}
	badChecks := []ScenarioFile{
		{Target: ScenarioTarget{Kind: "request"}},
		{Target: ScenarioTarget{Kind: "flow"}},
		{Target: ScenarioTarget{Kind: "grpc"}},
		{Target: ScenarioTarget{Kind: "other"}},
	}
	for i, f := range badChecks {
		if err := f.check(); err == nil {
			t.Errorf("bad check %d passed", i)
		}
		if _, err := f.Encode(); err == nil {
			t.Errorf("bad encode %d passed", i)
		}
		if _, err := f.Scenario(FlowInput{}); err == nil {
			t.Errorf("bad scenario %d passed", i)
		}
	}
	if _, err := ScenarioFileName(""); err == nil {
		t.Fatal("empty name must fail")
	}
	if _, err := ScenarioFileName("a..b"); err == nil {
		t.Fatal("dotdot name must fail")
	}
	if _, err := ScenarioFileName(strings.Repeat("a", 81)); err == nil {
		t.Fatal("long name must fail")
	}
	name, err := ScenarioFileName("  my test/one!  ")
	if err != nil || name != "my test-one.loadtest.json" {
		t.Fatalf("sanitized name = %q %v", name, err)
	}
}

func TestLoadtestCovExtraScenarioFS(t *testing.T) {
	if _, err := workspaceDir(""); err == nil {
		t.Fatal("empty folder must fail")
	}
	if _, err := workspaceDir(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing folder must fail")
	}
	file := filepath.Join(t.TempDir(), "f.txt")
	_ = os.WriteFile(file, []byte("x"), 0o644)
	if _, err := workspaceDir(file); err == nil {
		t.Fatal("file is not a folder")
	}
	folder := t.TempDir()
	if entries, err := ListScenarioFiles(folder); err != nil || len(entries) != 0 {
		t.Fatalf("missing scenario dir should list empty: %v %v", entries, err)
	}
	badFile := ScenarioFile{Name: "bad", Target: ScenarioTarget{Kind: "nope"}}
	if _, err := SaveScenarioFile(folder, badFile); err == nil {
		t.Fatal("invalid scenario should not save")
	}
	if _, err := SaveScenarioFile(folder, ScenarioFile{Name: "", Target: ScenarioTarget{Kind: "request", Request: &requestcontract.Request{URL: "http://x"}}}); err == nil {
		t.Fatal("empty name should not save")
	}
	valid := ScenarioFile{Name: "Beta", Target: ScenarioTarget{Kind: "request", Request: &requestcontract.Request{URL: "http://x"}}}
	path, err := SaveScenarioFile(folder, valid)
	if err != nil {
		t.Fatal(err)
	}
	alpha := ScenarioFile{Name: "Alpha", Target: ScenarioTarget{Kind: "flow", Graph: &Graph{Nodes: []Node{{ID: "r", Type: "request", Config: NodeConfig{Request: req("GET", "http://x")}}}}}}
	if _, err := SaveScenarioFile(folder, alpha); err != nil {
		t.Fatal(err)
	}
	dir, _ := workspaceDir(folder)
	_ = os.Mkdir(filepath.Join(dir, "subdir.loadtest.json"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "ignored.txt"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "corrupt.loadtest.json"), []byte("{bad"), 0o644)
	entries, err := ListScenarioFiles(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0].Name != "Alpha" || entries[0].Target != "flow" {
		t.Fatalf("first entry = %+v", entries[0])
	}
	foundCorrupt := false
	for _, e := range entries {
		if e.Name == "corrupt" && e.Error != "" {
			foundCorrupt = true
		}
	}
	if !foundCorrupt {
		t.Fatalf("corrupt entry missing error: %+v", entries)
	}
	if _, err := ReadScenarioFile(file); err == nil {
		t.Fatal("wrong suffix must fail")
	}
	if _, err := ReadScenarioFile(filepath.Join(dir, "nope.loadtest.json")); err == nil {
		t.Fatal("missing file must fail")
	}
	if _, err := ReadScenarioFile(path); err != nil {
		t.Fatal(err)
	}

	// Legacy settings with an in-memory store.
	mem := map[string][]byte{}
	h := &History{
		Put: func(b, k string, v []byte) error { mem[b+"|"+k] = v; return nil },
		Get: func(b, k string) ([]byte, error) { return mem[b+"|"+k], nil },
		List: func(b, p string) ([]string, error) {
			var out []string
			for k := range mem {
				if strings.HasPrefix(k, b+"|"+p) {
					out = append(out, strings.TrimPrefix(k, b+"|"))
				}
			}
			return out, nil
		},
		Delete: func(b, k string) error { delete(mem, b+"|"+k); return nil },
	}
	if err := h.SaveSettings("", jsontext.Value(`{}`)); err == nil {
		t.Fatal("empty settings name must fail")
	}
	if err := h.SaveSettings("x", jsontext.Value(`not json`)); err == nil {
		t.Fatal("invalid settings json must fail")
	}
	if err := h.SaveSettings("x", nil); err == nil {
		t.Fatal("nil settings must fail")
	}
	if err := h.SaveSettings("one", jsontext.Value(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := h.SaveSettings("two", jsontext.Value(`{"a":2}`)); err != nil {
		t.Fatal(err)
	}
	names, err := h.SavedScenarios()
	if err != nil || len(names) != 2 {
		t.Fatalf("SavedScenarios = %v %v", names, err)
	}
	loaded, err := h.LoadSettings("one")
	if err != nil || string(loaded) != `{"a":1}` {
		t.Fatalf("LoadSettings = %s %v", loaded, err)
	}
	if _, err := h.LoadSettings("missing"); err == nil {
		t.Fatal("missing settings must fail")
	}
	// Error paths on list/get.
	hErr := &History{
		Put:  func(string, string, []byte) error { return nil },
		Get:  func(string, string) ([]byte, error) { return nil, errors.New("boom") },
		List: func(string, string) ([]string, error) { return nil, errors.New("boom") },
	}
	if _, err := hErr.SavedScenarios(); err == nil {
		t.Fatal("list error must propagate")
	}
	if _, err := hErr.LoadSettings("x"); err == nil {
		t.Fatal("get error must propagate")
	}
}

func TestLoadtestCovExtraHistoryEdges(t *testing.T) {
	r := Result{Name: "n", StartedAt: "not-a-date", Executor: ExecutorVUs, P95Ms: 5, GateFailures: []string{"g"}, Aborted: true, AbortReason: "why"}
	if key := historyKey(r, "id"); !strings.HasSuffix(key, "-id") {
		t.Fatalf("historyKey fallback = %q", key)
	}
	summary := summarize("id", r)
	if summary.Target != "" || summary.P95Ms != 5 || summary.Aborted != true || summary.AbortReason != "why" {
		t.Fatalf("summarize = %+v", summary)
	}
	// Invalid UTF-8 in a string field makes json.Marshal fail, covering encode error paths.
	bad := Result{StartedAt: "2026-01-01T00:00:00Z", Name: string([]byte{0xff, 0xfe})}
	mem := map[string][]byte{}
	putErr := error(nil)
	listErr := error(nil)
	getErr := error(nil)
	deleteErr := error(nil)
	h := &History{
		Put: func(b, k string, v []byte) error {
			if putErr != nil {
				return putErr
			}
			mem[b+"|"+k] = v
			return nil
		},
		Get: func(b, k string) ([]byte, error) {
			if getErr != nil {
				return nil, getErr
			}
			return mem[b+"|"+k], nil
		},
		List: func(b, p string) ([]string, error) {
			if listErr != nil {
				return nil, listErr
			}
			var out []string
			for k := range mem {
				if strings.HasPrefix(k, b+"|"+p) {
					out = append(out, strings.TrimPrefix(k, b+"|"))
				}
			}
			return out, nil
		},
		Delete: func(b, k string) error {
			if deleteErr != nil {
				return deleteErr
			}
			delete(mem, b+"|"+k)
			return nil
		},
	}
	if _, err := h.Save("x", bad); err == nil {
		t.Fatal("invalid utf8 run should fail to encode")
	}
	putErr = errors.New("put down")
	if _, err := h.Save("x", r); err == nil {
		t.Fatal("put error must propagate")
	}
	if _, err := h.Import(Result{StartedAt: "2026-01-01T00:00:00Z"}); err == nil {
		t.Fatal("import save error must propagate")
	}
	putErr = nil
	listErr = errors.New("list down")
	if _, err := h.Runs(); err == nil {
		t.Fatal("list error must propagate")
	}
	if _, err := h.Import(Result{StartedAt: "2026-01-01T00:00:00Z"}); err == nil {
		t.Fatal("import list error must propagate")
	}
	listErr = nil
	getErr = errors.New("get down")
	if _, err := h.Run("id"); err == nil {
		t.Fatal("get error must propagate")
	}
	if _, err := h.Runs(); err != nil {
		t.Fatalf("runs with get error should skip: %v", err)
	}
	getErr = nil
	if _, err := h.Run("missing"); err == nil {
		t.Fatal("missing run must fail")
	}
	mem[historyBucket+"|"+resultPrefix+"bad"] = []byte("{bad")
	if _, err := h.Run("bad"); err == nil {
		t.Fatal("corrupt run must fail")
	}
	mem[historyBucket+"|"+summaryPrefix+"bad"] = []byte("{bad")
	runs, err := h.Runs()
	if err != nil || len(runs) != 0 {
		t.Fatalf("bad summary should be skipped: %v %v", runs, err)
	}
	deleteErr = errors.New("delete down")
	if err := h.DeleteRun("x"); err == nil {
		t.Fatal("delete error must propagate")
	}
	deleteErr = nil
	if err := h.DeleteRun("x"); err != nil {
		t.Fatal(err)
	}
	// Import without StartAt.
	if _, err := h.Import(Result{}); err == nil {
		t.Fatal("import without start must fail")
	}
	// Import duplicate returns existing.
	good := Result{Name: "dup", StartedAt: "2026-01-02T03:04:05Z"}
	if _, err := h.Import(good); err != nil {
		t.Fatal(err)
	}
	dup, err := h.Import(good)
	if err != nil || dup.Name != "dup" {
		t.Fatalf("duplicate import = %+v %v", dup, err)
	}
	// Saving with Put failing only for summary key covers summary encode/put branch.
	putErr = nil
	h.Put = func(b, k string, v []byte) error {
		if strings.Contains(k, summaryPrefix) {
			return errors.New("summary put")
		}
		mem[b+"|"+k] = v
		return nil
	}
	if _, err := h.Save("y", r); err == nil {
		t.Fatal("summary put error must propagate")
	}
	// prune tolerates List errors.
	h.Put = func(b, k string, v []byte) error { mem[b+"|"+k] = v; return nil }
	listErr = errors.New("list down")
	h.prune()
	listErr = nil
}

func TestLoadtestCovExtraMigrateLegacyAndManager(t *testing.T) {
	mem := map[string][]byte{}
	putErr := error(nil)
	h := &History{
		Put: func(b, k string, v []byte) error {
			if putErr != nil && k == "migrated:ltresult" {
				return putErr
			}
			mem[b+"|"+k] = v
			return nil
		},
		Get: func(b, k string) ([]byte, error) {
			if errB, ok := mem[b+"|"+k]; ok {
				return errB, nil
			}
			return nil, nil
		},
		List: func(b, p string) ([]string, error) {
			var out []string
			for k := range mem {
				if strings.HasPrefix(k, b+"|"+p) {
					out = append(out, strings.TrimPrefix(k, b+"|"))
				}
			}
			return out, nil
		},
		Delete: func(b, k string) error { delete(mem, b+"|"+k); return nil },
	}
	mem["workspace|ltresult/bad"] = []byte("{bad")
	mem["workspace|ltresult/good"] = []byte(`{"name":"good","timestamp":"2026-01-02T03:04:05Z","result":{"executor":"vus","startedAt":"2026-01-02T03:04:05Z"}}`)
	h.MigrateLegacyResults()
	if mem[historyBucket+"|migrated:ltresult"] == nil {
		t.Fatal("migration marker not written")
	}
	runs, _ := h.Runs()
	if len(runs) != 1 || runs[0].Name != "good" {
		t.Fatalf("migrated runs = %+v", runs)
	}

	// Manager: invalid scenario, busy, stop, error run, history save success and failure.
	m := NewManager()
	if _, err := m.Start(Scenario{Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}}); err == nil {
		t.Fatal("invalid scenario must not start")
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	var events []string
	m.SetEmitter(func(event string, payload any) {
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
		select {
		case <-started:
		default:
			close(started)
		}
		_ = release
	})
	m.runFn = func(ctx context.Context, s Scenario, progress func(Progress)) (Result, error) {
		progress(Progress{ElapsedS: 1})
		<-ctx.Done()
		return Result{Aborted: true}, nil
	}
	id, err := m.Start(Scenario{Request: &httpexec.HTTPExecRequest{URL: "http://127.0.0.1:1"}, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if m.Running() != id {
		t.Fatalf("running = %q, want %q", m.Running(), id)
	}
	if _, err := m.Start(Scenario{Request: &httpexec.HTTPExecRequest{URL: "http://127.0.0.1:1"}, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}}); !errors.Is(err, ErrBusy) {
		t.Fatalf("second start err = %v, want ErrBusy", err)
	}
	m.Stop("other")
	m.Stop(id)
	deadline := time.Now().Add(2 * time.Second)
	for m.Running() != "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if m.Running() != "" {
		t.Fatal("run did not finish")
	}
	// history save on finish.
	h2 := &History{
		Put:    func(b, k string, v []byte) error { mem[b+"|"+k] = v; return nil },
		Get:    h.Get,
		List:   h.List,
		Delete: h.Delete,
	}
	m2 := NewManager()
	m2.SetHistory(h2)
	done := make(chan struct{}, 2)
	m2.SetEmitter(func(event string, payload any) { done <- struct{}{} })
	m2.runFn = func(ctx context.Context, s Scenario, progress func(Progress)) (Result, error) {
		return Result{StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Executor: ExecutorVUs, Name: "ok"}, nil
	}
	if _, err := m2.Start(Scenario{Request: &httpexec.HTTPExecRequest{URL: "http://127.0.0.1:1"}, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("finished event not received")
	}
	time.Sleep(20 * time.Millisecond)
	if m2.History() == nil {
		t.Fatal("history not attached")
	}
	foundOK := false
	if runs, _ := h2.Runs(); runs != nil {
		for _, run := range runs {
			if run.Name == "ok" {
				foundOK = true
			}
		}
	}
	if !foundOK {
		t.Fatalf("history missing ok run: %+v", mem)
	}
	// run error path and history save error path.
	m3 := NewManager()
	m3.SetEmitter(func(string, any) {})
	m3.SetHistory(&History{Put: func(string, string, []byte) error { return errors.New("save down") }, List: h.List})
	m3.runFn = func(ctx context.Context, s Scenario, progress func(Progress)) (Result, error) {
		return Result{}, errors.New("cannot start")
	}
	if _, err := m3.Start(Scenario{Request: &httpexec.HTTPExecRequest{URL: "http://127.0.0.1:1"}, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	m3.runFn = func(ctx context.Context, s Scenario, progress func(Progress)) (Result, error) {
		return Result{StartedAt: time.Now().UTC().Format(time.RFC3339Nano)}, nil
	}
	if _, err := m3.Start(Scenario{Request: &httpexec.HTTPExecRequest{URL: "http://127.0.0.1:1"}, Workload: Workload{Executor: ExecutorVUs, VUs: 1, Iterations: 1}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	m3.Shutdown()
	// Shutdown when idle is a no-op; nil emitter send is safe.
	NewManager().Shutdown()
	var _ = json.Unmarshal
}
