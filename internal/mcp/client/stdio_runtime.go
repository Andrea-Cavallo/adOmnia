package client

import "context"

func (c *Client) sendStdio(ctx context.Context, req HTTPRequest, requested string, state *callState) (response MCPResponse, err error) {
	if _, _, err := PrepareRequest(req, 0); err != nil {
		return MCPResponse{ProtocolVersion: protocolVersion(req)}, err
	}
	key, err := endpointKey(req)
	if err != nil {
		return MCPResponse{ProtocolVersion: protocolVersion(req)}, err
	}
	session, err := resolveTrustedSession(c.resolveSession, req.Stdio.SessionID)
	if err != nil {
		return MCPResponse{ProtocolVersion: protocolVersion(req)}, err
	}
	transport, err := startStdioTransport(ctx, req, session)
	if err != nil {
		return MCPResponse{ProtocolVersion: protocolVersion(req)}, err
	}
	owned := NewClient(transport, ClientOptions{MaxSessions: 1, Timeout: c.timeout})
	defer func() {
		if closeErr := owned.Close(); closeErr != nil && err == nil {
			err = closeErr
			if response.Error == "" {
				response.Error = closeErr.Error()
			}
		}
	}()
	return owned.sendInSession(ctx, key, req, requested, state)
}
