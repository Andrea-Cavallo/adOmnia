//go:build !windows

package sshcore

import (
	"errors"
	"net"
	"time"
)

func dialAgent(address string) (net.Conn, error) {
	if address == "" {
		return nil, errors.New("no ssh agent")
	}
	return net.DialTimeout("unix", address, 2*time.Second) // #nosec G704 -- local socket of the ssh agent, chosen by the user (SSH_AUTH_SOCK or IdentityAgent)
}
