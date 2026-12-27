package loadtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/idetest"
	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

const (
	k6RunnerHelperEnv   = "ADOMNIA_K6_RUNNER_TEST_HELPER"
	k6RunnerModeEnv     = "ADOMNIA_K6_RUNNER_TEST_MODE"
	k6RunnerCaptureEnv  = "ADOMNIA_K6_RUNNER_TEST_CAPTURE"
	k6RunnerTokenEnv    = "ADOMNIA_TEST_TOKEN"
	k6RunnerTestVersion = "v1.2.3"
)

const k6RunnerSummary = `{
  "metrics": {
    "http_reqs": {"count": 4, "rate": 2.5},
    "http_req_duration": {
      "avg": 20, "med": 15, "p(95)": 40, "p(99)": 55, "max": 80,
      "thresholds": {"p(95)<=35": true}
    },
    "http_req_failed": {
      "value": 0.25, "passes": 1, "fails": 3,
      "thresholds": {"rate<=0": true, "rate<=1": false}
    },
    "checks": {"value": 0.75, "passes": 3, "fails": 1},
    "iterations": {"count": 2},
    "vus_max": {"max": 3},
    "http_reqs{step:orders_smoke}": {"count": 4},
    "http_req_duration{step:orders_smoke}": {"med": 15, "p(95)": 40, "p(99)": 55},
    "http_req_failed{step:orders_smoke}": {"value": 0.25},
    "checks{step:orders_smoke}": {"value": 0.75, "passes": 3, "fails": 1}
  }
}`

type k6RunnerHelperCapture struct {
	Args             []string `json:"args"`
	Script           string   `json:"script"`
	Directory        string   `json:"directory"`
	Token            string   `json:"token"`
	NoUsageReport    string   `json:"noUsageReport"`
	Dashboard        string   `json:"dashboard"`
	DashboardOpen    string   `json:"dashboardOpen"`
	DashboardExport  string   `json:"dashboardExport"`
	DashboardAddress string   `json:"dashboardAddress"`
	DashboardPort    string   `json:"dashboardPort"`
}

func TestMain(m *testing.M) {
	if os.Getenv(k6RunnerHelperEnv) == "1" {
		os.Exit(runK6RunnerHelper(os.Args[1:]))
	}
	idetest.Main(m)
}

func runK6RunnerHelper(args []string) int {
	if len(args) == 0 {
		return 2
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(os.Stdout, "k6 "+k6RunnerTestVersion)
		return 0
	case "run":
		return runK6RunnerHelperRun(args[1:])
	default:
		return 2
	}
}

func runK6RunnerHelperRun(args []string) int {
	if len(args) == 0 {
		return 2
	}
	if err := captureK6RunnerHelper(args); err != nil {
		fmt.Fprintln(os.Stderr, "helper capture failed")
		return 4
	}
	fmt.Fprintln(os.Stdout, "running (01.0s), 2/3 VUs, 2 complete and 1 interrupted iterations")
	fmt.Fprintln(os.Stdout, "web dashboard: http://127.0.0.1:18090")
	mode := os.Getenv(k6RunnerModeEnv)
	if mode == "wait" {
		fmt.Fprintln(os.Stdout, "READY")
		time.Sleep(time.Minute)
		return 105
	}
	if mode == "secret-output" {
		writeK6RunnerSecretOutput()
	}
	switch mode {
	case "missing-summary":
		return 0
	case "broken-summary":
		return writeK6RunnerHelperFile(k6SummaryFileName, "{")
	case "large-summary":
		return writeK6RunnerHelperFile(k6SummaryFileName, strings.Repeat(" ", maxK6ArtifactBytes+1))
	case "missing-report":
		if code := writeK6RunnerHelperFile(k6SummaryFileName, k6RunnerSummary); code != 0 {
			return code
		}
		return 0
	default:
		if code := writeK6RunnerHelperFile(k6SummaryFileName, k6RunnerSummary); code != 0 {
			return code
		}
	}
	if mode != "missing-report" {
		if code := writeK6RunnerHelperFile(k6ReportFileName, "<html>adOmnia k6 report</html>"); code != 0 {
			return code
		}
	}
	if mode == "threshold" {
		return k6.ExitThresholdsFailed
	}
	return 0
}

func captureK6RunnerHelper(args []string) error {
	path := os.Getenv(k6RunnerCaptureEnv)
	if path == "" {
		return nil
	}
	script, err := os.ReadFile(args[len(args)-1])
	if err != nil {
		return err
	}
	directory, err := os.Getwd()
	if err != nil {
		return err
	}
	capture := k6RunnerHelperCapture{
		Args: append([]string{"run"}, args...), Script: string(script), Directory: directory,
		Token: os.Getenv(k6RunnerTokenEnv), NoUsageReport: os.Getenv("K6_NO_USAGE_REPORT"),
		Dashboard: os.Getenv("K6_WEB_DASHBOARD"), DashboardOpen: os.Getenv("K6_WEB_DASHBOARD_OPEN"),
		DashboardExport: os.Getenv("K6_WEB_DASHBOARD_EXPORT"), DashboardAddress: os.Getenv("K6_WEB_DASHBOARD_ADDRESS"),
		DashboardPort: os.Getenv("K6_WEB_DASHBOARD_PORT"),
	}
	data, err := json.Marshal(capture)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func writeK6RunnerSecretOutput() {
	secret := os.Getenv(k6RunnerTokenEnv)
	encoded, _ := json.Marshal(secret)
	fmt.Fprintf(os.Stdout, "raw=%s\n", secret)
	fmt.Fprintf(os.Stdout, "query=%s\n", url.QueryEscape(secret))
	fmt.Fprintf(os.Stdout, "path=%s\n", url.PathEscape(secret))
	fmt.Fprintf(os.Stdout, "json=%s\n", encoded)
}

func writeK6RunnerHelperFile(name, content string) int {
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "helper artifact failed")
		return 5
	}
	return 0
}

func k6RunnerTestOptions(t *testing.T) K6RunnerOptions {
	t.Helper()
	t.Setenv(k6RunnerHelperEnv, "1")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return K6RunnerOptions{
		Executable: executable,
		AuthorizeProcess: func(context.Context) error {
			return nil
		},
	}
}

func k6RunnerScenario() Scenario {
	return Scenario{
		Name: "Orders smoke",
		Request: &httpexec.HTTPExecRequest{
			ID: "req-orders", Method: "GET", URL: "https://api.test/orders", TimeoutMs: 1500,
		},
		Workload: Workload{Executor: ExecutorVUs, VUs: 2, DurationS: 1},
	}
}

func closeK6RunnerOnCleanup(t *testing.T, runner *K6Runner) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = runner.Close(ctx)
	})
}

func waitForK6Runner(t *testing.T, runner *K6Runner) (K6RunResult, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	return runner.Wait(ctx)
}

func readK6RunnerCapture(t *testing.T, path string) k6RunnerHelperCapture {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var capture k6RunnerHelperCapture
	if err := json.Unmarshal(data, &capture); err != nil {
		t.Fatal(err)
	}
	return capture
}

func TestK6RunnerScenarioResolvesSecretsAndSavesNativeHistory(t *testing.T) {
	const secret = "s3cr3t /\"<token>&"
	reference := secrets.Marker(secrets.Ref{Provider: "fake", Path: "orders/token"})
	options := k6RunnerTestOptions(t)
	options.IncludeReport = true
	history, store := newK6MemoryHistory()
	options.History = history
	resolverCalls := 0
	options.ResolveLinkedSecret = func(_ context.Context, linked string) (string, error) {
		resolverCalls++
		if linked != reference {
			t.Errorf("resolver input did not match the linked marker")
		}
		return secret, nil
	}
	var lines []string
	options.OnLine = func(line string) { lines = append(lines, line) }
	capturePath := filepath.Join(t.TempDir(), "capture.json")
	t.Setenv(k6RunnerCaptureEnv, capturePath)
	t.Setenv(k6RunnerModeEnv, "secret-output")
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	scenario := k6RunnerScenario()
	scenario.Request.Headers = map[string]string{"Authorization": "Bearer {{" + k6RunnerTokenEnv + "}}"}
	input := FlowInput{Vars: map[string]string{k6RunnerTokenEnv: reference}}
	if err := runner.StartScenario(t.Context(), scenario, input); err != nil {
		t.Fatal(err)
	}
	result, err := waitForK6Runner(t, runner)
	if err != nil {
		t.Fatal(err)
	}
	if resolverCalls != 1 {
		t.Fatalf("resolver calls = %d, want 1", resolverCalls)
	}
	assertK6RunnerNativeResult(t, result)
	if result.Details.Status != "passed" || result.Details.ExitCode != 0 || result.Details.K6Version != k6RunnerTestVersion {
		t.Fatalf("unexpected k6 details status, exit code or version")
	}
	if !result.Details.HasSummary || !result.Details.HasReport || result.Details.Totals.Interrupted != 1 {
		t.Fatalf("summary, report or interrupted progress was not retained")
	}
	if result.Saved == nil || result.Saved.Requests != 4 || result.Saved.Target != "request" {
		t.Fatalf("native history summary was not saved")
	}
	stored, err := history.Run(result.Saved.ID)
	if err != nil || stored.TotalRequests != 4 || stored.Successful != 3 {
		t.Fatalf("stored native result = %+v, %v", stored, err)
	}
	if !json.Valid(runner.SummaryJSON()) || string(runner.ReportHTML()) != "<html>adOmnia k6 report</html>" {
		t.Fatal("retained artifacts do not match the helper output")
	}
	capture := readK6RunnerCapture(t, capturePath)
	if capture.Token != secret || capture.NoUsageReport != "true" || capture.Dashboard != "true" || capture.DashboardOpen != "false" {
		t.Fatal("helper did not receive the resolved secret and dashboard settings")
	}
	if capture.DashboardExport != k6ReportFileName || capture.DashboardAddress != "127.0.0.1" || capture.DashboardPort == "" {
		t.Fatal("helper dashboard export is not loopback and private to the run")
	}
	if strings.Contains(capture.Script, secret) || strings.Contains(capture.Script, "adomniaRef") || strings.Contains(strings.Join(capture.Args, " "), secret) {
		t.Fatal("a linked secret reached the generated script or process arguments")
	}
	if _, err := os.Stat(capture.Directory); !os.IsNotExist(err) {
		t.Fatalf("run directory remains after cleanup: %v", err)
	}
	output := strings.Join(lines, "\n")
	encoded, _ := json.Marshal(secret)
	for _, form := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret), string(encoded[1 : len(encoded)-1])} {
		if form != "" && strings.Contains(output, form) {
			t.Fatal("k6 output leaked a secret form")
		}
	}
	if !strings.Contains(output, "[secret]") {
		t.Fatal("redacted output has no secret marker")
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	for _, data := range store.values {
		if strings.Contains(string(data), secret) {
			t.Fatal("a resolved secret reached native history")
		}
	}
}

func assertK6RunnerNativeResult(t *testing.T, result K6RunResult) {
	t.Helper()
	native := result.Native
	if native.Name != "Orders smoke" || native.Executor != ExecutorVUs || native.TotalRequests != 4 || native.Successful != 3 || native.Failed != 1 {
		t.Fatalf("native totals were not mapped: %+v", native)
	}
	if native.Iterations != 2 || native.MaxVUs != 3 || native.AvgMs != 20 || native.P50Ms != 15 || native.P95Ms != 40 || native.P99Ms != 55 || native.MaxMs != 80 {
		t.Fatalf("native iterations or latencies were not mapped: %+v", native)
	}
	if native.Throughput != 2.5 || native.ErrorRate != 25 || native.Manifest == nil || native.Manifest.Target != "request" {
		t.Fatalf("native throughput, error rate or manifest was not mapped: %+v", native)
	}
	if native.P75Ms != 0 || native.P90Ms != 0 || native.P999Ms != 0 || native.Timeline != nil || native.Apdex != nil || native.StatusCodes == nil {
		t.Fatal("native mapping invented metrics absent from the k6 summary")
	}
	if len(native.Steps) != 1 || native.Steps[0].ID != "request" || native.Steps[0].Step != "Orders smoke" || native.Steps[0].Count != 4 || native.Steps[0].Errors != 1 || native.Steps[0].P95Ms != 40 {
		t.Fatalf("native steps were not mapped: %+v", native.Steps)
	}
}

func TestK6RunnerThresholdFailureMapsNativeGates(t *testing.T) {
	options := k6RunnerTestOptions(t)
	t.Setenv(k6RunnerModeEnv, "threshold")
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	scenario := k6RunnerScenario()
	scenario.Gates = &Gates{MaxP95Ms: 35, AbortOnFail: true}
	if err := runner.StartScenario(t.Context(), scenario, FlowInput{}); err != nil {
		t.Fatal(err)
	}
	result, err := waitForK6Runner(t, runner)
	if err != nil {
		t.Fatal(err)
	}
	if result.Details.Status != "failed" || result.Details.ExitCode != k6.ExitThresholdsFailed {
		t.Fatalf("threshold status = %q, exit %d", result.Details.Status, result.Details.ExitCode)
	}
	if len(result.Details.Thresholds) != 1 || result.Details.Thresholds[0].Ok || !result.Details.Thresholds[0].HasActual || result.Details.Thresholds[0].Actual != 40 {
		t.Fatalf("observed thresholds = %+v", result.Details.Thresholds)
	}
	if !result.Native.Aborted || !strings.Contains(result.Native.AbortReason, "p(95)<=35") || len(result.Native.GateFailures) != 1 {
		t.Fatalf("native gate failure = %+v", result.Native)
	}
}

func TestK6RunnerResolverFailureIsRedacted(t *testing.T) {
	const secret = "resolver-secret-canary"
	options := k6RunnerTestOptions(t)
	options.ResolveLinkedSecret = func(context.Context, string) (string, error) {
		return secret, errors.New("provider echoed " + secret)
	}
	capturePath := filepath.Join(t.TempDir(), "capture.json")
	t.Setenv(k6RunnerCaptureEnv, capturePath)
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	scenario := k6RunnerScenario()
	scenario.Request.Headers = map[string]string{"Authorization": "{{" + k6RunnerTokenEnv + "}}"}
	input := FlowInput{Vars: map[string]string{k6RunnerTokenEnv: secrets.Marker(secrets.Ref{Provider: "fake", Path: "token"})}}
	err := runner.StartScenario(t.Context(), scenario, input)
	if err == nil || !strings.Contains(err.Error(), "resolve linked secret variable") || !strings.Contains(err.Error(), "[secret]") || strings.Contains(err.Error(), secret) {
		t.Fatalf("resolver error was not safely redacted: %v", err)
	}
	if _, statErr := os.Stat(capturePath); !os.IsNotExist(statErr) {
		t.Fatal("discovery or run started after secret resolution failed")
	}
	if _, waitErr := waitForK6Runner(t, runner); waitErr == nil || strings.Contains(waitErr.Error(), secret) {
		t.Fatalf("Wait returned an unsafe start error: %v", waitErr)
	}
}

func TestK6RunnerValidatesBeforeDiscovery(t *testing.T) {
	options := k6RunnerTestOptions(t)
	authorizeCalls := 0
	options.AuthorizeProcess = func(context.Context) error {
		authorizeCalls++
		return nil
	}
	options.Executable = filepath.Join(t.TempDir(), "missing-k6")
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	scenario := k6RunnerScenario()
	scenario.Request.URL = "not-a-url"
	err := runner.StartScenario(t.Context(), scenario, FlowInput{})
	if err == nil || !strings.Contains(err.Error(), "valid http:// or https:// URL") || strings.Contains(err.Error(), "no k6 program") {
		t.Fatalf("validation error = %v", err)
	}
	if authorizeCalls != 1 {
		t.Fatalf("authorization calls = %d, want 1", authorizeCalls)
	}
}

func TestK6RunnerRequiresProcessAuthorization(t *testing.T) {
	options := k6RunnerTestOptions(t)
	options.AuthorizeProcess = nil
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	err := runner.StartScenario(t.Context(), k6RunnerScenario(), FlowInput{})
	if err == nil || !strings.Contains(err.Error(), "needs process authorization") {
		t.Fatalf("StartScenario() error = %v", err)
	}
}

func TestK6RunnerRequiresResolverOnlyForLinkedValues(t *testing.T) {
	options := k6RunnerTestOptions(t)
	runner := NewK6Runner(options)
	closeK6RunnerOnCleanup(t, runner)
	scenario := k6RunnerScenario()
	scenario.Request.Headers = map[string]string{"Authorization": "{{" + k6RunnerTokenEnv + "}}"}
	input := FlowInput{Vars: map[string]string{k6RunnerTokenEnv: secrets.Marker(secrets.Ref{Provider: "fake", Path: "token"})}}
	err := runner.StartScenario(t.Context(), scenario, input)
	if err == nil || !strings.Contains(err.Error(), "needs a resolver") {
		t.Fatalf("StartScenario() error = %v", err)
	}
}

type k6MemoryHistory struct {
	mu     sync.Mutex
	values map[string][]byte
}

func newK6MemoryHistory() (*History, *k6MemoryHistory) {
	store := &k6MemoryHistory{values: map[string][]byte{}}
	history := &History{Put: store.put, Get: store.get, List: store.list, Delete: store.delete}
	return history, store
}

func (s *k6MemoryHistory) put(bucket, key string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[bucket+"/"+key] = append([]byte(nil), value...)
	return nil
}

func (s *k6MemoryHistory) get(bucket, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.values[bucket+"/"+key]...), nil
}

func (s *k6MemoryHistory) list(bucket, prefix string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for key := range s.values {
		if strings.HasPrefix(key, bucket+"/"+prefix) {
			keys = append(keys, strings.TrimPrefix(key, bucket+"/"))
		}
	}
	return keys, nil
}

func (s *k6MemoryHistory) delete(bucket, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, bucket+"/"+key)
	return nil
}
