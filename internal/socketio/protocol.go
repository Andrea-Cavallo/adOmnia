package socketio

import (
	"bytes"
	"encoding/base64"
	jsonv1 "encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Engine.IO packet types, the first byte of every Engine.IO frame.
const (
	// EIOOpen is the server handshake packet carrying the session id and the ping timings.
	EIOOpen = byte('0')
	// EIOClose tells the peer the connection is being closed.
	EIOClose = byte('1')
	// EIOPing is a heartbeat request; the peer answers with EIOPong.
	EIOPing = byte('2')
	// EIOPong answers an EIOPing.
	EIOPong = byte('3')
	// EIOMessage carries a Socket.IO packet as its payload.
	EIOMessage = byte('4')
	// EIOUpgrade switches a v2 (Engine.IO 3) connection from polling to websocket.
	EIOUpgrade = byte('5')
)

// Socket.IO packet types, the first byte of a Socket.IO payload inside an EIOMessage frame.
const (
	// SIOConnect connects a namespace.
	SIOConnect = byte('0')
	// SIODisconnect disconnects a namespace.
	SIODisconnect = byte('1')
	// SIOEvent carries an event name and its arguments.
	SIOEvent = byte('2')
	// SIOAck answers an event that requested an acknowledgement.
	SIOAck = byte('3')
	// SIOConnectError reports a namespace connect failure.
	SIOConnectError = byte('4')
	// SIOBinaryEvent carries an event whose binary attachments follow as separate frames.
	SIOBinaryEvent = byte('5')
	// SIOBinaryAck carries an ack whose binary attachments follow as separate frames.
	SIOBinaryAck = byte('6')
)

// OpenData is the JSON payload of an Engine.IO OPEN packet.
type OpenData struct {
	SID          string `json:"sid"`
	PingInterval int    `json:"pingInterval"` // milliseconds
	PingTimeout  int    `json:"pingTimeout"`  // milliseconds
}

// ParseOpenData decodes the payload of an Engine.IO OPEN packet, the bytes after the EIOOpen
// type byte, both from a websocket frame and from a polling body.
func ParseOpenData(data []byte) (OpenData, error) {
	var open OpenData
	if err := jsonv1.Unmarshal(data, &open); err != nil {
		return OpenData{}, fmt.Errorf("decoding Engine.IO open packet: %w", err)
	}
	return open, nil
}

// ParseOpenPacket extracts the JSON payload of the first OPEN packet from an Engine.IO 3
// polling body, whose packets are length-prefixed as "<len>:<packet>". It returns "" when the
// body holds no well-formed OPEN packet.
func ParseOpenPacket(body string) string {
	for len(body) > 0 {
		colonIdx := strings.IndexByte(body, ':')
		if colonIdx < 0 {
			break
		}
		n := 0
		for _, c := range body[:colonIdx] {
			if c < '0' || c > '9' {
				return ""
			}
			n = n*10 + int(c-'0')
			if n > len(body) {
				return ""
			}
		}
		rest := body[colonIdx+1:]
		if n > len(rest) {
			break
		}
		packet := rest[:n]
		if len(packet) > 0 && packet[0] == EIOOpen {
			return packet[1:]
		}
		body = rest[n:]
	}
	return ""
}

// ParseNamespace splits a Socket.IO payload into its namespace and the remaining bytes. The
// namespace is "/" when the payload does not start with '/'; a namespace without a trailing
// comma consumes the whole payload and leaves no rest.
func ParseNamespace(data []byte) (string, []byte) {
	if len(data) == 0 || data[0] != '/' {
		return "/", data
	}
	for i, b := range data {
		if b == ',' {
			return string(data[:i]), data[i+1:]
		}
	}
	return string(data), nil
}

// ParseEvent decodes a Socket.IO EVENT payload (the bytes after the SIOEvent type byte and the
// namespace) into the event name and its arguments. A leading acknowledgement id is skipped.
// Args are raw JSON, one string per argument; a payload that is not a JSON array comes back as
// the event name with no args.
func ParseEvent(data []byte) (eventName string, args []string) {
	i := 0
	for i < len(data) && data[i] >= '0' && data[i] <= '9' {
		i++
	}
	data = data[i:]

	var arr []jsonv1.RawMessage
	if err := jsonv1.Unmarshal(data, &arr); err != nil || len(arr) == 0 {
		return string(data), nil
	}
	if err := jsonv1.Unmarshal(arr[0], &eventName); err != nil {
		eventName = string(arr[0])
	}
	args = make([]string, len(arr)-1)
	for idx, raw := range arr[1:] {
		args[idx] = string(raw)
	}
	return eventName, args
}

// ParseAck decodes a Socket.IO ACK payload (the bytes after the SIOAck type byte and the
// namespace) into the acknowledgement id and its arguments, raw JSON one string each.
func ParseAck(data []byte) (ackID int, args []string) {
	i := 0
	for i < len(data) && data[i] >= '0' && data[i] <= '9' {
		ackID = ackID*10 + int(data[i]-'0')
		i++
	}
	data = data[i:]

	var arr []jsonv1.RawMessage
	if err := jsonv1.Unmarshal(data, &arr); err != nil {
		return ackID, nil
	}
	args = make([]string, len(arr))
	for idx, raw := range arr {
		args[idx] = string(raw)
	}
	return ackID, args
}

// MaxBinaryAttachmentBytes caps the cumulative size of the binary attachments reassembled for
// one Socket.IO binary packet. Each single frame is already bounded by the websocket read
// limit; this cap bounds the total across frames so a server streaming unbounded attachments
// cannot exhaust the process memory.
const MaxBinaryAttachmentBytes = 32 << 20

// maxBinaryAttachments caps the attachment count a binary header may declare, so a hostile
// header cannot keep the reassembly alive with an unbounded number of empty frames.
const maxBinaryAttachments = 100

// BinaryPacket is a Socket.IO binary event or ack mid-reassembly: the text header carries the
// payload with {_placeholder:true,num:N} markers, then Expected binary frames follow as
// separate websocket binary messages.
type BinaryPacket struct {
	// Ack reports whether this is a binary ack (SIOBinaryAck) rather than a binary event.
	Ack bool
	// Namespace is the target namespace, "/" when the header names none.
	Namespace string
	// Rest is the payload after the namespace, still holding the placeholder markers and, for
	// acks, the leading acknowledgement id.
	Rest []byte
	// Expected is the attachment count declared in the header.
	Expected int

	attachments [][]byte
	size        int
}

// ParseBinaryHeader decodes a Socket.IO binary packet header (the bytes starting at the
// SIOBinaryEvent or SIOBinaryAck type byte) into a BinaryPacket ready to collect attachments.
// The second return value is false when the header is malformed or declares more attachments
// than maxBinaryAttachments.
func ParseBinaryHeader(data []byte) (*BinaryPacket, bool) {
	if len(data) < 2 {
		return nil, false
	}
	dash := bytes.IndexByte(data, '-')
	if dash < 2 {
		return nil, false
	}
	expected, err := strconv.Atoi(string(data[1:dash]))
	if err != nil || expected < 0 || expected > maxBinaryAttachments {
		return nil, false
	}
	ns, rest := ParseNamespace(data[dash+1:])
	return &BinaryPacket{Ack: data[0] == SIOBinaryAck, Namespace: ns, Rest: rest, Expected: expected}, true
}

// AddAttachment appends one received binary frame to the packet. It returns an error when the
// cumulative attachment size would exceed MaxBinaryAttachmentBytes.
func (p *BinaryPacket) AddAttachment(data []byte) error {
	return p.addAttachment(data, MaxBinaryAttachmentBytes)
}

func (p *BinaryPacket) addAttachment(data []byte, limit int) error {
	if limit <= 0 || limit > MaxBinaryAttachmentBytes {
		limit = MaxBinaryAttachmentBytes
	}
	if p.size > limit || len(data) > limit-p.size {
		return fmt.Errorf("binary attachments exceed the %d byte cap", limit)
	}
	p.attachments = append(p.attachments, append([]byte(nil), data...))
	p.size += len(data)
	return nil
}

// Complete reports whether every declared attachment has arrived.
func (p *BinaryPacket) Complete() bool {
	return len(p.attachments) >= p.Expected
}

// FillPlaceholders returns the payload with every {_placeholder:true,num:N} object replaced by
// its attachment, encoded as {"_binary": "<base64>", "size": N}, ready for ParseEvent or
// ParseAck. Leading acknowledgement id digits are preserved. It returns the payload unchanged
// when it is not valid JSON.
func (p *BinaryPacket) FillPlaceholders() []byte {
	rest := p.Rest
	digits := 0
	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	var payload any
	if err := jsonv1.Unmarshal(rest[digits:], &payload); err != nil {
		return rest
	}
	filled, err := jsonv1.Marshal(replacePlaceholders(payload, p.attachments))
	if err != nil {
		return rest
	}
	return append(append([]byte(nil), rest[:digits]...), filled...)
}

// replacePlaceholders walks a decoded payload and swaps placeholder objects for their
// attachments, recursively.
func replacePlaceholders(value any, attachments [][]byte) any {
	switch typed := value.(type) {
	case []any:
		for i, item := range typed {
			typed[i] = replacePlaceholders(item, attachments)
		}
		return typed
	case map[string]any:
		if placeholder, _ := typed["_placeholder"].(bool); placeholder {
			if num, ok := typed["num"].(float64); ok && int(num) >= 0 && int(num) < len(attachments) {
				attachment := attachments[int(num)]
				return map[string]any{"_binary": base64.StdEncoding.EncodeToString(attachment), "size": len(attachment)}
			}
		}
		for key, item := range typed {
			typed[key] = replacePlaceholders(item, attachments)
		}
		return typed
	default:
		return value
	}
}

// ParseConnectError extracts the message from a Socket.IO CONNECT_ERROR payload: the
// {"message": "..."} object servers send, a plain JSON string, or the raw payload.
func ParseConnectError(data []byte) string {
	if len(data) == 0 {
		return "unknown error"
	}
	var obj struct {
		Message string `json:"message"`
	}
	if err := jsonv1.Unmarshal(data, &obj); err == nil && obj.Message != "" {
		return obj.Message
	}
	var s string
	if err := jsonv1.Unmarshal(data, &s); err == nil {
		return s
	}
	return string(data)
}

// BuildConnectPacket encodes the Engine.IO frame that connects a namespace: "40" for the
// default namespace, "40<namespace>," for a named one.
func BuildConnectPacket(namespace string) string {
	if namespace == "/" {
		return string(EIOMessage) + string(SIOConnect)
	}
	return string(EIOMessage) + string(SIOConnect) + namespace + ","
}

// BuildEventPacket encodes an outgoing event as a full Engine.IO frame payload, ready to send
// as one websocket text message. Each arg that parses as JSON is embedded as-is, anything else
// travels as a JSON string. The acknowledgement id is embedded when msg.Ack is set. An empty
// namespace and event name default to "/" and "message".
func BuildEventPacket(msg EmitMessage, ackID int) (string, error) {
	namespace := msg.Namespace
	if namespace == "" {
		namespace = "/"
	}
	eventName := msg.EventName
	if eventName == "" {
		eventName = "message"
	}

	arr := make([]any, 0, 1+len(msg.Args))
	arr = append(arr, eventName)
	for _, a := range msg.Args {
		var v any
		if jsonv1.Unmarshal([]byte(a), &v) == nil {
			arr = append(arr, v)
		} else {
			arr = append(arr, a)
		}
	}
	argsJSON, err := jsonv1.Marshal(arr)
	if err != nil {
		return "", fmt.Errorf("encoding event args: %w", err)
	}

	ackStr := ""
	if msg.Ack {
		ackStr = strconv.Itoa(ackID)
	}
	packetType := string(EIOMessage) + string(SIOEvent)
	if namespace == "/" {
		return packetType + ackStr + string(argsJSON), nil
	}
	return packetType + namespace + "," + ackStr + string(argsJSON), nil
}

// cloneURL returns a copy of u so callers can mutate the result freely.
func cloneURL(u *url.URL) *url.URL {
	copy := *u
	return &copy
}

// BuildBaseURL normalizes a user-entered Socket.IO URL into an http(s) base URL: ws:// and
// wss:// become http:// and https://, a missing scheme defaults to http://. It rejects empty
// URLs, URLs without a host and bare numbers, which are almost always a port missing its host.
func BuildBaseURL(rawURL string) (*url.URL, error) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return nil, errors.New("empty URL")
	}
	if isBarePortLikeURL(raw) {
		return nil, errors.New(invalidBarePortURLMessage("http"))
	}
	switch {
	case strings.HasPrefix(raw, "ws://"):
		raw = "http://" + raw[5:]
	case strings.HasPrefix(raw, "wss://"):
		raw = "https://" + raw[6:]
	case !strings.Contains(raw, "://"):
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if u.Host == "" {
		return nil, errors.New("invalid URL: missing host")
	}
	if isNumericHostname(u.Hostname()) {
		return nil, errors.New(invalidBarePortURLMessage("http"))
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		u.Scheme = "http"
	}
	return u, nil
}

// isBarePortLikeURL reports whether raw looks like a bare port number ("3001") rather than a
// URL: no scheme, no template variable, and a purely numeric host part.
func isBarePortLikeURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "{{") || strings.HasPrefix(trimmed, "//") || strings.Contains(trimmed, "://") {
		return false
	}
	host := trimmed
	for _, sep := range []string{"/", "?", "#"} {
		if before, _, found := strings.Cut(host, sep); found {
			host = before
		}
	}
	if host == "" {
		return false
	}
	return isNumericHostname(host)
}

func isNumericHostname(host string) bool {
	if host == "" {
		return false
	}
	for _, ch := range host {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func invalidBarePortURLMessage(scheme string) string {
	return fmt.Sprintf("invalid URL: enter a host; if this is a port, use %s://localhost:<port>", scheme)
}

// BuildPollingURL returns the Engine.IO polling endpoint for base: the Socket.IO path joined
// onto the base path, with the scheme mapped to http(s).
func BuildPollingURL(base *url.URL, sioPath string) *url.URL {
	u := cloneURL(base)
	switch u.Scheme {
	case "ws":
		u.Scheme = "http"
	case "wss":
		u.Scheme = "https"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/" + strings.Trim(sioPath, "/") + "/"
	return u
}

// WebSocketURLParams holds the Socket.IO parts of a websocket handshake URL.
type WebSocketURLParams struct {
	// Path is the Socket.IO endpoint path, e.g. "/socket.io".
	Path string
	// EIOVersion is the Engine.IO protocol version: "4" for current clients, "3" for v2 ones.
	EIOVersion string
	// SID is the session id from a polling handshake, empty for a direct websocket handshake.
	SID string
}

// BuildWebSocketURL returns the websocket handshake URL for base: the Socket.IO path joined
// onto the base path, the scheme mapped to ws(s), and the EIO, transport and sid query
// parameters set.
func BuildWebSocketURL(base *url.URL, params WebSocketURLParams) *url.URL {
	u := cloneURL(base)
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/" + strings.Trim(params.Path, "/") + "/"
	q := url.Values{}
	q.Set("EIO", params.EIOVersion)
	q.Set("transport", "websocket")
	if params.SID != "" {
		q.Set("sid", params.SID)
	}
	u.RawQuery = q.Encode()
	return u
}

// DisplayURL renders a handshake URL for people: the scheme shown as http(s) and the query
// decoded, so the user reads the URL they would recognize.
func DisplayURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	c := cloneURL(u)
	switch c.Scheme {
	case "ws":
		c.Scheme = "http"
	case "wss":
		c.Scheme = "https"
	}
	rawQuery := c.RawQuery
	c.RawQuery = ""
	if rawQuery == "" {
		return c.String()
	}
	return c.String() + "?" + decodeQueryForDisplay(rawQuery)
}

// decodeQueryForDisplay decodes each key and value of a raw query for display, keeping the
// pairs that fail to decode as they are.
func decodeQueryForDisplay(raw string) string {
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, "&")
	for i, part := range parts {
		key, value, hasValue := strings.Cut(part, "=")
		if decoded, err := url.QueryUnescape(key); err == nil {
			key = decoded
		}
		if hasValue {
			if decoded, err := url.QueryUnescape(value); err == nil {
				value = decoded
			}
			parts[i] = key + "=" + value
		} else {
			parts[i] = key
		}
	}
	return strings.Join(parts, "&")
}

// CookieURL returns the URL a cookie jar should be queried with for u: the http(s) form of a
// ws(s) URL, or nil when the scheme is neither.
func CookieURL(u *url.URL) *url.URL {
	if u == nil {
		return nil
	}
	c := cloneURL(u)
	switch c.Scheme {
	case "ws":
		c.Scheme = "http"
	case "wss":
		c.Scheme = "https"
	case "http", "https":
	default:
		return nil
	}
	return c
}

// HeadersToList flattens headers into the [{key, value}] list the open and handshake events
// carry, one entry per value.
func HeadersToList(h http.Header) []map[string]string {
	out := make([]map[string]string, 0, len(h))
	for k, vals := range h {
		for _, v := range vals {
			out = append(out, map[string]string{"key": k, "value": v})
		}
	}
	return out
}
