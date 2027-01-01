package kafka

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/kafkaschema"
	"github.com/twmb/franz-go/pkg/sr/srfake"
)

func TestCovKafkaSchemaRequestSelectionPrecedence(t *testing.T) {
	tests := []struct {
		name string
		req  KafkaSchemaRequest
		want kafkaschema.Selection
	}{
		{
			name: "value legacy fields",
			req: KafkaSchemaRequest{
				Topic: " orders ", SchemaSubject: " legacy-value ",
				SchemaVersion: "2", SchemaMessage: "Order",
			},
			want: kafkaschema.Selection{Subject: "legacy-value", Version: "2", Message: "Order"},
		},
		{
			name: "key legacy fields",
			req: KafkaSchemaRequest{
				Config: KafkaBrokerConfig{Topic: "config-orders"}, Key: true,
				KeySchemaSubject: " key-subject ", KeySchemaVersion: "3", KeySchemaMessage: "KeyMessage",
			},
			want: kafkaschema.Selection{Subject: "key-subject", Version: "3", Message: "KeyMessage"},
		},
		{
			name: "key subject derived from request topic",
			req:  KafkaSchemaRequest{Topic: " requests ", Key: true},
			want: kafkaschema.Selection{Subject: "requests-key"},
		},
		{
			name: "value subject derived from config topic",
			req:  KafkaSchemaRequest{Config: KafkaBrokerConfig{Topic: " config-orders "}},
			want: kafkaschema.Selection{Subject: "config-orders-value"},
		},
		{
			name: "direct fields win over legacy fields",
			req: KafkaSchemaRequest{
				Subject: " direct ", Version: "7", Message: "Direct", Key: true,
				SchemaSubject: "legacy-value", SchemaVersion: "2", SchemaMessage: "Legacy",
				KeySchemaSubject: "legacy-key", KeySchemaVersion: "3", KeySchemaMessage: "LegacyKey",
			},
			want: kafkaschema.Selection{Subject: "direct", Version: "7", Message: "Direct"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.req.selection(); got != test.want {
				t.Fatalf("selection = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestCovKafkaSchemaRequestBrokerConfigFallbacks(t *testing.T) {
	direct := &SchemaRegistryConfig{URL: "http://direct.test"}
	wrapped := &SchemaRegistryConfig{URL: "http://wrapped.test"}
	req := KafkaSchemaRequest{SchemaRegistry: direct, Topic: "request-topic"}

	got := req.brokerConfig()
	if got.SchemaRegistry != direct || got.Topic != "request-topic" {
		t.Fatalf("direct fallbacks = %+v", got)
	}

	req.Config = KafkaBrokerConfig{SchemaRegistry: wrapped, Topic: "wrapped-topic"}
	got = req.brokerConfig()
	if got.SchemaRegistry != wrapped || got.Topic != "wrapped-topic" {
		t.Fatalf("wrapped config must win: %+v", got)
	}
}

func TestCovKafkaRegistryConfigHelpers(t *testing.T) {
	if got := registryUser(nil); got != "" {
		t.Fatalf("nil registry user = %q", got)
	}
	if got := registryUser(&SchemaRegistryConfig{User: "primary", Username: "secondary"}); got != "primary" {
		t.Fatalf("User must take precedence, got %q", got)
	}
	if got := registryUser(&SchemaRegistryConfig{Username: "secondary"}); got != "secondary" {
		t.Fatalf("Username fallback = %q", got)
	}
	if got := registryTLSFiles(nil); got != (TLSFiles{}) {
		t.Fatalf("nil TLS files = %+v", got)
	}
	want := TLSFiles{CAFile: "ca.pem", CertFile: "cert.pem", KeyFile: "key.pem", InsecureSkipVerify: true}
	got := registryTLSFiles(&SchemaRegistryConfig{
		CAFile: want.CAFile, CertFile: want.CertFile, KeyFile: want.KeyFile, InsecureSkipVerify: true,
	})
	if got != want {
		t.Fatalf("TLS files = %+v, want %+v", got, want)
	}
}

func TestCovKafkaRedactRegistryErrorForms(t *testing.T) {
	if got := redactRegistryError(nil, nil); got != "" {
		t.Fatalf("nil error = %q", got)
	}
	plain := errors.New("plain failure")
	if got := redactRegistryError(plain, nil); got != plain.Error() {
		t.Fatalf("nil config changed the error: %q", got)
	}

	const password = "p @/?"
	registryURL := (&url.URL{
		Scheme: "http", Host: "registry.test", User: url.UserPassword("url-user", "url pass"),
	}).String()
	cfg := &SchemaRegistryConfig{
		URL: registryURL, User: "primary-user", Username: "secondary-user", Password: password,
	}
	parsed, err := url.Parse(registryURL)
	if err != nil {
		t.Fatal(err)
	}
	urlPassword, _ := parsed.User.Password()
	secrets := []string{
		password, url.QueryEscape(password), url.PathEscape(password),
		"primary-user", "secondary-user",
		base64.StdEncoding.EncodeToString([]byte("primary-user:" + password)),
		base64.StdEncoding.EncodeToString([]byte("secondary-user:" + password)),
		parsed.User.String(), parsed.User.Username(),
		urlPassword, url.QueryEscape(urlPassword), url.PathEscape(urlPassword),
	}
	got := redactRegistryError(errors.New(strings.Join(secrets, " | ")), cfg)
	for _, secret := range secrets {
		if secret != "" && strings.Contains(got, secret) {
			t.Errorf("redacted error contains %q: %s", secret, got)
		}
	}
	if !strings.Contains(got, "[redacted]") {
		t.Fatalf("error was not redacted: %q", got)
	}
}

func TestCovKafkaRedactRegistryErrorURLEdgeCases(t *testing.T) {
	t.Run("malformed URL still redacts the configured password", func(t *testing.T) {
		got := redactRegistryError(errors.New("rejected secret-token"), &SchemaRegistryConfig{
			URL: "://bad", Password: "secret-token",
		})
		if strings.Contains(got, "secret-token") || !strings.Contains(got, "[redacted]") {
			t.Fatalf("redacted error = %q", got)
		}
	})

	t.Run("username only URL userinfo", func(t *testing.T) {
		got := redactRegistryError(errors.New("url-user failed"), &SchemaRegistryConfig{
			URL: "http://url-user@registry.test",
		})
		if strings.Contains(got, "url-user") || !strings.Contains(got, "[redacted]") {
			t.Fatalf("redacted error = %q", got)
		}
	})

	t.Run("empty config leaves an ordinary error unchanged", func(t *testing.T) {
		const message = "ordinary failure"
		if got := redactRegistryError(errors.New(message), &SchemaRegistryConfig{}); got != message {
			t.Fatalf("error = %q, want %q", got, message)
		}
	})
}

func TestCovKafkaRedactedErrorPreservesCause(t *testing.T) {
	if err := redactedError(nil, nil); err != nil {
		t.Fatalf("nil cause returned %v", err)
	}
	cause := errors.New("registry rejected secret-token")
	err := redactedError(cause, &SchemaRegistryConfig{Password: "secret-token"})
	if !errors.Is(err, cause) {
		t.Fatalf("wrapped cause is not preserved: %v", err)
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("wrapped error leaked the credential: %v", err)
	}
}

func TestCovKafkaNewSchemaRegistryValidatesConfig(t *testing.T) {
	fake := srfake.New()
	t.Cleanup(fake.Close)

	for _, cfg := range []KafkaBrokerConfig{
		{},
		{SchemaRegistry: &SchemaRegistryConfig{URL: "  "}},
	} {
		registry, cleanup, err := newSchemaRegistry(cfg)
		if err != nil || registry != nil || cleanup == nil {
			t.Fatalf("disabled registry = %v, cleanupNil = %t, err = %v", registry, cleanup == nil, err)
		}
		cleanup()
	}

	missingCA := filepath.Join(t.TempDir(), "missing-ca.pem")
	if _, cleanup, err := newSchemaRegistry(KafkaBrokerConfig{SchemaRegistry: &SchemaRegistryConfig{
		URL: fake.URL(), CAFile: missingCA,
	}}); err == nil || !strings.Contains(err.Error(), "read CA file") || cleanup == nil {
		t.Fatalf("missing CA cleanupNil = %t, err = %v", cleanup == nil, err)
	} else {
		cleanup()
	}

	for _, test := range []struct {
		name string
		auth string
		want string
	}{
		{name: "basic needs a user", auth: "basic", want: "username"},
		{name: "bearer needs a token", auth: "bearer", want: "token"},
		{name: "unknown auth", auth: "digest", want: "unknown Schema Registry authentication"},
	} {
		t.Run(test.name, func(t *testing.T) {
			registry, cleanup, err := newSchemaRegistry(KafkaBrokerConfig{SchemaRegistry: &SchemaRegistryConfig{
				URL: fake.URL(), Auth: test.auth,
			}})
			if err == nil || !strings.Contains(err.Error(), test.want) || registry != nil || cleanup == nil {
				t.Fatalf("registry = %v, cleanupNil = %t, err = %v", registry, cleanup == nil, err)
			}
			cleanup()
		})
	}

	registry, cleanup, err := newSchemaRegistry(KafkaBrokerConfig{SchemaRegistry: &SchemaRegistryConfig{
		URL: fake.URL(), InsecureSkipVerify: true,
	}})
	if err != nil || registry == nil || cleanup == nil {
		t.Fatalf("valid registry = %v, cleanupNil = %t, err = %v", registry, cleanup == nil, err)
	}
	cleanup()
}

type covKafkaRejectTransport struct{}

func (covKafkaRejectTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("unexpected registry request")
}

func TestCovKafkaSchemaRegistryRejectsUnavailableDefaultTransport(t *testing.T) {
	fake := srfake.New()
	t.Cleanup(fake.Close)
	original := http.DefaultTransport
	http.DefaultTransport = covKafkaRejectTransport{}
	t.Cleanup(func() { http.DefaultTransport = original })

	registry, cleanup, err := newSchemaRegistry(KafkaBrokerConfig{SchemaRegistry: &SchemaRegistryConfig{URL: fake.URL()}})
	if err == nil || !strings.Contains(err.Error(), "default HTTP transport") || registry != nil || cleanup == nil {
		t.Fatalf("registry = %v, cleanupNil = %t, err = %v", registry, cleanup == nil, err)
	}
	cleanup()
}

func TestCovKafkaDecodeSchemaRequestValidation(t *testing.T) {
	w := httptest.NewRecorder()
	if _, ok := decodeSchemaRequest(w, httptest.NewRequest(http.MethodGet, "/kafka/schema", nil)); ok || w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET = %v, %d", ok, w.Code)
	}

	w = httptest.NewRecorder()
	if _, ok := decodeSchemaRequest(w, httptest.NewRequest(http.MethodPost, "/kafka/schema", strings.NewReader("{bad"))); ok || w.Code != http.StatusBadRequest {
		t.Fatalf("bad JSON = %v, %d", ok, w.Code)
	}

	w = httptest.NewRecorder()
	req, ok := decodeSchemaRequest(w, httptest.NewRequest(http.MethodPost, "/kafka/schema", strings.NewReader(
		`{"schemaRegistry":{"url":"http://registry.test"},"topic":"orders"}`,
	)))
	if !ok || req.SchemaRegistry == nil || req.SchemaRegistry.URL != "http://registry.test" || req.Topic != "orders" {
		t.Fatalf("valid request = %+v, %v", req, ok)
	}
}

func TestCovKafkaSchemaRegistryForRequestValidation(t *testing.T) {
	w := httptest.NewRecorder()
	registry, cleanup, ok := schemaRegistryForRequest(w, KafkaSchemaRequest{})
	if ok || registry != nil || cleanup == nil || w.Code != http.StatusBadRequest {
		t.Fatalf("missing URL = %v, cleanupNil = %t, ok = %v, status = %d", registry, cleanup == nil, ok, w.Code)
	}
	cleanup()

	fake := srfake.New()
	t.Cleanup(fake.Close)
	w = httptest.NewRecorder()
	registry, cleanup, ok = schemaRegistryForRequest(w, KafkaSchemaRequest{SchemaRegistry: &SchemaRegistryConfig{
		URL: fake.URL(), Auth: "basic",
	}})
	if ok || registry != nil || cleanup == nil || w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "username") {
		t.Fatalf("invalid auth = %v, cleanupNil = %t, ok = %v, status = %d, %s", registry, cleanup == nil, ok, w.Code, w.Body.String())
	}
	cleanup()
}

func TestCovKafkaSchemaHandlersValidateRegistryRequests(t *testing.T) {
	if code, out := call(t, kafkaSchemaSubjectsHandler, `{}`); code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "Registry URL") {
		t.Fatalf("subjects without registry = %d, %v", code, out)
	}
	if code, out := call(t, kafkaSchemaDescribeHandler, `{"subject":"orders-value"}`); code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "Registry URL") {
		t.Fatalf("describe without registry = %d, %v", code, out)
	}

	fake := srfake.New()
	t.Cleanup(fake.Close)
	body := `{"config":{"schemaRegistry":{"url":"` + fake.URL() + `"}},"subject":"missing-value"}`
	if code, out := call(t, kafkaSchemaDescribeHandler, body); code != http.StatusBadGateway || !strings.Contains(out["error"].(string), "no subject") {
		t.Fatalf("missing subject = %d, %v", code, out)
	}
}

func TestCovKafkaHandlersRejectInvalidRegistryBeforeBroker(t *testing.T) {
	broker := fakeCluster(t, nil)
	fake := srfake.New()
	t.Cleanup(fake.Close)
	config := fmt.Sprintf(
		`{"brokers":[%q],"topic":%q,"schemaRegistry":{"url":%q,"auth":"basic"}}`,
		broker.Addr(), testTopic, fake.URL(),
	)
	tests := []struct {
		name    string
		handler http.HandlerFunc
		body    string
	}{
		{name: "produce", handler: kafkaProduceHandler, body: fmt.Sprintf(`{"config":%s,"value":"v"}`, config)},
		{name: "consume", handler: kafkaConsumeHandler, body: fmt.Sprintf(`{"config":%s}`, config)},
		{name: "browse", handler: kafkaBrowseMessagesHandler, body: fmt.Sprintf(`{"config":%s,"topic":%q}`, config, testTopic)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := len(broker.History())
			code, out := call(t, test.handler, test.body)
			if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "username") {
				t.Fatalf("response = %d, %v", code, out)
			}
			if after := len(broker.History()); after != before {
				t.Fatalf("handler contacted the broker before rejecting the registry config: %d -> %d", before, after)
			}
		})
	}
}
