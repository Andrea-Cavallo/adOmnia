package loadtest

import (
	"errors"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
)

func (c *K6Coordinator) observeLine(record *k6RunRecord, line string) {
	c.mu.Lock()
	emit := c.emit
	c.mu.Unlock()
	if emit == nil {
		return
	}
	emit(EventK6Output, K6Output{RunID: record.id, Line: line})
	progress, ok := k6.ParseProgress(line)
	if !ok {
		return
	}
	iterations, ok := k6NativeProgressIterations(progress.Iterations)
	if !ok {
		return
	}
	// Only fields present in k6 output are populated. In particular, k6
	// iterations are not silently presented as native request counts.
	emit(EventProgress, Progress{
		RunID:      record.id,
		ElapsedS:   float64(progress.ElapsedMs) / 1000,
		VUs:        progress.VUs,
		Stage:      -1,
		Measuring:  true,
		Iterations: iterations,
	})
}

func k6NativeProgressIterations(value int64) (int, bool) {
	if value < 0 || uint64(value) > uint64(^uint(0)>>1) {
		return 0, false
	}
	return int(value), true
}

func (c *K6Coordinator) complete(record *k6RunRecord, result K6RunResult, waitErr, closeErr error) {
	finalErr := errors.Join(waitErr, closeErr)
	hasResult := hasK6NativeResult(result.Native)
	if waitErr == nil && hasResult {
		c.saveHistory(record, &result, &finalErr)
	}

	c.mu.Lock()
	record.result = result
	record.err = finalErr
	record.closeErr = errors.Join(record.closeErr, closeErr)
	record.runner = nil
	record.finished = true
	c.active--
	c.pruneLocked()
	emit := c.emit
	c.mu.Unlock()

	// Terminal data is visible before callbacks run, so an event consumer can
	// poll or Wait without deadlocking the completion watcher.
	close(record.done)
	if emit == nil {
		return
	}
	finished := Finished{RunID: record.id, Error: errorText(finalErr), Saved: result.Saved}
	if waitErr == nil && hasResult {
		finished.Result = &result.Native
	}
	emit(EventFinished, finished)
	emit(EventK6Finished, K6Finished{RunID: record.id, Result: result, Error: errorText(finalErr)})
}

func (c *K6Coordinator) saveHistory(record *k6RunRecord, result *K6RunResult, finalErr *error) {
	c.mu.Lock()
	history := c.history
	c.mu.Unlock()
	if history == nil {
		return
	}
	saved, err := history.Save(record.id, result.Native)
	if err != nil {
		*finalErr = errors.Join(*finalErr, err)
		return
	}
	result.Saved = &saved
}

func hasK6NativeResult(result Result) bool {
	return result.Name != "" || result.StartedAt != ""
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
