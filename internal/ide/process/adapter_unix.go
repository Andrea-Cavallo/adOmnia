//go:build !windows

package process

import (
	"os"
	"os/exec"
	"syscall"
)

func Configure(command *exec.Cmd, _ bool) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// ConfigureDetachedGUI gives a relaunched desktop app its own process group.
func ConfigureDetachedGUI(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func TerminateTree(command *exec.Cmd) error {
	if command == nil || command.Process == nil {
		return nil
	}
	return TerminateTreeByPID(command.Process.Pid)
}

// TerminateTreeByPID arresta l'intero process group a partire dal PID
// indicato, usato dal terminale PTY che non possiede un *exec.Cmd.
func TerminateTreeByPID(pid int) error {
	if pid <= 0 {
		return nil
	}
	return syscall.Kill(-pid, syscall.SIGKILL)
}

// HangupTree asks a terminal shell to leave the way a closed terminal window does: an interactive
// shell passes SIGHUP on to every job it owns, including background ones in other process groups.
func HangupTree(pid int) error {
	if pid <= 0 {
		return nil
	}
	return syscall.Kill(-pid, syscall.SIGHUP)
}

// DefaultShell restituisce la shell interattiva predefinita della piattaforma.
func DefaultShell() (string, []string) {
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell, []string{"-i"}
	}
	return "/bin/sh", nil
}
