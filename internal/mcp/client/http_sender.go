package client

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const maxHTTPRedirects = 10

// HTTPSender sends prepared MCP requests with net/http. Its zero value uses
// http.DefaultClient, DefaultRequestTimeout, and MaxResponseBodyBytes.
type HTTPSender struct {
	Client           *http.Client
	Timeout          time.Duration
	MaxResponseBytes int64
}

// NewHTTPSender creates an HTTP sender using client. A nil client uses http.DefaultClient.
func NewHTTPSender(client *http.Client) *HTTPSender {
	return &HTTPSender{Client: client, Timeout: DefaultRequestTimeout, MaxResponseBytes: MaxResponseBodyBytes}
}

// Send performs one bounded HTTP exchange and honors ctx cancellation.
func (s *HTTPSender) Send(ctx context.Context, req HTTPRequest) (response HTTPResponse, err error) {
	secrets := collectRequestSecrets(req, nil)
	defer func() {
		if err != nil {
			err = redactRuntimeError(err, secrets)
			redactHTTPErrorResponse(&response, secrets)
		}
		response.Error = redactRuntimeMessage(response.Error, secrets)
		if response.Headers == nil {
			response.Headers = []KeyValue{}
		}
	}()
	if s == nil {
		return HTTPResponse{}, fmt.Errorf("MCP HTTP sender is nil")
	}
	if ctx == nil {
		return HTTPResponse{}, fmt.Errorf("MCP HTTP context is nil")
	}
	timeout, err := s.requestTimeout(req)
	if err != nil {
		return HTTPResponse{}, err
	}
	limit, err := s.responseLimit()
	if err != nil {
		return HTTPResponse{}, err
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	parsed, err := parseHTTPURL(req.URL)
	if err != nil {
		return HTTPResponse{}, err
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodPost
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, parsed.String(), strings.NewReader(req.Body))
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("creating MCP HTTP request: %w", err)
	}
	if err := applyHTTPHeaders(httpReq.Header, req); err != nil {
		return HTTPResponse{}, err
	}

	client := s.httpClient()
	httpResponse, err := client.Do(httpReq)
	if err != nil {
		return HTTPResponse{Error: err.Error()}, err
	}
	if httpResponse.Body == nil {
		return HTTPResponse{StatusCode: httpResponse.StatusCode, Status: httpResponse.Status, Error: "MCP response body is nil"}, fmt.Errorf("MCP response body is nil")
	}
	defer func() {
		_ = httpResponse.Body.Close() // read-only response body
	}()
	body, truncated, readErr := ReadResponseBody(httpResponse.Body, limit)
	response = HTTPResponse{
		StatusCode:    httpResponse.StatusCode,
		Status:        httpResponse.Status,
		Headers:       flattenHTTPHeaders(httpResponse.Header),
		Body:          string(body),
		Size:          int64(len(body)),
		BodyTruncated: truncated,
	}
	if truncated {
		response.BodyTotalBytes = int64(len(body)) + 1
	}
	if readErr != nil {
		response.Error = readErr.Error()
		return response, readErr
	}
	return response, nil
}

func redactHTTPErrorResponse(response *HTTPResponse, secrets []string) {
	response.Status = redactRuntimeMessage(response.Status, secrets)
	response.Body = redactRuntimeMessage(response.Body, secrets)
	for index := range response.Headers {
		response.Headers[index].Value = redactRuntimeMessage(response.Headers[index].Value, secrets)
	}
}

func (s *HTTPSender) responseLimit() (int64, error) {
	limit := s.MaxResponseBytes
	if limit == 0 {
		limit = MaxResponseBodyBytes
	}
	if limit < 0 || limit == math.MaxInt64 {
		return 0, fmt.Errorf("invalid MCP response body limit")
	}
	return limit, nil
}

func (s *HTTPSender) requestTimeout(req HTTPRequest) (time.Duration, error) {
	if req.TimeoutMs < 0 {
		return 0, fmt.Errorf("MCP timeout must not be negative")
	}
	timeout := s.Timeout
	if timeout == 0 {
		timeout = DefaultRequestTimeout
	}
	if timeout < 0 {
		return 0, fmt.Errorf("MCP HTTP timeout must not be negative")
	}
	if req.TimeoutMs == 0 {
		return timeout, nil
	}
	const maxDuration = time.Duration(1<<63 - 1)
	if time.Duration(req.TimeoutMs) > maxDuration/time.Millisecond {
		return 0, fmt.Errorf("MCP timeout is too large")
	}
	return time.Duration(req.TimeoutMs) * time.Millisecond, nil
}

func parseHTTPURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("MCP endpoint is required")
	}
	if strings.ContainsAny(trimmed, "\r\n") {
		return nil, fmt.Errorf("MCP endpoint contains a control character")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid MCP endpoint: %w", err)
	}
	if !strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https") {
		return nil, fmt.Errorf("MCP endpoint must use http or https")
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("MCP endpoint must include a host")
	}
	if parsed.User != nil {
		return nil, fmt.Errorf("MCP endpoint must not contain user information")
	}
	if parsed.Fragment != "" {
		return nil, fmt.Errorf("MCP endpoint must not contain a fragment")
	}
	return parsed, nil
}

func applyHTTPHeaders(headers http.Header, req HTTPRequest) error {
	originSeen := false
	for _, row := range req.Headers {
		if !row.Enabled {
			continue
		}
		key := strings.TrimSpace(row.Key)
		if !IsHTTPToken(key) {
			return fmt.Errorf("invalid MCP HTTP header name %q", key)
		}
		if strings.ContainsAny(row.Value, "\r\n\x00") {
			return fmt.Errorf("invalid control character in MCP HTTP header %s", key)
		}
		if strings.EqualFold(key, "Origin") {
			if originSeen {
				return fmt.Errorf("MCP request contains more than one Origin header")
			}
			originSeen = true
			if err := validateOrigin(row.Value); err != nil {
				return err
			}
		}
		headers.Add(key, row.Value)
	}
	if strings.EqualFold(req.BodyType, "json") && headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", "application/json")
	}
	return nil
}

func validateOrigin(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("MCP Origin header is empty")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (!strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https")) {
		return fmt.Errorf("invalid MCP Origin header")
	}
	if parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return fmt.Errorf("MCP Origin must contain only a scheme and host")
	}
	return nil
}

func flattenHTTPHeaders(headers http.Header) []KeyValue {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rows := make([]KeyValue, 0, len(headers))
	for _, key := range keys {
		for _, value := range headers[key] {
			rows = append(rows, KeyValue{Key: key, Value: value, Enabled: true})
		}
	}
	return rows
}

func (s *HTTPSender) httpClient() *http.Client {
	base := s.Client
	if base == nil {
		base = http.DefaultClient
	}
	client := &http.Client{
		Transport: base.Transport,
		Jar:       base.Jar,
		Timeout:   base.Timeout,
	}
	previousPolicy := base.CheckRedirect
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if previousPolicy != nil {
			if err := previousPolicy(next, via); err != nil {
				return err
			}
		}
		return checkMCPRedirect(next, via)
	}
	return client
}

func checkMCPRedirect(next *http.Request, via []*http.Request) error {
	if len(via) >= maxHTTPRedirects {
		return fmt.Errorf("stopped after %d MCP redirects", maxHTTPRedirects)
	}
	if len(via) == 0 {
		return nil
	}
	previous := via[len(via)-1].URL
	if sameHTTPOrigin(previous, next.URL) && !isHTTPDowngrade(previous, next.URL) && isLoopbackURL(previous) == isLoopbackURL(next.URL) {
		return nil
	}
	stripSensitiveHTTPHeaders(next.Header)
	return nil
}

func sameHTTPOrigin(left, right *url.URL) bool {
	if left == nil || right == nil {
		return false
	}
	return strings.EqualFold(left.Scheme, right.Scheme) &&
		strings.EqualFold(left.Hostname(), right.Hostname()) &&
		effectiveHTTPPort(left) == effectiveHTTPPort(right)
}

func effectiveHTTPPort(value *url.URL) string {
	if port := value.Port(); port != "" {
		return port
	}
	if strings.EqualFold(value.Scheme, "https") {
		return "443"
	}
	return "80"
}

func isHTTPDowngrade(previous, next *url.URL) bool {
	return strings.EqualFold(previous.Scheme, "https") && strings.EqualFold(next.Scheme, "http")
}

func isLoopbackURL(value *url.URL) bool {
	if value == nil {
		return false
	}
	hostname := strings.TrimSuffix(value.Hostname(), ".")
	if zone := strings.LastIndex(hostname, "%"); zone >= 0 {
		hostname = hostname[:zone]
	}
	if strings.EqualFold(hostname, "localhost") {
		return true
	}
	ip := net.ParseIP(hostname)
	return ip != nil && ip.IsLoopback()
}

func stripSensitiveHTTPHeaders(headers http.Header) {
	for key := range headers {
		if isSensitiveHeader(key) || strings.EqualFold(key, "Origin") || strings.EqualFold(key, "Referer") {
			delete(headers, key)
		}
	}
}

// CloseIdleConnections releases idle connections held by the configured client.
func (s *HTTPSender) CloseIdleConnections() {
	if s == nil {
		return
	}
	if s.Client != nil {
		s.Client.CloseIdleConnections()
		return
	}
	http.DefaultClient.CloseIdleConnections()
}
