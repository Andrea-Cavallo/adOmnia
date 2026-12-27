package ws

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	graphqlTransportWSProtocol = "graphql-transport-ws"
	graphqlLegacyWSProtocol    = "graphql-ws"
	graphqlSubscriptionID      = "1"
	// graphqlWriteTimeout bounds one protocol frame write; graphqlStopWriteTimeout
	// bounds the goodbye frames so a disconnect never hangs on a stuck socket.
	graphqlWriteTimeout     = 10 * time.Second
	graphqlStopWriteTimeout = time.Second
)

// graphqlAckTimeout bounds how long a GraphQL connection may stay
// unacknowledged before the socket is closed. It is a variable, not a
// constant, so tests can shrink it: a deliberate seam, documented here.
var graphqlAckTimeout = wsHandshakeTimeout

type graphqlWSFrame struct {
	ID      string          `json:"id,omitempty"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// graphqlHTTPRequest is the local input contract for subscription payload construction.
// The upstream model.HttpRequest is not imported: graphqlRequestBody maps adOmnia's
// connect-request fields to these values.
type graphqlHTTPRequest struct {
	Body                     string
	GraphQLConnectionPayload string
}

func graphqlSubscriptionPayloads(req graphqlHTTPRequest) (json.RawMessage, json.RawMessage, error) {
	body := strings.TrimSpace(req.Body)
	if body == "" {
		return nil, nil, fmt.Errorf("GraphQL query is empty")
	}
	var operation map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &operation); err != nil {
		return nil, nil, fmt.Errorf("GraphQL subscription payload is not valid JSON: %w", err)
	}
	var query string
	if raw, ok := operation["query"]; !ok || json.Unmarshal(raw, &query) != nil || strings.TrimSpace(query) == "" {
		return nil, nil, fmt.Errorf("GraphQL query is empty")
	}
	var init json.RawMessage
	if raw := strings.TrimSpace(req.GraphQLConnectionPayload); raw != "" {
		var params map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &params); err != nil || params == nil {
			return nil, nil, fmt.Errorf("GraphQL connection payload must be a JSON object")
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, []byte(raw)); err != nil {
			return nil, nil, fmt.Errorf("GraphQL connection payload must be a JSON object")
		}
		init = compact.Bytes()
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(body)); err != nil {
		return nil, nil, fmt.Errorf("GraphQL subscription payload is not valid JSON: %w", err)
	}
	return compact.Bytes(), init, nil
}

func graphqlSubprotocols(headers http.Header) []string {
	if strings.TrimSpace(headers.Get("Sec-WebSocket-Protocol")) != "" {
		return nil
	}
	return []string{graphqlTransportWSProtocol, graphqlLegacyWSProtocol}
}

func graphqlErrorText(payload json.RawMessage) string {
	raw := strings.TrimSpace(string(payload))
	if raw == "" || raw == "null" {
		return "no details"
	}
	var list []struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(payload, &list) == nil && len(list) > 0 {
		messages := make([]string, 0, len(list))
		for _, item := range list {
			if strings.TrimSpace(item.Message) != "" {
				messages = append(messages, strings.TrimSpace(item.Message))
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, "; ")
		}
	}
	var single struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(payload, &single) == nil && strings.TrimSpace(single.Message) != "" {
		return strings.TrimSpace(single.Message)
	}
	var text string
	if json.Unmarshal(payload, &text) == nil && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	return raw
}

// graphqlRequestBody maps the connect request's GraphQL fields onto the
// operation document graphqlSubscriptionPayloads expects: one JSON object
// with query, optional variables and optional operationName.
func graphqlRequestBody(req WSGraphQLRequest) (string, error) {
	operation := strings.TrimSpace(req.Operation)
	if operation == "" {
		return "", errors.New("graphql operation is required")
	}
	var doc struct {
		Query         string          `json:"query"`
		Variables     json.RawMessage `json:"variables,omitempty"`
		OperationName string          `json:"operationName,omitempty"`
	}
	doc.Query = operation
	if raw := strings.TrimSpace(req.Variables); raw != "" {
		var variables map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &variables); err != nil || variables == nil {
			return "", errors.New("graphql variables must be a JSON object")
		}
		doc.Variables = json.RawMessage(raw)
	}
	doc.OperationName = strings.TrimSpace(req.OperationName)
	body, err := json.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("graphql operation payload: %w", err)
	}
	return string(body), nil
}

// graphqlConnectPlan is the validated GraphQL subscription state of a connect
// request, built before dialing so a bad request never opens a socket.
type graphqlConnectPlan struct {
	subscribe    json.RawMessage
	init         json.RawMessage
	subprotocols []string
}

// planGraphQLConnect validates the request's GraphQL fields and returns the
// subscription plan, or nil when the request is a plain WebSocket connect.
// The caller's subprotocols win; otherwise the GraphQL defaults are offered
// unless the headers already carry an explicit Sec-WebSocket-Protocol.
func planGraphQLConnect(req *WSGraphQLRequest, headers http.Header, subprotocols []string) (*graphqlConnectPlan, error) {
	if req == nil {
		return nil, nil
	}
	body, err := graphqlRequestBody(*req)
	if err != nil {
		return nil, err
	}
	if graphqlOperationKind(body) != "subscription" {
		return nil, errors.New("graphql connect requires a subscription operation")
	}
	subscribe, init, err := graphqlSubscriptionPayloads(graphqlHTTPRequest{Body: body, GraphQLConnectionPayload: req.ConnectionPayload})
	if err != nil {
		return nil, err
	}
	if len(subprotocols) == 0 {
		subprotocols = graphqlSubprotocols(headers)
	}
	return &graphqlConnectPlan{subscribe: subscribe, init: init, subprotocols: subprotocols}, nil
}

// newClient binds the plan to a dialed connection. protocol is the subprotocol
// the server negotiated; legacy graphql-ws is detected from it.
func (p *graphqlConnectPlan) newClient(conn *websocket.Conn, writeMu *sync.Mutex, protocol string, emit func(WSEvent)) *graphqlWSClient {
	return &graphqlWSClient{
		conn:      conn,
		writeMu:   writeMu,
		legacy:    strings.EqualFold(strings.TrimSpace(protocol), graphqlLegacyWSProtocol),
		subscribe: p.subscribe,
		init:      p.init,
		emit:      emit,
	}
}

// graphqlWSResult tells the read pump how an inbound frame ended the subscription.
type graphqlWSResult struct {
	done    bool
	failed  bool
	message string
}

// graphqlWSClient runs the GraphQL-over-WebSocket protocol on one session:
// connection_init, then subscribe (graphql-transport-ws) or start (legacy
// graphql-ws) once the server acknowledges, until complete, error or stop.
// Adapted from the upstream graphqlWSClient; frames surface as adOmnia WSEvent.
type graphqlWSClient struct {
	conn      *websocket.Conn
	writeMu   *sync.Mutex // the session's write lock: protocol frames and raw sends never interleave
	legacy    bool
	subscribe json.RawMessage
	init      json.RawMessage
	emit      func(WSEvent)

	mu         sync.Mutex
	acked      bool
	finished   bool
	timedOut   bool
	ackTimeout time.Duration
	ackTimer   *time.Timer
}

func (c *graphqlWSClient) protocolName() string {
	if c.legacy {
		return graphqlLegacyWSProtocol
	}
	return graphqlTransportWSProtocol
}

// start sends connection_init and arms the ack timer: a server that never
// acknowledges gets the socket closed so the read pump can report the timeout.
func (c *graphqlWSClient) start(ackTimeout time.Duration) error {
	payload := c.init
	if payload == nil && c.legacy {
		// Legacy servers expect an object payload even when there is nothing to send.
		payload = json.RawMessage(`{}`)
	}
	if err := c.write(graphqlWSFrame{Type: "connection_init", Payload: payload}, graphqlWriteTimeout); err != nil {
		return err
	}
	c.mu.Lock()
	c.ackTimeout = ackTimeout
	if ackTimeout > 0 {
		c.ackTimer = time.AfterFunc(ackTimeout, func() {
			c.mu.Lock()
			if c.acked || c.finished {
				c.mu.Unlock()
				return
			}
			c.timedOut = true
			c.mu.Unlock()
			_ = c.conn.Close() // unblock the read pump, which reports the timeout
		})
	}
	c.mu.Unlock()
	return nil
}

func (c *graphqlWSClient) ackTimedOut() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.timedOut
}

func (c *graphqlWSClient) isFinished() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.finished
}

// close marks the client finished and disarms the ack timer. The read pump
// runs it on exit so the timer never outlives the session.
func (c *graphqlWSClient) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.finished = true
	if c.ackTimer != nil {
		c.ackTimer.Stop()
	}
}

// write sends one protocol frame and surfaces it as an outbound event. The
// write deadline is cleared afterwards: raw sends on the same session set
// none, and a stale deadline would fail them.
func (c *graphqlWSClient) write(frame graphqlWSFrame, timeout time.Duration) error {
	data, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	err = c.conn.SetWriteDeadline(time.Now().Add(timeout))
	if err == nil {
		err = c.conn.WriteMessage(websocket.TextMessage, data)
	}
	_ = c.conn.SetWriteDeadline(time.Time{})
	c.writeMu.Unlock()
	if err != nil {
		return err
	}
	c.emit(WSEvent{Type: "message", Direction: "outbound", Content: string(data), Timestamp: time.Now().UnixMilli()})
	return nil
}

// receive handles one inbound text frame: it surfaces the frame, answers
// protocol pings, starts the subscription on the ack and reports termination.
func (c *graphqlWSClient) receive(data []byte) graphqlWSResult {
	if c.isFinished() {
		// The session is being torn down: never answer a late frame (writing
		// subscribe after stop) on a closing connection.
		return graphqlWSResult{}
	}
	var frame graphqlWSFrame
	if err := json.Unmarshal(data, &frame); err != nil || frame.Type == "" {
		c.emit(WSEvent{Type: "message", Direction: "inbound", Content: string(data), Timestamp: time.Now().UnixMilli()})
		c.emit(WSEvent{Type: "message", Direction: "system", Content: "ignored a message that is not a " + c.protocolName() + " frame", Timestamp: time.Now().UnixMilli()})
		return graphqlWSResult{}
	}
	c.emit(WSEvent{Type: "message", Direction: "inbound", Content: string(data), Timestamp: time.Now().UnixMilli()})

	switch frame.Type {
	case "connection_ack":
		c.mu.Lock()
		already := c.acked
		c.acked = true
		if c.ackTimer != nil {
			c.ackTimer.Stop()
		}
		c.mu.Unlock()
		if already {
			return graphqlWSResult{}
		}
		start := "subscribe"
		if c.legacy {
			start = "start"
		}
		if err := c.write(graphqlWSFrame{ID: graphqlSubscriptionID, Type: start, Payload: c.subscribe}, graphqlWriteTimeout); err != nil {
			return c.fail("could not start the subscription: " + err.Error())
		}
	case "ping":
		if !c.legacy {
			_ = c.write(graphqlWSFrame{Type: "pong"}, graphqlWriteTimeout) // best-effort keepalive answer
		}
	case "connection_error":
		return c.fail("server rejected the connection: " + graphqlErrorText(frame.Payload))
	case "error":
		if frame.ID == "" || frame.ID == graphqlSubscriptionID {
			return c.finish("subscription failed: "+graphqlErrorText(frame.Payload), true)
		}
	case "complete":
		if frame.ID == "" || frame.ID == graphqlSubscriptionID {
			return c.finish("subscription completed by the server", false)
		}
	}
	return graphqlWSResult{}
}

// fail marks the client finished without any protocol goodbye and reports the
// failure: the socket is already unusable or the server refused the connection,
// so stop must not write more frames on it.
func (c *graphqlWSClient) fail(message string) graphqlWSResult {
	c.mu.Lock()
	c.finished = true
	c.mu.Unlock()
	return graphqlWSResult{done: true, failed: true, message: message}
}

// finish marks the subscription over; legacy graphql-ws also says goodbye at
// the protocol layer because it has no complete frame of its own.
func (c *graphqlWSClient) finish(message string, failed bool) graphqlWSResult {
	c.mu.Lock()
	c.finished = true
	c.mu.Unlock()
	if c.legacy {
		_ = c.write(graphqlWSFrame{Type: "connection_terminate"}, graphqlStopWriteTimeout)
	}
	return graphqlWSResult{done: true, failed: failed, message: message}
}

// stop ends an active subscription at the protocol layer before the session
// closes the socket. Best-effort: the connection may already be broken.
func (c *graphqlWSClient) stop() {
	c.mu.Lock()
	active := c.acked && !c.finished
	c.finished = true
	if c.ackTimer != nil {
		c.ackTimer.Stop()
	}
	c.mu.Unlock()
	if !active {
		return
	}
	if c.legacy {
		_ = c.write(graphqlWSFrame{ID: graphqlSubscriptionID, Type: "stop"}, graphqlStopWriteTimeout)
		_ = c.write(graphqlWSFrame{Type: "connection_terminate"}, graphqlStopWriteTimeout)
		return
	}
	_ = c.write(graphqlWSFrame{ID: graphqlSubscriptionID, Type: "complete"}, graphqlStopWriteTimeout)
}
