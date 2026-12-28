package socketio

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"
	"github.com/gorilla/websocket"
)

const (
	defaultPingInterval = 25 * time.Second
	defaultPingTimeout  = 20 * time.Second
	maxDuration         = time.Duration(1<<63 - 1)
)

type connection struct {
	socket       *websocket.Conn
	response     *http.Response
	url          *url.URL
	displayURL   string
	open         OpenData
	legacy       bool
	pingInterval time.Duration
	pingTimeout  time.Duration
}

func (m *Manager) runConnection(s *session) bool {
	conn, handshake, err := m.openConnection(s)
	if err != nil {
		return s.connectionFailed(handshake, err)
	}
	if !s.attachConn(conn.socket) {
		_ = conn.socket.Close()
		return s.connectionFailed(nil, nil)
	}
	cleanupContextWatch := closeOnContextDone(s.ctx, conn.socket)
	var stopPing func()
	defer func() {
		s.clearConn(conn.socket)
		_ = conn.socket.Close()
		if stopPing != nil {
			stopPing()
		}
		cleanupContextWatch()
	}()

	if err := s.negotiate(conn); err != nil {
		return s.connectionFailed(s.handshake(conn.url, conn.response), err)
	}
	if conn.legacy {
		stopPing = s.startPing(conn)
	}
	result := s.readLoop(conn)
	s.clearConn(conn.socket)
	return s.finishRead(result)
}

func (m *Manager) openConnection(s *session) (*connection, *Handshake, error) {
	dialer, transport, err := m.networkDialer(s)
	if err != nil {
		return nil, nil, err
	}
	defer transport.CloseIdleConnections()

	eioVersion, legacy := engineIOVersion(s.request.ClientVersion)
	open := OpenData{}
	if legacy {
		var handshake *Handshake
		open, handshake, err = pollingHandshake(s, transport)
		if err != nil {
			return nil, handshake, err
		}
	}

	wsURL := BuildWebSocketURL(s.baseURL, WebSocketURLParams{Path: s.request.Path, EIOVersion: eioVersion, SID: open.SID})
	mergeQuery(wsURL, s.baseURL, s.request.Query)
	query := wsURL.Query()
	query.Set("EIO", eioVersion)
	query.Set("transport", "websocket")
	if open.SID == "" {
		query.Del("sid")
	} else {
		query.Set("sid", open.SID)
	}
	wsURL.RawQuery = query.Encode()

	dialCtx, cancel := context.WithTimeout(s.ctx, s.handshakeTimeout())
	defer cancel()
	target := wsURL.String()
	if !targetURLPattern.MatchString(target) {
		return nil, s.handshake(wsURL, nil), errInvalidTargetURL
	}
	socket, response, err := dialer.DialContext(dialCtx, target, s.headers)
	if err != nil {
		handshake := s.handshake(wsURL, response)
		if response != nil && response.Body != nil {
			_ = response.Body.Close() // the failed upgrade response is not part of the session
		}
		if s.ctx.Err() != nil {
			return nil, handshake, s.ctx.Err()
		}
		message := FormatConnectionError(err, wsURL, s.handshakeTimeout())
		if response != nil {
			message = fmt.Sprintf("unexpected server response: %s", response.Status)
		}
		return nil, handshake, errors.New(message)
	}
	socket.SetReadLimit(s.readLimit())
	return &connection{
		socket:     socket,
		response:   response,
		url:        wsURL,
		displayURL: s.redactor.url(wsURL),
		open:       open,
		legacy:     legacy,
	}, nil, nil
}

func engineIOVersion(clientVersion string) (string, bool) {
	legacy := strings.EqualFold(clientVersion, "v2") || clientVersion == "2"
	if legacy {
		return "3", true
	}
	return "4", false
}

func mergeQuery(target *url.URL, base *url.URL, extra url.Values) {
	query := target.Query()
	for key, values := range base.Query() {
		query[key] = append([]string(nil), values...)
	}
	for key, values := range extra {
		query[key] = append([]string(nil), values...)
	}
	target.RawQuery = query.Encode()
}

func (m *Manager) networkDialer(s *session) (*websocket.Dialer, *http.Transport, error) {
	transport := &http.Transport{}
	if defaultTransport, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = defaultTransport.Clone()
	}
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{}
	} else {
		transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	}
	if transport.TLSClientConfig.MinVersion < tls.VersionTLS12 {
		transport.TLSClientConfig.MinVersion = tls.VersionTLS12
	}
	transport.TLSClientConfig.InsecureSkipVerify = false
	if err := netpolicy.Apply(transport); err != nil {
		return nil, nil, fmt.Errorf("network settings: %w", err)
	}
	netroute.Apply(transport)
	if transport.DialContext == nil {
		transport.DialContext = netroute.Dialer(s.handshakeTimeout())
	}
	return &websocket.Dialer{
		NetDialContext:   transport.DialContext,
		HandshakeTimeout: s.handshakeTimeout(),
		Proxy:            transport.Proxy,
		TLSClientConfig:  transport.TLSClientConfig,
		Jar:              s.request.Jar,
	}, transport, nil
}

func (s *session) handshake(target *url.URL, response *http.Response) *Handshake {
	handshake := &Handshake{
		URL:            s.redactor.url(target),
		Method:         http.MethodGet,
		RequestHeaders: s.redactor.headers(s.headers),
	}
	if response != nil {
		handshake.StatusCode = response.StatusCode
		handshake.StatusText = response.Status
		handshake.ResponseHeaders = s.redactor.headers(response.Header)
	}
	return handshake
}

func (s *session) negotiate(conn *connection) error {
	if conn.legacy {
		if err := s.negotiateLegacy(conn); err != nil {
			return err
		}
	} else {
		messageType, data, err := readHandshakeFrame(conn.socket, s.handshakeTimeout())
		if err != nil {
			return fmt.Errorf("reading Engine.IO open packet: %w", err)
		}
		if messageType != websocket.TextMessage || len(data) < 1 || data[0] != EIOOpen {
			return errors.New("unexpected Engine.IO packet; expected OPEN")
		}
		open, err := ParseOpenData(data[1:])
		if err != nil {
			return err
		}
		conn.open = open
	}
	if err := s.applyHeartbeat(conn); err != nil {
		return err
	}
	packet := BuildConnectPacket(s.request.Namespace)
	if err := s.writeText(s.ctx, conn.socket, []byte(packet)); err != nil {
		return fmt.Errorf("connecting Socket.IO namespace: %w", err)
	}
	return nil
}

func (s *session) negotiateLegacy(conn *connection) error {
	if err := s.writeText(s.ctx, conn.socket, []byte("2probe")); err != nil {
		return fmt.Errorf("sending Engine.IO probe: %w", err)
	}
	messageType, data, err := readHandshakeFrame(conn.socket, s.handshakeTimeout())
	if err != nil {
		return fmt.Errorf("reading Engine.IO probe response: %w", err)
	}
	if messageType != websocket.TextMessage || !bytes.Equal(data, []byte("3probe")) {
		return errors.New("invalid Engine.IO probe response")
	}
	if err := s.writeText(s.ctx, conn.socket, []byte{EIOUpgrade}); err != nil {
		return fmt.Errorf("sending Engine.IO upgrade: %w", err)
	}
	return nil
}

func readHandshakeFrame(conn *websocket.Conn, timeout time.Duration) (int, []byte, error) {
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return 0, nil, fmt.Errorf("setting websocket handshake deadline: %w", err)
	}
	messageType, data, err := conn.ReadMessage()
	if err != nil {
		return 0, nil, err
	}
	return messageType, data, nil
}

func (s *session) applyHeartbeat(conn *connection) error {
	pingInterval, err := milliseconds(conn.open.PingInterval)
	if err != nil {
		return fmt.Errorf("invalid Engine.IO ping interval: %w", err)
	}
	if pingInterval == 0 {
		pingInterval = defaultPingInterval
	}
	pingTimeout, err := milliseconds(conn.open.PingTimeout)
	if err != nil {
		return fmt.Errorf("invalid Engine.IO ping timeout: %w", err)
	}
	if pingTimeout == 0 {
		pingTimeout = defaultPingTimeout
	}
	if pingInterval > maxDuration-pingTimeout {
		return errors.New("Engine.IO heartbeat deadlines are too large")
	}
	conn.pingInterval = pingInterval
	conn.pingTimeout = pingTimeout
	return nil
}
