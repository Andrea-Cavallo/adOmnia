package socketio

// Message is one Socket.IO event or system notice as shown in the session log.
type Message struct {
	ID        string   `json:"id"`
	Direction string   `json:"direction"` // "incoming" for server events, "system" for local notices
	EventName string   `json:"eventName"`
	Args      []string `json:"args"` // raw JSON, one entry per event argument
	Namespace string   `json:"namespace"`
	Timestamp int64    `json:"timestamp"` // Unix milliseconds
	IsSystem  bool     `json:"isSystem"`
	IsError   bool     `json:"isError"`
	Message   string   `json:"message,omitempty"` // text of a system notice
}

// OpenEvent reports a successful namespace connect, with the handshake that produced it.
type OpenEvent struct {
	SessionID       string              `json:"sessionId"`
	URL             string              `json:"url"`
	Namespace       string              `json:"namespace"`
	Timestamp       int64               `json:"timestamp"`
	RequestHeaders  []map[string]string `json:"requestHeaders,omitempty"`
	ResponseHeaders []map[string]string `json:"responseHeaders,omitempty"`
	StatusCode      int                 `json:"statusCode,omitempty"`
	StatusText      string              `json:"statusText,omitempty"`
}

// CloseEvent reports that the connection ended.
type CloseEvent struct {
	SessionID string `json:"sessionId"`
	Message   string `json:"message"`
	Timestamp int64  `json:"timestamp"`
}

// Handshake describes the HTTP exchange that opened, or refused, the connection.
type Handshake struct {
	URL             string              `json:"url"`
	Method          string              `json:"method"`
	StatusCode      int                 `json:"statusCode,omitempty"`
	StatusText      string              `json:"statusText,omitempty"`
	RequestHeaders  []map[string]string `json:"requestHeaders,omitempty"`
	ResponseHeaders []map[string]string `json:"responseHeaders,omitempty"`
}

// ErrorEvent reports a connection or protocol failure, with the handshake when one happened.
type ErrorEvent struct {
	SessionID string     `json:"sessionId"`
	Message   string     `json:"message"`
	Timestamp int64      `json:"timestamp"`
	Handshake *Handshake `json:"handshake,omitempty"`
}

// ReconnectEvent reports one reconnection attempt of a session.
type ReconnectEvent struct {
	SessionID   string `json:"sessionId"`
	Attempt     int    `json:"attempt"`
	MaxAttempts int    `json:"maxAttempts"`
	IntervalMs  int    `json:"intervalMs"`
	Timestamp   int64  `json:"timestamp"`
}

// EmitMessage is a request to emit an event; Args hold raw JSON, one string per argument.
type EmitMessage struct {
	EventName string   `json:"eventName"`
	Args      []string `json:"args"`
	Namespace string   `json:"namespace"`
	Ack       bool     `json:"ack"`
}

// AckEvent is a server answer to an emit that requested an acknowledgement.
type AckEvent struct {
	SessionID string   `json:"sessionId"`
	AckID     int      `json:"ackId"`
	EventName string   `json:"eventName"`
	Args      []string `json:"args"`
	Namespace string   `json:"namespace"`
	Timestamp int64    `json:"timestamp"`
}

// EmitResult is the outcome of an emit request.
type EmitResult struct {
	OK    bool   `json:"ok"`
	AckID int    `json:"ackId,omitempty"`
	Error string `json:"error,omitempty"`
}
