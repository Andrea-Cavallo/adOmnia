package psd2

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func extraCertAndKey(t *testing.T) (*rsa.PrivateKey, *x509.Certificate, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(99),
		Subject:      pkix.Name{CommonName: "extra"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return key, cert, der
}

func TestExtraCertificateLoadAndInspect(t *testing.T) {
	mgr := FileCertificateManager{}
	if _, err := mgr.Load("  ", ""); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("empty path err = %v", err)
	}
	if _, err := mgr.Load(filepath.Join(t.TempDir(), "missing.pem"), ""); err == nil || !strings.Contains(err.Error(), "read certificate file") {
		t.Fatalf("missing err = %v", err)
	}
	if _, err := mgr.Inspect(filepath.Join(t.TempDir(), "missing.pem"), ""); err == nil || !strings.Contains(err.Error(), "read certificate file") {
		t.Fatalf("inspect missing err = %v", err)
	}

	key, cert, der := extraCertAndKey(t)
	_ = cert

	// Valid PEM with PKCS#8 private key and certificate
	dir := t.TempDir()
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pemPath := filepath.Join(dir, "key.pem")
	pemData := append(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})...,
	)
	if err := os.WriteFile(pemPath, pemData, 0o600); err != nil {
		t.Fatal(err)
	}
	cred, err := mgr.Load(pemPath, "")
	if err != nil {
		t.Fatal(err)
	}
	if cred.Certificate == nil || cred.Signer == nil {
		t.Fatalf("credential incomplete: %+v", cred)
	}
	info, err := mgr.Inspect(pemPath, "")
	if err != nil || !info.HasPrivateKey || !info.ValidNow {
		t.Fatalf("info = %+v err=%v", info, err)
	}
	if info.SerialNumber != "99" {
		t.Fatalf("serial = %q", info.SerialNumber)
	}

	// PKCS#1 private key
	pkcs1 := x509.MarshalPKCS1PrivateKey(key)
	pem1Path := filepath.Join(dir, "pkcs1.pem")
	if err := os.WriteFile(pem1Path, append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: pkcs1})...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Load(pem1Path, ""); err != nil {
		t.Fatalf("pkcs1 load err = %v", err)
	}

	// Mismatched key: another key with this cert
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	otherPKCS8, _ := x509.MarshalPKCS8PrivateKey(other)
	mismatchPath := filepath.Join(dir, "mismatch.pem")
	_ = os.WriteFile(mismatchPath, append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: otherPKCS8})...), 0o600)
	if _, err := mgr.Load(mismatchPath, ""); err == nil || !strings.Contains(err.Error(), "do not match") {
		t.Fatalf("mismatch err = %v", err)
	}

	// Missing cert
	noCert := filepath.Join(dir, "nocert.pem")
	_ = os.WriteFile(noCert, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}), 0o600)
	if _, err := mgr.Load(noCert, ""); err == nil || !strings.Contains(err.Error(), "certificate not found") {
		t.Fatalf("nocert err = %v", err)
	}
	// Missing key
	noKey := filepath.Join(dir, "nokey.pem")
	_ = os.WriteFile(noKey, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	if _, err := mgr.Load(noKey, ""); err == nil || !strings.Contains(err.Error(), "private key not found") {
		t.Fatalf("nokey err = %v", err)
	}
	// Inspect cert-only PEM works (fallback path)
	if info, err := mgr.Inspect(noKey, ""); err != nil || info.HasPrivateKey {
		t.Fatalf("inspect cert-only = %+v err=%v", info, err)
	}
	// Invalid PEM bytes: Load and Inspect error
	invalidPath := filepath.Join(dir, "invalid.pem")
	_ = os.WriteFile(invalidPath, []byte("not pem"), 0o600)
	if _, err := mgr.Load(invalidPath, ""); err == nil {
		t.Fatal("expected load error for invalid pem")
	}
	if _, err := mgr.Inspect(invalidPath, ""); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("inspect invalid err = %v", err)
	}
	// Invalid certificate block bytes
	badCert := filepath.Join(dir, "badcert.pem")
	_ = os.WriteFile(badCert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte{1, 2, 3}}), 0o600)
	if _, err := mgr.Load(badCert, ""); err == nil || !strings.Contains(err.Error(), "parse PEM certificate") {
		t.Fatalf("bad cert err = %v", err)
	}
	// Invalid private key format
	badKeyPath := filepath.Join(dir, "badkey.pem")
	_ = os.WriteFile(badKeyPath, append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte{1, 2, 3}})...), 0o600)
	if _, err := mgr.Load(badKeyPath, ""); err == nil || !strings.Contains(err.Error(), "unsupported private key") {
		t.Fatalf("bad key err = %v", err)
	}

	// PKCS12 valid encode and wrong password
	p12raw, err := pkcs12.LegacyRC2.Encode(key, cert, []*x509.Certificate{cert}, "secret")
	if err != nil {
		t.Fatal(err)
	}

	extraCertificateLoadAndInspectPart2(t, dir, p12raw, mgr)
}

// extraCertificateLoadAndInspectPart2 continues TestExtraCertificateLoadAndInspect with the same fixtures.
func extraCertificateLoadAndInspectPart2(t *testing.T, dir string, p12raw []byte, mgr FileCertificateManager) {
	t.Helper()
	p12Path := filepath.Join(dir, "bundle.p12")
	if err := os.WriteFile(p12Path, p12raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if cred, err := mgr.Load(p12Path, "secret"); err != nil || cred.Certificate == nil {
		t.Fatalf("p12 load err = %v cred=%+v", err, cred)
	}
	if _, err := mgr.Load(p12Path, "wrong"); err == nil || !strings.Contains(err.Error(), "PKCS#12") {
		t.Fatalf("p12 wrong password err = %v", err)
	}
	if _, err := mgr.Inspect(p12Path, "wrong"); err == nil {
		t.Fatal("inspect p12 wrong password should error")
	}
	// PFX extension uppercase
	pfxPath := filepath.Join(dir, "UPPER.PFX")
	if err := os.WriteFile(pfxPath, p12raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Load(pfxPath, "secret"); err != nil {
		t.Fatalf("pfx load err = %v", err)
	}
	// loadPKCS12 corrupt
	if _, err := loadPKCS12([]byte("garbage"), ""); err == nil {
		t.Fatal("expected corrupt pkcs12 error")
	}
}

func TestExtraEncryptedPEMKey(t *testing.T) {
	key, _, der := extraCertAndKey(t)
	// legacy encrypted PEM via x509.EncryptPEMBlock
	block, err := x509.EncryptPEMBlock(rand.Reader, "RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key), []byte("pass"), x509.PEMCipherAES256) //nolint:staticcheck // legacy encrypted PEM keys must stay importable; the stdlib has no replacement
	if err != nil {
		t.Skipf("legacy PEM encryption unavailable: %v", err)
	}
	raw := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(block)...)
	if _, err := loadPEM(raw, ""); err == nil || !strings.Contains(err.Error(), "password is required") {
		t.Fatalf("no password err = %v", err)
	}
	if _, err := loadPEM(raw, "wrong"); err == nil || !strings.Contains(err.Error(), "decrypt") {
		t.Fatalf("wrong password err = %v", err)
	}
	if cred, err := loadPEM(raw, "pass"); err != nil || cred.Signer == nil {
		t.Fatalf("decrypt err = %v cred=%+v", err, cred)
	}
}

func TestExtraParseHelpers(t *testing.T) {
	if _, err := parseFirstPEMCertificate([]byte("nothing")); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("parseFirstPEMCertificate err = %v", err)
	}
	_, _, der := extraCertAndKey(t)
	// skips non-cert block then parses cert
	raw := append(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte{1}}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	cert, err := parseFirstPEMCertificate(raw)
	if err != nil || cert == nil {
		t.Fatalf("parseFirstPEMCertificate skip err = %v", err)
	}
	// invalid cert block
	bad := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte{9}})
	if _, err := parseFirstPEMCertificate(bad); err == nil {
		t.Fatal("expected parse error")
	}

	// parsePrivateKey: valid PKCS8, valid PKCS1, unsupported
	key, _, _ := extraCertAndKey(t)
	p8, _ := x509.MarshalPKCS8PrivateKey(key)
	if signer, err := parsePrivateKey(p8); err != nil || signer == nil {
		t.Fatalf("pkcs8 err = %v", err)
	}
	if signer, err := parsePrivateKey(x509.MarshalPKCS1PrivateKey(key)); err != nil || signer == nil {
		t.Fatalf("pkcs1 err = %v", err)
	}
	if _, err := parsePrivateKey([]byte("bad")); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("bad key err = %v", err)
	}
	// PKCS8 non-signer? x509.MarshalPKCS8PrivateKey accepts e.g. *ecdsa.PrivateKey which is signer.
	// publicKeysEqual mismatched and marshal error
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	if publicKeysEqual(&key.PublicKey, &other.PublicKey) {
		t.Fatal("expected keys to differ")
	}
	if publicKeysEqual(&key.PublicKey, struct{}{}) {
		t.Fatal("expected marshal error to compare false")
	}
	if !publicKeysEqual(&key.PublicKey, &key.PublicKey) {
		t.Fatal("same keys should compare equal")
	}
	// validatedCredential mismatch
	if _, err := validatedCredential(cert, other, nil); err == nil {
		t.Fatal("expected mismatch error")
	}
}

func TestExtraSubjectValueAndPSD2Statements(t *testing.T) {
	if got := subjectValue(nil, oidOrganizationIdentifier); got != "" {
		t.Fatalf("subjectValue empty = %q", got)
	}
	names := []pkix.AttributeTypeAndValue{{Type: asn1.ObjectIdentifier{1, 2, 3}, Value: "x"}, {Type: oidOrganizationIdentifier, Value: "PSD2-X"}}
	if got := subjectValue(names, oidOrganizationIdentifier); got != "PSD2-X" {
		t.Fatalf("subjectValue = %q", got)
	}
	// cert with no extensions
	certNoExt := &x509.Certificate{}
	roles, name, id := parsePSD2Statements(certNoExt)
	if len(roles) != 0 || name != "" || id != "" {
		t.Fatalf("no ext = %v %q %q", roles, name, id)
	}
	// cert with other extension only
	certOther := &x509.Certificate{Extensions: []pkix.Extension{{Id: asn1.ObjectIdentifier{1, 2, 3}, Value: []byte{1}}}}
	if roles, _, _ := parsePSD2Statements(certOther); len(roles) != 0 {
		t.Fatalf("other ext = %v", roles)
	}
	// malformed qcStatements extension returns empty
	certBad := &x509.Certificate{Extensions: []pkix.Extension{{Id: oidQCStatements, Value: []byte{0xff, 0x01}}}}
	if roles, _, _ := parsePSD2Statements(certBad); roles != nil {
		t.Fatalf("bad extension = %v", roles)
	}
	// statements list without PSD2 statement
	otherStmt, _ := asn1.Marshal([]qcStatement{{ID: asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 1, 3}, Info: asn1.RawValue{FullBytes: []byte{5, 0}}}})
	certOtherStmt := &x509.Certificate{Extensions: []pkix.Extension{{Id: oidQCStatements, Value: otherStmt}}}
	if roles, _, _ := parsePSD2Statements(certOtherStmt); len(roles) != 0 {
		t.Fatalf("no psd2 statement = %v", roles)
	}
	// PSD2 statement with malformed info
	badInfoStmt, _ := asn1.Marshal([]qcStatement{{ID: oidPSD2QCStatement, Info: asn1.RawValue{FullBytes: []byte{0xff}}}})
	certBadInfo := &x509.Certificate{Extensions: []pkix.Extension{{Id: oidQCStatements, Value: badInfoStmt}}}
	if roles, _, _ := parsePSD2Statements(certBadInfo); roles != nil {
		t.Fatalf("bad psd2 info = %v", roles)
	}
	// unknown role OID skipped, known role kept
	infoRaw, _ := asn1.Marshal(psd2QCType{Roles: []roleOfPSP{
		{OID: asn1.ObjectIdentifier{0, 4, 0, 19495, 1, 4}, Name: "PSP_IC"},
		{OID: asn1.ObjectIdentifier{2, 999, 1}, Name: "UNKNOWN"},
	}, NCAName: "NCA", NCAID: "ID"})
	stmtRaw, _ := asn1.Marshal([]qcStatement{{ID: oidPSD2QCStatement, Info: asn1.RawValue{FullBytes: infoRaw}}})
	certUnknown := &x509.Certificate{Extensions: []pkix.Extension{{Id: oidQCStatements, Value: stmtRaw}}}
	roles, nca, id := parsePSD2Statements(certUnknown)
	if len(roles) != 1 || roles[0] != "PSP_IC" || nca != "NCA" || id != "ID" {
		t.Fatalf("unknown role handling = %v %q %q", roles, nca, id)
	}
	// certificateInfo expired cert ValidNow false
	key, _, der := extraCertAndKey(t)
	_ = key
	_ = der
	_ = certUnknown
	_ = certBadInfo
	_ = certBad
	_ = certOther
	_ = certOtherStmt
	_ = badInfoStmt
}

func TestExtraCertificateInfoValidNow(t *testing.T) {
	key, _, _ := extraCertAndKey(t)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-2 * time.Hour), NotAfter: time.Now().Add(-time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	info := certificateInfo(Credential{Certificate: cert})
	if info.ValidNow || info.HasPrivateKey {
		t.Fatalf("expired info = %+v", info)
	}
}

func TestExtraHeadersAndJWSBranches(t *testing.T) {
	// headers: nil map, unknown op, fcs confirmation, validate missing/invalid uuid
	if _, err := (BerlinHeaderBuilder{}).Build(HeaderBuildInput{Operation: "nope", Headers: nil}); err == nil || !strings.Contains(err.Error(), "unsupported PSD2 operation") {
		t.Fatalf("unknown op err = %v", err)
	}
	res, err := (BerlinHeaderBuilder{}).Build(HeaderBuildInput{Operation: OperationFCSConfirmation, Headers: nil})
	if err != nil || len(res.Required) != 2 || len(res.Conditional) != 2 || len(res.Missing) != 1 {
		t.Fatalf("fcs build = %+v err=%v", res, err)
	}
	if err := (BerlinHeaderBuilder{}).Validate(HeaderBuildInput{Operation: OperationFCSConfirmation, Headers: nil}); err == nil || !strings.Contains(err.Error(), "missing required") {
		t.Fatalf("validate missing err = %v", err)
	}
	// validate bad uuid with required present
	req := map[string]string{HeaderRequestID: "not-a-uuid", HeaderContentType: "application/json"}
	if err := (BerlinHeaderBuilder{}).Validate(HeaderBuildInput{Operation: OperationFCSConfirmation, Headers: req}); err == nil || !strings.Contains(err.Error(), "UUID v4") {
		t.Fatalf("validate uuid err = %v", err)
	}
	// missingHeaders trims whitespace
	missing := missingHeaders(map[string]string{HeaderRequestID: "   "}, []string{HeaderRequestID})
	if len(missing) != 1 {
		t.Fatalf("missingHeaders = %v", missing)
	}
	// headerValue case-insensitive and absent
	if got := headerValue(map[string]string{"x-request-id": "abc"}, HeaderRequestID); got != "abc" {
		t.Fatalf("headerValue = %q", got)
	}
	if got := headerValue(nil, HeaderRequestID); got != "" {
		t.Fatalf("headerValue nil = %q", got)
	}
	// newUUIDv4 valid
	if !uuidV4Pattern.MatchString(newUUIDv4()) {
		t.Fatal("newUUIDv4 invalid")
	}

	// JWS: nil credential fields
	if _, err := (RSASigner{}).Sign(SignInput{}); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("nil cred err = %v", err)
	}
	// non-RSA signer via ed25519
	_, _, err = ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	// method/target missing
	rsaCred := testCredential(t)
	if _, err := (RSASigner{}).Sign(SignInput{Body: []byte("x"), Method: "POST", Target: "/", Headers: map[string]string{HeaderRequestID: "id"}, Credential: rsaCred}); err != nil {
		t.Fatalf("valid minimal sign err = %v", err)
	}
	if _, err := (RSASigner{}).Sign(SignInput{Body: []byte("x"), Target: "/", Headers: map[string]string{HeaderRequestID: "id"}, Credential: rsaCred}); err == nil || !strings.Contains(err.Error(), "method and target") {
		t.Fatalf("missing method err = %v", err)
	}
	if _, err := (RSASigner{}).Sign(SignInput{Body: []byte("x"), Method: "GET", Headers: map[string]string{HeaderRequestID: "id"}, Credential: rsaCred}); err == nil || !strings.Contains(err.Error(), "method and target") {
		t.Fatalf("missing target err = %v", err)
	}
	if _, err := (RSASigner{}).Sign(SignInput{Body: []byte("x"), Method: "GET", Target: "/", Credential: rsaCred}); err == nil || !strings.Contains(err.Error(), "header is required") {
		t.Fatalf("missing request id err = %v", err)
	}
	// custom KeyID and case-insensitive header
	out, err := (RSASigner{}).Sign(SignInput{Body: []byte("x"), Method: "get", Target: "/t", Headers: map[string]string{"x-request-id": "rid"}, Credential: rsaCred, KeyID: " my-key "})
	if err != nil || !strings.Contains(out.Signature, `keyId="my-key"`) {
		t.Fatalf("custom keyId out=%+v err=%v", out, err)
	}
	// signer error: rsa key with invalid size / nil primes
	badKey := &rsa.PrivateKey{}
	badCred := Credential{Certificate: rsaCred.Certificate, Signer: badKey}
	if _, err := (RSASigner{}).Sign(SignInput{Body: []byte("x"), Method: "GET", Target: "/", Headers: map[string]string{HeaderRequestID: "id"}, Credential: badCred}); err == nil {
		t.Fatal("expected sign error from invalid RSA key")
	}
	// non-RSA signer
	type fakeSigner struct{ crypto.Signer }
	if _, err := (RSASigner{}).Sign(SignInput{Body: []byte("x"), Method: "GET", Target: "/", Headers: map[string]string{HeaderRequestID: "id"}, Credential: Credential{Certificate: rsaCred.Certificate, Signer: fakeSigner{}}}); err == nil || !strings.Contains(err.Error(), "must be RSA") {
		t.Fatalf("non-RSA err = %v", err)
	}
}
