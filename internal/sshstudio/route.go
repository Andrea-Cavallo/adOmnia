package sshstudio

import (
	"context"
	"errors"
	"net"

	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"
)

// RouteRequests makes API requests, load tests, brokers and network tools start from a server, and returns the
// name of the route. It outlives a lost connection: requests then fail instead of leaving from this computer.
func (m *Manager) RouteRequests(id string) (string, error) {
	if _, err := m.link(id); err != nil {
		return "", err
	}
	route := OwnerPrefix + id
	netroute.Use(route, func(ctx context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" && network != "tcp4" && network != "tcp6" {
			return nil, errors.New("only TCP connections go through the SSH connection")
		}
		l, err := m.link(id)
		if err != nil {
			return nil, netroute.ErrUnavailable
		}
		return l.client.DialFrom(ctx, address)
	})
	return route, nil
}
