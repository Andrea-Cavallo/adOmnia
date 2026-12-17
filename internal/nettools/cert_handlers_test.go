package nettools

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCertExtKeyUsageNames(t *testing.T) {
	got := certExtKeyUsageNames([]x509.ExtKeyUsage{
		x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageCodeSigning,
		x509.ExtKeyUsageEmailProtection, x509.ExtKeyUsageTimeStamping, x509.ExtKeyUsageOCSPSigning,
		x509.ExtKeyUsageAny,
	})
	want := []string{
		"TLS Server Authentication", "TLS Client Authentication", "Code Signing",
		"Email Protection", "Time Stamping", "OCSP Signing", "ExtKeyUsage(0)",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if colonHex(nil) != "" || colonHex([]byte{0xab, 0x01}) != "ab:01" {
		t.Fatal("colonHex mismatch")
	}
}

func TestInspectPEMDescribesECDSACertificateWithAllSANs(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	uri, _ := url.Parse("spiffe://example.test/api")
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(0),
		Subject:               pkix.Name{CommonName: "ca.test", Country: []string{"IT"}, Province: []string{"TO"}, Locality: []string{"Torino"}, OrganizationalUnit: []string{"QA"}},
		NotBefore:             time.Now().Add(time.Hour), // not yet valid
		NotAfter:              time.Now().Add(48 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		EmailAddresses:        []string{"ops@example.test"},
		URIs:                  []*url.URL{uri},
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ecDER, _ := x509.MarshalECPrivateKey(key)
	input := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})) +
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: ecDER})) +
		string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("garbage")})) +
		string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: []byte("garbage")}))

	results, err := InspectPEM(input)
	if err != nil || len(results) != 4 {
		t.Fatalf("results=%v err=%v", results, err)
	}
	cert := results[0]
	if cert.KeyBits != 384 || cert.SerialNumber != "00" || !cert.IsCA || !cert.IsNotYetValid || cert.IsExpired {
		t.Errorf("cert = %+v", cert)
	}
	wantSANs := []string{"IP: 127.0.0.1", "Email: ops@example.test", "URI: spiffe://example.test/api"}
	if !reflect.DeepEqual(cert.SANs, wantSANs) {
		t.Errorf("SANs = %v", cert.SANs)
	}
	if cert.Subject.C != "IT" || cert.Subject.ST != "TO" || cert.Subject.L != "Torino" || cert.Subject.OU != "QA" || cert.Issuer.CN != "ca.test" {
		t.Errorf("subject/issuer = %+v / %+v", cert.Subject, cert.Issuer)
	}
	if results[1].PublicKeyAlgorithm != "ECDSA" || results[1].KeyBits != 384 {
		t.Errorf("EC key = %+v", results[1])
	}
	if !strings.HasPrefix(results[2].Error, "Failed to parse") {
		t.Errorf("garbage cert = %+v", results[2])
	}
	if results[3].Error == "" || results[3].BlockType != "RSA PRIVATE KEY" {
		t.Errorf("garbage key = %+v", results[3])
	}
}

func TestCertInspectHandler(t *testing.T) {
	certificate, _, _ := pemFixture(t)
	rec := httptest.NewRecorder()
	certInspectHandler(rec, httptest.NewRequest(http.MethodPost, "/cert/inspect", strings.NewReader(certificate)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var results []CertificateInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &results); err != nil || len(results) != 1 || results[0].Subject.CN != "api.example.test" {
		t.Fatalf("results=%+v err=%v", results, err)
	}

	rec = httptest.NewRecorder()
	certInspectHandler(rec, httptest.NewRequest(http.MethodPost, "/cert/inspect", strings.NewReader("not pem")))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "no PEM blocks") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	certInspectHandler(rec, httptest.NewRequest(http.MethodGet, "/cert/inspect", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	certInspectHandler(rec, httptest.NewRequest(http.MethodPost, "/cert/inspect", io.NopCloser(errReader{})))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "failed to read body") {
		t.Fatalf("read error status %d: %s", rec.Code, rec.Body)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestCertPemEncryptHandler(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	plain := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))

	call := func(body any) *httptest.ResponseRecorder {
		return postJSON(t, certPemEncryptHandler, body)
	}
	rec := call(map[string]string{"pem": plain, "password": "long enough", "mode": "encrypt"})
	if rec.Code != http.StatusOK {
		t.Fatalf("encrypt status %d: %s", rec.Code, rec.Body)
	}
	encrypted := decodeBody[pemEncryptResponse](t, rec)
	if encrypted.Keys != 1 || !strings.Contains(encrypted.PEM, "ENCRYPTED PRIVATE KEY") {
		t.Fatalf("encrypted = %+v", encrypted)
	}
	rec = call(map[string]string{"pem": encrypted.PEM, "password": "long enough", "mode": "decrypt"})
	decrypted := decodeBody[pemEncryptResponse](t, rec)
	if rec.Code != http.StatusOK || decrypted.Keys != 1 || !strings.Contains(decrypted.PEM, "BEGIN PRIVATE KEY") {
		t.Fatalf("decrypt %d = %+v", rec.Code, decrypted)
	}

	cases := []struct {
		name string
		body any
		code int
	}{
		{"bad json", "{", http.StatusBadRequest},
		{"bad mode", map[string]string{"pem": plain, "password": "long enough", "mode": "rot13"}, http.StatusBadRequest},
		{"short password", map[string]string{"pem": plain, "password": "short", "mode": "encrypt"}, http.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec := call(tc.body); rec.Code != tc.code {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.code, rec.Body)
			}
		})
	}
	rec = httptest.NewRecorder()
	certPemEncryptHandler(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status %d", rec.Code)
	}
}

// installFakeTools copies the test binary as keytool and openssl into a fresh
// directory and makes it the whole PATH.
func installFakeTools(t *testing.T, tools ...string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, tool := range tools {
		name := tool
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv(fakeToolEnv, "1")
}

func jksRequest(t *testing.T, fields map[string]string, withFile bool) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = writer.WriteField(k, v)
	}
	if withFile {
		part, err := writer.CreateFormFile("jks", "store.jks")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte("fake keystore bytes"))
	}
	_ = writer.Close()
	req := httptest.NewRequest(http.MethodPost, "/cert/jks-split", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func TestCertJksSplitHandlerExtractsCertificateAndKey(t *testing.T) {
	installFakeTools(t, "keytool", "openssl")
	rec := httptest.NewRecorder()
	certJksSplitHandler(rec, jksRequest(t, map[string]string{"password": "s3cret-pass", "alias": " api "}, true))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	body := decodeBody[map[string]any](t, rec)
	if body["ok"] != true || body["fileName"] != "store.jks" ||
		!strings.Contains(body["certPem"].(string), "BEGIN CERTIFICATE") ||
		!strings.Contains(body["keyPem"].(string), "BEGIN PRIVATE KEY") {
		t.Fatalf("body = %v", body)
	}
}

func TestCertJksSplitHandlerFailures(t *testing.T) {
	cases := []struct {
		name     string
		fail     string
		password string
		code     int
		want     string
		notWant  string
	}{
		{"keytool hides the password", "keytool", "s3cret-pass", http.StatusBadRequest, "keytool conversion failed: keystore password was incorrect: ***", "s3cret-pass"},
		{"default password is not masked", "keytool", "", http.StatusBadRequest, "incorrect: changeit", ""},
		{"certificate export", "openssl-cert", "s3cret-pass", http.StatusBadRequest, "certificate export failed: mac verify failure", ""},
		{"key export", "openssl-key", "s3cret-pass", http.StatusBadRequest, "key export failed: no keys", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			installFakeTools(t, "keytool", "openssl")
			t.Setenv(fakeToolFailEnv, tc.fail)
			rec := httptest.NewRecorder()
			certJksSplitHandler(rec, jksRequest(t, map[string]string{"password": tc.password}, true))
			if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			if tc.notWant != "" && strings.Contains(rec.Body.String(), tc.notWant) {
				t.Fatalf("password leaked: %s", rec.Body)
			}
		})
	}
}

func TestCertJksSplitHandlerValidatesRequestAndTools(t *testing.T) {
	t.Run("GET", func(t *testing.T) {
		rec := httptest.NewRecorder()
		certJksSplitHandler(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status %d", rec.Code)
		}
	})
	t.Run("not multipart", func(t *testing.T) {
		rec := httptest.NewRecorder()
		certJksSplitHandler(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("x")))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid multipart form") {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
	})
	t.Run("no file", func(t *testing.T) {
		rec := httptest.NewRecorder()
		certJksSplitHandler(rec, jksRequest(t, map[string]string{"password": "x"}, false))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "jks file required") {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
	})
	t.Run("no keytool", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		rec := httptest.NewRecorder()
		certJksSplitHandler(rec, jksRequest(t, nil, true))
		if rec.Code != http.StatusFailedDependency || !strings.Contains(rec.Body.String(), "keytool not found") {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
	})
	t.Run("no openssl", func(t *testing.T) {
		installFakeTools(t, "keytool")
		rec := httptest.NewRecorder()
		certJksSplitHandler(rec, jksRequest(t, nil, true))
		if rec.Code != http.StatusFailedDependency || !strings.Contains(rec.Body.String(), "openssl not found") {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
	})
}

func TestWriteTempPasswordAndSanitize(t *testing.T) {
	dir := t.TempDir()
	path, err := writeTempPassword(dir, "hunter22")
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "hunter22" || filepath.Dir(path) != dir {
		t.Fatalf("password file %s = %q", path, data)
	}
	if _, err := writeTempPassword(filepath.Join(dir, "missing"), "x"); err == nil {
		t.Fatal("a missing directory must fail")
	}
	cases := []struct{ output, password, want string }{
		{"bad hunter22 here", "hunter22", "bad *** here"},
		{"bad changeit", "changeit", "bad changeit"},
		{"bad", "", "bad"},
	}
	for _, tc := range cases {
		if got := sanitizeOutput(tc.output, tc.password); got != tc.want {
			t.Errorf("sanitizeOutput(%q, %q) = %q", tc.output, tc.password, got)
		}
	}
}
