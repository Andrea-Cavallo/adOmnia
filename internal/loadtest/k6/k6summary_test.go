package k6

import "testing"

const recordedSummary = `{"metrics":{
  "http_reqs":{"rate":9.85,"count":40},
  "http_req_failed":{"passes":2,"fails":38,"thresholds":{"rate<0.01":true},"value":0.05},
  "vus_max":{"max":2,"value":2,"min":2},
  "checks":{"fails":1,"passes":39,"thresholds":{"rate>0.9":false},"value":0.975},
  "http_req_duration":{"p(90)":2.08,"p(95)":2.41,"p(99)":2.89,"avg":1.43,"min":0.69,"med":1.33,"max":3.2,"thresholds":{"p(95)<300":false}},
  "http_req_duration{step:login}":{"p(90)":2,"p(95)":2.5,"p(99)":4.5,"avg":1.5,"min":0.7,"med":1.2,"max":5,"thresholds":{"p(99)<4":true}},
  "http_reqs{step:login}":{"count":40,"rate":9.85},
  "http_req_failed{step:login}":{"passes":2,"fails":38,"value":0.05},
  "checks{step:login}":{"passes":39,"fails":1,"value":0.975},
  "iterations":{"rate":9.85,"count":40}
}}`

func TestApplySummaryReadsTotalsStepsAndThresholds(t *testing.T) {
	test := LoadTest{Thresholds: []LoadThreshold{
		{Metric: "http_req_duration", Stat: "p(95)", Op: "<", Value: 300},
		{Metric: "http_req_duration", Stat: "p(99)", Op: "<", Value: 4, Step: "st-login"},
		{Metric: "http_req_failed", Stat: "rate", Op: "<", Value: 0.01},
		{Metric: "checks", Stat: "rate", Op: ">", Value: 0.9},
		{Metric: "http_req_duration", Stat: "max", Op: "<", Value: 1, Step: "st-gone"},
	}}
	result := LoadRunResult{Totals: LoadRunTotals{Interrupted: 3}}
	if err := ApplySummary(&result, []byte(recordedSummary), test, []ExportStep{{StepID: "st-login", Tag: "login"}}); err != nil {
		t.Fatal(err)
	}
	totals := result.Totals
	if totals.Requests != 40 || totals.FailedCount != 2 || totals.FailedRate != 0.05 || totals.ChecksPassed != 39 || totals.ChecksFailed != 1 || totals.Iterations != 40 || totals.MaxVUs != 2 || totals.P95 != 2.41 || totals.Interrupted != 3 {
		t.Errorf("totals = %+v", totals)
	}
	if len(result.Steps) != 1 || result.Steps[0].Requests != 40 || result.Steps[0].P99 != 4.5 || result.Steps[0].FailedRate != 0.05 || result.Steps[0].ChecksFailed != 1 {
		t.Errorf("steps = %+v", result.Steps)
	}
	want := []struct {
		expression string
		ok         bool
		actual     float64
	}{{"p(95)<300", true, 2.41}, {"p(99)<4", false, 4.5}, {"rate<0.01", false, 0.05}, {"rate>0.9", true, 0.975}}
	if len(result.Thresholds) != len(want) {
		t.Fatalf("thresholds = %+v", result.Thresholds)
	}
	for index, threshold := range result.Thresholds {
		if threshold.Expression != want[index].expression || threshold.Ok != want[index].ok || threshold.Actual != want[index].actual || !threshold.HasActual {
			t.Errorf("threshold %d = %+v, want %+v", index, threshold, want[index])
		}
	}
	if result.Thresholds[1].StepID != "st-login" {
		t.Error("a step threshold keeps its step")
	}
}

func TestApplySummaryRefusesBrokenJSON(t *testing.T) {
	if err := ApplySummary(&LoadRunResult{}, []byte("{"), LoadTest{}, nil); err == nil {
		t.Fatal("expected an error")
	}
}

func TestApplySummaryRefusesNilResult(t *testing.T) {
	if err := ApplySummary(nil, []byte(recordedSummary), LoadTest{}, nil); err == nil {
		t.Fatal("expected an error")
	}
}
