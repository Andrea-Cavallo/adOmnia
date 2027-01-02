package process

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// queryWaitDelay bounds the wait for a descendant that keeps the output open after the command has ended.
const queryWaitDelay = time.Second

// Query is a tool started for its answer, not for the Run console. The caller has checked project trust.
type Query struct {
	Binary, Directory string
	// Environment is the whole environment of the command; nil is the one of adOmnia.
	Environment []string
	Timeout     time.Duration
}

// Run returns the output of the command. When it fails, the error is the text of the tool itself.
func (q Query) Run(ctx context.Context, arguments ...string) (stdout, stderr string, err error) {
	out, problems, err := q.Output(ctx, arguments...)
	if err == nil {
		return string(out), string(problems), nil
	}
	if message := CleanToolError(append(out, problems...), 0); message != "" {
		return "", "", errors.New(message)
	}
	return "", "", err
}

// Output returns what the command printed, also when it failed, for tools that describe a failure in their
// output. At the limit, or when ctx is cancelled, the command and the processes it started are killed.
func (q Query) Output(ctx context.Context, arguments ...string) (stdout, stderr []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, q.Timeout)
	defer cancel()
	command := procutil.CommandContext(ctx, q.Binary, arguments...)
	command.Dir, command.Env, command.WaitDelay = q.Directory, q.Environment, queryWaitDelay
	Configure(command, false)
	command.Cancel = func() error { return TerminateTree(command) }
	var out, problems bytes.Buffer
	command.Stdout, command.Stderr = &out, &problems
	err = command.Run()
	if ctx.Err() != nil {
		return nil, nil, fmt.Errorf("the command did not finish: %w", ctx.Err())
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	return out.Bytes(), problems.Bytes(), err
}
