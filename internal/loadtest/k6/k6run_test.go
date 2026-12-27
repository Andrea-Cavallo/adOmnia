package k6

import (
	"errors"
	"testing"
)

func TestParseProgress(t *testing.T) {
	for _, tc := range []struct {
		name string
		line string
		want LoadRunProgress
	}{
		{name: "seconds", line: "running (01.0s), 2/2 VUs, 8 complete and 0 interrupted iterations", want: LoadRunProgress{ElapsedMs: 1000, VUs: 2, MaxVUs: 2, Iterations: 8}},
		{name: "minutes and interrupted", line: "running (0m04.0s), 0/2 VUs, 38 complete and 2 interrupted iterations", want: LoadRunProgress{ElapsedMs: 4000, MaxVUs: 2, Iterations: 38, Interrupted: 2}},
		{name: "hours", line: "running (1h02m03.5s), 140/200 VUs, 99012 complete and 0 interrupted iterations", want: LoadRunProgress{ElapsedMs: 3723500, VUs: 140, MaxVUs: 200, Iterations: 99012}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseProgress(tc.line)
			if !ok || got != tc.want {
				t.Errorf("ParseProgress(%q) = %+v, %v; want %+v", tc.line, got, ok, tc.want)
			}
		})
	}
	for _, line := range []string{
		"main   [  25% ] 2 VUs  1.0s/4s",
		"running (unknown), 1/2 VUs, 0 complete and 0 interrupted iterations",
		"running (1s), 999999999999999999999999/2 VUs, 0 complete and 0 interrupted iterations",
	} {
		if _, ok := ParseProgress(line); ok {
			t.Errorf("ParseProgress(%q) should fail", line)
		}
	}
}

func TestParseDashboardURL(t *testing.T) {
	for line, want := range map[string]string{
		" web dashboard: http://127.0.0.1:18090": "http://127.0.0.1:18090",
		"web dashboard: https://localhost:5665":  "https://localhost:5665",
		"        output: -":                      "",
	} {
		if got := ParseDashboardURL(line); got != want {
			t.Errorf("ParseDashboardURL(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestRunStatus(t *testing.T) {
	for _, tc := range []struct {
		code    int
		stopped bool
		err     error
		want    string
	}{
		{0, false, nil, "passed"},
		{0, true, nil, "passed"},
		{99, false, nil, "failed"},
		{99, true, nil, "failed"},
		{105, true, nil, "stopped"},
		{-1, true, nil, "stopped"},
		{107, false, nil, "error"},
		{0, false, errors.New("boom"), "error"},
	} {
		if got := RunStatus(tc.code, tc.stopped, tc.err); got != tc.want {
			t.Errorf("RunStatus(%d, %v, %v) = %q, want %q", tc.code, tc.stopped, tc.err, got, tc.want)
		}
	}
}

func TestPlannedDurationMs(t *testing.T) {
	for _, tc := range []struct {
		name string
		test LoadTest
		want int64
	}{
		{name: "no flow", test: LoadTest{}, want: 0},
		{name: "constant", test: LoadTest{Scenarios: []LoadScenario{{Executor: LoadExecutor{Type: "constant-vus", DurationMs: 60000}}}}, want: 60000},
		{name: "stages", test: LoadTest{Scenarios: []LoadScenario{{Executor: LoadExecutor{Type: "ramping-vus", Stages: []LoadStage{{DurationMs: 1000}, {DurationMs: 2500}}}}}}, want: 3500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := PlannedDurationMs(tc.test); got != tc.want {
				t.Errorf("PlannedDurationMs() = %d, want %d", got, tc.want)
			}
		})
	}
}
