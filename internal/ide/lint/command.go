package lint

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const (
	maxCommandOutput = 32 << 20
	// commandWaitDelay bounds the wait for children that keep the output open.
	commandWaitDelay = 2 * time.Second
)

// Command is one run of a linter. The caller has checked that the project is trusted.
type Command struct {
	Executable  string
	Arguments   []string
	Directory   string
	Environment []string
	Timeout     time.Duration

	outputLimit int // 0 means maxCommandOutput
}

// Output is what a finished command printed. Linters exit with an error code when they find something, so
// the code alone is not a failure.
type Output struct {
	Stdout, Stderr []byte
	ExitCode       int
}

// Run waits for the command. Its whole process tree ends with ctx or at the timeout.
func (c Command) Run(ctx context.Context) (Output, error) {
	limited, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	command := procutil.CommandContext(limited, c.Executable, c.Arguments...)
	command.Dir, command.Env, command.WaitDelay = c.Directory, c.Environment, commandWaitDelay
	process.Configure(command, false)
	command.Cancel = func() error { return process.TerminateTree(command) }
	stdout, stderr := c.buffer(), c.buffer()
	command.Stdout, command.Stderr = stdout, stderr
	err := command.Run()
	name := filepath.Base(c.Executable)
	if ctx.Err() != nil {
		return Output{}, ctx.Err()
	}
	if limited.Err() != nil {
		return Output{}, fmt.Errorf("%s did not finish within %s", name, c.Timeout)
	}
	if stdout.overflowed {
		return Output{}, fmt.Errorf("%s printed too much output to read", name)
	}
	if exit := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exit) {
		return Output{}, fmt.Errorf("could not run %s: %w", name, err)
	}
	return Output{Stdout: stdout.content.Bytes(), Stderr: stderr.content.Bytes(), ExitCode: command.ProcessState.ExitCode()}, nil
}

func (c Command) buffer() *cappedBuffer {
	if c.outputLimit > 0 {
		return &cappedBuffer{limit: c.outputLimit}
	}
	return &cappedBuffer{limit: maxCommandOutput}
}

// cappedBuffer remembers that output was dropped: half a report must not be read as a whole one. The buffer
// is not embedded, or its ReadFrom would bypass the limit.
type cappedBuffer struct {
	content    bytes.Buffer
	limit      int
	overflowed bool
}

func (b *cappedBuffer) Write(data []byte) (int, error) {
	kept := data[:min(len(data), b.limit-b.content.Len())]
	b.overflowed = b.overflowed || len(kept) < len(data)
	b.content.Write(kept)
	return len(data), nil
}
