package golang

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	ideprocess "github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const (
	verifyRunLimit = 30 * time.Second
	// verifyBuildLimit is the extra time to compile the package before the run limit starts to count.
	verifyBuildLimit = 5 * time.Minute
	// verifyOutputHalf is what is kept from each end of the program output.
	verifyOutputHalf = 32 << 10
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
	Deadline                 int64
	Returned, Panicked, Done bool
	Panic                    string
	Values                   []struct {
		Type, Text, Expected string
		Matches              *bool
	}
}

// RunVerification runs the test the user confirmed. The project folder receives no file: the test and the
// unsaved buffers exist only in an overlay, in a temporary folder removed before returning.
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
		return VerifyResult{}, errors.New("the test changed after you confirmed it: review it again")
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
		if attempt, err = plan.runWithoutExpected(ctx, command); err != nil {
			return VerifyResult{}, err
		}
	}
	result := plan.result(command, attempt)
	result.DurationMs = time.Since(started).Milliseconds()
	return result, nil
}

// verifyAttempt is one execution of go test. record is nil when the test never started.
type verifyAttempt struct {
	record   *verifyRecord
	output   string
	stopped  error
	ended    time.Time
	expected bool // the source compared the expected values
}

func (p *verifyPlan) run(ctx context.Context, command VerifyCommand, source string) (attempt verifyAttempt, err error) {
	environment := newVerifyEnvironment(command.Environment)
	directory, err := os.MkdirTemp(environment["GOTMPDIR"], "adomnia-verify-*")
	if err != nil {
		return verifyAttempt{}, fmt.Errorf("temporary folder unavailable: %w", err)
	}
	defer func() { err = errors.Join(err, removeVerifyDirectory(directory)) }()
	overlay, originalPaths, err := p.writeOverlay(directory, source)
	if err != nil {
		return verifyAttempt{}, fmt.Errorf("could not prepare the test: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, verifyBuildLimit+command.Limit)
	defer cancel()
	// paniconexit0 would turn os.Exit(0) into a panic the function could recover: the program must really end.
	test := procutil.CommandContext(ctx, command.Binary, "test", "-overlay", overlay, "-count=1", "-vet=off", "-v",
		"-timeout", command.Limit.String(), "-run", "^"+p.testName+"$", ".", "-args", "-test.paniconexit0=false")
	resultPath := filepath.Join(directory, "result.json")
	test.Dir = p.directory
	// GOTMPDIR keeps the go command's own build folder in ours, so that a stop leaves nothing behind. PWD makes
	// it see the same path as the overlay.
	test.Env = append(WithGoFirstInPath(command.Environment, command.Binary),
		"GOTMPDIR="+directory, "PWD="+p.directory, verifyResultVariable+"="+resultPath)
	ideprocess.Configure(test, false)
	test.Cancel = func() error { return ideprocess.TerminateTree(test) }
	test.WaitDelay = 2 * time.Second
	var output verifyOutput
	test.Stdout, test.Stderr = &output, &output
	if err := test.Start(); err != nil {
		return verifyAttempt{}, fmt.Errorf("go test could not start: %w", err)
	}
	ideprocess.RegisterManagedChild(test.Process.Pid, filepath.Base(command.Binary))
	_ = test.Wait() // the record and the output tell what happened, the exit code adds nothing
	ideprocess.ReleaseManagedChild(test.Process.Pid)
	attempt = verifyAttempt{record: readVerifyRecord(resultPath), output: originalPaths.Replace(output.String()), stopped: ctx.Err(), ended: time.Now(), expected: true}
	if attempt.timedOut() {
		// go test ends the function but not the processes it started.
		_ = ideprocess.TerminateTree(test) // best effort: usually nothing is left
	}
	return attempt, nil
}

// newVerifyEnvironment reads the last value of each variable, which is the one a process sees.
func newVerifyEnvironment(environment []string) map[string]string {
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

func (a verifyAttempt) timedOut() bool {
	return a.record != nil && !a.record.Done && a.record.Deadline > 0 && a.ended.UnixNano() >= a.record.Deadline
}

// onlyExpectedFails tells whether the generated test itself does not compile while it compares values: nothing
// has run yet, and the comparison may be the only reason.
func (p *verifyPlan) onlyExpectedFails(attempt verifyAttempt) bool {
	if p.panics || len(p.expected) == 0 || attempt.record != nil || attempt.stopped != nil || !buildFailed.MatchString(attempt.output) {
		return false
	}
	for _, match := range compilerMessage.FindAllStringSubmatch(attempt.output, -1) {
		if filepath.Base(filepath.FromSlash(match[1])) == p.fileName {
			return true
		}
	}
	return false
}

// runWithoutExpected asks only for the real values: the user sees them next to the simulated text.
func (p *verifyPlan) runWithoutExpected(ctx context.Context, command VerifyCommand) (verifyAttempt, error) {
	source, err := p.render(false)
	if err != nil {
		return verifyAttempt{}, err
	}
	attempt, err := p.run(ctx, command, source)
	attempt.expected = false
	return attempt, err
}

// verifyOutput keeps the beginning, where the compiler speaks, and the end, where a program says why it stopped.
type verifyOutput struct {
	head, tail []byte
	dropped    bool
}

func (o *verifyOutput) Write(data []byte) (int, error) {
	written := len(data)
	if room := verifyOutputHalf - len(o.head); room > 0 {
		taken := min(room, len(data))
		o.head, data = append(o.head, data[:taken]...), data[taken:]
	}
	o.tail = append(o.tail, data...)
	if extra := len(o.tail) - verifyOutputHalf; extra > 0 {
		o.tail, o.dropped = append(o.tail[:0], o.tail[extra:]...), true
	}
	return written, nil
}

func (o *verifyOutput) String() string {
	if !o.dropped {
		return string(o.head) + string(o.tail)
	}
	return string(o.head) + "\n… output omitted …\n" + string(o.tail)
}
