package kafkaschema

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/sr"
)

const (
	maxSchemaBytes   = 4 << 20
	maxReferences    = 64
	requestTimeout   = 10 * time.Second
	loadTimeout      = 20 * time.Second
	retryAfter       = 30 * time.Second
	maxCachedSchemas = 512
)

// Config configures a Registry. Transport controls TLS behavior, while Insecure
// keeps cache entries for different transport security settings separate.
type Config struct {
	URL       string
	Auth      string
	User      string
	Password  string
	Transport http.RoundTripper
	Insecure  bool
}

// Info identifies the schema and message used for a payload.
type Info struct {
	ID      int    `json:"id,omitempty"`
	GUID    string `json:"guid,omitempty"`
	Subject string `json:"subject,omitempty"`
	Version int    `json:"version,omitempty"`
	Type    string `json:"type"`
	Message string `json:"message,omitempty"`
	File    string `json:"file,omitempty"`
}

// Result contains decoded JSON, schema metadata, and any validation mismatch.
type Result struct {
	JSON     []byte
	Info     Info
	Mismatch string
}

type registryIdentity struct {
	address, auth, user, password string
	insecure                      bool
}

type schemaKey struct {
	registry registryIdentity
	id       int
	guid     string
}

type loadedSchema struct {
	info     Info
	versions []sr.SubjectVersion
	source   string
	codec
}

type codec struct {
	decode   func(payload message) (Result, error)
	decodeAs func(body []byte, messageName string) (Result, error)
	encode   func(text, messageName string) (encoded, error)
	example  func(messageName string) (string, error)
	messages []string
	topLevel int
}

type encoded struct {
	index   []int
	payload []byte
	message string
}

type failure struct {
	err error
	at  time.Time
}

// Registry loads and caches schemas from a Confluent-compatible Schema Registry.
type Registry struct {
	client   *sr.Client
	identity registryIdentity
	mu       sync.Mutex
	failed   map[schemaKey]failure
	down     failure
}

type schemaCache struct {
	mu      sync.Mutex
	entries map[schemaKey]*loadedSchema
}

// schemas is shared by short-lived Registry values. Identity keys isolate credentials,
// and the fixed entry bound caps memory across all users of the cache.
var schemas = schemaCache{entries: map[schemaKey]*loadedSchema{}}

func (c *schemaCache) get(key schemaKey) *loadedSchema {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.entries[key]
}

func (c *schemaCache) put(key schemaKey, schema *loadedSchema) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= maxCachedSchemas {
		clear(c.entries)
	}
	c.entries[key] = schema
}

type limitedTransport struct {
	next http.RoundTripper
}

type limitedBody struct {
	io.Reader
	io.Closer
}

func (t limitedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = limitedBody{&limitedReader{next: resp.Body, left: maxSchemaBytes}, resp.Body}
	return resp, nil
}

type limitedReader struct {
	next io.Reader
	left int
}

func (r *limitedReader) Read(p []byte) (int, error) {
	n, err := r.next.Read(p)
	r.left -= n
	if r.left < 0 {
		return 0, errors.New("the response is larger than 4 MiB")
	}
	return n, err
}

// NewSchemaRegistry validates cfg and constructs a Registry with bounded responses and redirects.
func NewSchemaRegistry(cfg Config) (*Registry, error) {
	address := strings.TrimSpace(cfg.URL)
	parsed, err := url.Parse(address)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("the Schema Registry URL must start with http:// or https://")
	}
	transport := cfg.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	opts := []sr.ClientOpt{
		sr.URLs(address),
		sr.UserAgent("adOmnia"),
		sr.HTTPClient(&http.Client{
			Timeout:   requestTimeout,
			Transport: limitedTransport{transport},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many redirects")
				}
				if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
					return errors.New("refused a redirect from https to http")
				}
				return nil
			},
		}),
	}
	switch cfg.Auth {
	case "", "none":
	case "basic":
		if cfg.User == "" {
			return nil, errors.New("enter the Schema Registry username")
		}
		opts = append(opts, sr.BasicAuth(cfg.User, cfg.Password))
	case "bearer":
		if cfg.Password == "" {
			return nil, errors.New("enter the Schema Registry token")
		}
		opts = append(opts, sr.BearerToken(cfg.Password))
	default:
		return nil, fmt.Errorf("unknown Schema Registry authentication %q", cfg.Auth)
	}
	client, err := sr.NewClient(opts...)
	if err != nil {
		return nil, err
	}
	identity := registryIdentity{address: address, auth: cfg.Auth, user: cfg.User, password: cfg.Password, insecure: cfg.Insecure}
	return &Registry{client: client, identity: identity, failed: map[schemaKey]failure{}}, nil
}

// ListSubjects returns the subject names visible to the configured registry identity.
func (r *Registry) ListSubjects(ctx context.Context) ([]string, error) {
	subjects, err := r.client.Subjects(ctx)
	if err != nil {
		return nil, describe(err)
	}
	return subjects, nil
}

func describe(err error) error {
	var response *sr.ResponseError
	if !errors.As(err, &response) {
		if transport, ok := errors.AsType[*url.Error](err); ok {
			err = transport.Err
		}
		return fmt.Errorf("could not reach the Schema Registry: %w", err)
	}
	switch response.StatusCode {
	case http.StatusUnauthorized:
		return errors.New("the Schema Registry rejected the sign-in (401); check its username and password in Settings")
	case http.StatusForbidden:
		return errors.New("the Schema Registry account has no access to this schema (403)")
	}
	message := response.Error()
	if len(message) > 300 {
		message = strings.ToValidUTF8(message[:300], "") + "…"
	}
	return fmt.Errorf("the Schema Registry answered %d: %s", response.StatusCode, message)
}

func registryWide(err error) bool {
	var response *sr.ResponseError
	if !errors.As(err, &response) {
		return true
	}
	return response.StatusCode == http.StatusUnauthorized || response.StatusCode >= 500
}

func notFound(err error) bool {
	var response *sr.ResponseError
	return errors.As(err, &response) && response.StatusCode == http.StatusNotFound
}

func (r *Registry) schema(ctx context.Context, id int, guid string) (*loadedSchema, error) {
	key := schemaKey{registry: r.identity, id: id, guid: guid}
	if loaded := schemas.get(key); loaded != nil {
		return loaded, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if f, ok := r.failed[key]; ok && time.Since(f.at) < retryAfter {
		return nil, f.err
	}
	if r.down.err != nil && time.Since(r.down.at) < retryAfter {
		return nil, r.down.err
	}
	loadCtx, cancel := context.WithTimeout(ctx, loadTimeout)
	defer cancel()
	loaded, wide, err := r.load(loadCtx, id, guid)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		f := failure{err: err, at: time.Now()}
		if wide {
			r.down = f
		} else {
			r.failed[key] = f
		}
		return nil, err
	}
	schemas.put(key, loaded)
	return loaded, nil
}

func (r *Registry) load(ctx context.Context, id int, guid string) (*loadedSchema, bool, error) {
	var schema sr.Schema
	var err error
	name := fmt.Sprintf("schema ID %d", id)
	if guid != "" {
		name = "schema " + guid
		var found sr.SubjectSchema
		found, err = r.client.SchemaByGUID(ctx, guid)
		schema, id = found.Schema, found.ID
	} else {
		schema, err = r.client.SchemaByID(ctx, id)
	}
	if err != nil {
		if notFound(err) {
			return nil, false, fmt.Errorf("%s is not in this Schema Registry", name)
		}
		return nil, registryWide(err), describe(err)
	}
	refs, err := r.references(ctx, schema.References)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", name, err)
	}
	loaded := &loadedSchema{info: Info{ID: id, GUID: guid, Type: schema.Type.String()}, source: schema.Schema}
	switch schema.Type {
	case sr.TypeAvro:
		loaded.codec, err = avroCodec(schema.Schema, refs)
	case sr.TypeProtobuf:
		loaded.codec, err = protobufCodec(ctx, schema.Schema, refs)
	case sr.TypeJSON:
		loaded.codec, err = jsonSchemaCodec(schema.Schema, refs)
	default:
		err = fmt.Errorf("unsupported schema type %s", schema.Type)
	}
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", name, err)
	}
	if id == 0 {
		if ids, err := r.client.SchemaIDsByGUID(ctx, guid); err == nil && len(ids) > 0 {
			id = ids[0].ID
			loaded.info.ID = id
		}
	}
	if id > 0 {
		if versions, err := r.client.SchemaVersionsByID(ctx, id); err == nil {
			loaded.versions = versions
		}
	}
	return loaded, false, nil
}

type reference struct {
	name   string
	schema string
}

func (r *Registry) references(ctx context.Context, wanted []sr.SchemaReference) ([]reference, error) {
	var out []reference
	seen := map[string]bool{}
	var visit func(refs []sr.SchemaReference) error
	visit = func(refs []sr.SchemaReference) error {
		for _, ref := range refs {
			key := fmt.Sprintf("%s\x00%s\x00%d", ref.Name, ref.Subject, ref.Version)
			if seen[key] {
				continue
			}
			seen[key] = true
			if len(seen) > maxReferences {
				return fmt.Errorf("the schema has more than %d references", maxReferences)
			}
			found, err := r.client.SchemaByVersion(ctx, ref.Subject, ref.Version)
			if err != nil {
				return fmt.Errorf("reference %s: %w", ref.Name, describe(err))
			}
			if err := visit(found.References); err != nil {
				return err
			}
			out = append(out, reference{name: ref.Name, schema: found.Schema.Schema})
		}
		return nil
	}
	return out, visit(wanted)
}

func (s *loadedSchema) infoFor(subject string) Info {
	info := s.info
	for i, version := range s.versions {
		if i == 0 || version.Subject == subject {
			info.Subject, info.Version = version.Subject, version.Version
		}
	}
	return info
}
