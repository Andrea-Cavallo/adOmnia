package nettools

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestParsePorts(t *testing.T) {
	cases := []struct {
		spec    string
		want    []int
		wantErr string
	}{
		{"", commonPorts, ""},
		{" Common ", commonPorts, ""},
		{"80, 443", []int{80, 443}, ""},
		{"8000-8003,22,", []int{8000, 8001, 8002, 8003, 22}, ""},
		{"x-10", nil, "invalid port range"},
		{"10-y", nil, "invalid port range"},
		{"20-10", nil, "invalid port range"},
		{"0-10", nil, "invalid port range"},
		{"1-2000", nil, "port range too large"},
		{"http", nil, "invalid port"},
		{"70000", nil, "port out of range"},
		{" , ", nil, "no valid ports"},
	}
	for _, tc := range cases {
		t.Run(tc.spec, func(t *testing.T) {
			got, err := parsePorts(tc.spec)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}

func closedLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestPortScanFindsOpenAndClosedPorts(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	open := ln.Addr().(*net.TCPAddr).Port
	closed := closedLocalPort(t)

	rec := postJSON(t, portScanHandler, map[string]any{
		"host":       "127.0.0.1",
		"ports":      fmt.Sprintf("%d,%d", open, closed),
		"timeout_ms": 50, // below the minimum: replaced by the default
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	body := decodeBody[struct {
		Results []struct {
			Port int  `json:"port"`
			Open bool `json:"open"`
		} `json:"results"`
		WarnInternal bool `json:"warn_internal"`
	}](t, rec)
	if !body.WarnInternal {
		t.Error("a loopback target must be flagged internal")
	}
	if len(body.Results) != 2 || body.Results[0].Port != open || !body.Results[0].Open || body.Results[1].Port != closed || body.Results[1].Open {
		t.Fatalf("results = %+v", body.Results)
	}

	// Service names come from the well-known table; a public-looking host name is not flagged.
	rec = postJSON(t, portScanHandler, map[string]any{"host": "localhost", "ports": strconv.Itoa(closed), "timeout_ms": 99999})
	if strings.Contains(rec.Body.String(), "warn_internal") {
		t.Errorf("host names are not classified as internal: %s", rec.Body)
	}
}

func TestPortScanRejectsBadRequests(t *testing.T) {
	cases := []struct {
		name string
		body any
		want string
	}{
		{"bad json", "{", "invalid json"},
		{"no host", map[string]any{"ports": "80"}, "host required"},
		{"bad ports", map[string]any{"host": "127.0.0.1", "ports": "abc"}, "invalid port"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postJSON(t, portScanHandler, tc.body)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
		})
	}
	rec := httptest.NewRecorder()
	portScanHandler(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d", rec.Code)
	}
	if wellKnownServices[5432] != "PostgreSQL" {
		t.Fatal("service table changed unexpectedly")
	}
}

type corsResult struct {
	Preflight *struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
	} `json:"preflight"`
	Actual *struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
	} `json:"actual"`
	Allowed bool     `json:"allowed"`
	Issues  []string `json:"issues"`
}

func corsServer(t *testing.T, preflight, actual map[string]string, preflightStatus int) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers, status := actual, http.StatusOK
		if r.Method == http.MethodOptions {
			headers, status = preflight, preflightStatus
		}
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestCORSTesterEvaluatesPolicies(t *testing.T) {
	const origin = "https://app.example.test"
	cases := []struct {
		name            string
		method          string
		preflight       map[string]string
		preflightStatus int
		actual          map[string]string
		allowed         bool
		issues          []string
	}{
		{
			name:            "fully allowed",
			method:          "post",
			preflight:       map[string]string{"Access-Control-Allow-Origin": origin, "Access-Control-Allow-Methods": "GET, POST", "Access-Control-Allow-Headers": "Content-Type, X-Id", "Access-Control-Max-Age": "600", "Vary": "Origin"},
			preflightStatus: http.StatusNoContent,
			actual:          map[string]string{"Access-Control-Allow-Origin": "*", "Access-Control-Expose-Headers": "X-Id"},
			allowed:         true,
		},
		{
			name:            "nothing allowed",
			preflight:       map[string]string{},
			preflightStatus: http.StatusOK,
			actual:          map[string]string{},
			issues:          []string{"No Access-Control-Allow-Origin header in preflight", "No Access-Control-Allow-Origin header in actual"},
		},
		{
			name:            "wrong origin, method and header",
			method:          "DELETE",
			preflight:       map[string]string{"Access-Control-Allow-Origin": "https://other.test", "Access-Control-Allow-Methods": "GET", "Access-Control-Allow-Headers": "X-Other"},
			preflightStatus: http.StatusNoContent,
			actual:          map[string]string{"Access-Control-Allow-Origin": "https://other.test"},
			issues:          []string{"Origin not allowed: got 'https://other.test'", "Method not allowed: 'DELETE' not in 'GET'", "Header 'content-type' not in", "Origin not allowed in actual response"},
		},
		{
			name:            "wildcard headers and methods",
			preflight:       map[string]string{"Access-Control-Allow-Origin": "*", "Access-Control-Allow-Methods": "*", "Access-Control-Allow-Headers": "*"},
			preflightStatus: http.StatusNoContent,
			actual:          map[string]string{"Access-Control-Allow-Origin": origin, "Access-Control-Allow-Credentials": "true"},
			allowed:         true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			url := corsServer(t, tc.preflight, tc.actual, tc.preflightStatus)
			rec := postJSON(t, corsTestHandler, map[string]string{"url": url, "origin": origin, "method": tc.method})
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			body := decodeBody[corsResult](t, rec)
			if body.Allowed != tc.allowed {
				t.Fatalf("allowed = %v, issues %v", body.Allowed, body.Issues)
			}
			if len(body.Issues) != len(tc.issues) {
				t.Fatalf("issues = %v, want %v", body.Issues, tc.issues)
			}
			for i, want := range tc.issues {
				if !strings.Contains(body.Issues[i], want) {
					t.Errorf("issue %d = %q, want %q", i, body.Issues[i], want)
				}
			}
			if body.Preflight == nil || body.Actual == nil || body.Preflight.Status != tc.preflightStatus {
				t.Fatalf("preflight/actual = %+v / %+v", body.Preflight, body.Actual)
			}
			for k, v := range tc.preflight {
				if body.Preflight.Headers[k] != v {
					t.Errorf("preflight header %s = %q, want %q", k, body.Preflight.Headers[k], v)
				}
			}
		})
	}
}

func TestCORSTesterReportsUnreachableAndBadInput(t *testing.T) {
	url := fmt.Sprintf("http://127.0.0.1:%d/", closedLocalPort(t))
	rec := postJSON(t, corsTestHandler, map[string]string{"url": url, "origin": "https://a.test"})
	body := decodeBody[corsResult](t, rec)
	if body.Allowed || len(body.Issues) != 2 || !strings.HasPrefix(body.Issues[0], "Preflight request failed") || !strings.HasPrefix(body.Issues[1], "Actual request failed") {
		t.Fatalf("body = %+v", body)
	}

	cases := []struct {
		name string
		body any
		want string
	}{
		{"bad json", "{", "invalid json"},
		{"no url", map[string]string{"origin": "x"}, "url required"},
		{"no origin", map[string]string{"url": "http://a"}, "origin required"},
		{"bad url", map[string]string{"url": "http://[::1", "origin": "x"}, "invalid url"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postJSON(t, corsTestHandler, tc.body)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
		})
	}
	rec = httptest.NewRecorder()
	corsTestHandler(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d", rec.Code)
	}
}

func TestParseNetstatLinux(t *testing.T) {
	out := `Active Internet connections (only servers)
Proto Recv-Q Send-Q Local Address           Foreign Address         State       PID/Program name
tcp        0      0 0.0.0.0:22              0.0.0.0:*               LISTEN      812/sshd
tcp6       0      0 :::5432                 :::*                    LISTEN      -
tcp        0      0 127.0.0.1:41000         127.0.0.1:5432          ESTABLISHED 999/api
udp        0      0 0.0.0.0:68              0.0.0.0:*                           1/init
`
	entries := parseNetstatLinux(out)
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	if e := entries[0]; e.Port != 22 || e.PID != 812 || e.Process != "sshd" || e.Address != "0.0.0.0" {
		t.Errorf("sshd entry = %+v", e)
	}
	if e := entries[1]; e.Port != 5432 || e.PID != 0 || e.Process != "" || e.Address != "::" {
		t.Errorf("postgres entry = %+v", e)
	}
}

func TestSplitHostPortWithoutColon(t *testing.T) {
	if host, port := splitHostPort("nohost"); host != "nohost" || port != 0 {
		t.Fatalf("got %q %d", host, port)
	}
}

func TestListeningPortsHandlerSeesOwnListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	mux := http.NewServeMux()
	RegisterHandlers(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ports/listening", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	body := decodeBody[listeningPortsResponse](t, rec)
	if body.OS == "" || body.Source == "" {
		t.Fatalf("body = %+v", body)
	}
	found := false
	for i, entry := range body.Entries {
		if i > 0 && body.Entries[i-1].Port > entry.Port {
			t.Fatalf("entries are not sorted by port: %+v", body.Entries)
		}
		if entry.Port == port {
			found = true
		}
	}
	if !found {
		t.Fatalf("own listener %d not in %d entries", port, len(body.Entries))
	}
}
