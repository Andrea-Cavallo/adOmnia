package socketio

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// FormatConnectionError renders a dial or handshake failure against target as a short human
// message in the style the adOmnia frontend shows (connect ECONNREFUSED host:port, getaddrinfo
// ENOTFOUND host, ...). target may be nil, in which case only the error text is returned.
func FormatConnectionError(err error, target *url.URL, timeout time.Duration) string {
	if err == nil {
		return ""
	}
	if target == nil {
		return strings.TrimPrefix(strings.TrimSpace(err.Error()), "Error: ")
	}
	requestTarget := cloneURL(target)
	switch requestTarget.Scheme {
	case "ws":
		requestTarget.Scheme = "http"
	case "wss":
		requestTarget.Scheme = "https"
	}
	return strings.TrimPrefix(formatRequestError(err, requestTarget, timeout), "Error: ")
}

// formatRequestError is the local request error formatter: canceled and
// timed-out requests get a plain message, everything else goes through formatConnectionError.
func formatRequestError(err error, target *url.URL, timeout time.Duration) string {
	if errors.Is(err, context.Canceled) {
		return "Request canceled"
	}
	var networkErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &networkErr) && networkErr.Timeout() {
		if timeout <= 0 {
			return "Error: request timed out"
		}
		return fmt.Sprintf("Error: request timed out after %d ms", timeout.Milliseconds())
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "proxyconnect" {
		return formatProxyError(opErr.Err)
	}
	return formatNetworkError(err, requestErrorAddress(target), target.Hostname())
}

// formatProxyError renders a proxy CONNECT failure, naming the proxy address when known.
func formatProxyError(err error) string {
	address := "the proxy"
	var dial *net.OpError
	if errors.As(err, &dial) && dial.Addr != nil {
		address = dial.Addr.String()
	}
	return "Error: could not connect to the proxy: " + strings.TrimPrefix(formatNetworkError(err, address, address), "Error: ")
}

// formatNetworkError maps the usual network failure texts to the short Node-style messages
// the frontend shows, and falls back to the error text itself.
func formatNetworkError(err error, targetAddr, hostname string) string {
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "connection refused"), strings.Contains(lower, "actively refused"):
		return "Error: connect ECONNREFUSED " + targetAddr
	case strings.Contains(lower, "connection reset"):
		return "Error: read ECONNRESET " + targetAddr
	case strings.Contains(lower, "no route to host"), strings.Contains(lower, "ehostunreach"):
		return "Error: connect EHOSTUNREACH " + targetAddr
	case strings.Contains(lower, "network is unreachable"), strings.Contains(lower, "enetunreach"):
		return "Error: connect ENETUNREACH " + targetAddr
	case strings.Contains(lower, "i/o timeout"), strings.Contains(lower, "timeout awaiting response headers"), strings.Contains(lower, "tls handshake timeout"):
		return "Error: connect ETIMEDOUT " + targetAddr
	case strings.Contains(lower, "no such host"):
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.Name != "" {
			return "Error: getaddrinfo ENOTFOUND " + dnsErr.Name
		}
		return "Error: getaddrinfo ENOTFOUND " + hostname
	}

	message := strings.TrimSpace(err.Error())
	if strings.HasPrefix(message, "Error: ") {
		return message
	}
	return "Error: " + message
}

// requestErrorAddress renders the host:port a request targeted, mapping localhost to 127.0.0.1
// and filling the default port for the scheme.
func requestErrorAddress(target *url.URL) string {
	host := target.Hostname()
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	port := target.Port()
	if port == "" {
		if target.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return net.JoinHostPort(host, port)
}
