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
	if stdout.Overflowed() {
		return Output{}, fmt.Errorf("%s printed too much output to read", name)
	}
	if exit := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exit) {
		return Output{}, fmt.Errorf("could not run %s: %w", name, err)
	}
	return Output{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: command.ProcessState.ExitCode()}, nil
}

func (c Command) buffer() *CappedBuffer {
	if c.outputLimit > 0 {
		return NewCappedBuffer(c.outputLimit)
	}
	return NewCappedBuffer(maxCommandOutput)
}

// CappedBuffer keeps the first bytes of an output and remembers that it dropped some: half a report must not
// be read as a whole one. The buffer is not embedded, or its ReadFrom would bypass the limit.
type CappedBuffer struct {
	content    bytes.Buffer
	limit      int
	overflowed bool
}

func NewCappedBuffer(limit int) *CappedBuffer { return &CappedBuffer{limit: limit} }

func (b *CappedBuffer) Write(data []byte) (int, error) {
	kept := data[:min(len(data), b.limit-b.content.Len())]
	b.overflowed = b.overflowed || len(kept) < len(data)
	b.content.Write(kept)
	return len(data), nil
}

func (b *CappedBuffer) Bytes() []byte { return b.content.Bytes() }

// Overflowed is true when the output was longer than the limit.
func (b *CappedBuffer) Overflowed() bool { return b.overflowed }
