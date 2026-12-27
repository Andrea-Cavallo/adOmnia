//go:build !windows

package k6

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	ideprocess "github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
)

func requestProcessStop(command *exec.Cmd) (bool, error) {
	if command == nil || command.Process == nil {
		return false, nil
	}
	err := command.Process.Signal(os.Interrupt)
	if errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
		err = nil
	}
	return true, err
}

func terminateProcessTree(command *exec.Cmd) error {
	err := ideprocess.TerminateTree(command)
	if errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	if err != nil && command != nil && command.Process != nil {
		killErr := command.Process.Kill()
		if errors.Is(killErr, os.ErrProcessDone) || errors.Is(killErr, syscall.ESRCH) {
			killErr = nil
		}
		err = errors.Join(err, killErr)
	}
	return err
}
