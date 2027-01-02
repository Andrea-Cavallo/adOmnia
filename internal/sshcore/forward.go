package sshcore

import (
	"context"
	"io"
	"net"
	"sync"
	"sync/atomic"
)

// Traffic counts what goes through Forward: open connections, and bytes from and to the ones that were accepted.
type Traffic struct{ Active, In, Out atomic.Int64 }

type counted struct {
	io.Writer
	bytes *atomic.Int64
}

func (c counted) Write(p []byte) (int, error) {
	n, err := c.Writer.Write(p)
	c.bytes.Add(int64(n))
	return n, err
}

// Forward joins every connection accepted by listener to the one dial opens for it. It returns when the
// listener closes, after closing the connections still open.
func Forward(listener net.Listener, dial func(net.Conn) (net.Conn, error), traffic *Traffic) {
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
			traffic.Active.Add(1)
			defer traffic.Active.Add(-1)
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
			join(in, out, traffic)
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
func join(in, out net.Conn, traffic *Traffic) {
	done := make(chan struct{})
	pass := func(to, from net.Conn, bytes *atomic.Int64) {
		_, err := io.Copy(counted{to, bytes}, from)
		if half, ok := to.(interface{ CloseWrite() error }); ok && err == nil {
			_ = half.CloseWrite()
			return
		}
		_ = to.Close()
		_ = from.Close()
	}
	go func() { defer close(done); pass(in, out, &traffic.Out) }()
	pass(out, in, &traffic.In)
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
