package web

import (
	"net"

	"github.com/Microsoft/go-winio"
)

// listenOnAdapterEndpoint stands up a server on the session's pipe, like js-debug does.
func listenOnAdapterEndpoint(path string) (net.Listener, error) {
	return winio.ListenPipe(path, nil)
}
