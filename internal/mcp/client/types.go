package client

const (
	// DefaultProtocolVersion is the stateless MCP revision used when a request does not select one.
	DefaultProtocolVersion = "2026-07-28"
	// TransportHTTP identifies the Streamable HTTP transport. The empty transport retains this default.
	TransportHTTP = "http"
	// TransportStdio identifies a newline-delimited JSON-RPC child process.
	TransportStdio = "stdio"
)

// StdioConfig describes one authorized MCP child process. Env contains explicit
// overrides only; the transport filters the inherited environment separately.
type StdioConfig struct {
	Transport        string           `json:"transport,omitempty"`
	SessionID        string           `json:"sessionId"`
	Command          string           `json:"command"`
	Args             []string         `json:"args,omitempty"`
	Env              StdioEnvironment `json:"env,omitempty"`
	WorkingDirectory string           `json:"workingDirectory,omitempty"`
}

// StdioEnvironment accepts either a JSON object or the historical KEY=VALUE array.
type StdioEnvironment map[string]string

// KeyValue is one enabled or disabled HTTP header or form row.
type KeyValue struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Enabled     bool   `json:"enabled"`
	IsFile      bool   `json:"isFile"`
	FileName    string `json:"fileName"`
	ContentType string `json:"contentType"`
}

// ClientInfo identifies the application in MCP request metadata. Version is required when preparing an envelope.
type ClientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// HTTPRequest carries a portable MCP call and its HTTP settings. Client, secret,
// and process values are local-only. Optional runtime fields are omitted when empty,
// preserving the original JSON representation for existing callers.
type HTTPRequest struct {
	Method       string     `json:"method"`
	URL          string     `json:"url"`
	Headers      []KeyValue `json:"headers"`
	BodyType     string     `json:"bodyType"`
	Body         string     `json:"body"`
	BodyFilePath string     `json:"bodyFilePath"`
	FormData     []KeyValue `json:"formData"`
	Client       ClientInfo `json:"-"`

	RequestID               string   `json:"requestId,omitempty"`
	WorkspaceID             string   `json:"workspaceId,omitempty"`
	TimeoutMs               int      `json:"timeoutMs,omitempty"`
	SecretEnvironmentValues []string `json:"-"`

	MCPProtocolVersion string `json:"mcpProtocolVersion"`
	MCPMethod          string `json:"mcpMethod"`
	MCPName            string `json:"mcpName"`
	MCPArguments       string `json:"mcpArguments"`
	MCPCursor          string `json:"mcpCursor"`
	MCPInputResponses  string `json:"mcpInputResponses"`
	MCPRequestState    string `json:"mcpRequestState"`
	MCPInputSchema     string `json:"mcpInputSchema"`
	MCPOutputSchema    string `json:"mcpOutputSchema"`

	// Transport and Stdio are local runtime settings. In particular, Env must
	// never appear in portable request JSON or logs.
	Transport string       `json:"-"`
	Stdio     *StdioConfig `json:"-"`
}

// HTTPResponse is the transport metadata needed by the portable response decoder.
type HTTPResponse struct {
	StatusCode     int        `json:"statusCode"`
	Status         string     `json:"status"`
	Headers        []KeyValue `json:"headers"`
	Body           string     `json:"body"`
	Size           int64      `json:"size"`
	Error          string     `json:"error,omitempty"`
	BodyTruncated  bool       `json:"bodyTruncated,omitempty"`
	BodyTotalBytes int64      `json:"bodyTotalBytes,omitempty"`
	Stderr         string     `json:"-"`
}

// MCPTool describes a tool returned by tools/list. Schemas and annotations retain their JSON representation.
type MCPTool struct {
	Name         string `json:"name"`
	Title        string `json:"title,omitempty"`
	Description  string `json:"description,omitempty"`
	InputSchema  string `json:"inputSchema,omitempty"`
	OutputSchema string `json:"outputSchema,omitempty"`
	Annotations  string `json:"annotations,omitempty"`
	Rejected     string `json:"rejected,omitempty"`
}

// MCPResource describes a resource returned by resources/list.
type MCPResource struct {
	URI         string `json:"uri"`
	Name        string `json:"name,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// MCPPrompt describes a prompt returned by prompts/list. Arguments retains the JSON array representation.
type MCPPrompt struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Arguments   string `json:"arguments,omitempty"`
}

// MCPContent is one text, image, audio, or resource content block.
type MCPContent struct {
	Type        string `json:"type"`
	Text        string `json:"text,omitempty"`
	Data        string `json:"data,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
	URI         string `json:"uri,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

// MCPNotification is a server notification received before or alongside a JSON-RPC response.
type MCPNotification struct {
	Method string `json:"method"`
	Params string `json:"params,omitempty"`
}

// MCPResponse is the decoded result of an MCP call together with its transport metadata.
type MCPResponse struct {
	HTTP HTTPResponse `json:"http"`

	ServerName        string   `json:"serverName,omitempty"`
	ServerVersion     string   `json:"serverVersion,omitempty"`
	Instructions      string   `json:"instructions,omitempty"`
	ProtocolVersion   string   `json:"protocolVersion,omitempty"`
	SupportedVersions []string `json:"supportedVersions"`
	Capabilities      []string `json:"capabilities"`

	ResultType        string        `json:"resultType,omitempty"`
	Result            string        `json:"result,omitempty"`
	Content           []MCPContent  `json:"content"`
	StructuredContent string        `json:"structuredContent,omitempty"`
	IsError           bool          `json:"isError,omitempty"`
	Tools             []MCPTool     `json:"tools"`
	Resources         []MCPResource `json:"resources"`
	Prompts           []MCPPrompt   `json:"prompts"`
	NextCursor        string        `json:"nextCursor,omitempty"`
	TTLMs             int64         `json:"ttlMs,omitempty"`
	CacheScope        string        `json:"cacheScope,omitempty"`

	InputRequests string `json:"inputRequests,omitempty"`
	RequestState  string `json:"requestState,omitempty"`

	Notifications []MCPNotification `json:"notifications"`

	RPCErrorCode    int    `json:"rpcErrorCode,omitempty"`
	RPCErrorMessage string `json:"rpcErrorMessage,omitempty"`
	RPCErrorData    string `json:"rpcErrorData,omitempty"`

	Warnings []string `json:"warnings"`
	Error    string   `json:"error,omitempty"`

	Stderr string `json:"stderr,omitempty"`
}

// NormalizeMCPResponse makes every collection field non-nil so its JSON representation is always an array.
func NormalizeMCPResponse(r MCPResponse) MCPResponse {
	if r.SupportedVersions == nil {
		r.SupportedVersions = []string{}
	}
	if r.Capabilities == nil {
		r.Capabilities = []string{}
	}
	if r.Content == nil {
		r.Content = []MCPContent{}
	}
	if r.Tools == nil {
		r.Tools = []MCPTool{}
	}
	if r.Resources == nil {
		r.Resources = []MCPResource{}
	}
	if r.Prompts == nil {
		r.Prompts = []MCPPrompt{}
	}
	if r.Notifications == nil {
		r.Notifications = []MCPNotification{}
	}
	if r.Warnings == nil {
		r.Warnings = []string{}
	}
	r.HTTP.Headers = normalizeKeyValues(r.HTTP.Headers)
	return r
}

func normalizeKeyValues(rows []KeyValue) []KeyValue {
	if rows == nil {
		return []KeyValue{}
	}
	return rows
}
