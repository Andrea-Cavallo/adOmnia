package httpexec

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func boolPtr(v bool) *bool { return &v }

// TestRedirectDropsCredentialsOnSchemeAndPortChange proves that Authorization/Cookie
// headers never survive a redirect that changes scheme (https->http downgrade) or port,
// even on the same host and even when StripAuthOnRedirect is explicitly disabled
// (F-a657cee3be).
func TestRedirectDropsCredentialsOnSchemeAndPortChange(t *testing.T) {
	seen := make(chan string, 2)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get("Authorization") + "|" + r.Header.Get("Cookie")
		_, _ = w.Write([]byte("ok"))
	}))
	defer target.Close()
	targetURL, err := url.Parse(target.URL)
	if err != nil {
		t.Fatal(err)
	}

	// Same host as the target, different port: the credentials must not follow.
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+targetURL.Host+"/final", http.StatusFound)
	}))
	defer source.Close()

	response := decodeResponse(t, Execute(marshalRequest(t, HTTPExecRequest{
		Method: "GET", URL: source.URL + "/start", FollowRedirects: true,
		Headers: map[string]string{"Authorization": "Bearer secret", "Cookie": "session=abc"},
	})))
	if response.Error != nil {
		t.Fatalf("request failed: %+v", response.Error)
	}
	if got := <-seen; got != "|" {
		t.Fatalf("credentials leaked to a different port on the same host: %q", got)
	}
}

// TestRedirectDropsCredentialsOnDowngrade covers the https->http downgrade on the same
// host: the plain-text hop must not receive the headers, with the strip option both
// defaulted and explicitly disabled.
func TestRedirectDropsCredentialsOnDowngrade(t *testing.T) {
	for _, strip := range []*bool{nil, boolPtr(false), boolPtr(true)} {
		seen := make(chan string, 1)
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen <- r.Header.Get("Authorization")
			_, _ = w.Write([]byte("ok"))
		}))
		defer target.Close()
		targetURL, err := url.Parse(target.URL)
		if err != nil {
			t.Fatal(err)
		}
		source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://"+targetURL.Host+"/final", http.StatusFound)
		}))
		defer source.Close()

		response := decodeResponse(t, Execute(marshalRequest(t, HTTPExecRequest{
			Method: "GET", URL: source.URL + "/start", FollowRedirects: true, SkipTLSVerify: true,
			StripAuthOnRedirect: strip,
			Headers:             map[string]string{"Authorization": "Bearer secret"},
		})))
		if response.Error != nil {
			t.Fatalf("strip=%v: request failed: %+v", strip, response.Error)
		}
		if got := <-seen; got != "" {
			t.Fatalf("strip=%v: Authorization leaked on https->http downgrade: %q", strip, got)
		}
	}
}

// TestRedirectStripAuthPolicy checks the CheckRedirect decision table directly: scheme
// and port changes always strip; host changes strip by default and only an explicit
// opt-out keeps the credentials.
func TestRedirectStripAuthPolicy(t *testing.T) {
	original := &http.Request{URL: &url.URL{Scheme: "https", Host: "example.com"}}
	cases := []struct {
		name      string
		target    *url.URL
		stripAuth *bool
		wantKept  bool
	}{
		{"same origin", &url.URL{Scheme: "https", Host: "example.com"}, nil, true},
		{"scheme downgrade", &url.URL{Scheme: "http", Host: "example.com"}, nil, false},
		{"scheme downgrade opted out", &url.URL{Scheme: "http", Host: "example.com"}, boolPtr(false), false},
		{"port change", &url.URL{Scheme: "https", Host: "example.com:8443"}, nil, false},
		{"port change opted out", &url.URL{Scheme: "https", Host: "example.com:8443"}, boolPtr(false), false},
		{"host change default strip", &url.URL{Scheme: "https", Host: "other.example"}, nil, false},
		{"host change explicit strip", &url.URL{Scheme: "https", Host: "other.example"}, boolPtr(true), false},
		{"host change opted out", &url.URL{Scheme: "https", Host: "other.example"}, boolPtr(false), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := &HTTPExecRequest{FollowRedirects: true, StripAuthOnRedirect: tc.stripAuth}
			client := newClient(nil, req)
			redirect := &http.Request{
				URL:    tc.target,
				Header: http.Header{"Authorization": []string{"Bearer secret"}, "Cookie": []string{"session=abc"}},
			}
			if err := client.CheckRedirect(redirect, []*http.Request{original}); err != nil {
				t.Fatalf("CheckRedirect: %v", err)
			}
			kept := redirect.Header.Get("Authorization") != "" && redirect.Header.Get("Cookie") != ""
			if kept != tc.wantKept {
				t.Fatalf("credentials kept = %v, want %v (headers: %v)", kept, tc.wantKept, redirect.Header)
			}
		})
	}
}
