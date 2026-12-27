package agentmode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

const maxAdapterBodyBytes = 8 << 20

type adapterHTTPResponse struct {
	Status     int
	Header     http.Header
	Body       []byte
	Truncated  bool
	StatusText string
	DurationMs int64
}

// httpAdapter owns one netpolicy-aware client and every call made through it.
// Redirects are disabled so credentials and destination checks cannot be bypassed.
type httpAdapter struct {
	client  *http.Client
	idle    interface{ CloseIdleConnections() }
	initErr error
	workers *workerGroup
}

func newHTTPAdapter(category string, transport http.RoundTripper) *httpAdapter {
	var idle interface{ CloseIdleConnections() }
	var initErr error
	if transport == nil {
		raw := http.DefaultTransport.(*http.Transport).Clone()
		initErr = netpolicy.Apply(raw)
		transport = raw
		idle = raw
	} else if closer, ok := transport.(interface{ CloseIdleConnections() }); ok {
		idle = closer
	}
	client := &http.Client{
		Transport: netpolicy.Wrap(category, transport),
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &httpAdapter{client: client, idle: idle, initErr: initErr, workers: newWorkerGroup()}
}

func (a *httpAdapter) roundTrip(ctx context.Context, request *http.Request, limit int) (adapterHTTPResponse, error) {
	if a == nil || a.client == nil || a.workers == nil {
		return adapterHTTPResponse{}, errors.New("agent HTTP adapter is required")
	}
	if a.initErr != nil {
		return adapterHTTPResponse{}, fmt.Errorf("apply network policy: %w", a.initErr)
	}
	if request == nil {
		return adapterHTTPResponse{}, errors.New("agent HTTP request is required")
	}
	if limit <= 0 || limit > maxAdapterBodyBytes {
		return adapterHTTPResponse{}, errors.New("invalid agent HTTP response limit")
	}
	callCtx, done, err := a.workers.begin(ctx)
	if err != nil {
		return adapterHTTPResponse{}, err
	}
	defer done()

	started := time.Now()
	response, err := a.client.Do(request.WithContext(callCtx))
	if err != nil {
		return adapterHTTPResponse{}, fmt.Errorf("send agent HTTP request: %w", err)
	}
	defer func() {
		_ = response.Body.Close() // best-effort close after the bounded read
	}()
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		return adapterHTTPResponse{}, fmt.Errorf("redirect from %s was refused; call the final destination explicitly", request.URL.Host)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, int64(limit)+1))
	if err != nil {
		return adapterHTTPResponse{}, fmt.Errorf("read agent HTTP response: %w", err)
	}
	truncated := len(body) > limit
	if truncated {
		body = body[:limit]
	}
	return adapterHTTPResponse{
		Status: response.StatusCode, Header: response.Header.Clone(), Body: body,
		Truncated: truncated, StatusText: response.Status, DurationMs: time.Since(started).Milliseconds(),
	}, nil
}

// Close cancels active calls, closes idle connections and waits for readers.
func (a *httpAdapter) Close() error {
	if a == nil || a.workers == nil {
		return nil
	}
	return a.workers.close(func() error {
		if a.idle != nil {
			a.idle.CloseIdleConnections()
		}
		return nil
	})
}
