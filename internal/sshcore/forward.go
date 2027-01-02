package sshcore

import (
	"context"
	"io"
	"net"
	"sync"
	"sync/atomic"
)

// Forward joins every connection accepted by listener to the one dial opens for it. It returns when the
// listener closes, after closing the connections still open. active, if not nil, counts them.
func Forward(listener net.Listener, dial func(net.Conn) (net.Conn, error), active *atomic.Int64) {
	var mu sync.Mutex
	open := map[net.Conn]bool{}
	var wg sync.WaitGroup
	for {
		in, err := listener.Accept()
		if err != nil {
			break
		}
		mu.Lock()
		open[in] = true
		mu.Unlock()
		wg.Go(func() {
			if active != nil {
				active.Add(1)
				defer active.Add(-1)
			}
			defer func() {
				_ = in.Close()
				mu.Lock()
				delete(open, in)
				mu.Unlock()
			}()
			out, err := dial(in)
			if err != nil {
				return
			}
			defer func() { _ = out.Close() }()
			join(in, out)
		})
	}
	mu.Lock()
	for conn := range open {
		_ = conn.Close()
	}
	mu.Unlock()
	wg.Wait()
}

// join copies both ways. The end of one direction is passed on, so the other can still finish its answer.
func join(a, b net.Conn) {
	done := make(chan struct{})
	pass := func(to, from net.Conn) {
		_, err := io.Copy(to, from)
		if half, ok := to.(interface{ CloseWrite() error }); ok && err == nil {
			_ = half.CloseWrite()
			return
		}
		_ = to.Close()
		_ = from.Close()
	}
	go func() { defer close(done); pass(a, b) }()
	pass(b, a)
	<-done
}

// DialFrom opens a connection from the server to address. Unlike the ones of the ssh package it supports
// deadlines, which the clients of brokers and WebSockets need.
func (c *Client) DialFrom(ctx context.Context, address string) (net.Conn, error) {
	remote, err := c.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	local, inner := net.Pipe()
	pass := func(to, from net.Conn) {
		_, _ = io.Copy(to, from) // either end closing ends both
		_ = to.Close()
		_ = from.Close()
	}
	go pass(inner, remote)
	go pass(remote, inner)
	return local, nil
}
