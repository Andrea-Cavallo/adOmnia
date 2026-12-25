//go:build !windows

package web

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
)

// debugAdapterEndpoint creates a private (0700) directory and returns the unix socket path
// inside it, its dial function and its session cleanup (F-bf08f5b2c1): the directory
// permissions keep other local users from reaching the adapter, and no loopback TCP
// endpoint exists. Cleanup belongs to the session, not to an individual connection,
// because js-debug child sessions redial the same socket.
func debugAdapterEndpoint() (string, func(ctx context.Context) (net.Conn, error), func(), error) {
	dir, err := os.MkdirTemp("", "adomnia-jsdebug-")
	if err != nil {
		return "", nil, nil, err
	}
	path := filepath.Join(dir, "dap.sock")
	dial := func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}
	var once sync.Once
	cleanup := func() { once.Do(func() { _ = os.RemoveAll(dir) }) }
	return path, dial, cleanup, nil
}
