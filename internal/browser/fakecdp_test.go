package browser

import (
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// fakeCDP is a minimal Chrome DevTools Protocol endpoint: the /json discovery
// routes plus a page WebSocket that answers commands from configurable tables.
type fakeCDP struct {
	mu      sync.Mutex
	results map[string]any              // method -> result payload
	fails   map[string]string           // method -> CDP error message
	events  map[string][]map[string]any // method -> events sent before the reply
	calls   []fakeCall
	conns   []*websocket.Conn
	writeMu sync.Mutex
	server  *http.Server
	addr    string
}

type fakeCall struct {
	Method string
	Params map[string]any
}

var fakePNG = []byte("\x89PNG\r\n\x1a\nfake-image")

func newFakeCDP() *fakeCDP {
	return &fakeCDP{results: map[string]any{}, fails: map[string]string{}, events: map[string][]map[string]any{}}
}

// startFakeCDP serves the fake on a fresh local port and stops it with the test.
func startFakeCDP(t *testing.T) *fakeCDP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeCDP()
	fake.serve(ln)
	t.Cleanup(fake.close)
	return fake
}

func (f *fakeCDP) serve(ln net.Listener) {
	f.addr = ln.Addr().String()
	f.server = &http.Server{Handler: f.handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = f.server.Serve(ln) }()
}

func (f *fakeCDP) close() {
	f.mu.Lock()
	conns := append([]*websocket.Conn(nil), f.conns...)
	f.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
	_ = f.server.Close()
}

func (f *fakeCDP) port() int {
	_, port, _ := net.SplitHostPort(f.addr)
	n, _ := strconv.Atoi(port)
	return n
}

func (f *fakeCDP) wsURL() string { return "ws://" + f.addr + "/devtools/page/page-1" }

func (f *fakeCDP) set(method string, result any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.results[method] = result
}

func (f *fakeCDP) fail(method, message string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fails[method] = message
}

func (f *fakeCDP) callsOf(method string) []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeCall
	for _, call := range f.calls {
		if call.Method == method {
			out = append(out, call)
		}
	}
	return out
}

func (f *fakeCDP) lastCall(t *testing.T, method string) fakeCall {
	t.Helper()
	calls := f.callsOf(method)
	if len(calls) == 0 {
		t.Fatalf("%s was never called", method)
	}
	return calls[len(calls)-1]
}

// push sends a raw frame to every connected client (an event or garbage).
func (f *fakeCDP) push(t *testing.T, frame string) {
	t.Helper()
	f.mu.Lock()
	conns := append([]*websocket.Conn(nil), f.conns...)
	f.mu.Unlock()
	f.writeMu.Lock()
	defer f.writeMu.Unlock()
	for _, conn := range conns {
		if err := conn.WriteMessage(websocket.TextMessage, []byte(frame)); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *fakeCDP) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"Browser": "FakeChrome/1.0", "Protocol-Version": "1.3"})
	})
	mux.HandleFunc("/json", func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		_ = json.NewEncoder(w).Encode([]map[string]string{
			{"id": "worker", "type": "service_worker", "url": "chrome-extension://x", "webSocketDebuggerUrl": "ws://" + host + "/devtools/page/worker"},
			{"id": "page-1", "type": "page", "title": "Orders", "url": "https://app.test/", "webSocketDebuggerUrl": "ws://" + host + "/devtools/page/page-1", "faviconUrl": "https://app.test/f.ico"},
			{"id": "busy", "type": "page", "url": "https://busy.test/"},
		})
	})
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	mux.HandleFunc("/devtools/page/", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		f.mu.Lock()
		f.conns = append(f.conns, conn)
		f.mu.Unlock()
		f.readLoop(conn)
	})
	return mux
}

func (f *fakeCDP) readLoop(conn *websocket.Conn) {
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var msg struct {
			ID     int            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		f.mu.Lock()
		f.calls = append(f.calls, fakeCall{Method: msg.Method, Params: msg.Params})
		failure, failed := f.fails[msg.Method]
		result, configured := f.results[msg.Method]
		events := f.events[msg.Method]
		f.mu.Unlock()
		if !configured {
			result, events = defaultBehaviour(msg.Method, msg.Params, events)
		}
		f.writeMu.Lock()
		for _, event := range events {
			_ = conn.WriteJSON(event)
		}
		reply := map[string]any{"id": msg.ID, "result": result}
		if failed {
			reply = map[string]any{"id": msg.ID, "error": map[string]any{"code": -32000, "message": failure}}
		}
		_ = conn.WriteJSON(reply)
		f.writeMu.Unlock()
	}
}

// defaultBehaviour is what a real page does for the commands a page capture sends.
func defaultBehaviour(method string, params map[string]any, events []map[string]any) (any, []map[string]any) {
	switch method {
	case "Page.navigate":
		url, _ := params["url"].(string)
		return map[string]any{"frameId": "F1"}, append(events,
			map[string]any{"method": "Network.requestWillBeSent", "params": map[string]any{"requestId": "nav-1", "timestamp": 1.0, "request": map[string]any{"url": url, "method": "GET", "headers": map[string]any{"Accept": "text/html"}}}},
			map[string]any{"method": "Network.responseReceived", "params": map[string]any{"requestId": "nav-1", "response": map[string]any{"status": 200, "statusText": "OK", "mimeType": "text/html", "headers": map[string]any{"Content-Length": 42}}}},
			map[string]any{"method": "Network.loadingFinished", "params": map[string]any{"requestId": "nav-1", "timestamp": 1.25, "encodedDataLength": 42}},
		)
	case "Page.captureScreenshot":
		return map[string]any{"data": base64.StdEncoding.EncodeToString(fakePNG)}, events
	case "Runtime.evaluate":
		expression, _ := params["expression"].(string)
		if strings.Contains(expression, "__adomniaErrors") {
			return map[string]any{"result": map[string]any{"type": "string", "value": `{"title":"Orders","errors":["orders failed to render"]}`}}, events
		}
		return map[string]any{"result": map[string]any{"type": "undefined"}}, events
	}
	return map[string]any{}, events
}

// connectFake returns a BrowserDebug connected to a fresh fake page, with all
// package-level debugger state reset.
func connectFake(t *testing.T) (*BrowserDebug, *fakeCDP) {
	t.Helper()
	resetDebuggerGlobals()
	fake := startFakeCDP(t)
	b := NewBrowserDebug()
	// The fake plays the endpoint this session itself started: its port is the trusted one.
	b.debugPort = fake.port()
	if err := b.ConnectToTarget(fake.wsURL()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Disconnect() })
	return b, fake
}

func resetDebuggerGlobals() {
	consoleLogsMu.Lock()
	consoleLogs = nil
	consoleLogsMu.Unlock()
	debugBreakpointsMu.Lock()
	debugBreakpoints = nil
	debugBreakpointsMu.Unlock()
	pausedStateMu.Lock()
	pausedState = PausedState{}
	pausedStateMu.Unlock()
	clearDebuggerSources()
	domRootNodeIDMu.Lock()
	domRootNodeID = 0
	domRootNodeIDMu.Unlock()
	domBreakpointsMu.Lock()
	domBreakpoints = nil
	domBreakpointsMu.Unlock()
}

// eventually polls cond for up to two seconds.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
