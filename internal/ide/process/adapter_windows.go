//go:build windows

package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
	"golang.org/x/sys/windows"
)

const (
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
	detachedProcess       = 0x00000008
)

func Configure(command *exec.Cmd, interactive bool) {
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup}
	if !interactive {
		procutil.Hide(command)
	}
}

// ConfigureDetachedGUI starts a desktop application independently from the
// current process without suppressing its window. It is intentionally separate
// from Configure: CREATE_NO_WINDOW/HideWindow would also hide a windowsgui app
// relaunched by the updater.
func ConfigureDetachedGUI(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | createNewProcessGroup}
}

func TerminateTree(command *exec.Cmd) error {
	if command == nil || command.Process == nil {
		return nil
	}
	return TerminateTreeByPID(command.Process.Pid)
}

// TerminateTreeByPID arresta un intero albero di processi a partire dal
// PID indicato, usato dal terminale PTY che non possiede un *exec.Cmd.
func TerminateTreeByPID(pid int) error {
	if pid <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	kill := procutil.CommandContext(ctx, "taskkill.exe", "/PID", strconv.Itoa(pid), "/T", "/F")
	// Bound pipe draining too, in case a descendant retains an output handle.
	kill.WaitDelay = time.Second
	if output, err := kill.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("arresto albero processi: %w", ctx.Err())
		}
		// A child already exiting makes taskkill fail even though the tree is gone.
		// Exit 128 means the root itself was not found and stays an error.
		if kill.ProcessState != nil && kill.ProcessState.ExitCode() != 128 && reportedProcessesExited(output, time.Second) {
			return nil
		}
		return fmt.Errorf("arresto albero processi fallito: %w (%s)", err, string(output))
	}
	return nil
}

var taskkillPID = regexp.MustCompile(`\d+`)

// reportedProcessesExited waits up to timeout for every process named in the
// taskkill output to exit. It reads only the numbers, because the text is
// localized, and skips adOmnia itself, which is listed as the root's parent.
func reportedProcessesExited(output []byte, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	found := false
	for _, match := range taskkillPID.FindAllString(string(output), -1) {
		pid, err := strconv.ParseUint(match, 10, 32)
		if err != nil {
			return false
		}
		if int(pid) == os.Getpid() {
			continue
		}
		found = true
		if !processExited(uint32(pid), max(0, time.Until(deadline))) {
			return false
		}
	}
	return found
}

func processExited(pid uint32, timeout time.Duration) bool {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		// Any other error (access denied) means the process still exists.
		return errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	defer func() { _ = windows.CloseHandle(handle) }()
	event, err := windows.WaitForSingleObject(handle, uint32(timeout.Milliseconds()))
	return err == nil && event == windows.WAIT_OBJECT_0
}

// DefaultShell restituisce la shell interattiva predefinita della piattaforma.
func DefaultShell() (string, []string) {
	if shell := os.Getenv("COMSPEC"); shell != "" {
		return shell, nil
	}
	return "cmd.exe", nil
}

// HangupTree has no Windows equivalent: callers fall back to TerminateTreeByPID.
func HangupTree(int) error { return errors.ErrUnsupported }
