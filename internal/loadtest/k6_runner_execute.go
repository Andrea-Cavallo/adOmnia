package loadtest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
)

const (
	k6SummaryFileName  = "summary.json"
	maxK6ArtifactBytes = 16 * 1024 * 1024
)

type k6CompletedRun struct {
	result   K6RunResult
	summary  []byte
	report   []byte
	runErr   error
	closeErr error
}

type k6ProcessOutcome struct {
	exitCode int
	err      error
}

func (r *K6Runner) execute(runCtx context.Context, cancel context.CancelFunc, process *k6.Process, prepared k6PreparedRun) {
	defer func() {
		cancel()
		r.mu.Lock()
		r.process, r.cancel = nil, nil
		done := r.done
		r.mu.Unlock()
		close(done)
	}()
	exitCode, waitErr := process.Wait(context.WithoutCancel(runCtx))
	outcome := k6ProcessOutcome{exitCode: exitCode, err: waitErr}
	completed := r.completeRun(runCtx, process, prepared, outcome)
	r.mu.Lock()
	r.result = completed.result
	r.summary = completed.summary
	r.report = completed.report
	r.runErr = completed.runErr
	r.closeErr = completed.closeErr
	r.mu.Unlock()
}

func (r *K6Runner) completeRun(runCtx context.Context, process *k6.Process, prepared k6PreparedRun, outcome k6ProcessOutcome) k6CompletedRun {
	details := newK6RunDetails(process, prepared, outcome)
	var finalErr error
	record := func(err error) {
		if err == nil {
			return
		}
		finalErr = errors.Join(finalErr, err)
		if details.Error == "" {
			details.Error = err.Error()
		} else {
			details.Error += "; " + err.Error()
		}
	}
	recordArtifact := func(err error) {
		if err == nil {
			return
		}
		if details.Status != "stopped" {
			details.Status = "error"
		}
		record(err)
	}
	record(outcome.err)
	summary, summaryErr := applyK6Summary(&details, process, prepared)
	recordArtifact(summaryErr)
	var report []byte
	if r.options.IncludeReport {
		var reportErr error
		report, reportErr = applyK6Report(&details, process)
		recordArtifact(reportErr)
	}
	cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(runCtx), k6CleanupTimeout)
	closeErr := process.Close(cleanupCtx)
	cleanupCancel()
	record(closeErr)
	native, mappingErr := mapK6NativeResult(details, prepared.scenario, prepared.plan)
	recordArtifact(mappingErr)
	saved, saveErr := r.saveK6History(&details, native, finalErr)
	record(saveErr)
	result := K6RunResult{Native: native, Details: details, Saved: saved}
	finalErr = redactK6RunError(finalErr, prepared.redactionValues)
	closeErr = redactK6RunError(closeErr, prepared.redactionValues)
	result.Details.Error = redactK6RunText(result.Details.Error, prepared.redactionValues)
	completed := k6CompletedRun{result: result, report: report, runErr: finalErr, closeErr: closeErr}
	if details.HasSummary {
		completed.summary = summary
	}
	return completed
}

func newK6RunDetails(process *k6.Process, prepared k6PreparedRun, outcome k6ProcessOutcome) k6.LoadRunResult {
	progress, _ := process.Progress()
	details := k6.LoadRunResult{
		LoadTestID: prepared.plan.Test.ID, CollectionID: prepared.plan.Collection,
		LoadTestName: prepared.plan.Test.Name, Environment: prepared.plan.Test.Settings.Environment,
		K6Version: prepared.version, ExitCode: outcome.exitCode,
		Status:    k6.RunStatus(outcome.exitCode, process.IsStopping(), outcome.err),
		StartedAt: prepared.startedAt.UnixMilli(), FinishedAt: time.Now().UnixMilli(),
		Thresholds: []k6.LoadRunThreshold{}, Steps: []k6.LoadRunStep{},
	}
	details.Totals.Interrupted = progress.Interrupted
	return details
}

func applyK6Summary(details *k6.LoadRunResult, process *k6.Process, prepared k6PreparedRun) ([]byte, error) {
	summary, found, err := readK6Artifact(process.Directory(), k6SummaryFileName, maxK6ArtifactBytes)
	if err != nil {
		return nil, err
	}
	if !found {
		if details.Status != "stopped" && details.Status != "error" {
			return nil, errors.New("k6 summary is missing")
		}
		return nil, nil
	}
	if err := k6.ApplySummary(details, summary, prepared.plan.Test, prepared.processOptions.Export.Steps); err != nil {
		return nil, err
	}
	details.HasSummary = true
	return summary, nil
}

func applyK6Report(details *k6.LoadRunResult, process *k6.Process) ([]byte, error) {
	report, found, err := readK6Artifact(process.Directory(), k6ReportFileName, maxK6ArtifactBytes)
	if err != nil {
		return nil, err
	}
	if !found {
		if details.Status != "stopped" && details.Status != "error" {
			return nil, errors.New("k6 report is missing")
		}
		return nil, nil
	}
	details.HasReport = true
	return report, nil
}

func readK6Artifact(directory, name string, limit int64) ([]byte, bool, error) {
	file, err := os.Open(filepath.Join(directory, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("open k6 %s: %w", name, err)
	}
	data, readErr := io.ReadAll(io.LimitReader(file, limit+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		return nil, false, fmt.Errorf("read k6 %s: %w", name, errors.Join(readErr, closeErr))
	}
	if int64(len(data)) > limit {
		return nil, false, fmt.Errorf("k6 %s exceeds %d MiB", name, limit/(1024*1024))
	}
	return data, true, nil
}

func (r *K6Runner) saveK6History(details *k6.LoadRunResult, native Result, finalErr error) (*RunSummary, error) {
	if finalErr != nil || details.Status == "error" || r.options.History == nil {
		return nil, nil
	}
	if !details.HasSummary && details.Status != "stopped" {
		return nil, nil
	}
	saved, err := r.options.History.Save(r.id, native)
	if err != nil {
		return nil, fmt.Errorf("save k6 run history: %w", err)
	}
	return &saved, nil
}
