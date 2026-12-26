// Package netroute decides where the connections the user asks for start from: this computer, or a server
// reached over Remote SSH. The clients (HTTP, WebSocket, SSE, gRPC, brokers, load tests) dial through it.
// A chosen route that stops working makes connections fail: nothing falls back to this computer.
package netroute

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

// DialFunc opens a connection; names are resolved where the connection starts.
type DialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// ErrUnavailable is the failure of every connection while the server of the chosen route is not connected.
var ErrUnavailable = errors.New("requests are set to start from an SSH server that is not connected: reconnect, or send from this computer")

type route struct {
	id   string
	dial DialFunc
}

var current atomic.Pointer[route] // nil: this computer

// Use sends the next connections through dial. id names the route, for the pools that keep connections.
func Use(id string, dial DialFunc) { current.Store(&route{id: id, dial: dial}) }

// UseLocal goes back to this computer.
func UseLocal() { current.Store(nil) }

// ID is the active route, "" for this computer.
func ID() string {
	if active := current.Load(); active != nil {
		return active.id
	}
	return ""
}

// Dialer returns the dial function of the route active now. A client that keeps it stays on that route.
func Dialer(timeout time.Duration) DialFunc {
	active := current.Load()
	if active == nil {
		return (&net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}).DialContext
	}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if timeout > 0 {
			limited, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			ctx = limited
		}
		return active.dial(ctx, network, address)
	}
}

// NetDialer is Dialer for the libraries that take a Dial(network, address) method.
type NetDialer struct{ Timeout time.Duration }

// Dial opens a connection from the active route.
func (d NetDialer) Dial(network, address string) (net.Conn, error) {
	return Dialer(d.Timeout)(context.Background(), network, address)
}

// Apply makes a transport follow the active route. The proxy settings describe the network of this computer,
// so they do not apply to connections that start from a server.
func Apply(transport *http.Transport) {
	if ID() == "" {
		return
	}
	transport.Proxy = nil
	transport.DialContext = Dialer(30 * time.Second)
}
