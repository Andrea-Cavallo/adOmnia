package loadtest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

func TestK6RunnerRejectsBrokenSummaryAndCleansUp(t *testing.T) {
	options := k6RunnerTestOptions(t)
	t.Setenv(k6RunnerModeEnv, "broken-summary")
	capturePath := filepath.Join(t.TempDir(), "capture.json")
	t.Setenv(k6RunnerCaptureEnv, capturePath)
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	if err := runner.StartScenario(t.Context(), k6RunnerScenario(), FlowInput{}); err != nil {
		t.Fatal(err)
	}
	result, err := waitForK6Runner(t, runner)
	if err == nil || !strings.Contains(err.Error(), "k6 summary") || result.Details.Status != "error" {
		t.Fatalf("broken summary result = %+v, %v", result, err)
	}
	if len(runner.SummaryJSON()) != 0 {
		t.Fatal("broken summary was retained as valid")
	}
	assertK6RunnerDirectoryRemoved(t, capturePath)
}

func TestK6RunnerMissingSummaryFailsPassedRun(t *testing.T) {
	options := k6RunnerTestOptions(t)
	t.Setenv(k6RunnerModeEnv, "missing-summary")
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	if err := runner.StartScenario(t.Context(), k6RunnerScenario(), FlowInput{}); err != nil {
		t.Fatal(err)
	}
	result, err := waitForK6Runner(t, runner)
	if err == nil || !strings.Contains(err.Error(), "summary is missing") || result.Details.Status != "error" {
		t.Fatalf("missing summary result = %+v, %v", result, err)
	}
}

func TestK6RunnerEnforcesArtifactCap(t *testing.T) {
	options := k6RunnerTestOptions(t)
	t.Setenv(k6RunnerModeEnv, "large-summary")
	capturePath := filepath.Join(t.TempDir(), "capture.json")
	t.Setenv(k6RunnerCaptureEnv, capturePath)
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	if err := runner.StartScenario(t.Context(), k6RunnerScenario(), FlowInput{}); err != nil {
		t.Fatal(err)
	}
	result, err := waitForK6Runner(t, runner)
	if err == nil || !strings.Contains(err.Error(), "exceeds 16 MiB") || result.Details.Status != "error" {
		t.Fatalf("large summary result = %+v, %v", result, err)
	}
	assertK6RunnerDirectoryRemoved(t, capturePath)
}

func TestK6RunnerMissingRequestedReportFailsRun(t *testing.T) {
	options := k6RunnerTestOptions(t)
	options.IncludeReport = true
	t.Setenv(k6RunnerModeEnv, "missing-report")
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	if err := runner.StartScenario(t.Context(), k6RunnerScenario(), FlowInput{}); err != nil {
		t.Fatal(err)
	}
	result, err := waitForK6Runner(t, runner)
	if err == nil || !strings.Contains(err.Error(), "report is missing") || result.Details.Status != "error" {
		t.Fatalf("missing report result = %+v, %v", result, err)
	}
	if !result.Details.HasSummary || result.Details.HasReport || len(runner.ReportHTML()) != 0 {
		t.Fatal("missing report changed the valid summary or produced report bytes")
	}
}

func TestK6RunnerAuthorizationFailurePreventsResolution(t *testing.T) {
	options := k6RunnerTestOptions(t)
	authorizationErr := errors.New("project is not trusted")
	options.AuthorizeProcess = func(context.Context) error { return authorizationErr }
	resolverCalls := 0
	options.ResolveLinkedSecret = func(context.Context, string) (string, error) {
		resolverCalls++
		return "unused", nil
	}
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	scenario := k6RunnerScenario()
	scenario.Request.Headers = map[string]string{"Authorization": "{{" + k6RunnerTokenEnv + "}}"}
	input := FlowInput{Vars: map[string]string{k6RunnerTokenEnv: secrets.Marker(secrets.Ref{Provider: "fake", Path: "token"})}}
	err := runner.StartScenario(t.Context(), scenario, input)
	if !errors.Is(err, authorizationErr) || resolverCalls != 0 {
		t.Fatalf("authorization error = %v, resolver calls = %d", err, resolverCalls)
	}
}

func TestK6RunnerRejectsReservedEnvironmentName(t *testing.T) {
	const value = "environment-secret-canary"
	options := k6RunnerTestOptions(t)
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	input := FlowInput{Vars: map[string]string{"K6_WEB_DASHBOARD_OPEN": value}}
	err := runner.StartScenario(t.Context(), k6RunnerScenario(), input)
	if err == nil || !strings.Contains(err.Error(), "reserved by the k6 runner") || strings.Contains(err.Error(), value) {
		t.Fatalf("reserved environment error = %v", err)
	}
}

func TestK6RunnerReportsHistorySaveFailure(t *testing.T) {
	options := k6RunnerTestOptions(t)
	storageErr := errors.New("storage full")
	options.History = &History{
		Put:    func(string, string, []byte) error { return storageErr },
		Get:    func(string, string) ([]byte, error) { return nil, nil },
		List:   func(string, string) ([]string, error) { return nil, nil },
		Delete: func(string, string) error { return nil },
	}
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	if err := runner.StartScenario(t.Context(), k6RunnerScenario(), FlowInput{}); err != nil {
		t.Fatal(err)
	}
	result, err := waitForK6Runner(t, runner)
	if !errors.Is(err, storageErr) || result.Saved != nil || result.Details.Status != "passed" {
		t.Fatalf("history failure result = %+v, %v", result, err)
	}
	if !strings.Contains(result.Details.Error, "save k6 run history") {
		t.Fatalf("history error missing from details: %q", result.Details.Error)
	}
}

func TestK6RunnerRejectsInexactStepFailureRatio(t *testing.T) {
	steps := []k6.LoadRunStep{{StepID: "huge", Requests: 1<<53 + 1, FailedRate: 1}}
	if _, err := k6NativeSteps(steps, k6.Plan{}); err == nil || !strings.Contains(err.Error(), "exact failed-ratio") {
		t.Fatalf("k6NativeSteps() error = %v", err)
	}
}

func assertK6RunnerDirectoryRemoved(t *testing.T, capturePath string) {
	t.Helper()
	capture := readK6RunnerCapture(t, capturePath)
	if _, err := os.Stat(capture.Directory); !os.IsNotExist(err) {
		t.Fatalf("run directory remains after cleanup: %v", err)
	}
}
