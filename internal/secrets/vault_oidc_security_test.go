package secrets

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestVaultOIDCRejectsMismatchedCallbackState(t *testing.T) {
	fake, server := newVaultFixture(t)
	redirect := "http://localhost:" + freeLoopbackPort(t) + "/oidc/callback"
	config := mustProvider(t, map[string]any{
		"id": "v", "type": "vault", "address": server.URL,
		"auth": map[string]any{"method": "oidc", "role": "dev", "redirectUri": redirect},
	})
	env := testEnv(nil, &clock{now: time.Unix(1_800_000_000, 0)})
	env.OpenBrowser = func(target string) error {
		parsed, err := url.Parse(target)
		if err != nil {
			return err
		}
		callback := parsed.Query().Get("redirect_uri") + "?code=code-1&state=attacker-state"
		response, err := http.Get(callback)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, response.Body)
		return response.Body.Close()
	}
	resolver := NewResolver(&fakeSource{configs: []Config{config}}, env)
	_, err := resolver.Value(context.Background(), "ws", Ref{Provider: "v", Path: "secret/data/app", Field: "username"})
	if KindOf(err) != KindNotAuthenticated || !strings.Contains(err.Error(), "state") {
		t.Fatalf("mismatched state error = %v", err)
	}
	if fake.logins.Load() != 0 {
		t.Fatal("mismatched callback reached the Vault login endpoint")
	}
}

func TestVaultOIDCRejectsRedirectQueryAndCredentials(t *testing.T) {
	for _, redirect := range []string{
		"http://localhost:8250/oidc/callback?next=https://evil.test",
		"http://user@localhost:8250/oidc/callback",
		"http://localhost:8250/oidc/callback#fragment",
	} {
		t.Run(redirect, func(t *testing.T) {
			_, err := ParseConfig(map[string]any{
				"id": "v", "type": "vault", "address": "https://vault.example.test",
				"auth": map[string]any{"method": "oidc", "redirectUri": redirect},
			})
			if err == nil {
				t.Fatalf("unsafe redirect accepted: %q", redirect)
			}
		})
	}
}
