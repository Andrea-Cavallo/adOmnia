//go:build !windows

package process

import (
	"fmt"
	"os/exec"
	"syscall"
)

// ConfigureInterruptible: su Unix basta il process group, il segnale arriva direttamente.
func ConfigureInterruptible(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

const InterruptHelperSource = ""

// Interrupt manda SIGINT al processo (il helper serve solo su Windows).
//
// A pid <= 0 is refused: kill(0) would signal adOmnia's own process group.
func Interrupt(pid int, _ string) error {
	if pid <= 0 {
		return fmt.Errorf("invalid process id %d", pid)
	}
	return syscall.Kill(pid, syscall.SIGINT)
}

func InterruptHelperPath() string { return "" }
