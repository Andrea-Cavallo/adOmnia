package pdfsign

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"strings"
	"testing"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func TestInspectCertificateCov(t *testing.T) {
	key, cert, der := testKeyAndCert(t)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	req, _ := json.Marshal(Request{CertificatePEM: string(certPEM), PrivateKeyPEM: string(keyPEM)})
	out, err := InspectCertificate(string(req))
	if err != nil {
		t.Fatal(err)
	}
	var info certificateInfo
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		t.Fatal(err)
	}
	if info.Subject != cert.Subject.String() || info.SerialNumber != cert.SerialNumber.String() || !info.HasPrivateKey || info.ChainLength != 1 {
		t.Fatalf("info = %+v", info)
	}
	if _, err := InspectCertificate(`{bad`); err == nil || !strings.Contains(err.Error(), "invalid inspect request") {
		t.Fatal("invalid json must fail")
	}
	if _, err := InspectCertificate(`{"certificatePem":""}`); err == nil {
		t.Fatal("missing certificate must fail")
	}
	// Keystore credential path.
	pfx, err := pkcs12.Modern.Encode(key, cert, nil, "changeit")
	if err != nil {
		t.Fatal(err)
	}
	ksReq, _ := json.Marshal(Request{CredentialSource: "keystore", KeystoreType: "p12", KeystoreBase64: base64.StdEncoding.EncodeToString(pfx), KeystorePassword: "changeit"})
	if _, err := InspectCertificate(string(ksReq)); err != nil {
		t.Fatalf("keystore inspect: %v", err)
	}
	// Certificate without a private key is rejected by the PEM resolver.
	req, _ = json.Marshal(Request{CertificatePEM: string(certPEM)})
	if _, err := InspectCertificate(string(req)); err == nil || !strings.Contains(err.Error(), "private key PEM block not found") {
		t.Fatalf("cert-only inspect error = %v", err)
	}
}

func TestParsePrivateKeyPEMCovVariants(t *testing.T) {
	if _, err := parsePrivateKeyPEM("not pem"); err == nil || !strings.Contains(err.Error(), "block not found") {
		t.Fatalf("missing block: %v", err)
	}
	encrypted := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Headers: map[string]string{"DEK-Info": "AES-128-CBC"}, Bytes: []byte("x")})
	if _, err := parsePrivateKeyPEM(string(encrypted)); err == nil || !strings.Contains(err.Error(), "encrypted private keys") {
		t.Fatalf("encrypted: %v", err)
	}
	if _, err := parsePrivateKeyPEM(string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("bad")}))); err == nil || !strings.Contains(err.Error(), "PKCS#8") {
		t.Fatalf("bad pkcs8: %v", err)
	}
	if _, err := parsePrivateKeyPEM(string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: []byte("bad")}))); err == nil || !strings.Contains(err.Error(), "RSA") {
		t.Fatalf("bad rsa: %v", err)
	}
	if _, err := parsePrivateKeyPEM(string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: []byte("bad")}))); err == nil || !strings.Contains(err.Error(), "EC") {
		t.Fatalf("bad ec: %v", err)
	}
	if _, err := parsePrivateKeyPEM(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("x")}))); err == nil || !strings.Contains(err.Error(), "unsupported private key PEM type") {
		t.Fatalf("unsupported type: %v", err)
	}

	// PKCS#1 RSA key.
	rsaKey, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	rsaPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(rsaKey)})
	if signer, err := parsePrivateKeyPEM(string(rsaPEM)); err != nil || signer == nil {
		t.Fatalf("rsa key: %v", err)
	}
	// EC key.
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ecDER, _ := x509.MarshalECPrivateKey(ecKey)
	if signer, err := parsePrivateKeyPEM(string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: ecDER}))); err != nil || signer == nil {
		t.Fatalf("ec key: %v", err)
	}
	// Ed25519 PKCS#8 key.
	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	edDER, _ := x509.MarshalPKCS8PrivateKey(edKey)
	if signer, err := parsePrivateKeyPEM(string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: edDER}))); err != nil || signer == nil {
		t.Fatalf("ed25519 key: %v", err)
	}
}

func TestCryptoSignerCovUnknownType(t *testing.T) {
	if _, err := cryptoSigner("string"); err == nil || !strings.Contains(err.Error(), "crypto.Signer") {
		t.Fatalf("unknown signer: %v", err)
	}
}

func TestParseCertificatePEMCovSkipsOtherBlocks(t *testing.T) {
	_, _, der := testKeyAndCert(t)
	combined := append(
		pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: []byte("x")}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...,
	)
	if cert, err := parseCertificatePEM(string(combined)); err != nil || cert == nil {
		t.Fatalf("skip non-certificate block: %v", err)
	}
	badCert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("bad")})
	if _, err := parseCertificatePEM(string(badCert)); err == nil || !strings.Contains(err.Error(), "parse certificate") {
		t.Fatalf("bad cert: %v", err)
	}
}

func TestKeystoreAndSignErrorPathsCov(t *testing.T) {
	if _, err := decodeKeystoreBytes("   "); err == nil || !strings.Contains(err.Error(), "keystore is empty") {
		t.Fatalf("empty keystore: %v", err)
	}
	if _, err := decodeKeystoreBytes("!!!"); err == nil || !strings.Contains(err.Error(), "invalid keystore base64") {
		t.Fatalf("bad base64: %v", err)
	}
	validB64 := base64.StdEncoding.EncodeToString([]byte("garbage"))
	if _, err := resolveKeystoreCredential(Request{KeystoreBase64: validB64}); err == nil || !strings.Contains(err.Error(), "keystore type is required") {
		t.Fatalf("missing type: %v", err)
	}
	if _, err := resolveKeystoreCredential(Request{KeystoreBase64: validB64, KeystoreType: "p12"}); err == nil || !strings.Contains(err.Error(), "read PKCS#12") {
		t.Fatalf("bad p12: %v", err)
	}
	if _, err := resolveKeystoreCredential(Request{KeystoreBase64: validB64, KeystoreType: "jks"}); err == nil || !strings.Contains(err.Error(), "read JKS") {
		t.Fatalf("bad jks: %v", err)
	}
	if _, err := Sign(`{bad`); err == nil || !strings.Contains(err.Error(), "invalid signing request") {
		t.Fatalf("bad sign json: %v", err)
	}
	if _, err := Sign(`{"pdfBase64":"!!!"}`); err == nil || !strings.Contains(err.Error(), "invalid PDF base64") {
		t.Fatalf("bad pdf base64: %v", err)
	}
	if _, err := Verify("!!!"); err == nil || !strings.Contains(err.Error(), "invalid PDF base64") {
		t.Fatalf("bad verify base64: %v", err)
	}
	// Valid base64 that is not a PDF.
	notPDF := base64.StdEncoding.EncodeToString([]byte("not a pdf"))
	if _, err := Verify(notPDF); err == nil || !strings.Contains(err.Error(), "verify PDF") {
		t.Fatalf("verify non-pdf: %v", err)
	}
	// Valid base64 request but invalid PDF for Sign.
	key, _, der := testKeyAndCert(t)
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
	req := Request{
		PdfBase64:      base64.StdEncoding.EncodeToString([]byte("not a pdf")),
		CertificatePEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		PrivateKeyPEM:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})),
	}
	raw, _ := json.Marshal(req)
	if _, err := Sign(string(raw)); err == nil || !strings.Contains(err.Error(), "read PDF for signing") {
		t.Fatalf("sign non-pdf: %v", err)
	}
	// Unknown credential source via Sign.
	raw, _ = json.Marshal(Request{PdfBase64: base64.StdEncoding.EncodeToString(minimalPDF()), CredentialSource: "martian"})
	if _, err := Sign(string(raw)); err == nil || !strings.Contains(err.Error(), "unsupported credential source") {
		t.Fatalf("sign bad source: %v", err)
	}
	// Invalid visible appearance base64 and default dimensions.
	if _, err := signatureAppearance(Request{AppearanceBase64: "!!!"}); err == nil || !strings.Contains(err.Error(), "invalid signature appearance image") {
		t.Fatalf("bad appearance: %v", err)
	}
	if app, err := signatureAppearance(Request{}); err != nil || app == nil {
		t.Fatalf("default appearance: %v", err)
	}
}
