//go:build !windows

package sshcore

import (
	"os/exec"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

func shellCommand(line string) *exec.Cmd {
	cmd := procutil.Command("/bin/sh", "-c", "exec "+line)
	procutil.ConfigureChild(cmd)
	return cmd
}
