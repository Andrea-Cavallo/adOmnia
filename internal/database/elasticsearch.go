package database

import (
	"bytes"
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Elasticsearch speaks REST+JSON, so the stdlib HTTP client is the whole driver:
// no SDK pinned to one major version. Supported: 7.x, 8.x and 9.x.
const esMinMajor = 7

type esClient struct {
	http *http.Client
	base *url.URL
	auth string // Authorization header value; never logged or returned
}

// openElasticsearch: user + password → Basic auth; password without user → API key.
func openElasticsearch(c dbConnectionRequest) (*esClient, error) {
	raw := strings.TrimSpace(c.DSN)
	if raw == "" {
		scheme := "https"
		if c.SSLMode == "" || c.SSLMode == "disable" {
			scheme = "http"
		}
		host := strings.TrimSpace(c.Host)
		if host == "" {
			host = "127.0.0.1"
		}
		port := c.Port
		if port == 0 {
			port = 9200
		}
		raw = scheme + "://" + host + ":" + strconv.Itoa(port)
	}
	base, err := url.Parse(raw)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, errors.New("Elasticsearch URL must be http(s)://host:port")
	}
	user, password := c.User, c.Password
	if base.User != nil {
		user = base.User.Username()
		password, _ = base.User.Password()
		base.User = nil
	}
	client := &esClient{base: base}
	switch {
	case user != "":
		req := &http.Request{Header: http.Header{}}
		req.SetBasicAuth(user, password)
		client.auth = req.Header.Get("Authorization")
	case password != "":
		client.auth = "ApiKey " + password
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxConnsPerHost = c.poolSize()
	transport.TLSHandshakeTimeout = c.connectTimeout()
	if base.Scheme == "https" {
		cfg, err := c.clientTLS(base.Hostname())
		if err != nil {
			return nil, err
		}
		transport.TLSClientConfig = cfg
	}
	client.http = &http.Client{Transport: transport}
	return client, nil
}

func (e *esClient) close() { e.http.CloseIdleConnections() }

// esError is a cluster error (type + reason). It carries no credentials, and
// users need it (version conflicts, mapping errors), so it reaches the UI.
type esError struct {
	Status int
	Type   string
	Reason string
}

func (e esError) Error() string {
	msg := fmt.Sprintf("Elasticsearch %d", e.Status)
	if e.Type != "" {
		msg += " " + e.Type
	}
	if e.Reason != "" {
		msg += ": " + e.Reason
	}
	switch e.Type {
	case "version_conflict_engine_exception":
		msg += " (the document changed since it was read: reload it and retry, or drop if_seq_no/if_primary_term to overwrite)"
	case "illegal_argument_exception":
		if strings.Contains(e.Reason, "mapper") || strings.Contains(e.Reason, "mapping") {
			msg += " (an existing field cannot change type: create a new index with the new mapping and _reindex)"
		}
	}
	return msg
}

func (e *esClient) do(ctx context.Context, method, path string, body []byte, ndjson bool) (int, []byte, error) {
	target, err := e.resolve(path)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if e.auth != "" {
		req.Header.Set("Authorization", e.auth)
	}
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		contentType := "application/json"
		if ndjson {
			contentType = "application/x-ndjson"
		}
		req.Header.Set("Content-Type", contentType)
	}
	res, err := e.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return 0, nil, err
	}
	// A 404 without an "error" object is an answer, not a failure: DELETE or GET of a missing document ({"result":"not_found"}).
	if res.StatusCode >= 400 && (res.StatusCode != http.StatusNotFound || bytes.Contains(data, []byte(`"error"`))) {
		return res.StatusCode, data, esErrorFrom(res.StatusCode, data)
	}
	return res.StatusCode, data, nil
}

// resolve keeps every request on the configured cluster: only a path and a
// query string are accepted, never a scheme, host or "..".
func (e *esClient) resolve(path string) (string, error) {
	rel, err := url.Parse(path)
	if err != nil || rel.Scheme != "" || rel.Host != "" || !strings.HasPrefix(rel.Path, "/") || slices.Contains(strings.Split(rel.Path, "/"), "..") {
		return "", errors.New("Elasticsearch path must start with / (for example /my-index/_search)")
	}
	full := *e.base
	full.Path = strings.TrimRight(e.base.Path, "/") + rel.Path
	full.RawPath = ""
	full.RawQuery = rel.RawQuery
	return full.String(), nil
}

func esErrorFrom(status int, data []byte) error {
	var body struct {
		Error jsonv1.RawMessage `json:"error"`
	}
	out := esError{Status: status}
	if json.Unmarshal(data, &body) == nil && len(body.Error) > 0 {
		var detail struct {
			Type   string `json:"type"`
			Reason string `json:"reason"`
		}
		if json.Unmarshal(body.Error, &detail) == nil {
			out.Type, out.Reason = detail.Type, detail.Reason
		} else {
			_ = json.Unmarshal(body.Error, &out.Reason) // older errors are a plain string
		}
	}
	return out
}

func (e *esClient) ping(ctx context.Context) error {
	_, data, err := e.do(ctx, http.MethodGet, "/", nil, false)
	if err != nil {
		return err
	}
	var info struct {
		Version struct {
			Number       string `json:"number"`
			Distribution string `json:"distribution"`
		} `json:"version"`
	}
	if json.Unmarshal(data, &info) != nil {
		return errors.New("the server did not answer like Elasticsearch")
	}
	major, _ := strconv.Atoi(strings.SplitN(info.Version.Number, ".", 2)[0])
	if major < esMinMajor || info.Version.Distribution == "opensearch" {
		return esError{Status: 400, Reason: "Elasticsearch " + info.Version.Number + " is not supported: use 7.x, 8.x or 9.x"}
	}
	return nil
}

func isElasticsearchDriver(driver string) bool {
	eng, err := engineFor(driver)
	return err == nil && eng.ID == "elasticsearch"
}

// esCommand is one console request: {"method":"POST","path":"/logs/_search","body":{...}}.
// body is an object, or an array of objects for the NDJSON APIs (_bulk, _msearch).
type esCommand struct {
	Method string            `json:"method"`
	Path   string            `json:"path"`
	Body   jsonv1.RawMessage `json:"body"`
}

var esReadSegments = []string{"_search", "_count", "_msearch", "_mget", "_field_caps", "_validate", "_explain", "_termvectors", "_mtermvectors", "_cat", "_mapping", "_settings", "_alias", "_aliases", "_stats", "_cluster", "_nodes"}

// esStrictSegments change or remove many documents, or the index itself.
var esStrictSegments = []string{"_delete_by_query", "_update_by_query", "_bulk", "_reindex", "_close", "_mapping", "_settings", "_forcemerge", "_shrink", "_split", "_rollover"}

func esSegments(path string) []string {
	p, _, _ := strings.Cut(path, "?")
	return strings.Split(strings.Trim(p, "/"), "/")
}

// esClassify: reads never need confirmation; DELETE and bulk/by-query/index-level
// writes do; single-document writes are marked destructive but run as written.
func esClassify(method, path string) (destructive, strict bool) {
	segments := esSegments(path)
	hasAny := func(set []string) bool {
		return slices.ContainsFunc(segments, func(s string) bool { return slices.Contains(set, s) })
	}
	switch {
	case method == http.MethodGet || method == http.MethodHead:
		return false, false
	case method == http.MethodDelete:
		return true, true
	case hasAny(esStrictSegments):
		return true, true
	case method == http.MethodPost && hasAny(esReadSegments):
		return false, false
	}
	return true, false
}

func runElasticsearchQuery(parent context.Context, req dbQueryRequest) (dbQueryResponse, error) {
	var cmd esCommand
	if err := json.Unmarshal([]byte(req.Query), &cmd); err != nil {
		return dbQueryResponse{}, errors.New(`Elasticsearch queries are JSON: {"method":"POST","path":"/index/_search","body":{"query":{"match_all":{}}}}`)
	}
	if req.Explain || req.Analyze {
		return dbQueryResponse{}, errors.New(`Elasticsearch: add "profile": true to the search body to see how it runs`)
	}
	method := strings.ToUpper(strings.TrimSpace(cmd.Method))
	if method == "" {
		method = http.MethodGet
		if len(cmd.Body) > 0 {
			method = http.MethodPost
		}
	}
	// Classify the path in the same decoded form that resolve() sends: a raw
	// %5F-encoded segment must not dodge the strict-confirm gate.
	classified := cmd.Path
	if parsed, err := url.Parse(cmd.Path); err == nil && parsed.Path != "" {
		classified = parsed.Path
	}
	destructive, strict := esClassify(method, classified)
	if strict && !req.Confirm {
		return dbQueryResponse{}, errConfirmES
	}
	isSearch := slices.Contains(esSegments(classified), "_search")
	body, ndjson, err := esBody(cmd.Body, isSearch, req.Limit)
	if err != nil {
		return dbQueryResponse{}, err
	}
	client, cleanup, err := esTarget(req)
	if err != nil {
		return dbQueryResponse{}, err
	}
	defer cleanup()
	ctx, cancel := context.WithTimeout(parent, queryTimeout(req.TimeoutMS))
	defer cancel()
	start := time.Now()
	status, data, err := client.do(ctx, method, cmd.Path, body, ndjson)
	if err != nil {
		return dbQueryResponse{}, err
	}
	resp := dbQueryResponse{Driver: "elasticsearch", Destructive: destructive, StatementType: "ES " + method}
	if err := esShape(data, status, &resp); err != nil {
		return dbQueryResponse{}, err
	}
	if slices.Contains(esSegments(cmd.Path), "_mapping") && method != http.MethodGet {
		resp.Warning = "Mappings only grow: new fields can be added, existing fields cannot change type without a reindex."
	}
	resp.DurationMS = time.Since(start).Milliseconds()
	return resp, nil
}

func esTarget(req dbQueryRequest) (*esClient, func(), error) {
	if req.handle != nil && req.handle.es != nil {
		return req.handle.es, func() {}, nil
	}
	client, err := openElasticsearch(req.Connection)
	if err != nil {
		return nil, func() {}, err
	}
	return client, client.close, nil
}

// esBody serializes the body; arrays become NDJSON. A search without "size"
// gets the console row limit, so a match_all never pulls a whole index.
func esBody(raw jsonv1.RawMessage, isSearch bool, limit int) ([]byte, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		if isSearch && limit > 0 {
			return []byte(`{"size":` + strconv.Itoa(limit) + `}`), false, nil
		}
		return nil, false, nil
	}
	if trimmed[0] == '[' {
		var lines []jsonv1.RawMessage
		if err := json.Unmarshal(trimmed, &lines); err != nil {
			return nil, false, errors.New("body array must hold JSON objects (one NDJSON line each)")
		}
		var buf bytes.Buffer
		for _, line := range lines {
			if err := jsonv1.Compact(&buf, line); err != nil {
				return nil, false, err
			}
			buf.WriteByte('\n')
		}
		return buf.Bytes(), true, nil
	}
	if isSearch && limit > 0 {
		var obj map[string]jsonv1.RawMessage
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return nil, false, errors.New("search body must be a JSON object")
		}
		if _, ok := obj["size"]; !ok {
			obj["size"] = jsonv1.RawMessage(strconv.Itoa(limit))
			out, err := jsonv1.Marshal(obj)
			return out, false, err
		}
	}
	return trimmed, false, nil
}
