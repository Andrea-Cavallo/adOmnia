package secrets

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/fips140"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base32"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net/http"
	"strings"
	"testing"
)

var passworkTestEncoding = base32.NewEncoding("0123456789abcdefghjkmnpqrtuvwxyz").WithPadding(base32.NoPadding)

func passworkEncode(data []byte) string {
	return passworkTestEncoding.EncodeToString([]byte(base64.StdEncoding.EncodeToString(data)))
}

func encryptPassworkBlocks(t *testing.T, data []byte, password string) string {
	t.Helper()
	salt := []byte("12345678")
	var key, previous []byte
	for len(key) < 48 {
		sum := md5.Sum(bytes.Join([][]byte{previous, []byte(password), salt}, nil))
		previous = sum[:]
		key = append(key, previous...)
	}
	block, err := aes.NewCipher(key[:32])
	if err != nil {
		t.Fatal(err)
	}
	output := make([]byte, len(data)+16)
	copy(output, "Salted__")
	copy(output[8:], salt)
	cipher.NewCBCEncrypter(block, key[32:]).CryptBlocks(output[16:], data)
	return passworkEncode(output)
}

func encryptPassworkString(t *testing.T, value, password string) string {
	t.Helper()
	pad := aes.BlockSize - len(value)%aes.BlockSize
	return encryptPassworkBlocks(t, append([]byte(value), bytes.Repeat([]byte{byte(pad)}, pad)...), password)
}

func passworkRSA(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func passworkPEM(t *testing.T, key any) []byte {
	t.Helper()
	data, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: data})
}

func passworkOAEP(t *testing.T, key *rsa.PrivateKey, value string) string {
	t.Helper()
	data, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, &key.PublicKey, []byte(value), nil)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(data)
}

func TestPassworkBase32(t *testing.T) {
	for n := 1; n <= 256; n++ {
		data := make([]byte, n)
		for i := range data {
			data[i] = byte(i)
		}
		canonical := passworkTestEncoding.EncodeToString(data)
		aliases := strings.NewReplacer("0", "O", "1", "i", "5", "s").Replace(canonical)
		for _, encoded := range []string{canonical, strings.ToUpper(canonical), aliases, strings.ReplaceAll(aliases, "i", "L")} {
			got, err := decodePassworkBase32(encoded)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("length %d: %v", n, err)
			}
		}
	}
	for _, encoded := range []string{"", "0", "000", "000000", "01", "0001", "00001", "0000001", "00000000z", "00=", "0-0", "0\r0", "00\n", "0 0", "0\x00", "K0", "0é"} {
		if got, err := decodePassworkBase32(encoded); err == nil || got != nil {
			t.Errorf("accepted malformed encoding %q", encoded)
		}
	}
}

func TestPassworkAES(t *testing.T) {
	if passworkMasterKeyHash("abc") != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatal("wrong master key hash")
	}
	key := "päss🔐"
	for n := 0; n <= 32; n++ {
		value := "密碼\r\n" + strings.Repeat("x", n)
		got, err := decryptPassworkAESString(encryptPassworkString(t, value, key), key)
		if err != nil || got != value {
			t.Fatalf("length %d: %v", n, err)
		}
	}
	valid := encryptPassworkString(t, "sensitive", key)
	header := []byte("Salted__12345678")
	for _, tc := range []struct{ encrypted, password string }{
		{"", key}, {valid, ""}, {valid, "wrong"}, {"invalid!", key},
		{passworkTestEncoding.EncodeToString([]byte{0xff}), key},
		{passworkTestEncoding.EncodeToString([]byte("not-base64")), key},
		{passworkEncode([]byte("Salted__")), key},
		{passworkEncode(make([]byte, 32)), key},
		{passworkEncode(header), key},
		{passworkEncode(append(header, make([]byte, 17)...)), key},
		{encryptPassworkString(t, "\xff", key), key},
	} {
		if got, err := decryptPassworkAESString(tc.encrypted, tc.password); got != "" || !errors.Is(err, errPassworkCrypto) {
			t.Fatalf("unexpected result for malformed data: %v", err)
		}
	}
	for _, pad := range []byte{0, 17, 255} {
		encoded := encryptPassworkBlocks(t, bytes.Repeat([]byte{pad}, 16), key)
		if got, err := decryptPassworkAES(encoded, key); got != nil || !errors.Is(err, errPassworkCrypto) {
			t.Fatalf("accepted padding length %d", pad)
		}
	}
	for i := range 15 {
		block := bytes.Repeat([]byte{16}, 16)
		block[i] ^= 1
		if got, err := decryptPassworkAES(encryptPassworkBlocks(t, block, key), key); got != nil || !errors.Is(err, errPassworkCrypto) {
			t.Fatalf("accepted malformed padding byte %d", i)
		}
	}
}

func TestPassworkCryptoPolicy(t *testing.T) {
	encoded := passworkEncode(append([]byte("Salted__"), make([]byte, 24)...))
	_, err := decryptPassworkAES(encoded, "sensitive")
	if fips140.Enforced() {
		if !errors.Is(err, errPassworkPolicy) || strings.Contains(err.Error(), "sensitive") {
			t.Fatalf("expected a safe policy error, got %v", err)
		}
		p := newPassworkTestProvider(t, passworkTestConfig(t, "token-master-key"), nil, Environment{})
		p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path != passworkKeysPath && req.URL.Path != passworkInfoPath {
				t.Fatal("requested item with a forbidden algorithm")
			}
			return passworkHTTP(200, `{"keys":{"privateEncrypted":"`+encoded+`"}}`), nil
		})
		_, err = p.Check(t.Context())
		requirePassworkError(t, err, KindUnavailable, "cryptographic policy")
		_, err = p.Fetch(t.Context(), "item", "")
		requirePassworkError(t, err, KindUnavailable, "cryptographic policy")
	} else if errors.Is(err, errPassworkPolicy) {
		t.Fatal(err)
	}
}

func TestPassworkPrivateKeyFormats(t *testing.T) {
	key := passworkRSA(t)
	pkcs8 := passworkPEM(t, key)
	pkcs1 := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	for _, data := range [][]byte{pkcs8, pkcs1, append(bytes.Clone(pkcs8), " \r\n\t"...)} {
		parsed, err := parsePassworkRSAPrivateKey(data)
		if err != nil || !key.Equal(parsed) {
			t.Fatalf("unexpected RSA key: %v", err)
		}
	}
	_, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{
		nil, []byte("bad"), append(bytes.Clone(pkcs1), "trailing"...), append([]byte("prefix\n"), pkcs8...),
		append(bytes.Clone(pkcs8), pkcs1...), passworkPEM(t, other),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("bad")}),
		pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: []byte("bad")}),
		pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}),
	} {
		if got, err := parsePassworkRSAPrivateKey(data); got != nil || !errors.Is(err, errPassworkCrypto) {
			t.Fatalf("accepted invalid key: %v", err)
		}
	}
}

func TestPassworkVaultKeyOAEPOnly(t *testing.T) {
	key := passworkRSA(t)
	value := "vault-key-é"
	encrypted := passworkOAEP(t, key, value)
	if got, err := decryptPassworkVaultKey(encrypted, key); got != value || err != nil {
		t.Fatal(err)
	}
	legacy, err := rsa.EncryptPKCS1v15(rand.Reader, &key.PublicKey, []byte(value)) //nolint:staticcheck // the test proves this legacy padding is rejected
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"", "!bad", "AA==", base64.StdEncoding.EncodeToString(legacy),
		passworkOAEP(t, key, ""), passworkOAEP(t, key, "\xff"),
		passworkOAEP(t, passworkRSA(t), value),
	} {
		if got, err := decryptPassworkVaultKey(bad, key); got != "" || !errors.Is(err, errPassworkCrypto) {
			t.Fatalf("unexpected vault key result: %v", err)
		}
	}
}

func FuzzPassworkProtectedData(f *testing.F) {
	f.Add("", "")
	f.Add("oILs0", "test")
	f.Add("-----BEGIN PRIVATE KEY-----\nAQID\n-----END PRIVATE KEY-----", "key")
	f.Add(passworkEncode(append([]byte("Salted__"), make([]byte, 24)...)), "key")
	f.Fuzz(func(t *testing.T, data, password string) {
		if len(data) > maxVaultResponseBytes || len(password) > 16384 {
			t.Skip()
		}
		if value, err := decryptPassworkAESString(data, password); err != nil && value != "" {
			t.Fatal("partial plaintext on failure")
		}
		if key, err := parsePassworkRSAPrivateKey([]byte(data)); err != nil && key != nil {
			t.Fatal("partial key on failure")
		}
	})
}
