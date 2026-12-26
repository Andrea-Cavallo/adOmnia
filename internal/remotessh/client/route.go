package client

import (
	"context"
	"net"
	"strconv"

	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"
)

// RouteEvent is emitted as "remote-ssh:route"; an empty id is this computer.
type RouteEvent struct {
	ConnectionID string `json:"connectionId"`
}

// Dial opens a TCP connection from the server of a connection: names and localhost are the ones of the server.
func (m *Manager) Dial(ctx context.Context, id, network, address string) (net.Conn, error) {
	if network != "tcp" && network != "tcp4" && network != "tcp6" {
		return nil, &Error{Code: CodeUnsupported, Message: "Only TCP connections go through the SSH connection."}
	}
	host, service, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(service)
	if err != nil || port < 1 || port > 65535 {
		return nil, &Error{Code: CodeInvalidPort, Message: "Enter a port between 1 and 65535."}
	}
	conn, err := m.ready(id)
	if err != nil || conn.ended() {
		return nil, netroute.ErrUnavailable
	}
	stream, err := conn.tunnels.Dial(ctx, host, port)
	if err != nil {
		return nil, err // not a nil *Stream inside the interface
	}
	return stream, nil
}

// RouteRequests makes the API Workspace, load tests, brokers and network tools start their connections from the
// server of a ready connection; "" is this computer. The choice outlives a lost connection, so that requests
// fail instead of silently leaving from here, and works again after a Reconnect.
func (m *Manager) RouteRequests(id string) error {
	if id == "" {
		netroute.UseLocal()
	} else {
		if _, err := m.ready(id); err != nil {
			return err
		}
		netroute.Use(id, func(ctx context.Context, network, address string) (net.Conn, error) {
			return m.Dial(ctx, id, network, address)
		})
	}
	m.emit("remote-ssh:route", RouteEvent{ConnectionID: id})
	return nil
}
