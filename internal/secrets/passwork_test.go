package secrets

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const (
	passworkTestToken   = "private-access-token"
	passworkTestMaster  = "private-master-key"
	passworkTestAddress = "https://passwork.example.test"
	passworkInfoPath    = "/api/v1/users/info"
	passworkKeysPath    = "/api/v1/users/keys"
	passworkItemsPath   = "/api/v1/items/"
)

func passworkRaw(method string) map[string]any {
	return map[string]any{
		"id": "pw", "type": "passwork", "address": passworkTestAddress, "auth": map[string]any{"method": method},
	}
}

func passworkTestConfig(t *testing.T, method string) Config {
	t.Helper()
	return mustProvider(t, passworkRaw(method))
}

func passworkJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func passworkB64(value string) string {
	return base64.StdEncoding.EncodeToString([]byte(value))
}

func passworkEnvelope(body string) string {
	return `{"format":"base64","content":"` + passworkB64(body) + `"}`
}

func requirePassworkError(t *testing.T, err error, kind Kind, contains string) {
	t.Helper()
	var typed *Error
	if !errors.As(err, &typed) || typed.Kind != kind || !strings.Contains(err.Error(), contains) {
		t.Fatalf("want %s containing %q, got %v", kind, contains, err)
	}
	for _, secret := range []string{passworkTestToken, passworkTestMaster, passworkMasterKeyHash(passworkTestMaster), "private-response", "private-plaintext", "vault-secret", "item-secret", "PRIVATE KEY", "Salted__", passworkTestAddress} {
		if strings.Contains(err.Error(), secret) {
			t.Fatal("sensitive content leaked in an error")
		}
	}
}

func TestPassworkAddress(t *testing.T) {
	for raw, expected := range map[string]string{
		"HTTPS://PassWork.Example.Test:443/": passworkTestAddress,
		"https://Passwork.Example.Test:0443": passworkTestAddress,
		"https://LOCALHOST/":                 "https://localhost",
		"https://private-vault:8443/":        "https://private-vault:8443",
		"https://[2001:DB8::0001]:443/":      "https://[2001:db8::1]",
		"https://[::1]:1/":                   "https://[::1]:1",
		"https://192.0.2.1:65535":            "https://192.0.2.1:65535",
	} {
		if got, err := NormalizePassworkAddress(raw); err != nil || got != expected || PassworkAddressProblem(raw) != "" {
			t.Errorf("NormalizePassworkAddress(%q) = %q, %v", raw, got, err)
		}
	}
	for _, raw := range []string{
		"", "/relative", "http://host", "ftp://host", "https:", "https://", "https:///host", "https://:443",
		"https://u:private-response@host", "https://@host", "https://host?", "https://host#", "https://host/#private-response",
		"https://host/?private-response", "https://host/api", "https://host/.", "https://host//", "https://host/%2F", "https://%68ost",
		"https://host\\other", " https://host", "https://ho st", "https://host ", "https://host\t", "https://host\n", "https://host\r",
		"https://host\x1f", "https://host\x00", "https://host\x7f", "https://-host", "https://host-", "https://ho_st", "https://.host",
		"https://host.", "https://a..b", "https://" + strings.Repeat("a", 64) + ".test", "https://" + strings.Repeat("abcd.", 51) + "test",
		"https://host:0", "https://host:65536", "https://host:-1", "https://host:+2", "https://host:", "https://host:abc",
		"https://host:443:443", "https://::1", "https://2001:db8::1:443", "https://[host]", "https://[127.0.0.1]", "https://[::1",
		"https://[fe80::1%25zone]", "https://127.1", "https://127.0.0.01", "https://0x7f000001", "https://0x7f.0.0.1", "https://256.1.1.1",
	} {
		origin, err := NormalizePassworkAddress(raw)
		problem := PassworkAddressProblem(raw)
		if origin != "" || err == nil || problem == "" || strings.Contains(problem, "private-response") || raw != "" && strings.Contains(err.Error(), raw) {
			t.Errorf("unsafe or accepted origin %q, got %q, %v", raw, origin, err)
		}
		item := passworkRaw("token")
		item["address"] = raw
		if _, err := ParseConfig(item); err == nil || strings.Contains(err.Error(), "private-response") {
			t.Errorf("ParseConfig accepted or exposed invalid address %q", raw)
		}
	}
}

func TestPassworkConfig(t *testing.T) {
	raw := passworkRaw("token")
	base := mustProvider(t, raw)
	if base.CacheTTL != 5*time.Minute || base.Timeout != 10*time.Second {
		t.Fatal("wrong defaults")
	}
	raw["address"] = "HTTPS://PASSWORK.Example.Test:443/"
	if normalized := mustProvider(t, raw); normalized.Address != base.Address || normalized.Hash() != base.Hash() {
		t.Fatal("equivalent origins differ")
	}
	raw["address"] = passworkTestAddress + ":8443"
	if mustProvider(t, raw).Hash() == base.Hash() || passworkTestConfig(t, "token-master-key").Hash() == base.Hash() {
		t.Fatal("different destination or method did not change trust")
	}
	if configs, problems := ParseConfigs([]map[string]any{raw, raw}); len(configs) != 1 || len(problems) != 1 {
		t.Fatal("duplicate id accepted")
	}
	for _, tc := range []struct {
		key  string
		bad  []any
		good []any
	}{
		{"id", []any{"", "PW", "-pw", strings.Repeat("p", 65)}, []any{"a-b_1", strings.Repeat("p", 64)}},
		{"name", []any{"a\nb", strings.Repeat("n", 81)}, []any{strings.Repeat("界", 80)}},
		{"cacheTtl", []any{-1, "-1s", "24h1s", "private-response", "18446744074", math.NaN(), math.Inf(1)}, []any{0, float64(60), "1m", "5m", "24h", "session"}},
		{"timeout", []any{0, "0s", "601s", "session", "private-response"}, []any{"1s", "10m", 15}},
		{"auth", []any{nil, "token", map[string]any{}, map[string]any{"method": " token "}, map[string]any{"method": "private-response"}}, nil},
	} {
		for _, bad := range tc.bad {
			item := passworkRaw("token")
			item[tc.key] = bad
			if _, err := ParseConfig(item); err == nil || strings.Contains(err.Error(), "private-response") {
				t.Errorf("unsafe or accepted %s: %v", tc.key, err)
			}
		}
		for _, good := range tc.good {
			item := passworkRaw("token")
			item[tc.key] = good
			mustProvider(t, item)
		}
	}
}

func TestPassworkYAMLWhitelist(t *testing.T) {
	for _, key := range []string{"token", "masterKey", "passworkToken", "passworkRefreshToken", "passworkMasterKey", "password", "refreshToken", "command", "bin", "skipTlsVerify", "caCert", "endpoint", "namespace", "extra"} {
		for _, nested := range []bool{false, true} {
			item := passworkRaw("token-master-key")
			target := item
			if nested {
				target = item["auth"].(map[string]any)
			}
			target[key] = "private-response"
			_, err := ParseConfig(item)
			if err == nil || strings.Contains(err.Error(), "private-response") {
				t.Fatalf("unsafe or accepted %s", key)
			}
			clean := SanitizeRawConfig(item)
			if !reflect.DeepEqual(clean, passworkRaw("token-master-key")) || target[key] != "private-response" {
				t.Fatalf("unsafe projection or changed input for %s", key)
			}
		}
	}
	for _, key := range []string{"id", "name", "address", "auth", "cacheTtl", "timeout", "method"} {
		item := passworkRaw("token")
		target := item
		if key == "method" {
			target = item["auth"].(map[string]any)
		}
		target[key] = map[string]any{"token": "private-response"}
		_, err := ParseConfig(item)
		if err == nil || strings.Contains(err.Error(), "private-response") || strings.Contains(passworkJSON(t, SanitizeRawConfig(item)), "private-response") {
			t.Errorf("unsafe nested value in %s", key)
		}
	}
	item := passworkRaw("token")
	item["address"] = "https://user:private-response@host"
	item["auth"] = map[string]any{"method": "private-response"}
	item["type"] = " passwork "
	item["skipTlsVerify"] = false
	if strings.Contains(passworkJSON(t, SanitizeRawConfig(item)), "private-response") {
		t.Fatal("invalid address or auth leaked")
	}
	item = passworkRaw("token")
	item["timeout"], item["cacheTtl"], item["name"] = "5s", 0, "Passwork"
	if !reflect.DeepEqual(SanitizeRawConfig(item), item) {
		t.Fatal("lost safe settings")
	}
	item = map[string]any{"type": "command", "command": []string{"example"}}
	if !reflect.DeepEqual(SanitizeRawConfig(item), item) {
		t.Fatal("changed another provider")
	}
}

func TestPassworkCredentialValidation(t *testing.T) {
	for _, name := range []string{"passworkToken", "passworkRefreshToken", "passworkMasterKey"} {
		for _, value := range []string{"", "valid-key", strings.Repeat("x", 16384)} {
			if problem := CredentialProblem(name, value); problem != "" {
				t.Errorf("valid %s rejected: %s", name, problem)
			}
		}
		for _, value := range []string{" token", "token ", "a b", "a\tb", "\rtoken", "token\n", "a\x00b", "a\x1fb", "a\x7fb", strings.Repeat("x", 16385)} {
			if problem := CredentialProblem(name, value); problem == "" || strings.Contains(problem, value) {
				t.Errorf("invalid %s accepted or exposed", name)
			}
		}
	}
}

type passworkTransport func(*http.Request) (*http.Response, error)

func (f passworkTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func passworkBaseTransport(t *testing.T, client *http.Client) *http.Transport {
	t.Helper()
	switch transport := client.Transport.(type) {
	case *providerTransport:
		base, err := transport.current()
		if err != nil {
			t.Fatalf("current provider transport: %v", err)
		}
		return base
	case *http.Transport:
		return transport
	default:
		t.Fatalf("unexpected Passwork transport %T", client.Transport)
		return nil
	}
}

func passworkHTTP(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func newPassworkTestProvider(t *testing.T, config Config, credentials Credentials, env Environment) *passworkProvider {
	t.Helper()
	if credentials == nil {
		credentials = func(name string) (string, bool) {
			switch name {
			case "passworkToken":
				return passworkTestToken, true
			case "passworkMasterKey":
				if config.Auth.Method == "token-master-key" {
					return passworkTestMaster, true
				}
			}
			panic("unexpected Passwork credential")
		}
	}
	provider, err := NewProvider(config, credentials, env)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := provider.(Lister); !ok {
		t.Fatal("missing Passwork search support")
	}
	if _, ok := provider.(Associator); ok {
		t.Fatal("unexpected association support")
	}
	return provider.(*passworkProvider)
}

func TestPassworkPreflight(t *testing.T) {
	for _, tc := range []struct {
		cli                 bool
		host, token, master string
		kind                Kind
		missing             string
	}{
		{true, "", passworkTestToken, passworkTestMaster, KindUntrusted, "PASSWORK_HOST"},
		{true, "http://host", passworkTestToken, passworkTestMaster, KindUntrusted, "PASSWORK_HOST"},
		{true, passworkTestAddress + ":8443", passworkTestToken, passworkTestMaster, KindUntrusted, "PASSWORK_HOST"},
		{true, "https://another.test", passworkTestToken, passworkTestMaster, KindUntrusted, "PASSWORK_HOST"},
		{true, passworkTestAddress, "", passworkTestMaster, KindNotAuthenticated, "PASSWORK_TOKEN"},
		{true, passworkTestAddress, passworkTestToken, "", KindNotAuthenticated, "PASSWORK_MASTER_KEY"},
		{true, passworkTestAddress, passworkTestToken + "\n", passworkTestMaster, KindNotAuthenticated, "PASSWORK_TOKEN"},
		{false, "", "", "", KindNotAuthenticated, "passworkToken"},
		{false, "", "", passworkTestMaster, KindNotAuthenticated, "passworkToken"},
		{false, "", passworkTestToken, "", KindNotAuthenticated, "passworkMasterKey"},
		{false, "", passworkTestToken, " \t" + passworkTestMaster, KindNotAuthenticated, "passworkMasterKey"},
	} {
		env := Environment{PassworkCLI: tc.cli, Getenv: func(name string) (string, bool) {
			if !tc.cli {
				t.Fatal("desktop read the environment")
			}
			value, ok := map[string]string{"PASSWORK_HOST": tc.host, "PASSWORK_TOKEN": tc.token, "PASSWORK_MASTER_KEY": tc.master}[name]
			return value, ok && value != ""
		}}
		p := newPassworkTestProvider(t, passworkTestConfig(t, "token-master-key"), func(name string) (string, bool) {
			if tc.cli {
				t.Fatal("CLI read device credentials")
			}
			value, ok := map[string]string{"passworkToken": tc.token, "passworkMasterKey": tc.master}[name]
			return value, ok && value != ""
		}, env)
		p.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("network reached without complete credentials and host authorization")
			return nil, nil
		})
		_, err := p.Check(t.Context())
		requirePassworkError(t, err, tc.kind, tc.missing)
		_, err = p.Fetch(t.Context(), "item", "")
		requirePassworkError(t, err, tc.kind, tc.missing)
	}
}

func TestPassworkRefBeforeNetwork(t *testing.T) {
	config := passworkTestConfig(t, "token")
	p := newPassworkTestProvider(t, config, func(string) (string, bool) { t.Fatal("credentials read for invalid reference"); return "", false }, Environment{})
	resolver := NewResolver(&fakeSource{configs: []Config{config}}, Environment{})
	for _, path := range []string{"", ".", "..", "https://host/id", "custom://host", "a/b", "a\\b", "a%2fb", "a?b", "a#b", "a b", "a\tb", "a\u2003b", "a\x01b", "a\x7fb", "a\nb", "\xff"} {
		if ValidatePassworkItemID(path) == nil {
			t.Errorf("accepted %q", path)
		}
		_, err := p.Fetch(t.Context(), path, "")
		requirePassworkError(t, err, KindInvalidRef, "item ID")
		_, err = resolver.Value(t.Context(), "ws", Ref{Provider: "pw", Path: path, Field: "password"})
		requirePassworkError(t, err, KindInvalidRef, "item ID")
	}
	_, err := p.Fetch(t.Context(), "id", "version")
	requirePassworkError(t, err, KindInvalidRef, "version")
	for _, ref := range []Ref{{Provider: "pw", Path: "id"}, {Provider: "pw", Path: "id", Field: " "}, {Provider: "pw", Path: "id", Field: "login", Version: "v"}} {
		_, err = resolver.Value(t.Context(), "ws", ref)
		requirePassworkError(t, err, KindInvalidRef, "")
	}
	if len(resolver.instances) != 0 || ValidateRefForConfig(Config{Type: TypeEnv}, Ref{}) != nil {
		t.Fatal("invalid reference reached a provider or affected another type")
	}
	p = newPassworkTestProvider(t, config, nil, Environment{})
	for _, id := range []string{"0", "000123", "a", "a.b", "id@1", "a:b", "ключ+!&"} {
		if err := ValidatePassworkItemID(id); err != nil {
			t.Fatal(err)
		}
		p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.RequestURI() != passworkItemsPath+url.PathEscape(id) {
				t.Fatal("incorrect item path")
			}
			return passworkHTTP(200, passworkJSON(t, map[string]string{"id": id})), nil
		})
		if _, err := p.Fetch(t.Context(), id, ""); err != nil {
			t.Fatal(err)
		}
	}
}

const passworkOfficialItemID = "691d7dc8decc3f3da50349d2"

const passworkOfficialItem = `{
	"id": "691d7dc8decc3f3da50349d2",
	"passwordEncrypted": "a3p3dWdSXVZILTlLRjA6fmQ4aCU=",
	"keyEncrypted": null,
	"customs": [
		{"name":"Q3VzdG9tIG5hbWU=","value":"Y3VzdG9tLWxvZ2lu","type":"dGV4dA=="},
		{"name":"Q3VzdG9tIHBhc3N3b3Jk","value":"bEFOZU9sRXpKOWYyaXNsJDYwPXE=","type":"cGFzc3dvcmQ="},
		{"name":"Q3VzdG9tIFRPVFA=","value":"Uk5ZR1hUUEtNTlc1M0tTQ01MQ01NWVEzWjY=","type":"dG90cA=="}
	],
	"attachments": [{"id":"691d7dc8decc3f3da50349d3", "name":"test.txt"}],
	"login": "login-test",
	"url":"https://example.com",
	"description":"notes test",
	"tags":["test","test-2"],
	"isDeleted":false,
	"vaultMasterKeyEncrypted":null
}`

func passworkExpectedFields() map[string]string {
	return map[string]string{
		"login": "login-test", "password": "kzwugR]VH-9KF0:~d8h%",
		"Custom name": "custom-login", "Custom password": "lANeOlEzJ9f2isl$60=q",
	}
}

func passworkCustom(encode func(string) string, name, kind, value string) map[string]string {
	return map[string]string{"name": encode(name), "type": encode(kind), "value": encode(value)}
}

func passworkEncryptedFixture(t *testing.T) (string, map[string]any) {
	t.Helper()
	key := passworkRSA(t)
	private := encryptPassworkString(t, string(passworkPEM(t, key)), passworkTestMaster)
	keys := passworkJSON(t, map[string]any{"id": "test-user", "language": "ru", "keys": map[string]string{"privateEncrypted": private}})
	const vaultKey, itemKey = "vault-secret", "item-secret"
	fields := passworkExpectedFields()
	encode := func(value string) string { return encryptPassworkString(t, value, itemKey) }
	return keys, map[string]any{
		"id": passworkOfficialItemID, "isDeleted": false, "login": fields["login"],
		"vaultMasterKeyEncrypted": passworkOAEP(t, key, vaultKey),
		"keyEncrypted":            encryptPassworkString(t, itemKey, vaultKey),
		"passwordEncrypted":       encode(fields["password"]),
		"customs": []map[string]string{
			passworkCustom(encode, "Custom name", "text", fields["Custom name"]),
			passworkCustom(encode, "Custom password", "password", fields["Custom password"]),
			passworkCustom(encode, "ignored", "totp", "private-plaintext"),
			passworkCustom(encode, "ignored", "alien", "private-plaintext"),
		},
		"attachments": []string{"private-plaintext"}, "notes": "private-plaintext",
	}
}

func checkPassworkRequest(t *testing.T, req *http.Request, encrypted bool) {
	t.Helper()
	if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.RawQuery != "" || req.URL.User != nil || req.Body != nil {
		t.Error("unexpected request")
	}
	if req.Header.Get("Authorization") != "Bearer "+passworkTestToken || req.Header.Get("Accept") != "application/json" || req.Header.Get("X-Response-Format") != "raw" {
		t.Error("missing or incorrect headers")
	}
	hash := req.Header.Values("X-Master-Key-Hash")
	if encrypted && !slices.Equal(hash, []string{passworkMasterKeyHash(passworkTestMaster)}) || !encrypted && len(hash) != 0 {
		t.Error("unexpected master key hash")
	}
	if strings.Contains(fmt.Sprint(req.Header), passworkTestMaster) || strings.Contains(req.URL.String(), passworkTestToken) || strings.Contains(req.URL.String(), passworkTestMaster) {
		t.Error("sent raw master key or credentials in URL")
	}
}

func TestPassworkContract(t *testing.T) {
	t.Setenv("PATH", "")
	t.Setenv("PASSWORK_MASTER_KEY", "ignored")
	keys, encrypted := passworkEncryptedFixture(t)
	for _, method := range []string{"token", "token-master-key"} {
		for _, cli := range []bool{false, true} {
			for _, wrapped := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/cli=%t/wrapped=%t", method, cli, wrapped), func(t *testing.T) {
					encryptedMode := method == "token-master-key"
					var paths []string
					env := Environment{
						PassworkCLI: cli,
						Getenv: func(name string) (string, bool) {
							if !cli {
								t.Fatal("desktop read process credentials")
							}
							switch name {
							case "PASSWORK_HOST":
								return "HTTPS://PASSWORK.Example.Test:443/", true
							case "PASSWORK_TOKEN":
								return passworkTestToken, true
							case "PASSWORK_MASTER_KEY":
								if encryptedMode {
									return passworkTestMaster, true
								}
							}
							t.Fatalf("unexpected environment variable %s", name)
							return "", false
						},
						LookPath: func(string) (string, error) { panic("PATH lookup") },
						ReadFile: func(string) ([]byte, error) { panic("file access") },
						Run:      func(context.Context, string, []string, []string) ([]byte, []byte, error) { panic("process launch") },
						Spawn:    func(context.Context, string, []string) (io.ReadWriteCloser, error) { panic("process launch") },
					}
					var credentials Credentials
					if cli {
						credentials = func(string) (string, bool) { panic("CLI read device credentials") }
					}
					p := newPassworkTestProvider(t, passworkTestConfig(t, method), credentials, env)
					p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
						checkPassworkRequest(t, req, encryptedMode)
						paths = append(paths, req.URL.Path)
						var body string
						switch req.URL.Path {
						case passworkInfoPath:
							body = `{"id":"private-response"}`
							if encryptedMode {
								body = keys
							}
						case passworkKeysPath:
							body = keys
						case passworkItemsPath + passworkOfficialItemID:
							body = passworkOfficialItem
							if encryptedMode {
								body = passworkJSON(t, encrypted)
							}
						default:
							t.Fatal("unexpected endpoint")
						}
						if wrapped {
							body = passworkEnvelope(body)
						}
						return passworkHTTP(200, body), nil
					})
					status, err := p.Check(t.Context())
					if err != nil || strings.Contains(status.Detail, "private-response") {
						t.Fatalf("Check: %v", err)
					}
					expectedPaths := []string{passworkInfoPath}
					if !slices.Equal(paths, expectedPaths) {
						t.Fatalf("Check paths: %v", paths)
					}
					for range 2 {
						if encryptedMode {
							expectedPaths = append(expectedPaths, passworkKeysPath)
						}
						expectedPaths = append(expectedPaths, passworkItemsPath+passworkOfficialItemID)
						secret, err := p.Fetch(t.Context(), passworkOfficialItemID, "")
						if err != nil || secret.Raw != "" || !secret.RequireField || !maps.Equal(secret.Fields, passworkExpectedFields()) {
							t.Fatalf("unexpected fetched fields: %v", err)
						}
						if !slices.Equal(paths, expectedPaths) {
							t.Fatalf("Fetch paths: %v", paths)
						}
					}
				})
			}
		}
	}
}

func TestPassworkIgnoresServerVersion(t *testing.T) {
	for _, cli := range []bool{false, true} {
		env := Environment{PassworkCLI: cli, Getenv: func(name string) (string, bool) {
			if name == "PASSWORK_HOST" {
				return passworkTestAddress, true
			}
			return passworkTestToken, true
		}}
		p := newPassworkTestProvider(t, passworkTestConfig(t, "token"), nil, env)
		for _, version := range []string{"7.7.0", "7.8.0", "8.0.0", "", "custom"} {
			p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != passworkInfoPath && req.URL.Path != passworkItemsPath+"item" {
					t.Fatal("version probe")
				}
				resp := passworkHTTP(200, `{"id":"item","login":"example","version":"`+version+`"}`)
				resp.Header.Set("X-Passwork-Version", version)
				return resp, nil
			})
			if _, err := p.Check(t.Context()); err != nil {
				t.Fatal(err)
			}
			got, err := p.Fetch(t.Context(), "item", "")
			if err != nil || got.Fields["login"] != "example" {
				t.Fatal("version blocked compatible response")
			}
		}
	}
}

func TestPassworkFieldSelection(t *testing.T) {
	p := newPassworkTestProvider(t, passworkTestConfig(t, "token"), nil, Environment{})
	expected := map[string]string{
		"API_KEY": "None", "CLIENT_ID": "0", "Пример #1.@:\"": "  multiline\r\n🗝\n{{apiToken}}  ",
		"é": "one", "e\u0301": "two", "json": `{"raw":"literal"}`, "blank": "   ", "empty": "",
	}
	var customs []map[string]any
	for name, value := range expected {
		customs = append(customs, map[string]any{"name": passworkB64(name), "type": passworkB64("text"), "value": passworkB64(value)})
	}
	customs = append(customs,
		map[string]any{"name": passworkB64("login"), "type": passworkB64("totp"), "value": passworkB64("private-plaintext")},
		map[string]any{"name": passworkB64("API_KEY"), "type": passworkB64("unknown"), "value": passworkB64("private-plaintext")},
		map[string]any{"name": nil, "type": passworkB64("totp"), "value": nil},
	)
	item := map[string]any{"id": "item", "login": "", "passwordEncrypted": "", "customs": customs}
	p.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) {
		return passworkHTTP(200, passworkJSON(t, item)), nil
	})
	secret, err := p.Fetch(t.Context(), "item", "")
	if err != nil || !maps.Equal(secret.Fields, expected) || secret.Raw != "" || !secret.RequireField {
		t.Fatalf("did not preserve exact fields: %v", err)
	}
	for name, want := range expected {
		got, err := secret.Value("pw", Ref{Path: "item", Field: name})
		if want == "" {
			requirePassworkError(t, err, KindInvalidRef, "empty")
			continue
		}
		if err != nil || got != want {
			t.Fatalf("wrong value for %q: %v", name, err)
		}
	}
	for _, name := range []string{"raw", "api_key", "password", "login"} {
		_, err = secret.Value("pw", Ref{Path: "item", Field: name})
		requirePassworkError(t, err, KindNotFound, "")
	}
	delete(item, "customs")
	secret, err = p.Fetch(t.Context(), "item", "")
	if err != nil || secret.Fields == nil || len(secret.Fields) != 0 || secret.Raw != "" {
		t.Fatal("expected an empty field map")
	}
	item["login"] = "only-login"
	secret, err = p.Fetch(t.Context(), "item", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = secret.Value("pw", Ref{Path: "item"})
	requirePassworkError(t, err, KindInvalidRef, "field")
	_, err = secret.Value("pw", Ref{Path: "item", Field: "password"})
	requirePassworkError(t, err, KindNotFound, "")
	if got, err := secret.Value("pw", Ref{Path: "item", Field: "login"}); got != "only-login" || err != nil {
		t.Fatal("login not selectable")
	}
}

func TestPassworkInvalidItem(t *testing.T) {
	p := newPassworkTestProvider(t, passworkTestConfig(t, "token"), nil, Environment{})
	for _, tc := range []struct {
		body     string
		kind     Kind
		contains string
	}{
		{`{"id":"wrong"}`, KindUnavailable, "ID"},
		{`{"id":"item","isDeleted":true,"login":"private-plaintext"}`, KindNotFound, "not found"},
		{`{"id":"item","isDeleted":"false"}`, KindUnavailable, "response"},
		{`{"id":"item","keyEncrypted":"private-response"}`, KindUnavailable, "token-master-key"},
		{`{"id":"item","vaultMasterKeyEncrypted":"private-response"}`, KindUnavailable, "token-master-key"},
		{`{"id":"item","passwordEncrypted":"invalid"}`, KindUnavailable, ""},
		{`{"id":"item","passwordEncrypted":"/w=="}`, KindUnavailable, ""},
		{`{"id":"item","login":123}`, KindUnavailable, ""},
		{`{"id":"item","customs":[{"type":"!"}]}`, KindUnavailable, ""},
		{`{"id":"item","customs":[{"type":"dGV4dA==","name":"!","value":"MA=="}]}`, KindUnavailable, ""},
		{`{"id":"item","customs":[{"type":"dGV4dA==","name":"QQ==","value":"!"}]}`, KindUnavailable, ""},
	} {
		p.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) { return passworkHTTP(200, tc.body), nil })
		secret, err := p.Fetch(t.Context(), "item", "")
		requirePassworkError(t, err, tc.kind, tc.contains)
		if secret.Fields != nil || secret.Raw != "" {
			t.Fatal("partial result returned")
		}
	}
}

func TestPassworkMalformedCustomsNeverCached(t *testing.T) {
	valid := passworkCustom(passworkB64, "API_KEY", "text", "private-plaintext")
	for _, tc := range []struct {
		name string
		bad  any
	}{
		{"null", nil},
		{"empty object", map[string]any{}},
		{"scalar", "private-response"},
		{"missing type", map[string]any{"name": "QQ==", "value": "MA=="}},
		{"null type", map[string]any{"name": "QQ==", "type": nil, "value": "MA=="}},
		{"empty type", map[string]any{"name": "QQ==", "type": "", "value": "MA=="}},
		{"missing name", map[string]any{"type": "dGV4dA==", "value": "MA=="}},
		{"null name", map[string]any{"type": "dGV4dA==", "name": nil, "value": "MA=="}},
		{"missing value", map[string]any{"type": "dGV4dA==", "name": "QQ=="}},
		{"null value", map[string]any{"type": "dGV4dA==", "name": "QQ==", "value": nil}},
		{"wrong value type", map[string]any{"type": "dGV4dA==", "name": "QQ==", "value": 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolver, p := passworkResolver(t, passworkTestConfig(t, "token"), Environment{})
			calls := 0
			p.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) {
				calls++
				customs := []any{tc.bad}
				if calls == 2 {
					customs = []any{valid, tc.bad}
				}
				body := passworkJSON(t, map[string]any{"id": "item", "login": "alice", "customs": customs})
				if calls == 2 {
					body = passworkEnvelope(body)
				}
				return passworkHTTP(200, body), nil
			})
			for range 2 {
				secret, _, err := resolver.Fetch(t.Context(), "ws", Ref{Provider: "pw", Path: "item", Field: "login"})
				requirePassworkError(t, err, KindUnavailable, "")
				if secret.Fields != nil || secret.Raw != "" || resolver.CachedCount() != 0 {
					t.Fatal("malformed item returned or cached partial data")
				}
			}
			if calls != 2 {
				t.Fatal("malformed item served from cache")
			}
		})
	}
	t.Run("encrypted", func(t *testing.T) {
		resolver, p := passworkResolver(t, passworkTestConfig(t, "token-master-key"), Environment{})
		keys, item := passworkEncryptedFixture(t)
		customs := item["customs"].([]map[string]string)
		item["customs"] = append(customs, nil)
		body := passworkJSON(t, item)
		p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == passworkKeysPath {
				return passworkHTTP(200, keys), nil
			}
			return passworkHTTP(200, body), nil
		})
		value, err := resolver.Value(t.Context(), "ws", Ref{Provider: "pw", Path: passworkOfficialItemID, Field: "login"})
		requirePassworkError(t, err, KindUnavailable, "")
		if value != "" || resolver.CachedCount() != 0 {
			t.Fatal("malformed encrypted item returned or cached partial data")
		}
	})
}

func TestPassworkAmbiguousFieldsNeverCached(t *testing.T) {
	resolver, p := passworkResolver(t, passworkTestConfig(t, "token"), Environment{})
	calls := 0
	for _, name := range []string{"", " ", "name ", " name", "\tname", "a\x00b", "a\x1fb", "a\x7fb", "a\rb", "a\nb", "API_KEY", "password", "login"} {
		customs := []map[string]string{
			passworkCustom(passworkB64, "API_KEY", "text", "private-plaintext"),
			passworkCustom(passworkB64, name, "password", "private-plaintext"),
		}
		body := passworkJSON(t, map[string]any{"id": "item", "customs": customs})
		p.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) {
			calls++
			return passworkHTTP(200, body), nil
		})
		before := calls
		for range 2 {
			secret, _, err := resolver.Fetch(t.Context(), "ws", Ref{Provider: "pw", Path: "item"})
			requirePassworkError(t, err, KindInvalidRef, "rename")
			if secret.Fields != nil || resolver.CachedCount() != 0 {
				t.Fatal("ambiguous response retained")
			}
		}
		if calls != before+2 {
			t.Fatal("failed item served from cache")
		}
	}
}

func TestPassworkEncryptionFailures(t *testing.T) {
	keys, encrypted := passworkEncryptedFixture(t)
	config := passworkTestConfig(t, "token-master-key")
	p := newPassworkTestProvider(t, config, nil, Environment{})
	for _, tc := range []struct {
		body string
		kind Kind
		hint string
	}{
		{`{"keys":{}}`, KindUnavailable, "client-side encryption"},
		{`{"keys":{"privateEncrypted":"private-response"}}`, KindNotAuthenticated, "master key"},
		{`{"keys":{"privateEncrypted":"` + encryptPassworkString(t, "not PEM", passworkTestMaster) + `"}}`, KindNotAuthenticated, "master key"},
		{`{"keys":{"privateEncrypted":"` + encryptPassworkString(t, "private-plaintext", "different-key") + `"}}`, KindNotAuthenticated, "master key"},
	} {
		p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path != passworkKeysPath && req.URL.Path != passworkInfoPath {
				t.Fatal("item requested after key failure")
			}
			return passworkHTTP(200, tc.body), nil
		})
		_, err := p.Check(t.Context())
		requirePassworkError(t, err, tc.kind, tc.hint)
		_, err = p.Fetch(t.Context(), passworkOfficialItemID, "")
		requirePassworkError(t, err, tc.kind, tc.hint)
	}
	for _, key := range []string{"vaultMasterKeyEncrypted", "keyEncrypted", "passwordEncrypted", "customs"} {
		bad := maps.Clone(encrypted)
		bad[key] = "private-response!"
		if key == "customs" {
			bad[key] = []map[string]string{{"type": "private-response!"}}
		}
		p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == passworkKeysPath {
				return passworkHTTP(200, keys), nil
			}
			return passworkHTTP(200, passworkJSON(t, bad)), nil
		})
		_, err := p.Fetch(t.Context(), passworkOfficialItemID, "")
		requirePassworkError(t, err, KindUnavailable, errPassworkCrypto.Error())
		if key == "vaultMasterKeyEncrypted" || key == "keyEncrypted" {
			delete(bad, key)
			_, err = p.Fetch(t.Context(), passworkOfficialItemID, "")
			requirePassworkError(t, err, KindUnavailable, "encryption")
		}
	}
	p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == passworkKeysPath {
			return passworkHTTP(200, keys), nil
		}
		return passworkHTTP(200, passworkOfficialItem), nil
	})
	_, err := p.Fetch(t.Context(), passworkOfficialItemID, "")
	requirePassworkError(t, err, KindUnavailable, "encryption")
}

type passworkBody struct {
	io.Reader
	closed bool
}

func (b *passworkBody) Close() error {
	b.closed = true
	return nil
}

func TestPassworkHTTPFailures(t *testing.T) {
	p := newPassworkTestProvider(t, passworkTestConfig(t, "token"), nil, Environment{})
	expired := `{"errors":[{"code":"accessTokenExpired","message":"private-response"}]}`
	good := `{"id":"user"}`
	boundary := good + strings.Repeat(" ", maxVaultResponseBytes-len(good))
	for _, tc := range []struct {
		status int
		body   string
		kind   Kind
		hint   string
	}{
		{401, "private-response", KindNotAuthenticated, "access token"},
		{401, expired, KindNotAuthenticated, "expired"},
		{400, expired, KindNotAuthenticated, "expired"},
		{200, passworkEnvelope(expired), KindNotAuthenticated, "expired"},
		{200, `{"errors":["accessTokenRevoked"]}`, KindNotAuthenticated, "rejected"},
		{403, "private-response", KindForbidden, "denied"},
		{404, `{"errors":[{"code":"forbidden","message":"private-response"}]}`, KindNotFound, "not found"},
		{429, expired, KindUnavailable, "429"},
		{500, "private-response", KindUnavailable, "500"},
		{503, expired, KindUnavailable, "503"},
		{204, "", KindUnavailable, "204"},
		{201, good, KindUnavailable, "201"},
		{200, `{"id":"valid","errors":[{"code":"private-response"}]}`, KindUnavailable, "response"},
		{200, `{"format":"base64","content":"!private-response!"}`, KindUnavailable, "response"},
		{200, `{"id":"valid","format":"other"}`, KindUnavailable, "response"},
		{200, passworkEnvelope(passworkEnvelope(good)), KindUnavailable, "response"},
		{200, passworkEnvelope(`{"id":"valid","format":"other"}`), KindUnavailable, "response"},
		{200, passworkEnvelope(good + " null"), KindUnavailable, "response"},
		{200, passworkEnvelope("null"), KindUnavailable, "response"},
		{200, "<html>private-response</html>", KindUnavailable, "response"},
		{200, "", KindUnavailable, "response"},
		{200, "null", KindUnavailable, "response"},
		{200, "[]", KindUnavailable, "response"},
		{200, `{"id":"private-response"`, KindUnavailable, "response"},
		{200, good + good, KindUnavailable, "response"},
		{200, good + " 0", KindUnavailable, "response"},
		{200, "{\"id\":\"\xff\"}", KindUnavailable, "response"},
		{200, `{"id":""}`, KindUnavailable, "response"},
		{200, `{"id":42}`, KindUnavailable, "response"},
		{200, `{}`, KindUnavailable, "response"},
		{200, boundary + " ", KindUnavailable, "size limit"},
	} {
		calls := 0
		body := &passworkBody{Reader: strings.NewReader(tc.body)}
		p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			resp := passworkHTTP(tc.status, "")
			resp.Body = body
			resp.Header.Set("Retry-After", "1")
			resp.Header.Set("Set-Cookie", "private-response")
			return resp, nil
		})
		_, err := p.Check(t.Context())
		requirePassworkError(t, err, tc.kind, tc.hint)
		if calls != 1 || !body.closed {
			t.Fatal("request retried or response not closed")
		}
	}
	for _, goodBody := range []string{boundary, passworkEnvelope(good), `{"format":"raw","id":"good"}`} {
		p.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) { return passworkHTTP(200, goodBody), nil })
		if _, err := p.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPassworkTransportFailures(t *testing.T) {
	p := newPassworkTestProvider(t, passworkTestConfig(t, "token"), nil, Environment{})
	for _, failure := range []error{
		&net.DNSError{Name: "private-response", Err: "private-response"},
		errors.New("private-response " + passworkTestToken), io.ErrUnexpectedEOF,
	} {
		p.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) { return nil, failure })
		_, err := p.Check(t.Context())
		requirePassworkError(t, err, KindUnavailable, "connection")
	}
	reader, writer := io.Pipe()
	if err := writer.CloseWithError(errors.New("private-response")); err != nil {
		t.Fatal(err)
	}
	body := &passworkBody{Reader: reader}
	p.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: body}, nil
	})
	_, err := p.Check(t.Context())
	requirePassworkError(t, err, KindUnavailable, "connection")
	if !body.closed {
		t.Fatal("read error did not close the body")
	}
}

func TestPassworkTLS(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests.Add(1)
		if req.TLS == nil || req.TLS.Version < tls.VersionTLS12 {
			t.Error("unexpected TLS version")
		}
		if req.URL.Path == passworkInfoPath {
			io.WriteString(w, `{"id":"valid"}`)
			return
		}
		io.WriteString(w, passworkOfficialItem)
	}))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()
	config := passworkTestConfig(t, "token")
	config.Address = server.URL
	config.SkipTLSVerify = true
	config.CACert = "private-response"
	p := newPassworkTestProvider(t, config, nil, Environment{})
	transport := passworkBaseTransport(t, p.client)
	if transport.TLSClientConfig.MinVersion != tls.VersionTLS12 || transport.TLSClientConfig.InsecureSkipVerify || transport.TLSClientConfig.RootCAs != nil || transport.Proxy == nil || !transport.ForceAttemptHTTP2 || transport.TLSHandshakeTimeout <= 0 {
		t.Fatal("unsafe TLS defaults")
	}
	_, err := p.Check(t.Context())
	requirePassworkError(t, err, KindUnavailable, "TLS certificate verification failed")
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	wrong := transport.Clone()
	wrong.TLSClientConfig.RootCAs = pool
	wrong.TLSClientConfig.ServerName = "wrong.invalid"
	p.client.Transport = wrong
	_, err = p.Check(t.Context())
	requirePassworkError(t, err, KindUnavailable, "TLS certificate verification failed")
	if requests.Load() != 0 {
		t.Fatal("credentials sent to unverified server")
	}
	trusted := transport.Clone()
	trusted.TLSClientConfig.RootCAs = pool
	p.client.Transport = trusted
	if _, err := p.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	secret, err := p.Fetch(t.Context(), passworkOfficialItemID, "")
	if err != nil || !maps.Equal(secret.Fields, passworkExpectedFields()) || requests.Load() != 2 {
		t.Fatalf("trusted TLS: %v", err)
	}
}

func TestPassworkNoRedirects(t *testing.T) {
	var forwarded atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { forwarded.Add(1) }))
	defer target.Close()
	var calls atomic.Int32
	var status atomic.Int32
	var destination atomic.Value
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != passworkInfoPath {
			forwarded.Add(1)
			return
		}
		if req.Header.Get("Authorization") == "" || req.Header.Get("X-Master-Key-Hash") == "" {
			t.Error("missing original headers")
		}
		calls.Add(1)
		w.Header().Set("Location", destination.Load().(string))
		w.WriteHeader(int(status.Load()))
		io.WriteString(w, `{"id":"private-response"}`)
	}))
	defer server.Close()
	config := passworkTestConfig(t, "token-master-key")
	config.Address = server.URL
	p := newPassworkTestProvider(t, config, nil, Environment{})
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	passworkBaseTransport(t, p.client).TLSClientConfig.RootCAs = pool
	count := int32(0)
	for _, code := range []int32{300, 301, 302, 303, 304, 307, 308, 399} {
		status.Store(code)
		for _, location := range []string{"/other", server.URL + "/other", target.URL + "/other"} {
			destination.Store(location)
			count++
			_, err := p.Check(t.Context())
			requirePassworkError(t, err, KindUnavailable, "redirect")
			if calls.Load() != count || forwarded.Load() != 0 {
				t.Fatal("followed a redirect or retried")
			}
		}
	}
}

func TestPassworkOperationContext(t *testing.T) {
	keys, encrypted := passworkEncryptedFixture(t)
	item := passworkJSON(t, encrypted)
	for _, stage := range []string{"before", "keys", "item", "deadline", "parent deadline"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				config := passworkTestConfig(t, "token-master-key")
				config.Timeout = time.Second
				p := newPassworkTestProvider(t, config, nil, Environment{})
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if stage == "before" {
					cancel()
				}
				if stage == "parent deadline" {
					var stop context.CancelFunc
					ctx, stop = context.WithTimeout(ctx, 800*time.Millisecond)
					defer stop()
				}
				var calls int
				start := time.Now()
				p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
					calls++
					body := keys
					isItem := req.URL.Path == passworkItemsPath+passworkOfficialItemID
					if isItem {
						body = item
					}
					if stage == "keys" && !isItem || stage == "item" && isItem {
						cancel()
					}
					select {
					case <-req.Context().Done():
						return nil, req.Context().Err()
					case <-time.After(600 * time.Millisecond):
						return passworkHTTP(200, body), nil
					}
				})
				secret, err := p.Fetch(ctx, passworkOfficialItemID, "")
				if secret.Fields != nil {
					t.Fatal("returned cancelled data")
				}
				wantCalls := 2
				switch stage {
				case "deadline", "parent deadline":
					want := time.Second
					if stage == "parent deadline" {
						want = 800 * time.Millisecond
					}
					requirePassworkError(t, err, KindTimeout, "timeout")
					if time.Since(start) != want {
						t.Fatal("both requests must share one deadline")
					}
				default:
					requirePassworkError(t, err, KindUnavailable, "cancelled")
					if stage == "before" {
						wantCalls = 0
					}
					if stage == "keys" {
						wantCalls = 1
					}
				}
				if calls != wantCalls {
					t.Fatalf("calls=%d, want %d", calls, wantCalls)
				}
			})
		})
	}
}

func passworkResolver(t *testing.T, config Config, env Environment) (*Resolver, *passworkProvider) {
	t.Helper()
	source := &fakeSource{
		configs:     []Config{config},
		credentials: map[string]string{"pw.passworkToken": passworkTestToken, "pw.passworkMasterKey": passworkTestMaster},
		untrusted:   map[string]bool{},
	}
	resolver := NewResolver(source, env)
	return resolver, passworkInstance(t, resolver, config)
}

func passworkInstance(t *testing.T, resolver *Resolver, config Config) *passworkProvider {
	t.Helper()
	provider, _, err := resolver.provider("ws", config)
	if err != nil {
		t.Fatal(err)
	}
	return provider.(*passworkProvider)
}

func TestPassworkConcurrentReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := passworkResolver(t, passworkTestConfig(t, "token"), Environment{})
		release := make(chan struct{})
		var mu sync.Mutex
		var active, peak int
		paths := map[string]int{}
		p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
			id := strings.TrimPrefix(req.URL.Path, passworkItemsPath)
			mu.Lock()
			active++
			peak = max(active, peak)
			paths[id]++
			mu.Unlock()
			<-release
			mu.Lock()
			active--
			mu.Unlock()
			return passworkHTTP(200, `{"id":"`+id+`","passwordEncrypted":"MA==","login":"login"}`), nil
		})
		start := func(ref Ref, want string) {
			go func() {
				got, err := m.Value(t.Context(), "ws", ref)
				if err != nil || got != want {
					t.Errorf("wrong result for %s: %v", ref.Path, err)
				}
			}()
		}
		ref := Ref{Provider: "pw", Path: "same", Field: "login"}
		for range 20 {
			start(ref, "login")
		}
		other := ref
		other.Field = "password"
		start(other, "0")
		synctest.Wait()
		if active != 1 || paths["same"] != 1 {
			t.Fatal("identical reads not coalesced")
		}
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			_, err := m.Value(ctx, "ws", ref)
			if err == nil || KindOf(err) != KindUnavailable || !strings.Contains(err.Error(), "cancelled") {
				t.Errorf("waiting caller: %v", err)
			}
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		for n := range 10 {
			start(Ref{Provider: "pw", Path: strconv.Itoa(n), Field: "login"}, "login")
		}
		synctest.Wait()
		if active != 4 {
			t.Fatalf("concurrent requests: %d", active)
		}
		close(release)
		synctest.Wait()
		if peak != 4 || active != 0 || len(paths) != 11 || paths["same"] != 1 || m.CachedCount() != 11 {
			t.Fatalf("peak=%d active=%d paths=%v cached=%d", peak, active, paths, m.CachedCount())
		}
	})
}

func TestPassworkInFlightInvalidation(t *testing.T) {
	for _, action := range []string{"forget", "clear", "revoke", "refresh then forget", "refresh then clear"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				config := passworkTestConfig(t, "token")
				m, p := passworkResolver(t, config, Environment{})
				ref := Ref{Provider: "pw", Path: "item", Field: "login"}
				release := make(chan struct{})
				var calls atomic.Int32
				p.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) {
					calls.Add(1)
					<-release
					return passworkHTTP(200, `{"id":"item","login":"private-plaintext"}`), nil
				})
				type result struct {
					secret Secret
					err    error
				}
				results := make(chan result, 4)
				read := func(refresh bool) {
					secret, _, err := m.fetch(t.Context(), "ws", ref, refresh)
					results <- result{secret, err}
				}
				go read(false)
				synctest.Wait()
				go read(false)
				synctest.Wait()
				want := 2
				if strings.HasPrefix(action, "refresh") {
					go read(true)
					synctest.Wait()
					go read(false)
					synctest.Wait()
					want = 4
				}
				if int(calls.Load()) != want/2 {
					t.Fatal("waiters did not join the expected fetch")
				}
				kind := KindUnavailable
				switch action {
				case "forget", "refresh then forget":
					m.ForgetProvider("ws", "pw")
				case "clear", "refresh then clear":
					m.ClearCache()
				case "revoke":
					m.source.(*fakeSource).untrusted["pw"] = true
					kind = KindUntrusted
				}
				close(release)
				synctest.Wait()
				for range want {
					got := <-results
					requirePassworkError(t, got.err, kind, "")
					if got.secret.Fields != nil || got.secret.Raw != "" {
						t.Fatal("revoked secret released")
					}
				}
				if m.CachedCount() != 0 || len(m.active) != 0 || len(m.pending) != 0 {
					t.Fatal("revoked read retained")
				}
				m.source.(*fakeSource).untrusted["pw"] = false
				fresh := passworkInstance(t, m, config)
				fresh.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) {
					return passworkHTTP(200, `{"id":"item","login":"fresh"}`), nil
				})
				if got, err := m.Value(t.Context(), "ws", ref); err != nil || got != "fresh" {
					t.Fatal("new read failed")
				}
			})
		})
	}
}

func TestPassworkCacheTTLAndRefresh(t *testing.T) {
	for _, ttl := range []time.Duration{0, time.Minute, -1} {
		c := &clock{now: time.Unix(1000, 0)}
		config := passworkTestConfig(t, "token")
		config.CacheTTL = ttl
		m, p := passworkResolver(t, config, Environment{Now: c.Now})
		ref := Ref{Provider: "pw", Path: "item", Field: "login"}
		calls := 0
		status := 200
		p.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) {
			calls++
			return passworkHTTP(status, fmt.Sprintf(`{"id":"item","login":"%d"}`, calls)), nil
		})
		assertValue := func(want string) {
			t.Helper()
			got, err := m.Value(t.Context(), "ws", ref)
			if err != nil || got != want {
				t.Fatalf("ttl=%v got %q want %q: %v", ttl, got, want, err)
			}
		}
		assertValue("1")
		switch ttl {
		case 0:
			assertValue("2")
			if m.CachedCount() != 0 {
				t.Fatal("zero TTL cached")
			}
		case time.Minute:
			c.Advance(ttl - time.Nanosecond)
			assertValue("1")
			c.Advance(time.Nanosecond)
			assertValue("2")
		case -1:
			c.Advance(365 * 24 * time.Hour)
			assertValue("1")
			restarted := NewResolver(m.source, m.env)
			if restarted.CachedCount() != 0 {
				t.Fatal("session cache carried over")
			}
		}
		before := calls
		secret, _, err := m.Refresh(t.Context(), "ws", ref)
		if err != nil || calls != before+1 || secret.Fields["login"] != strconv.Itoa(calls) {
			t.Fatalf("refresh: %v", err)
		}
		status = 401
		secret, _, err = m.Refresh(t.Context(), "ws", ref)
		requirePassworkError(t, err, KindNotAuthenticated, "")
		if secret.Fields != nil || m.CachedCount() != 0 {
			t.Fatal("failed refresh kept stale data")
		}
		status = 200
		assertValue(strconv.Itoa(calls + 1))
		m.ClearCache()
		if m.CachedCount() != 0 {
			t.Fatal("cache not cleared")
		}
	}
}

func TestPassworkRuntimeConfigEdits(t *testing.T) {
	raw := passworkRaw("token")
	config := mustProvider(t, raw)
	m, p := passworkResolver(t, config, Environment{})
	ref := Ref{Provider: "pw", Path: "item", Field: "login"}
	calls := 0
	response := passworkTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return passworkHTTP(200, fmt.Sprintf(`{"id":"item","login":"%d"}`, calls)), nil
	})
	p.client.Transport = response
	if got, err := m.Value(t.Context(), "ws", ref); err != nil || got != "1" {
		t.Fatal("initial read")
	}
	for _, edit := range []struct {
		key, value string
		wantCalls  int
	}{
		{"name", "New name", 1}, {"cacheTtl", "1s", 2}, {"timeout", "2s", 3}, {"cacheTtl", "0", 4}, {"timeout", "10s", 5}, {"cacheTtl", "5m", 6},
	} {
		raw[edit.key] = edit.value
		changed := mustProvider(t, raw)
		if changed.Hash() != config.Hash() {
			t.Fatal("runtime setting changed trust")
		}
		m.source.(*fakeSource).configs[0] = changed
		current := passworkInstance(t, m, changed)
		if (current == p) != (edit.key == "name") || current.client.Timeout != changed.Timeout || current.config.CacheTTL != changed.CacheTTL {
			t.Fatalf("wrong instance after %s edit", edit.key)
		}
		current.client.Transport = response
		got, err := m.Value(t.Context(), "ws", ref)
		if err != nil || calls != edit.wantCalls || got != strconv.Itoa(calls) || m.CachedCount() > 1 {
			t.Fatalf("runtime edit %s: calls=%d cached=%d err=%v", edit.key, calls, m.CachedCount(), err)
		}
		p = current
	}
}

func TestPassworkEncryptedRecordCache(t *testing.T) {
	keys, item := passworkEncryptedFixture(t)
	m, p := passworkResolver(t, passworkTestConfig(t, "token-master-key"), Environment{})
	var keysRead, itemsRead atomic.Int32
	body := passworkJSON(t, item)
	p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == passworkKeysPath {
			keysRead.Add(1)
			return passworkHTTP(200, keys), nil
		}
		itemsRead.Add(1)
		return passworkHTTP(200, body), nil
	})
	var refs []Ref
	expected := passworkExpectedFields()
	for name := range expected {
		ref := Ref{Provider: "pw", Path: passworkOfficialItemID, Field: name}
		refs = append(refs, ref, ref, ref)
	}
	for range 2 {
		resolved, err := m.Resolve(t.Context(), "ws", refs)
		if err != nil || len(resolved) != len(expected) {
			t.Fatalf("resolve: %v", err)
		}
		for _, ref := range refs {
			if resolved[ref] != expected[ref.Field] {
				t.Fatal("wrong field")
			}
		}
	}
	if keysRead.Load() != 1 || itemsRead.Load() != 1 || m.CachedCount() != 1 {
		t.Fatal("cache missed for fields of one item")
	}
	for _, entry := range m.cache {
		if entry.secret.Raw != "" || !entry.secret.RequireField || !maps.Equal(entry.secret.Fields, expected) {
			t.Fatal("intermediate data in cache")
		}
	}
	_, _, err := m.Refresh(t.Context(), "ws", refs[0])
	if err != nil || keysRead.Load() != 2 || itemsRead.Load() != 2 {
		t.Fatal("refresh reused a decrypted key")
	}
}

func TestPassworkForgetCancelsQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := passworkResolver(t, passworkTestConfig(t, "token"), Environment{})
		var started atomic.Int32
		p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
			started.Add(1)
			<-req.Context().Done()
			return nil, req.Context().Err()
		})
		results := make(chan error, 10)
		for n := range cap(results) {
			go func() {
				_, err := m.Value(t.Context(), "ws", Ref{Provider: "pw", Path: strconv.Itoa(n), Field: "login"})
				results <- err
			}()
		}
		synctest.Wait()
		if started.Load() != 4 || len(m.active) != 10 {
			t.Fatal("missing active or queued reads")
		}
		m.ForgetProvider("ws", "pw")
		synctest.Wait()
		if started.Load() != 4 || len(results) != 10 || m.CachedCount() != 0 {
			t.Fatalf("after forget: started=%d completed=%d cached=%d", started.Load(), len(results), m.CachedCount())
		}
		for range cap(results) {
			requirePassworkError(t, <-results, KindUnavailable, "invalidated")
		}
	})
}

func TestPassworkWorkspaceAndItemIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		config := passworkTestConfig(t, "token")
		m, p := passworkResolver(t, config, Environment{})
		another, _, err := m.provider("other", config)
		if err != nil {
			t.Fatal(err)
		}
		oldRef := Ref{Provider: "pw", Path: "first", Field: "login"}
		newRef := Ref{Provider: "pw", Path: "second", Field: "login"}
		release := make(chan struct{})
		p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == passworkItemsPath+"first" {
				<-release
				return passworkHTTP(200, `{"id":"first","login":"first-value"}`), nil
			}
			return passworkHTTP(200, `{"id":"second","login":"second-value"}`), nil
		})
		another.(*passworkProvider).client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) {
			return passworkHTTP(200, `{"id":"first","login":"other-value"}`), nil
		})
		read := func(workspace string, ref Ref, want string) {
			got, err := m.Value(t.Context(), workspace, ref)
			if err != nil || got != want {
				t.Errorf("incorrect value for workspace %s and item %s: %v", workspace, ref.Path, err)
			}
		}
		go read("ws", oldRef, "first-value")
		synctest.Wait()
		read("ws", newRef, "second-value")
		read("other", oldRef, "other-value")
		close(release)
		synctest.Wait()
		read("ws", newRef, "second-value")
		m.ForgetProvider("ws", "pw")
		if m.CachedCount() != 1 {
			t.Fatal("affected another workspace")
		}
		read("other", oldRef, "other-value")
	})
}

func TestPassworkYAMLEditBypassesWarmCache(t *testing.T) {
	for _, setting := range []string{"cacheTtl", "timeout"} {
		raw := passworkRaw("token")
		config := mustProvider(t, raw)
		m, p := passworkResolver(t, config, Environment{})
		ref := Ref{Provider: "pw", Path: "item", Field: "login"}
		p.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) {
			return passworkHTTP(200, `{"id":"item","login":"private-plaintext"}`), nil
		})
		if _, err := m.Value(t.Context(), "ws", ref); err != nil || m.CachedCount() != 1 {
			t.Fatal("initial read failed")
		}
		raw[setting] = "1s"
		updated := mustProvider(t, raw)
		source := m.source.(*fakeSource)
		source.configs[0] = updated
		delete(source.credentials, "pw.passworkToken")
		got, err := m.Value(t.Context(), "ws", ref)
		requirePassworkError(t, err, KindNotAuthenticated, "passworkToken")
		if got != "" || updated.Hash() != config.Hash() || m.CachedCount() != 0 {
			t.Fatal("runtime setting ignored")
		}
	}
}
