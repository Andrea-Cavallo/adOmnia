package terminal

import pty "github.com/aymanbagabas/go-pty"

// terminalStream: ConPTY is read and written directly, and only closePTY may close it.
func terminalStream(terminal pty.Pty) (pty.Pty, func(), error) {
	return terminal, func() {}, nil
}
