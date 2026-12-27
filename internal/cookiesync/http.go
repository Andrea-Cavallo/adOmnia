package cookiesync

import (
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

func (s *Service) handleHTTP(w http.ResponseWriter, r *http.Request) {
	if !loopbackHost(r.Host) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "cookie sync only answers on the loopback address"})
		return
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if !extensionOrigin(origin) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "cookie sync only answers browser extensions"})
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "content-type, x-adomnia-cookie-sync")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Max-Age", "600")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	switch {
	case r.URL.Path == "/discover" && r.Method == http.MethodGet:
		s.handleDiscover(w)
	case r.URL.Path == "/pair" && r.Method == http.MethodPost:
		s.handlePairRequest(w, r)
	case r.URL.Path == "/pair" && r.Method == http.MethodGet:
		s.handlePairPoll(w, r)
	case r.URL.Path == "/ws" && r.Method == http.MethodGet:
		s.handleSocket(w, r)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unknown endpoint"})
	}
}

func (s *Service) handleDiscover(w http.ResponseWriter) {
	s.mu.RLock()
	port := s.port
	paired := s.paired
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"app":     "adomnia",
		"version": s.version,
		"port":    port,
		"paired":  paired,
	})
}

func extensionOrigin(origin string) bool {
	if origin == "" || strings.ContainsAny(origin, " \t\r\n,") {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "chrome-extension", "moz-extension", "safari-web-extension":
		return parsed.Hostname() != "" && parsed.Port() == ""
	default:
		return false
	}
}

func loopbackHost(hostport string) bool {
	value := strings.TrimSpace(hostport)
	if value == "" || strings.ContainsAny(value, "/@") {
		return false
	}
	host := value
	if splitHost, port, err := net.SplitHostPort(value); err == nil {
		if !validPort(port) {
			return false
		}
		host = splitHost
	} else if strings.Contains(value, ":") && net.ParseIP(strings.Trim(value, "[]")) == nil {
		return false
	}
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func validPort(value string) bool {
	port, err := strconv.Atoi(value)
	return err == nil && port > 0 && port <= 65535
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	body, err := jsonutil.Marshal(payload)
	if err != nil {
		body = []byte(`{"error":"could not encode the response"}`)
		status = http.StatusInternalServerError
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body) // the client may have disconnected after the response started
}
