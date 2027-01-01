package socketio

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"testing"
	"time"
)

type covProtocolTimeoutError struct{}

func (covProtocolTimeoutError) Error() string   { return "fabricated timeout" }
func (covProtocolTimeoutError) Timeout() bool   { return true }
func (covProtocolTimeoutError) Temporary() bool { return true }

func covProtocolParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse URL %q: %v", raw, err)
	}
	return u
}

func TestCovProtocolFormatConnectionErrorNetworkMappings(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		target string
		want   string
	}{
		{name: "actively refused", err: errors.New("connect: actively refused"), target: "ws://localhost", want: "connect ECONNREFUSED 127.0.0.1:80"},
		{name: "no route", err: errors.New("no route to host"), target: "wss://example.com", want: "connect EHOSTUNREACH example.com:443"},
		{name: "host unreachable code", err: errors.New("ehostunreach"), target: "http://example.com:8080", want: "connect EHOSTUNREACH example.com:8080"},
		{name: "network unreachable", err: errors.New("network is unreachable"), target: "https://example.com", want: "connect ENETUNREACH example.com:443"},
		{name: "network unreachable code", err: errors.New("enetunreach"), target: "http://example.com", want: "connect ENETUNREACH example.com:80"},
		{name: "io timeout", err: errors.New("i/o timeout"), target: "http://example.com:8080", want: "connect ETIMEDOUT example.com:8080"},
		{name: "response header timeout", err: errors.New("timeout awaiting response headers"), target: "https://example.com", want: "connect ETIMEDOUT example.com:443"},
		{name: "tls timeout", err: errors.New("tls handshake timeout"), target: "http://example.com", want: "connect ETIMEDOUT example.com:80"},
		{name: "dns fallback hostname", err: errors.New("no such host"), target: "http://fallback.example", want: "getaddrinfo ENOTFOUND fallback.example"},
		{name: "dns error name", err: &net.DNSError{Err: "no such host", Name: "dns.example"}, target: "http://fallback.example", want: "getaddrinfo ENOTFOUND dns.example"},
		{name: "formatted error prefix", err: errors.New("  Error: already formatted  "), target: "http://example.com", want: "already formatted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FormatConnectionError(tt.err, covProtocolParseURL(t, tt.target), 0); got != tt.want {
				t.Fatalf("FormatConnectionError() = %q; want %q", got, tt.want)
			}
		})
	}
}

func TestCovProtocolFormatConnectionErrorTimeoutAndProxy(t *testing.T) {
	target := covProtocolParseURL(t, "https://example.com/socket.io/")
	if got := FormatConnectionError(fmt.Errorf("dial: %w", context.Canceled), target, 0); got != "Request canceled" {
		t.Fatalf("canceled error = %q", got)
	}
	if got := FormatConnectionError(covProtocolTimeoutError{}, target, 1500*time.Millisecond); got != "request timed out after 1500 ms" {
		t.Fatalf("net timeout error = %q", got)
	}
	if got := FormatConnectionError(context.DeadlineExceeded, target, -time.Second); got != "request timed out" {
		t.Fatalf("negative timeout error = %q", got)
	}

	proxyDial := &net.OpError{
		Op:   "dial",
		Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8080},
		Err:  errors.New("connection refused"),
	}
	proxyErr := &net.OpError{Op: "proxyconnect", Err: proxyDial}
	if got, want := FormatConnectionError(proxyErr, target, 0), "could not connect to the proxy: connect ECONNREFUSED 127.0.0.1:8080"; got != want {
		t.Fatalf("proxy error with address = %q; want %q", got, want)
	}
	proxyErr = &net.OpError{Op: "proxyconnect", Err: errors.New("connection refused")}
	if got, want := FormatConnectionError(proxyErr, target, 0), "could not connect to the proxy: connect ECONNREFUSED the proxy"; got != want {
		t.Fatalf("proxy error without address = %q; want %q", got, want)
	}
}

func TestCovProtocolRequestErrorAddressFormatting(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{raw: "http://localhost", want: "127.0.0.1:80"},
		{raw: "https://LOCALHOST", want: "127.0.0.1:443"},
		{raw: "https://example.com:8443", want: "example.com:8443"},
		{raw: "http://[::1]:8080", want: "[::1]:8080"},
		{raw: "ws://example.com", want: "example.com:80"},
	}
	for _, tt := range tests {
		if got := requestErrorAddress(covProtocolParseURL(t, tt.raw)); got != tt.want {
			t.Errorf("requestErrorAddress(%q) = %q; want %q", tt.raw, got, tt.want)
		}
	}
}
