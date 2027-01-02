package loadtest

import (
	"strings"
	"testing"
)

// reportVariantFixture is a canonical Result with every report section populated.
func reportVariantFixture() Result {
	return Result{
		Name: "Checkout", Executor: ExecutorVUs,
		StartedAt: "2026-01-01T00:00:00Z", EndedAt: "2026-01-01T00:00:10Z",
		Successful: 90, Failed: 10, ErrorRate: 10, Throughput: 9.5,
		MinMs: 1, AvgMs: 20, P50Ms: 10, P95Ms: 42, P99Ms: 80, P999Ms: 120, MaxMs: 200,
		TotalTimeMs: 10000, MaxVUs: 5,
		StatusCodes: map[int]int{200: 90, 500: 10},
		Steps:       []StepResult{{ID: "a", Step: "Pay", Count: 100, Errors: 10, ErrorPct: 10, MinMs: 1, AvgMs: 20, P50Ms: 10, P90Ms: 30, P95Ms: 42, P99Ms: 80, MaxMs: 200}},
		ErrorGroups: []ErrorGroup{{Code: "HTTP_5xx", Message: "server error", Count: 10}},
		Manifest: &Manifest{
			Target: "request", TargetLabel: "Orders", ScenarioHash: "abcdef1234567890", Seed: 7,
			AppVersion: "1.2.3", Commit: "deadbeefcafe1234", OS: "linux", Arch: "amd64", CPUs: 8, GoVersion: "go1.27.5",
		},
	}
}

func TestReportFormatVariants(t *testing.T) {
	r := reportVariantFixture()
	t.Run("empty format is JSON with a trailing newline", func(t *testing.T) {
		data, err := Render(r, "")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(string(data), "\n") || !strings.Contains(string(data), `"name": "Checkout"`) {
			t.Fatalf("json = %s", data)
		}
		byName, err := Render(r, ReportJSON)
		if err != nil {
			t.Fatal(err)
		}
		if string(byName) != string(data) {
			t.Fatal("empty format and json differ")
		}
	})
	t.Run("markdown alias", func(t *testing.T) {
		byAlias, err := Render(r, "markdown")
		if err != nil {
			t.Fatal(err)
		}
		byConstant, err := Render(r, ReportMarkdown)
		if err != nil {
			t.Fatal(err)
		}
		if string(byAlias) != string(byConstant) {
			t.Fatal("markdown alias and md differ")
		}
	})
	t.Run("every documented format renders", func(t *testing.T) {
		for _, format := range []string{ReportJSON, ReportMarkdown, ReportHTML, ReportJUnit, ReportCSV, ReportSamples} {
			data, err := Render(r, format)
			if err != nil {
				t.Fatalf("%s: %v", format, err)
			}
			if len(data) == 0 {
				t.Fatalf("%s: empty report", format)
			}
		}
	})
	t.Run("unknown format", func(t *testing.T) {
		if _, err := Render(r, "pdf"); err == nil || !strings.Contains(err.Error(), `unknown report format "pdf"`) {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestReportVerdictAndTitleVariants(t *testing.T) {
	for _, test := range []struct {
		name   string
		result Result
		want   string
	}{
		{name: "passed", result: Result{}, want: "PASSED"},
		{name: "aborted", result: Result{Aborted: true}, want: "STOPPED before the end"},
		{name: "gate failures", result: Result{GateFailures: []string{"a", "b"}}, want: "FAILED: 2 gate(s) broken"},
		{name: "abort reason wins over gate failures", result: Result{AbortReason: "p95 gate", GateFailures: []string{"a"}}, want: "STOPPED: p95 gate"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := verdict(test.result); got != test.want {
				t.Fatalf("verdict = %q, want %q", got, test.want)
			}
		})
	}
	for _, test := range []struct {
		name   string
		result Result
		want   string
	}{
		{name: "scenario name", result: Result{Name: "N"}, want: "N"},
		{name: "manifest target label", result: Result{Manifest: &Manifest{TargetLabel: "T"}}, want: "T"},
		{name: "empty manifest label", result: Result{Manifest: &Manifest{}}, want: "Load test"},
		{name: "no name at all", result: Result{}, want: "Load test"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := reportTitle(test.result); got != test.want {
				t.Fatalf("reportTitle = %q, want %q", got, test.want)
			}
		})
	}
	for _, test := range []struct {
		value float64
		want  string
	}{
		{5, "+5"},
		{-3.5, "-3.5"},
		{0, "0"},
	} {
		if got := fmtSigned(test.value); got != test.want {
			t.Errorf("fmtSigned(%v) = %q, want %q", test.value, got, test.want)
		}
	}
}

func TestReportSummaryAndManifestRows(t *testing.T) {
	t.Run("summary rows include the optional measurements", func(t *testing.T) {
		r := reportVariantFixture()
		r.WarmupSkipped = 3
		r.DroppedIterations = 2
		r.Apdex = &Apdex{Score: 0.956, ThresholdMs: 500}
		rows := summaryRows(r)
		want := map[string]string{
			"Requests (measured)":    "100",
			"Failed":                 "10",
			"Error rate":             "10.00%",
			"Throughput":             "9.5 req/s",
			"p50 / p95 / p99":        "10.0 / 42.0 / 80.0 ms",
			"p99.9 / max":            "120.0 / 200.0 ms",
			"Peak VUs":               "5",
			"Duration":               "10.0 s",
			"Warm-up (not measured)": "3",
			"Dropped iterations":     "2",
			"APDEX":                  "0.956 (T = 500 ms)",
		}
		if len(rows) != len(want) {
			t.Fatalf("rows = %+v", rows)
		}
		for _, row := range rows {
			if want[row.label] != row.value {
				t.Errorf("row %q = %q, want %q", row.label, row.value, want[row.label])
			}
		}
	})
	t.Run("summary rows omit the optional measurements when zero", func(t *testing.T) {
		rows := summaryRows(Result{Successful: 1})
		for _, row := range rows {
			if row.label == "Warm-up (not measured)" || row.label == "Dropped iterations" || row.label == "APDEX" {
				t.Fatalf("unexpected row %+v", row)
			}
		}
		if len(rows) != 8 {
			t.Fatalf("rows = %+v", rows)
		}
	})
	t.Run("manifest rows", func(t *testing.T) {
		if rows := manifestRows(nil); rows != nil {
			t.Fatalf("nil manifest = %+v", rows)
		}
		m := &Manifest{
			Target: "request", TargetLabel: "Orders", ScenarioHash: "abcdef1234567890", Seed: 7,
			AppVersion: "1.2.3", Commit: "deadbeefcafe1234", OS: "linux", Arch: "amd64", CPUs: 8, GoVersion: "go1.27.5",
			DatasetHash: "fedcba0987654321", DatasetRows: 5, Saturated: true,
		}
		rows := manifestRows(m)
		want := map[string]string{
			"Target":              "request · Orders",
			"Scenario hash":       "abcdef123456",
			"Seed":                "7",
			"adOmnia":             "1.2.3 deadbeefcafe",
			"Generator":           "linux/amd64, 8 CPU, go1.27.5",
			"Dataset":             "5 rows, fedcba098765",
			"Generator saturated": "yes: latencies include the machine's own delay",
		}
		if len(rows) != len(want) {
			t.Fatalf("rows = %+v", rows)
		}
		for _, row := range rows {
			if want[row.label] != row.value {
				t.Errorf("row %q = %q, want %q", row.label, row.value, want[row.label])
			}
		}
	})
	t.Run("manifest rows without dataset or saturation", func(t *testing.T) {
		rows := manifestRows(&Manifest{Target: "flow", TargetLabel: "F"})
		if len(rows) != 5 {
			t.Fatalf("rows = %+v", rows)
		}
		for _, row := range rows {
			if row.label == "Dataset" || row.label == "Generator saturated" {
				t.Fatalf("unexpected row %+v", row)
			}
		}
	})
}

func TestReportThroughputSVG(t *testing.T) {
	if got := throughputSVG(nil); got != "" {
		t.Fatalf("nil buckets = %q", got)
	}
	if got := throughputSVG([]Bucket{{Second: 0, Reqs: 3}}); got != "" {
		t.Fatalf("one bucket = %q", got)
	}
	got := throughputSVG([]Bucket{{Second: 0, Reqs: 2}, {Second: 1, Reqs: 4}, {Second: 2, Reqs: 3}})
	for _, want := range []string{"<svg", "peak 4", `viewBox="0 0 720 120"`, "<polyline"} {
		if !strings.Contains(got, want) {
			t.Fatalf("svg missing %q:\n%s", want, got)
		}
	}
	zero := throughputSVG([]Bucket{{Second: 0}, {Second: 1}})
	if !strings.Contains(zero, "peak 1") {
		t.Fatalf("zero buckets must not divide by zero:\n%s", zero)
	}
	t.Run("html report embeds the chart only with enough buckets", func(t *testing.T) {
		r := reportVariantFixture()
		r.ThroughputTimeline = []Bucket{{Second: 0, Reqs: 1}, {Second: 1, Reqs: 2}}
		if page := htmlReport(r); !strings.Contains(page, "<svg") {
			t.Fatal("html report has no throughput chart")
		}
		r.ThroughputTimeline = []Bucket{{Second: 0, Reqs: 1}}
		if page := htmlReport(r); strings.Contains(page, "<svg") {
			t.Fatal("html report rendered a chart for a single bucket")
		}
	})
}

func TestReportCSVCellGuards(t *testing.T) {
	for _, test := range []struct{ in, want string }{
		{"", ""},
		{"=1+1", "'=1+1"},
		{"+1", "'+1"},
		{"-1", "'-1"},
		{"@x", "'@x"},
		{"\t=x", "'\t=x"},
		{"\r=x", "'\r=x"},
		{"\n=x", "'\n=x"},
		{"  =x", "'  =x"},
		{" \t ", " \t "},
		{"normal", "normal"},
		{"a=b", "a=b"},
	} {
		if got := csvReportCell(test.in); got != test.want {
			t.Errorf("csvReportCell(%q) = %q, want %q", test.in, got, test.want)
		}
	}
}

func TestReportMarkdownVariants(t *testing.T) {
	t.Run("minimal result", func(t *testing.T) {
		md := markdownReport(Result{StartedAt: "now"})
		for _, want := range []string{"# Load test", "**PASSED**", "| Metric | Value |", "*Generated by adOmnia*"} {
			if !strings.Contains(md, want) {
				t.Fatalf("markdown missing %q:\n%s", want, md)
			}
		}
		for _, unwanted := range []string{"## Gate failures", "## Steps", "## Errors", "## Status codes", "## Run conditions"} {
			if strings.Contains(md, unwanted) {
				t.Fatalf("markdown has unexpected section %q:\n%s", unwanted, md)
			}
		}
	})
	t.Run("free text is neutralized", func(t *testing.T) {
		md := markdownReport(Result{Name: "# Evil *title*\nsecond line", GateFailures: []string{"gate _one_"}})
		if !strings.Contains(md, `\# Evil \*title\* second line`) {
			t.Fatalf("title was not neutralized:\n%s", md)
		}
		if !strings.Contains(md, "gate \\_one\\_") || !strings.Contains(md, "## Gate failures") {
			t.Fatalf("gate failure was not neutralized:\n%s", md)
		}
	})
	t.Run("all sections render", func(t *testing.T) {
		r := reportVariantFixture()
		r.Steps[0].Step = "Pay|now"
		r.GateFailures = []string{"p95 broken"}
		md := markdownReport(r)
		for _, want := range []string{
			"## Gate failures", "## Steps", "## Errors", "## Status codes", "## Run conditions",
			"Pay\\|now", "| 200 | 90 |", "| 500 | 10 |", "HTTP_5xx",
		} {
			if !strings.Contains(md, want) {
				t.Fatalf("markdown missing %q:\n%s", want, md)
			}
		}
		if strings.Index(md, "| 200 | 90 |") > strings.Index(md, "| 500 | 10 |") {
			t.Fatalf("status codes are not sorted:\n%s", md)
		}
	})
	t.Run("aborted verdict", func(t *testing.T) {
		md := markdownReport(Result{Aborted: true})
		if !strings.Contains(md, "**STOPPED before the end**") {
			t.Fatalf("markdown = %s", md)
		}
	})
}

func TestReportHTMLVariants(t *testing.T) {
	t.Run("minimal result", func(t *testing.T) {
		page := htmlReport(Result{})
		for _, want := range []string{"<!doctype html>", "<title>Load test · load test</title>", `data-failed="false"`, "PASSED"} {
			if !strings.Contains(page, want) {
				t.Fatalf("html missing %q", want)
			}
		}
	})
	t.Run("names and cells are escaped", func(t *testing.T) {
		r := reportVariantFixture()
		r.Name = "<script>alert(1)</script>"
		r.Steps[0].Step = "<b>bold</b>"
		page := htmlReport(r)
		if strings.Contains(page, "<script>alert(1)</script>") || strings.Contains(page, "<b>bold</b>") {
			t.Fatalf("html injected raw markup:\n%s", page)
		}
		if !strings.Contains(page, "&lt;script&gt;alert(1)&lt;/script&gt;") || !strings.Contains(page, "&lt;b&gt;bold&lt;/b&gt;") {
			t.Fatalf("html missing escaped text:\n%s", page)
		}
	})
	t.Run("failed verdicts mark the report", func(t *testing.T) {
		for _, r := range []Result{
			{GateFailures: []string{"g1"}},
			{AbortReason: "stop"},
		} {
			page := htmlReport(r)
			if !strings.Contains(page, `data-failed="true"`) {
				t.Fatalf("html not marked failed for %+v", r)
			}
		}
		page := htmlReport(Result{GateFailures: []string{"g1"}})
		if !strings.Contains(page, "<h2>Gate failures</h2>") || !strings.Contains(page, "<li>g1</li>") {
			t.Fatalf("html missing gate failures:\n%s", page)
		}
	})
	t.Run("all sections render", func(t *testing.T) {
		page := htmlReport(reportVariantFixture())
		for _, want := range []string{"<h2>Steps</h2>", "<h2>Errors</h2>", "<h2>Status codes</h2>", "<h2>Run conditions</h2>", "HTTP_5xx"} {
			if !strings.Contains(page, want) {
				t.Fatalf("html missing %q", want)
			}
		}
	})
}

func TestReportJUnitVariants(t *testing.T) {
	t.Run("passing run has one gates case", func(t *testing.T) {
		data, err := junitReport(Result{Name: "T", TotalTimeMs: 1500})
		if err != nil {
			t.Fatal(err)
		}
		out := string(data)
		for _, want := range []string{
			`<?xml version="1.0" encoding="UTF-8"?>`,
			`<testsuite name="T load test" tests="1" failures="0" time="1.500">`,
			`<testcase name="load test gates" classname="adomnia.loadtest">`,
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("junit missing %q:\n%s", want, out)
			}
		}
	})
	t.Run("gate failures become failure cases", func(t *testing.T) {
		data, err := junitReport(Result{GateFailures: []string{"g1", "g2"}})
		if err != nil {
			t.Fatal(err)
		}
		out := string(data)
		if !strings.Contains(out, `tests="2" failures="2"`) || strings.Count(out, "<failure") != 2 {
			t.Fatalf("junit = %s", out)
		}
		if !strings.Contains(out, `<failure message="g1">g1</failure>`) {
			t.Fatalf("junit = %s", out)
		}
	})
	t.Run("a live abort is a failure", func(t *testing.T) {
		data, err := junitReport(Result{AbortReason: "stop"})
		if err != nil {
			t.Fatal(err)
		}
		out := string(data)
		if !strings.Contains(out, `tests="1" failures="1"`) || !strings.Contains(out, "stopped during the run: stop") {
			t.Fatalf("junit = %s", out)
		}
	})
	t.Run("Failures combines gates and the abort reason", func(t *testing.T) {
		if got := Failures(Result{}); len(got) != 0 {
			t.Fatalf("Failures = %v", got)
		}
		got := Failures(Result{GateFailures: []string{"g"}, AbortReason: "s"})
		if len(got) != 2 || got[0] != "g" || got[1] != "stopped during the run: s" {
			t.Fatalf("Failures = %v", got)
		}
	})
}
