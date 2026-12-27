package client

import (
	"encoding/json"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

// ParseEventStream returns the data payload of each SSE frame, joining multiline data with newlines.
func ParseEventStream(body string) []string {
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	var frames []string
	var data []string
	flush := func() {
		if len(data) > 0 {
			frames = append(frames, strings.Join(data, "\n"))
			data = nil
		}
	}
	for line := range strings.SplitSeq(normalized, "\n") {
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, found := strings.Cut(line, ":")
		if !found {
			field, value = line, ""
		}
		value = strings.TrimPrefix(value, " ")
		if field == "data" {
			data = append(data, value)
		}
	}
	flush()
	return frames
}

type envelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func prettyJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var buffer strings.Builder
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return string(raw)
	}
	encoder := json.NewEncoder(&buffer)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return string(raw)
	}
	return strings.TrimRight(buffer.String(), "\n")
}

func stringField(object map[string]any, key string) string {
	if value, ok := object[key].(string); ok {
		return value
	}
	return ""
}

func rawField(object map[string]any, key string) string {
	value, ok := object[key]
	if !ok || value == nil {
		return ""
	}
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return ""
	}
	return string(encoded)
}

func toolsFromResult(result map[string]any) []MCPTool {
	raw, ok := result["tools"].([]any)
	if !ok {
		return nil
	}
	tools := make([]MCPTool, 0, len(raw))
	for _, entry := range raw {
		object, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		tool := MCPTool{
			Name:         stringField(object, "name"),
			Title:        stringField(object, "title"),
			Description:  stringField(object, "description"),
			InputSchema:  rawField(object, "inputSchema"),
			OutputSchema: rawField(object, "outputSchema"),
			Annotations:  rawField(object, "annotations"),
		}
		tool.Rejected = ToolRejection(tool.InputSchema)
		tools = append(tools, tool)
	}
	return tools
}

func resourcesFromResult(result map[string]any) []MCPResource {
	raw, ok := result["resources"].([]any)
	if !ok {
		return nil
	}
	resources := make([]MCPResource, 0, len(raw))
	for _, entry := range raw {
		object, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		resources = append(resources, MCPResource{
			URI:         stringField(object, "uri"),
			Name:        stringField(object, "name"),
			Title:       stringField(object, "title"),
			Description: stringField(object, "description"),
			MimeType:    stringField(object, "mimeType"),
		})
	}
	return resources
}

func promptsFromResult(result map[string]any) []MCPPrompt {
	raw, ok := result["prompts"].([]any)
	if !ok {
		return nil
	}
	prompts := make([]MCPPrompt, 0, len(raw))
	for _, entry := range raw {
		object, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		prompts = append(prompts, MCPPrompt{
			Name:        stringField(object, "name"),
			Title:       stringField(object, "title"),
			Description: stringField(object, "description"),
			Arguments:   rawField(object, "arguments"),
		})
	}
	return prompts
}

func contentFromResult(result map[string]any) []MCPContent {
	raw, ok := result["content"].([]any)
	if !ok {
		if raw, ok = result["contents"].([]any); !ok {
			return nil
		}
	}
	blocks := make([]MCPContent, 0, len(raw))
	for _, entry := range raw {
		object, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if nested, ok := object["resource"].(map[string]any); ok && stringField(object, "type") == "resource" {
			blocks = append(blocks, MCPContent{
				Type:     "resource",
				URI:      stringField(nested, "uri"),
				MimeType: stringField(nested, "mimeType"),
				Text:     stringField(nested, "text"),
				Data:     stringField(nested, "blob"),
			})
			continue
		}
		blockType := stringField(object, "type")
		if blockType == "" && stringField(object, "uri") != "" {
			blockType = "resource"
		}
		blocks = append(blocks, MCPContent{
			Type:        blockType,
			Text:        stringField(object, "text"),
			Data:        stringField(object, "data"),
			MimeType:    stringField(object, "mimeType"),
			URI:         stringField(object, "uri"),
			Name:        stringField(object, "name"),
			Description: stringField(object, "description"),
		})
	}
	return blocks
}

func capabilityNames(result map[string]any) []string {
	capabilities, ok := result["capabilities"].(map[string]any)
	if !ok {
		return nil
	}
	names := make([]string, 0, len(capabilities))
	for name := range capabilities {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func stringList(result map[string]any, key string) []string {
	raw, ok := result[key].([]any)
	if !ok {
		return nil
	}
	values := make([]string, 0, len(raw))
	for _, entry := range raw {
		if text, ok := entry.(string); ok {
			values = append(values, text)
		}
	}
	return values
}

func int64Field(result map[string]any, key string) int64 {
	if value, ok := result[key].(float64); ok {
		return int64(value)
	}
	return 0
}

func validateStructuredContent(outputSchemaJSON string, structured any) []string {
	trimmed := strings.TrimSpace(outputSchemaJSON)
	if trimmed == "" || structured == nil {
		return nil
	}
	var schema any
	if err := json.Unmarshal([]byte(trimmed), &schema); err != nil {
		return nil
	}
	failures := ValidateJSONSchema(schema, structured)
	if len(failures) == 0 {
		return nil
	}
	warnings := make([]string, 0, len(failures)+1)
	warnings = append(warnings, "The server's structuredContent does not match the outputSchema it published:")
	warnings = append(warnings, failures...)
	return warnings
}

func applyResult(out *MCPResponse, req HTTPRequest, raw json.RawMessage) {
	out.Result = prettyJSON(raw)

	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		return
	}

	out.ResultType = stringField(result, "resultType")
	out.NextCursor = stringField(result, "nextCursor")
	out.CacheScope = stringField(result, "cacheScope")
	out.TTLMs = int64Field(result, "ttlMs")
	out.Instructions = stringField(result, "instructions")
	out.SupportedVersions = stringList(result, "supportedVersions")
	out.Capabilities = capabilityNames(result)
	out.Tools = toolsFromResult(result)
	out.Resources = resourcesFromResult(result)
	out.Prompts = promptsFromResult(result)
	out.Content = contentFromResult(result)

	if meta, ok := result["_meta"].(map[string]any); ok {
		if info, ok := meta[metaServerInfo].(map[string]any); ok {
			out.ServerName = stringField(info, "name")
			out.ServerVersion = stringField(info, "version")
		}
	}
	if info, ok := result["serverInfo"].(map[string]any); ok && out.ServerName == "" {
		out.ServerName = stringField(info, "name")
		out.ServerVersion = stringField(info, "version")
	}

	if flag, ok := result["isError"].(bool); ok {
		out.IsError = flag
	}
	if structured, ok := result["structuredContent"]; ok && structured != nil {
		out.StructuredContent = rawField(result, "structuredContent")
		out.Warnings = append(out.Warnings, validateStructuredContent(req.MCPOutputSchema, structured)...)
	}
	if out.ResultType == "input_required" {
		out.InputRequests = rawField(result, "inputRequests")
		out.RequestState = stringField(result, "requestState")
	}
}

func rpcIDKey(raw json.RawMessage) (string, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "", false
	}
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "", false
	}
	switch typed := value.(type) {
	case string:
		return "string:" + typed, true
	case json.Number:
		return rpcNumberKey(typed)
	default:
		return "", false
	}
}

func rpcNumberKey(number json.Number) (string, bool) {
	text := number.String()
	// Cap exponent arithmetic before using big.Rat on an untrusted JSON number.
	if len(text) == 0 || len(text) > 128 {
		return "", false
	}
	if index := strings.IndexAny(text, "eE"); index >= 0 {
		exponent, err := strconv.Atoi(text[index+1:])
		if err != nil || exponent > 128 || exponent < -128 {
			return "", false
		}
	}
	value, ok := new(big.Rat).SetString(text)
	if !ok {
		return "", false
	}
	normalized := value.RatString()
	if len(normalized) > 256 {
		return "", false
	}
	return "number:" + normalized, true
}

func rpcIDKeyForValue(id any) (string, bool) {
	raw, err := json.Marshal(id)
	if err != nil {
		return "", false
	}
	return rpcIDKey(raw)
}

func decodeBody(out *MCPResponse, req HTTPRequest, contentType, body string, expected ...any) {
	frames := []string{strings.TrimSpace(body)}
	if req.Transport == TransportStdio {
		frames = strings.Split(body, "\n")
	} else if strings.Contains(strings.ToLower(contentType), "text/event-stream") {
		frames = ParseEventStream(body)
	}

	correlated := len(expected) > 0
	wantID := ""
	if correlated {
		var ok bool
		wantID, ok = rpcIDKeyForValue(expected[0])
		if !ok || len(expected) > 1 {
			out.Error = "the expected JSON-RPC id must be one string or number"
			return
		}
	}

	found := false
	for _, frame := range frames {
		if strings.TrimSpace(frame) == "" {
			continue
		}
		var message envelope
		if err := json.Unmarshal([]byte(frame), &message); err != nil || message.JSONRPC != "2.0" {
			continue
		}
		if message.Method != "" {
			// A server request has an id too; only id-less messages are notifications.
			if !correlated || len(message.ID) == 0 || strings.TrimSpace(string(message.ID)) == "null" {
				out.Notifications = append(out.Notifications, MCPNotification{
					Method: message.Method,
					Params: prettyJSON(message.Params),
				})
			}
			continue
		}
		if correlated {
			gotID, ok := rpcIDKey(message.ID)
			if !ok || gotID != wantID || found {
				continue
			}
		}
		if message.Error != nil {
			found = true
			out.RPCErrorCode = message.Error.Code
			out.RPCErrorMessage = message.Error.Message
			out.RPCErrorData = prettyJSON(message.Error.Data)
			continue
		}
		if len(message.Result) > 0 {
			found = true
			applyResult(out, req, message.Result)
		}
	}

	if !found && out.Error == "" {
		if correlated {
			out.Error = "the server's answer did not contain the expected JSON-RPC response id"
			return
		}
		if strings.TrimSpace(body) == "" {
			out.Error = "the server answered with an empty body rather than a JSON-RPC response"
			return
		}
		out.Error = "the server's answer is not a JSON-RPC response"
	}
}

func responseContentType(headers []KeyValue) string {
	for _, header := range headers {
		if strings.EqualFold(header.Key, "Content-Type") {
			return header.Value
		}
	}
	return ""
}

func setResponseTruncated(out *MCPResponse) {
	total := max(out.HTTP.BodyTotalBytes, int64(len(out.HTTP.Body)))
	out.HTTP.BodyTotalBytes = total
	out.HTTP.BodyTruncated = true
	if int64(len(out.HTTP.Body)) > MaxResponseBodyBytes {
		out.HTTP.Body = out.HTTP.Body[:MaxResponseBodyBytes]
	}
	out.HTTP.Error = "response truncated: the MCP response size limit was exceeded"
	out.Error = out.HTTP.Error
}

// DecodeResponse decodes HTTP JSON or SSE frames and newline-delimited stdio messages without performing I/O.
// When expectedID is supplied, only the response with that JSON-RPC id is applied;
// notifications are still collected. The optional form keeps the original three-argument API.
func DecodeResponse(req HTTPRequest, httpResponse HTTPResponse, warnings []string, expectedID ...any) MCPResponse {
	out := MCPResponse{
		HTTP:            httpResponse,
		Warnings:        warnings,
		ProtocolVersion: protocolVersion(req),
		Stderr:          httpResponse.Stderr,
	}
	if httpResponse.Error != "" {
		out.Error = httpResponse.Error
		return NormalizeMCPResponse(out)
	}
	if httpResponse.BodyTruncated || int64(len(httpResponse.Body)) > MaxResponseBodyBytes {
		setResponseTruncated(&out)
		return NormalizeMCPResponse(out)
	}
	decodeBody(&out, req, responseContentType(httpResponse.Headers), httpResponse.Body, expectedID...)
	return NormalizeMCPResponse(out)
}
