//go:build !windows

package web

import "net"

// listenOnAdapterEndpoint stands up a server on the session's unix socket, like js-debug does.
func listenOnAdapterEndpoint(path string) (net.Listener, error) {
	return net.Listen("unix", path)
}
