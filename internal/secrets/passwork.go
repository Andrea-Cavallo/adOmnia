package secrets

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type passworkProvider struct {
	config      Config
	credentials Credentials
	env         Environment
	client      *http.Client
	device      *PassworkDevice
}

type passworkResponse struct {
	Format       string               `json:"format"`
	Content      string               `json:"content"`
	Errors       []any                `json:"errors"`
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Language     string               `json:"language"`
	AccessToken  string               `json:"accessToken"`
	RefreshToken string               `json:"refreshToken"`
	Items        []passworkSearchItem `json:"items"`
	Keys         struct {
		PrivateEncrypted string `json:"privateEncrypted"`
	} `json:"keys"`
	IsDeleted               bool    `json:"isDeleted"`
	VaultMasterKeyEncrypted string  `json:"vaultMasterKeyEncrypted"`
	KeyEncrypted            string  `json:"keyEncrypted"`
	PasswordEncrypted       string  `json:"passwordEncrypted"`
	Login                   *string `json:"login"`
	Customs                 []struct {
		Name  *string `json:"name"`
		Type  string  `json:"type"`
		Value *string `json:"value"`
	} `json:"customs"`
}

func newPassworkProvider(config Config, credentials Credentials, env Environment) (*passworkProvider, error) {
	address, err := NormalizePassworkAddress(config.Address)
	if err != nil {
		return nil, newError(KindInvalidRef, config.ID, "Passwork address %s", err)
	}
	if config.Auth.Method != "token" && config.Auth.Method != "token-master-key" {
		return nil, newError(KindInvalidRef, config.ID, "Passwork auth.method must be token or token-master-key")
	}
	config.Address = address
	if config.Timeout == 0 {
		config.Timeout = DefaultTimeout
	}
	transport := newProviderTransport(func(t *http.Transport) {
		t.IdleConnTimeout = 90 * time.Second
	})
	client := &http.Client{
		Timeout:       config.Timeout,
		Transport:     transport,
		CheckRedirect: noRedirects,
	}
	return &passworkProvider{config: config, credentials: credentials, env: env, client: client}, nil
}

func (p *passworkProvider) auth() (passworkAuth, error) {
	if p.env.PassworkCLI {
		host, ok := p.env.Getenv("PASSWORK_HOST")
		origin, err := NormalizePassworkAddress(host)
		if !ok || err != nil || origin != p.config.Address {
			return passworkAuth{}, newError(KindUntrusted, p.config.ID, "PASSWORK_HOST must match the configured Passwork HTTPS address")
		}
	}
	var auth passworkAuth
	if p.device != nil {
		auth.PassworkCredentials = p.device.Read()
	}
	read := func(deviceName, envName, label string, saved string) (string, error) {
		name, lookup := deviceName, p.credentials
		if p.env.PassworkCLI {
			name, lookup = envName, p.env.Getenv
		}
		value, ok := saved, true
		if p.device == nil {
			value, ok = lookup(name)
		}
		if !ok || value == "" {
			return "", newError(KindNotAuthenticated, p.config.ID, "missing Passwork %s (%s)", label, name)
		}
		if problem := CredentialProblem(deviceName, value); problem != "" {
			return "", newError(KindNotAuthenticated, p.config.ID, "Passwork %s (%s) %s", label, name, problem)
		}
		return value, nil
	}
	var err error
	auth.AccessToken, err = read("passworkToken", "PASSWORK_TOKEN", "access token", auth.AccessToken)
	if err != nil {
		return passworkAuth{}, err
	}
	if problem := CredentialProblem("passworkRefreshToken", auth.RefreshToken); problem != "" {
		return passworkAuth{}, newError(KindNotAuthenticated, p.config.ID, "Passwork refresh token %s", problem)
	}
	if p.config.Auth.Method == "token-master-key" {
		auth.MasterKey, err = read("passworkMasterKey", "PASSWORK_MASTER_KEY", "master key", auth.MasterKey)
		if err != nil {
			return passworkAuth{}, err
		}
	}
	return auth, nil
}

func (p *passworkProvider) call(ctx context.Context, auth PassworkCredentials, path string, body []byte) (*passworkResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, transportError(p.config.ID, err)
	}
	method := http.MethodGet
	var payload io.Reader
	if body != nil {
		method, payload = http.MethodPost, bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.config.Address+"/api/v1/"+path, payload)
	if err != nil {
		return nil, newError(KindInvalidRef, p.config.ID, "invalid Passwork address or item ID")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Response-Format", "raw")
	req.Header.Set("Authorization", "Bearer "+auth.AccessToken)
	if p.config.Auth.Method == "token-master-key" {
		req.Header.Set("X-Master-Key-Hash", passworkMasterKeyHash(auth.MasterKey))
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, p.transportError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, newError(KindUnavailable, p.config.ID, "Passwork redirect refused, check the server address")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxVaultResponseBytes+1))
	if err != nil {
		return nil, p.transportError(ctx, err)
	}
	if len(data) > maxVaultResponseBytes {
		return nil, newError(KindUnavailable, p.config.ID, "Passwork response exceeds the size limit")
	}
	if err := ctx.Err(); err != nil {
		return nil, transportError(p.config.ID, err)
	}
	return p.response(resp.StatusCode, data)
}

func (p *passworkProvider) transportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return transportError(p.config.ID, ctx.Err())
	}
	var cert *tls.CertificateVerificationError
	var network net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return transportError(p.config.ID, context.Canceled)
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return transportError(p.config.ID, context.DeadlineExceeded)
	case errors.As(err, &cert):
		return newError(KindUnavailable, p.config.ID, "Passwork TLS certificate verification failed")
	default:
		return newError(KindUnavailable, p.config.ID, "could not complete the connection to Passwork")
	}
}

func decodePassworkResponse(data []byte) *passworkResponse {
	for depth := 0; depth <= 1; depth++ {
		var result *passworkResponse
		if !utf8.Valid(data) || json.Unmarshal(data, &result) != nil || result == nil {
			return nil
		}
		switch result.Format {
		case "", "raw":
			return result
		case "base64":
			if depth != 0 {
				return nil
			}
			if len(result.Errors) != 0 {
				return result
			}
			var err error
			data, err = decodePassworkBase64(result.Content)
			if err != nil {
				return nil
			}
		default:
			return nil
		}
	}
	return nil
}

func (p *passworkProvider) response(status int, data []byte) (*passworkResponse, error) {
	id := p.config.ID
	switch {
	case status == http.StatusForbidden:
		return nil, newError(KindForbidden, id, "Passwork denied access")
	case status == http.StatusNotFound:
		return nil, newError(KindNotFound, id, "not found in Passwork")
	case status == http.StatusTooManyRequests:
		return nil, newError(KindUnavailable, id, "Passwork rate limit reached (HTTP 429)")
	case status >= 500:
		return nil, newError(KindUnavailable, id, "Passwork server error (HTTP %d)", status)
	}
	result := decodePassworkResponse(data)
	if result != nil {
		for _, issue := range result.Errors {
			code, _ := issue.(string)
			if fields, ok := issue.(map[string]any); ok {
				code, _ = fields["code"].(string)
			}
			switch code {
			case "accessTokenExpired":
				if status == http.StatusUnauthorized {
					return nil, errPassworkExpired
				}
				return nil, newError(KindNotAuthenticated, id, "the Passwork access token has expired")
			case "refreshTokenExpired", "refreshTokenRevoked", "refreshTokenInvalid", "invalidRefreshToken":
				return nil, newError(KindNotAuthenticated, id, "Passwork rejected the refresh token")
			case "accessTokenRevoked", "accessTokenInvalid", "invalidAccessToken":
				return nil, newError(KindNotAuthenticated, id, "Passwork rejected the access token")
			}
		}
	}
	switch {
	case status == http.StatusUnauthorized:
		return nil, newError(KindNotAuthenticated, id, "Passwork authentication failed, check the access token")
	case status != http.StatusOK:
		return nil, newError(KindUnavailable, id, "unexpected Passwork status (HTTP %d)", status)
	case result == nil || len(result.Errors) > 0:
		return nil, newError(KindUnavailable, id, "unexpected Passwork response")
	}
	return result, nil
}

func (p *passworkProvider) privateKey(ctx context.Context, auth *passworkAuth) (*rsa.PrivateKey, error) {
	result, err := p.request(ctx, auth, "users/keys", nil)
	if err != nil {
		return nil, err
	}
	return p.decodePrivateKey(ctx, auth, result)
}

func (p *passworkProvider) decodePrivateKey(ctx context.Context, auth *passworkAuth, result *passworkResponse) (*rsa.PrivateKey, error) {
	if result.Keys.PrivateEncrypted == "" {
		return nil, newError(KindUnavailable, p.config.ID, "Passwork client-side encryption may not be enabled")
	}
	data, err := decryptPassworkAES(result.Keys.PrivateEncrypted, auth.MasterKey)
	if errors.Is(err, errPassworkPolicy) {
		return nil, newError(KindUnavailable, p.config.ID, "%s", errPassworkPolicy)
	}
	var key *rsa.PrivateKey
	if err == nil {
		defer clear(data)
		key, err = parsePassworkRSAPrivateKey(data)
	}
	if ctx.Err() != nil {
		return nil, transportError(p.config.ID, ctx.Err())
	}
	if err != nil {
		return nil, newError(KindNotAuthenticated, p.config.ID, "Passwork authentication failed, check the master key")
	}
	return key, nil
}

func (p *passworkProvider) Check(ctx context.Context) (Status, error) {
	ctx, cancel := context.WithTimeout(ctx, p.config.CallTimeout())
	defer cancel()
	if err := ctx.Err(); err != nil {
		return Status{}, transportError(p.config.ID, err)
	}
	auth, err := p.auth()
	if err != nil {
		return Status{}, err
	}
	user, err := p.request(ctx, &auth, "users/info", nil)
	if err != nil {
		return Status{}, err
	}
	if p.config.Auth.Method == "token-master-key" {
		if user.Keys.PrivateEncrypted == "" {
			_, err = p.privateKey(ctx, &auth)
		} else {
			_, err = p.decodePrivateKey(ctx, &auth, user)
		}
		if err != nil {
			return Status{}, err
		}
	}
	if strings.TrimSpace(user.ID) == "" {
		return Status{}, newError(KindUnavailable, p.config.ID, "unexpected Passwork account response")
	}
	if err := p.observe(user.Language, nil); err != nil {
		return Status{}, err
	}
	return Status{Detail: "Connected to Passwork"}, nil
}

func ValidatePassworkItemID(id string) error {
	if id == "" || id == "." || id == ".." || !utf8.ValidString(id) || strings.ContainsAny(id, "/\\%?#") ||
		strings.IndexFunc(id, asciiSpaceOrControl) >= 0 || strings.IndexFunc(id, unicode.IsSpace) >= 0 {
		return errors.New("use a single Passwork item ID without a URL, path or whitespace")
	}
	return nil
}

func validatePassworkPath(provider, path, version string) error {
	if version != "" {
		return newError(KindInvalidRef, provider, "Passwork does not support a version")
	}
	if err := ValidatePassworkItemID(path); err != nil {
		return newError(KindInvalidRef, provider, "%s", err)
	}
	return nil
}

func (p *passworkProvider) Fetch(ctx context.Context, path, version string) (Secret, error) {
	if err := validatePassworkPath(p.config.ID, path, version); err != nil {
		return Secret{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, p.config.CallTimeout())
	defer cancel()
	if err := ctx.Err(); err != nil {
		return Secret{}, transportError(p.config.ID, err)
	}
	auth, err := p.auth()
	if err != nil {
		return Secret{}, err
	}
	var key *rsa.PrivateKey
	if p.config.Auth.Method == "token-master-key" {
		key, err = p.privateKey(ctx, &auth)
		if err != nil {
			return Secret{}, err
		}
	}
	item, err := p.request(ctx, &auth, "items/"+url.PathEscape(path), nil)
	if err != nil {
		return Secret{}, err
	}
	if item.ID != path {
		return Secret{}, newError(KindUnavailable, p.config.ID, "unexpected Passwork item ID")
	}
	if item.IsDeleted {
		return Secret{}, newError(KindNotFound, p.config.ID, "not found in Passwork")
	}
	secret, err := p.itemSecret(item, key)
	if ctx.Err() != nil {
		return Secret{}, transportError(p.config.ID, ctx.Err())
	}
	if err == nil {
		secret.ItemName = passworkLabel(item.Name)
		if err := p.observe("", []Entry{{Name: secret.ItemName, Path: path}}); err != nil {
			return Secret{}, err
		}
	}
	return secret, err
}

func passworkPlaintext(encoded string) (string, error) {
	data, err := decodePassworkBase64(encoded)
	if err != nil || !utf8.Valid(data) {
		return "", errPassworkCrypto
	}
	return string(data), nil
}

func (p *passworkProvider) itemSecret(item *passworkResponse, privateKey *rsa.PrivateKey) (Secret, error) {
	decode := passworkPlaintext
	if p.config.Auth.Method == "token-master-key" {
		if item.VaultMasterKeyEncrypted == "" || item.KeyEncrypted == "" {
			return Secret{}, newError(KindUnavailable, p.config.ID, "Passwork item is missing required encryption data")
		}
		vaultKey, err := decryptPassworkVaultKey(item.VaultMasterKeyEncrypted, privateKey)
		if err != nil {
			return Secret{}, newError(KindUnavailable, p.config.ID, "%s", errPassworkCrypto)
		}
		itemKey, err := decryptPassworkAESString(item.KeyEncrypted, vaultKey)
		if err != nil || itemKey == "" {
			return Secret{}, newError(KindUnavailable, p.config.ID, "%s", errPassworkCrypto)
		}
		decode = func(encoded string) (string, error) {
			return decryptPassworkAESString(encoded, itemKey)
		}
	} else if item.KeyEncrypted != "" || item.VaultMasterKeyEncrypted != "" {
		return Secret{}, newError(KindUnavailable, p.config.ID, "switch the Passwork authentication method to token-master-key")
	}
	fields := make(map[string]string)
	if item.Login != nil && *item.Login != "" {
		fields["login"] = *item.Login
	}
	if item.PasswordEncrypted != "" {
		password, err := decode(item.PasswordEncrypted)
		if err != nil {
			return Secret{}, newError(KindUnavailable, p.config.ID, "%s", errPassworkCrypto)
		}
		if password != "" {
			fields["password"] = password
		}
	}
	for _, custom := range item.Customs {
		kind, err := decode(custom.Type)
		if err != nil || kind == "" {
			return Secret{}, newError(KindUnavailable, p.config.ID, "%s", errPassworkCrypto)
		}
		if kind != "text" && kind != "password" {
			continue
		}
		if custom.Name == nil || custom.Value == nil {
			return Secret{}, newError(KindUnavailable, p.config.ID, "%s", errPassworkCrypto)
		}
		name, err := decode(*custom.Name)
		if err != nil {
			return Secret{}, newError(KindUnavailable, p.config.ID, "%s", errPassworkCrypto)
		}
		_, duplicate := fields[name]
		if duplicate || name == "password" || name == "login" || name == "" || strings.TrimSpace(name) != name ||
			strings.IndexFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) >= 0 {
			return Secret{}, newError(KindInvalidRef, p.config.ID, "invalid or duplicate field name, rename the field in Passwork")
		}
		value, err := decode(*custom.Value)
		if err != nil {
			return Secret{}, newError(KindUnavailable, p.config.ID, "%s", errPassworkCrypto)
		}
		fields[name] = value
	}
	return Secret{Fields: fields, RequireField: true}, nil
}
