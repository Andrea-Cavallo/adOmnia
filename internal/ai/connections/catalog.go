package connections

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

const (
	// catalogTimeout bounds one catalog request.
	catalogTimeout = 20 * time.Second
	// localProbeTimeout bounds one local runtime probe: a runtime that is not
	// running must not slow discovery down.
	localProbeTimeout = 1200 * time.Millisecond
	// catalogLimitBytes caps a model-list response body.
	catalogLimitBytes = 8 << 20
	// localCapabilityLimit caps the /api/show probes of one model list.
	localCapabilityLimit = 40
)

// OpenRouter attribution headers identify adOmnia.
const (
	openRouterRefererHeader = "https://github.com/Andrea-Cavallo/adOmnia"
	openRouterTitleHeader   = "adOmnia"
)

// Model is one entry of a provider model catalog.
type Model struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Recommended   bool   `json:"recommended"`
	WeakTools     bool   `json:"weakTools"`
	ContextWindow int    `json:"contextWindow,omitempty"`
}

// LocalServer is a discovered local runtime with its models.
type LocalServer struct {
	Name    string  `json:"name"`
	BaseURL string  `json:"baseUrl"`
	Models  []Model `json:"models"`
}

// Discovery is the result of probing the local runtime candidates.
type Discovery struct {
	Servers []LocalServer `json:"servers"`
}

// LocalCandidate is one local runtime to probe during discovery.
type LocalCandidate struct {
	Name   string
	Root   string // server root, without the /v1 suffix
	Ollama bool   // also probe /api/show for per-model tool capabilities
}

// DefaultLocalCandidates returns the well-known local runtimes: Ollama and
// LM Studio on their default loopback ports.
func DefaultLocalCandidates() []LocalCandidate {
	return []LocalCandidate{
		{Name: "Ollama", Root: "http://127.0.0.1:11434", Ollama: true},
		{Name: "LM Studio", Root: "http://127.0.0.1:1234"},
	}
}

// CatalogQuery identifies a provider model catalog to fetch: the connection
// kind, its normalized base URL and the API key. The key is used only for the
// request and is never stored or returned.
type CatalogQuery struct {
	Kind    string
	BaseURL string
	Key     string `json:"-"`
}

// RequestHeaders returns the authentication and attribution headers shared by
// catalog and completion calls. The key is used only for the outgoing request.
// Local runtimes never receive a saved credential; compatible runtimes may use
// one when the user explicitly saved it.
func RequestHeaders(kind, key string) http.Header {
	headers := http.Header{}
	headers.Set("Accept", "application/json")
	switch kind {
	case KindAnthropic:
		if key != "" {
			headers.Set("x-api-key", key)
		}
		headers.Set("anthropic-version", anthropicVersion)
	case KindLocal:
		// A local URL must never receive a credential left over from another connection.
	default:
		if key != "" {
			headers.Set("Authorization", "Bearer "+key)
		}
	}
	if kind == KindOpenRouter {
		headers.Set("HTTP-Referer", openRouterRefererHeader)
		headers.Set("X-Title", openRouterTitleHeader)
	}
	return headers
}

// NewCatalogHTTPClient returns the short-timeout netpolicy-aware client for
// catalog and discovery calls only. Completion calls use requests.NewCompletionHTTPClient
// so a model answer is not cut off by the catalog deadline.
func NewCatalogHTTPClient() *http.Client {
	return netpolicy.Client("ai", catalogTimeout)
}

// httpError is a non-2xx answer carrying the provider's own message.
type httpError struct {
	status  int
	message string
}

func (e *httpError) Error() string { return e.message }

// get sends a GET and returns the body, capped at catalogLimitBytes.
func get(ctx context.Context, client *http.Client, target string, headers http.Header) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header = headers.Clone()
	return do(client, req)
}

// post sends a JSON POST and returns the body, capped at catalogLimitBytes.
func post(ctx context.Context, client *http.Client, target string, headers http.Header, payload any) ([]byte, error) {
	body, err := jsonutil.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header = headers.Clone()
	req.Header.Set("Content-Type", "application/json")
	return do(client, req)
}

func do(client *http.Client, req *http.Request) ([]byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach %s: %w", req.URL.Host, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, catalogLimitBytes))
	if err != nil {
		return nil, fmt.Errorf("could not read the answer of %s: %w", req.URL.Host, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return body, &httpError{status: resp.StatusCode, message: statusMessage(resp.StatusCode, body)}
	}
	return body, nil
}

// statusMessage turns a non-2xx answer into an actionable message.
func statusMessage(status int, body []byte) string {
	detail := strings.TrimSpace(ErrorMessage(body))
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		if detail != "" {
			return "the API key was not accepted: " + detail
		}
		return "the API key was not accepted"
	case http.StatusNotFound:
		return "this server has no model list at the base URL; check the URL"
	}
	if detail != "" {
		return fmt.Sprintf("the provider answered %d: %s", status, detail)
	}
	return fmt.Sprintf("the provider answered %d %s", status, http.StatusText(status))
}

// RedactKey replaces literal, JSON-escaped and URL-escaped occurrences of key.
// Every non-empty key is redacted, including short keys; convenience must not
// weaken the credential boundary.
func RedactKey(message, key string) string {
	return RedactKeys(message, []string{key})
}

// RedactKeys redacts literal, JSON-escaped and URL-escaped values in one pass,
// longest first. Replacement text is never scanned again.
func RedactKeys(message string, keys []string) string {
	variants := make([]string, 0, len(keys)*2)
	seen := make(map[string]struct{}, len(keys)*2)
	add := func(value string) {
		if value == "" {
			return
		}
		if _, ok := seen[value]; ok {
			return
		}
		seen[value] = struct{}{}
		variants = append(variants, value)
	}
	for _, key := range keys {
		for _, candidate := range []string{key, strings.TrimSpace(key)} {
			add(candidate)
			add(url.QueryEscape(candidate))
			add(url.PathEscape(candidate))
			encoded, err := json.Marshal(candidate)
			if err == nil && len(encoded) >= 2 {
				add(string(encoded[1 : len(encoded)-1]))
			}
		}
	}
	if len(variants) == 0 {
		return message
	}
	sort.SliceStable(variants, func(i, j int) bool { return len(variants[i]) > len(variants[j]) })
	return replaceRedactions(message, variants)
}

// replaceRedactions scans once so replacement text is never scanned again.
// Short alphanumeric values need token boundaries to avoid turning "unknown"
// into a masked word when a credential is simply "k".
func replaceRedactions(message string, variants []string) string {
	var out strings.Builder
	out.Grow(len(message))
	for index := 0; index < len(message); {
		matched := ""
		for _, candidate := range variants {
			if !strings.HasPrefix(message[index:], candidate) {
				continue
			}
			if isShortToken(candidate) && !hasTokenBoundaries(message, index, len(candidate)) {
				continue
			}
			matched = candidate
			break
		}
		if matched == "" {
			out.WriteByte(message[index])
			index++
			continue
		}
		out.WriteString("[your key]")
		index += len(matched)
	}
	return out.String()
}

func isShortToken(value string) bool {
	if len(value) >= 4 {
		return false
	}
	for i := 0; i < len(value); i++ {
		if !isASCIIAlphaNumeric(value[i]) {
			return false
		}
	}
	return len(value) > 0
}

func hasTokenBoundaries(message string, start, length int) bool {
	before := start == 0 || !isASCIIAlphaNumeric(message[start-1])
	end := start + length
	after := end == len(message) || !isASCIIAlphaNumeric(message[end])
	return before && after
}

func isASCIIAlphaNumeric(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9'
}

// catalogEntry is one model in a provider's list answer, covering the OpenAI
// {data:[...]} shape, the Ollama {models:[...]} shape and the OpenRouter
// extensions.
type catalogEntry struct {
	Architecture        jsontext.Value `json:"architecture"`
	ID                  string         `json:"id"`
	Name                string         `json:"name"`
	DisplayName         string         `json:"display_name"`
	SupportedParameters []string       `json:"supported_parameters"`
	ContextLength       int            `json:"context_length"`
	MaxInputTokens      int            `json:"max_input_tokens"`
}

// supportsTextOutput reports whether the entry declares a text output
// modality; entries without architecture information are assumed to support it.
func (e catalogEntry) supportsTextOutput() bool {
	var architecture struct {
		OutputModalities []string `json:"output_modalities"`
	}
	if json.Unmarshal(e.Architecture, &architecture) != nil || len(architecture.OutputModalities) == 0 {
		return true
	}
	return containsFold(architecture.OutputModalities, "text")
}

// ParseCatalog parses a provider model-list answer into the sorted catalog.
// textOnly drops entries whose architecture declares no text output modality.
func ParseCatalog(body []byte, textOnly bool) ([]Model, error) {
	var payload struct {
		Data   []catalogEntry `json:"data"`
		Models []catalogEntry `json:"models"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, errors.New("the provider answered with something that is not a model list")
	}
	entries := payload.Data
	if len(entries) == 0 {
		entries = payload.Models
	}
	models := make([]Model, 0, len(entries))
	seen := map[string]bool{}
	for _, entry := range entries {
		id := strings.TrimSpace(entry.ID)
		if id == "" || seen[id] || (textOnly && !entry.supportsTextOutput()) {
			continue
		}
		seen[id] = true
		name := strings.TrimSpace(entry.DisplayName)
		if name == "" {
			name = strings.TrimSpace(entry.Name)
		}
		if name == "" {
			name = id
		}
		weak := entry.SupportedParameters != nil && !containsFold(entry.SupportedParameters, "tools")
		window := entry.ContextLength
		if window <= 0 {
			window = entry.MaxInputTokens
		}
		models = append(models, Model{
			ID:            id,
			Name:          name,
			Recommended:   !weak && modelRecommended(id),
			WeakTools:     weak,
			ContextWindow: window,
		})
	}
	sortModels(models)
	return models, nil
}

// modelRecommended reports whether the model id matches a family surfaced as
// recommended.
func modelRecommended(id string) bool {
	lower := strings.ToLower(id)
	for _, marker := range [...]string{"claude-sonnet", "claude-opus", "claude-haiku", "gpt-5", "gpt-4.1", "gpt-4o"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// sortModels orders the catalog: recommended first, weak-tools last.
func sortModels(models []Model) {
	rank := func(m Model) int {
		switch {
		case m.Recommended:
			return 0
		case m.WeakTools:
			return 2
		}
		return 1
	}
	sort.SliceStable(models, func(i, j int) bool { return rank(models[i]) < rank(models[j]) })
}

func containsFold(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), want) {
			return true
		}
	}
	return false
}

// FetchModels fetches and parses the model catalog of a connection. Every
// error is redacted so a provider echoing the key back never leaks it; the
// error chain is intentionally flattened to keep the redacted message. The
// client is injected: production passes NewCatalogHTTPClient, tests a local server's.
func FetchModels(ctx context.Context, client *http.Client, query CatalogQuery) ([]Model, error) {
	redactionKey := query.Key
	if ctx == nil {
		return nil, errors.New("catalog context is required")
	}
	if client == nil {
		client = NewCatalogHTTPClient()
	}
	normalized, err := normalizeCatalogQuery(query)
	if err != nil {
		return nil, errors.New(RedactKey(err.Error(), redactionKey))
	}
	query = normalized
	models, err := fetchModels(ctx, client, query)
	if err != nil {
		return nil, errors.New(RedactKey(err.Error(), redactionKey))
	}
	return models, nil
}

func normalizeCatalogQuery(query CatalogQuery) (CatalogQuery, error) {
	if !IsKnownKind(query.Kind) {
		return CatalogQuery{}, errors.New("the AI connection type is not supported")
	}
	baseURL, err := NormalizeBaseURL(query.BaseURL)
	if err != nil {
		return CatalogQuery{}, err
	}
	query.BaseURL = baseURL
	query.Key = strings.TrimSpace(query.Key)
	if NeedsKey(query.Kind) && query.Key == "" {
		return CatalogQuery{}, errors.New("enter the API key")
	}
	return query, nil
}

func fetchModels(ctx context.Context, client *http.Client, query CatalogQuery) ([]Model, error) {
	if query.Kind == KindOpenRouter {
		if err := checkOpenRouterKey(ctx, client, query); err != nil {
			return nil, err
		}
	}
	headers := RequestHeaders(query.Kind, query.Key)
	if query.Kind == KindRouterAI {
		if _, err := get(ctx, client, query.BaseURL+"/credits", headers); err != nil {
			return nil, err
		}
	}
	body, err := get(ctx, client, query.BaseURL+"/models", headers)
	if err != nil {
		return nil, err
	}
	return ParseCatalog(body, query.Kind == KindRouterAI || isRouterAIURL(query.BaseURL))
}

// checkOpenRouterKey validates the key against OpenRouter's key endpoint,
// falling back to the older path; a 404 on both means the base URL is wrong.
func checkOpenRouterKey(ctx context.Context, client *http.Client, query CatalogQuery) error {
	headers := RequestHeaders(query.Kind, query.Key)
	_, err := get(ctx, client, query.BaseURL+"/key", headers)
	var httpErr *httpError
	if errors.As(err, &httpErr) && httpErr.status == http.StatusNotFound {
		_, err = get(ctx, client, query.BaseURL+"/auth/key", headers)
	}
	if errors.As(err, &httpErr) && httpErr.status == http.StatusNotFound {
		return errors.New("openrouter could not check this key; check the base URL")
	}
	return err
}

// DiscoverLocal probes every candidate for a running OpenAI-compatible server
// and returns the ones that answered with a model list. Probes run
// concurrently, each bounded by localProbeTimeout, and the wait group owns
// every goroutine until it finishes.
func DiscoverLocal(ctx context.Context, client *http.Client, candidates []LocalCandidate) Discovery {
	servers := make([]*LocalServer, len(candidates))
	var wg sync.WaitGroup
	for i, candidate := range candidates {
		wg.Add(1)
		go func(index int, c LocalCandidate) {
			defer wg.Done()
			servers[index] = probeLocal(ctx, client, c)
		}(i, candidate)
	}
	wg.Wait()
	result := Discovery{Servers: []LocalServer{}}
	for _, server := range servers {
		if server != nil {
			result.Servers = append(result.Servers, *server)
		}
	}
	return result
}

// probeLocal returns the server at a candidate root, or nil when it does not
// answer or answers with something that is not a model list.
func probeLocal(ctx context.Context, client *http.Client, candidate LocalCandidate) *LocalServer {
	probeCtx, cancel := context.WithTimeout(ctx, localProbeTimeout)
	defer cancel()
	base := candidate.Root + "/v1"
	body, err := get(probeCtx, client, base+"/models", RequestHeaders(KindLocal, ""))
	if err != nil {
		return nil
	}
	models, err := ParseCatalog(body, false)
	if err != nil {
		return nil
	}
	if candidate.Ollama {
		showCtx, cancelShow := context.WithTimeout(ctx, 4*time.Second)
		defer cancelShow()
		markOllamaToolSupport(showCtx, client, candidate.Root, models)
	}
	return &LocalServer{Name: candidate.Name, BaseURL: base, Models: models}
}

// markOllamaToolSupport probes Ollama's /api/show for each model (up to
// localCapabilityLimit) and flags the ones without tool support; failures
// leave the model untouched. Every goroutine is waited before returning.
func markOllamaToolSupport(ctx context.Context, client *http.Client, root string, models []Model) {
	var wg sync.WaitGroup
	for i := range models {
		if i >= localCapabilityLimit {
			break
		}
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			body, err := post(ctx, client, root+"/api/show", http.Header{}, map[string]string{"model": models[index].ID})
			if err != nil {
				return
			}
			var show struct {
				Capabilities []string `json:"capabilities"`
			}
			if json.Unmarshal(body, &show) != nil || show.Capabilities == nil {
				return
			}
			models[index].WeakTools = !containsFold(show.Capabilities, "tools")
			models[index].Recommended = false
		}(i)
	}
	wg.Wait()
	sortModels(models)
}
