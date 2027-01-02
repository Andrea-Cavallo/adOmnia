// Package sshcore opens SSH connections for the whole app: one connection per server, shared by terminals,
// files, tunnels and database traffic. OpenSSH resolves the configuration (ssh -G); the connection itself is
// golang.org/x/crypto/ssh.
package sshcore

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	maxHops           = 8
	keepaliveInterval = 15 * time.Second
	keepaliveTimeout  = 30 * time.Second
)

// ErrRefused is the end of a connection whose question the user declined.
var ErrRefused = errors.New("the sign-in was cancelled")

// Target says where to connect. Host may be an alias of ~/.ssh/config; what is set here wins over it.
type Target struct {
	Host         string
	Port         int
	User         string
	IdentityFile string
	Password     string
	Passphrase   string
	HostKey      string // SHA256:… fingerprint accepted instead of known_hosts
	jump         string // ProxyJump hops left before this one
}

// Question is something only the user can answer during a sign-in.
type Question struct {
	Host    string
	Text    string
	Confirm bool // yes or no; otherwise hidden text
	Retry   bool // the last answer was refused
}

// Ask returns the answer, or false to stop the sign-in. A nil Ask never asks.
type Ask func(ctx context.Context, q Question) (string, bool)

// Client is a connection to a server and to the bastions in between.
type Client struct {
	*ssh.Client
	Label string // user@host:port
	via   *Client
	done  chan struct{}
}

// Done is closed when the connection ends, for whatever reason.
func (c *Client) Done() <-chan struct{} { return c.done }

// Close ends the connection and the ones to its bastions.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	return errors.Join(c.Client.Close(), c.via.Close())
}

// Dial connects and signs in. timeout bounds each step that waits for a server, not the time the user takes to
// answer. It includes the SSH handshake: a server that accepts the connection and then stays silent fails too.
func Dial(ctx context.Context, t Target, timeout time.Duration, ask Ask) (*Client, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	d := &dialer{ctx: ctx, cancel: cancel, timeout: timeout, ask: ask}
	return d.dial(t, 0)
}

type dialer struct {
	ctx     context.Context
	cancel  context.CancelCauseFunc
	timeout time.Duration
	ask     Ask
}

func (d *dialer) dial(t Target, depth int) (*Client, error) {
	if depth > maxHops {
		return nil, errors.New("too many ProxyJump hosts: check ~/.ssh/config for a loop")
	}
	e, err := resolve(d.ctx, t)
	if err != nil {
		return nil, err
	}
	if e.User == "" {
		return nil, errors.New("SSH user is required")
	}
	address := net.JoinHostPort(e.HostName, strconv.Itoa(e.Port))
	raw, via, err := d.reach(t, e, address, depth)
	if err != nil {
		return nil, err
	}
	client, err := d.handshake(raw, t, e, address)
	if err != nil {
		_ = raw.Close() // the handshake error is the one to report
		_ = via.Close()
		if command, ok := raw.(*commandConn); ok && d.ctx.Err() == nil {
			err = command.explain(err)
		}
		return nil, err
	}
	client.via = via
	go client.watch()
	return client, nil
}

// reach opens the connection to address, through the bastions or the ProxyCommand if there are any.
func (d *dialer) reach(t Target, e Effective, address string, depth int) (net.Conn, *Client, error) {
	jump := cmp.Or(t.jump, e.ProxyJump)
	if jump == "" && e.proxyCommand != "" {
		raw, err := dialCommand(t, e)
		return raw, nil, err
	}
	ctx, cancel := context.WithTimeout(d.ctx, d.timeout)
	defer cancel()
	if jump == "" {
		raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
		if err != nil {
			return nil, nil, fmt.Errorf("cannot reach %s: %w", address, err)
		}
		return raw, nil, nil
	}
	hop, err := jumpTarget(jump)
	if err != nil {
		return nil, nil, err
	}
	via, err := d.dial(hop, depth+1)
	if err != nil {
		return nil, nil, fmt.Errorf("bastion %s: %w", hop.Host, err)
	}
	inner, cancelInner := context.WithTimeout(d.ctx, d.timeout) // the bastion sign-in may have used up the first one
	defer cancelInner()
	raw, err := via.DialContext(inner, "tcp", address)
	if err != nil {
		_ = via.Close()
		return nil, nil, fmt.Errorf("cannot reach %s from %s: %w", address, via.Label, err)
	}
	return raw, via, nil
}

func (d *dialer) handshake(raw net.Conn, t Target, e Effective, address string) (*Client, error) {
	label := e.User + "@" + e.HostName
	if e.Port != 22 {
		label += ":" + strconv.Itoa(e.Port)
	}
	var expired atomic.Bool
	watchdog := time.AfterFunc(d.timeout, func() { expired.Store(true); _ = raw.Close() })
	defer watchdog.Stop()
	defer context.AfterFunc(d.ctx, func() { _ = raw.Close() })()
	ask := d.asker(label, watchdog)

	keys, err := newHostKeys(e, address, t.HostKey)
	if err != nil {
		return nil, err
	}
	if ask != nil {
		keys.confirm = func(text string) bool { _, ok := ask(Question{Text: text, Confirm: true}); return ok }
	}
	auth, closeAgent, err := authMethods(t, e, label, ask)
	if err != nil {
		return nil, err
	}
	defer closeAgent()
	conn, channels, requests, err := ssh.NewClientConn(raw, address, &ssh.ClientConfig{
		User: e.User, Auth: auth, HostKeyCallback: keys.verify, HostKeyAlgorithms: keys.algorithms(),
	})
	if err != nil {
		return nil, d.explain(err, keys.failure, expired.Load(), label)
	}
	return &Client{Client: ssh.NewClient(conn, channels, requests), Label: label, done: make(chan struct{})}, nil
}

// asker stops the clock while the user answers, and the whole sign-in when they decline.
func (d *dialer) asker(label string, watchdog *time.Timer) func(Question) (string, bool) {
	if d.ask == nil {
		return nil
	}
	return func(q Question) (string, bool) {
		watchdog.Stop()
		q.Host = label
		answer, ok := d.ask(d.ctx, q)
		if !ok {
			d.cancel(ErrRefused)
			return "", false
		}
		watchdog.Reset(d.timeout)
		return answer, true
	}
}

func (d *dialer) explain(err, hostKey error, expired bool, label string) error {
	switch {
	case d.ctx.Err() != nil:
		return context.Cause(d.ctx)
	case hostKey != nil:
		return hostKey
	case expired:
		return fmt.Errorf("%s did not answer within %s", label, d.timeout)
	case strings.Contains(err.Error(), "unable to authenticate"), strings.Contains(err.Error(), "oo many authentication failures"):
		return fmt.Errorf("authentication failed for %s", label)
	}
	return fmt.Errorf("SSH connection to %s failed: %w", label, err)
}

// watch notices a dead link, which TCP alone may hide for many minutes, and closes the bastions with the connection.
func (c *Client) watch() {
	defer close(c.done)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = c.Wait() // the reason does not matter: the connection is over
	}()
	tick := time.NewTicker(keepaliveInterval)
	defer tick.Stop()
	for {
		select {
		case <-ended:
			_ = c.via.Close()
			return
		case <-tick.C:
			late := time.AfterFunc(keepaliveTimeout, func() { _ = c.Client.Close() })
			_, _, _ = c.SendRequest("keepalive@openssh.com", true, nil) // a failure ends Wait
			late.Stop()
		}
	}
}
