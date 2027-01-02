package sshcore

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// commandConn is the connection made by a ProxyCommand: its standard input and output.
type commandConn struct {
	io.Reader
	in     io.WriteCloser
	cmd    *exec.Cmd
	errors firstBytes
	once   sync.Once
}

// dialCommand starts the ProxyCommand of the user's ssh configuration, in a shell as OpenSSH does.
func dialCommand(t Target, e Effective) (net.Conn, error) {
	if e.proxyPassesFD {
		return nil, errors.New("ProxyUseFdpass is not supported here")
	}
	line, err := expandCommand(e.proxyCommand, map[byte]string{'h': e.HostName, 'n': t.Host, 'p': strconv.Itoa(e.Port), 'r': e.User})
	if err != nil {
		return nil, err
	}
	c := &commandConn{cmd: shellCommand(line)}
	c.cmd.Stderr = &c.errors
	c.cmd.WaitDelay = time.Second // a child may keep the error stream open
	if c.in, err = c.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if c.Reader, err = c.cmd.StdoutPipe(); err != nil {
		return nil, err
	}
	if err := c.cmd.Start(); err != nil {
		return nil, fmt.Errorf("cannot start the ProxyCommand: %w", err)
	}
	return c, nil
}

var plainValue = regexp.MustCompile(`^[\p{L}\p{N}._:@+][\p{L}\p{N}._:@+-]*$`)

// expandCommand replaces %h, %n, %p and %r. The values end up in a shell line, and a host may come from an
// imported file: anything that a shell or the command could read differently is refused.
func expandCommand(command string, values map[byte]string) (string, error) {
	var out strings.Builder
	for i := 0; i < len(command); i++ {
		if command[i] != '%' {
			out.WriteByte(command[i])
			continue
		}
		i++
		if i < len(command) && command[i] == '%' {
			out.WriteByte('%')
			continue
		}
		if i == len(command) || values[command[i]] == "" {
			return "", errors.New("the ProxyCommand may only use %h, %n, %p, %r and %%")
		}
		value := values[command[i]]
		if !plainValue.MatchString(value) {
			return "", fmt.Errorf("%q cannot be passed to the ProxyCommand", value)
		}
		out.WriteString(value)
	}
	return out.String(), nil
}

func (c *commandConn) Write(p []byte) (int, error) { return c.in.Write(p) }

// Close ends the command and what it started.
func (c *commandConn) Close() error {
	c.once.Do(func() {
		_ = c.in.Close()
		_ = procutil.KillTree(c.cmd) // an error means that it was already over
		_ = c.cmd.Wait()             // killed: its exit status says nothing
	})
	return nil
}

// explain adds what the command printed; call it after Close.
func (c *commandConn) explain(err error) error {
	if said := strings.TrimSpace(c.errors.String()); said != "" {
		return fmt.Errorf("%w\nProxyCommand: %s", err, said)
	}
	return err
}

func (c *commandConn) LocalAddr() net.Addr              { return &net.TCPAddr{IP: net.IPv4zero} }
func (c *commandConn) RemoteAddr() net.Addr             { return &net.TCPAddr{IP: net.IPv4zero} }
func (c *commandConn) SetDeadline(time.Time) error      { return errors.ErrUnsupported }
func (c *commandConn) SetReadDeadline(time.Time) error  { return errors.ErrUnsupported }
func (c *commandConn) SetWriteDeadline(time.Time) error { return errors.ErrUnsupported }

// firstBytes keeps the beginning of a stream that may never end.
type firstBytes struct{ bytes.Buffer }

func (b *firstBytes) Write(p []byte) (int, error) {
	b.Buffer.Write(p[:min(len(p), max(0, 2048-b.Len()))])
	return len(p), nil
}
