package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"time"

	"github.com/Microsoft/go-winio"
)

// debugAdapterEndpoint returns the named pipe js-debug listens on and the dial function
// for it (F-bf08f5b2c1). A pipe created with the default security descriptor is owned by
// this user, so no unauthenticated loopback TCP endpoint exists that another local user
// could attach to or squat before the adapter binds.
func debugAdapterEndpoint() (string, func(ctx context.Context) (net.Conn, error), func(), error) {
	var suffix [12]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", nil, nil, err
	}
	path := `\\.\pipe\adomnia-jsdebug-` + hex.EncodeToString(suffix[:])
	dial := func(ctx context.Context) (net.Conn, error) {
		// winio.DialPipe takes a timeout instead of a context; bound it by the deadline.
		timeout := 2 * time.Second
		if deadline, ok := ctx.Deadline(); ok {
			if remaining := time.Until(deadline); remaining > 0 {
				timeout = remaining
			}
		}
		return winio.DialPipe(path, &timeout)
	}
	return path, dial, nil, nil
}
