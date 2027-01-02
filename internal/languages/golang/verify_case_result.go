package golang

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	ideprocess "github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

// Outcomes of a verification. A match is reported only when every result was compared.
const (
	VerifyMatches       = "matches"
	VerifyDifferent     = "different"
	VerifyNotComparable = "not-comparable"
)

// VerifyValue is one result of the function next to the simulated one. Matches is nil when they were not compared.
type VerifyValue struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Expected string `json:"expected"`
	Matches  *bool  `json:"matches"`
}

// VerifyResult is the outcome of a real run.
type VerifyResult struct {
	Outcome string        `json:"outcome"`
	Values  []VerifyValue `json:"values"`
	Panic   string        `json:"panic"`
	// Error explains a run without a result: compiler, timeout, stopped, exited before returning.
	Error string `json:"error"`
	// ErrorPath is project-relative, "" when the error is not in a project file.
	ErrorPath  string `json:"errorPath"`
	ErrorLine  int    `json:"errorLine"`
	Output     string `json:"output"`
	DurationMs int64  `json:"durationMs"`
}

var (
	compilerMessage = regexp.MustCompile(`(?m)^(.+?\.go):(\d+):(?:\d+:)? (.+)$`)
	buildFailed     = regexp.MustCompile(`(?m)^FAIL\t.* \[(build|setup) failed\]\s*$`)
	programEnded    = regexp.MustCompile(`(?m)^(FAIL|ok  )\t`)
)

func (p *verifyPlan) result(command VerifyCommand, attempt verifyAttempt) VerifyResult {
	result := VerifyResult{Outcome: VerifyNotComparable, Values: []VerifyValue{}, Output: p.programOutput(attempt.output)}
	record := attempt.record
	if record == nil {
		p.explainMissingRecord(command, attempt, &result)
		return result
	}
	for index, value := range record.Values {
		shown := VerifyValue(value)
		if !attempt.expected && index < len(p.expected) {
			shown.Expected = p.expected[index].text
		}
		result.Values = append(result.Values, shown)
	}
	switch {
	case record.Panicked:
		result.Panic = record.Panic
		result.Outcome = VerifyDifferent
		if p.panics {
			result.Outcome = VerifyMatches
		}
	case record.Done:
		result.Outcome = p.compareValues(result.Values)
	case attempt.timedOut():
		result.Error = fmt.Sprintf("stopped after %s: the function did not return", command.Limit)
	case attempt.stopped != nil:
		result.Error = stoppedMessage(attempt.stopped)
	case record.Returned:
		result.Error = "the function returned, but its values could not be read"
	default:
		result.Error = "the program exited before the function returned"
	}
	return result
}

// compareValues summarises the comparisons made by the test: one difference is enough, one gap prevents a match.
func (p *verifyPlan) compareValues(values []VerifyValue) string {
	if p.panics {
		return VerifyDifferent
	}
	outcome := VerifyMatches
	if len(values) == 0 {
		outcome = VerifyNotComparable // it returned, but there is nothing to compare
	}
	for _, value := range values {
		if value.Matches == nil {
			outcome = VerifyNotComparable
		} else if !*value.Matches {
			return VerifyDifferent
		}
	}
	return outcome
}

func stoppedMessage(cause error) string {
	if errors.Is(cause, context.DeadlineExceeded) {
		return "stopped: building and running the test took too long"
	}
	return "stopped before the function returned"
}

// explainMissingRecord handles a test that never reached the call.
func (p *verifyPlan) explainMissingRecord(command VerifyCommand, attempt verifyAttempt, result *VerifyResult) {
	if attempt.stopped != nil {
		result.Error = stoppedMessage(attempt.stopped)
		return
	}
	if !buildFailed.MatchString(attempt.output) {
		result.Error = ideprocess.CleanToolError([]byte(attempt.output), 0)
		if programEnded.MatchString(attempt.output) {
			result.Error = "the program exited before the function was called: check TestMain and the init functions of the package"
		}
		return
	}
	match := compilerMessage.FindStringSubmatch(attempt.output)
	if match == nil {
		result.Error = ideprocess.CleanToolError([]byte(attempt.output), 0)
		return
	}
	result.Error = match[3]
	path := filepath.FromSlash(match[1])
	if filepath.Base(path) == p.fileName {
		result.Error = "the given values do not compile: " + match[3]
		return
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(p.directory, path)
	}
	if result.ErrorPath = project.RelativeWithin(command.Root, path); result.ErrorPath != "" {
		result.ErrorLine, _ = strconv.Atoi(match[2]) // digits by construction
	}
}

// programOutput drops the lines go test adds around what the program printed.
func (p *verifyPlan) programOutput(output string) string {
	var kept []string
	for line := range strings.Lines(output) {
		trimmed := strings.TrimRight(line, "\r\n")
		if strings.Contains(trimmed, "=== RUN") && strings.Contains(trimmed, p.testName) || trimmed == "PASS" || trimmed == "FAIL" || programEnded.MatchString(trimmed) {
			continue
		}
		if before, _, found := strings.Cut(line, "--- PASS: "+p.testName); found {
			line = before
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, ""))
}
