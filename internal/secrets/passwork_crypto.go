package secrets

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"strings"
	"unicode/utf8"
)

var (
	passworkBase32    = base32.NewEncoding("0123456789abcdefghjkmnpqrtuvwxyz").WithPadding(base32.NoPadding)
	errPassworkCrypto = errors.New("cannot read the protected Passwork data")
	errPassworkPolicy = errors.New("the system cryptographic policy does not allow this Passwork encryption format")
)

func passworkMasterKeyHash(masterKey string) string {
	sum := sha256.Sum256([]byte(masterKey))
	return hex.EncodeToString(sum[:])
}

func decodePassworkBase32(input string) ([]byte, error) {
	if input == "" {
		return nil, errPassworkCrypto
	}
	normalized := []byte(input)
	for i, ch := range normalized {
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		switch ch {
		case 'o':
			ch = '0'
		case 'i', 'l':
			ch = '1'
		case 's':
			ch = '5'
		}
		normalized[i] = ch
	}
	decoded, err := passworkBase32.DecodeString(string(normalized))
	if err != nil || passworkBase32.EncodeToString(decoded) != string(normalized) {
		return nil, errPassworkCrypto
	}
	return decoded, nil
}

func decodePassworkBase64(input string) ([]byte, error) {
	if strings.ContainsAny(input, "\r\n") {
		return nil, errPassworkCrypto
	}
	data, err := base64.StdEncoding.Strict().DecodeString(input)
	if err != nil {
		return nil, errPassworkCrypto
	}
	return data, nil
}

func passworkKeyAndIV(passphrase string, salt []byte) (material [48]byte, err error) {
	defer func() {
		if recover() != nil {
			clear(material[:])
			err = errPassworkPolicy
		}
	}()
	input := make([]byte, md5.Size, md5.Size+len(passphrase)+len(salt))
	input = append(input, passphrase...)
	input = append(input, salt...)
	defer clear(input)
	for offset := 0; offset < len(material); offset += md5.Size {
		block := input
		if offset == 0 {
			block = input[md5.Size:]
		}
		digest := md5.Sum(block) // nosemgrep: go.lang.security.audit.crypto.use_of_weak_crypto.use-of-md5 -- OpenSSL EVP_BytesToKey, fixed by the Passwork export format
		copy(material[offset:], digest[:])
		copy(input, digest[:])
	}
	return material, nil
}

func decryptPassworkAES(encrypted, passphrase string) ([]byte, error) {
	if encrypted == "" || passphrase == "" {
		return nil, errPassworkCrypto
	}
	encoded, err := decodePassworkBase32(encrypted)
	if err != nil || !utf8.Valid(encoded) {
		return nil, errPassworkCrypto
	}
	data, err := decodePassworkBase64(string(encoded))
	if err != nil || len(data) < 16+aes.BlockSize || !bytes.HasPrefix(data, []byte("Salted__")) || (len(data)-16)%aes.BlockSize != 0 {
		return nil, errPassworkCrypto
	}
	material, err := passworkKeyAndIV(passphrase, data[8:16])
	if err != nil {
		return nil, err
	}
	defer clear(material[:])
	block, err := aes.NewCipher(material[:32])
	if err != nil {
		return nil, errPassworkCrypto
	}
	plaintext := data[16:]
	cipher.NewCBCDecrypter(block, material[32:]).CryptBlocks(plaintext, plaintext)
	pad := int(plaintext[len(plaintext)-1])
	valid := subtle.ConstantTimeLessOrEq(1, pad) & subtle.ConstantTimeLessOrEq(pad, aes.BlockSize)
	for i := 1; i <= aes.BlockSize; i++ {
		check := subtle.ConstantTimeLessOrEq(i, pad)
		equal := subtle.ConstantTimeByteEq(plaintext[len(plaintext)-i], byte(pad))
		valid &= subtle.ConstantTimeSelect(check, equal, 1)
	}
	if valid != 1 {
		clear(plaintext)
		return nil, errPassworkCrypto
	}
	return plaintext[:len(plaintext)-pad], nil
}

func decryptPassworkAESString(encrypted, passphrase string) (string, error) {
	data, err := decryptPassworkAES(encrypted, passphrase)
	if err != nil {
		return "", err
	}
	defer clear(data)
	if !utf8.Valid(data) {
		return "", errPassworkCrypto
	}
	return string(data), nil
}

func parsePassworkRSAPrivateKey(data []byte) (*rsa.PrivateKey, error) {
	data = bytes.TrimSpace(data)
	if !bytes.HasPrefix(data, []byte("-----BEGIN ")) || bytes.Count(data, []byte("-----BEGIN ")) != 1 {
		return nil, errPassworkCrypto
	}
	block, rest := pem.Decode(data)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errPassworkCrypto
	}
	defer clear(block.Bytes)
	var key *rsa.PrivateKey
	var err error
	switch block.Type {
	case "PRIVATE KEY":
		var parsed any
		parsed, err = x509.ParsePKCS8PrivateKey(block.Bytes)
		key, _ = parsed.(*rsa.PrivateKey)
	case "RSA PRIVATE KEY":
		key, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	default:
		return nil, errPassworkCrypto
	}
	if err != nil || key == nil || key.Validate() != nil {
		return nil, errPassworkCrypto
	}
	return key, nil
}

func decryptPassworkVaultKey(encrypted string, key *rsa.PrivateKey) (string, error) {
	data, err := decodePassworkBase64(encrypted)
	if err != nil || len(data) == 0 || key == nil || len(data) != key.Size() {
		return "", errPassworkCrypto
	}
	plaintext, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, key, data, nil)
	defer clear(plaintext)
	if err != nil || len(plaintext) == 0 || !utf8.Valid(plaintext) {
		return "", errPassworkCrypto
	}
	return string(plaintext), nil
}
