package client

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// nilContext is the nil context the guards under test must reject; a literal nil trips SA1012.
var nilContext context.Context

// roundTripFunc adapts a function to http.RoundTripper so tests can supply a
// hermetic transport that never touches the network.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// noDialTransport fails the test when a request would leave the process.
func noDialTransport(t *testing.T) http.RoundTripper {
	t.Helper()
	return roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("transport must not be called")
		return nil, errors.New("unexpected dial")
	})
}

type closeTrackingTransport struct {
	closed bool
}

func (t *closeTrackingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("unexpected dial")
}

func (t *closeTrackingTransport) CloseIdleConnections() {
	t.closed = true
}

func TestHTTPSenderRejectsInvalidEndpoints(t *testing.T) {
	cases := []struct {
		name string
		url  string
		want string
	}{
		{name: "empty endpoint", url: "", want: "MCP endpoint is required"},
		{name: "blank endpoint", url: "   ", want: "MCP endpoint is required"},
		{name: "control character", url: "http://exa\rmple.com/", want: "control character"},
		{name: "unparseable endpoint", url: "http://example.com:abc/", want: "invalid MCP endpoint"},
		{name: "wrong scheme", url: "ftp://example.com/", want: "must use http or https"},
		{name: "missing host", url: "http:///path", want: "must include a host"},
		{name: "user information", url: "http://alice@example.com/", want: "must not contain user information"},
		{name: "user and password", url: "http://alice:pw123@example.com/", want: "must not contain user information"},
		{name: "fragment", url: "http://example.com/#frag", want: "must not contain a fragment"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sender := NewHTTPSender(&http.Client{Transport: noDialTransport(t)})
			_, err := sender.Send(t.Context(), HTTPRequest{Method: http.MethodPost, URL: tc.url})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestHTTPSenderValidatesTimeoutsAndLimits(t *testing.T) {
	newSender := func(t *testing.T) *HTTPSender {
		return NewHTTPSender(&http.Client{Transport: noDialTransport(t)})
	}

	t.Run("negative request timeout", func(t *testing.T) {
		_, err := newSender(t).Send(t.Context(), HTTPRequest{Method: http.MethodPost, URL: "http://example.test/", TimeoutMs: -1})
		if err == nil || !strings.Contains(err.Error(), "MCP timeout must not be negative") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("negative sender timeout", func(t *testing.T) {
		sender := newSender(t)
		sender.Timeout = -time.Second
		_, err := sender.Send(t.Context(), HTTPRequest{Method: http.MethodPost, URL: "http://example.test/"})
		if err == nil || !strings.Contains(err.Error(), "MCP HTTP timeout must not be negative") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("overflowing request timeout", func(t *testing.T) {
		_, err := newSender(t).Send(t.Context(), HTTPRequest{Method: http.MethodPost, URL: "http://example.test/", TimeoutMs: math.MaxInt64})
		if err == nil || !strings.Contains(err.Error(), "MCP timeout is too large") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("negative response limit", func(t *testing.T) {
		sender := newSender(t)
		sender.MaxResponseBytes = -1
		_, err := sender.Send(t.Context(), HTTPRequest{Method: http.MethodPost, URL: "http://example.test/"})
		if err == nil || !strings.Contains(err.Error(), "invalid MCP response body limit") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("overflowing response limit", func(t *testing.T) {
		sender := newSender(t)
		sender.MaxResponseBytes = math.MaxInt64
		_, err := sender.Send(t.Context(), HTTPRequest{Method: http.MethodPost, URL: "http://example.test/"})
		if err == nil || !strings.Contains(err.Error(), "invalid MCP response body limit") {
			t.Fatalf("error = %v", err)
		}
	})
}

// TestHTTPSenderZeroValueDefaults verifies that a sender with only a transport
// configured falls back to the documented defaults and still completes a call.
func TestHTTPSenderZeroValueDefaults(t *testing.T) {
	var gotMethod, gotContentType string
	sender := &HTTPSender{Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotMethod = r.Method
		gotContentType = r.Header.Get("Content-Type")
		return &http.Response{
			StatusCode: 200,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader("{}")),
		}, nil
	})}}
	response, err := sender.Send(t.Context(), HTTPRequest{URL: "http://example.test/mcp", BodyType: "json", Body: "{}", TimeoutMs: 1000})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if response.StatusCode != 200 || response.Body != "{}" {
		t.Fatalf("response = %+v", response)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("empty method defaulted to %q, want POST", gotMethod)
	}
	if gotContentType != "application/json" {
		t.Errorf("json body type set Content-Type %q", gotContentType)
	}
}

func TestHTTPSenderRejectsInvalidHeaders(t *testing.T) {
	cases := []struct {
		name    string
		headers []KeyValue
		want    string
	}{
		{
			name:    "header name that is not a token",
			headers: []KeyValue{{Key: "Bad Header", Value: "v", Enabled: true}},
			want:    `invalid MCP HTTP header name "Bad Header"`,
		},
		{
			name:    "carriage return in value",
			headers: []KeyValue{{Key: "X-Test", Value: "a\rb", Enabled: true}},
			want:    "invalid control character in MCP HTTP header X-Test",
		},
		{
			name:    "NUL in value",
			headers: []KeyValue{{Key: "X-Test", Value: "a\x00b", Enabled: true}},
			want:    "invalid control character in MCP HTTP header X-Test",
		},
		{
			name: "duplicate Origin headers",
			headers: []KeyValue{
				{Key: "Origin", Value: "https://a.example", Enabled: true},
				{Key: "origin", Value: "https://b.example", Enabled: true},
			},
			want: "more than one Origin header",
		},
		{
			name:    "empty Origin",
			headers: []KeyValue{{Key: "Origin", Value: "  ", Enabled: true}},
			want:    "MCP Origin header is empty",
		},
		{
			name:    "Origin with wrong scheme",
			headers: []KeyValue{{Key: "Origin", Value: "ftp://example.com", Enabled: true}},
			want:    "invalid MCP Origin header",
		},
		{
			name:    "Origin without host",
			headers: []KeyValue{{Key: "Origin", Value: "not-a-url", Enabled: true}},
			want:    "invalid MCP Origin header",
		},
		{
			name:    "Origin with a path",
			headers: []KeyValue{{Key: "Origin", Value: "https://example.com/path", Enabled: true}},
			want:    "MCP Origin must contain only a scheme and host",
		},
		{
			name:    "Origin with user information",
			headers: []KeyValue{{Key: "Origin", Value: "https://user@example.com", Enabled: true}},
			want:    "MCP Origin must contain only a scheme and host",
		},
		{
			name:    "Origin with a query",
			headers: []KeyValue{{Key: "Origin", Value: "https://example.com/?q=1", Enabled: true}},
			want:    "MCP Origin must contain only a scheme and host",
		},
		{
			name:    "Origin with a fragment",
			headers: []KeyValue{{Key: "Origin", Value: "https://example.com/#f", Enabled: true}},
			want:    "MCP Origin must contain only a scheme and host",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sender := NewHTTPSender(&http.Client{Transport: noDialTransport(t)})
			_, err := sender.Send(t.Context(), HTTPRequest{
				Method:  http.MethodPost,
				URL:     "http://example.test/mcp",
				Headers: tc.headers,
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

// TestHTTPSenderSkipsDisabledRowsAndAcceptsValidOrigin verifies the header rows
// that must reach the transport.
func TestHTTPSenderSkipsDisabledRowsAndAcceptsValidOrigin(t *testing.T) {
	var gotHeader http.Header
	sender := NewHTTPSender(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotHeader = r.Header.Clone()
		return &http.Response{
			StatusCode: 200,
			Status:     "200 OK",
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader("{}")),
		}, nil
	})})
	_, err := sender.Send(t.Context(), HTTPRequest{
		Method: http.MethodPost,
		URL:    "http://example.test/mcp",
		Headers: []KeyValue{
			{Key: "Bad Header", Value: "v", Enabled: false},
			{Key: "Origin", Value: "https://example.com", Enabled: true},
			{Key: "X-Test", Value: "keep", Enabled: true},
		},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := gotHeader.Get("Origin"); got != "https://example.com" {
		t.Errorf("Origin = %q", got)
	}
	if got := gotHeader.Get("X-Test"); got != "keep" {
		t.Errorf("X-Test = %q", got)
	}
	if got := gotHeader.Get("Bad Header"); got != "" {
		t.Errorf("disabled row reached the transport: %q", got)
	}
}

func TestHTTPSenderNilGuards(t *testing.T) {
	t.Run("nil sender", func(t *testing.T) {
		var sender *HTTPSender
		if _, err := sender.Send(t.Context(), HTTPRequest{}); err == nil || !strings.Contains(err.Error(), "MCP HTTP sender is nil") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("nil context", func(t *testing.T) {
		sender := NewHTTPSender(&http.Client{Transport: noDialTransport(t)})
		if _, err := sender.Send(nilContext, HTTPRequest{}); err == nil || !strings.Contains(err.Error(), "MCP HTTP context is nil") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("invalid method reaches request construction", func(t *testing.T) {
		sender := NewHTTPSender(&http.Client{Transport: noDialTransport(t)})
		_, err := sender.Send(t.Context(), HTTPRequest{Method: "BAD METHOD", URL: "http://example.test/"})
		if err == nil || !strings.Contains(err.Error(), "creating MCP HTTP request") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("CloseIdleConnections releases the configured client", func(t *testing.T) {
		var nilSender *HTTPSender
		nilSender.CloseIdleConnections()
		transport := &closeTrackingTransport{}
		sender := NewHTTPSender(&http.Client{Transport: transport})
		sender.CloseIdleConnections()
		if !transport.closed {
			t.Fatal("CloseIdleConnections did not reach the configured transport")
		}
	})
}

func TestHTTPSenderRedirectPolicyMatrix(t *testing.T) {
	urlOf := func(t *testing.T, raw string) *url.URL {
		t.Helper()
		parsed, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse %q: %v", raw, err)
		}
		return parsed
	}
	requestTo := func(t *testing.T, raw string) *http.Request {
		t.Helper()
		return &http.Request{URL: urlOf(t, raw), Header: http.Header{}}
	}

	t.Run("redirect limit", func(t *testing.T) {
		via := make([]*http.Request, maxHTTPRedirects)
		for i := range via {
			via[i] = requestTo(t, "http://example.test/")
		}
		err := checkMCPRedirect(requestTo(t, "http://example.test/"), via)
		if err == nil || !strings.Contains(err.Error(), "stopped after 10 MCP redirects") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("no previous request", func(t *testing.T) {
		if err := checkMCPRedirect(requestTo(t, "http://example.test/"), nil); err != nil {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("same origin keeps sensitive headers", func(t *testing.T) {
		next := requestTo(t, "http://127.0.0.1:8080/other")
		next.Header.Set("Authorization", "Bearer secret")
		via := []*http.Request{requestTo(t, "http://127.0.0.1:8080/first")}
		if err := checkMCPRedirect(next, via); err != nil {
			t.Fatalf("error = %v", err)
		}
		if got := next.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("same-origin redirect stripped Authorization: %q", got)
		}
	})

	t.Run("origin comparison", func(t *testing.T) {
		cases := []struct {
			name  string
			left  string
			right string
			want  bool
		}{
			{name: "nil left", left: "", right: "http://a.example/", want: false},
			{name: "nil right", left: "http://a.example/", right: "", want: false},
			{name: "same http origin without ports", left: "http://a.example/", right: "http://a.example/x", want: true},
			{name: "same https origin without ports", left: "https://a.example/", right: "https://a.example/x", want: true},
			{name: "explicit default port matches", left: "https://a.example/", right: "https://a.example:443/x", want: true},
			{name: "different ports", left: "http://a.example/", right: "http://a.example:8080/", want: false},
			{name: "different schemes", left: "http://a.example/", right: "https://a.example/", want: false},
			{name: "different hosts", left: "http://a.example/", right: "http://b.example/", want: false},
		}
		for _, tc := range cases {
			var left, right *url.URL
			if tc.left != "" {
				left = urlOf(t, tc.left)
			}
			if tc.right != "" {
				right = urlOf(t, tc.right)
			}
			if got := sameHTTPOrigin(left, right); got != tc.want {
				t.Errorf("%s: sameHTTPOrigin = %v, want %v", tc.name, got, tc.want)
			}
		}
	})

	t.Run("effective ports", func(t *testing.T) {
		cases := []struct {
			raw  string
			want string
		}{
			{raw: "http://a.example/", want: "80"},
			{raw: "https://a.example/", want: "443"},
			{raw: "http://a.example:8080/", want: "8080"},
		}
		for _, tc := range cases {
			if got := effectiveHTTPPort(urlOf(t, tc.raw)); got != tc.want {
				t.Errorf("effectiveHTTPPort(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		}
	})

	t.Run("scheme downgrade", func(t *testing.T) {
		if !isHTTPDowngrade(urlOf(t, "https://a.example/"), urlOf(t, "http://a.example/")) {
			t.Error("https to http must be a downgrade")
		}
		if isHTTPDowngrade(urlOf(t, "http://a.example/"), urlOf(t, "https://a.example/")) {
			t.Error("http to https is not a downgrade")
		}
		if isHTTPDowngrade(urlOf(t, "http://a.example/"), urlOf(t, "http://a.example/")) {
			t.Error("http to http is not a downgrade")
		}
	})

	t.Run("loopback detection", func(t *testing.T) {
		cases := []struct {
			raw  string
			want bool
		}{
			{raw: "http://localhost/", want: true},
			{raw: "http://LOCALHOST/", want: true},
			{raw: "http://localhost./", want: true},
			{raw: "http://127.0.0.1:8080/", want: true},
			{raw: "http://[::1]:8080/", want: true},
			{raw: "http://example.com/", want: false},
			{raw: "http://[fe80::1%25eth0]/", want: false},
		}
		for _, tc := range cases {
			if got := isLoopbackURL(urlOf(t, tc.raw)); got != tc.want {
				t.Errorf("isLoopbackURL(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		}
		if isLoopbackURL(nil) {
			t.Error("isLoopbackURL(nil) = true")
		}
	})
}

// TestHTTPSenderRedirectLimitStopsALoop verifies the redirect cap end to end
// against a loopback server that redirects to itself.
func TestHTTPSenderRedirectLimitStopsALoop(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, server.URL, http.StatusFound)
	}))
	t.Cleanup(server.Close)

	sender := NewHTTPSender(server.Client())
	_, err := sender.Send(t.Context(), HTTPRequest{Method: http.MethodPost, URL: server.URL})
	if err == nil || !strings.Contains(err.Error(), "stopped after 10 MCP redirects") {
		t.Fatalf("error = %v", err)
	}
}

// TestHTTPSenderHonorsBaseClientRedirectPolicy verifies that a redirect policy
// configured on the base client still runs before the MCP policy.
func TestHTTPSenderHonorsBaseClientRedirectPolicy(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	t.Cleanup(source.Close)

	base := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return errors.New("policy stop")
	}}
	sender := NewHTTPSender(base)
	_, err := sender.Send(t.Context(), HTTPRequest{Method: http.MethodPost, URL: source.URL})
	if err == nil || !strings.Contains(err.Error(), "policy stop") {
		t.Fatalf("error = %v", err)
	}
}

// TestHTTPSenderSurfacesBodyReadErrors verifies that a failing response body
// returns the read error together with the response metadata.
func TestHTTPSenderSurfacesBodyReadErrors(t *testing.T) {
	readErr := errors.New("body read failed")
	sender := NewHTTPSender(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Status:     "200 OK",
			Header:     http.Header{"X-Test": []string{"value"}},
			Body:       io.NopCloser(errorReader{err: readErr}),
		}, nil
	})})
	response, err := sender.Send(t.Context(), HTTPRequest{Method: http.MethodPost, URL: "http://example.test/"})
	if !errors.Is(err, readErr) {
		t.Fatalf("error = %v, want the read error", err)
	}
	if !strings.Contains(response.Error, "body read failed") {
		t.Errorf("response.Error = %q", response.Error)
	}
	if len(response.Headers) != 1 || response.Headers[0].Value != "value" {
		t.Errorf("response headers were lost: %+v", response.Headers)
	}
}

// TestHTTPSenderContextCancellationAbortsTheExchange verifies ctx cancellation
// propagates through the sender.
func TestHTTPSenderContextCancellationAbortsTheExchange(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)

	ctx, cancel := context.WithCancel(t.Context())
	sender := NewHTTPSender(server.Client())
	done := make(chan error, 1)
	go func() {
		_, err := sender.Send(ctx, HTTPRequest{Method: http.MethodPost, URL: server.URL})
		done <- err
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Send did not return after cancellation")
	}
}
