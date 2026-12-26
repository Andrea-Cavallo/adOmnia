package sidecar

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// isAllowedOrigin reports whether a browser Origin may call the local sidecar.
// The sidecar is loopback-only, so we accept any localhost-family origin
// regardless of port or scheme. This must include the Wails webview origins,
// which differ by platform/runtime version: "wails://wails" (older) and
// "http://wails.localhost" / "https://wails.localhost" (WebView2 / newer).
func isAllowedOrigin(origin string) bool {
	if origin == "" || origin == "wails://wails" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := u.Hostname()
	return host == "localhost" ||
		host == "127.0.0.1" ||
		host == "::1" ||
		strings.HasSuffix(host, ".localhost")
}

var (
	sidecarToken     string
	sidecarTokenErr  error
	sidecarTokenOnce sync.Once
	readRandom       = rand.Read
)

func generateSidecarToken(read func([]byte) (int, error)) (string, error) {
	b := make([]byte, 32)
	if _, err := read(b); err != nil {
		return "", fmt.Errorf("cannot generate sidecar token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// InitToken creates the per-launch sidecar token. A crypto/rand failure is
// returned to the caller: the sidecar then rejects every request instead of
// crashing the process or accepting an empty token.
func InitToken() error {
	sidecarTokenOnce.Do(func() {
		token, err := generateSidecarToken(readRandom)
		if err != nil {
			sidecarTokenErr = err
			return
		}
		sidecarToken = token
	})
	if sidecarTokenErr != nil {
		return sidecarTokenErr
	}
	if sidecarToken == "" {
		return errors.New("sidecar token is not available")
	}
	return nil
}

// withSecurity replaces the old open CORS wildcard with origin allowlist +
// per-request token validation + body size cap on POST/PUT.
func WithSecurity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if !isAllowedOrigin(origin) {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, QUERY, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Sidecar-Token")

		// Respond to CORS preflight without token check
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		// The OAuth redirect is opened by an external identity provider and
		// authenticates itself with the one-time state stored by /oauth/start.
		publicOAuthCallback := r.Method == http.MethodGet && r.URL.Path == "/oauth/callback"

		// Require valid session token on all non-OPTIONS requests except the
		// provider redirect callback.
		// EventSource cannot set custom headers, so stream endpoints may pass it
		// as a query parameter on the localhost-only sidecar URL. The query
		// parameter is accepted only on GET/HEAD (streams): state-changing
		// requests must carry the header so the token never lands in a URL,
		// referrer or proxy log.
		if !publicOAuthCallback {
			token := r.Header.Get("X-Sidecar-Token")
			if token == "" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
				token = r.URL.Query().Get("token")
			}
			if sidecarToken == "" || token != sidecarToken {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}

		// Limit request bodies to 10 MB to prevent memory pressure
		if (r.Method == http.MethodPost || r.Method == http.MethodPut) && r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
		}

		next.ServeHTTP(w, r)
	})
}

// Token returns the local authentication token required by sidecar callers.
func Token() string {
	return sidecarToken
}
