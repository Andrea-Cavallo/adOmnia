package database

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"os"
	"strings"

	"github.com/go-sql-driver/mysql"
)

// hasTLSFiles reports whether the connection names a CA bundle or a client certificate.
func (c dbConnectionRequest) hasTLSFiles() bool {
	return strings.TrimSpace(c.TLSCAFile) != "" || strings.TrimSpace(c.TLSCertFile) != ""
}

// clientTLS builds the TLS configuration of a connection: the CA bundle
// verifies the server, the client certificate and key authenticate adOmnia
// (mutual TLS). "require" keeps encryption without checking the server.
func (c dbConnectionRequest) clientTLS(serverName string) (*tls.Config, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: serverName}
	if c.tlsServerName != "" {
		cfg.ServerName = c.tlsServerName
	}
	if c.SSLMode == "require" {
		cfg.InsecureSkipVerify = true // #nosec G402 -- explicit "require" SSL mode chosen by the user; verify-ca/verify-full check the certificate NOSONAR
	}
	if ca := strings.TrimSpace(c.TLSCAFile); ca != "" {
		pem, err := os.ReadFile(ca)
		if err != nil {
			return nil, errors.New("TLS: cannot read the CA file " + ca)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("TLS: the CA file has no PEM certificate")
		}
		cfg.RootCAs = pool
	}
	certFile, keyFile := strings.TrimSpace(c.TLSCertFile), strings.TrimSpace(c.TLSKeyFile)
	if certFile != "" {
		if keyFile == "" {
			keyFile = certFile // a PEM file holding certificate and key
		}
		pair, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, errors.New("TLS: cannot load the client certificate and key (PEM, unencrypted key)")
		}
		cfg.Certificates = []tls.Certificate{pair}
	}
	return cfg, nil
}

// registerMySQLTLS registers the connection's TLS configuration with the MySQL
// driver under a name unique to the connection and returns that name.
func registerMySQLTLS(c dbConnectionRequest) (string, error) {
	cfg, err := c.clientTLS(c.Host)
	if err != nil {
		return "", err
	}
	name := "adomnia-" + c.ID
	if c.ID == "" {
		name = "adomnia-oneoff"
	}
	if err := mysql.RegisterTLSConfig(name, cfg); err != nil {
		return "", err
	}
	return name, nil
}
