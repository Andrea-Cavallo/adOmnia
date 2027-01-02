package golang

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	verifyRunLimit = 30 * time.Second
	// verifyBuildLimit is the extra time to compile the package before the run limit starts to count.
	verifyBuildLimit = 5 * time.Minute
)

// VerifyCommand is where and with which Go a verification runs.
type VerifyCommand struct {
	Root        string // real path of the project
	Binary      string
	Environment []string
	// Limit stops the function, not the build; 0 means 30 seconds.
	Limit time.Duration
}

// verifyRecord is the file the generated test writes (verifyHarness).
type verifyRecord struct {
	Step                    string
	Panicked, Refused, Done bool
	Panic                   string
	Values                  []struct {
		Type, Text, Expected string
		Matches              *bool
		Rounded              bool
	}
}

// RunVerification builds and runs the test the user confirmed. The project folder receives no file: the test and
// the package's sources, as they were when the source was confirmed, exist only in an overlay, in a temporary
// folder removed before returning.
func RunVerification(ctx context.Context, command VerifyCommand, request VerifyRequest, confirmedSource string) (VerifyResult, error) {
	plan, blocked, err := planVerification(command.Root, request)
	if err != nil {
		return VerifyResult{}, err
	}
	if blocked != "" {
		return VerifyResult{}, errors.New(blocked)
	}
	source, err := plan.render(true)
	if err != nil {
		return VerifyResult{}, err
	}
	if source != confirmedSource {
		return VerifyResult{}, errors.New("the code or the values changed after you confirmed the test: review it again")
	}
	if command.Limit <= 0 {
		command.Limit = verifyRunLimit
	}
	started := time.Now()
	attempt, err := plan.run(ctx, command, source)
	if err != nil {
		return VerifyResult{}, err
	}
	if plan.onlyExpectedFails(attempt) {
		// The function has not been called yet: ask only for the real values.
		if source, err = plan.render(false); err != nil {
			return VerifyResult{}, err
		}
		if attempt, err = plan.run(ctx, command, source); err != nil {
			return VerifyResult{}, err
		}
	}
	result := plan.result(command, attempt)
	result.DurationMs = time.Since(started).Milliseconds()
	return result, nil
}

// verifyAttempt is one build of the test and, when it compiles, one run of it.
type verifyAttempt struct {
	verifyExit
	source string
	built  bool
	// excluded is true when build tags leave the target file out.
	excluded bool
	record   *verifyRecord // nil when the test never started
}

// run compiles the test and then runs the binary itself, as go test would. The two steps are separate so that
// nothing runs before the package is known to be the confirmed one, and so that the limit covers the whole
// program, including its init functions and TestMain.
func (p *verifyPlan) run(ctx context.Context, command VerifyCommand, source string) (attempt verifyAttempt, err error) {
	environment := environmentValues(command.Environment)
	directory, err := os.MkdirTemp(environment["GOTMPDIR"], "adomnia-verify-*")
	if err != nil {
		return verifyAttempt{}, fmt.Errorf("temporary folder unavailable: %w", err)
	}
	defer func() { err = errors.Join(err, removeVerifyDirectory(directory)) }()
	overlay, originalPaths, err := p.writeOverlay(directory, source)
	if err != nil {
		return verifyAttempt{}, fmt.Errorf("could not prepare the test: %w", err)
	}
	// PWD makes the go command see the same path as the overlay.
	runEnvironment := append(WithGoFirstInPath(command.Environment, command.Binary), "PWD="+p.directory)
	tool := verifyProcess{directory: p.directory, executable: command.Binary, arguments: []string{"env", "GOFLAGS"}, environment: runEnvironment, limit: verifyBuildLimit}
	flags, err := tool.run(ctx)
	if err != nil || flags.stopped != nil || flags.failed {
		return verifyAttempt{verifyExit: flags, source: source}, err
	}
	// GOTMPDIR keeps the go command's own build folder in ours, so that a stop leaves nothing behind.
	tool.environment = append(slices.Clone(runEnvironment), "GOTMPDIR="+directory, "GOFLAGS="+safeBuildFlags(flags.output))
	binary := filepath.Join(directory, "verify.test.exe")
	tool.arguments = []string{"test", "-c", "-overlay", overlay, "-vet=off", "-o", binary, "."}
	build, err := tool.run(ctx)
	build.output = originalPaths.Replace(build.output)
	attempt = verifyAttempt{verifyExit: build, source: source, built: !build.failed}
	if err != nil || build.stopped != nil {
		return attempt, err
	}
	if added, err := p.addedFile(); err != nil || added != "" {
		return attempt, cmp.Or(err, fmt.Errorf("%s was added to the package after you confirmed the test: review it again", added))
	}
	if build.failed {
		attempt.excluded = p.targetExcluded(ctx, tool, overlay)
		return attempt, nil
	}
	resultPath := filepath.Join(directory, "result.json")
	test := verifyProcess{directory: p.directory, executable: binary, arguments: []string{"-test.run=^" + p.testName + "$"},
		environment: append(runEnvironment, verifyResultVariable+"="+resultPath), limit: command.Limit}
	attempt.verifyExit, err = test.run(ctx)
	attempt.record = readVerifyRecord(resultPath)
	return attempt, err
}

// targetExcluded asks the go command whether build tags or the file name leave the target file out.
func (p *verifyPlan) targetExcluded(ctx context.Context, tool verifyProcess, overlay string) bool {
	tool.arguments = []string{"list", "-e", "-overlay", overlay, "-f", "{{range .IgnoredGoFiles}}{{println .}}{{end}}", "."}
	list, err := tool.run(ctx)
	return err == nil && !list.failed && slices.Contains(strings.Fields(list.output), p.targetFile)
}

// environmentValues reads the last value of each variable, which is the one a process sees.
func environmentValues(environment []string) map[string]string {
	values := make(map[string]string, len(environment))
	for _, entry := range environment {
		name, value, _ := strings.Cut(entry, "=")
		values[name] = value
	}
	return values
}

// writeOverlay writes the test and the unsaved buffers in directory and returns the overlay file. The compiler
// names the copies in its messages: originalPaths puts the names the user knows back.
func (p *verifyPlan) writeOverlay(directory, source string) (overlay string, originalPaths *strings.Replacer, err error) {
	files := map[string]string{filepath.Join(p.directory, p.fileName): source}
	maps.Copy(files, p.overlay)
	replace := make(map[string]string, len(files))
	var names []string
	for _, path := range sortedMapKeys(files) {
		copyPath := filepath.Join(directory, "source"+strconv.Itoa(len(replace))+".go")
		if err := os.WriteFile(copyPath, []byte(files[path]), 0o600); err != nil {
			return "", nil, err
		}
		replace[path] = copyPath
		shown := path
		if filepath.Dir(path) == p.directory {
			shown = filepath.Base(path)
		}
		names = append(names, copyPath, shown)
		if relative, err := filepath.Rel(p.directory, copyPath); err == nil {
			names = append(names, relative, shown)
		}
	}
	data, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return "", nil, err
	}
	overlay = filepath.Join(directory, "overlay.json")
	return overlay, strings.NewReplacer(names...), os.WriteFile(overlay, data, 0o600)
}

// removeVerifyDirectory retries: on Windows a file stays locked for a moment after its process ended.
func removeVerifyDirectory(directory string) error {
	var err error
	for range 30 {
		if err = os.RemoveAll(directory); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("could not remove the temporary folder %s: %w", directory, err)
}

func readVerifyRecord(path string) *verifyRecord {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var record verifyRecord
	if json.Unmarshal(data, &record) != nil {
		return nil
	}
	return &record
}
