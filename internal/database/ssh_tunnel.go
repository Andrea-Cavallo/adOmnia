package database

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// sshTunnelConfig reaches a database through an SSH server. Host may be an
// alias of ~/.ssh/config: HostName, User, Port and IdentityFile come from there
// unless the connection sets them. Password and Passphrase are sealed like the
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
	client *ssh.Client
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
	clientCfg, addr, err := sshClientConfig(c.SSH)
	if err != nil {
		return c, nil, err
	}
	clientCfg.Timeout = c.connectTimeout()
	dialer := net.Dialer{Timeout: clientCfg.Timeout}
	raw, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return c, nil, serverError("SSH tunnel: cannot reach " + addr)
	}
	conn, chans, reqs, err := ssh.NewClientConn(raw, addr, clientCfg)
	if err != nil {
		_ = raw.Close()
		var keyErr *knownhosts.KeyError
		if errors.As(err, &keyErr) || strings.Contains(err.Error(), "host key") {
			return c, nil, serverError("SSH tunnel: " + err.Error())
		}
		return c, nil, serverError("SSH tunnel: authentication failed for " + clientCfg.User + "@" + addr)
	}
	t := &sshTunnel{client: ssh.NewClient(conn, chans, reqs)}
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
	for {
		local, err := t.ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer local.Close()
			remote, err := t.client.Dial("tcp", target)
			if err != nil {
				return
			}
			defer remote.Close()
			done := make(chan struct{}, 2)
			go func() { _, _ = io.Copy(remote, local); done <- struct{}{} }()
			go func() { _, _ = io.Copy(local, remote); done <- struct{}{} }()
			<-done
		}()
	}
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

func sshClientConfig(s sshTunnelConfig) (*ssh.ClientConfig, string, error) {
	home, _ := os.UserHomeDir()
	entry := sshConfigFor(filepath.Join(home, ".ssh", "config"), strings.TrimSpace(s.Host))
	host := firstNonEmpty(entry["hostname"], strings.TrimSpace(s.Host))
	if host == "" {
		return nil, "", errors.New("SSH tunnel: SSH host is required")
	}
	user := firstNonEmpty(strings.TrimSpace(s.User), entry["user"])
	if user == "" {
		return nil, "", errors.New("SSH tunnel: SSH user is required")
	}
	port := s.Port
	if port == 0 {
		port, _ = strconv.Atoi(entry["port"])
	}
	if port == 0 {
		port = 22
	}
	var auth []ssh.AuthMethod
	keyFiles := []string{s.KeyFile, entry["identityfile"]}
	if s.KeyFile == "" && entry["identityfile"] == "" && s.Password == "" {
		keyFiles = []string{"~/.ssh/id_ed25519", "~/.ssh/id_ecdsa", "~/.ssh/id_rsa"}
	}
	for _, file := range keyFiles {
		if strings.TrimSpace(file) == "" {
			continue
		}
		signer, err := loadSSHKey(expandHome(file, home), s.Passphrase)
		if errors.Is(err, os.ErrNotExist) && s.KeyFile == "" {
			continue // default key paths are optional
		}
		if err != nil {
			return nil, "", err
		}
		auth = append(auth, ssh.PublicKeys(signer))
		break
	}
	if s.Password != "" {
		auth = append(auth, ssh.Password(s.Password))
	}
	if len(auth) == 0 {
		return nil, "", errors.New("SSH tunnel: set a password or a private key")
	}
	callback, err := hostKeyCallback(s.HostKey, home)
	if err != nil {
		return nil, "", err
	}
	return &ssh.ClientConfig{User: user, Auth: auth, HostKeyCallback: callback}, net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func loadSSHKey(file, passphrase string) (ssh.Signer, error) {
	pem, err := os.ReadFile(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("SSH tunnel: private key %s not found: %w", file, os.ErrNotExist)
		}
		return nil, fmt.Errorf("SSH tunnel: cannot read private key %s", file)
	}
	if passphrase != "" {
		signer, err := ssh.ParsePrivateKeyWithPassphrase(pem, []byte(passphrase))
		if err != nil {
			return nil, errors.New("SSH tunnel: wrong passphrase or unsupported private key")
		}
		return signer, nil
	}
	signer, err := ssh.ParsePrivateKey(pem)
	if _, ok := errors.AsType[*ssh.PassphraseMissingError](err); ok {
		return nil, errors.New("SSH tunnel: the private key is encrypted, enter its passphrase")
	}
	if err != nil {
		return nil, errors.New("SSH tunnel: unsupported private key")
	}
	return signer, nil
}

// hostKeyCallback never accepts an unknown server: the key must be in
// ~/.ssh/known_hosts or match the pinned fingerprint.
func hostKeyCallback(pinned, home string) (ssh.HostKeyCallback, error) {
	pinned = strings.TrimSpace(pinned)
	known, knownErr := knownhosts.New(filepath.Join(home, ".ssh", "known_hosts"))
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fingerprint := ssh.FingerprintSHA256(key)
		if pinned != "" {
			if fingerprint == pinned {
				return nil
			}
			return fmt.Errorf("host key %s does not match the pinned %s", fingerprint, pinned)
		}
		if knownErr == nil && known(hostname, remote, key) == nil {
			return nil
		}
		return fmt.Errorf("unknown host key %s: add the server to ~/.ssh/known_hosts or paste this fingerprint in Host key", fingerprint)
	}, nil
}

// sshConfigFor reads the first value of each option that applies to alias in
// an OpenSSH config file (Host patterns with * and ?, first match wins).
func sshConfigFor(file, alias string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(file)
	if err != nil || alias == "" {
		return out
	}
	defer f.Close()
	matched := false
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, _ := strings.Cut(strings.Replace(line, "=", " ", 1), " ")
		key, value = strings.ToLower(key), strings.Trim(strings.TrimSpace(value), `"`)
		switch key {
		case "host":
			matched = false
			for pattern := range strings.FieldsSeq(value) {
				if ok, _ := path.Match(pattern, alias); ok && !strings.HasPrefix(pattern, "!") {
					matched = true
				}
			}
		case "match":
			matched = false
		default:
			if _, seen := out[key]; matched && !seen {
				out[key] = value
			}
		}
	}
	return out
}

func expandHome(file, home string) string {
	if file == "~" || strings.HasPrefix(file, "~/") || strings.HasPrefix(file, `~\`) {
		return filepath.Join(home, file[min(2, len(file)):])
	}
	return file
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
