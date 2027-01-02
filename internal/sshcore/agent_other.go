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
	return net.DialTimeout("unix", address, 2*time.Second)
}
