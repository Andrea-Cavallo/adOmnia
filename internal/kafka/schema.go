package kafka

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httputil"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/kafkaschema"
	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"
)

const schemaRegistryTimeout = 10 * time.Second

// SchemaRegistryConfig contains the connection settings supplied by the caller for
// one Kafka operation. Password is already resolved by the caller; this package
// never looks it up in a global secret store and never logs it.
type SchemaRegistryConfig struct {
	URL                string `json:"url"`
	Auth               string `json:"auth,omitempty"`
	User               string `json:"user,omitempty"`
	Username           string `json:"username,omitempty"`
	Password           string `json:"password,omitempty"`
	CAFile             string `json:"caFile,omitempty"`
	CertFile           string `json:"certFile,omitempty"`
	KeyFile            string `json:"keyFile,omitempty"`
	InsecureSkipVerify bool   `json:"insecureSkipVerify,omitempty"`
}

// KafkaSchemaRequest is the common body for registry subject and describe routes.
// Config is the normal wrapped form; SchemaRegistry also accepts a direct registry
// settings object for small administration clients.
type KafkaSchemaRequest struct {
	Config           KafkaBrokerConfig     `json:"config"`
	SchemaRegistry   *SchemaRegistryConfig `json:"schemaRegistry,omitempty"`
	Topic            string                `json:"topic,omitempty"`
	Subject          string                `json:"subject,omitempty"`
	Version          string                `json:"version,omitempty"`
	Message          string                `json:"message,omitempty"`
	Key              bool                  `json:"key,omitempty"`
	SchemaSubject    string                `json:"schemaSubject,omitempty"`
	SchemaVersion    string                `json:"schemaVersion,omitempty"`
	SchemaMessage    string                `json:"schemaMessage,omitempty"`
	KeySchemaSubject string                `json:"keySchemaSubject,omitempty"`
	KeySchemaVersion string                `json:"keySchemaVersion,omitempty"`
	KeySchemaMessage string                `json:"keySchemaMessage,omitempty"`
}

func (r KafkaSchemaRequest) brokerConfig() KafkaBrokerConfig {
	cfg := r.Config
	if cfg.SchemaRegistry == nil {
		cfg.SchemaRegistry = r.SchemaRegistry
	}
	if cfg.Topic == "" {
		cfg.Topic = r.Topic
	}
	return cfg
}

func (r KafkaSchemaRequest) selection() kafkaschema.Selection {
	topic := strings.TrimSpace(r.Topic)
	if topic == "" {
		topic = strings.TrimSpace(r.Config.Topic)
	}
	subject, version, message := r.Subject, r.Version, r.Message
	if r.Key {
		if subject == "" {
			subject = r.KeySchemaSubject
		}
		if version == "" {
			version = r.KeySchemaVersion
		}
		if message == "" {
			message = r.KeySchemaMessage
		}
	} else {
		if subject == "" {
			subject = r.SchemaSubject
		}
		if version == "" {
			version = r.SchemaVersion
		}
		if message == "" {
			message = r.SchemaMessage
		}
	}
	subject = strings.TrimSpace(subject)
	if subject == "" && topic != "" {
		subject = topic + schemaSubjectSuffix(r.Key)
	}
	return kafkaschema.Selection{Subject: subject, Version: version, Message: message}
}

func schemaSubjectSuffix(key bool) string {
	if key {
		return "-key"
	}
	return "-value"
}

func registryUser(cfg *SchemaRegistryConfig) string {
	if cfg == nil {
		return ""
	}
	if cfg.User != "" {
		return cfg.User
	}
	return cfg.Username
}

func registryTLSFiles(cfg *SchemaRegistryConfig) TLSFiles {
	if cfg == nil {
		return TLSFiles{}
	}
	return TLSFiles{CAFile: cfg.CAFile, CertFile: cfg.CertFile, KeyFile: cfg.KeyFile, InsecureSkipVerify: cfg.InsecureSkipVerify}
}

// newSchemaRegistry constructs a request-scoped registry and returns the cleanup
// that owns its idle HTTP connections. A nil registry means registry support was
// not requested, not that construction failed.
func newSchemaRegistry(cfg KafkaBrokerConfig) (*kafkaschema.Registry, func(), error) {
	settings := cfg.SchemaRegistry
	if settings == nil || strings.TrimSpace(settings.URL) == "" {
		return nil, func() {}, nil
	}
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, func() {}, errors.New("the default HTTP transport is unavailable")
	}
	transport := base.Clone()
	netroute.Apply(transport)
	tlsConfig, err := registryTLSFiles(settings).tlsConfig()
	if err != nil {
		return nil, func() {}, err
	}
	if tlsConfig != nil {
		transport.TLSClientConfig = tlsConfig
	}
	registry, err := kafkaschema.NewSchemaRegistry(kafkaschema.Config{
		URL: settings.URL, Auth: settings.Auth, User: registryUser(settings), Password: settings.Password,
		Transport: transport, Insecure: settings.InsecureSkipVerify,
	})
	if err != nil {
		transport.CloseIdleConnections()
		return nil, func() {}, err
	}
	return registry, transport.CloseIdleConnections, nil
}

// redactRegistryError removes both the raw credential and the forms that HTTP
// authentication and URL userinfo can put in an error string.
func redactRegistryError(err error, cfg *SchemaRegistryConfig) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if cfg == nil {
		return text
	}
	secrets := []string{cfg.Password, url.QueryEscape(cfg.Password), url.PathEscape(cfg.Password)}
	for _, user := range []string{cfg.User, cfg.Username} {
		if user == "" {
			continue
		}
		secrets = append(secrets, user+":"+cfg.Password)
		secrets = append(secrets, base64.StdEncoding.EncodeToString([]byte(user+":"+cfg.Password)))
		secrets = append(secrets, user)
	}
	if parsed, parseErr := url.Parse(cfg.URL); parseErr == nil && parsed.User != nil {
		secrets = append(secrets, parsed.User.String(), parsed.User.Username())
		if password, ok := parsed.User.Password(); ok {
			secrets = append(secrets, password, url.QueryEscape(password), url.PathEscape(password))
		}
	}
	for _, secret := range secrets {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "[redacted]")
		}
	}
	return text
}

func writeSchemaRegistryError(w http.ResponseWriter, err error, cfg *SchemaRegistryConfig, status int) {
	httputil.JSONError(w, redactRegistryError(err, cfg), status)
}

func decodeSchemaRequest(w http.ResponseWriter, r *http.Request) (KafkaSchemaRequest, bool) {
	var req KafkaSchemaRequest
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return req, false
	}
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return req, false
	}
	return req, true
}

func schemaRegistryForRequest(w http.ResponseWriter, req KafkaSchemaRequest) (*kafkaschema.Registry, func(), bool) {
	cfg := req.brokerConfig()
	if cfg.SchemaRegistry == nil || strings.TrimSpace(cfg.SchemaRegistry.URL) == "" {
		httputil.JSONError(w, "enter the Schema Registry URL", http.StatusBadRequest)
		return nil, func() {}, false
	}
	registry, cleanup, err := newSchemaRegistry(cfg)
	if err != nil {
		writeSchemaRegistryError(w, err, cfg.SchemaRegistry, http.StatusBadRequest)
		return nil, func() {}, false
	}
	return registry, cleanup, true
}

// kafkaSchemaSubjectsHandler lists subjects visible to the supplied registry identity.
func kafkaSchemaSubjectsHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeSchemaRequest(w, r)
	if !ok {
		return
	}
	registry, cleanup, ok := schemaRegistryForRequest(w, req)
	if !ok {
		return
	}
	defer cleanup()
	ctx, cancel := context.WithTimeout(r.Context(), schemaRegistryTimeout)
	defer cancel()
	subjects, err := registry.ListSubjects(ctx)
	if err != nil {
		writeSchemaRegistryError(w, err, req.brokerConfig().SchemaRegistry, http.StatusBadGateway)
		return
	}
	sort.Strings(subjects)
	w.Header().Set("Content-Type", "application/json")
	_ = jsonutil.MarshalWrite(w, map[string]any{"ok": true, "subjects": subjects})
}

// kafkaSchemaDescribeHandler returns the selected subject version and its messages.
func kafkaSchemaDescribeHandler(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeSchemaRequest(w, r)
	if !ok {
		return
	}
	selection := req.selection()
	if selection.Subject == "" {
		httputil.JSONError(w, "subject or topic required", http.StatusBadRequest)
		return
	}
	registry, cleanup, ok := schemaRegistryForRequest(w, req)
	if !ok {
		return
	}
	defer cleanup()
	ctx, cancel := context.WithTimeout(r.Context(), schemaRegistryTimeout)
	defer cancel()
	details, err := registry.DescribeSchema(ctx, selection)
	if err != nil {
		writeSchemaRegistryError(w, err, req.brokerConfig().SchemaRegistry, http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = jsonutil.MarshalWrite(w, map[string]any{"ok": true, "details": details})
}
