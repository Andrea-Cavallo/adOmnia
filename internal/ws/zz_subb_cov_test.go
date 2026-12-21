package ws

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

func subbSelfSignedPEM(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "adOmnia test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

type subbErrBody struct{}

func (subbErrBody) Read([]byte) (int, error) { return 0, errors.New("read failed") }
func (subbErrBody) Close() error             { return nil }

func TestSubbRejectionBodyEdgeCases(t *testing.T) {
	if got := rejectionBody(&http.Response{}); got != "" {
		t.Fatalf("nil body = %q", got)
	}
	if got := rejectionBody(&http.Response{Body: http.NoBody}); got != "" {
		t.Fatalf("empty body = %q", got)
	}
	if got := rejectionBody(&http.Response{Body: subbErrBody{}}); got != "" {
		t.Fatalf("read error body = %q", got)
	}
	body := io.NopCloser(strings.NewReader("  nope  \n"))
	if got := rejectionBody(&http.Response{Body: body}); got != ": nope" {
		t.Fatalf("normal body = %q", got)
	}
}

func TestSubbDialerErrorAndSubprotocols(t *testing.T) {
	badCA := filepath.Join(t.TempDir(), "ca.pem")
	pemData := subbSelfSignedPEM(t)
	if err := os.WriteFile(badCA, pemData, 0o600); err != nil {
		t.Fatal(err)
	}
	useNetworkSettings(t, netpolicy.Settings{CABundlePath: badCA})
	// Corrupt the file after validation so Apply fails reading the bundle.
	if err := os.WriteFile(badCA, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := wsDialer(nil); err == nil || !strings.Contains(err.Error(), "network settings") {
		t.Fatalf("wsDialer with bad CA = %v", err)
	}
	useNetworkSettings(t, netpolicy.Settings{})
	dialer, err := wsDialer([]string{"chat", "superchat"})
	if err != nil {
		t.Fatal(err)
	}
	if len(dialer.Subprotocols) != 2 || dialer.Subprotocols[0] != "chat" {
		t.Fatalf("subprotocols = %v", dialer.Subprotocols)
	}
}
