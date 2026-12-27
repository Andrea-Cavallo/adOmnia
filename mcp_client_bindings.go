package main

import (
	"context"
	json "encoding/json/v2"
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	mcpclient "github.com/Andrea-Cavallo/adOmnia/internal/mcp/client"
)

// MCPClient exposes saved MCP requests through the portable client runtime.
type MCPClient struct {
	client        *mcpclient.Client
	resolveSecret mcpclient.SecretTextResolver
}

// NewMCPClient creates the saved-request facade. Stdio process launches remain
// denied until the composition root supplies a live session resolver.
func NewMCPClient(options ...mcpclient.ClientOptions) *MCPClient {
	return &MCPClient{client: mcpclient.NewClient(mcpclient.NewHTTPExecSender(), options...)}
}

// SendMCPRequest resolves and executes one saved MCP request. Protocol errors
// are returned in the MCPResponse JSON, matching the desktop response contract.
func (c *MCPClient) SendMCPRequest(ctx context.Context, workspaceID, requestJSON, varsJSON string) (string, error) {
	req, stdio, err := mcpclient.ParseSavedRequest(requestJSON)
	if err != nil {
		return "", fmt.Errorf("invalid MCP request JSON: %w", err)
	}
	vars := map[string]string{}
	if len(varsJSON) > 0 {
		if err := json.Unmarshal([]byte(varsJSON), &vars); err != nil {
			return "", fmt.Errorf("invalid MCP variables JSON: %w", err)
		}
	}
	input := mcpclient.ContractInput{
		Request:       req,
		Stdio:         stdio,
		Vars:          vars,
		WorkspaceID:   workspaceID,
		Client:        mcpclient.ClientInfo{Name: "adOmnia", Version: Version},
		ResolveSecret: c.resolveSecret,
	}
	mapped, err := mcpclient.FromContract(input)
	if err != nil {
		return "", err
	}
	response, callErr := c.client.Call(ctx, mapped)
	if callErr != nil && response.Error == "" {
		return "", callErr
	}
	data, err := jsonutil.Marshal(response)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// CancelMCPRequest cancels an in-flight call by its saved request ID.
func (c *MCPClient) CancelMCPRequest(requestID string) {
	c.client.Cancel(requestID)
}

func (c *MCPClient) close() error {
	if c == nil || c.client == nil {
		return nil
	}
	return c.client.Close()
}
