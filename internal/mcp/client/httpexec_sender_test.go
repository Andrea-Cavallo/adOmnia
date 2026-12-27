package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHTTPExecSenderRoundTrip(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if r.Method != http.MethodPost || r.Header.Get("X-Test") != "value" || string(body) != `{"jsonrpc":"2.0"}` {
			t.Errorf("unexpected request: %s %s %q", r.Method, r.Header.Get("X-Test"), body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	response, err := NewHTTPExecSender().Send(ctx, HTTPRequest{
		RequestID: "sender-test",
		Method:    http.MethodPost,
		URL:       server.URL,
		Headers:   []KeyValue{{Key: "X-Test", Value: "value", Enabled: true}, {Key: "X-Disabled", Value: "no", Enabled: false}},
		Body:      `{"jsonrpc":"2.0"}`,
		TimeoutMs: 5000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || response.Body != `{"jsonrpc":"2.0","id":1,"result":{}}` {
		t.Fatalf("response = %+v", response)
	}
}
