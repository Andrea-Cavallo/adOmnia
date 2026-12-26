//go:build !windows

package terminal

import (
	"fmt"
	"os"
	"syscall"

	pty "github.com/aymanbagabas/go-pty"
)

// terminalStream returns the terminal's I/O on a pollable duplicate of the master. The library leaves
// the master in blocking mode, where a write to a program that reads no input cannot be interrupted,
// not even by closing it: that would keep a goroutine, and the helper process, alive for good.
func terminalStream(terminal pty.Pty) (*os.File, func(), error) {
	unix, ok := terminal.(pty.UnixPty)
	if !ok {
		return nil, nil, fmt.Errorf("unsupported pseudo-terminal %T", terminal)
	}
	fd := -1
	var err error
	syscall.ForkLock.RLock() // no child may inherit the duplicate before it is close-on-exec
	controlErr := unix.Control(func(master uintptr) {
		if fd, err = syscall.Dup(int(master)); err == nil {
			syscall.CloseOnExec(fd)
			err = syscall.SetNonblock(fd, true)
		}
	})
	syscall.ForkLock.RUnlock()
	if err == nil {
		err = controlErr
	}
	if err != nil {
		if fd >= 0 {
			_ = syscall.Close(fd) // the setup error is the one to report
		}
		return nil, nil, err
	}
	stream := os.NewFile(uintptr(fd), terminal.Name())
	return stream, func() { _ = stream.Close() }, nil
}
