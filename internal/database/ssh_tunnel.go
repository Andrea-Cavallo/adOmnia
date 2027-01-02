package database

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/sshcore"
)

// sshTunnelConfig reaches a database through an SSH server. Host may be an
// alias of ~/.ssh/config: what the connection does not set comes from there. Password and Passphrase are sealed like the
// database password.
type sshTunnelConfig struct {
	Enabled    bool   `json:"enabled,omitempty"`
	Host       string `json:"host,omitempty"`
	Port       int    `json:"port,omitempty"`
	User       string `json:"user,omitempty"`
	Password   string `json:"password,omitempty"`
	KeyFile    string `json:"keyFile,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
	// HostKey pins the server key (SHA256:… fingerprint) when it is not in known_hosts.
	HostKey string `json:"hostKey,omitempty"`
}

var defaultDBPorts = map[string]int{
	"postgres": 5432, "mysql": 3306, "sqlserver": 1433, "oracle": 1521, "mongodb": 27017,
	"redis": 6379, "elasticsearch": 9200, "cassandra": 9042,
}

type sshTunnel struct {
	client *sshcore.Client
	ln     net.Listener
	wg     sync.WaitGroup
}

func (t *sshTunnel) close() {
	if t == nil {
		return
	}
	_ = t.ln.Close()
	_ = t.client.Close()
	t.wg.Wait()
}

// openTunnel starts a local forward to the database host and returns the
// configuration rewritten to 127.0.0.1:<local port>. Nothing happens when the
// tunnel is off.
func openTunnel(ctx context.Context, c dbConnectionRequest) (dbConnectionRequest, *sshTunnel, error) {
	if !c.SSH.Enabled {
		return c, nil, nil
	}
	eng, err := engineFor(c.Driver)
	if err != nil {
		return c, nil, err
	}
	switch {
	case eng.ID == "sqlite":
		return c, nil, errors.New("SSH tunnel: SQLite files are local")
	case eng.ID == "duckdb":
		return c, nil, errors.New("SSH tunnel: DuckDB files are local")
	case strings.TrimSpace(c.DSN) != "":
		return c, nil, errors.New("SSH tunnel: use host and port instead of a connection string")
	case c.SRV:
		return c, nil, errors.New("SSH tunnel: mongodb+srv cannot be tunnelled, use a host and port")
	case strings.Contains(c.Host, ","):
		return c, nil, errors.New("SSH tunnel: give one contact point; the tunnel reaches a single node")
	}
	host, port := hostPort(c.Host, c.Port, defaultDBPorts[eng.ID])
	client, err := sshcore.Dial(ctx, sshcore.Target{
		Host: strings.TrimSpace(c.SSH.Host), Port: c.SSH.Port, User: strings.TrimSpace(c.SSH.User),
		IdentityFile: strings.TrimSpace(c.SSH.KeyFile), Password: c.SSH.Password, Passphrase: c.SSH.Passphrase, HostKey: c.SSH.HostKey,
	}, c.connectTimeout(), nil)
	if err != nil {
		return c, nil, serverError("SSH tunnel: " + err.Error())
	}
	t := &sshTunnel{client: client}
	t.ln, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = t.client.Close()
		return c, nil, err
	}
	target := net.JoinHostPort(host, strconv.Itoa(port))
	t.wg.Go(func() { t.serve(target) })
	if c.tlsServerName == "" {
		c.tlsServerName = host
	}
	c.Host = "127.0.0.1"
	c.Port = t.ln.Addr().(*net.TCPAddr).Port
	return c, t, nil
}

func (t *sshTunnel) serve(target string) {
	sshcore.Forward(t.ln, func(net.Conn) (net.Conn, error) { return t.client.Dial("tcp", target) }, &sshcore.Traffic{})
}

// hostPort splits "host:port" in the host field and falls back to the default port.
func hostPort(host string, port, fallback int) (string, int) {
	host = strings.TrimSpace(host)
	for _, scheme := range []string{"https://", "http://"} {
		host = strings.TrimPrefix(host, scheme)
	}
	host = strings.TrimSuffix(host, "/")
	if h, p, err := net.SplitHostPort(host); err == nil {
		if n, err := strconv.Atoi(p); err == nil && port == 0 {
			port = n
		}
		host = h
	}
	if port == 0 {
		port = fallback
	}
	return host, port
}
