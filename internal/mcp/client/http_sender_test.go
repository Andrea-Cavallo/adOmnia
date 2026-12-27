package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHTTPSenderStripsCredentialsOnCrossOriginRedirect(t *testing.T) {
	type captured struct {
		authorization string
		cookie        string
		session       string
		origin        string
		trace         string
	}
	seen := make(chan captured, 1)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- captured{
			authorization: r.Header.Get("Authorization"),
			cookie:        r.Header.Get("Cookie"),
			session:       r.Header.Get(sessionHeader),
			origin:        r.Header.Get("Origin"),
			trace:         r.Header.Get("X-Trace"),
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	t.Cleanup(source.Close)

	sender := NewHTTPSender(source.Client())
	response, err := sender.Send(t.Context(), HTTPRequest{
		Method:   http.MethodPost,
		URL:      source.URL,
		BodyType: "json",
		Body:     `{}`,
		Headers: []KeyValue{
			{Key: "Authorization", Value: "Bearer redirect-secret", Enabled: true},
			{Key: "Cookie", Value: "session=redirect-secret", Enabled: true},
			{Key: sessionHeader, Value: "redirect-session", Enabled: true},
			{Key: "Origin", Value: source.URL, Enabled: true},
			{Key: "X-Trace", Value: "keep", Enabled: true},
		},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", response.StatusCode)
	}
	got := <-seen
	if got.authorization != "" || got.cookie != "" || got.session != "" || got.origin != "" {
		t.Fatalf("sensitive headers survived redirect: %+v", got)
	}
	if got.trace != "keep" {
		t.Errorf("unrelated header = %q, want keep", got.trace)
	}
}

func TestHTTPSenderRedirectPolicyCoversLoopbackChange(t *testing.T) {
	next := &http.Request{
		URL: &url.URL{Scheme: "http", Host: "example.com"},
		Header: http.Header{
			"authorization":                []string{"Bearer secret"},
			"origin":                       []string{"http://127.0.0.1:8080"},
			strings.ToLower(sessionHeader): []string{"session"},
			"X-Trace":                      []string{"keep"},
		},
	}
	via := []*http.Request{{URL: &url.URL{Scheme: "http", Host: "127.0.0.1:8080"}}}
	if err := checkMCPRedirect(next, via); err != nil {
		t.Fatalf("checkMCPRedirect: %v", err)
	}
	for _, key := range []string{"authorization", "origin", strings.ToLower(sessionHeader)} {
		if values, present := next.Header[key]; present {
			t.Errorf("loopback-changing redirect retained %s: %v", key, values)
		}
	}
	if next.Header.Get("X-Trace") != "keep" {
		t.Errorf("unrelated header was removed: %v", next.Header)
	}
}

func TestHTTPSenderValidatesOriginBeforeDialing(t *testing.T) {
	sender := NewHTTPSender(nil)
	_, err := sender.Send(t.Context(), HTTPRequest{
		Method: http.MethodPost,
		URL:    "http://127.0.0.1:1/mcp",
		Headers: []KeyValue{
			{Key: "Origin", Value: "https://example.com/not-an-origin", Enabled: true},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "Origin") {
		t.Fatalf("error = %v, want Origin validation", err)
	}
}

func TestHTTPSenderHonorsTimeout(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	t.Cleanup(func() {
		once.Do(func() { close(release) })
		server.Close()
	})
	sender := NewHTTPSender(server.Client())
	sender.Timeout = 25 * time.Millisecond
	_, err := sender.Send(context.Background(), HTTPRequest{Method: http.MethodPost, URL: server.URL})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error = %v", err)
	}
	once.Do(func() { close(release) })
}

func TestHTTPSenderBoundsResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "0123456789")
	}))
	t.Cleanup(server.Close)
	sender := NewHTTPSender(server.Client())
	sender.MaxResponseBytes = 4
	response, err := sender.Send(t.Context(), HTTPRequest{Method: http.MethodPost, URL: server.URL})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !response.BodyTruncated || response.Body != "0123" || response.BodyTotalBytes != 5 {
		t.Fatalf("bounded response = %+v", response)
	}
}
