package socketio

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Adapted from the upstream TestSocketIOConnectionErrorIsFriendly.
func TestFormatConnectionErrorIsFriendly(t *testing.T) {
	t.Parallel()
	target, err := url.Parse("ws://localhost:3001/socket.io/?EIO=4&transport=websocket")
	if err != nil {
		t.Fatalf("parse URL: %v", err)
	}

	got := FormatConnectionError(errors.New(`dial tcp [::1]:3001: connect: connection refused`), target, 30*time.Second)
	want := "connect ECONNREFUSED 127.0.0.1:3001"
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
	if strings.Contains(got, "dial tcp") || strings.Contains(got, "[::1]") {
		t.Fatalf("expected non-Go network error, got %q", got)
	}
}

func TestFormatConnectionErrorCases(t *testing.T) {
	t.Parallel()
	target, err := url.Parse("wss://example.com/socket.io/")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		err     error
		target  *url.URL
		timeout time.Duration
		want    string
	}{
		{"nil error", nil, target, 0, ""},
		{"nil target returns the error text", errors.New("boom"), nil, 0, "boom"},
		{"canceled", context.Canceled, target, 0, "Request canceled"},
		{"deadline exceeded", context.DeadlineExceeded, target, 30 * time.Second, "request timed out after 30000 ms"},
		{"timeout without a configured timeout", context.DeadlineExceeded, target, 0, "request timed out"},
		{"dns failure", &net.DNSError{Err: "no such host", Name: "example.com"}, target, 0, "getaddrinfo ENOTFOUND example.com"},
		{"connection reset", errors.New("read tcp 10.0.0.1:443: connection reset by peer"), target, 0, "read ECONNRESET example.com:443"},
		{"unclassified error keeps its text", errors.New("something odd"), target, 0, "something odd"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := FormatConnectionError(tt.err, tt.target, tt.timeout); got != tt.want {
				t.Fatalf("FormatConnectionError(%v, %v, %v) = %q; want %q", tt.err, tt.target, tt.timeout, got, tt.want)
			}
		})
	}
}
