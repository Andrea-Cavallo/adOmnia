package browserrules

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestCORSSafelistedHeaderValueRules(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		header string
		value  string
		unsafe bool
	}{
		{"plain accept", "Accept", "application/json", false},
		{"accept with quote", "Accept", `text/html; q="0.9"`, true},
		{"accept with at sign", "Accept", "application/vnd.api@v2", true},
		{"accept over 128 bytes", "Accept", strings.Repeat("a", 129), true},
		{"accept at 128 bytes", "Accept", strings.Repeat("a", 128), false},
		{"content-language tag", "Content-Language", "en-US, ru", false},
		{"content-language underscore", "Content-Language", "en_US", true},
		{"accept-language weights", "Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8", false},
		{"accept-language slash", "Accept-Language", "en/US", true},
		{"text/plain with charset", "Content-Type", "text/plain; charset=utf-8", false},
		{"form with quoted parameter", "Content-Type", `multipart/form-data; boundary="x"`, true},
		{"json content type", "Content-Type", "application/json", true},
		{"malformed content type", "Content-Type", "text plain", true},
		{"range open end", "Range", "bytes=100-", false},
		{"range closed", "Range", "bytes=0-99", false},
		{"range suffix", "Range", "bytes=-500", true},
		{"range multiple", "Range", "bytes=0-1,5-6", true},
		{"range reversed", "Range", "bytes=9-1", true},
		{"range unit", "Range", "items=0-1", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			headers := http.Header{}
			headers.Set(tc.header, tc.value)
			got := FindCORSPreflightHeaders(headers)
			want := []string{}
			if tc.unsafe {
				want = []string{strings.ToLower(tc.header)}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("%s: %q -> unsafe names %v, want %v", tc.header, tc.value, got, want)
			}
		})
	}
}

func TestCORSSafelistedHeadersBecomeUnsafeOverCombinedLimit(t *testing.T) {
	t.Parallel()
	headers := http.Header{}
	for range 9 {
		headers.Add("Accept", strings.Repeat("a", 120))
	}
	headers.Set("Content-Language", "en")
	got := FindCORSPreflightHeaders(headers)
	if want := []string{"accept", "content-language"}; !slices.Equal(got, want) {
		t.Fatalf("unsafe names = %v, want %v", got, want)
	}
}

func TestNeedsCORSPreflight(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		method string
		header string
		value  string
		want   bool
	}{
		{"simple GET", http.MethodGet, "", "", false},
		{"simple form POST", http.MethodPost, "Content-Type", "text/plain; charset=utf-8", false},
		{"JSON POST", http.MethodPost, "Content-Type", "application/json", true},
		{"PUT method", http.MethodPut, "", "", true},
		{"authorization", http.MethodGet, "Authorization", "Bearer test", true},
		{"suffix range", http.MethodGet, "Range", "bytes=-500", true},
		{"simple range", http.MethodGet, "Range", "bytes=0-99", false},
		{"browser controlled", http.MethodGet, "Sec-Fetch-Mode", "cors", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := &http.Request{Method: tc.method, Header: make(http.Header)}
			if tc.header != "" {
				req.Header.Set(tc.header, tc.value)
			}
			if got := NeedsCORSPreflight(req); got != tc.want {
				t.Fatalf("NeedsCORSPreflight() = %v, want %v", got, tc.want)
			}
		})
	}
	if NeedsCORSPreflight(nil) {
		t.Fatal("nil request must not require preflight")
	}
}

func TestCORSPreflightWildcardAndTokenRules(t *testing.T) {
	t.Parallel()
	const origin = "https://app.example.com"
	cases := []struct {
		name           string
		method         string
		allowMethods   string
		allowHeaders   string
		requestHeaders []string
		credentials    bool
		wantBlock      bool
	}{
		{"wildcard does not cover authorization", http.MethodGet, "", "*", []string{"authorization"}, false, true},
		{"explicit authorization is allowed", http.MethodGet, "", "authorization", []string{"authorization"}, true, false},
		{"wildcard covers custom header without credentials", http.MethodGet, "", "*", []string{"x-custom"}, false, false},
		{"wildcard ignored for custom header with credentials", http.MethodGet, "", "*", []string{"x-custom"}, true, true},
		{"explicit custom header allowed with credentials", http.MethodGet, "", "x-custom, content-type", []string{"x-custom"}, true, false},
		{"wildcard allows method without credentials", http.MethodPut, "*", "", nil, false, false},
		{"wildcard ignored for method with credentials", http.MethodPut, "*", "", nil, true, true},
		{"unlisted method rejected", http.MethodDelete, "GET, POST", "", nil, false, true},
		{"listed method allowed", http.MethodPatch, "GET, PUT, PATCH, DELETE", "", nil, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			headers := http.Header{}
			headers.Set("Access-Control-Allow-Origin", origin)
			headers.Set("Access-Control-Allow-Methods", tc.allowMethods)
			headers.Set("Access-Control-Allow-Headers", tc.allowHeaders)
			if tc.credentials {
				headers.Set("Access-Control-Allow-Credentials", "true")
			}
			resp := &http.Response{StatusCode: http.StatusNoContent, Header: headers}
			ctx := Context{Origin: origin, WithCredentials: tc.credentials}
			msg := CheckCORSPreflight(resp, tc.method, tc.requestHeaders, ctx)
			if (msg != "") != tc.wantBlock {
				t.Fatalf("validation message = %q, wantBlock %v", msg, tc.wantBlock)
			}
		})
	}
}

func TestCheckCORSPreflightStatusAndOrigin(t *testing.T) {
	t.Parallel()
	const origin = "https://app.example.com"
	cases := []struct {
		name            string
		status          int
		origins         []string
		credentials     string
		withCredentials bool
		want            string
	}{
		{"redirect fails", http.StatusFound, []string{origin}, "", false, "preflight returned HTTP 302"},
		{"server error fails", http.StatusInternalServerError, []string{origin}, "", false, "preflight returned HTTP 500"},
		{"missing origin", http.StatusNoContent, nil, "", false, "missing Access-Control-Allow-Origin"},
		{"duplicate origin", http.StatusNoContent, []string{origin, origin}, "", false, "browsers require exactly one"},
		{"wrong origin", http.StatusNoContent, []string{"https://other.example.com"}, "", false, "response allows origin"},
		{"credentialed wildcard origin", http.StatusNoContent, []string{"*"}, "true", true, "credentials require the exact origin"},
		{"credentialed missing allowance", http.StatusNoContent, []string{origin}, "", true, "missing Access-Control-Allow-Credentials"},
		{"valid", http.StatusNoContent, []string{origin}, "true", true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			headers := http.Header{}
			for _, value := range tc.origins {
				headers.Add("Access-Control-Allow-Origin", value)
			}
			if tc.credentials != "" {
				headers.Set("Access-Control-Allow-Credentials", tc.credentials)
			}
			resp := &http.Response{StatusCode: tc.status, Header: headers}
			ctx := Context{Origin: origin, WithCredentials: tc.withCredentials}
			msg := CheckCORSPreflight(resp, http.MethodGet, nil, ctx)
			if tc.want == "" && msg != "" {
				t.Fatalf("unexpected blocking reason: %q", msg)
			}
			if tc.want != "" && !strings.Contains(msg, tc.want) {
				t.Fatalf("message = %q, want substring %q", msg, tc.want)
			}
		})
	}
}

func TestCheckCORSResponseRequiresCredentials(t *testing.T) {
	t.Parallel()
	const origin = "https://app.example.com"
	headers := http.Header{}
	headers.Set("Access-Control-Allow-Origin", origin)
	resp := &http.Response{StatusCode: http.StatusOK, Header: headers}
	ctx := Context{Origin: origin, WithCredentials: true}
	if msg := CheckCORSResponse(resp, ctx); !strings.Contains(msg, "missing Access-Control-Allow-Credentials") {
		t.Fatalf("message = %q", msg)
	}
	headers.Set("Access-Control-Allow-Credentials", "true")
	if msg := CheckCORSResponse(resp, ctx); msg != "" {
		t.Fatalf("unexpected blocking reason: %q", msg)
	}
}

func TestFindHiddenResponseHeaders(t *testing.T) {
	t.Parallel()
	headers := http.Header{}
	headers.Set("Access-Control-Allow-Origin", "https://app.example.com")
	headers.Set("Access-Control-Expose-Headers", "X-Total-Count")
	headers.Set("X-Total-Count", "42")
	headers.Set("ETag", `"v1"`)
	headers.Set("Content-Type", "application/json")
	headers.Set("Set-Cookie", "sid=value")
	ctx := Context{EnforceCORS: true, Origin: "https://app.example.com"}
	hidden := FindHiddenResponseHeaders(headers, ctx)
	for _, name := range []string{"Etag", "Set-Cookie", "Access-Control-Allow-Origin"} {
		if !slices.Contains(hidden, name) {
			t.Fatalf("%s must be hidden, got %v", name, hidden)
		}
	}
	for _, name := range []string{"X-Total-Count", "Content-Type"} {
		if slices.Contains(hidden, name) {
			t.Fatalf("%s must be readable, got %v", name, hidden)
		}
	}
}

func TestCORSExposeHeadersWildcardDependsOnCredentials(t *testing.T) {
	t.Parallel()
	headers := http.Header{}
	headers.Set("Access-Control-Expose-Headers", "*")
	headers.Set("X-Request-Id", "abc")
	headers.Set("Set-Cookie", "sid=value")
	ctx := Context{EnforceCORS: true, Origin: "https://app.example.com"}
	if got := FindHiddenResponseHeaders(headers, ctx); !slices.Equal(got, []string{"Set-Cookie"}) {
		t.Fatalf("wildcard without credentials hid %v", got)
	}
	ctx.WithCredentials = true
	if got := FindHiddenResponseHeaders(headers, ctx); !slices.Contains(got, "X-Request-Id") {
		t.Fatalf("credentialed wildcard must not expose X-Request-Id, got %v", got)
	}
	ctx.EnforceCORS = false
	if got := FindHiddenResponseHeaders(headers, ctx); got != nil {
		t.Fatalf("disabled CORS returned hidden headers %v", got)
	}
}
