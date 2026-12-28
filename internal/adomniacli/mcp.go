package adomniacli

import (
	"bufio"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/eclipsepde"
	"github.com/Andrea-Cavallo/adOmnia/internal/flowintel"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/kafka"
	"github.com/Andrea-Cavallo/adOmnia/internal/mock"
)

// Revisions of the protocol this server understands, newest first. The client's requested
// version is echoed when known, otherwise the newest is offered and the client decides.
var mcpProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

const mcpServerInstructions = "adOmnia exposes local API collections and Code Studio project routes: generate collections from statically detected routes; create, update and delete requests and environments; run tests with saved variables; and drive a local mock server. It also plans and runs the build of a project with the same language adapters as the IDE (project_build_plan, project_build), using the project wrapper or the tool on PATH. It analyzes and edits Code Studio workspaces: OSGi/PDE bundles, the active target platform, dependency resolution and impact (osgi_*), plus reading and writing files inside the project (workspace_*; writes need --write). With the desktop running, ide_* tools open files, start tests, control its debugger, read run/debug logs and query saved SQL connections in a read-only transaction. Before external agent edits call ide_review_begin, and always call ide_review_end afterward to publish the diff in the desktop review. IDE operations honor project AI policy and tooling authorization; execution and database access require --write. Source is parsed and never executed by route scans. Secrets in requests and environments are always masked in responses."

// JSON-RPC error codes.
const (
	rpcParseError     = -32700
	rpcInvalidRequest = -32600
	rpcMethodNotFound = -32601
	rpcInvalidParams  = -32602
	// rpcServerNotInitialized: a request other than initialize/ping before the handshake succeeded.
	rpcServerNotInitialized = -32002
)

type mcpRPC struct {
	JSONRPC string            `json:"jsonrpc"`
	ID      jsonv1.RawMessage `json:"id"`
	Method  string            `json:"method"`
	Params  jsonv1.RawMessage `json:"params"`
}

type mcpError struct {
	Code    int
	Message string
}

func (e *mcpError) Error() string { return e.Message }

func invalidParams(format string, args ...any) *mcpError {
	return &mcpError{rpcInvalidParams, fmt.Sprintf(format, args...)}
}

// MCP serves adOmnia's collections and mock server to an AI agent over stdio
// (`adomnia mcp [collection-folder]`). Everything stays on this machine: the mock
// runs inside this process, the collection is read from disk.
func MCP(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	defaultFolder := ""
	workspace := ""
	readOnly := false
	denied := ""
	compact := false
	agent := ""
	allowWrite := os.Getenv("ADOMNIA_MCP_WRITE") == "1"
	positional := []string{}
	for index := 1; index < len(args); index++ {
		argument := strings.TrimSpace(args[index])
		switch {
		case argument == "--write":
			allowWrite = true
		case argument == "--read-only":
			readOnly = true // wins over --write and over an inherited ADOMNIA_MCP_WRITE
		case argument == "--workspace" && index+1 < len(args):
			index++
			workspace = args[index]
		case strings.HasPrefix(argument, "--workspace="):
			workspace = strings.TrimPrefix(argument, "--workspace=")
		case strings.HasPrefix(argument, "--deny="):
			denied = strings.TrimPrefix(argument, "--deny=")
		case argument == "--compact":
			compact = true
		case strings.HasPrefix(argument, "--agent="):
			agent = strings.TrimPrefix(argument, "--agent=")
		case strings.HasPrefix(argument, "--"):
			// Unknown flags are ignored: an old client keeps working.
		default:
			positional = append(positional, argument)
		}
	}
	denies, err := parseDeniedGroups(denied)
	if err != nil {
		fmt.Fprintf(stderr, "adomnia mcp: %v\n", err)
		return 2
	}
	if len(positional) > 0 {
		defaultFolder = positional[0]
	}
	if workspace == "" {
		workspace = defaultFolder
	}
	server := &mcpServer{defaultFolder: defaultFolder, workspace: workspace, allowWrite: allowWrite && !readOnly, denied: denies, compact: compact, mux: http.NewServeMux(), osgiReports: map[string]*eclipsepde.ExplorerReport{}, runtimes: map[string]*osgiRuntimeProcess{}, flowIndexes: map[string]*flowintel.Index{}}
	defer server.stopAllRuntimes()
	if agent != "" {
		server.activity = newActivityReporter(agent, workspace)
		go server.activity.run()
		defer server.activity.close()
	}
	mock.RegisterHandlers(server.mux)
	kafka.RegisterHandlers(server.mux)
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		// Windows shells (PowerShell's UTF-8 encoding) can prefix the stream with a BOM.
		line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
		if line == "" {
			continue
		}
		reply, ok := server.respond([]byte(line), stderr)
		if !ok {
			continue
		}
		if err := jsonutil.MarshalWrite(stdout, reply); err != nil {
			return 1
		}
		// Il trasporto stdio di MCP è delimitato da newline: encoding/json/v2 non termina il
		// messaggio con \n come faceva l'Encoder v1, senza separatore le risposte si unirebbero.
		if _, err := io.WriteString(stdout, "\n"); err != nil {
			return 1
		}
	}
	// EOF ends the session cleanly; anything else (a line over 16 MiB, a broken pipe) is reported.
	if err := scanner.Err(); err != nil {
		fmt.Fprintf(stderr, "adomnia mcp: reading stdin: %v\n", err)
		return 1
	}
	return 0
}

// respond handles one message; ok is false for notifications, which get no reply.
func (s *mcpServer) respond(line []byte, stderr io.Writer) (map[string]any, bool) {
	var request mcpRPC
	if err := json.Unmarshal(line, &request); err != nil {
		fmt.Fprintf(stderr, "adomnia mcp: bad message: %v\n", err)
		return mcpErrorReply(jsonv1.RawMessage("null"), rpcParseError, "parse error"), true
	}
	if len(request.ID) == 0 { // notification (initialized, cancelled…)
		return nil, false
	}
	if request.Method == "" {
		return mcpErrorReply(request.ID, rpcInvalidRequest, "invalid request: method is required"), true
	}
	// MCP lifecycle: before a successful initialize only initialize and ping are served.
	if !s.initialized && request.Method != "initialize" && request.Method != "ping" {
		return mcpErrorReply(request.ID, rpcServerNotInitialized, "server not initialized: send initialize first"), true
	}
	result, err := s.handle(request)
	if err == nil && request.Method == "initialize" {
		s.initialized = true
		if s.activity != nil {
			s.activity.push(s.activity.event(s.activity.prefix+"-start", "", "connected", time.Now(), nil))
		}
	}
	if err != nil {
		return mcpErrorReply(request.ID, err.Code, err.Message), true
	}
	return map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}, true
}

func mcpErrorReply(id jsonv1.RawMessage, code int, message string) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}}
}

type mcpServer struct {
	initialized   bool
	defaultFolder string
	workspace     string
	allowWrite    bool
	denied        map[string]bool // tool groups refused with --deny
	compact       bool            // --compact: list only the essential tools
	filesMu       sync.Mutex
	readFiles     map[string]string // path to the SHA-256 this agent last saw
	mux           *http.ServeMux
	writeMu       sync.Mutex
	workspaceMu   sync.Mutex
	osgiReports   map[string]*eclipsepde.ExplorerReport
	runtimeMu     sync.Mutex
	runtimes      map[string]*osgiRuntimeProcess
	flowMu        sync.Mutex
	flowIndexes   map[string]*flowintel.Index
	activity      *activityReporter // nil without --agent
}

func (s *mcpServer) handle(request mcpRPC) (any, *mcpError) {
	switch request.Method {
	case "initialize":
		return s.initialize(request.Params)
	case "ping", "logging/setLevel":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": s.listedTools(mcpTools())}, nil
	case "tools/call":
		return s.toolsCall(request.Params)
	case "resources/list":
		return s.resourcesList(request.Params)
	case "resources/templates/list":
		return map[string]any{"resourceTemplates": mcpResourceTemplates()}, nil
	case "resources/read":
		return s.resourcesRead(request.Params)
	case "prompts/list":
		return map[string]any{"prompts": mcpPrompts()}, nil
	case "prompts/get":
		return s.promptsGet(request.Params)
	}
	return nil, &mcpError{rpcMethodNotFound, "method not found: " + request.Method}
}

func (s *mcpServer) initialize(raw jsonv1.RawMessage) (map[string]any, *mcpError) {
	var params struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, &mcpError{rpcInvalidParams, "invalid initialize params: " + err.Error()}
		}
	}
	version := mcpProtocolVersions[0]
	for _, supported := range mcpProtocolVersions {
		if supported == params.ProtocolVersion {
			version = supported
		}
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities": map[string]any{
			"tools":     map[string]any{"listChanged": false},
			"resources": map[string]any{"subscribe": false, "listChanged": false},
			"prompts":   map[string]any{"listChanged": false},
			"logging":   map[string]any{},
		},
		"serverInfo":   map[string]any{"name": "adomnia", "title": "adOmnia", "version": "1"},
		"instructions": mcpServerInstructions,
	}, nil
}

func (s *mcpServer) toolsCall(raw jsonv1.RawMessage) (any, *mcpError) {
	var call struct {
		Name      string            `json:"name"`
		Arguments jsonv1.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &call); err != nil || call.Name == "" {
		return nil, invalidParams("tools/call needs a tool name")
	}
	if !mcpKnownTool(call.Name) {
		return nil, invalidParams("unknown tool %q", call.Name)
	}
	report := s.activity.begin(call.Name, call.Arguments)
	if err := s.checkDenied(call.Name); err != nil {
		report(err.Error(), err)
		return map[string]any{"content": []map[string]string{{"type": "text", "text": err.Error()}}, "isError": true}, nil
	}
	text, err := s.callTool(call.Name, call.Arguments)
	if err != nil {
		text = err.Error()
	}
	report(text, err)
	return map[string]any{"content": []map[string]string{{"type": "text", "text": text}}, "isError": err != nil}, nil
}

// loadCollection reads the collection folder: the requested one, else the server default, else ".".
func (s *mcpServer) loadCollection(requested string) (collectionfs.Collection, string, error) {
	folder := strings.TrimSpace(requested)
	if folder == "" {
		folder = s.defaultFolder
	}
	if folder == "" {
		folder = "."
	}
	folder, err := filepath.Abs(folder)
	if err != nil {
		return collectionfs.Collection{}, "", err
	}
	collection, err := collectionfs.ImportCollection(folder)
	if err != nil {
		return collectionfs.Collection{}, "", fmt.Errorf("no adOmnia collection in %s (export one with Export to folder): %w", folder, err)
	}
	return collection, folder, nil
}

func jsonText(value any) (string, error) {
	data, err := jsonutil.Marshal(value, jsontext.WithIndent("  "))
	return string(data), err
}
