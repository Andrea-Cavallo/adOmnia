package adomniacli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/loadtest"
)

func covCLIRunStressCLI(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := Stress(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestCovCLIStressCLIRejectsBadFlagsPlansAndDatasets(t *testing.T) {
	invalidPlan := filepath.Join(t.TempDir(), "invalid.json")
	if err := os.WriteFile(invalidPlan, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	missingDataset := covCLIStressScenario("missing-dataset")
	missingDataset.Data = &loadtest.DataRef{File: "missing.csv"}
	missingDatasetPath := covCLIWriteStressScenario(t, missingDataset)
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{name: "unknown flag", args: []string{"--unknown"}, want: "flag provided but not defined"},
		{name: "missing plan", args: []string{filepath.Join(t.TempDir(), "missing.json")}, want: "adomnia stress:"},
		{name: "invalid plan", args: []string{invalidPlan}, want: "invalid or unsupported stress plan"},
		{name: "missing dataset", args: []string{missingDatasetPath}, want: "missing.csv"},
	} {
		t.Run(test.name, func(t *testing.T) {
			code, _, stderr := covCLIRunStressCLI(test.args...)
			if code != 2 || !strings.Contains(stderr, test.want) {
				t.Fatalf("exit = %d, stderr = %q, want it to contain %q", code, stderr, test.want)
			}
		})
	}
}

func TestCovCLIStressReadDatasetValidatesCSV(t *testing.T) {
	dir := t.TempDir()
	for _, test := range []struct {
		name    string
		content string
		want    string
	}{
		{name: "malformed CSV", content: "a,b\n\"unterminated,2\n", want: "read dataset"},
		{name: "header without rows", content: "a,b\n", want: "dataset needs a header and at least one row"},
		{name: "empty header", content: "a,,c\n1,2,3\n", want: "dataset header cannot be empty"},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(test.name, " ", "-")+".csv")
			if err := os.WriteFile(path, []byte(test.content), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := readStressDataset(path); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}

	shortRow := filepath.Join(dir, "short-row.csv")
	if err := os.WriteFile(shortRow, []byte("a,b\n1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readStressDataset(shortRow); err == nil || !strings.Contains(err.Error(), "read dataset") {
		t.Fatalf("short row error = %v", err)
	}
}

func TestCovCLIStressCLIReportErrorsUseFakeHTTP(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		response.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	plan := writeStressPlan(t, server.URL, 1000)
	if code, _, stderr := covCLIRunStressCLI(plan, "--reporter", "bogus"); code != 2 || !strings.Contains(stderr, `unknown reporter "bogus"`) {
		t.Fatalf("unknown reporter exit = %d, stderr = %q", code, stderr)
	}
	if code, _, stderr := covCLIRunStressCLI(plan, "--out", t.TempDir()); code != 2 || !strings.Contains(stderr, "write report") {
		t.Fatalf("report write exit = %d, stderr = %q", code, stderr)
	}
	if got := hits.Load(); got != 8 {
		t.Fatalf("fake HTTP hits = %d, want 8", got)
	}
}

func TestCovCLIStressCLIRenderIncludesDroppedIterations(t *testing.T) {
	result := stressCLIResult{FlowName: "Dropped", Stats: stressStats{Dropped: 3}}
	rendered, err := renderStressResult(result, loadtest.Result{}, "cli")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rendered), "dropped: 3 iterations") {
		t.Fatalf("report = %s", rendered)
	}
}
