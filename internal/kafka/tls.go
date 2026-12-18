package kafka

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/IBM/sarama"
)

// TLSFiles are PEM files on this machine: the cluster CA and, for mTLS, the client certificate and key.
type TLSFiles struct {
	CAFile             string `json:"caFile,omitempty"`
	CertFile           string `json:"certFile,omitempty"`
	KeyFile            string `json:"keyFile,omitempty"`
	InsecureSkipVerify bool   `json:"insecureSkipVerify,omitempty"`
}

// tlsConfig builds the client TLS config from the PEM files; nil, nil when none is set (system roots).
func (f TLSFiles) tlsConfig() (*tls.Config, error) {
	if f.CAFile == "" && f.CertFile == "" && f.KeyFile == "" && !f.InsecureSkipVerify {
		return nil, nil
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: f.InsecureSkipVerify} // #nosec G402 -- opt-in per connection, for local test clusters
	if f.CAFile != "" {
		pem, err := os.ReadFile(f.CAFile) // #nosec G304 -- a CA file the user picked for this connection
		if err != nil {
			return nil, fmt.Errorf("read CA file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("CA file %s contains no PEM certificate", f.CAFile)
		}
		config.RootCAs = pool
	}
	if (f.CertFile == "") != (f.KeyFile == "") {
		return nil, errors.New("mTLS needs both the client certificate and the key file")
	}
	if f.CertFile != "" {
		pair, err := tls.LoadX509KeyPair(f.CertFile, f.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("load client certificate: %w", err)
		}
		config.Certificates = []tls.Certificate{pair}
	}
	return config, nil
}

// failingDialer makes every broker connection fail with the TLS file error, so each handler reports
// "connect failed: <why>" without its own check.
type failingDialer struct{ err error }

func (d failingDialer) Dial(string, string) (net.Conn, error) { return nil, d.err }

// TestConnection opens a client and reports the brokers and topics it sees.
func TestConnection(cfg KafkaBrokerConfig) (brokers int, topics []string, err error) {
	client, err := sarama.NewClient(cfg.Brokers, newSaramaConfig(cfg))
	if err != nil {
		return 0, nil, err
	}
	defer client.Close()
	all, err := client.Topics()
	if err != nil {
		return 0, nil, err
	}
	visible := make([]string, 0, len(all))
	for _, topic := range all {
		if !strings.HasPrefix(topic, "__") {
			visible = append(visible, topic)
		}
	}
	return len(client.Brokers()), visible, nil
}
