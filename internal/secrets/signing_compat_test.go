package secrets

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"hash"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSignAWSRequestRequiresRegionAndService(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []AWSRequestSigningConfig{
		{AWSService: "execute-api"},
		{AWSRegion: "eu-central-1"},
		{},
	} {
		if err := SignAWSRequest(req, cfg); err == nil || !strings.Contains(err.Error(), "region and service") {
			t.Errorf("cfg %+v: err = %v, want a region/service error", cfg, err)
		}
	}
}

// TestSignAWSRequestMatchesHandComputedSignature checks the whole SigV4 flow
// against a canonical request and signing key computed by hand in the test,
// so the package helpers cannot confirm their own mistakes.
func TestSignAWSRequestMatchesHandComputedSignature(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "https://example.com/path?b=2&a=1+", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "text/plain")
	req.Header["X-Amz-Meta-Test"] = []string{"one", "two"}

	err = SignAWSRequest(req, AWSRequestSigningConfig{
		AWSAccessKey:    "AKIDEXAMPLE",
		AWSSecretKey:    "secret",
		AWSSessionToken: "session-1",
		AWSRegion:       "eu-central-1",
		AWSService:      "execute-api",
	})
	if err != nil {
		t.Fatalf("SignAWSRequest: %v", err)
	}

	dateLong := req.Header.Get("x-amz-date")
	if len(dateLong) != len("20060102T150405Z") {
		t.Fatalf("x-amz-date = %q", dateLong)
	}
	dateShort := dateLong[:8]
	bodySum := sha256.Sum256([]byte("hello"))
	bodyHash := hex.EncodeToString(bodySum[:])
	if got := req.Header.Get("x-amz-content-sha256"); got != bodyHash {
		t.Errorf("x-amz-content-sha256 = %q, want %q", got, bodyHash)
	}
	if got := req.Header.Get("x-amz-security-token"); got != "session-1" {
		t.Errorf("x-amz-security-token = %q", got)
	}
	if got := req.Header.Get("Host"); got != "example.com" {
		t.Errorf("Host = %q", got)
	}
	if got := req.URL.RawQuery; got != "b=2&a=1%20" {
		t.Errorf("RawQuery = %q, want the + rewritten to %%20", got)
	}

	signedHeaders := "content-type;host;x-amz-content-sha256;x-amz-date;x-amz-meta-test;x-amz-security-token"
	canonicalHeaders := "content-type:text/plain\n" +
		"host:example.com\n" +
		"x-amz-content-sha256:" + bodyHash + "\n" +
		"x-amz-date:" + dateLong + "\n" +
		"x-amz-meta-test:one,two\n" +
		"x-amz-security-token:session-1\n"
	canonicalRequest := strings.Join([]string{
		http.MethodPost,
		"/path",
		"a=1%20&b=2",
		canonicalHeaders,
		signedHeaders,
		bodyHash,
	}, "\n")
	scope := dateShort + "/eu-central-1/execute-api/aws4_request"
	requestSum := sha256.Sum256([]byte(canonicalRequest))
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		dateLong,
		scope,
		hex.EncodeToString(requestSum[:]),
	}, "\n")
	sign := func(key []byte, data string) []byte {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(data))
		return mac.Sum(nil)
	}
	key := sign([]byte("AWS4secret"), dateShort)
	key = sign(key, "eu-central-1")
	key = sign(key, "execute-api")
	key = sign(key, "aws4_request")
	wantSignature := hex.EncodeToString(sign(key, stringToSign))

	wantAuth := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/" + scope +
		", SignedHeaders=" + signedHeaders +
		", Signature=" + wantSignature
	if got := req.Header.Get("Authorization"); got != wantAuth {
		t.Errorf("Authorization = %q, want %q", got, wantAuth)
	}
}

func TestSignAWSRequestPropagatesPayloadHashErrors(t *testing.T) {
	boom := errors.New("boom")
	req, err := http.NewRequest(http.MethodPost, "https://example.com/", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	req.GetBody = func() (io.ReadCloser, error) { return nil, boom }
	err = SignAWSRequest(req, AWSRequestSigningConfig{AWSAccessKey: "k", AWSSecretKey: "s", AWSRegion: "r", AWSService: "execute-api"})
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want the payload hash failure", err)
	}
}

func TestSignAWSRequestFallsBackToURLHost(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "https://example.com:8443/a", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = ""
	err = SignAWSRequest(req, AWSRequestSigningConfig{AWSAccessKey: "k", AWSSecretKey: "s", AWSRegion: "r", AWSService: "execute-api"})
	if err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Host"); got != "example.com:8443" {
		t.Errorf("Host = %q, want the URL host with its port", got)
	}
}

func TestSignAWSRequestS3KeepsSingleEscapedPath(t *testing.T) {
	newRequest := func(t *testing.T, rawURL string) *http.Request {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, rawURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		return req
	}
	cfg := AWSRequestSigningConfig{AWSAccessKey: "k", AWSSecretKey: "s", AWSRegion: "us-east-1"}

	s3 := newRequest(t, "https://s3.example.com/bucket/a%20b.txt")
	cfg.AWSService = "s3"
	if err := SignAWSRequest(s3, cfg); err != nil {
		t.Fatal(err)
	}
	if got := s3.URL.RawPath; got != "/bucket/a%20b.txt" {
		t.Errorf("s3 RawPath = %q, want the single-escaped canonical path", got)
	}

	s3Root := newRequest(t, "https://s3.example.com")
	if err := SignAWSRequest(s3Root, cfg); err != nil {
		t.Fatal(err)
	}
	if got := s3Root.URL.RawPath; got != "/" {
		t.Errorf("s3 root RawPath = %q, want /", got)
	}

	api := newRequest(t, "https://api.example.com/bucket/a%20b.txt")
	cfg.AWSService = "execute-api"
	if err := SignAWSRequest(api, cfg); err != nil {
		t.Fatal(err)
	}
	if got := api.URL.RawPath; got != "" {
		t.Errorf("non-S3 RawPath = %q, want untouched", got)
	}
}

type failingReadCloser struct{ err error }

func (f failingReadCloser) Read([]byte) (int, error) { return 0, f.err }
func (f failingReadCloser) Close() error             { return nil }

func TestPayloadHashBodyVariants(t *testing.T) {
	emptySum := sha256.Sum256(nil)
	emptyHash := hex.EncodeToString(emptySum[:])
	abcSum := sha256.Sum256([]byte("abc"))
	abcHash := hex.EncodeToString(abcSum[:])
	boom := errors.New("boom")

	t.Run("no body", func(t *testing.T) {
		for _, req := range []*http.Request{{}, {Body: http.NoBody}} {
			hash, err := payloadHash(req)
			if err != nil || hash != emptyHash {
				t.Errorf("payloadHash = %q, %v, want the empty hash", hash, err)
			}
		}
	})

	t.Run("get body", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodPut, "https://example.com/", strings.NewReader("abc"))
		if err != nil {
			t.Fatal(err)
		}
		hash, err := payloadHash(req)
		if err != nil || hash != abcHash {
			t.Errorf("payloadHash = %q, %v, want %q", hash, err, abcHash)
		}
	})

	t.Run("get body error", func(t *testing.T) {
		req := &http.Request{Body: io.NopCloser(strings.NewReader("abc")), GetBody: func() (io.ReadCloser, error) {
			return nil, boom
		}}
		if _, err := payloadHash(req); !errors.Is(err, boom) {
			t.Errorf("err = %v, want boom", err)
		}
	})

	t.Run("get body read error", func(t *testing.T) {
		req := &http.Request{Body: io.NopCloser(strings.NewReader("abc")), GetBody: func() (io.ReadCloser, error) {
			return failingReadCloser{err: boom}, nil
		}}
		if _, err := payloadHash(req); !errors.Is(err, boom) {
			t.Errorf("err = %v, want boom", err)
		}
	})

	t.Run("buffered body becomes repeatable", func(t *testing.T) {
		req := &http.Request{Body: io.NopCloser(strings.NewReader("abc"))}
		hash, err := payloadHash(req)
		if err != nil || hash != abcHash {
			t.Fatalf("payloadHash = %q, %v", hash, err)
		}
		if req.GetBody == nil {
			t.Fatal("GetBody was not set")
		}
		if req.ContentLength != 3 {
			t.Errorf("ContentLength = %d, want 3", req.ContentLength)
		}
		again, err := req.GetBody()
		if err != nil {
			t.Fatal(err)
		}
		defer again.Close()
		body, err := io.ReadAll(again)
		if err != nil || string(body) != "abc" {
			t.Errorf("GetBody read = %q, %v", body, err)
		}
	})

	t.Run("body read error", func(t *testing.T) {
		req := &http.Request{Body: failingReadCloser{err: boom}}
		if _, err := payloadHash(req); !errors.Is(err, boom) {
			t.Errorf("err = %v, want boom", err)
		}
	})

	t.Run("oversized body stays unsigned and readable", func(t *testing.T) {
		old := maxSignedPayloadBytes
		maxSignedPayloadBytes = 8
		t.Cleanup(func() { maxSignedPayloadBytes = old })

		req := &http.Request{Body: io.NopCloser(strings.NewReader("0123456789abcdef"))}
		hash, err := payloadHash(req)
		if err != nil || hash != unsignedPayload {
			t.Fatalf("payloadHash = %q, %v, want %q", hash, err, unsignedPayload)
		}
		if req.GetBody != nil {
			t.Error("GetBody must stay nil for an unsigned payload")
		}
		body, err := io.ReadAll(req.Body)
		if err != nil || string(body) != "0123456789abcdef" {
			t.Errorf("body after hashing = %q, %v, want the full payload preserved", body, err)
		}
	})
}

func TestCanonicalQueryStringNormalizesAndSorts(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"b=2&a=1", "a=1&b=2"},
		{"a=1&&b=2", "a=1&b=2"},
		{"flag", "flag="},
		{"x=1&y", "x=1&y="},
		{"a=2&a=1", "a=1&a=2"},
		{"a=+", "a=%20"},
		{"a=%2f", "a=%2F"},
		{"a=%", "a=%25"},
		{"a=%2", "a=%252"},
		{"k=%zz", "k=%25zz"},
		{"q=%7E", "q=~"},
		{"u=%C3%A9", "u=%C3%A9"},
	} {
		if got := canonicalQueryString(tc.raw); got != tc.want {
			t.Errorf("canonicalQueryString(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestCanonicalURIForServiceStyles(t *testing.T) {
	parse := func(t *testing.T, raw string) *url.URL {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	for _, tc := range []struct {
		name    string
		service string
		rawURL  string
		want    string
	}{
		{"empty path", "execute-api", "https://x.example.com", "/"},
		{"plain path", "execute-api", "https://x.example.com/a/b", "/a/b"},
		{"double escaped", "execute-api", "https://x.example.com/a%20b", "/a%2520b"},
		{"dot segments", "execute-api", "https://x.example.com/a/./b/../c", "/a/c"},
		{"trailing slash", "execute-api", "https://x.example.com/a/", "/a/"},
		{"s3 single escaped", "s3", "https://x.example.com/a%20b/c", "/a%20b/c"},
		{"s3 empty path", "s3", "https://x.example.com", "/"},
		{"s3 case and space insensitive", " S3 ", "https://x.example.com/a%20b", "/a%20b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := canonicalURIFor(tc.service, parse(t, tc.rawURL)); got != tc.want {
				t.Errorf("canonicalURIFor(%q, %q) = %q, want %q", tc.service, tc.rawURL, got, tc.want)
			}
		})
	}
}

func TestNormalizeAWSPathResolvesDots(t *testing.T) {
	for _, tc := range []struct {
		path string
		want string
	}{
		{"", "/"},
		{"/", "/"},
		{"/a/./b/../c", "/a/c"},
		{"/a/b/", "/a/b/"},
		{"/..", "/"},
		{"/a/../../b", "/b"},
		{"a/b", "/a/b"},
		{"/a/./", "/a/"},
	} {
		if got := normalizeAWSPath(tc.path); got != tc.want {
			t.Errorf("normalizeAWSPath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestQueryComponentEscapesRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"a+b", "a b"},
		{"%41%5a", "AZ"},
		{"%4a%5A", "JZ"},
		{"%", "%"},
		{"%2", "%2"},
		{"%zz", "%zz"},
		{"plain", "plain"},
	} {
		if got := decodeQueryComponent(tc.in); got != tc.want {
			t.Errorf("decodeQueryComponent(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"AZaz09-_.~", "AZaz09-_.~"},
		{"a b", "a%20b"},
		{"\x01\xff", "%01%FF"},
		{"é", "%C3%A9"},
		{"", ""},
	} {
		if got := awsEscapeQueryComponent(tc.in); got != tc.want {
			t.Errorf("awsEscapeQueryComponent(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, tc := range []struct {
		in   byte
		want byte
	}{
		{'5', 5}, {'a', 10}, {'F', 15}, {'g', 0},
	} {
		if got := unhexByte(tc.in); got != tc.want {
			t.Errorf("unhexByte(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
	for _, tc := range []struct {
		in   byte
		want byte
	}{
		{5, '5'}, {10, 'A'}, {15, 'F'},
	} {
		if got := hexUpper(tc.in); got != tc.want {
			t.Errorf("hexUpper(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, tc := range []struct {
		in   byte
		want bool
	}{
		{'0', true}, {'9', true}, {'a', true}, {'f', true}, {'A', true}, {'F', true}, {'g', false}, {'/', false},
	} {
		if got := isHexByte(tc.in); got != tc.want {
			t.Errorf("isHexByte(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
	if got := unescapeAWSSegment("a%20b"); got != "a b" {
		t.Errorf("unescapeAWSSegment = %q, want %q", got, "a b")
	}
	if got := unescapeAWSSegment("a%zz"); got != "a%zz" {
		t.Errorf("unescapeAWSSegment with a bad escape = %q, want the segment unchanged", got)
	}
}

type jwtTestKeys struct {
	rsa          *rsa.PrivateKey
	rsaPKCS1     string
	rsaPKCS8     string
	ec256        *ecdsa.PrivateKey
	ec256SEC1    string
	ec384        *ecdsa.PrivateKey
	ec384SEC1    string
	ec384PKCS8   string
	ec521        *ecdsa.PrivateKey
	ec521SEC1    string
	ed25519PKCS8 string
}

func newJWTTestKeys(t *testing.T) jwtTestKeys {
	t.Helper()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaPKCS8DER, err := x509.MarshalPKCS8PrivateKey(rsaKey)
	if err != nil {
		t.Fatal(err)
	}
	makeEC := func(curve elliptic.Curve) (*ecdsa.PrivateKey, string, string) {
		key, err := ecdsa.GenerateKey(curve, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		sec1DER, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		pkcs8DER, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		sec1 := string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: sec1DER}))
		pkcs8 := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8DER}))
		return key, sec1, pkcs8
	}
	ec256, ec256SEC1, _ := makeEC(elliptic.P256())
	ec384, ec384SEC1, ec384PKCS8 := makeEC(elliptic.P384())
	ec521, ec521SEC1, _ := makeEC(elliptic.P521())
	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	edDER, err := x509.MarshalPKCS8PrivateKey(edKey)
	if err != nil {
		t.Fatal(err)
	}
	return jwtTestKeys{
		rsa:          rsaKey,
		rsaPKCS1:     string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(rsaKey)})),
		rsaPKCS8:     string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: rsaPKCS8DER})),
		ec256:        ec256,
		ec256SEC1:    ec256SEC1,
		ec384:        ec384,
		ec384SEC1:    ec384SEC1,
		ec384PKCS8:   ec384PKCS8,
		ec521:        ec521,
		ec521SEC1:    ec521SEC1,
		ed25519PKCS8: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: edDER})),
	}
}

func decodeJWTPart(t *testing.T, part string) map[string]any {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		t.Fatalf("part is not base64url: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("part is not JSON: %v", err)
	}
	return out
}

func jwtHashFor(alg string) (func() hash.Hash, crypto.Hash) {
	switch {
	case strings.HasSuffix(alg, "256"):
		return sha256.New, crypto.SHA256
	case strings.HasSuffix(alg, "384"):
		return sha512.New384, crypto.SHA384
	default:
		return sha512.New, crypto.SHA512
	}
}

func TestSignJWTAssertionClaimsHeadersAndSecrets(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	sign := func(t *testing.T, cfg JWTAssertionConfig) (map[string]any, map[string]any, string, []byte) {
		t.Helper()
		token, err := SignJWTAssertion(cfg, now)
		if err != nil {
			t.Fatalf("SignJWTAssertion: %v", err)
		}
		parts := strings.Split(token, ".")
		if len(parts) != 3 {
			t.Fatalf("token has %d parts", len(parts))
		}
		signature, err := base64.RawURLEncoding.DecodeString(parts[2])
		if err != nil {
			t.Fatal(err)
		}
		return decodeJWTPart(t, parts[0]), decodeJWTPart(t, parts[1]), parts[0] + "." + parts[1], signature
	}

	t.Run("algorithm defaults to HS256", func(t *testing.T) {
		header, _, _, _ := sign(t, JWTAssertionConfig{JWTSecret: "s"})
		if header["alg"] != "HS256" {
			t.Errorf("alg = %v", header["alg"])
		}
	})

	t.Run("algorithm is normalized", func(t *testing.T) {
		header, _, _, _ := sign(t, JWTAssertionConfig{JWTAlgorithm: " hs384 ", JWTSecret: "s"})
		if header["alg"] != "HS384" {
			t.Errorf("alg = %v", header["alg"])
		}
	})

	t.Run("custom headers survive", func(t *testing.T) {
		header, _, _, _ := sign(t, JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: "s", JWTHeaders: `{"kid":"k1","typ":"custom"}`})
		if header["kid"] != "k1" || header["typ"] != "custom" || header["alg"] != "HS256" {
			t.Errorf("header = %v", header)
		}
	})

	t.Run("existing iat and exp are kept", func(t *testing.T) {
		_, claims, _, _ := sign(t, JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: "s", JWTPayload: `{"iat":7,"exp":8}`, JWTExpiresIn: "60"})
		if claims["iat"] != float64(7) || claims["exp"] != float64(8) {
			t.Errorf("claims = %v", claims)
		}
	})

	t.Run("empty payload and headers", func(t *testing.T) {
		header, claims, _, _ := sign(t, JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: "s"})
		if header["alg"] != "HS256" || header["typ"] != "JWT" || len(claims) != 0 {
			t.Errorf("header = %v, claims = %v", header, claims)
		}
	})

	for _, tc := range []struct {
		name   string
		secret string
		key    []byte
	}{
		{"base64 standard", base64.StdEncoding.EncodeToString([]byte("s3cr3t")), []byte("s3cr3t")},
		{"base64 url", base64.URLEncoding.EncodeToString([]byte{0xfb, 0xff, 0x00}), []byte{0xfb, 0xff, 0x00}},
		{"base64 raw url", base64.RawURLEncoding.EncodeToString([]byte{0xfb}), []byte{0xfb}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, signingInput, signature := sign(t, JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: tc.secret, JWTSecretBase64: true})
			mac := hmac.New(sha256.New, tc.key)
			mac.Write([]byte(signingInput))
			if !hmac.Equal(mac.Sum(nil), signature) {
				t.Error("signature does not verify with the decoded secret")
			}
		})
	}
}

func TestSignJWTAssertionRejectsBadInput(t *testing.T) {
	keys := newJWTTestKeys(t)
	encryptedPEM := string(pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: []byte("x")}))
	garbageDERPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("not a key")}))
	now := time.Unix(1_800_000_000, 0)

	for _, tc := range []struct {
		name string
		cfg  JWTAssertionConfig
		want string
	}{
		{"unsupported algorithm", JWTAssertionConfig{JWTAlgorithm: "none", JWTSecret: "s"}, `unsupported algorithm "NONE"`},
		{"header not json", JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: "s", JWTHeaders: "nope"}, "header is not valid JSON"},
		{"header not object", JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: "s", JWTHeaders: "[1]"}, "header must be a JSON object"},
		{"payload not json", JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: "s", JWTPayload: "nope"}, "payload is not valid JSON"},
		{"payload not object", JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: "s", JWTPayload: `"text"`}, "payload must be a JSON object"},
		{"expires not a number", JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: "s", JWTExpiresIn: "abc"}, "expires in must be a positive number"},
		{"expires zero", JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: "s", JWTExpiresIn: "0"}, "expires in must be a positive number"},
		{"expires negative", JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: "s", JWTExpiresIn: "-5"}, "expires in must be a positive number"},
		{"hs without secret", JWTAssertionConfig{JWTAlgorithm: "HS256"}, "requires a secret"},
		{"hs bad base64 secret", JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: "!!!", JWTSecretBase64: true}, "not valid base64"},
		{"hs empty base64 secret", JWTAssertionConfig{JWTAlgorithm: "HS256", JWTSecret: " ", JWTSecretBase64: true}, "requires a shared secret"},
		{"rs without key", JWTAssertionConfig{JWTAlgorithm: "RS256"}, "requires a private key in PEM form"},
		{"rs garbage pem", JWTAssertionConfig{JWTAlgorithm: "RS256", JWTPrivateKey: "garbage"}, "private key is not valid PEM"},
		{"rs encrypted key", JWTAssertionConfig{JWTAlgorithm: "RS256", JWTPrivateKey: encryptedPEM}, "encrypted private keys are not supported"},
		{"rs unparseable der", JWTAssertionConfig{JWTAlgorithm: "RS256", JWTPrivateKey: garbageDERPEM}, "could not parse private key"},
		{"rs ed25519 key", JWTAssertionConfig{JWTAlgorithm: "RS256", JWTPrivateKey: keys.ed25519PKCS8}, "unsupported private key type"},
		{"rs with ec key", JWTAssertionConfig{JWTAlgorithm: "RS256", JWTPrivateKey: keys.ec256SEC1}, "requires an RSA private key"},
		{"ps with ec key", JWTAssertionConfig{JWTAlgorithm: "PS384", JWTPrivateKey: keys.ec256SEC1}, "requires an RSA private key"},
		{"es with rsa key", JWTAssertionConfig{JWTAlgorithm: "ES256", JWTPrivateKey: keys.rsaPKCS8}, "requires an ECDSA private key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := SignJWTAssertion(tc.cfg, now)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want a message containing %q", err, tc.want)
			}
		})
	}
}

func TestParsePrivateKeyPEMFormats(t *testing.T) {
	keys := newJWTTestKeys(t)
	encryptedPEM := string(pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: []byte("x")}))
	garbageDERPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("not a key")}))

	for _, tc := range []struct {
		name    string
		pem     string
		wantAlg string
		wantBit int
		wantErr string
	}{
		{"pkcs1 rsa", keys.rsaPKCS1, "RS256", 0, ""},
		{"pkcs8 rsa from the shared helper", testRSAKey(t), "RS256", 0, ""},
		{"sec1 p256", keys.ec256SEC1, "ES256", 256, ""},
		{"sec1 p384", keys.ec384SEC1, "ES384", 384, ""},
		{"sec1 p521", keys.ec521SEC1, "ES512", 521, ""},
		{"pkcs8 p384", keys.ec384PKCS8, "ES384", 384, ""},
		{"whitespace around the pem", "  \n" + keys.rsaPKCS8 + "\n ", "RS256", 0, ""},
		{"not pem", "garbage", "", 0, "not valid PEM"},
		{"encrypted", encryptedPEM, "", 0, "encrypted private keys"},
		{"bad der", garbageDERPEM, "", 0, "could not parse private key"},
		{"ed25519", keys.ed25519PKCS8, "", 0, "unsupported private key type"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, alg, err := parsePrivateKeyPEM(tc.pem)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want a message containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parsePrivateKeyPEM: %v", err)
			}
			if alg != tc.wantAlg {
				t.Errorf("alg = %q, want %q", alg, tc.wantAlg)
			}
			switch tc.wantAlg {
			case "RS256":
				if _, ok := key.(*rsa.PrivateKey); !ok {
					t.Errorf("key type = %T, want *rsa.PrivateKey", key)
				}
			default:
				ec, ok := key.(*ecdsa.PrivateKey)
				if !ok {
					t.Fatalf("key type = %T, want *ecdsa.PrivateKey", key)
				}
				if ec.Curve.Params().BitSize != tc.wantBit {
					t.Errorf("curve bits = %d, want %d", ec.Curve.Params().BitSize, tc.wantBit)
				}
			}
		})
	}
}

// TestSignJWTAssertionRejectsTooSmallPSSKey feeds a 1024-bit RSA key to PS512:
// the PSS encoding needs hash+salt+2 bytes, more than the key can hold, so
// rsa.SignPSS fails and the error wrap is exercised without malformed keys.
func TestSignJWTAssertionRejectsTooSmallPSSKey(t *testing.T) {
	small, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(small)
	if err != nil {
		t.Fatal(err)
	}
	pemData := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	_, err = SignJWTAssertion(JWTAssertionConfig{JWTAlgorithm: "PS512", JWTPrivateKey: pemData}, time.Unix(1_800_000_000, 0))
	if err == nil || !strings.Contains(err.Error(), "failed to sign token") {
		t.Errorf("err = %v, want a signing failure", err)
	}
}

// TestSignJWTWithHeaderUnreachableBranches covers the algorithm-shape errors of
// signJWTWithHeader that SignJWTAssertion cannot reach: its allowlist rejects
// these algorithms before signing, so only a direct call observes them. The
// empty-HMAC-key error is exercised through SignJWTAssertion in
// TestSignJWTAssertionRejectsBadInput instead of being duplicated here.
func TestSignJWTWithHeaderUnreachableBranches(t *testing.T) {
	header := map[string]any{"alg": "HS256"}
	claims := map[string]any{"sub": "ci"}

	if _, err := signJWTWithHeader(header, claims, "XX128", []byte("k"), nil); err == nil || !strings.Contains(err.Error(), `unsupported signing algorithm "XX128"`) {
		t.Errorf("XX128 err = %v", err)
	}
	if _, err := signJWTWithHeader(header, claims, "XX256", []byte("k"), nil); err == nil || !strings.Contains(err.Error(), `unsupported signing algorithm "XX256"`) {
		t.Errorf("XX256 err = %v", err)
	}
}
