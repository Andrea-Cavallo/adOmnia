// Preflight integration tests for the browser send path: when a cross-origin
// request needs a CORS preflight, which preflight responses pass, and how the
// preflight cache covers repeated sends, against hermetic httptest servers.

package httpexec

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSameOriginRequestSkipsPreflightWhenCORSEnforced(t *testing.T) {
	var optionsCount, actualCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			optionsCount.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		actualCount.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.Method = http.MethodPost
	req.Body = `{"x":1}`
	req.Headers = map[string]string{"Content-Type": "application/json", "X-Custom": "v"}
	req.BrowserOrigin = server.URL
	req.BrowserEnforceCORS = true

	executeOK(t, req)
	if optionsCount.Load() != 0 {
		t.Fatalf("same-origin request must not preflight, got %d OPTIONS", optionsCount.Load())
	}
	if actualCount.Load() != 1 {
		t.Fatalf("expected 1 actual request, got %d", actualCount.Load())
	}
}

func TestSimpleCrossOriginGETSkipsPreflight(t *testing.T) {
	var optionsCount, actualCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			optionsCount.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		actualCount.Add(1)
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	executeOK(t, req)
	if optionsCount.Load() != 0 {
		t.Fatalf("simple cross-origin GET must not preflight, got %d", optionsCount.Load())
	}
	if actualCount.Load() != 1 {
		t.Fatalf("expected actual request, got %d", actualCount.Load())
	}
}

func TestCrossOriginJSONPOSTRequiresPreflight(t *testing.T) {
	var optionsCount, actualCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			optionsCount.Add(1)
			w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
			w.Header().Set("Access-Control-Allow-Methods", "POST")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		actualCount.Add(1)
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.Method = http.MethodPost
	req.Body = `{"a":1}`
	req.Headers = map[string]string{"Content-Type": "application/json"}
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	executeOK(t, req)
	if optionsCount.Load() != 1 {
		t.Fatalf("JSON POST cross-origin must preflight, got %d", optionsCount.Load())
	}
	if actualCount.Load() != 1 {
		t.Fatalf("expected actual request after preflight, got %d", actualCount.Load())
	}
}

func TestAuthorizationHeaderTriggersPreflight(t *testing.T) {
	var optionsCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			optionsCount.Add(1)
			gotHeaders := strings.ToLower(r.Header.Get("Access-Control-Request-Headers"))
			if !strings.Contains(gotHeaders, "authorization") {
				t.Errorf("expected preflight to request authorization header, got %q", gotHeaders)
			}
			w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
			w.Header().Set("Access-Control-Allow-Methods", "GET")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true
	req.Headers = map[string]string{"Authorization": "Bearer xyz"}

	executeOK(t, req)
	if optionsCount.Load() != 1 {
		t.Fatalf("Authorization header must trigger preflight, got %d", optionsCount.Load())
	}
}

func TestPreflightAllowsSafelistedMethodWithoutAllowMethods(t *testing.T) {
	var sawActual atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		sawActual.Store(true)
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.Method = http.MethodPost
	req.Body = `{"a":1}`
	req.Headers = map[string]string{"Content-Type": "application/json"}
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	executeOK(t, req)
	if !sawActual.Load() {
		t.Fatal("expected actual request to run after a passing preflight")
	}
}

func TestPreflightRedirectFailsCORS(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			http.Redirect(w, r, "/redirected", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.Method = http.MethodPost
	req.Body = `{}`
	req.Headers = map[string]string{"Content-Type": "application/json"}
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "CORS_ERR" || !strings.Contains(resp.Error.Message, "preflight returned HTTP 302") {
		t.Fatalf("expected preflight redirect to fail CORS, got %+v", resp.Error)
	}
	if resp.Status != http.StatusFound {
		t.Fatalf("expected the preflight status on the error response, got %d", resp.Status)
	}
}

func TestPreflightServerError5xxFailsCORS(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.Method = http.MethodPost
	req.Body = `{}`
	req.Headers = map[string]string{"Content-Type": "application/json"}
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "CORS_ERR" || !strings.Contains(resp.Error.Message, "preflight returned HTTP 500") {
		t.Fatalf("expected 5xx preflight to fail, got %+v", resp.Error)
	}
}

func TestCredentialedPreflightRejectsWildcardOrigin(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "POST")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.Method = http.MethodPost
	req.Body = `{}`
	req.Headers = map[string]string{"Content-Type": "application/json"}
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserWithCredentials = true
	req.BrowserEnforceCORS = true

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "CORS_ERR" || !strings.Contains(resp.Error.Message, "credentials require the exact origin") {
		t.Fatalf("credentialed preflight must reject ACAO: *, got %+v", resp.Error)
	}
}

func TestCredentialedPreflightRejectsWildcardAllowedHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "POST")
			w.Header().Set("Access-Control-Allow-Headers", "*")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.Method = http.MethodPost
	req.Body = "hello"
	req.Headers = map[string]string{"Content-Type": "text/plain", "X-Custom": "v"}
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserWithCredentials = true
	req.BrowserEnforceCORS = true

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "CORS_ERR" || !strings.Contains(resp.Error.Message, "Access-Control-Allow-Headers does not allow x-custom") {
		t.Fatalf("credentialed preflight must reject ACAH: *, got %+v", resp.Error)
	}
}

func TestPreflightAllowMethodsCommaSeparatedList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
			w.Header().Set("Access-Control-Allow-Methods", "GET, PUT, PATCH, DELETE")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.Method = http.MethodPatch
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	executeOK(t, req)
}

func TestPreflightAllowMethodsDoesNotMatchUnlistedMethod(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.Method = http.MethodDelete
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	resp := decodeResponse(t, Execute(marshalRequest(t, req)))
	if resp.Error == nil || resp.Error.Code != "CORS_ERR" || !strings.Contains(resp.Error.Message, "Access-Control-Allow-Methods does not allow DELETE") {
		t.Fatalf("expected DELETE rejected, got %+v", resp.Error)
	}
}

func TestPreflightCacheSkipsSecondPreflight(t *testing.T) {
	defer ClearPreflightCache()
	ClearPreflightCache()
	var optionsCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			optionsCount.Add(1)
			w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
			w.Header().Set("Access-Control-Allow-Methods", "POST")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL)
	req.Method = http.MethodPost
	req.Body = `{"a":1}`
	req.Headers = map[string]string{"Content-Type": "application/json"}
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	executeOK(t, req)
	executeOK(t, req)
	if optionsCount.Load() != 1 {
		t.Fatalf("a cached preflight must cover the identical second send, got %d OPTIONS", optionsCount.Load())
	}
	ClearPreflightCache()
	executeOK(t, req)
	if optionsCount.Load() != 2 {
		t.Fatalf("clearing the cache must force a new preflight, got %d OPTIONS", optionsCount.Load())
	}
}

func TestPreflightRunsAgainOnARedirectHop(t *testing.T) {
	defer ClearPreflightCache()
	ClearPreflightCache()
	var optionsCount atomic.Int32
	var gotMethod, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		if r.Method == http.MethodOptions {
			optionsCount.Add(1)
			w.Header().Set("Access-Control-Allow-Methods", "POST")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/end", http.StatusTemporaryRedirect)
			return
		}
		body, _ := io.ReadAll(r.Body)
		gotMethod, gotBody = r.Method, string(body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	req := browserReq(server.URL + "/start")
	req.Method = http.MethodPost
	req.Body = `{"a":1}`
	req.Headers = map[string]string{"Content-Type": "application/json"}
	req.BrowserOrigin = "https://app.example.com"
	req.BrowserEnforceCORS = true

	executeOK(t, req)
	if optionsCount.Load() != 2 {
		t.Fatalf("expected one preflight per hop, got %d OPTIONS", optionsCount.Load())
	}
	if gotMethod != http.MethodPost || gotBody != `{"a":1}` {
		t.Fatalf("307 must replay method and body, got %s %q", gotMethod, gotBody)
	}
}

// TestPoolExecuteAppliesBrowserEmulation proves the pooled send path shares the
// same browser integration as Execute.
