package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

const (
	methodDiscover      = "server/discover"
	methodToolsList     = "tools/list"
	methodToolsCall     = "tools/call"
	methodResourcesList = "resources/list"
	methodResourcesRead = "resources/read"
	methodPromptsList   = "prompts/list"
	methodPromptsGet    = "prompts/get"
)

const (
	metaProtocolVersion = "io.modelcontextprotocol/protocolVersion"
	metaClientInfo      = "io.modelcontextprotocol/clientInfo"
	metaClientCaps      = "io.modelcontextprotocol/clientCapabilities"
	metaServerInfo      = "io.modelcontextprotocol/serverInfo"
)

// Methods returns the MCP methods supported by the portable client.
func Methods() []string {
	return []string{
		methodDiscover,
		methodToolsList,
		methodToolsCall,
		methodResourcesList,
		methodResourcesRead,
		methodPromptsList,
		methodPromptsGet,
	}
}

func methodIsKnown(method string) bool {
	return slices.Contains(Methods(), method)
}

func methodNeedsName(method string) bool {
	switch method {
	case methodToolsCall, methodResourcesRead, methodPromptsGet:
		return true
	}
	return false
}

func methodTakesCursor(method string) bool {
	switch method {
	case methodToolsList, methodResourcesList, methodPromptsList:
		return true
	}
	return false
}

func protocolVersion(req HTTPRequest) string {
	if version := strings.TrimSpace(req.MCPProtocolVersion); version != "" {
		return version
	}
	return DefaultProtocolVersion
}

// ValidateCall validates and normalizes the portable fields of an MCP request.
func ValidateCall(req HTTPRequest) (HTTPRequest, error) {
	req.Transport = strings.ToLower(strings.TrimSpace(req.Transport))
	if req.Transport == "" {
		req.Transport = TransportHTTP
	}
	switch req.Transport {
	case TransportHTTP:
		if strings.TrimSpace(req.URL) == "" {
			return req, fmt.Errorf("this request has no MCP endpoint")
		}
	case TransportStdio:
		if req.Stdio == nil {
			return req, fmt.Errorf("this request has no MCP stdio configuration")
		}
		config := *req.Stdio
		if err := validateStdioConfig(&config); err != nil {
			return req, err
		}
		req.Stdio = &config
		req.URL = ""
	default:
		return req, fmt.Errorf("unsupported MCP transport %q", req.Transport)
	}
	req.MCPMethod = strings.TrimSpace(req.MCPMethod)
	if req.MCPMethod == "" {
		return req, fmt.Errorf("choose a method to send")
	}
	if !methodIsKnown(req.MCPMethod) {
		return req, fmt.Errorf("%q is not a supported MCP method", req.MCPMethod)
	}
	req.MCPProtocolVersion = strings.TrimSpace(req.MCPProtocolVersion)
	if !isProtocolVersion(req.MCPProtocolVersion) {
		return req, fmt.Errorf("MCP protocol version must contain only visible ASCII characters")
	}
	return req, nil
}

func requestMeta(req HTTPRequest) (map[string]any, error) {
	name := strings.TrimSpace(req.Client.Name)
	if name == "" {
		name = "adOmnia"
	}
	version := strings.TrimSpace(req.Client.Version)
	if version == "" {
		return nil, fmt.Errorf("MCP client version is required")
	}
	return map[string]any{
		metaProtocolVersion: protocolVersion(req),
		metaClientInfo: map[string]any{
			"name":    name,
			"version": version,
		},
		metaClientCaps: map[string]any{
			"elicitation": map[string]any{},
		},
	}, nil
}

func decodeJSONObject(text, label string) (map[string]any, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, nil
	}
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()
	var decoded map[string]any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, fmt.Errorf("%s is not a JSON object: %w", label, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, fmt.Errorf("%s must contain exactly one JSON object", label)
		}
		return nil, fmt.Errorf("%s is not a JSON object: %w", label, err)
	}
	return decoded, nil
}

func buildParams(req HTTPRequest) (map[string]any, error) {
	meta, err := requestMeta(req)
	if err != nil {
		return nil, err
	}
	params := map[string]any{"_meta": meta}

	name := strings.TrimSpace(req.MCPName)
	if methodNeedsName(req.MCPMethod) && name == "" {
		return nil, fmt.Errorf("%s needs a name", req.MCPMethod)
	}
	switch req.MCPMethod {
	case methodResourcesRead:
		params["uri"] = name
	case methodToolsCall, methodPromptsGet:
		params["name"] = name
	}

	arguments, err := decodeJSONObject(req.MCPArguments, "the arguments")
	if err != nil {
		return nil, err
	}
	if req.MCPMethod == methodToolsCall {
		if arguments == nil {
			arguments = map[string]any{}
		}
		params["arguments"] = arguments
	} else if arguments != nil && req.MCPMethod == methodPromptsGet {
		params["arguments"] = arguments
	}

	if methodTakesCursor(req.MCPMethod) {
		if cursor := strings.TrimSpace(req.MCPCursor); cursor != "" {
			params["cursor"] = cursor
		}
	}

	inputResponses, err := decodeJSONObject(req.MCPInputResponses, "the input responses")
	if err != nil {
		return nil, err
	}
	if len(inputResponses) > 0 {
		params["inputResponses"] = inputResponses
		if state := strings.TrimSpace(req.MCPRequestState); state != "" {
			params["requestState"] = state
		}
	}
	return params, nil
}

func buildEnvelope(req HTTPRequest, id int) ([]byte, error) {
	params, err := buildParams(req)
	if err != nil {
		return nil, err
	}
	envelope := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  req.MCPMethod,
		"params":  params,
	}
	return json.MarshalIndent(envelope, "", "  ")
}

// PrepareRequest builds a JSON-RPC envelope and its derived headers without performing I/O.
func PrepareRequest(req HTTPRequest, id int) (HTTPRequest, []string, error) {
	req, err := ValidateCall(req)
	if err != nil {
		return req, nil, err
	}
	if req.MCPMethod == methodToolsCall {
		if reason := ToolRejection(req.MCPInputSchema); reason != "" {
			return req, nil, fmt.Errorf("this tool cannot be called: %s", reason)
		}
	}

	envelope, err := buildEnvelope(req, id)
	if err != nil {
		return req, nil, err
	}
	protocol, err := protocolHeaders(req)
	if err != nil {
		return req, nil, err
	}
	headers, warnings := applyHeaders(req.Headers, protocol)

	req.Method = "POST"
	req.BodyType = "json"
	req.Body = string(envelope)
	req.BodyFilePath = ""
	req.FormData = nil
	req.Headers = headers
	return req, warnings, nil
}
