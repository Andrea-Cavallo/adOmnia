package golang

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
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
	// Rounded is true when two floats match only within the tolerance (one part in a billion).
	Rounded bool `json:"rounded"`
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

var compilerMessage = regexp.MustCompile(`(?m)^(.+?\.go):(\d+):(?:\d+:)? (.+)$`)

// onlyExpectedFails tells whether the values to compare may be what stopped the test before the call.
func (p *verifyPlan) onlyExpectedFails(attempt verifyAttempt) bool {
	compared := slices.ContainsFunc(p.expected, func(value verifyValue) bool { return value.text != "" })
	if p.panics || !compared || attempt.stopped != nil || attempt.excluded {
		return false
	}
	if attempt.record != nil {
		return attempt.record.Step == "expected" && (attempt.record.Panicked || attempt.record.Refused)
	}
	return !attempt.built && slices.ContainsFunc(compilerMessage.FindAllStringSubmatch(attempt.output, -1), func(match []string) bool {
		return p.isGeneratedTest(match[1])
	})
}

func (p *verifyPlan) isGeneratedTest(path string) bool {
	return filepath.Base(filepath.FromSlash(path)) == p.fileName
}

func (p *verifyPlan) result(command VerifyCommand, attempt verifyAttempt) VerifyResult {
	// A program that ends normally prints PASS after its own output.
	result := VerifyResult{Outcome: VerifyNotComparable, Values: []VerifyValue{}, Output: strings.TrimSpace(strings.TrimSuffix(attempt.output, "PASS\n"))}
	if attempt.record == nil {
		p.explainMissingRecord(command, attempt, &result)
	} else {
		p.explainRecord(command, attempt, &result)
	}
	if attempt.killFail != nil {
		result.Error += fmt.Sprintf("; some of its processes may still be running: %v", attempt.killFail)
	}
	return result
}

func (p *verifyPlan) explainRecord(command VerifyCommand, attempt verifyAttempt, result *VerifyResult) {
	record := attempt.record
	for index, value := range record.Values {
		shown := VerifyValue(value)
		if shown.Expected == "" && index < len(p.expected) {
			shown.Expected = p.expected[index].simulated
		}
		result.Values = append(result.Values, shown)
	}
	switch {
	case record.Refused:
		result.Error = refusedName(record.Panic)
	case record.Panicked && record.Step == "called":
		result.Panic = record.Panic
		result.Outcome = VerifyDifferent
		if p.panics {
			result.Outcome = VerifyMatches
		}
	case record.Panicked && record.Step == "given":
		result.Error = "the given values panic: " + record.Panic
	case record.Panicked:
		result.Error = "the function returned, but its values could not be compared: " + record.Panic
	case record.Done:
		result.Outcome = p.compareValues(result.Values)
		if len(result.Values) == 0 && !p.panics {
			result.Error = "returned normally, there is no value to compare"
		}
	case attempt.stopped != nil:
		result.Error = stoppedMessage(attempt.stopped, command, "the function did not return")
	case record.Step == "returned":
		result.Error = "the function returned, but its values could not be read"
	default:
		result.Error = "the program exited before the function returned"
	}
}

// compareValues summarises the comparisons made by the test: one difference is enough, one gap prevents a match.
func (p *verifyPlan) compareValues(values []VerifyValue) string {
	if p.panics {
		return VerifyDifferent
	}
	outcome := VerifyMatches
	if len(values) == 0 {
		outcome = VerifyNotComparable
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

func refusedName(name string) string {
	return name + " cannot be used as a value: it is not a constant or a plain error, and the function could call code through it"
}

func stoppedMessage(cause error, command VerifyCommand, state string) string {
	if errors.Is(cause, context.DeadlineExceeded) {
		return fmt.Sprintf("stopped after %s: %s", command.Limit, state)
	}
	return "stopped before the function returned"
}

// explainMissingRecord handles a test that never reached the call.
func (p *verifyPlan) explainMissingRecord(command VerifyCommand, attempt verifyAttempt, result *VerifyResult) {
	switch {
	case attempt.stopped != nil && !attempt.built:
		command.Limit = verifyBuildLimit
		result.Error = stoppedMessage(attempt.stopped, command, "building the test took too long")
	case attempt.stopped != nil:
		result.Error = stoppedMessage(attempt.stopped, command, "the function was not called, check TestMain and the init functions of the package")
	case attempt.built:
		result.Error = "the program exited before the function was called: check TestMain and the init functions of the package"
	case attempt.excluded:
		result.Error = p.targetFile + " is not part of this build: its build tags or its name exclude it on this system"
		result.ErrorPath = p.projectPath(command, p.targetFile)
	default:
		p.explainBuild(command, attempt, result)
	}
}

func (p *verifyPlan) explainBuild(command VerifyCommand, attempt verifyAttempt, result *VerifyResult) {
	matches := compilerMessage.FindAllStringSubmatch(attempt.output, -1)
	if len(matches) == 0 {
		result.Error = ideprocess.CleanToolError([]byte(attempt.output), 0)
		return
	}
	lines := strings.Split(attempt.source, "\n")
	for _, match := range matches {
		line, _ := strconv.Atoi(match[2]) // digits by construction
		if !p.isGeneratedTest(match[1]) || line < 1 || line > len(lines) {
			continue
		}
		for _, guard := range guardsOf(p.usedValues(true)) {
			if lines[line-1] == guard.code {
				result.Error = refusedName(guard.name)
				return
			}
		}
	}
	first := matches[0]
	result.Error = first[3]
	if p.isGeneratedTest(first[1]) {
		result.Error = "the given values do not compile: " + first[3]
		return
	}
	if result.ErrorPath = p.projectPath(command, filepath.FromSlash(first[1])); result.ErrorPath != "" {
		result.ErrorLine, _ = strconv.Atoi(first[2])
	}
}

// projectPath is path relative to the project, "" when it is outside.
func (p *verifyPlan) projectPath(command VerifyCommand, path string) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(p.directory, path)
	}
	return project.RelativeWithin(command.Root, path)
}
