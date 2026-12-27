package client

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"sort"
	"sync/atomic"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

var httpExecSenderSequence atomic.Uint64

// HTTPExecSender adapts the portable MCP runtime to adOmnia's user-initiated
// HTTP transport, preserving its proxy, CA, cookie, redirect and cancellation
// behavior instead of creating a second network stack.
type HTTPExecSender struct{}

// NewHTTPExecSender returns a Sender backed by httpexec.Execute.
func NewHTTPExecSender() *HTTPExecSender { return &HTTPExecSender{} }

// Send performs one prepared MCP HTTP exchange.
func (s *HTTPExecSender) Send(ctx context.Context, req HTTPRequest) (HTTPResponse, error) {
	if ctx == nil {
		return HTTPResponse{}, fmt.Errorf("nil MCP sender context")
	}
	headers := make(map[string]string, len(req.Headers))
	for _, row := range req.Headers {
		if row.Enabled && row.Key != "" {
			headers[row.Key] = row.Value
		}
	}
	requestID := req.RequestID
	if requestID == "" {
		requestID = fmt.Sprintf("mcp-sender-%d", httpExecSenderSequence.Add(1))
	}
	payload, err := jsonutil.Marshal(httpexec.HTTPExecRequest{
		ID:              requestID,
		Method:          req.Method,
		URL:             req.URL,
		Headers:         headers,
		Body:            req.Body,
		TimeoutMs:       req.TimeoutMs,
		FollowRedirects: true,
		MaxRedirects:    5,
	})
	if err != nil {
		return HTTPResponse{}, err
	}

	done := make(chan string, 1)
	go func() { done <- httpexec.Execute(string(payload)) }()
	var raw string
	select {
	case raw = <-done:
	case <-ctx.Done():
		httpexec.Cancel(requestID)
		<-done // the executor owns the request goroutine; never abandon it
		return HTTPResponse{}, ctx.Err()
	}
	var response httpexec.HTTPExecResponse
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		return HTTPResponse{}, fmt.Errorf("decode httpexec response: %w", err)
	}
	return httpResponseFromExec(response), nil
}

func httpResponseFromExec(response httpexec.HTTPExecResponse) HTTPResponse {
	keys := make([]string, 0, len(response.Headers))
	for key := range response.Headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	headers := make([]KeyValue, 0, len(keys))
	for _, key := range keys {
		headers = append(headers, KeyValue{Key: key, Value: response.Headers[key], Enabled: true})
	}
	out := HTTPResponse{
		StatusCode:    response.Status,
		Status:        response.StatusText,
		Headers:       headers,
		Body:          response.Body,
		Size:          int64(response.Size),
		BodyTruncated: response.BodyTruncated,
	}
	if response.Error != nil {
		out.Error = response.Error.Message
	}
	return out
}
