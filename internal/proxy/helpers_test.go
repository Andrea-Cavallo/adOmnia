package proxy

import (
	"bytes"
	"encoding/json/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// resetProxyState puts every package-level proxy global back to its default and
// restores it again when the test ends, so tests do not leak rules, traffic or
// a running interceptor into each other.
func resetProxyState(t *testing.T) {
	t.Helper()
	reset := func() {
		interceptProxyMu.Lock()
		if interceptProxy != nil {
			_ = interceptProxy.Close() // test cleanup: the listener is discarded anyway
			interceptProxy = nil
		}
		interceptProxyPort = 0
		interceptProxyMu.Unlock()
		clearPendingBreakpoints()

		mapLocalRulesMu.Lock()
		mapLocalRules = nil
		mapLocalRulesMu.Unlock()
		mapRemoteRulesMu.Lock()
		mapRemoteRules = nil
		mapRemoteRulesMu.Unlock()
		proxyThrottleMu.Lock()
		proxyThrottle = throttleConfig{}
		proxyThrottleMu.Unlock()
		trafficMu.Lock()
		trafficLog = nil
		trafficSeq = 0
		trafficMu.Unlock()
		breakpointsMu.Lock()
		breakpoints = nil
		breakpointsMu.Unlock()
		proxySettingsMu.Lock()
		proxySettings = proxySettingsState{MaxTrafficEntries: 500, ReqBodyLimitKB: 32, RespBodyLimitKB: 64, MapLocalEnabled: true, MapRemoteEnabled: true}
		proxySettingsMu.Unlock()
		caMu.Lock()
		caCertPEM, caKeyPEM = nil, nil
		caMu.Unlock()
		hostCertCacheMu.Lock()
		hostCertCache = make(map[string]*cachedHostCert)
		hostCertCacheMu.Unlock()
		httpsEnableMu.Lock()
		httpsEnabled = false
		httpsEnableMu.Unlock()
		upstreamProxyMu.Lock()
		upstreamProxyURL, noProxyHosts = nil, nil
		upstreamProxyMu.Unlock()
		proxyRulesMu.Lock()
		proxyRules = make([]ProxyRule, 0)
		proxyRulesMu.Unlock()
		InitRules()
		proxyRegexMu.Lock()
		proxyRegex = nil
		proxyRegexMu.Unlock()
		dataDirectory, persistRules = "", nil
	}
	reset()
	t.Cleanup(reset)
}

// call sends one request to the registered proxy control API and returns the recorder.
func call(t *testing.T, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload *bytes.Reader
	switch b := body.(type) {
	case nil:
		payload = bytes.NewReader(nil)
	case string:
		payload = bytes.NewReader([]byte(b))
	default:
		data, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		payload = bytes.NewReader(data)
	}
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, target, payload))
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not JSON (%d): %q", rec.Code, rec.Body.String())
	}
	return out
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close() // the port is handed to the proxy right after
	return port
}

func trafficSnapshot() []trafficEntry {
	trafficMu.RLock()
	defer trafficMu.RUnlock()
	return append([]trafficEntry(nil), trafficLog...)
}

func lastEntry(t *testing.T) trafficEntry {
	t.Helper()
	entries := trafficSnapshot()
	if len(entries) == 0 {
		t.Fatal("no traffic recorded")
	}
	return entries[len(entries)-1]
}

// waitLastEntry waits for the newest traffic entry to match: the HTTPS tunnel records an
// exchange after the client already has its answer, so a direct read can see the previous one.
func waitLastEntry(t *testing.T, match func(trafficEntry) bool) trafficEntry {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		entries := trafficSnapshot()
		if len(entries) > 0 && match(entries[len(entries)-1]) {
			return entries[len(entries)-1]
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected traffic entry not recorded; have %+v", entries)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func mustContain(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Fatalf("%q does not contain %q", got, want)
	}
}
