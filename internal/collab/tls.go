package collab

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"time"
)

// newSessionCert crea un certificato self-signed valido solo per questa sessione.
// Il guest non si fida di una CA: confronta il fingerprint ricevuto nell'invito.
func newSessionCert() (tls.Certificate, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", fmt.Errorf("generate key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		return tls.Certificate{}, "", fmt.Errorf("serial: %w", err)
	}
	template := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "adOmnia collaboration session"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(7 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, "", fmt.Errorf("create certificate: %w", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, fingerprint(der), nil
}

func fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

func encodeSessionCert(cert tls.Certificate) (string, string, error) {
	if len(cert.Certificate) == 0 {
		return "", "", errors.New("certificato di sessione mancante")
	}
	key, ok := cert.PrivateKey.(*ecdsa.PrivateKey)
	if !ok {
		return "", "", errors.New("chiave di sessione non valida")
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", "", fmt.Errorf("serializza chiave di sessione: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
	return string(certPEM), string(keyPEM), nil
}

func decodeSessionCert(certPEM, keyPEM, expectedFingerprint string) (tls.Certificate, error) {
	cert, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil || len(cert.Certificate) == 0 {
		return tls.Certificate{}, errors.New("certificato recovery non valido")
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil || time.Now().After(leaf.NotAfter) {
		return tls.Certificate{}, errors.New("certificato recovery scaduto o non valido")
	}
	if subtle.ConstantTimeCompare([]byte(fingerprint(leaf.Raw)), []byte(expectedFingerprint)) != 1 {
		return tls.Certificate{}, errors.New("fingerprint del certificato recovery non corrisponde")
	}
	cert.Leaf = leaf
	return cert, nil
}

// pinnedTLS accetta solo il certificato con il fingerprint atteso.
func pinnedTLS(expected string) *tls.Config {
	return &tls.Config{ // NOSONAR -- go:S4830: certificate validation is the SHA-256 pinning in VerifyConnection below (collab hosts are self-signed, every connection incl. resumed ones is pinned by the invite fingerprint)
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // #nosec G402 -- the verification is the SHA-256 pinning in VerifyConnection below, not the CA chain (collab sessions are pinned by the invite fingerprint) NOSONAR
		// VerifyConnection (e non VerifyPeerCertificate) gira anche sulle sessioni riprese.
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("host senza certificato")
			}
			if subtle.ConstantTimeCompare([]byte(fingerprint(cs.PeerCertificates[0].Raw)), []byte(expected)) != 1 {
				return errors.New("fingerprint del certificato dell'host non corrisponde all'invito")
			}
			return nil
		},
	}
}

var randRead = rand.Read

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := randRead(b); err != nil {
		return "", fmt.Errorf("collab: crypto/rand non disponibile: %w", err)
	}
	return hex.EncodeToString(b), nil
}
