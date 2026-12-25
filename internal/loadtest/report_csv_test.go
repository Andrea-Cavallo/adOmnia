package loadtest

import (
	"strings"
	"testing"
)

// F-569ef69cfa: scenario-controlled step labels and error texts reach the CSV
// report cells verbatim, so a label such as =cmd|'/c calc'!A1 would execute as
// a formula when the victim opens the report in a spreadsheet application.
func TestReportCSVNeutralizesFormulas(t *testing.T) {
	r := Result{
		Name: "scenario",
		Steps: []StepResult{
			{Step: "=cmd|'/c calc'!A1", Count: 3, Errors: 1, ErrorPct: 33.3, MinMs: 1, AvgMs: 2, P50Ms: 2, P90Ms: 2, P95Ms: 2, P99Ms: 2, MaxMs: 2},
			{Step: "plain step", Count: 1},
			{Step: "  +SUM(A1:A2)", Count: 2},
			{Step: "@rush", Count: 1},
			{Step: "-2+3", Count: 1},
		},
		Timeline: []TimelinePoint{
			{Step: "=cmd|'/c calc'!A1", Error: "@SUM(1,1)", Status: 500},
			{Step: "plain step", Error: "connection refused", Status: 200, Ok: true},
		},
		Successful: 2,
		Failed:     1,
	}

	steps, err := Render(r, ReportCSV)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"'=cmd|'/c calc'!A1", "'  +SUM(A1:A2)", "'@rush", "'-2+3", "plain step"} {
		if !strings.Contains(string(steps), want) {
			t.Errorf("steps csv missing %q:\n%s", want, steps)
		}
	}
	if strings.Contains(string(steps), "\n=cmd") || strings.HasPrefix(string(steps), "=cmd") {
		t.Errorf("raw formula step label leaked into steps csv:\n%s", steps)
	}

	samples, err := Render(r, ReportSamples)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"'=cmd|'/c calc'!A1", "'@SUM(1,1)", "connection refused"} {
		if !strings.Contains(string(samples), want) {
			t.Errorf("samples csv missing %q:\n%s", want, samples)
		}
	}
	if strings.Contains(string(samples), ",@SUM") || strings.Contains(string(samples), "\n=cmd") {
		t.Errorf("raw formula cell leaked into samples csv:\n%s", samples)
	}
}
