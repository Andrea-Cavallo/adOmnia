package k6

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const helperCaptureEnv = "ADOMNIA_K6_TEST_CAPTURE"

type helperCapture struct {
	Args            []string `json:"args"`
	Script          string   `json:"script"`
	Directory       string   `json:"directory"`
	SecretPresent   bool     `json:"secretPresent"`
	NoUsageReport   string   `json:"noUsageReport"`
	DashboardExport string   `json:"dashboardExport"`
}

func runHelperRun(args []string) int {
	if len(args) == 0 {
		return 2
	}
	if err := captureHelperRun(args); err != nil {
		fmt.Fprintln(os.Stderr, "helper capture failed")
		return 4
	}
	fmt.Fprintln(os.Stdout, "running (01.0s), 1/1 VUs, 1 complete and 0 interrupted iterations")
	fmt.Fprintln(os.Stdout, "ordinary output")
	fmt.Fprintln(os.Stdout, "web dashboard: http://127.0.0.1:18090")
	mode := os.Getenv(helperModeEnv)
	switch mode {
	case "run-wait":
		fmt.Fprintln(os.Stdout, "READY")
		time.Sleep(time.Minute)
		return 105
	case "run-grace":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		fmt.Fprintln(os.Stdout, "READY")
		<-ctx.Done()
		fmt.Fprintln(os.Stdout, "INTERRUPTED")
		if err := os.WriteFile("summary.json", []byte(`{"metrics":{}}`), 0o600); err != nil {
			return 5
		}
		return 105
	case "run-ignore-interrupt":
		signal.Ignore(os.Interrupt)
		fmt.Fprintln(os.Stdout, "READY")
		time.Sleep(time.Minute)
		return 105
	case "run-error":
		return 107
	case "threshold-error":
		return 99
	case "run-progress":
		for iteration := 1; ; iteration++ {
			fmt.Fprintf(os.Stdout, "running (%ds), 1/1 VUs, %d complete and 0 interrupted iterations\n", iteration, iteration)
			time.Sleep(time.Millisecond)
		}
	case "secret-output":
		return writeHelperSecretOutput()
	case "long-line":
		fmt.Fprintf(os.Stdout, "long-line-secret-%s\n", strings.Repeat("x", 64*1024))
		fmt.Fprintln(os.Stdout, "after-long-line")
	case "output-flood":
		line := strings.Repeat("z", 1024)
		for range 5000 {
			fmt.Fprintln(os.Stdout, line)
		}
	}
	summaryMode := os.FileMode(0o600)
	if mode == "artifact-mode" {
		summaryMode = 0o644
		if err := os.WriteFile("report.html", []byte("report"), summaryMode); err != nil {
			return 5
		}
	}
	if err := os.WriteFile("summary.json", []byte(`{"metrics":{}}`), summaryMode); err != nil {
		return 5
	}
	return 0
}

func writeHelperSecretOutput() int {
	secret := os.Getenv("ADOMNIA_TEST_SECRET")
	encoded, err := json.Marshal(secret)
	if err != nil {
		return 6
	}
	fmt.Fprintf(os.Stdout, "raw=%s\n", secret)
	fmt.Fprintf(os.Stdout, "query=%s\n", url.QueryEscape(secret))
	fmt.Fprintf(os.Stdout, "path=%s\n", url.PathEscape(secret))
	fmt.Fprintf(os.Stdout, "json=%s\n", encoded)
	return 0
}

func captureHelperRun(args []string) error {
	path := os.Getenv(helperCaptureEnv)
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
	capture := helperCapture{
		Args:            append([]string{"run"}, args...),
		Script:          string(script),
		Directory:       directory,
		SecretPresent:   os.Getenv("ADOMNIA_TEST_SECRET") != "",
		NoUsageReport:   os.Getenv("K6_NO_USAGE_REPORT"),
		DashboardExport: os.Getenv("K6_WEB_DASHBOARD_EXPORT"),
	}
	data, err := json.Marshal(capture)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func startHelper(t *testing.T, options ProcessOptions) (*Process, error) {
	t.Helper()
	t.Setenv(helperProcessEnv, "1")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	options.Executable = executable
	process, err := Start(t.Context(), options)
	if process != nil {
		closeOnCleanup(t, process)
	}
	return process, err
}

func TestStartRunsExportAndWaits(t *testing.T) {
	t.Setenv("K6_NO_USAGE_REPORT", "false")
	t.Setenv("K6_WEB_DASHBOARD_EXPORT", filepath.Join(t.TempDir(), "outside.html"))
	capturePath := filepath.Join(t.TempDir(), "capture.json")
	const script = "export default function () {}\n"
	var lines []string
	run, err := startHelper(t, ProcessOptions{
		Export:      ExportResult{Script: script, FileName: "script.k6.js"},
		Environment: []string{helperCaptureEnv + "=" + capturePath},
		OnLine: func(line string) {
			lines = append(lines, line)
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	written, err := os.ReadFile(filepath.Join(run.Directory(), "script.k6.js"))
	if err != nil || string(written) != script {
		t.Fatalf("written script = %q, %v", written, err)
	}
	exitCode, err := run.Wait(t.Context())
	if err != nil || exitCode != 0 {
		t.Fatalf("Wait() = %d, %v; want 0, nil", exitCode, err)
	}
	if !slices.Contains(lines, "ordinary output") {
		t.Fatalf("output lines = %q", lines)
	}
	progress, ok := run.Progress()
	if !ok || progress.ElapsedMs != 1000 || progress.VUs != 1 || progress.Iterations != 1 {
		t.Fatalf("Progress() = %+v, %v", progress, ok)
	}
	if dashboard := run.DashboardURL(); dashboard != "http://127.0.0.1:18090" {
		t.Fatalf("DashboardURL() = %q", dashboard)
	}
	data, err := os.ReadFile(capturePath)
	if err != nil {
		t.Fatal(err)
	}
	var capture helperCapture
	if err := json.Unmarshal(data, &capture); err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{"run", "--no-color", "--summary-export", "summary.json", "script.k6.js"}
	if !slices.Equal(capture.Args, wantArgs) || capture.Script != script || capture.Directory != run.Directory() {
		t.Fatalf("helper capture = %+v, want args %q and directory %q", capture, wantArgs, run.Directory())
	}
	if capture.NoUsageReport != "true" {
		t.Fatalf("K6_NO_USAGE_REPORT = %q, want forced true", capture.NoUsageReport)
	}
	if capture.DashboardExport != reportFileName {
		t.Fatalf("K6_WEB_DASHBOARD_EXPORT = %q, want %q", capture.DashboardExport, reportFileName)
	}
	if _, err := os.Stat(filepath.Join(run.Directory(), "summary.json")); err != nil {
		t.Fatalf("summary artifact: %v", err)
	}
	if err := run.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(run.Directory()); !os.IsNotExist(err) {
		t.Fatalf("run directory still exists after Close: %v", err)
	}
}

func closeOnCleanup(t *testing.T, run *Process) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = run.Close(ctx)
	})
}

func TestStartRejectsInvalidExportPath(t *testing.T) {
	_, err := startHelper(t, ProcessOptions{
		Export: ExportResult{Script: "secret", FileName: "../outside.js"},
	})
	if err == nil || !strings.Contains(err.Error(), "invalid export file path") {
		t.Fatalf("Start() error = %v, want invalid export file path", err)
	}
}

func TestStartSecuresExportAndArtifacts(t *testing.T) {
	t.Setenv(helperModeEnv, "artifact-mode")
	const scriptName = "nested/script.k6.js"
	process, err := startHelper(t, ProcessOptions{Export: ExportResult{
		FileName: scriptName,
		Files: []ExportFile{
			{Path: scriptName, Content: "script"},
			{Path: "data.json", Content: "[]"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		assertFileMode(t, process.Directory(), 0o700)
		assertFileMode(t, filepath.Join(process.Directory(), filepath.FromSlash(scriptName)), 0o600)
		assertFileMode(t, filepath.Join(process.Directory(), "data.json"), 0o600)
	}
	if code, err := process.Wait(t.Context()); err != nil || code != 0 {
		t.Fatalf("Wait() = %d, %v", code, err)
	}
	if runtime.GOOS != "windows" {
		assertFileMode(t, filepath.Join(process.Directory(), "summary.json"), 0o600)
		assertFileMode(t, filepath.Join(process.Directory(), "report.html"), 0o600)
	}
}

func assertFileMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != want {
		t.Fatalf("%s mode = %04o, want %04o", path, info.Mode().Perm(), want)
	}
}

func TestStartRejectsInvalidEnvironmentWithoutTempFiles(t *testing.T) {
	tooMany := make([]string, 129)
	for index := range tooMany {
		tooMany[index] = fmt.Sprintf("VAR_%d=value", index)
	}
	for _, test := range []struct {
		name   string
		env    []string
		want   string
		secret string
	}{
		{name: "missing equals", env: []string{"MISSING_EQUALS"}, want: "invalid k6 environment variable name"},
		{name: "invalid name", env: []string{"BAD-NAME=value"}, want: "invalid k6 environment variable name"},
		{name: "NUL and secret", env: []string{"TOKEN=secret-canary\x00"}, want: "NUL", secret: "secret-canary"},
		{name: "case insensitive duplicate", env: []string{"TOKEN=one", "token=two"}, want: "duplicate"},
		{name: "telemetry disabled", env: []string{"K6_NO_USAGE_REPORT=false"}, want: "K6_NO_USAGE_REPORT"},
		{name: "dashboard export outside run", env: []string{"K6_WEB_DASHBOARD_EXPORT=../outside.html"}, want: "inside the run directory"},
		{name: "too many entries", env: tooMany, want: "exceeds 128"},
		{name: "large value", env: []string{"TOKEN=" + strings.Repeat("v", 32*1024+1)}, want: "exceeds 32 KiB"},
	} {
		t.Run(test.name, func(t *testing.T) {
			temporary := t.TempDir()
			for _, name := range []string{"TMP", "TEMP", "TMPDIR"} {
				t.Setenv(name, temporary)
			}
			process, err := startHelper(t, ProcessOptions{
				Export:      ExportResult{Script: "script", FileName: "script.k6.js"},
				Environment: test.env,
			})
			if err == nil {
				if process != nil {
					_ = process.Close(t.Context())
				}
				t.Fatal("Start() succeeded, want environment error")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Start() error = %q, want %q", err, test.want)
			}
			if test.secret != "" && strings.Contains(err.Error(), test.secret) {
				t.Fatal("Start() error leaked a secret environment value")
			}
			entries, readErr := os.ReadDir(temporary)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if len(entries) != 0 {
				t.Fatalf("invalid environment created %d temporary entries", len(entries))
			}
		})
	}
}

func TestStartRedactsSecretFormsAndKeepsThemOutOfArguments(t *testing.T) {
	t.Setenv(helperModeEnv, "secret-output")
	const secret = "s3cr3t /\"<token>&"
	capturePath := filepath.Join(t.TempDir(), "capture.json")
	var lines []string
	process, err := startHelper(t, ProcessOptions{
		Export:      ExportResult{Script: "script", FileName: "script.k6.js"},
		Environment: []string{helperCaptureEnv + "=" + capturePath, "ADOMNIA_TEST_SECRET=" + secret},
		Secrets:     []string{secret},
		OnLine: func(line string) {
			lines = append(lines, line)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if code, err := process.Wait(t.Context()); err != nil || code != 0 {
		t.Fatalf("Wait() = %d, %v", code, err)
	}
	data, err := os.ReadFile(capturePath)
	if err != nil {
		t.Fatal(err)
	}
	var capture helperCapture
	if err := json.Unmarshal(data, &capture); err != nil {
		t.Fatal(err)
	}
	if !capture.SecretPresent {
		t.Fatal("secret did not reach the child environment")
	}
	if strings.Contains(strings.Join(capture.Args, " "), secret) {
		t.Fatal("secret reached process arguments")
	}
	encoded, err := json.Marshal(secret)
	if err != nil {
		t.Fatal(err)
	}
	output := strings.Join(lines, "\n")
	forms := []string{secret, url.QueryEscape(secret), url.PathEscape(secret), string(encoded[1 : len(encoded)-1])}
	for index, form := range forms {
		if form != "" && strings.Contains(output, form) {
			t.Fatalf("output leaked secret form %d", index)
		}
	}
	if !strings.Contains(output, "[secret]") {
		t.Fatalf("redacted output has no marker: %q", lines)
	}
}

func TestStartRedactsExecutablePathErrors(t *testing.T) {
	const secret = "path-secret-canary"
	binary := filepath.Join(t.TempDir(), "bad-"+secret+".exe")
	if err := os.WriteFile(binary, []byte("not an executable"), 0o600); err != nil {
		t.Fatal(err)
	}
	process, err := Start(t.Context(), ProcessOptions{
		Executable: binary,
		Export:     ExportResult{Script: "script", FileName: "script.k6.js"},
		Secrets:    []string{secret},
	})
	if process != nil {
		closeOnCleanup(t, process)
	}
	if err == nil {
		t.Fatal("Start() succeeded with an invalid executable")
	}
	if strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "[secret]") {
		t.Fatalf("Start() error was not redacted: %q", err)
	}
}

func TestStartDiscardsLongLinesWithoutLeakingPartialSecrets(t *testing.T) {
	t.Setenv(helperModeEnv, "long-line")
	var lines []string
	process, err := startHelper(t, ProcessOptions{
		Export:  ExportResult{Script: "script", FileName: "script.k6.js"},
		Secrets: []string{"long-line-secret"},
		OnLine: func(line string) {
			lines = append(lines, line)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if code, err := process.Wait(t.Context()); err != nil || code != 0 {
		t.Fatalf("Wait() = %d, %v", code, err)
	}
	output := strings.Join(lines, "\n")
	if strings.Contains(output, "long-line-secret") || strings.Contains(output, strings.Repeat("x", 1024)) {
		t.Fatal("a partial long line reached the callback")
	}
	if !slices.Contains(lines, "after-long-line") || !slices.Contains(lines, longLineTruncatedNotice) {
		t.Fatalf("long-line recovery output = %q", lines)
	}
}

func TestStartBoundsTotalOutputAndDrainsTheProcess(t *testing.T) {
	t.Setenv(helperModeEnv, "output-flood")
	lineCount := 0
	byteCount := 0
	truncated := false
	process, err := startHelper(t, ProcessOptions{
		Export: ExportResult{Script: "script", FileName: "script.k6.js"},
		OnLine: func(line string) {
			lineCount++
			byteCount += len(line)
			truncated = truncated || line == outputTruncatedNotice
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if code, err := process.Wait(ctx); err != nil || code != 0 {
		t.Fatalf("Wait() = %d, %v", code, err)
	}
	if !truncated {
		t.Fatal("output flood was not reported as truncated")
	}
	if byteCount > maxProcessOutputBytes || lineCount >= 5000 {
		t.Fatalf("callback received %d bytes in %d lines", byteCount, lineCount)
	}
}

func TestStartRedactsValidationErrors(t *testing.T) {
	const secret = "validation-secret-canary"
	_, err := startHelper(t, ProcessOptions{
		Export:      ExportResult{Script: "script", FileName: "script.k6.js"},
		Environment: []string{"BAD-" + secret + "=value"},
		Secrets:     []string{secret},
	})
	if err == nil {
		t.Fatal("Start() succeeded, want validation error")
	}
	if strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "[secret]") {
		t.Fatalf("validation error was not redacted: %q", err)
	}
}

func TestStartEnforcesSecretCaps(t *testing.T) {
	for _, test := range []struct {
		name    string
		secrets []string
		want    string
	}{
		{name: "too many", secrets: make([]string, 129), want: "exceed 128"},
		{name: "NUL", secrets: []string{"secret\x00"}, want: "NUL"},
		{name: "too large", secrets: []string{strings.Repeat("s", 32*1024+1)}, want: "exceeds 32 KiB"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := startHelper(t, ProcessOptions{
				Export:  ExportResult{Script: "script", FileName: "script.k6.js"},
				Secrets: test.secrets,
			})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Start() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestStartEnforcesExportCaps(t *testing.T) {
	t.Run("file count", func(t *testing.T) {
		files := make([]ExportFile, 33)
		for index := range files {
			files[index] = ExportFile{Path: fmt.Sprintf("file-%d.js", index), Content: "x"}
		}
		_, err := startHelper(t, ProcessOptions{Export: ExportResult{FileName: "file-0.js", Files: files}})
		if err == nil || !strings.Contains(err.Error(), "exceeds 32 files") {
			t.Fatalf("Start() error = %v, want file count cap", err)
		}
	})
	t.Run("file size", func(t *testing.T) {
		_, err := startHelper(t, ProcessOptions{Export: ExportResult{
			Script: strings.Repeat("x", 16*1024*1024+1), FileName: "script.k6.js",
		}})
		if err == nil || !strings.Contains(err.Error(), "exceeds 16 MiB") {
			t.Fatalf("Start() error = %v, want file size cap", err)
		}
	})
}
