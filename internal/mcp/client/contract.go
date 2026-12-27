package client

import (
	"bytes"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

// SecretTextResolver resolves linked-secret markers in one text value.
type SecretTextResolver func(workspaceID, text string) (string, error)

// ContractInput is the adOmnia saved-request input for an MCP call.
type ContractInput struct {
	Request       requestcontract.Request
	Stdio         *StdioConfig
	Vars          map[string]string
	WorkspaceID   string
	Client        ClientInfo
	ResolveSecret SecretTextResolver
}

// ParseSavedRequest decodes the shared request contract, including the optional
// authorized stdio settings. Env remains raw in the shared contract so both the
// current object form and the historical KEY=VALUE array stay compatible.
func ParseSavedRequest(requestJSON string) (requestcontract.Request, *StdioConfig, error) {
	var req requestcontract.Request
	if err := json.Unmarshal([]byte(requestJSON), &req); err != nil {
		return requestcontract.Request{}, nil, err
	}
	mcp := req.MCP
	if mcp == nil || (mcp.Transport == "" && mcp.SessionID == "" && mcp.Command == "" && len(mcp.Args) == 0 && len(mcp.Env) == 0 && mcp.WorkingDirectory == "") {
		return req, nil, nil
	}
	stdio := &StdioConfig{
		Transport:        mcp.Transport,
		SessionID:        mcp.SessionID,
		Command:          mcp.Command,
		Args:             append([]string(nil), mcp.Args...),
		WorkingDirectory: mcp.WorkingDirectory,
	}
	if raw := bytes.TrimSpace(mcp.Env); len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
		if err := json.Unmarshal(raw, &stdio.Env); err != nil {
			return requestcontract.Request{}, nil, fmt.Errorf("invalid MCP stdio environment: %w", err)
		}
	}
	return req, stdio, nil
}

// UnmarshalJSON accepts both the current environment object and the legacy KEY=VALUE array.
func (e *StdioEnvironment) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if bytes.Equal(data, []byte("null")) {
		*e = nil
		return nil
	}
	var values map[string]string
	if err := json.Unmarshal(data, &values); err == nil {
		*e = values
		return nil
	}
	var entries []string
	if err := json.Unmarshal(data, &entries); err != nil {
		return fmt.Errorf("MCP stdio env must be an object or KEY=VALUE array: %w", err)
	}
	values = make(map[string]string, len(entries))
	for _, entry := range entries {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || name == "" {
			return fmt.Errorf("invalid MCP stdio environment entry %q", entry)
		}
		values[name] = value
	}
	*e = values
	return nil
}

func selectedStdioConfig(config *StdioConfig) (*StdioConfig, error) {
	if config == nil {
		return nil, nil
	}
	transport := strings.ToLower(strings.TrimSpace(config.Transport))
	switch transport {
	case "", TransportHTTP:
		if config.SessionID != "" || config.Command != "" || len(config.Args) != 0 || len(config.Env) != 0 || config.WorkingDirectory != "" {
			return nil, fmt.Errorf("MCP stdio transport must be explicit")
		}
		return nil, nil
	case TransportStdio:
		return config, nil
	default:
		return nil, fmt.Errorf("unsupported MCP transport %q", config.Transport)
	}
}

func stdioPayloadRequest(req requestcontract.Request) requestcontract.Request {
	// Reuse header, auth and timeout handling without reading an HTTP body or dialing its URL.
	req.URL = "https://stdio.invalid"
	req.Params = nil
	req.PathParams = nil
	req.Bodies = nil
	req.ActiveBodyIdx = 0
	return req
}

// FromContract maps an adOmnia saved request into the portable MCP runtime.
// URL, headers and auth go through the shared requestcontract pipeline; MCP
// arguments and linked secrets are resolved before the envelope is built.
func FromContract(input ContractInput) (HTTPRequest, error) {
	req := input.Request
	if req.MCP == nil {
		return HTTPRequest{}, fmt.Errorf("request has no MCP configuration")
	}
	stdio, err := selectedStdioConfig(input.Stdio)
	if err != nil {
		return HTTPRequest{}, err
	}
	if strings.TrimSpace(req.Method) == "" {
		req.Method = "POST"
	}
	if stdio == nil && input.ResolveSecret != nil {
		resolved, err := input.ResolveSecret(input.WorkspaceID, req.URL)
		if err != nil {
			return HTTPRequest{}, err
		}
		req.URL = resolved
	}
	payloadRequest := req
	if stdio != nil {
		payloadRequest = stdioPayloadRequest(req)
	}
	payload, skip, err := requestcontract.BuildHTTPPayload(payloadRequest, requestcontract.Options{Vars: input.Vars, DefaultTime: req.Timeout})
	if skip != "" {
		return HTTPRequest{}, errors.New(skip)
	}
	if err != nil {
		return HTTPRequest{}, err
	}

	resolve := func(text string) (string, error) {
		text = requestcontract.SubstituteVars(text, input.Vars)
		if input.ResolveSecret == nil {
			return text, nil
		}
		return input.ResolveSecret(input.WorkspaceID, text)
	}
	mcp := req.MCP
	out := HTTPRequest{
		Method:      payload.Method,
		URL:         payload.URL,
		BodyType:    "raw",
		Client:      input.Client,
		RequestID:   req.ID,
		WorkspaceID: input.WorkspaceID,
		TimeoutMs:   payload.TimeoutMs,
		Transport:   TransportHTTP,
	}
	if stdio != nil {
		out.Transport = TransportStdio
		out.URL = ""
		resolved, err := resolveStdioConfig(*stdio, resolve)
		if err != nil {
			return HTTPRequest{}, err
		}
		out.Stdio = resolved
	}
	if err := resolveContractFields(&out, mcp, resolve); err != nil {
		return HTTPRequest{}, err
	}
	if err := resolveContractHeaders(&out, payload.Headers, resolve); err != nil {
		return HTTPRequest{}, err
	}
	appendContractSecrets(&out, input.Vars)
	return out, nil
}

func resolveContractFields(out *HTTPRequest, mcp *requestcontract.MCPRequest, resolve contractTextResolver) error {
	fields := []struct {
		target *string
		value  string
	}{
		{&out.MCPProtocolVersion, mcp.ProtocolVersion},
		{&out.MCPMethod, mcp.Method},
		{&out.MCPName, mcp.Name},
		{&out.MCPArguments, mcp.Arguments},
		{&out.MCPCursor, mcp.Cursor},
		{&out.MCPInputResponses, mcp.InputResponses},
		{&out.MCPRequestState, mcp.RequestState},
		{&out.MCPInputSchema, mcp.InputSchema},
		{&out.MCPOutputSchema, mcp.OutputSchema},
	}
	for _, field := range fields {
		resolved, err := resolve(field.value)
		if err != nil {
			return err
		}
		*field.target = resolved
	}
	return nil
}

func resolveContractHeaders(out *HTTPRequest, headers map[string]string, resolve contractTextResolver) error {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value, err := resolve(headers[key])
		if err != nil {
			return fmt.Errorf("header %s: %w", key, err)
		}
		out.Headers = append(out.Headers, KeyValue{Key: key, Value: value, Enabled: true})
	}
	return nil
}

func appendContractSecrets(out *HTTPRequest, vars map[string]string) {
	for _, value := range vars {
		if value != "" {
			out.SecretEnvironmentValues = append(out.SecretEnvironmentValues, value)
		}
	}
	if out.Stdio == nil {
		return
	}
	for name, value := range out.Stdio.Env {
		if value != "" && isSensitiveHeader(name) {
			out.SecretEnvironmentValues = append(out.SecretEnvironmentValues, value)
		}
	}
}

type contractTextResolver func(string) (string, error)

func resolveStdioConfig(config StdioConfig, resolve contractTextResolver) (*StdioConfig, error) {
	resolved := &StdioConfig{Transport: TransportStdio, Args: append([]string(nil), config.Args...)}
	fields := []struct {
		target *string
		value  string
		label  string
	}{
		{&resolved.SessionID, config.SessionID, "session ID"},
		{&resolved.Command, config.Command, "command"},
		{&resolved.WorkingDirectory, config.WorkingDirectory, "working directory"},
	}
	for _, field := range fields {
		value, err := resolveProcessText(resolve, field.value, field.label)
		if err != nil {
			return nil, err
		}
		*field.target = value
	}
	for index, argument := range config.Args {
		value, err := resolveProcessText(resolve, argument, "argument")
		if err != nil {
			return nil, err
		}
		resolved.Args[index] = value
	}
	if config.Env != nil {
		resolved.Env = make(StdioEnvironment, len(config.Env))
	}
	names := make([]string, 0, len(config.Env))
	for name := range config.Env {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		resolvedName, err := resolveProcessText(resolve, name, "environment name")
		if err != nil {
			return nil, err
		}
		if _, exists := resolved.Env[resolvedName]; exists {
			return nil, fmt.Errorf("duplicate MCP stdio environment name %q", resolvedName)
		}
		resolvedValue, err := resolveProcessText(resolve, config.Env[name], "environment value")
		if err != nil {
			return nil, err
		}
		resolved.Env[resolvedName] = resolvedValue
	}
	return resolved, nil
}

func resolveProcessText(resolve contractTextResolver, text, label string) (string, error) {
	resolved, err := resolve(text)
	if err != nil {
		return "", fmt.Errorf("resolve MCP stdio %s: %w", label, err)
	}
	if strings.Contains(resolved, "{{") {
		return "", fmt.Errorf("unresolved MCP stdio %s variables", label)
	}
	return resolved, nil
}
