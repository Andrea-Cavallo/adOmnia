//go:build windows

package k6

import (
	"errors"
	"os"
	"os/exec"

	ideprocess "github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
)

func requestProcessStop(command *exec.Cmd) (bool, error) {
	if command == nil || command.Process == nil {
		return false, nil
	}
	return false, terminateProcessTree(command)
}

func terminateProcessTree(command *exec.Cmd) error {
	err := ideprocess.TerminateTree(command)
	if errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	if err != nil && command != nil && command.Process != nil {
		killErr := command.Process.Kill()
		if errors.Is(killErr, os.ErrProcessDone) {
			killErr = nil
		}
		err = errors.Join(err, killErr)
	}
	return err
}
