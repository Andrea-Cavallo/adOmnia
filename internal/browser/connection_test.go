package browser

import (
	jsonv1 "encoding/json"
	"net"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestConnectToTargetEnablesNetworkAndDisablesCache(t *testing.T) {
	b, fake := connectFake(t)
	if !b.IsConnected() {
		t.Fatal("must be connected")
	}
	if len(fake.callsOf("Network.enable")) == 0 {
		t.Fatal("Network.enable not sent")
	}
	if call := fake.lastCall(t, "Network.setCacheDisabled"); call.Params["cacheDisabled"] != true {
		t.Fatalf("cache params = %v", call.Params)
	}
	if err := b.ConnectToTarget(fake.wsURL()); err == nil || !strings.Contains(err.Error(), "already connected") {
		t.Fatalf("second connect err = %v", err)
	}
	if err := b.Connect(); err == nil || !strings.Contains(err.Error(), "already connected") {
		t.Fatalf("Connect while connected err = %v", err)
	}
	if status := b.GetDebugStatus(); !status.Connected || status.BrowserPID != 0 {
		t.Fatalf("status = %+v", status)
	}
	if err := b.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if b.IsConnected() {
		t.Fatal("must be disconnected")
	}
	if err := b.Disconnect(); err != nil {
		t.Fatalf("second disconnect must be a no-op: %v", err)
	}
}

func TestConnectToTargetErrors(t *testing.T) {
	b := NewBrowserDebug()
	if err := b.ConnectToTarget(""); err == nil || !strings.Contains(err.Error(), "webSocket URL is required") {
		t.Fatalf("empty url err = %v", err)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	_ = ln.Close()
	// The port is this session's own (nothing listens there): the dial itself must fail.
	_, port, _ := net.SplitHostPort(addr)
	b.debugPort, _ = strconv.Atoi(port)
	if err := b.ConnectToTarget("ws://" + addr + "/devtools/page/x"); err == nil || !strings.Contains(err.Error(), "failed to connect to target") {
		t.Fatalf("dial err = %v", err)
	}
}

func TestConnectDiscoversFirstPageTarget(t *testing.T) {
	resetDebuggerGlobals()
	fake := startFakeCDP(t)
	b := NewBrowserDebug()
	b.debugPort = fake.port()
	if err := b.Connect(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Disconnect() })
	if !b.IsConnected() || len(fake.callsOf("Network.enable")) == 0 {
		t.Fatal("Connect must open the page socket and enable Network")
	}
}

func TestConnectFailsWhenNetworkCannotBeEnabled(t *testing.T) {
	fake := startFakeCDP(t)
	fake.fail("Network.enable", "denied")
	b := NewBrowserDebug()
	b.debugPort = fake.port()
	err := b.Connect()
	if err == nil || !strings.Contains(err.Error(), "failed to enable Network domain") || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("err = %v", err)
	}
	if b.IsConnected() {
		t.Fatal("a failed Connect must leave the session disconnected")
	}

	// ConnectToTarget only warns: the session stays usable.
	b2 := NewBrowserDebug()
	b2.debugPort = fake.port()
	if err := b2.ConnectToTarget(fake.wsURL()); err != nil {
		t.Fatal(err)
	}
	defer b2.Disconnect()
	if !b2.IsConnected() {
		t.Fatal("ConnectToTarget must stay connected when Network.enable fails")
	}
}

func TestSendCommandReportsCDPAndTransportErrors(t *testing.T) {
	b, fake := connectFake(t)
	fake.fail("Page.reload", "page crashed")
	if err := b.sendCommand("Page.reload", nil); err == nil || err.Error() != "CDP error -32000: page crashed" {
		t.Fatalf("CDP error = %v", err)
	}

	idle := NewBrowserDebug()
	if _, err := idle.sendCommandWithResult("Page.enable", nil); err == nil || !strings.Contains(err.Error(), "no active CDP connection") {
		t.Fatalf("no connection err = %v", err)
	}
	if _, err := idle.sendCommandWithResult("x", map[string]any{"bad": func() {}}); err == nil || !strings.Contains(err.Error(), "marshal") {
		t.Fatalf("marshal err = %v", err)
	}

	// Closing the socket underneath the session makes the next write fail.
	b.mu.Lock()
	_ = b.conn.Close()
	b.mu.Unlock()
	if err := b.sendCommand("Page.enable", nil); err == nil || !strings.Contains(err.Error(), "failed to send CDP message") {
		t.Fatalf("write err = %v", err)
	}
	b.mu.Lock()
	b.conn = nil
	b.mu.Unlock()
	if err := b.Disconnect(); err != nil {
		t.Fatal(err)
	}
}

func TestReaderLoopRecordsNetworkTrafficFromEvents(t *testing.T) {
	b, fake := connectFake(t)
	var mu sync.Mutex
	var seen []NetworkObservation
	SetNetworkObserver(func(o NetworkObservation) {
		mu.Lock()
		seen = append(seen, o)
		mu.Unlock()
	})
	t.Cleanup(func() { SetNetworkObserver(nil) })

	fake.push(t, "not json")
	fake.push(t, `{"id": 999999, "result": {}}`) // reply to nobody: ignored
	fake.push(t, `{"method":"Network.requestWillBeSent","params":{"requestId":"r1","timestamp":10,"request":{"url":"https://api.test/orders","method":"POST","headers":{"X-Id":"7","X-Num":3}}}}`)
	fake.push(t, `{"method":"Network.requestWillBeSent","params":{"requestId":"r2","timestamp":11,"request":{"url":"https://cdn.test/app.js","method":"GET"}}}`)
	fake.push(t, `{"method":"Network.requestWillBeSent","params":{"requestId":"r3"}}`)
	fake.push(t, `{"method":"Network.responseReceived","params":{"requestId":"r1","response":{"status":201,"statusText":"Created","mimeType":"application/json","headers":{"Location":"/orders/1"}}}}`)
	fake.push(t, `{"method":"Network.responseReceived","params":{"requestId":"r2"}}`)
	fake.push(t, `{"method":"Network.loadingFinished","params":{"requestId":"r1","timestamp":10.5,"encodedDataLength":512}}`)
	fake.push(t, `{"method":"Network.loadingFailed","params":{"requestId":"r2","errorText":"net::ERR_ABORTED"}}`)
	fake.push(t, `{"method":"Runtime.consoleAPICalled","params":{"type":"warn","timestamp":5,"args":[{"value":"careful"}]}}`)
	fake.push(t, `{"method":"Debugger.scriptParsed","params":{"scriptId":"9","url":"https://cdn.test/app.js"}}`)
	fake.push(t, `{"method":"Unknown.event","params":{}}`)

	eventually(t, "the failed observation", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(seen) == 4
	})
	traffic := b.GetTraffic()
	if len(traffic) != 2 {
		t.Fatalf("traffic = %+v", traffic)
	}
	first := traffic[0]
	if first.ID != "r1" || first.Method != "POST" || first.Status != 201 || first.StatusText != "Created" ||
		first.MimeType != "application/json" || !first.Completed || first.Size != 512 || first.Duration != 0.5 ||
		first.RequestHeaders["X-Num"] != "3" || first.ResponseHeaders["Location"] != "/orders/1" {
		t.Fatalf("r1 = %+v", first)
	}
	if traffic[1].Completed || traffic[1].Status != 0 {
		t.Fatalf("r2 = %+v", traffic[1])
	}
	mu.Lock()
	kinds := []string{seen[0].Kind, seen[1].Kind, seen[2].Kind, seen[3].Kind}
	failed := seen[3]
	mu.Unlock()
	if !reflect.DeepEqual(kinds, []string{"started", "started", "responded", "failed"}) || failed.Error != "net::ERR_ABORTED" {
		t.Fatalf("observations = %v / %+v", kinds, failed)
	}
	eventually(t, "console and scripts", func() bool {
		return len(b.GetConsoleLogs()) == 1 && len(b.GetScripts()) == 1
	})

	if got := b.GetTrafficFiltered("CDN.test"); len(got) != 1 || got[0].ID != "r2" {
		t.Fatalf("url filter = %+v", got)
	}
	if got := b.GetTrafficFiltered("post"); len(got) != 1 || got[0].ID != "r1" {
		t.Fatalf("method filter = %+v", got)
	}
	b.ClearTraffic()
	if len(b.GetTraffic()) != 0 {
		t.Fatal("ClearTraffic must empty the list")
	}
}

func TestTrafficKeepsOnlyTheNewestEntries(t *testing.T) {
	b := NewBrowserDebug()
	for i := range maxTrafficEntries + 3 {
		b.handleEvent(cdpMessage{Method: "Network.requestWillBeSent", Params: map[string]any{
			"requestId": string(rune('a'+i%26)) + "-" + strings.Repeat("x", i%3),
			"request":   map[string]any{"url": "https://t.test/", "method": "GET"},
		}})
	}
	traffic := b.GetTraffic()
	if len(traffic) != maxTrafficEntries {
		t.Fatalf("len = %d", len(traffic))
	}
	// Mutating the copy must not change the session.
	traffic[0].URL = "changed"
	if b.GetTraffic()[0].URL == "changed" {
		t.Fatal("GetTraffic must return a copy")
	}
}

func TestRequestAndResponseBodies(t *testing.T) {
	b, fake := connectFake(t)
	fake.set("Network.getRequestPostData", map[string]any{"postData": `{"name":"a"}`})
	fake.set("Network.getResponseBody", map[string]any{"body": "hello", "base64Encoded": false})
	if body, err := b.GetRequestBody("r1"); err != nil || body != `{"name":"a"}` {
		t.Fatalf("request body = %q, %v", body, err)
	}
	if fake.lastCall(t, "Network.getRequestPostData").Params["requestId"] != "r1" {
		t.Fatal("requestId not forwarded")
	}
	if body, err := b.GetResponseBody("r1"); err != nil || body != "hello" {
		t.Fatalf("response body = %q, %v", body, err)
	}

	fake.set("Network.getRequestPostData", map[string]any{"postData": 5})
	fake.set("Network.getResponseBody", map[string]any{"body": true})
	if _, err := b.GetRequestBody("r1"); err == nil || !strings.Contains(err.Error(), "failed to parse request body") {
		t.Fatalf("request parse err = %v", err)
	}
	if _, err := b.GetResponseBody("r1"); err == nil || !strings.Contains(err.Error(), "failed to parse response body") {
		t.Fatalf("response parse err = %v", err)
	}
	fake.fail("Network.getRequestPostData", "no data")
	fake.fail("Network.getResponseBody", "no body")
	if _, err := b.GetRequestBody("r1"); err == nil || !strings.Contains(err.Error(), "no data") {
		t.Fatalf("request err = %v", err)
	}
	if _, err := b.GetResponseBody("r1"); err == nil || !strings.Contains(err.Error(), "no body") {
		t.Fatalf("response err = %v", err)
	}
}

func TestNetworkObserverIgnoresAnonymousRequests(t *testing.T) {
	called := 0
	SetNetworkObserver(func(NetworkObservation) { called++ })
	t.Cleanup(func() { SetNetworkObserver(nil) })
	b := NewBrowserDebug()
	b.notifyNetwork(NetworkObservation{Kind: "started"})
	b.notifyNetwork(NetworkObservation{Kind: "started", RequestID: "x"})
	SetNetworkObserver(nil)
	b.notifyNetwork(NetworkObservation{Kind: "started", RequestID: "y"})
	if called != 1 {
		t.Fatalf("observer called %d times", called)
	}
}

func TestHelpers(t *testing.T) {
	if got := extractHeaders(nil); len(got) != 0 {
		t.Fatalf("nil headers = %v", got)
	}
	if got := extractHeaders("nope"); len(got) != 0 {
		t.Fatalf("non-map headers = %v", got)
	}
	if got := extractHeaders(map[string]any{"a": "b", "n": 1.5, "t": true}); !reflect.DeepEqual(got, map[string]string{"a": "b", "n": "1.5", "t": "true"}) {
		t.Fatalf("headers = %v", got)
	}

	floats := []struct {
		in   any
		want float64
	}{
		{2.5, 2.5}, {3, 3}, {int64(4), 4}, {jsonv1.Number("6.5"), 6.5}, {"7", 0}, {nil, 0},
	}
	for _, tc := range floats {
		if got := toFloat64(tc.in); got != tc.want {
			t.Errorf("toFloat64(%#v) = %v", tc.in, got)
		}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port
	if got := findFreePort(busy); got == busy || got == 0 {
		t.Fatalf("findFreePort(%d) = %d", busy, got)
	}
	// A base beyond the valid range falls back to an OS-assigned port.
	if got := findFreePort(70000); got <= 0 || got >= 70000 {
		t.Fatalf("fallback port = %d", got)
	}
	if !isPortOpen(busy) {
		t.Fatal("a listening port must be reported open")
	}
}

func TestBuildBrowserCandidatesFollowsEnvironment(t *testing.T) {
	t.Setenv("LOCALAPPDATA", filepath.FromSlash("/local"))
	t.Setenv("ProgramFiles", filepath.FromSlash("/pf"))
	t.Setenv("ProgramFiles(x86)", filepath.FromSlash("/pf86"))
	edge := filepath.Join("Microsoft", "Edge", "Application", "msedge.exe")
	chrome := filepath.Join("Google", "Chrome", "Application", "chrome.exe")
	want := []string{
		filepath.Join(filepath.FromSlash("/pf86"), edge),
		filepath.Join(filepath.FromSlash("/pf"), edge),
		filepath.Join(filepath.FromSlash("/local"), edge),
		filepath.Join(filepath.FromSlash("/pf"), chrome),
		filepath.Join(filepath.FromSlash("/pf86"), chrome),
		filepath.Join(filepath.FromSlash("/local"), chrome),
	}
	if got := buildBrowserCandidates(); !reflect.DeepEqual(got, want) {
		t.Fatalf("candidates = %v", got)
	}
	withoutBrowser(t)
	if got := findBrowserExecutable(); got != "" {
		t.Fatalf("no browser expected, got %q", got)
	}
	t.Setenv("LOCALAPPDATA", "")
	t.Setenv("ProgramFiles", "")
	t.Setenv("ProgramFiles(x86)", "")
	if got := buildBrowserCandidates(); len(got) != 0 {
		t.Fatalf("no variables, candidates = %v", got)
	}
}
