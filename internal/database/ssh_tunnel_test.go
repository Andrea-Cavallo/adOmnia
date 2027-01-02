package database

import (
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/sshcore/sshtest"
	"golang.org/x/crypto/ssh"
)

func TestTunnelCarriesTraffic(t *testing.T) {
	server := sshtest.Start(t, nil)
	database, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	go func() {
		for {
			conn, err := database.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(conn, "ready")
			_ = conn.Close()
		}
	}()
	cfg, tunnel, err := openTunnel(t.Context(), dbConnectionRequest{Driver: "postgres", Host: "127.0.0.1", Port: database.Addr().(*net.TCPAddr).Port,
		SSH: sshTunnelConfig{Enabled: true, Host: "127.0.0.1", Port: server.Port(), User: "dev", Password: "secret", HostKey: ssh.FingerprintSHA256(server.ECDSA.PublicKey())}})
	if err != nil {
		t.Fatal(err)
	}
	defer tunnel.close()
	conn, err := net.Dial("tcp", net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(conn); err != nil || string(got) != "ready" {
		t.Fatalf("through the tunnel: %q, %v", got, err)
	}
}

// A server that accepts the connection and says nothing must not block the database panel.
func TestTunnelToSilentServerEnds(t *testing.T) {
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	started := time.Now()
	_, _, err = openTunnel(t.Context(), dbConnectionRequest{Driver: "postgres", Host: "db", ConnectTimeoutMS: 1000,
		SSH: sshTunnelConfig{Enabled: true, Host: "127.0.0.1", Port: silent.Addr().(*net.TCPAddr).Port, User: "dev", Password: "x"}})
	if err == nil || !strings.Contains(err.Error(), "did not answer") || time.Since(started) > 10*time.Second {
		t.Fatalf("after %s: %v", time.Since(started), err)
	}
}
