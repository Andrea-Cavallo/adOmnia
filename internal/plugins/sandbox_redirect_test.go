package plugins

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestHTTPFetchClientRejectsRedirectToPrivateIP proves that a public redirector cannot
// bounce adomnia.http.fetch to a loopback/private service (F-8fd4cb8429): every redirect
// hop must pass the same private-IP check as the initial URL.
func TestHTTPFetchClientRejectsRedirectToPrivateIP(t *testing.T) {
	client := newHTTPFetchClient()
	if client.CheckRedirect == nil {
		t.Fatal("the fetch client must validate every redirect hop")
	}
	client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Hostname() == "example.com" {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"http://127.0.0.1:6379/"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    req,
			}, nil
		}
		t.Errorf("the redirect to a private IP must never be dialed: %s", req.URL)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader("leaked")),
			Request:    req,
		}, nil
	})
	req, err := http.NewRequest("GET", "http://example.com/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Do(req); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("a redirect to loopback must fail closed, got %v", err)
	}
}

// TestHTTPFetchClientRedirectPolicy checks the hop limit and that public redirect
// targets stay allowed.
func TestHTTPFetchClientRedirectPolicy(t *testing.T) {
	client := newHTTPFetchClient()
	via := make([]*http.Request, 10)
	for i := range via {
		via[i] = &http.Request{}
	}
	publicReq, _ := http.NewRequest("GET", "https://93.184.216.34/next", nil)
	if err := client.CheckRedirect(publicReq, via[:1]); err != nil {
		t.Fatalf("a public redirect target must stay allowed: %v", err)
	}
	if err := client.CheckRedirect(publicReq, via); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("the 10-hop limit must be kept, got %v", err)
	}
	privateReq, _ := http.NewRequest("GET", "http://169.254.169.254/latest/meta-data/", nil)
	if err := client.CheckRedirect(privateReq, via[:1]); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("a link-local redirect target must be blocked, got %v", err)
	}
}
