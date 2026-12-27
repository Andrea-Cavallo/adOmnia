package secrets

// Request-signing helpers adapted from an upstream api/auth implementation
// (awsv4.go, jwt_bearer.go, oauth2_assertion.go). Only the pieces the secret
// providers need are ported: AWS Signature Version 4 for the AWS providers and
// JWT bearer assertion signing (RS256 service-account flow) for GCP. The
// upstream model.AuthConfig parameter is replaced by the small local config
// structs below, with adOmnia-specific API names.

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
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
	"fmt"
	"hash"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ─── AWS Signature Version 4 (adapted from internal/api/auth/awsv4.go) ───

// AWSRequestSigningConfig contains the credentials and scope for one AWS API request.
type AWSRequestSigningConfig struct {
	AWSAccessKey    string
	AWSSecretKey    string
	AWSSessionToken string
	AWSRegion       string
	AWSService      string
}

const unsignedPayload = "UNSIGNED-PAYLOAD"

var maxSignedPayloadBytes int64 = 32 * 1024 * 1024

// SignAWSRequest signs req with AWS Signature Version 4.
func SignAWSRequest(req *http.Request, cfg AWSRequestSigningConfig) error {
	if cfg.AWSRegion == "" || cfg.AWSService == "" {
		return fmt.Errorf("aws auth requires region and service to be set")
	}

	if strings.Contains(req.URL.RawQuery, "+") {
		req.URL.RawQuery = strings.ReplaceAll(req.URL.RawQuery, "+", "%20")
	}

	now := time.Now().UTC()
	dateShort := now.Format("20060102")
	dateLong := now.Format("20060102T150405Z")

	bodyHash, err := payloadHash(req)
	if err != nil {
		return err
	}

	req.Header.Set("x-amz-date", dateLong)
	req.Header.Set("x-amz-content-sha256", bodyHash)
	if cfg.AWSSessionToken != "" {
		req.Header.Set("x-amz-security-token", cfg.AWSSessionToken)
	}

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	req.Header.Set("Host", host)

	signedHeaders := signedHeaderNames(req.Header)
	canonicalHeaders := canonicalHeaderBlock(req.Header, signedHeaders, host)
	signedHeadersStr := strings.Join(signedHeaders, ";")

	canonicalURI := canonicalURIFor(cfg.AWSService, req.URL)
	if isS3Service(cfg.AWSService) {
		req.URL.RawPath = canonicalURI
	}

	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQueryString(req.URL.RawQuery),
		canonicalHeaders,
		signedHeadersStr,
		bodyHash,
	}, "\n")

	credentialScope := strings.Join([]string{dateShort, cfg.AWSRegion, cfg.AWSService, "aws4_request"}, "/")
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		dateLong,
		credentialScope,
		hex.EncodeToString(hashSHA256([]byte(canonicalRequest))),
	}, "\n")

	signingKey := hmacSHA256(
		hmacSHA256(
			hmacSHA256(
				hmacSHA256([]byte("AWS4"+cfg.AWSSecretKey), []byte(dateShort)),
				[]byte(cfg.AWSRegion),
			),
			[]byte(cfg.AWSService),
		),
		[]byte("aws4_request"),
	)
	signature := hex.EncodeToString(hmacSHA256(signingKey, []byte(stringToSign)))

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		cfg.AWSAccessKey, credentialScope, signedHeadersStr, signature,
	))
	return nil
}

func signedHeaderNames(headers http.Header) []string {
	seen := map[string]struct{}{"host": {}}
	for name := range headers {
		lower := strings.ToLower(name)
		if strings.HasPrefix(lower, "x-amz-") || lower == "content-type" {
			seen[lower] = struct{}{}
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func canonicalHeaderBlock(headers http.Header, names []string, host string) string {
	var out strings.Builder
	for _, name := range names {
		out.WriteString(name)
		out.WriteByte(':')
		if name == "host" {
			out.WriteString(canonicalHeaderValue(host))
		} else {
			values := headers.Values(http.CanonicalHeaderKey(name))
			for i, value := range values {
				if i > 0 {
					out.WriteByte(',')
				}
				out.WriteString(canonicalHeaderValue(value))
			}
		}
		out.WriteByte('\n')
	}
	return out.String()
}

func canonicalHeaderValue(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func isS3Service(service string) bool {
	return strings.EqualFold(strings.TrimSpace(service), "s3")
}

func unescapeAWSSegment(segment string) string {
	if decoded, err := url.PathUnescape(segment); err == nil {
		return decoded
	}
	return segment
}

func canonicalURIFor(service string, u *url.URL) string {
	if isS3Service(service) {
		if escaped := u.EscapedPath(); escaped != "" {
			segments := strings.Split(escaped, "/")
			for i, segment := range segments {
				segments[i] = awsEscapeQueryComponent(unescapeAWSSegment(segment))
			}
			return strings.Join(segments, "/")
		}
		return "/"
	}
	normalized := normalizeAWSPath(u.EscapedPath())
	if normalized == "/" {
		return "/"
	}
	segments := strings.Split(normalized, "/")
	for i, segment := range segments {
		segments[i] = awsEscapeQueryComponent(awsEscapeQueryComponent(unescapeAWSSegment(segment)))
	}
	return strings.Join(segments, "/")
}

func normalizeAWSPath(path string) string {
	if path == "" {
		return "/"
	}
	trailingSlash := strings.HasSuffix(path, "/")
	var segments []string
	for segment := range strings.SplitSeq(path, "/") {
		switch segment {
		case "", ".":
			continue
		case "..":
			if len(segments) > 0 {
				segments = segments[:len(segments)-1]
			}
		default:
			segments = append(segments, segment)
		}
	}
	if len(segments) == 0 {
		return "/"
	}
	normalized := "/" + strings.Join(segments, "/")
	if trailingSlash {
		normalized += "/"
	}
	return normalized
}

func payloadHash(req *http.Request) (string, error) {
	if req.Body == nil || req.Body == http.NoBody {
		return hex.EncodeToString(hashSHA256(nil)), nil
	}
	if req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			return "", err
		}
		defer body.Close()
		hasher := sha256.New()
		if _, err := io.Copy(hasher, body); err != nil {
			return "", err
		}
		return hex.EncodeToString(hasher.Sum(nil)), nil
	}

	head, err := io.ReadAll(io.LimitReader(req.Body, maxSignedPayloadBytes+1))
	if err != nil {
		return "", err
	}
	if int64(len(head)) <= maxSignedPayloadBytes {
		rest := req.Body
		_ = rest.Close()
		req.Body = io.NopCloser(bytes.NewReader(head))
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(head)), nil
		}
		req.ContentLength = int64(len(head))
		return hex.EncodeToString(hashSHA256(head)), nil
	}

	req.Body = struct {
		io.Reader
		io.Closer
	}{
		Reader: io.MultiReader(bytes.NewReader(head), req.Body),
		Closer: req.Body,
	}
	return unsignedPayload, nil
}

func hashSHA256(data []byte) []byte {
	h := sha256.Sum256(data)
	return h[:]
}

func hmacSHA256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}

func canonicalQueryString(raw string) string {
	if raw == "" {
		return ""
	}
	type kv struct{ name, value string }
	pairs := make([]kv, 0)
	for pair := range strings.SplitSeq(raw, "&") {
		if pair == "" {
			continue
		}
		var name, value string
		if before, after, ok := strings.Cut(pair, "="); ok {
			name = before
			value = after
		} else {
			name = pair
		}
		pairs = append(pairs, kv{
			name:  awsEscapeQueryComponent(decodeQueryComponent(name)),
			value: awsEscapeQueryComponent(decodeQueryComponent(value)),
		})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].name != pairs[j].name {
			return pairs[i].name < pairs[j].name
		}
		return pairs[i].value < pairs[j].value
	})
	var b strings.Builder
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(p.name)
		b.WriteByte('=')
		b.WriteString(p.value)
	}
	return b.String()
}

func decodeQueryComponent(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '+':
			b.WriteByte(' ')
		case c == '%' && i+2 < len(s) && isHexByte(s[i+1]) && isHexByte(s[i+2]):
			b.WriteByte(unhexByte(s[i+1])<<4 | unhexByte(s[i+2]))
			i += 2
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func awsEscapeQueryComponent(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexUpper(c >> 4))
		b.WriteByte(hexUpper(c & 0x0f))
	}
	return b.String()
}

func isHexByte(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func unhexByte(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	}
	return 0
}

func hexUpper(n byte) byte {
	if n < 10 {
		return '0' + n
	}
	return 'A' + (n - 10)
}

// ─── JWT bearer assertion (adapted from internal/api/auth/jwt_bearer.go
// ─── and oauth2_assertion.go) ────────────────────────────────────────────────

// JWTAssertionConfig contains the claims, key material, and algorithm for a JWT assertion.
type JWTAssertionConfig struct {
	JWTAlgorithm    string
	JWTPrivateKey   string
	JWTPayload      string
	JWTHeaders      string
	JWTExpiresIn    string
	JWTSecret       string
	JWTSecretBase64 bool
}

const defaultJWTAssertionAlgorithm = "HS256"

var jwtAlgorithms = map[string]bool{
	"HS256": true, "HS384": true, "HS512": true,
	"RS256": true, "RS384": true, "RS512": true,
	"PS256": true, "PS384": true, "PS512": true,
	"ES256": true, "ES384": true, "ES512": true,
}

// JWTAssertionAlgorithm returns the normalized algorithm, defaulting to HS256.
func JWTAssertionAlgorithm(cfg JWTAssertionConfig) string {
	algorithm := strings.ToUpper(strings.TrimSpace(cfg.JWTAlgorithm))
	if algorithm == "" {
		return defaultJWTAssertionAlgorithm
	}
	return algorithm
}

// SignJWTAssertion creates a signed JWT bearer assertion at now.
func SignJWTAssertion(cfg JWTAssertionConfig, now time.Time) (string, error) {
	algorithm := JWTAssertionAlgorithm(cfg)
	if !jwtAlgorithms[algorithm] {
		return "", fmt.Errorf("jwt: unsupported algorithm %q", algorithm)
	}

	header, err := jwtJSONObject(cfg.JWTHeaders, "header")
	if err != nil {
		return "", err
	}
	header["alg"] = algorithm
	if _, ok := header["typ"]; !ok {
		header["typ"] = "JWT"
	}

	claims, err := jwtJSONObject(cfg.JWTPayload, "payload")
	if err != nil {
		return "", err
	}
	if lifetime := strings.TrimSpace(cfg.JWTExpiresIn); lifetime != "" {
		seconds, parseErr := strconv.ParseInt(lifetime, 10, 64)
		if parseErr != nil || seconds <= 0 {
			return "", fmt.Errorf("jwt: expires in must be a positive number of seconds, got %q", lifetime)
		}
		if _, ok := claims["iat"]; !ok {
			claims["iat"] = now.Unix()
		}
		if _, ok := claims["exp"]; !ok {
			claims["exp"] = now.Add(time.Duration(seconds) * time.Second).Unix()
		}
	}

	var hmacKey []byte
	var signer crypto.PrivateKey
	if strings.HasPrefix(algorithm, "HS") {
		hmacKey, err = jwtSecretBytes(cfg)
		if err != nil {
			return "", err
		}
	} else {
		if strings.TrimSpace(cfg.JWTPrivateKey) == "" {
			return "", fmt.Errorf("jwt: %s requires a private key in PEM form", algorithm)
		}
		key, _, parseErr := parsePrivateKeyPEM(cfg.JWTPrivateKey)
		if parseErr != nil {
			return "", fmt.Errorf("jwt: %w", parseErr)
		}
		signer = key
	}

	token, err := signJWTWithHeader(header, claims, algorithm, hmacKey, signer)
	if err != nil {
		return "", fmt.Errorf("jwt: %w", err)
	}
	return token, nil
}

func jwtJSONObject(text, label string) (map[string]any, error) {
	out := map[string]any{}
	if strings.TrimSpace(text) == "" {
		return out, nil
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(text)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("jwt: %s is not valid JSON: %w", label, err)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("jwt: %s must be a JSON object", label)
	}
	return object, nil
}

func jwtSecretBytes(cfg JWTAssertionConfig) ([]byte, error) {
	if cfg.JWTSecret == "" {
		return nil, fmt.Errorf("jwt: %s requires a secret", JWTAssertionAlgorithm(cfg))
	}
	if !cfg.JWTSecretBase64 {
		return []byte(cfg.JWTSecret), nil
	}
	secret := strings.TrimSpace(cfg.JWTSecret)
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if decoded, err := encoding.DecodeString(secret); err == nil {
			return decoded, nil
		}
	}
	return nil, fmt.Errorf("jwt: secret is marked as base64 but is not valid base64")
}

func parsePrivateKeyPEM(pemData string) (crypto.PrivateKey, string, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(pemData)))
	if block == nil {
		return nil, "", fmt.Errorf("private key is not valid PEM")
	}
	if strings.Contains(block.Type, "ENCRYPTED") {
		return nil, "", fmt.Errorf("encrypted private keys are not supported — decrypt the key first")
	}

	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, "RS256", nil
	}
	if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return key, ecdsaAlgorithm(key), nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, "", fmt.Errorf("could not parse private key: %w", err)
	}
	switch key := parsed.(type) {
	case *rsa.PrivateKey:
		return key, "RS256", nil
	case *ecdsa.PrivateKey:
		return key, ecdsaAlgorithm(key), nil
	default:
		return nil, "", fmt.Errorf("unsupported private key type %T (RSA and ECDSA are supported)", parsed)
	}
}

func ecdsaAlgorithm(key *ecdsa.PrivateKey) string {
	switch key.Curve.Params().BitSize {
	case 384:
		return "ES384"
	case 521:
		return "ES512"
	default:
		return "ES256"
	}
}

func signJWTWithHeader(header, claims map[string]any, algorithm string, hmacKey []byte, signer crypto.PrivateKey) (string, error) {
	headerJSON, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)

	newHash, cryptoHash, err := jwtHash(algorithm)
	if err != nil {
		return "", err
	}
	hashFn := newHash()
	hashFn.Write([]byte(signingInput))
	digest := hashFn.Sum(nil)

	var signature []byte
	switch {
	case strings.HasPrefix(algorithm, "HS"):
		if len(hmacKey) == 0 {
			return "", fmt.Errorf("algorithm %s requires a shared secret", algorithm)
		}
		mac := hmac.New(newHash, hmacKey)
		mac.Write([]byte(signingInput))
		signature = mac.Sum(nil)
	case strings.HasPrefix(algorithm, "RS"):
		key, ok := signer.(*rsa.PrivateKey)
		if !ok {
			return "", fmt.Errorf("algorithm %s requires an RSA private key", algorithm)
		}
		signature, err = rsa.SignPKCS1v15(rand.Reader, key, cryptoHash, digest)
		if err != nil {
			return "", fmt.Errorf("failed to sign token: %w", err)
		}
	case strings.HasPrefix(algorithm, "PS"):
		key, ok := signer.(*rsa.PrivateKey)
		if !ok {
			return "", fmt.Errorf("algorithm %s requires an RSA private key", algorithm)
		}
		signature, err = rsa.SignPSS(rand.Reader, key, cryptoHash, digest, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash, Hash: cryptoHash})
		if err != nil {
			return "", fmt.Errorf("failed to sign token: %w", err)
		}
	case strings.HasPrefix(algorithm, "ES"):
		key, ok := signer.(*ecdsa.PrivateKey)
		if !ok {
			return "", fmt.Errorf("algorithm %s requires an ECDSA private key", algorithm)
		}
		r, s, signErr := ecdsa.Sign(rand.Reader, key, digest)
		if signErr != nil {
			return "", fmt.Errorf("failed to sign token: %w", signErr)
		}
		byteLen := (key.Curve.Params().BitSize + 7) / 8
		signature = append(padBigInt(r, byteLen), padBigInt(s, byteLen)...)
	default:
		return "", fmt.Errorf("unsupported signing algorithm %q", algorithm)
	}

	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func jwtHash(algorithm string) (func() hash.Hash, crypto.Hash, error) {
	switch {
	case strings.HasSuffix(algorithm, "256"):
		return sha256.New, crypto.SHA256, nil
	case strings.HasSuffix(algorithm, "384"):
		return sha512.New384, crypto.SHA384, nil
	case strings.HasSuffix(algorithm, "512"):
		return sha512.New, crypto.SHA512, nil
	default:
		return nil, 0, fmt.Errorf("unsupported signing algorithm %q", algorithm)
	}
}

func padBigInt(v *big.Int, size int) []byte {
	buf := make([]byte, size)
	v.FillBytes(buf)
	return buf
}
