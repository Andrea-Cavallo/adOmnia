package sshcore

import (
	"net"
	"strings"
	"time"

	"github.com/Microsoft/go-winio"
)

// dialAgent reaches the agent service of Windows, unless the address names another pipe or socket.
func dialAgent(address string) (net.Conn, error) {
	timeout := 2 * time.Second
	if address != "" && !strings.HasPrefix(strings.ReplaceAll(address, "/", `\`), `\\.\pipe\`) {
		if conn, err := net.DialTimeout("unix", WindowsPath(address), timeout); err == nil { // #nosec G704 -- local socket of the ssh agent, chosen by the user
			return conn, nil
		}
		address = ""
	}
	if address == "" {
		address = `\\.\pipe\openssh-ssh-agent`
	}
	return winio.DialPipe(address, &timeout)
}
