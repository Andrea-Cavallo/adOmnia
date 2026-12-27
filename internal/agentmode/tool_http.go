package agentmode

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

const (
	maxToolRequestDuration  = 30 * time.Second
	maxToolRequestBodyBytes = 1 << 20
	maxToolResponseBytes    = 256 * 1024
	maxToolHeaders          = 64
	maxToolHeaderBytes      = 4 * 1024
)

type runRequestInput struct {
	RequestID string            `json:"requestId"`
	Variables map[string]string `json:"variables"`
}

type sendRequestInput struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	Body      string            `json:"body"`
	Variables map[string]string `json:"variables"`
}

type toolHTTPResult struct {
	Status     int               `json:"status"`
	StatusText string            `json:"statusText"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
	DurationMs int64             `json:"durationMs"`
	Truncated  bool              `json:"truncated,omitempty"`
	Assertion  string            `json:"assertion,omitempty"`
}

func (b *ScopedToolBridge) runSavedRequest(ctx context.Context, view workspaceView, input string) (ToolResult, error) {
	var arguments runRequestInput
	if err := decodeToolInput(input, &arguments); err != nil {
		return ToolResult{}, err
	}
	request, err := view.matchRequest(arguments.RequestID)
	if err != nil {
		return ToolResult{}, err
	}
	variables, err := view.variables(request, arguments.Variables, true)
	if err != nil {
		return ToolResult{}, err
	}
	saved := request.Request
	if err := prepareSafeRequest(&saved); err != nil {
		return ToolResult{}, err
	}
	return b.executeRequest(ctx, view, saved, variables, request.Request.Assertions)
}

func (b *ScopedToolBridge) sendAdHocRequest(ctx context.Context, view workspaceView, input string) (ToolResult, error) {
	var arguments sendRequestInput
	if err := decodeToolInput(input, &arguments); err != nil {
		return ToolResult{}, err
	}
	headers, err := adHocHeaders(arguments.Headers)
	if err != nil {
		return ToolResult{}, err
	}
	if len(arguments.Body) > maxToolInputBytes || !utf8.ValidString(arguments.Body) {
		return ToolResult{}, errors.New("ad-hoc request body is invalid or too large")
	}
	variables, err := view.variables(nil, arguments.Variables, false)
	if err != nil {
		return ToolResult{}, err
	}
	method := strings.ToUpper(strings.TrimSpace(arguments.Method))
	if method == "" {
		method = http.MethodGet
	}
	request := requestcontract.Request{
		ID: "adhoc", Name: "Ad-hoc agent request", Type: "request", Method: method,
		URL: strings.TrimSpace(arguments.URL), Headers: headers, Timeout: int(maxToolRequestDuration / time.Millisecond),
	}
	if arguments.Body != "" {
		request.Bodies = []requestcontract.Body{{Type: "raw", Raw: arguments.Body}}
		request.ActiveBodyIdx = 0
	}
	if err := prepareSafeRequest(&request); err != nil {
		return ToolResult{}, err
	}
	return b.executeRequest(ctx, view, request, variables, nil)
}

func adHocHeaders(input map[string]string) ([]requestcontract.KVRow, error) {
	if len(input) > maxToolHeaders {
		return nil, fmt.Errorf("at most %d ad-hoc headers are allowed", maxToolHeaders)
	}
	rows := make([]requestcontract.KVRow, 0, len(input))
	for key, value := range input {
		if strings.TrimSpace(key) == "" || len(key) > maxToolHeaderBytes || len(value) > maxToolHeaderBytes ||
			!utf8.ValidString(key) || !utf8.ValidString(value) {
			return nil, errors.New("ad-hoc header name or value is invalid or too large")
		}
		if toolSecretName.MatchString(key) {
			return nil, fmt.Errorf("credential header %q is not allowed in an ad-hoc request", key)
		}
		rows = append(rows, requestcontract.KVRow{Key: key, Value: value, Enabled: true})
	}
	return rows, nil
}

func prepareSafeRequest(request *requestcontract.Request) error {
	request.Method = strings.ToUpper(strings.TrimSpace(request.Method))
	if request.Method == "" {
		request.Method = http.MethodGet
	}
	switch request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
	default:
		return fmt.Errorf("method %s is outside the read-only tool contract", request.Method)
	}
	if request.Scripts.Pre != "" || request.Scripts.Post != "" || request.Scripts.Tests != "" {
		return errors.New("saved request scripts are not executed by read-only agent tools")
	}
	if request.GraphQLSubscription || request.MCP != nil {
		return errors.New("subscriptions and MCP calls are outside the read-only HTTP tool contract")
	}
	if request.Auth.Type == "oauth2" || request.Auth.Type == "aws4" {
		return fmt.Errorf("auth type %q requires the authorized request runner", request.Auth.Type)
	}
	for _, body := range request.Bodies {
		if body.Type == "formdata" {
			return errors.New("multipart and file bodies are outside the read-only tool contract")
		}
	}
	follow := false
	request.Follow = &follow
	if request.Timeout <= 0 || request.Timeout > int(maxToolRequestDuration/time.Millisecond) {
		request.Timeout = int(maxToolRequestDuration / time.Millisecond)
	}
	return nil
}

func (b *ScopedToolBridge) executeRequest(ctx context.Context, view workspaceView, request requestcontract.Request, variables map[string]string, assertions []requestcontract.Assertion) (ToolResult, error) {
	payload, secrets, err := b.prepare.PrepareToolRequest(ctx, view.ref, request, variables)
	view.redactor.add(secrets)
	if redactorErr := view.redactor.validate(); redactorErr != nil {
		return ToolResult{}, redactorErr
	}
	if err != nil {
		return ToolResult{}, err
	}
	if payloadHasMarkers(payload) {
		return ToolResult{}, errors.New("payload contains unresolved secret markers")
	}
	if err := validatePayload(&payload); err != nil {
		return ToolResult{}, err
	}
	if err := checkToolDestination(view, payload.URL); err != nil {
		return ToolResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return ToolResult{}, err
	}
	return b.sendPayload(ctx, view, payload, assertions)
}

type contractToolPreparer struct{}

func (contractToolPreparer) PrepareToolRequest(ctx context.Context, _ ThreadRef, request requestcontract.Request, variables map[string]string) (httpexec.HTTPExecRequest, []string, error) {
	if err := ctx.Err(); err != nil {
		return httpexec.HTTPExecRequest{}, nil, err
	}
	payload, skip, err := requestcontract.BuildHTTPPayload(request, requestcontract.Options{
		Vars: variables, DefaultTime: int(maxToolRequestDuration / time.Millisecond), AllowedFileBaseDir: "",
	})
	if err != nil {
		return httpexec.HTTPExecRequest{}, nil, err
	}
	if skip != "" {
		return httpexec.HTTPExecRequest{}, nil, errors.New(skip)
	}
	if payloadHasMarkers(payload) {
		return httpexec.HTTPExecRequest{}, nil, errors.New("payload contains unresolved secret markers; configure a scoped request preparer")
	}
	return payload, nil, nil
}

func payloadHasMarkers(payload httpexec.HTTPExecRequest) bool {
	values := []string{payload.URL, payload.Body}
	for key, value := range payload.Headers {
		values = append(values, key, value)
	}
	for _, value := range values {
		if strings.Contains(value, "{{") || strings.Contains(value, "vault:") {
			return true
		}
	}
	return false
}

func validatePayload(payload *httpexec.HTTPExecRequest) error {
	if err := validateAdapterURL(payload.URL); err != nil {
		return err
	}
	switch payload.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
	default:
		return errors.New("resolved request method is outside the read-only contract")
	}
	if len(payload.Body) > maxToolRequestBodyBytes || payload.BodyBase64 != "" {
		return errors.New("request body exceeds the read-only safety limit or uses attachments")
	}
	if len(payload.Headers) > maxToolHeaders {
		return fmt.Errorf("at most %d request headers are allowed", maxToolHeaders)
	}
	for key, value := range payload.Headers {
		if strings.TrimSpace(key) == "" || len(key) > maxToolHeaderBytes || len(value) > maxToolHeaderBytes ||
			!utf8.ValidString(key) || !utf8.ValidString(value) || strings.ContainsAny(key, "\r\n:") || strings.ContainsAny(value, "\r\n") {
			return errors.New("request header name or value is invalid or too large")
		}
	}
	if payload.TimeoutMs <= 0 || payload.TimeoutMs > int(maxToolRequestDuration/time.Millisecond) {
		payload.TimeoutMs = int(maxToolRequestDuration / time.Millisecond)
	}
	payload.FollowRedirects = false
	payload.CookieJarID = ""
	payload.SkipTLSVerify = false
	payload.ClientCertPEM = ""
	payload.ClientCertPassphrase = ""
	payload.HostsMap = nil
	payload.PSD2 = nil
	payload.BrowserEmulation = false
	return nil
}

func checkToolDestination(view workspaceView, rawURL string) error {
	target := runDestination{
		environment: view.thread.Environment, urls: []string{rawURL}, resolved: true, sandboxEnvironment: false,
	}
	if foreign, reason := foreignDestination(target, view.hosts); foreign {
		return fmt.Errorf("%w: %s", ErrDestinationDenied, reason)
	}
	if trusted, reason := trustedDestination(target, view.thread.AllowedHosts); !trusted {
		if reason == "" {
			reason = "the destination host is not explicitly allowed by this thread"
		}
		return fmt.Errorf("%w: %s", ErrDestinationDenied, reason)
	}
	return nil
}

func (b *ScopedToolBridge) sendPayload(ctx context.Context, view workspaceView, payload httpexec.HTTPExecRequest, assertions []requestcontract.Assertion) (ToolResult, error) {
	requestCtx, cancel := context.WithTimeout(ctx, time.Duration(payload.TimeoutMs)*time.Millisecond)
	defer cancel()
	httpRequest, err := http.NewRequestWithContext(requestCtx, payload.Method, payload.URL, strings.NewReader(payload.Body))
	if err != nil {
		return ToolResult{}, err
	}
	for key, value := range payload.Headers {
		httpRequest.Header.Set(key, value)
	}
	response, err := b.http.roundTrip(requestCtx, httpRequest, maxToolResponseBytes)
	if err != nil {
		return ToolResult{}, err
	}
	result := toolHTTPResult{
		Status:     response.Status,
		StatusText: strings.TrimPrefix(response.StatusText, fmt.Sprintf("%d ", response.Status)),
		Headers:    toolResponseHeaders(response.Header, view.redactor),
		Body:       truncateText(view.redactor.text(string(response.Body)), maxToolResponseBytes),
		DurationMs: response.DurationMs, Truncated: response.Truncated,
	}
	if len(assertions) > 0 {
		result.Assertion = requestcontract.EvaluateAssertions(assertions, httpexec.HTTPExecResponse{
			Status: response.Status, StatusText: result.StatusText, Headers: result.Headers,
			Body: result.Body, ContentType: response.Header.Get("Content-Type"), Ms: response.DurationMs,
		})
	}
	return view.result(result), nil
}

func toolResponseHeaders(headers http.Header, redactor *adapterRedactor) map[string]string {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := map[string]string{}
	for _, key := range keys {
		if len(out) >= maxToolHeaders {
			break
		}
		lower := strings.ToLower(key)
		if lower == "set-cookie" || lower == "cookie" || lower == "authorization" || lower == "proxy-authorization" {
			continue
		}
		out[key] = truncateText(redactor.text(strings.Join(headers[key], ", ")), maxToolHeaderBytes)
	}
	return out
}
