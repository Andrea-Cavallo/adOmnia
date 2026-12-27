package ws

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// ── Helpers ──────────────────────────────────────────────────────────────────

type gqlTestFrame struct {
	ID      string          `json:"id,omitempty"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

func readGQLFrame(t *testing.T, conn *websocket.Conn) gqlTestFrame {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var frame gqlTestFrame
	if err := conn.ReadJSON(&frame); err != nil {
		t.Errorf("read frame: %v", err)
	}
	return frame
}

// gqlTestServer is a local gorilla WebSocket server running one scripted
// GraphQL-WS connection. offer reports the client's Sec-WebSocket-Protocol
// header, protocol the subprotocol the server negotiated.
type gqlTestServer struct {
	server   *httptest.Server
	url      string
	offer    chan string
	protocol chan string
}

func newGQLTestServer(t *testing.T, subprotocols []string, script func(t *testing.T, conn *websocket.Conn)) *gqlTestServer {
	t.Helper()
	ts := &gqlTestServer{offer: make(chan string, 1), protocol: make(chan string, 1)}
	upgrader := websocket.Upgrader{
		CheckOrigin:  func(*http.Request) bool { return true },
		Subprotocols: subprotocols,
	}
	ts.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ts.offer <- r.Header.Get("Sec-WebSocket-Protocol")
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer conn.Close()
		ts.protocol <- conn.Subprotocol()
		script(t, conn)
	}))
	t.Cleanup(ts.server.Close)
	ts.url = "ws" + strings.TrimPrefix(ts.server.URL, "http")
	return ts
}

// collectEvents drains the stream until the session ends, with a deadline.
func collectEvents(t *testing.T, events <-chan WSEvent) []WSEvent {
	t.Helper()
	var out []WSEvent
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return out
			}
			out = append(out, ev)
		case <-deadline:
			t.Fatal("stream did not close")
			return nil
		}
	}
}

func graphqlConnectBody(url, operation string) map[string]any {
	return map[string]any{
		"url":     url,
		"graphql": map[string]any{"operation": operation},
	}
}

// ── Tests ────────────────────────────────────────────────────────────────────

func TestGraphQLSubscriptionOverTransportWS(t *testing.T) {
	sidecar := newSidecar(t)
	trigger := make(chan struct{}) // holds the server until the stream is attached
	server := newGQLTestServer(t, []string{graphqlTransportWSProtocol}, func(t *testing.T, conn *websocket.Conn) {
		init := readGQLFrame(t, conn)
		if init.Type != "connection_init" || string(init.Payload) != `{"authToken":"abc"}` {
			t.Errorf("unexpected connection_init: %+v %s", init, init.Payload)
		}
		<-trigger
		_ = conn.WriteJSON(gqlTestFrame{Type: "connection_ack"})
		sub := readGQLFrame(t, conn)
		if sub.Type != "subscribe" || sub.ID != graphqlSubscriptionID {
			t.Errorf("unexpected subscribe frame: %+v", sub)
		}
		var payload struct {
			Query         string         `json:"query"`
			Variables     map[string]int `json:"variables"`
			OperationName string         `json:"operationName"`
		}
		if err := json.Unmarshal(sub.Payload, &payload); err != nil {
			t.Errorf("subscribe payload: %v", err)
			return
		}
		if !strings.HasPrefix(payload.Query, "subscription OnTick") || payload.Variables["n"] != 2 || payload.OperationName != "OnTick" {
			t.Errorf("unexpected subscribe payload: %s", sub.Payload)
		}
		_ = conn.WriteJSON(gqlTestFrame{Type: "ping"})
		if pong := readGQLFrame(t, conn); pong.Type != "pong" {
			t.Errorf("expected pong, got %+v", pong)
		}
		_ = conn.WriteJSON(gqlTestFrame{ID: "1", Type: "next", Payload: json.RawMessage(`{"data":{"tick":1}}`)})
		_ = conn.WriteJSON(gqlTestFrame{ID: "1", Type: "next", Payload: json.RawMessage(`{"data":{"tick":2}}`)})
		_ = conn.WriteJSON(gqlTestFrame{ID: "1", Type: "complete"})
		_, _, _ = conn.ReadMessage() // the client's close frame
	})

	code, out := connectWS(t, sidecar, map[string]any{
		"url":  server.url,
		"auth": map[string]any{"type": "bearer", "token": "secret"},
		"graphql": map[string]any{
			"operation":         "subscription OnTick($n: Int) { tick(n: $n) }",
			"variables":         `{"n":2}`,
			"operationName":     "OnTick",
			"connectionPayload": "{\n  \"authToken\": \"abc\"\n}",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("connect status = %d (%v)", code, out)
	}
	sessionID := sessionIDOf(t, out)

	if offer := <-server.offer; offer != "graphql-transport-ws, graphql-ws" {
		t.Fatalf("subprotocol offer = %q, want both defaults", offer)
	}
	if protocol := <-server.protocol; protocol != graphqlTransportWSProtocol {
		t.Fatalf("negotiated subprotocol = %q, want %q", protocol, graphqlTransportWSProtocol)
	}

	// connection_init goes out during connect, before a stream can attach: the
	// server asserts it above. Everything after the ack is observable here.
	events := openStream(t, sidecar, sessionID)
	close(trigger)

	expectEvent(t, events, func(ev WSEvent) bool {
		return ev.Direction == "inbound" && strings.Contains(ev.Content, `"connection_ack"`)
	})
	subscribe := expectEvent(t, events, func(ev WSEvent) bool {
		return ev.Direction == "outbound" && strings.Contains(ev.Content, `"subscribe"`)
	})
	if !strings.Contains(subscribe.Content, `"OnTick"`) {
		t.Fatalf("outbound subscribe = %q", subscribe.Content)
	}
	expectEvent(t, events, func(ev WSEvent) bool {
		return ev.Direction == "inbound" && strings.Contains(ev.Content, `"ping"`)
	})
	expectEvent(t, events, func(ev WSEvent) bool {
		return ev.Direction == "outbound" && strings.Contains(ev.Content, `"pong"`)
	})
	expectEvent(t, events, func(ev WSEvent) bool {
		return ev.Direction == "inbound" && strings.Contains(ev.Content, `"tick":1`)
	})
	expectEvent(t, events, func(ev WSEvent) bool {
		return ev.Direction == "inbound" && strings.Contains(ev.Content, `"tick":2`)
	})

	// A server-side complete ends the session with exactly one close event.
	var closes []WSEvent
	for _, ev := range collectEvents(t, events) {
		if ev.Type == "close" {
			closes = append(closes, ev)
		}
	}
	if len(closes) != 1 || closes[0].Content != "subscription completed by the server" {
		t.Fatalf("close events = %+v", closes)
	}
	waitSessionGone(t, sessionID)
}

func TestGraphQLSubscriptionOverLegacyWS(t *testing.T) {
	sidecar := newSidecar(t)
	trigger := make(chan struct{})
	terminated := make(chan gqlTestFrame, 1)
	server := newGQLTestServer(t, []string{graphqlLegacyWSProtocol}, func(t *testing.T, conn *websocket.Conn) {
		init := readGQLFrame(t, conn)
		if init.Type != "connection_init" || string(init.Payload) != `{}` {
			t.Errorf("unexpected legacy connection_init: %+v %s", init, init.Payload)
		}
		<-trigger
		_ = conn.WriteJSON(gqlTestFrame{Type: "connection_ack"})
		_ = conn.WriteJSON(gqlTestFrame{Type: "ka"})
		start := readGQLFrame(t, conn)
		if start.Type != "start" || start.ID != graphqlSubscriptionID || !strings.Contains(string(start.Payload), "OnTick") {
			t.Errorf("unexpected start frame: %+v", start)
		}
		_ = conn.WriteJSON(gqlTestFrame{ID: "1", Type: "data", Payload: json.RawMessage(`{"data":{"tick":1}}`)})
		_ = conn.WriteJSON(gqlTestFrame{ID: "1", Type: "error", Payload: json.RawMessage(`[{"message":"boom"}]`)})
		terminated <- readGQLFrame(t, conn)
	})

	code, out := connectWS(t, sidecar, map[string]any{
		"url": server.url,
		"graphql": map[string]any{
			"operation": "subscription OnTick($n: Int) { tick(n: $n) }",
			"variables": `{"n":2}`,
		},
	})
	if code != http.StatusOK {
		t.Fatalf("connect status = %d (%v)", code, out)
	}
	sessionID := sessionIDOf(t, out)

	if offer := <-server.offer; offer != "graphql-transport-ws, graphql-ws" {
		t.Fatalf("subprotocol offer = %q, want both defaults", offer)
	}
	if protocol := <-server.protocol; protocol != graphqlLegacyWSProtocol {
		t.Fatalf("negotiated subprotocol = %q, want legacy %q", protocol, graphqlLegacyWSProtocol)
	}

	events := openStream(t, sidecar, sessionID)
	close(trigger)

	// The client answers the ack with start before reading the ka frame, so
	// events across directions arrive in no guaranteed order: collect the
	// whole exchange and assert on the set.
	var sawKA, sawStart, sawData, sawTerminate, sawFailure, sawClose bool
	for _, ev := range collectEvents(t, events) {
		switch {
		case ev.Direction == "inbound" && strings.Contains(ev.Content, `"ka"`):
			sawKA = true
		case ev.Direction == "outbound" && strings.Contains(ev.Content, `"start"`):
			sawStart = true
		case ev.Direction == "inbound" && strings.Contains(ev.Content, `"tick":1`):
			sawData = true
		case ev.Direction == "outbound" && strings.Contains(ev.Content, `"connection_terminate"`):
			sawTerminate = true
		case ev.Type == "error" && ev.Content == "subscription failed: boom":
			sawFailure = true
		case ev.Type == "close":
			sawClose = true
		}
	}
	if !sawKA || !sawStart || !sawData || !sawTerminate || !sawFailure || !sawClose {
		t.Fatalf("exchange incomplete: ka=%v start=%v data=%v terminate=%v failure=%v close=%v",
			sawKA, sawStart, sawData, sawTerminate, sawFailure, sawClose)
	}
	select {
	case frame := <-terminated:
		if frame.Type != "connection_terminate" {
			t.Fatalf("expected connection_terminate, got %+v", frame)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server never received connection_terminate")
	}
	waitSessionGone(t, sessionID)
}

func TestGraphQLDisconnectSendsComplete(t *testing.T) {
	sidecar := newSidecar(t)
	trigger := make(chan struct{})
	completed := make(chan gqlTestFrame, 1)
	server := newGQLTestServer(t, []string{graphqlTransportWSProtocol}, func(t *testing.T, conn *websocket.Conn) {
		readGQLFrame(t, conn) // connection_init
		<-trigger
		_ = conn.WriteJSON(gqlTestFrame{Type: "connection_ack"})
		readGQLFrame(t, conn) // subscribe
		_ = conn.WriteJSON(gqlTestFrame{ID: "1", Type: "next", Payload: json.RawMessage(`{"data":{"tick":1}}`)})
		completed <- readGQLFrame(t, conn)
	})

	code, out := connectWS(t, sidecar, graphqlConnectBody(server.url, "subscription { tick }"))
	if code != http.StatusOK {
		t.Fatalf("connect status = %d (%v)", code, out)
	}
	sessionID := sessionIDOf(t, out)
	events := openStream(t, sidecar, sessionID)
	close(trigger)
	expectEvent(t, events, func(ev WSEvent) bool {
		return ev.Direction == "inbound" && strings.Contains(ev.Content, `"tick":1`)
	})

	if code, body := postJSON(t, sidecar.URL+"/ws/disconnect", map[string]any{"sessionId": sessionID}); code != http.StatusOK {
		t.Fatalf("disconnect status = %d (%s)", code, body)
	}
	select {
	case frame := <-completed:
		if frame.Type != "complete" || frame.ID != graphqlSubscriptionID {
			t.Fatalf("expected complete for the subscription, got %+v", frame)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server never received complete")
	}
	waitSessionGone(t, sessionID)
}

func TestGraphQLDisconnectLegacySendsStopAndTerminate(t *testing.T) {
	sidecar := newSidecar(t)
	trigger := make(chan struct{})
	goodbye := make(chan []gqlTestFrame, 1)
	server := newGQLTestServer(t, []string{graphqlLegacyWSProtocol}, func(t *testing.T, conn *websocket.Conn) {
		readGQLFrame(t, conn) // connection_init
		<-trigger
		_ = conn.WriteJSON(gqlTestFrame{Type: "connection_ack"})
		readGQLFrame(t, conn) // start
		_ = conn.WriteJSON(gqlTestFrame{ID: "1", Type: "data", Payload: json.RawMessage(`{"data":{"tick":1}}`)})
		goodbye <- []gqlTestFrame{readGQLFrame(t, conn), readGQLFrame(t, conn)}
	})

	code, out := connectWS(t, sidecar, graphqlConnectBody(server.url, "subscription { tick }"))
	if code != http.StatusOK {
		t.Fatalf("connect status = %d (%v)", code, out)
	}
	sessionID := sessionIDOf(t, out)
	events := openStream(t, sidecar, sessionID)
	close(trigger)
	expectEvent(t, events, func(ev WSEvent) bool {
		return ev.Direction == "inbound" && strings.Contains(ev.Content, `"tick":1`)
	})

	if code, body := postJSON(t, sidecar.URL+"/ws/disconnect", map[string]any{"sessionId": sessionID}); code != http.StatusOK {
		t.Fatalf("disconnect status = %d (%s)", code, body)
	}
	select {
	case frames := <-goodbye:
		if frames[0].Type != "stop" || frames[0].ID != graphqlSubscriptionID {
			t.Fatalf("expected stop for the subscription, got %+v", frames[0])
		}
		if frames[1].Type != "connection_terminate" {
			t.Fatalf("expected connection_terminate, got %+v", frames[1])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server never received the legacy goodbye")
	}
	waitSessionGone(t, sessionID)
}

func TestGraphQLLegacyCompleteSendsTerminate(t *testing.T) {
	sidecar := newSidecar(t)
	trigger := make(chan struct{})
	terminated := make(chan gqlTestFrame, 1)
	server := newGQLTestServer(t, []string{graphqlTransportWSProtocol, graphqlLegacyWSProtocol}, func(t *testing.T, conn *websocket.Conn) {
		readGQLFrame(t, conn) // connection_init
		<-trigger
		_ = conn.WriteJSON(gqlTestFrame{Type: "connection_ack"})
		start := readGQLFrame(t, conn)
		if start.Type != "start" {
			t.Errorf("expected legacy start, got %+v", start)
		}
		_ = conn.WriteJSON(gqlTestFrame{ID: "1", Type: "complete"})
		terminated <- readGQLFrame(t, conn)
	})

	// The explicit subprotocol list wins over the GraphQL defaults.
	body := graphqlConnectBody(server.url, "subscription { tick }")
	body["subprotocols"] = []string{graphqlLegacyWSProtocol}
	code, out := connectWS(t, sidecar, body)
	if code != http.StatusOK {
		t.Fatalf("connect status = %d (%v)", code, out)
	}
	sessionID := sessionIDOf(t, out)
	if offer := <-server.offer; offer != graphqlLegacyWSProtocol {
		t.Fatalf("subprotocol offer = %q, want only the explicit legacy protocol", offer)
	}
	if protocol := <-server.protocol; protocol != graphqlLegacyWSProtocol {
		t.Fatalf("negotiated subprotocol = %q", protocol)
	}

	events := openStream(t, sidecar, sessionID)
	close(trigger)
	closeEv := expectEvent(t, events, func(ev WSEvent) bool { return ev.Type == "close" })
	if closeEv.Content != "subscription completed by the server" {
		t.Fatalf("close event = %q", closeEv.Content)
	}
	select {
	case frame := <-terminated:
		if frame.Type != "connection_terminate" {
			t.Fatalf("expected connection_terminate, got %+v", frame)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server never received connection_terminate")
	}
	waitSessionGone(t, sessionID)
}

func TestGraphQLConnectValidatesRequest(t *testing.T) {
	sidecar := newSidecar(t)
	cases := []struct {
		name    string
		graphql map[string]any
		want    string
	}{
		{"missing operation", map[string]any{}, "graphql operation is required"},
		{"blank operation", map[string]any{"operation": "  "}, "graphql operation is required"},
		{"query operation", map[string]any{"operation": "query { viewer }"}, "graphql connect requires a subscription operation"},
		{"mutation operation", map[string]any{"operation": "mutation Save { save }"}, "graphql connect requires a subscription operation"},
		{"undetermined operation", map[string]any{"operation": "query A { a } query B { b }"}, "graphql connect requires a subscription operation"},
		{"variables not JSON", map[string]any{"operation": "subscription { tick }", "variables": "{bad"}, "graphql variables must be a JSON object"},
		{"variables not an object", map[string]any{"operation": "subscription { tick }", "variables": "[1]"}, "graphql variables must be a JSON object"},
		{"connection payload not an object", map[string]any{"operation": "subscription { tick }", "connectionPayload": `["token"]`}, "GraphQL connection payload must be a JSON object"},
		{"connection payload not JSON", map[string]any{"operation": "subscription { tick }", "connectionPayload": "{token}"}, "GraphQL connection payload must be a JSON object"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Validation runs before dialing: nothing listens on this URL.
			code, out := connectWS(t, sidecar, map[string]any{"url": "ws://127.0.0.1:1/graphql", "graphql": tc.graphql})
			if code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (%v)", code, out)
			}
			if out["error"] != tc.want {
				t.Fatalf("error = %v, want %q", out["error"], tc.want)
			}
		})
	}
}

func TestGraphQLConnectOperationNameSelectsSubscription(t *testing.T) {
	sidecar := newSidecar(t)
	trigger := make(chan struct{})
	server := newGQLTestServer(t, []string{graphqlTransportWSProtocol}, func(t *testing.T, conn *websocket.Conn) {
		readGQLFrame(t, conn) // connection_init
		<-trigger
		_ = conn.WriteJSON(gqlTestFrame{Type: "connection_ack"})
		sub := readGQLFrame(t, conn)
		var payload struct {
			Query         string `json:"query"`
			OperationName string `json:"operationName"`
		}
		if err := json.Unmarshal(sub.Payload, &payload); err != nil {
			t.Errorf("subscribe payload: %v", err)
			return
		}
		if payload.OperationName != "B" || !strings.Contains(payload.Query, "subscription B") {
			t.Errorf("unexpected subscribe payload: %s", sub.Payload)
		}
		_ = conn.WriteJSON(gqlTestFrame{ID: "1", Type: "complete"})
		_, _, _ = conn.ReadMessage()
	})

	code, out := connectWS(t, sidecar, map[string]any{
		"url": server.url,
		"graphql": map[string]any{
			"operation":     "query A { a } subscription B { b }",
			"operationName": "B",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("connect status = %d (%v)", code, out)
	}
	sessionID := sessionIDOf(t, out)
	events := openStream(t, sidecar, sessionID)
	close(trigger)

	expectEvent(t, events, func(ev WSEvent) bool {
		return ev.Direction == "outbound" && strings.Contains(ev.Content, `"subscribe"`)
	})
	closeEv := expectEvent(t, events, func(ev WSEvent) bool { return ev.Type == "close" })
	if closeEv.Content != "subscription completed by the server" {
		t.Fatalf("close event = %q", closeEv.Content)
	}
	waitSessionGone(t, sessionID)
}

func TestGraphQLConnectConnectionError(t *testing.T) {
	sidecar := newSidecar(t)
	trigger := make(chan struct{})
	server := newGQLTestServer(t, []string{graphqlTransportWSProtocol}, func(t *testing.T, conn *websocket.Conn) {
		readGQLFrame(t, conn) // connection_init
		<-trigger
		_ = conn.WriteJSON(gqlTestFrame{Type: "connection_error", Payload: json.RawMessage(`{"message":"denied"}`)})
		_, _, _ = conn.ReadMessage() // the client's close frame, no protocol goodbye
	})

	code, out := connectWS(t, sidecar, graphqlConnectBody(server.url, "subscription { tick }"))
	if code != http.StatusOK {
		t.Fatalf("connect status = %d (%v)", code, out)
	}
	sessionID := sessionIDOf(t, out)
	events := openStream(t, sidecar, sessionID)
	close(trigger)

	failure := expectEvent(t, events, func(ev WSEvent) bool { return ev.Type == "error" })
	if failure.Content != "server rejected the connection: denied" {
		t.Fatalf("error event = %q", failure.Content)
	}
	waitSessionGone(t, sessionID)
}

func TestGraphQLConnectAckTimeout(t *testing.T) {
	sidecar := newSidecar(t)
	previous := graphqlAckTimeout
	graphqlAckTimeout = 200 * time.Millisecond
	t.Cleanup(func() { graphqlAckTimeout = previous })

	server := newGQLTestServer(t, []string{graphqlTransportWSProtocol}, func(t *testing.T, conn *websocket.Conn) {
		readGQLFrame(t, conn) // connection_init, never acknowledged
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})

	code, out := connectWS(t, sidecar, graphqlConnectBody(server.url, "subscription { tick }"))
	if code != http.StatusOK {
		t.Fatalf("connect status = %d (%v)", code, out)
	}
	sessionID := sessionIDOf(t, out)
	events := openStream(t, sidecar, sessionID)

	failure := expectEvent(t, events, func(ev WSEvent) bool { return ev.Type == "error" })
	if !strings.Contains(failure.Content, "did not acknowledge the graphql connection within 200ms") {
		t.Fatalf("error event = %q", failure.Content)
	}
	waitSessionGone(t, sessionID)
}

func TestRawConnectDoesNotOfferGraphQLSubprotocols(t *testing.T) {
	sidecar := newSidecar(t)
	upgrader := websocket.Upgrader{
		CheckOrigin:  func(*http.Request) bool { return true },
		Subprotocols: []string{graphqlTransportWSProtocol, graphqlLegacyWSProtocol},
	}
	offer := make(chan string, 1)
	protocol := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offer <- r.Header.Get("Sec-WebSocket-Protocol")
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		protocol <- conn.Subprotocol()
		for {
			mt, data, err := conn.ReadMessage()
			if err != nil || conn.WriteMessage(mt, data) != nil {
				return
			}
		}
	}))
	t.Cleanup(server.Close)
	url := "ws" + strings.TrimPrefix(server.URL, "http")

	// No graphql field: the connect stays a raw WebSocket even when the server
	// offers GraphQL subprotocols.
	code, out := connectWS(t, sidecar, map[string]any{"url": url})
	if code != http.StatusOK {
		t.Fatalf("connect status = %d (%v)", code, out)
	}
	sessionID := sessionIDOf(t, out)
	if got := <-offer; got != "" {
		t.Fatalf("subprotocol offer = %q, want none", got)
	}
	if got := <-protocol; got != "" {
		t.Fatalf("negotiated subprotocol = %q, want none", got)
	}

	events := openStream(t, sidecar, sessionID)
	if code, body := postJSON(t, sidecar.URL+"/ws/send", map[string]any{"sessionId": sessionID, "content": "hello"}); code != http.StatusOK {
		t.Fatalf("send status = %d (%s)", code, body)
	}
	expectRoundTrip(t, events)
}
