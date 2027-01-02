package secrets

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"
)

// TestSignJWTAssertionAlgorithms is the single JWT algorithm matrix for the
// package: it signs a token with every supported algorithm and verifies the
// signature with the standard library, so the signing code cannot confirm its
// own mistakes. The RSA key comes from the shared testRSAKey helper; the ECDSA
// keys are generated here, one per curve.
func TestSignJWTAssertionAlgorithms(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)

	rsaPEM := testRSAKey(t)
	parsed, _, err := parsePrivateKeyPEM(rsaPEM)
	if err != nil {
		t.Fatalf("testRSAKey does not parse: %v", err)
	}
	rsaKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		t.Fatalf("testRSAKey parsed as %T, want *rsa.PrivateKey", parsed)
	}

	newECKey := func(curve elliptic.Curve) (*ecdsa.PrivateKey, string) {
		key, err := ecdsa.GenerateKey(curve, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		der, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		return key, string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}))
	}
	ec256, ec256PEM := newECKey(elliptic.P256())
	ec384, ec384PEM := newECKey(elliptic.P384())
	ec521, ec521PEM := newECKey(elliptic.P521())

	const secret = "algorithms-secret"

	for _, alg := range []string{"HS256", "HS384", "HS512", "RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512"} {
		t.Run(alg, func(t *testing.T) {
			cfg := JWTAssertionConfig{JWTAlgorithm: alg, JWTPayload: `{"sub":"ci"}`, JWTExpiresIn: "60"}
			var ecKey *ecdsa.PrivateKey
			switch {
			case strings.HasPrefix(alg, "HS"):
				cfg.JWTSecret = secret
			case strings.HasPrefix(alg, "RS"), strings.HasPrefix(alg, "PS"):
				cfg.JWTPrivateKey = rsaPEM
			case alg == "ES256":
				cfg.JWTPrivateKey, ecKey = ec256PEM, ec256
			case alg == "ES384":
				cfg.JWTPrivateKey, ecKey = ec384PEM, ec384
			default:
				cfg.JWTPrivateKey, ecKey = ec521PEM, ec521
			}

			token, err := SignJWTAssertion(cfg, now)
			if err != nil {
				t.Fatalf("SignJWTAssertion: %v", err)
			}
			parts := strings.Split(token, ".")
			if len(parts) != 3 {
				t.Fatalf("token has %d parts, want 3", len(parts))
			}
			header := decodeJWTPart(t, parts[0])
			if header["alg"] != alg || header["typ"] != "JWT" {
				t.Errorf("header = %v, want alg %s and typ JWT", header, alg)
			}
			claims := decodeJWTPart(t, parts[1])
			if claims["sub"] != "ci" || claims["iat"] != float64(now.Unix()) || claims["exp"] != float64(now.Unix()+60) {
				t.Errorf("claims = %v", claims)
			}

			signature, err := base64.RawURLEncoding.DecodeString(parts[2])
			if err != nil {
				t.Fatalf("signature is not base64url: %v", err)
			}
			signingInput := parts[0] + "." + parts[1]
			newHash, cryptoHash := jwtHashFor(alg)
			digest := newHash()
			digest.Write([]byte(signingInput))
			sum := digest.Sum(nil)

			switch {
			case strings.HasPrefix(alg, "HS"):
				mac := hmac.New(newHash, []byte(secret))
				mac.Write([]byte(signingInput))
				if !hmac.Equal(mac.Sum(nil), signature) {
					t.Error("HMAC signature does not verify")
				}
			case strings.HasPrefix(alg, "RS"):
				if err := rsa.VerifyPKCS1v15(&rsaKey.PublicKey, cryptoHash, sum, signature); err != nil {
					t.Errorf("signature does not verify: %v", err)
				}
			case strings.HasPrefix(alg, "PS"):
				opts := &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash, Hash: cryptoHash}
				if err := rsa.VerifyPSS(&rsaKey.PublicKey, cryptoHash, sum, signature, opts); err != nil {
					t.Errorf("signature does not verify: %v", err)
				}
			default:
				byteLen := (ecKey.Curve.Params().BitSize + 7) / 8
				if len(signature) != 2*byteLen {
					t.Fatalf("signature = %d bytes, want %d", len(signature), 2*byteLen)
				}
				r := new(big.Int).SetBytes(signature[:byteLen])
				s := new(big.Int).SetBytes(signature[byteLen:])
				if !ecdsa.Verify(&ecKey.PublicKey, sum, r, s) {
					t.Error("signature does not verify")
				}
			}
		})
	}

	t.Run("unsupported algorithm", func(t *testing.T) {
		_, err := SignJWTAssertion(JWTAssertionConfig{JWTAlgorithm: "none", JWTSecret: "s"}, now)
		if err == nil || !strings.Contains(err.Error(), `unsupported algorithm "NONE"`) {
			t.Errorf("err = %v, want an unsupported algorithm error", err)
		}
	})

	for _, expiresIn := range []string{"abc", "0", "-5"} {
		t.Run("invalid expiresIn "+expiresIn, func(t *testing.T) {
			_, err := SignJWTAssertion(JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: "s", JWTExpiresIn: expiresIn}, now)
			if err == nil || !strings.Contains(err.Error(), "expires in must be a positive number") {
				t.Errorf("expiresIn %q: err = %v, want a positive-seconds error", expiresIn, err)
			}
		})
	}
}
