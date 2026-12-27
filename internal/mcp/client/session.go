package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

const (
	sessionHeader                = "Mcp-Session-Id"
	protocolVersionHeader        = "MCP-Protocol-Version"
	latestSessionProtocolVersion = "2025-11-25"
	maxSessionIDBytes            = 8 * 1024
)

var sessionProtocolVersions = [...]string{"2025-11-25", "2025-06-18", "2025-03-26"}

// ProtocolVersions returns the stateless revision followed by the session revisions
// this client can negotiate. The returned slice is independent of the client.
func ProtocolVersions() []string {
	versions := make([]string, 0, len(sessionProtocolVersions)+1)
	versions = append(versions, DefaultProtocolVersion)
	versions = append(versions, sessionProtocolVersions[:]...)
	return versions
}

func isSessionProtocolVersion(version string) bool {
	for _, known := range sessionProtocolVersions {
		if version == known {
			return true
		}
	}
	return false
}

func isKnownProtocolVersion(version string) bool {
	return version == DefaultProtocolVersion || isSessionProtocolVersion(version)
}

func spokenProtocolVersions() string {
	return strings.Join(ProtocolVersions(), ", ")
}

type endpointKeyMaterial struct {
	WorkspaceID string       `json:"workspaceId"`
	URL         string       `json:"url"`
	Headers     [][2]string  `json:"headers"`
	Transport   string       `json:"transport,omitempty"`
	Stdio       *StdioConfig `json:"stdio,omitempty"`
}

func endpointKey(req HTTPRequest) (string, error) {
	rows := make([][2]string, 0, len(req.Headers))
	for _, row := range req.Headers {
		key := strings.ToLower(strings.TrimSpace(row.Key))
		if !row.Enabled || key == "" || strings.HasPrefix(key, "mcp-") {
			continue
		}
		rows = append(rows, [2]string{key, row.Value})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i][0] == rows[j][0] {
			return rows[i][1] < rows[j][1]
		}
		return rows[i][0] < rows[j][0]
	})
	material := endpointKeyMaterial{WorkspaceID: req.WorkspaceID, URL: strings.TrimSpace(req.URL), Headers: rows}
	if req.Transport == TransportStdio {
		material.Transport = TransportStdio
		material.Stdio = req.Stdio
	}
	encoded, err := json.Marshal(material)
	if err != nil {
		return "", fmt.Errorf("encoding MCP endpoint key: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func (c *Client) send(ctx context.Context, req HTTPRequest, state *callState) (MCPResponse, error) {
	validated, err := ValidateCall(req)
	if err != nil {
		return MCPResponse{ProtocolVersion: protocolVersion(req)}, err
	}
	req = validated
	requested := strings.TrimSpace(req.MCPProtocolVersion)
	if req.Transport == TransportStdio {
		if requested != "" && !isKnownProtocolVersion(requested) {
			return MCPResponse{ProtocolVersion: requested}, fmt.Errorf(
				"adOmnia does not speak MCP %s; it speaks %s", requested, spokenProtocolVersions())
		}
		return c.sendStdio(ctx, req, requested, state)
	}
	if requested != "" && requested != DefaultProtocolVersion {
		if !isSessionProtocolVersion(requested) {
			return MCPResponse{ProtocolVersion: requested}, fmt.Errorf(
				"adOmnia does not speak MCP %s; it speaks %s", requested, spokenProtocolVersions())
		}
		key, keyErr := endpointKey(req)
		if keyErr != nil {
			return MCPResponse{ProtocolVersion: protocolVersion(req)}, keyErr
		}
		return c.sendInSession(ctx, key, req, requested, state)
	}

	key, keyErr := endpointKey(req)
	if keyErr != nil {
		return MCPResponse{ProtocolVersion: protocolVersion(req)}, keyErr
	}
	known, _ := c.sessions.snapshot(key)
	if requested == "" && known.session != nil {
		return c.sendInSession(ctx, key, req, "", state)
	}
	out, statelessErr := c.sendStateless(ctx, req, state)
	if requested != "" || known.stateless || !maySpeakSessions(out) {
		if statelessErr == nil && out.Error == "" && out.RPCErrorCode == 0 && out.HTTP.StatusCode < 400 {
			c.sessions.rememberStateless(key)
		}
		return out, statelessErr
	}

	fallback, fallbackErr := c.sendInSession(ctx, key, req, "", state)
	if fallbackErr != nil {
		if ctx.Err() != nil {
			return fallback, fallbackErr
		}
		// The stateless response is the useful error when neither protocol works.
		return out, statelessErr
	}
	return fallback, nil
}

func maySpeakSessions(out MCPResponse) bool {
	if out.HTTP.Error != "" || out.HTTP.StatusCode == 0 {
		return false
	}
	return out.HTTP.StatusCode >= 400 || out.RPCErrorCode != 0 || out.Error != ""
}

func (c *Client) sendStateless(ctx context.Context, req HTTPRequest, state *callState) (MCPResponse, error) {
	id := c.nextRequestID()
	prepared, warnings, err := PrepareRequest(req, id)
	if err != nil {
		return MCPResponse{ProtocolVersion: protocolVersion(req)}, err
	}
	rememberRequestSecrets(state, prepared)
	httpResponse, transportErr := c.roundTrip(ctx, prepared)
	out := DecodeResponse(prepared, httpResponse, warnings, id)
	out.ProtocolVersion = protocolVersion(req)
	if transportErr != nil {
		return out, transportErr
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

func (c *Client) sendInSession(ctx context.Context, key string, req HTTPRequest, requested string, state *callState) (MCPResponse, error) {
	validated, err := ValidateCall(req)
	if err != nil {
		return MCPResponse{ProtocolVersion: protocolVersion(req)}, err
	}
	req = validated
	if req.MCPMethod == methodDiscover {
		out, _, err := c.ensureSession(ctx, key, req, requested, true, state)
		return out, err
	}

	known, _ := c.sessions.snapshot(key)
	current := known.session
	if !sessionVersionMatches(current, requested) {
		opened, fresh, err := c.ensureSession(ctx, key, req, requested, false, state)
		if err != nil {
			return opened, err
		}
		current = fresh
	}
	if current == nil {
		return MCPResponse{ProtocolVersion: protocolVersion(req)}, fmt.Errorf("MCP session negotiation returned no session")
	}
	out, callErr := c.sessionCall(ctx, req, current, state)
	// Retry only a server-issued session: an ordinary endpoint 404 must not repeat a call.
	if out.HTTP.StatusCode != http.StatusNotFound || current.id == "" {
		return out, callErr
	}

	c.sessions.invalidate(key, current)
	opened, fresh, err := c.ensureSession(ctx, key, req, requested, false, state)
	if err != nil {
		return opened, err
	}
	if fresh == nil {
		return out, fmt.Errorf("MCP session negotiation returned no session")
	}
	return c.sessionCall(ctx, req, fresh, state)
}

func (c *Client) ensureSession(ctx context.Context, key string, req HTTPRequest, requested string, force bool, state *callState) (MCPResponse, *session, error) {
	for {
		if err := ctx.Err(); err != nil {
			return MCPResponse{}, nil, err
		}
		existing, flight, leader, err := c.sessions.begin(key, requested, force)
		if err != nil {
			return MCPResponse{}, nil, err
		}
		if existing != nil {
			return MCPResponse{}, existing, nil
		}
		if flight == nil {
			continue
		}
		if !leader {
			select {
			case <-flight.done:
				mergeFlightSecrets(state, flight)
				if flight.err != nil {
					if flight.requested == requested {
						return cloneMCPResponse(flight.response), nil, flight.err
					}
					continue
				}
				if flight.session != nil {
					return cloneMCPResponse(flight.response), flight.session, nil
				}
				return MCPResponse{}, nil, fmt.Errorf("MCP session negotiation returned no session")
			case <-ctx.Done():
				return MCPResponse{}, nil, ctx.Err()
			}
		}
		response, opened, openErr := c.openSession(ctx, req, requested, state)
		c.sessions.finish(key, flight, handshakeResult{session: opened, response: response, err: openErr, secrets: stateSecrets(state)})
		return response, opened, openErr
	}
}

type envelopeSpec struct {
	id      any
	method  string
	params  map[string]any
	session *session
	omitID  bool
}

func prepareEnvelope(req HTTPRequest, spec envelopeSpec) (HTTPRequest, []string, error) {
	body := map[string]any{"jsonrpc": "2.0", "method": spec.method}
	if !spec.omitID {
		body["id"] = spec.id
	}
	if spec.params != nil {
		body["params"] = spec.params
	}
	encoded, err := json.MarshalIndent(body, "", "  ")
	if err != nil {
		return req, nil, fmt.Errorf("encoding MCP envelope: %w", err)
	}
	protocol := []KeyValue{{Key: "Accept", Value: "application/json, text/event-stream", Enabled: true}}
	if spec.session != nil {
		rows, err := sessionHeaders(spec.session)
		if err != nil {
			return req, nil, err
		}
		protocol = append(protocol, rows...)
	}
	headers, warnings := applyHeaders(req.Headers, protocol)
	req.Headers = headers
	req.Method = http.MethodPost
	req.BodyType = "json"
	req.Body = string(encoded)
	req.BodyFilePath = ""
	req.FormData = nil
	return req, warnings, nil
}

func sessionHeaders(s *session) ([]KeyValue, error) {
	if s == nil {
		return nil, nil
	}
	rows := make([]KeyValue, 0, 2)
	if s.id != "" {
		if len(s.id) > maxSessionIDBytes || strings.ContainsAny(s.id, "\r\n") {
			return nil, fmt.Errorf("MCP server returned an invalid session id")
		}
		rows = append(rows, KeyValue{Key: sessionHeader, Value: s.id, Enabled: true})
	}
	if s.version != "2025-03-26" {
		rows = append(rows, KeyValue{Key: protocolVersionHeader, Value: s.version, Enabled: true})
	}
	return rows, nil
}

func (c *Client) openSession(ctx context.Context, req HTTPRequest, requested string, state *callState) (MCPResponse, *session, error) {
	offered := requested
	if offered == "" {
		offered = latestSessionProtocolVersion
	}
	out, httpResponse, err := c.initializeSession(ctx, req, offered, state)
	if err != nil {
		return out, nil, err
	}
	opened, err := negotiateSession(&out, httpResponse, req.Transport)
	if err != nil {
		return out, nil, err
	}
	if err := c.acknowledgeSession(ctx, req, opened, state, &out); err != nil {
		return out, nil, err
	}
	if opened.id != "" && state != nil {
		state.secrets = append(state.secrets, opened.id)
	}
	out.ProtocolVersion = opened.version
	out.SupportedVersions = []string{opened.version}
	out.Warnings = append(out.Warnings, fmt.Sprintf("This server speaks MCP %s, so adOmnia opened a session with initialize and sends later calls in it.", opened.version))
	return out, opened, nil
}

func (c *Client) initializeSession(ctx context.Context, req HTTPRequest, offered string, state *callState) (MCPResponse, HTTPResponse, error) {
	meta, err := requestMeta(req)
	if err != nil {
		return MCPResponse{ProtocolVersion: protocolVersion(req)}, HTTPResponse{}, err
	}
	initializeID := c.nextRequestID()
	initialize, warnings, err := prepareEnvelope(req, envelopeSpec{
		id:     initializeID,
		method: "initialize",
		params: map[string]any{
			"protocolVersion": offered,
			"capabilities":    meta[metaClientCaps],
			"clientInfo":      meta[metaClientInfo],
		},
	})
	if err != nil {
		return MCPResponse{ProtocolVersion: protocolVersion(req)}, HTTPResponse{}, err
	}
	rememberRequestSecrets(state, initialize)
	httpResponse, transportErr := c.roundTrip(ctx, initialize)
	out := DecodeResponse(initialize, httpResponse, warnings, initializeID)
	if transportErr != nil {
		return out, httpResponse, transportErr
	}
	if failure := handshakeFailure(out); failure != "" {
		if out.Error == "" {
			out.Error = "the server did not accept MCP initialize: " + failure
		}
		return out, httpResponse, errors.New(out.Error)
	}
	return out, httpResponse, nil
}

func negotiateSession(out *MCPResponse, httpResponse HTTPResponse, transport string) (*session, error) {
	var result struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := json.Unmarshal([]byte(out.Result), &result); err != nil {
		out.Error = "the server returned an invalid MCP initialize result"
		return nil, errors.New(out.Error)
	}
	supported := isSessionProtocolVersion(result.ProtocolVersion) ||
		(transport == TransportStdio && result.ProtocolVersion == DefaultProtocolVersion)
	if !supported {
		out.Error = fmt.Sprintf("the server answered initialize with MCP %q, which adOmnia does not speak; it speaks %s", result.ProtocolVersion, spokenProtocolVersions())
		return nil, errors.New(out.Error)
	}
	sessionID := sessionHeaderValue(httpResponse.Headers, sessionHeader)
	if len(sessionID) > maxSessionIDBytes || strings.ContainsAny(sessionID, "\r\n") {
		out.Error = "the server returned an invalid MCP session id"
		return nil, errors.New(out.Error)
	}
	return &session{id: sessionID, version: result.ProtocolVersion}, nil
}

func (c *Client) acknowledgeSession(ctx context.Context, req HTTPRequest, opened *session, state *callState, out *MCPResponse) error {
	initialized, warnings, err := prepareEnvelope(req, envelopeSpec{
		method:  "notifications/initialized",
		session: opened,
		omitID:  true,
	})
	if err != nil {
		return err
	}
	rememberRequestSecrets(state, initialized)
	acknowledged, ackErr := c.roundTrip(ctx, initialized)
	out.Warnings = append(out.Warnings, warnings...)
	if ackErr != nil {
		out.Error = "the server did not accept notifications/initialized: " + ackErr.Error()
		return ackErr
	}
	if acknowledged.StatusCode < 400 {
		return nil
	}
	reason := acknowledged.Error
	if reason == "" {
		reason = acknowledged.Status
	}
	if reason == "" {
		reason = fmt.Sprintf("HTTP %d", acknowledged.StatusCode)
	}
	out.Error = "the server did not accept notifications/initialized: " + reason
	return errors.New(out.Error)
}

func handshakeFailure(out MCPResponse) string {
	switch {
	case out.Error != "":
		return out.Error
	case out.RPCErrorMessage != "":
		return out.RPCErrorMessage
	case out.HTTP.StatusCode >= 400:
		if out.HTTP.Status != "" {
			return out.HTTP.Status
		}
		return fmt.Sprintf("HTTP %d", out.HTTP.StatusCode)
	default:
		return ""
	}
}

func sessionHeaderValue(headers []KeyValue, name string) string {
	for _, header := range headers {
		if strings.EqualFold(header.Key, name) {
			return strings.TrimSpace(header.Value)
		}
	}
	return ""
}

func (c *Client) sessionCall(ctx context.Context, req HTTPRequest, current *session, state *callState) (MCPResponse, error) {
	if current == nil {
		return MCPResponse{}, fmt.Errorf("MCP session is nil")
	}
	params, err := buildParams(req)
	if err != nil {
		return MCPResponse{ProtocolVersion: current.version}, err
	}
	delete(params, "_meta")
	delete(params, "inputResponses")
	delete(params, "requestState")
	id := c.nextRequestID()
	prepared, warnings, err := prepareEnvelope(req, envelopeSpec{id: id, method: req.MCPMethod, params: params, session: current})
	if err != nil {
		return MCPResponse{ProtocolVersion: current.version}, err
	}
	if current.id != "" && state != nil {
		state.secrets = append(state.secrets, current.id)
	}
	rememberRequestSecrets(state, prepared)
	httpResponse, transportErr := c.roundTrip(ctx, prepared)
	out := DecodeResponse(prepared, httpResponse, warnings, id)
	out.ProtocolVersion = current.version
	if transportErr != nil {
		return out, transportErr
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}
