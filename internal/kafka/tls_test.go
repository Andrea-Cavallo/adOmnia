package kafka

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writePEM(t *testing.T, dir string) (certFile, keyFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "adomnia-test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certFile, keyFile = filepath.Join(dir, "client.pem"), filepath.Join(dir, "client.key")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}

func TestTLSFilesLoadCAAndClientPair(t *testing.T) {
	certFile, keyFile := writePEM(t, t.TempDir())
	config, err := TLSFiles{CAFile: certFile, CertFile: certFile, KeyFile: keyFile}.tlsConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.RootCAs == nil || len(config.Certificates) != 1 {
		t.Fatalf("CA or client certificate missing: %+v", config)
	}
	if config, err := (TLSFiles{}).tlsConfig(); config != nil || err != nil {
		t.Fatalf("no files must keep the system roots, got %v, %v", config, err)
	}
}

func TestTLSFilesErrorsReachTheConnection(t *testing.T) {
	certFile, _ := writePEM(t, t.TempDir())
	if _, err := (TLSFiles{CertFile: certFile}).tlsConfig(); err == nil || !strings.Contains(err.Error(), "both") {
		t.Fatalf("a certificate without key must fail clearly, got %v", err)
	}
	_, _, err := TestConnection(KafkaBrokerConfig{Brokers: []string{"127.0.0.1:1"}, TLS: true, TLSFiles: TLSFiles{CAFile: filepath.Join(t.TempDir(), "missing.pem")}})
	if err == nil || !strings.Contains(err.Error(), "read CA file") {
		t.Fatalf("a missing CA file must be the reported error, got %v", err)
	}
}
