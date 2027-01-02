package golang

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	ideprocess "github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// verifyOutputHalf is what is kept from each end of the program output.
const verifyOutputHalf = 32 << 10

// terminateVerifyTree is a seam: a test makes it fail.
var terminateVerifyTree = ideprocess.TerminateTree

// verifyProcess is one program of a verification: the go command or the test binary.
type verifyProcess struct {
	directory   string
	environment []string
	executable  string
	arguments   []string
	limit       time.Duration
}

// verifyExit tells how a program ended. stopped is the reason when it did not end by itself.
type verifyExit struct {
	output   string
	failed   bool
	stopped  error
	killFail error
}

// run waits for the program. When ctx ends or the limit passes it ends the whole tree while the root process is
// still alive, because on Windows its children can only be found from it.
func (v verifyProcess) run(ctx context.Context) (verifyExit, error) {
	ctx, cancel := context.WithTimeout(ctx, v.limit)
	defer cancel()
	command := procutil.CommandContext(ctx, v.executable, v.arguments...)
	command.Dir, command.Env = v.directory, v.environment
	ideprocess.Configure(command, false)
	var exit verifyExit
	// exec runs Cancel in its own goroutine and Wait returns after it. The process may end, and Wait may reap it,
	// just before Cancel starts: its PID can then belong to another program, so it is checked first. Only the
	// instant between the check and the kill is left.
	command.Cancel = func() error {
		if errors.Is(command.Process.Signal(syscall.Signal(0)), os.ErrProcessDone) {
			return os.ErrProcessDone // it ended by itself: this is not a stop
		}
		exit.stopped = ctx.Err()
		err := terminateVerifyTree(command)
		if errors.Is(err, syscall.ESRCH) {
			return nil // it ended in the meantime
		}
		if err != nil {
			exit.killFail = err
			return errors.Join(err, command.Process.Kill())
		}
		return nil
	}
	command.WaitDelay = 2 * time.Second
	var output verifyOutput
	command.Stdout, command.Stderr = &output, &output
	if err := command.Start(); err != nil {
		if ctx.Err() != nil {
			return verifyExit{stopped: ctx.Err()}, nil
		}
		return verifyExit{}, fmt.Errorf("%s could not start: %w", filepath.Base(v.executable), err)
	}
	ideprocess.RegisterManagedChild(command.Process.Pid, filepath.Base(v.executable))
	exit.failed = command.Wait() != nil
	ideprocess.ReleaseManagedChild(command.Process.Pid)
	exit.output = output.String()
	return exit, nil
}

// harmlessBuildFlags may stay in GOFLAGS: they change how the package compiles, not where the go command writes.
var harmlessBuildFlags = map[string]bool{
	"tags": true, "race": true, "msan": true, "asan": true, "trimpath": true, "buildvcs": true, "gcflags": true, "ldflags": true,
	"asmflags": true, "gccgoflags": true, "compiler": true, "installsuffix": true, "p": true, "pgo": true, "modfile": true, "modcacherw": true,
}

// safeBuildFlags drops from GOFLAGS what would write in the project, such as -mod=mod, -o or -coverprofile, and
// anything unknown.
func safeBuildFlags(flags string) string {
	kept := []string{"-vet=off"} // never empty: an empty GOFLAGS makes the go command read the user's saved one
	for _, entry := range splitBuildFlags(flags) {
		flag := strings.Trim(entry, `"'`)
		if !strings.HasPrefix(flag, "-") {
			continue // a message of the go command, such as a toolchain download
		}
		name, value, _ := strings.Cut(strings.TrimLeft(flag, "-"), "=")
		if harmlessBuildFlags[name] || name == "mod" && (value == "vendor" || value == "readonly") {
			kept = append(kept, entry)
		}
	}
	return strings.Join(kept, " ")
}

// splitBuildFlags splits GOFLAGS like the go command: on spaces, and an entry may be quoted as a whole.
func splitBuildFlags(flags string) []string {
	var entries []string
	for flags = strings.TrimSpace(flags); flags != ""; flags = strings.TrimSpace(flags) {
		end := strings.IndexAny(flags, " \t\r\n")
		if quote := flags[0]; quote == '"' || quote == '\'' {
			if end = strings.IndexByte(flags[1:], quote); end >= 0 {
				end += 2
			}
		}
		if end < 0 {
			end = len(flags)
		}
		entries, flags = append(entries, flags[:end]), flags[end:]
	}
	return entries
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
