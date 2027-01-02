package secrets

import (
	"context"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Edge tests for resolver.go and vault.go: validation failures, cache and
// refresh invalidation, provider storage, and the fake-HTTP error and success
// branches the provider tests do not reach. Everything runs against in-process
// fakes (fakeSource, fakeVault, fakeTool, fakeKeePassXC) or loopback servers.
// Provider addresses that must never resolve point at loopback (127.0.0.1:1,
// closed port), so even a validation regression cannot make an external DNS or
// HTTP request.

type rvErrorSource struct {
	*fakeSource
	err error
}

func (s *rvErrorSource) Providers(string) ([]Config, error) { return nil, s.err }

type rvConfigCredentialsSource struct {
	*fakeSource
	credentials map[string]string
}

func (s *rvConfigCredentialsSource) CredentialsFor(_ string, config Config) Credentials {
	return func(name string) (string, bool) {
		value, ok := s.credentials[config.ID+"."+name]
		return value, ok
	}
}

type rvPassworkDeviceSource struct {
	*fakeSource
	device *PassworkDevice
}

func (s *rvPassworkDeviceSource) PassworkDevice(string, Config) *PassworkDevice { return s.device }

type rvStubProvider struct{}

func (rvStubProvider) Fetch(context.Context, string, string) (Secret, error) {
	return Secret{Raw: "x"}, nil
}
func (rvStubProvider) Check(context.Context) (Status, error) { return Status{}, nil }

func rvWriteJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func TestResolverEdgesConfigSourceFailure(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	source := &rvErrorSource{fakeSource: &fakeSource{}, err: errors.New("settings unreadable")}
	resolver := NewResolver(source, testEnv(nil, c))
	_, err := resolver.Value(context.Background(), "ws", Ref{Provider: "v", Path: "x"})
	if KindOf(err) != KindUnavailable || !strings.Contains(err.Error(), "cannot read secret providers") {
		t.Errorf("err = %v, want a KindUnavailable config read failure", err)
	}
}

func TestResolverEdgesCredentialsForConfig(t *testing.T) {
	_, server := newVaultFixture(t)
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL})
	source := &rvConfigCredentialsSource{
		fakeSource:  &fakeSource{configs: []Config{config}},
		credentials: map[string]string{"v.token": "hvs.test"},
	}
	// No VAULT_TOKEN and no plain Credentials entry: only CredentialsFor can
	// supply the token, so a successful read proves that branch was taken.
	resolver := NewResolver(source, testEnv(nil, c))
	value, err := resolver.Value(context.Background(), "ws", Ref{Provider: "v", Path: "secret/data/app", Field: "password"})
	if err != nil || value != "s3cr3t" {
		t.Errorf("Value = %q, %v, want the token from CredentialsFor", value, err)
	}
}

func TestResolverEdgesSetBrowserOpener(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	ctx := context.Background()

	t.Run("idle resolver drops cached values", func(t *testing.T) {
		config := mustProvider(t, map[string]any{"id": "ci", "type": "env", "cacheTtl": "1m"})
		var reads atomic.Int32
		resolver := NewResolver(&fakeSource{configs: []Config{config}}, Environment{
			Getenv: func(string) (string, bool) { reads.Add(1); return "value", true },
			Now:    c.Now,
		})
		ref := Ref{Provider: "ci", Path: "TOKEN"}
		if _, err := resolver.Value(ctx, "ws", ref); err != nil {
			t.Fatal(err)
		}
		if got := resolver.CachedCount(); got != 1 {
			t.Fatalf("CachedCount = %d, want 1", got)
		}
		resolver.SetBrowserOpener(func(string) error { return nil })
		if got := resolver.CachedCount(); got != 0 {
			t.Errorf("CachedCount after SetBrowserOpener = %d, want 0", got)
		}
		if _, err := resolver.Value(ctx, "ws", ref); err != nil {
			t.Fatal(err)
		}
		if got := reads.Load(); got != 2 {
			// Only the cache eviction is observed here (CachedCount above and
			// this re-read); instance eviction is not asserted.
			t.Errorf("reads = %d, want 2 (the cached value was dropped and read again)", got)
		}
	})

	t.Run("in-flight read is invalidated", func(t *testing.T) {
		config := mustProvider(t, map[string]any{"id": "ci", "type": "env"})
		started, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		var once sync.Once
		resolver := NewResolver(&fakeSource{configs: []Config{config}}, Environment{
			Getenv: func(string) (string, bool) {
				once.Do(func() { close(started); <-release })
				return "value", true
			},
			Now: c.Now,
		})
		ref := Ref{Provider: "ci", Path: "TOKEN"}
		type result struct {
			value string
			err   error
		}
		done := make(chan result, 1)
		go func() {
			value, err := resolver.Value(ctx, "ws", ref)
			done <- result{value, err}
		}()
		<-started
		resolver.SetBrowserOpener(func(string) error { return nil })
		unblock()
		got := <-done
		if got.err == nil || KindOf(got.err) != KindUnavailable || !strings.Contains(got.err.Error(), "invalidated") {
			t.Errorf("in-flight read = %q, %v, want an invalidated error", got.value, got.err)
		}
	})
}

func TestResolverEdgesUnknownProvider(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	config := mustProvider(t, map[string]any{"id": "ci", "type": "env"})
	resolver := NewResolver(&fakeSource{configs: []Config{config}}, testEnv(nil, c))
	ctx := context.Background()
	ref := Ref{Provider: "nope", Path: "x"}
	calls := []struct {
		name string
		call func() error
	}{
		{"check", func() error { _, err := resolver.Check(ctx, "ws", "nope"); return err }},
		{"associate", func() error { _, err := resolver.Associate(ctx, "ws", "nope"); return err }},
		{"list", func() error { _, err := resolver.List(ctx, "ws", "nope", ""); return err }},
		{"fetch", func() error { _, _, err := resolver.Fetch(ctx, "ws", ref); return err }},
		{"refresh", func() error { _, _, err := resolver.Refresh(ctx, "ws", ref); return err }},
	}
	for _, tc := range calls {
		if err := tc.call(); KindOf(err) != KindInvalidRef {
			t.Errorf("%s: err = %v, want KindInvalidRef", tc.name, err)
		}
	}
}

func TestResolverEdgesProviderConstruction(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	// Hand-built config: ParseConfig would reject the type, but a persisted
	// workspace can still carry one, and every entry point must fail cleanly.
	bogus := Config{ID: "bad", Type: "bogus", Timeout: DefaultTimeout}
	resolver := NewResolver(&fakeSource{configs: []Config{bogus}}, testEnv(nil, c))
	ctx := context.Background()
	ref := Ref{Provider: "bad", Path: "x"}
	calls := []struct {
		name string
		call func() error
	}{
		{"check", func() error { _, err := resolver.Check(ctx, "ws", "bad"); return err }},
		{"associate", func() error { _, err := resolver.Associate(ctx, "ws", "bad"); return err }},
		{"list", func() error { _, err := resolver.List(ctx, "ws", "bad", ""); return err }},
		{"fetch", func() error { _, _, err := resolver.Fetch(ctx, "ws", ref); return err }},
	}
	for _, tc := range calls {
		err := tc.call()
		if KindOf(err) != KindInvalidRef || !strings.Contains(err.Error(), "unsupported provider type") {
			t.Errorf("%s: err = %v, want an unsupported provider type error", tc.name, err)
		}
	}
}

func TestResolverEdgesAssociate(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	ctx := context.Background()

	t.Run("untrusted provider", func(t *testing.T) {
		config := mustProvider(t, map[string]any{"id": "kp", "type": "keepassxc"})
		resolver := NewResolver(&fakeSource{configs: []Config{config}, untrusted: map[string]bool{"kp": true}}, testEnv(nil, c))
		if _, err := resolver.Associate(ctx, "ws", "kp"); KindOf(err) != KindUntrusted {
			t.Errorf("err = %v, want KindUntrusted", err)
		}
	})

	t.Run("provider without associate support", func(t *testing.T) {
		config := mustProvider(t, map[string]any{"id": "ci", "type": "env"})
		resolver := NewResolver(&fakeSource{configs: []Config{config}}, testEnv(nil, c))
		_, err := resolver.Associate(ctx, "ws", "ci")
		if KindOf(err) != KindInvalidRef || !strings.Contains(err.Error(), "does not connect this way") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("keepassxc association through the resolver", func(t *testing.T) {
		fake := newFakeKeePassXC()
		config := mustProvider(t, map[string]any{"id": "kp", "type": "keepassxc"})
		resolver := NewResolver(&fakeSource{configs: []Config{config}}, Environment{
			Getenv:   func(string) (string, bool) { return "", false },
			HomeDir:  func() (string, error) { return "/home/test", nil },
			ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist },
			Now:      c.Now,
			LookPath: func(name string) (string, error) {
				if name != keepassxcProxy {
					return "", errors.New("not found")
				}
				return "/opt/kp/keepassxc-proxy", nil
			},
			Spawn: fake.spawn,
		})
		credentials, err := resolver.Associate(ctx, "ws", "kp")
		if err != nil {
			t.Fatalf("Associate: %v", err)
		}
		if credentials["associationId"] != "adomnia laptop" || credentials["associationKey"] == "" {
			t.Errorf("credentials = %v", credentials)
		}
	})
}

func TestResolverEdgesList(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	ctx := context.Background()

	t.Run("provider cannot list", func(t *testing.T) {
		config := mustProvider(t, map[string]any{"id": "ci", "type": "env"})
		resolver := NewResolver(&fakeSource{configs: []Config{config}}, testEnv(nil, c))
		_, err := resolver.List(ctx, "ws", "ci", "")
		if KindOf(err) != KindInvalidRef || !strings.Contains(err.Error(), "cannot list") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("nil entries become an empty list", func(t *testing.T) {
		// A vault with no KV mounts lists nothing: the provider returns nil and
		// the resolver must hand the caller a non-nil empty slice.
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/sys/internal/ui/mounts" {
				rvWriteJSON(w, 200, `{"data":{"secret":{"database/":{"type":"database","options":{}}}}}`)
				return
			}
			rvWriteJSON(w, 404, `{"errors":[]}`)
		}))
		defer server.Close()
		config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL})
		resolver := NewResolver(&fakeSource{configs: []Config{config}}, testEnv(map[string]string{"VAULT_TOKEN": "t"}, c))
		entries, err := resolver.List(ctx, "ws", "v", "")
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if entries == nil || len(entries) != 0 {
			t.Errorf("entries = %v, want a non-nil empty list", entries)
		}
	})
}

func TestResolverEdgesPassworkDevice(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	config := mustProvider(t, map[string]any{"id": "pw", "type": "passwork", "address": "https://127.0.0.1:1", "auth": map[string]any{"method": "token"}})
	device := &PassworkDevice{}
	source := &rvPassworkDeviceSource{fakeSource: &fakeSource{configs: []Config{config}}, device: device}
	resolver := NewResolver(source, testEnv(nil, c))
	// provider() is the storage path that wires the device into a fresh
	// passwork provider; calling it directly avoids any network traffic.
	instance, _, err := resolver.provider("ws", config)
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	provider, ok := instance.(*passworkProvider)
	if !ok {
		t.Fatalf("instance = %T, want *passworkProvider", instance)
	}
	if provider.device != device {
		t.Error("the device from the source was not wired into the provider")
	}
}

func TestResolverEdgesResolve(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	ctx := context.Background()

	t.Run("no refs", func(t *testing.T) {
		resolver := NewResolver(&fakeSource{}, testEnv(nil, c))
		values, err := resolver.Resolve(ctx, "ws", nil)
		if err != nil || len(values) != 0 {
			t.Errorf("Resolve = %v, %v, want an empty result", values, err)
		}
	})

	t.Run("failures are sorted by ref", func(t *testing.T) {
		config := mustProvider(t, map[string]any{"id": "ci", "type": "env"})
		resolver := NewResolver(&fakeSource{configs: []Config{config}}, Environment{
			Getenv: func(key string) (string, bool) {
				if key == "GOOD" {
					return "yes", true
				}
				return "", false
			},
			Now: c.Now,
		})
		values, err := resolver.Resolve(ctx, "ws", []Ref{
			{Provider: "ci", Path: "B_MISSING"},
			{Provider: "ci", Path: "GOOD"},
			{Provider: "ci", Path: "A_MISSING"},
		})
		var resolveErr *ResolveError
		if !errors.As(err, &resolveErr) {
			t.Fatalf("err = %v, want *ResolveError", err)
		}
		if len(resolveErr.Failures) != 2 {
			t.Fatalf("failures = %v", resolveErr.Failures)
		}
		if resolveErr.Failures[0].Ref.Path != "A_MISSING" || resolveErr.Failures[1].Ref.Path != "B_MISSING" {
			t.Errorf("failures not sorted: %v", resolveErr.Failures)
		}
		if values[Ref{Provider: "ci", Path: "GOOD"}] != "yes" {
			t.Errorf("values = %v", values)
		}
	})
}

func TestResolverEdgesReadCancelledContext(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	resolver := NewResolver(&fakeSource{}, testEnv(nil, c))
	config := Config{ID: "stub", Timeout: DefaultTimeout}
	ref := Ref{Provider: "stub", Path: "x"}

	// The slot is free but the resolver mutex is held: the read takes the slot,
	// blocks on the mutex, and only then observes the cancellation. Holding the
	// mutex makes the interleaving deterministic instead of racing the cancel;
	// this is the only way to observe read's post-acquire cancellation check.
	limit := make(chan struct{})
	resolver.mu.Lock()
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := resolver.read(ctx, rvStubProvider{}, limit, config, ref)
		errCh <- err
	}()
	<-limit // the read took the slot and is now blocked on resolver.mu
	cancel()
	resolver.mu.Unlock()
	limit <- struct{}{} // release the deferred slot return so the read can finish
	if err := <-errCh; KindOf(err) != KindUnavailable || !strings.Contains(err.Error(), "cancelled") {
		t.Errorf("err = %v, want a cancelled transport error", err)
	}
}

func TestVaultEdgesSkipTLSVerify(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rvWriteJSON(w, 200, `{"data":{"data":{"password":"tls-ok"},"metadata":{"version":1}}}`)
	}))
	defer server.Close()
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	ctx := context.Background()
	ref := Ref{Provider: "v", Path: "secret/data/app", Field: "password"}

	insecure := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL, "skipTlsVerify": true})
	resolver := NewResolver(&fakeSource{configs: []Config{insecure}}, testEnv(map[string]string{"VAULT_TOKEN": "t"}, c))
	if value, err := resolver.Value(ctx, "ws", ref); err != nil || value != "tls-ok" {
		t.Errorf("skipTlsVerify Value = %q, %v, want the self-signed server accepted", value, err)
	}

	strict := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL})
	strictResolver := NewResolver(&fakeSource{configs: []Config{strict}}, testEnv(map[string]string{"VAULT_TOKEN": "t"}, c))
	if _, err := strictResolver.Value(ctx, "ws", ref); err == nil {
		t.Error("without skipTlsVerify the self-signed certificate must be rejected")
	}
}

func TestVaultEdgesCACert(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	ctx := context.Background()
	ref := Ref{Provider: "v", Path: "secret/data/app", Field: "password"}
	baseEnv := func() Environment {
		return Environment{
			Getenv: func(key string) (string, bool) { return "t", key == "VAULT_TOKEN" },
			Now:    c.Now,
		}
	}
	newResolver := func(config Config, env Environment) *Resolver {
		return NewResolver(&fakeSource{configs: []Config{config}}, env)
	}

	t.Run("home directory error", func(t *testing.T) {
		config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": "https://127.0.0.1:1", "caCert": "~/ca.pem"})
		env := baseEnv()
		env.HomeDir = func() (string, error) { return "", errors.New("no home") }
		_, err := newResolver(config, env).Value(ctx, "ws", ref)
		if KindOf(err) != KindUnavailable || !strings.Contains(err.Error(), "cannot read CA certificate") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("unreadable file", func(t *testing.T) {
		config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": "https://127.0.0.1:1", "caCert": "/certs/ca.pem"})
		env := baseEnv()
		env.HomeDir = func() (string, error) { return "/home/test", nil }
		env.ReadFile = func(string) ([]byte, error) { return nil, os.ErrNotExist }
		_, err := newResolver(config, env).Value(ctx, "ws", ref)
		if KindOf(err) != KindUnavailable || !strings.Contains(err.Error(), "cannot read CA certificate") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("file without certificates", func(t *testing.T) {
		config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": "https://127.0.0.1:1", "caCert": "/certs/ca.pem"})
		env := baseEnv()
		env.HomeDir = func() (string, error) { return "/home/test", nil }
		env.ReadFile = func(string) ([]byte, error) { return []byte("not a pem"), nil }
		_, err := newResolver(config, env).Value(ctx, "ws", ref)
		if KindOf(err) != KindUnavailable || !strings.Contains(err.Error(), "no PEM certificates") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("configured CA trusts the server", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rvWriteJSON(w, 200, `{"data":{"data":{"password":"ca-ok"},"metadata":{"version":1}}}`)
		}))
		defer server.Close()
		caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
		config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL, "caCert": "/certs/ca.pem"})
		env := baseEnv()
		env.HomeDir = func() (string, error) { return "/home/test", nil }
		env.ReadFile = func(path string) ([]byte, error) {
			if path == "/certs/ca.pem" {
				return caPEM, nil
			}
			return nil, os.ErrNotExist
		}
		value, err := newResolver(config, env).Value(ctx, "ws", ref)
		if err != nil || value != "ca-ok" {
			t.Errorf("Value = %q, %v, want the server trusted through the configured CA", value, err)
		}
	})
}

func TestVaultEdgesFetchResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/secret/data/badjson":
			rvWriteJSON(w, 200, `not json`)
		case "/v1/secret/data/nodata":
			rvWriteJSON(w, 200, `{}`)
		case "/v1/secret/data/unauthorized":
			rvWriteJSON(w, 401, `{"errors":["token expired","denied"]}`)
		case "/v1/secret/data/unauthorizedtext":
			w.WriteHeader(401)
			_, _ = w.Write([]byte("plain failure"))
		default:
			rvWriteJSON(w, 404, `{"errors":[]}`)
		}
	}))
	defer server.Close()
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL})
	resolver := NewResolver(&fakeSource{configs: []Config{config}}, testEnv(map[string]string{"VAULT_TOKEN": "t"}, c))
	ctx := context.Background()

	for _, tc := range []struct {
		name string
		ref  Ref
		kind Kind
		want string
	}{
		{"empty path", Ref{Provider: "v", Path: "  "}, KindInvalidRef, "path is empty"},
		{"invalid json", Ref{Provider: "v", Path: "secret/data/badjson"}, KindUnavailable, "unexpected answer"},
		{"no data", Ref{Provider: "v", Path: "secret/data/nodata"}, KindNotFound, "has no data"},
		{"unauthorized with vault errors", Ref{Provider: "v", Path: "secret/data/unauthorized"}, KindNotAuthenticated, "token expired; denied"},
		{"unauthorized with plain body", Ref{Provider: "v", Path: "secret/data/unauthorizedtext"}, KindNotAuthenticated, "HTTP 401"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolver.Value(ctx, "ws", tc.ref)
			if err == nil || KindOf(err) != tc.kind || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want kind %s containing %q", err, tc.kind, tc.want)
			}
		})
	}
}

func TestVaultEdgesForbiddenDropsLogin(t *testing.T) {
	fake, server := newVaultFixture(t)
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL, "cacheTtl": "0", "auth": map[string]any{"method": "approle", "roleId": "role-1"}})
	resolver := NewResolver(&fakeSource{configs: []Config{config}, credentials: map[string]string{"v.secretId": "sid"}}, testEnv(nil, c))
	ctx := context.Background()
	for range 2 {
		_, err := resolver.Value(ctx, "ws", Ref{Provider: "v", Path: "secret/data/locked"})
		if KindOf(err) != KindForbidden {
			t.Fatalf("err = %v, want KindForbidden", err)
		}
	}
	if got := fake.logins.Load(); got != 2 {
		t.Errorf("logins = %d, want 2: a 403 on login-based auth must drop the cached token", got)
	}
}

func TestVaultEdgesCheck(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	ctx := context.Background()

	t.Run("unreachable server", func(t *testing.T) {
		config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": "http://127.0.0.1:1", "timeout": "1s"})
		resolver := NewResolver(&fakeSource{configs: []Config{config}}, testEnv(map[string]string{"VAULT_TOKEN": "t"}, c))
		if _, err := resolver.Check(ctx, "ws", "v"); KindOf(err) != KindUnavailable {
			t.Errorf("err = %v, want KindUnavailable", err)
		}
	})

	t.Run("server error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rvWriteJSON(w, 500, `{"errors":["boom"]}`)
		}))
		defer server.Close()
		config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL})
		resolver := NewResolver(&fakeSource{configs: []Config{config}}, testEnv(map[string]string{"VAULT_TOKEN": "t"}, c))
		_, err := resolver.Check(ctx, "ws", "v")
		if err == nil || KindOf(err) != KindUnavailable || !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "boom") {
			t.Errorf("err = %v, want a 500 error carrying the vault message", err)
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rvWriteJSON(w, 200, `garbage`)
		}))
		defer server.Close()
		config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL})
		resolver := NewResolver(&fakeSource{configs: []Config{config}}, testEnv(map[string]string{"VAULT_TOKEN": "t"}, c))
		_, err := resolver.Check(ctx, "ws", "v")
		if err == nil || KindOf(err) != KindUnavailable || !strings.Contains(err.Error(), "unexpected answer from auth/token/lookup-self") {
			t.Errorf("err = %v", err)
		}
	})
}

func TestVaultEdgesTokenFromFile(t *testing.T) {
	_, server := newVaultFixture(t)
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL})
	files := map[string]string{filepath.Join("/home/test", ".vault-token"): "  hvs.test\n"}
	// No VAULT_TOKEN and no saved credential: the token must come from the CLI
	// home file, whitespace trimmed, or the fake vault answers 403.
	resolver := NewResolver(&fakeSource{configs: []Config{config}}, (&fakeTool{}).env(nil, files, c))
	value, err := resolver.Value(context.Background(), "ws", Ref{Provider: "v", Path: "secret/data/app", Field: "password"})
	if err != nil || value != "s3cr3t" {
		t.Errorf("Value = %q, %v, want the token read from the home file", value, err)
	}
}

func TestVaultEdgesAppRole(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	ctx := context.Background()
	newConfig := func(t *testing.T, address string) Config {
		t.Helper()
		return mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": address, "cacheTtl": "0", "auth": map[string]any{"method": "approle", "roleId": "role-1"}})
	}

	t.Run("secret id from the environment", func(t *testing.T) {
		fake, server := newVaultFixture(t)
		resolver := NewResolver(&fakeSource{configs: []Config{newConfig(t, server.URL)}}, testEnv(map[string]string{"VAULT_SECRET_ID": "sid"}, c))
		value, err := resolver.Value(ctx, "ws", Ref{Provider: "v", Path: "secret/data/app", Field: "password"})
		if err != nil || value != "s3cr3t" {
			t.Errorf("Value = %q, %v", value, err)
		}
		if fake.logins.Load() != 1 {
			t.Errorf("logins = %d, want 1", fake.logins.Load())
		}
	})

	t.Run("no secret id anywhere", func(t *testing.T) {
		_, server := newVaultFixture(t)
		resolver := NewResolver(&fakeSource{configs: []Config{newConfig(t, server.URL)}}, testEnv(nil, c))
		_, err := resolver.Value(ctx, "ws", Ref{Provider: "v", Path: "secret/data/app"})
		if err == nil || KindOf(err) != KindNotAuthenticated || !strings.Contains(err.Error(), "no AppRole secret_id") {
			t.Errorf("err = %v", err)
		}
	})
}

func TestVaultEdgesUserpassNoPassword(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	// The user name is configured, so the login must fail on the missing
	// password before any HTTP request is made.
	config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": "https://127.0.0.1:1", "auth": map[string]any{"method": "userpass", "username": "ada"}})
	resolver := NewResolver(&fakeSource{configs: []Config{config}}, testEnv(nil, c))
	_, err := resolver.Value(context.Background(), "ws", Ref{Provider: "v", Path: "secret/data/app"})
	if err == nil || KindOf(err) != KindNotAuthenticated || !strings.Contains(err.Error(), "no Userpass password") {
		t.Errorf("err = %v, want a missing password error", err)
	}
}

func TestVaultEdgesKubernetes(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	ctx := context.Background()

	t.Run("home directory error", func(t *testing.T) {
		config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": "https://127.0.0.1:1", "auth": map[string]any{"method": "kubernetes", "role": "web", "tokenPath": "~/token"}})
		env := Environment{
			Getenv:   func(string) (string, bool) { return "", false },
			HomeDir:  func() (string, error) { return "", errors.New("no home") },
			ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist },
			Now:      c.Now,
		}
		resolver := NewResolver(&fakeSource{configs: []Config{config}}, env)
		_, err := resolver.Value(ctx, "ws", Ref{Provider: "v", Path: "secret/data/app"})
		if err == nil || KindOf(err) != KindNotAuthenticated || !strings.Contains(err.Error(), "cannot read the service account token") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("rejected login names the method", func(t *testing.T) {
		_, server := newVaultFixture(t)
		config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL, "auth": map[string]any{"method": "kubernetes", "role": "web", "tokenPath": "/var/run/token"}})
		files := map[string]string{"/var/run/token": "wrong-jwt"}
		resolver := NewResolver(&fakeSource{configs: []Config{config}}, (&fakeTool{}).env(nil, files, c))
		_, err := resolver.Value(ctx, "ws", Ref{Provider: "v", Path: "secret/data/app"})
		if err == nil || KindOf(err) != KindNotAuthenticated || !strings.Contains(err.Error(), "Kubernetes login failed") {
			t.Errorf("err = %v, want a Kubernetes login failure", err)
		}
	})
}

func TestVaultEdgesLoginErrors(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	ctx := context.Background()
	ref := Ref{Provider: "v", Path: "secret/data/app"}
	approle := func(t *testing.T, address string) Config {
		t.Helper()
		return mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": address, "cacheTtl": "0", "auth": map[string]any{"method": "approle", "roleId": "role-1"}})
	}
	credentials := map[string]string{"v.secretId": "sid"}

	t.Run("login answer without a token", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rvWriteJSON(w, 200, `{}`)
		}))
		defer server.Close()
		resolver := NewResolver(&fakeSource{configs: []Config{approle(t, server.URL)}, credentials: credentials}, testEnv(nil, c))
		_, err := resolver.Value(ctx, "ws", ref)
		if err == nil || KindOf(err) != KindNotAuthenticated || !strings.Contains(err.Error(), "AppRole login returned no token") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("login connection refused", func(t *testing.T) {
		config := approle(t, "http://127.0.0.1:1")
		config.Timeout = time.Second
		resolver := NewResolver(&fakeSource{configs: []Config{config}, credentials: credentials}, testEnv(nil, c))
		_, err := resolver.Value(ctx, "ws", ref)
		if KindOf(err) != KindUnavailable {
			t.Errorf("err = %v, want KindUnavailable", err)
		}
	})

	t.Run("login server error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rvWriteJSON(w, 500, `{"errors":["boom"]}`)
		}))
		defer server.Close()
		resolver := NewResolver(&fakeSource{configs: []Config{approle(t, server.URL)}, credentials: credentials}, testEnv(nil, c))
		_, err := resolver.Value(ctx, "ws", ref)
		if err == nil || KindOf(err) != KindUnavailable || !strings.Contains(err.Error(), "500") {
			t.Errorf("err = %v, want a 500 login error", err)
		}
	})
}

func TestVaultEdgesConcurrentLogins(t *testing.T) {
	loginArrived := make(chan struct{})
	releaseLogin := make(chan struct{})
	arrived := sync.OnceFunc(func() { close(loginArrived) })
	var logins atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/auth/approle/login":
			logins.Add(1)
			arrived()
			<-releaseLogin
			rvWriteJSON(w, 200, `{"auth":{"client_token":"hvs.test","lease_duration":3600}}`)
		case "/v1/secret/data/app":
			rvWriteJSON(w, 200, `{"data":{"data":{"password":"p1"},"metadata":{"version":1}}}`)
		case "/v1/kv1/app":
			rvWriteJSON(w, 200, `{"data":{"token":"p2"}}`)
		default:
			rvWriteJSON(w, 404, `{"errors":[]}`)
		}
	}))
	defer server.Close()
	c := &clock{now: time.Unix(1_800_000_000, 0)}

	// cachedLogin only consults env.Now when a token is stored, so the clock is
	// the observable seam for proving where a goroutine is inside login().
	nowCalls := make(chan struct{}, 16)
	env := testEnv(nil, c)
	env.Now = func() time.Time {
		nowCalls <- struct{}{}
		return c.Now()
	}

	config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL, "cacheTtl": "0", "auth": map[string]any{"method": "approle", "roleId": "role-1"}})
	resolver := NewResolver(&fakeSource{configs: []Config{config}, credentials: map[string]string{"v.secretId": "sid"}}, env)
	instance, _, err := resolver.provider("ws", config)
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	provider, ok := instance.(*vaultProvider)
	if !ok {
		t.Fatalf("instance = %T, want *vaultProvider", instance)
	}
	// Pre-store an expired token: every cachedLogin probe then calls env.Now
	// and misses, which makes each probe observable through nowCalls.
	provider.mu.Lock()
	provider.loginToken = "stale"
	provider.loginExpiry = c.Now().Add(-time.Hour)
	provider.mu.Unlock()

	ctx := context.Background()
	type result struct {
		value string
		err   error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	wg.Go(func() {
		value, err := resolver.Value(ctx, "ws", Ref{Provider: "v", Path: "secret/data/app", Field: "password"})
		results <- result{value, err}
	})

	// Channel proof 1: the first login request is parked at the server, so its
	// goroutine holds the login mutex inside login(). Its two cachedLogin
	// probes (before and after taking the mutex) have already fired.
	<-loginArrived
	<-nowCalls
	<-nowCalls

	wg.Go(func() {
		value, err := resolver.Value(ctx, "ws", Ref{Provider: "v", Path: "kv1/app", Field: "token"})
		results <- result{value, err}
	})

	// Channel proof 2: the second goroutine executed its first cachedLogin
	// probe while the first login is still parked, so it is now contending for
	// the login mutex. No sleep is involved: the test waits for the proof.
	<-nowCalls
	close(releaseLogin)

	// The parked login now completes, stores the fresh token and releases the
	// mutex; the contending goroutine's second cachedLogin probe must see that
	// token and return it without a second HTTP login.
	wg.Wait()
	got := map[string]bool{}
	for range 2 {
		r := <-results
		if r.err != nil {
			t.Errorf("concurrent value: %v", r.err)
		}
		got[r.value] = true
	}
	if !got["p1"] || !got["p2"] {
		t.Errorf("values = %v, want p1 and p2", got)
	}
	if got := logins.Load(); got != 1 {
		t.Errorf("logins = %d, want 1 shared login", got)
	}
}

func TestVaultEdgesDoBadAddress(t *testing.T) {
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	// Hand-built config: ParseConfig would reject the address, but the request
	// builder must still fail cleanly on one that slips through.
	config := Config{ID: "v", Type: TypeVault, Address: "http://bad host/", Timeout: DefaultTimeout}
	resolver := NewResolver(&fakeSource{configs: []Config{config}}, testEnv(map[string]string{"VAULT_TOKEN": "t"}, c))
	_, err := resolver.Value(context.Background(), "ws", Ref{Provider: "v", Path: "secret/data/app"})
	if err == nil || KindOf(err) != KindInvalidRef || !strings.Contains(err.Error(), "invalid address or path") {
		t.Errorf("err = %v, want an invalid address error", err)
	}
}

func TestVaultEdgesDoBodyReadError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Error("response writer does not support hijacking")
			return
		}
		conn, buf, err := hijacker.Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		// Declare a body larger than what is sent, then drop the connection:
		// the client must see a read error, not a clean response.
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\nshort")
		_ = buf.Flush()
		_ = conn.Close()
	}))
	defer server.Close()
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	config := mustProvider(t, map[string]any{"id": "v", "type": "vault", "address": server.URL})
	resolver := NewResolver(&fakeSource{configs: []Config{config}}, testEnv(map[string]string{"VAULT_TOKEN": "t"}, c))
	_, err := resolver.Value(context.Background(), "ws", Ref{Provider: "v", Path: "secret/data/app"})
	if KindOf(err) != KindUnavailable {
		t.Errorf("err = %v, want a transport error for the truncated body", err)
	}
}

func TestVaultEdgesKV2Helpers(t *testing.T) {
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"secret/data/app", true},
		{"/secret/data/app/", true},
		{"a/data/b", true},
		{"secret/app", false},
		{"a/b/data", false},
		{"data", false},
		{"", false},
	} {
		if got := vaultKV2Path(tc.path); got != tc.want {
			t.Errorf("vaultKV2Path(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}

	for _, tc := range []struct {
		name  string
		value any
		want  bool
	}{
		{"nil", nil, false},
		{"not a map", "text", false},
		{"version", map[string]any{"version": float64(2)}, true},
		{"negative version", map[string]any{"version": float64(-1)}, false},
		{"created time", map[string]any{"created_time": "2026-01-01T00:00:00Z"}, true},
		{"deletion time", map[string]any{"deletion_time": "2026-01-02T00:00:00Z"}, true},
		{"empty created time", map[string]any{"created_time": ""}, false},
		{"destroyed", map[string]any{"destroyed": true}, true},
		{"destroyed not a bool", map[string]any{"destroyed": "yes"}, false},
		{"custom metadata", map[string]any{"custom_metadata": map[string]any{"team": "a"}}, true},
		{"custom metadata not a map", map[string]any{"custom_metadata": "no"}, false},
		{"empty map", map[string]any{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := vaultKV2Metadata(tc.value); got != tc.want {
				t.Errorf("vaultKV2Metadata(%v) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}

func TestVaultEdgesLoginName(t *testing.T) {
	// The mapping feeds user-facing login error messages; the OIDC and default
	// branches are not reachable without a browser flow, so the pure mapping is
	// checked directly.
	provider := &vaultProvider{}
	for method, want := range map[string]string{
		"approle":    "AppRole",
		"kubernetes": "Kubernetes",
		"oidc":       "OIDC",
		"ldap":       "LDAP",
		"userpass":   "Userpass",
		"token":      "Vault",
		"":           "Vault",
	} {
		provider.config.Auth.Method = method
		if got := provider.loginName(); got != want {
			t.Errorf("loginName(%q) = %q, want %q", method, got, want)
		}
	}
}
