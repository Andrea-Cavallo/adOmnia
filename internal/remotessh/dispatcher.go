// Package remotessh hosts the headless Code Studio RPC boundary.
package remotessh

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"reflect"
	"slices"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

// MemoryStore keeps helper persistence private to this process.
type MemoryStore struct {
	mu   sync.Mutex
	data []byte
}

// Load returns an independent snapshot.
func (s *MemoryStore) Load() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.data...), nil
}

// Save retains an independent snapshot.
func (s *MemoryStore) Save(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = append([]byte(nil), data...)
	return nil
}

// SessionMethods are the GoIDE methods a remote session may call; the first argument (or its
// sessionId field) is the session. The desktop refuses every other name before it reaches the wire.
// Each name is the same method on codestudio.Service, except those in ServiceNames.
var SessionMethods = slices.Concat([]string{
	"ListDirectory", "OpenDocument", "SaveDocument", "CheckDocument", "CloseDocument", "CloseSession",
	"GetSessionView", "SaveSessionView", "ListRecoveredBuffers", "ListRuns", "HasActiveRuns", "ListRunConfigurations", "WatcherStatus",
	// Explorer (P2.1): the root is enforced on the server by codestudio's os.Root-backed file ops.
	"CreateFiles", "CreateDirectory", "MovePath", "DuplicatePath", "DeletePath", "ReadFileDataURL",
	// Texts over the editor limit: read-only, one bounded block per request.
	"ScanLargeFile", "ReadLargeFile",
	// Find in Files (P2.3): the job runs on the server and streams search.* events.
	// Quick Open keeps its file index in the helper's memory: no file list of the server is cached here (P5.4).
	"StartProjectSearch", "CancelProjectSearch", "SearchProject", "QuickOpen",
	// Terminals (P2.4): PTYs on the server, only in a project the user trusted on the desktop. The calls
	// that name a terminal carry its desktop id, <session>~<helper terminal id>, as first argument.
	"SetToolAuthorization", "ListTerminalProfiles", "OpenTerminal", "ListTerminals", "HasActiveTerminals",
	"WriteTerminal", "ResizeTerminal", "RenameTerminal", "CloseTerminal",
	// Tools (P2.5): installs run on the server, in ~/.adomnia-server, after the user confirmed the command.
	"InstallGopls", "InstallDelve", "ListToolchainReleases", "InstallToolchain",
	// Build, run and test (P2.6): processes on the server. A run id carries its session like a terminal id.
	"StartRun", "StopRun", "RestartRun", "WriteRunInput", "ForgetRun", "ListRunTargets", "GetRunSuggestions",
	"StartConfiguredRun", "StartConfiguredBuild", "SaveRunConfiguration", "DuplicateRunConfiguration",
	"RenameRunConfiguration", "ReorderRunConfigurations", "DeleteRunConfiguration",
	"StartTests", "GetTestRun", "GetTestOutput", "ListTestRuns", "AffectedTestPackages",
	// Breakpoints (P2.8, P4.1): kept per session on the server, and on the desktop for the next helper.
	"ListBreakpoints", "SetBreakpoints", "ListFunctionBreakpoints", "SetFunctionBreakpoints",
	"ListExceptionBreakpoints", "SetExceptionBreakpoints",
	// Go debugger (P4.1): Delve of the server, started only in a trusted project. It listens on the loopback of
	// the server for the helper alone. A debug id carries its session like a terminal id.
	"DetectDelve", "StartDebug", "StopDebug", "ListDebugSessions", "DebugStep", "DebugRunToCursor", "DebugThreads",
	"DebugStackTrace", "DebugGoroutines", "DebugGoroutineCreation", "DebugPendingDefers", "DebugScopes",
	"DebugVariables", "DebugEvaluate", "DebugReadMemory", "DebugShowRegisters", "DebugDisassemble",
	// Go code intelligence (P3.1): gopls of the server, started only in a trusted project.
	"DetectGopls", "StartLanguageServer", "RestartLanguageServer", "StartAutomaticLanguageServer",
	"RestartAutomaticLanguageServer", "StopLanguageServer", "GetLanguageServerStatus", "GetLanguageServerLog",
	"UpdateDocumentBuffer", "OpenExternalDocument", "ListExternalDirectory", "Completion", "Hover", "SignatureHelp",
	"Locations", "DocumentSymbols", "WorkspaceSymbols", "FormatDocument", "CodeActions", "ResolveCodeAction",
	"OrganizeImports", "SemanticTokens", "InlayHints", "DocumentHighlights", "RecursiveCalls", "PrepareHierarchy",
	"ExpandHierarchy", "HierarchyPreview", "QuickDefinition", "ImplementationMarkers",
	// Refactorings (P3.2): they only compute a change; the desktop previews it and applies it to the buffers.
	"PrepareRename", "Rename", "ChangeSignature", "MoveSymbol",
	// Git (P2.7): runs on the server with its credentials, only in a trusted folder. RepoGit carries the
	// repository operations of the Git panel (RepoGitMethods).
	"VCSStatus", "VCSSelectRepository", "VCSFileAtRevision", "VCSWorkingDiff", "VCSFileHistory", "VCSLineHistory",
	"VCSBlame", "VCSChangedSymbols", "VCSPatchLines", "VCSCommitFiles", "VCSCheckout", "VCSStage", "VCSRevert",
	"VCSPull", "VCSPush", "RepoGit",
	// Developer Context (P6.7): the server parses its own sources, the desktop gets the entities.
	"DevContextSnapshot", "DevContextStale", "DevContextFile",
}, languageToolMethods)

// ServiceNames maps the GoIDE bindings whose codestudio.Service method has another name.
var ServiceNames = map[string]string{
	"StartLanguageServer": "StartLanguageServerFromUser", "RestartLanguageServer": "RestartLanguageServerFromUser",
	"StartAutomaticLanguageServer": "StartLanguageServer", "RestartAutomaticLanguageServer": "RestartLanguageServer",
	"GetLanguageServerStatus": "LanguageServerStatus", "GetLanguageServerLog": "LanguageServerLog",
}

// needsToolchain are the methods that use GOPATH, GOROOT or the module cache, unknown to a new helper.
var needsToolchain = map[string]bool{
	"DetectGopls": true, "StartLanguageServer": true, "RestartLanguageServer": true, "StartAutomaticLanguageServer": true,
	"RestartAutomaticLanguageServer": true, "OpenExternalDocument": true, "ListExternalDirectory": true,
	"MoveSymbol": true, "DetectDelve": true, "StartDebug": true,
}

// helperMethods are called by the desktop itself, outside a session.
var helperMethods = []string{"GetCapabilities", "ListSessions", "OpenProject", "RestoreRunConfigurations"}

// SavedDocument is the answer of SaveDocument on the wire. The file normally holds exactly what the desktop just
// sent: ContentAsSent says so instead of sending it back.
type SavedDocument struct {
	codestudio.OpenDocument
	ContentAsSent bool `json:"contentAsSent,omitzero"`
}

// Dispatcher exposes a fixed allowlist, looked up by name; never the whole exported method set.
type Dispatcher struct {
	methods map[string]reflect.Value
	tools   *toolbox
}

// NewDispatcher binds exactly SessionMethods, helperMethods, BrowseDirectory and the toolbox methods.
func NewDispatcher(service *codestudio.Service) *Dispatcher {
	service.RefuseRunTargets()
	methods := map[string]reflect.Value{"BrowseDirectory": reflect.ValueOf(BrowseDirectory)}
	tools := &toolbox{service: service, basePath: os.Getenv("PATH")}
	methods["RepoGit"] = reflect.ValueOf(tools.RepoGit)
	projects := newProjectContext(service)
	methods["DevContextSnapshot"] = reflect.ValueOf(projects.Snapshot)
	methods["DevContextStale"] = reflect.ValueOf(projects.Stale)
	methods["DevContextFile"] = reflect.ValueOf(projects.manager.ReadFile)
	methods["CloseSession"] = reflect.ValueOf(projects.CloseSession)
	methods["SaveDocument"] = reflect.ValueOf(func(sessionID, documentID, content, diskToken string, force bool) (SavedDocument, error) {
		saved, err := service.SaveDocument(sessionID, documentID, content, diskToken, force)
		if err != nil || saved.Content != content {
			return SavedDocument{OpenDocument: saved}, err
		}
		saved.Content = ""
		return SavedDocument{OpenDocument: saved, ContentAsSent: true}, nil
	})
	value := reflect.ValueOf(service)
	for _, name := range append(slices.Clone(SessionMethods), helperMethods...) {
		if methods[name].IsValid() {
			continue // not a Service method
		}
		method := value.MethodByName(cmp.Or(ServiceNames[name], name))
		if !method.IsValid() {
			panic("remotessh: allowlisted method missing on codestudio.Service: " + name)
		}
		methods[name] = method
	}
	methods["VCSStatus"] = reflect.ValueOf(tools.VCSStatus)
	methods["SetToolAuthorization"] = reflect.ValueOf(tools.SetToolAuthorization)
	methods["ConfigureServerTools"] = reflect.ValueOf(tools.ConfigureServerTools)
	methods["DetectServerTools"] = reflect.ValueOf(tools.DetectServerTools)
	return &Dispatcher{methods: methods, tools: tools}
}

// Invoke validates positional arguments before invoking a permitted method.
// Cancellation suppresses results; it stops methods that take a context, while synchronous
// Service file operations finish normally.
func (d *Dispatcher) Invoke(ctx context.Context, method string, payload jsontext.Value) (jsontext.Value, error) {
	fn, ok := d.methods[method]
	if !ok {
		return nil, &protocol.Failure{Code: "unsupported", Message: "method is not available in remote sessions"}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var call protocol.Call
	if err := json.Unmarshal(payload, &call); err != nil {
		return nil, &protocol.Failure{Code: "invalid_arguments", Message: "invalid call payload"}
	}
	if err := d.tools.trustedGit(method, call.Args); err != nil {
		return nil, err
	}
	if (needsToolchain[method] || languageTools[method]) && len(call.Args) > 0 {
		sessionID, err := sessionOf(call.Args[0])
		if err != nil {
			return nil, err
		}
		if err := d.tools.requireTrust(sessionID); err != nil {
			return nil, err // even reading the version of gopls runs it
		}
		if needsToolchain[method] {
			if err := d.tools.service.EnsureToolchain(sessionID); err != nil {
				return nil, err
			}
		}
	}
	result, err := callMethod(ctx, fn, call.Args)
	if err != nil {
		return nil, err
	}
	// JSON v2 encodes nil slices as [], including nested result fields.
	// Linux file names and program output need not be UTF-8: invalid bytes become U+FFFD.
	return json.Marshal(result, jsontext.AllowInvalidUTF8(true))
}

// sessionOf reads the session of a call: its first argument, or the sessionId field of a request.
func sessionOf(raw jsontext.Value) (string, error) {
	if raw.Kind() != '{' {
		var sessionID string
		err := unmarshalArg(raw, &sessionID)
		return sessionID, err
	}
	var request struct {
		SessionID string `json:"sessionId"`
	}
	err := unmarshalArg(raw, &request)
	return request.SessionID, err
}

func unmarshalArg(raw jsontext.Value, target any) error {
	if err := json.Unmarshal(raw, target); err != nil {
		return &protocol.Failure{Code: "invalid_arguments", Message: "argument type mismatch"}
	}
	return nil
}

// callMethod decodes positional arguments into the types of fn and returns its result, nil when it has none.
func callMethod(ctx context.Context, fn reflect.Value, raws []jsontext.Value) (any, error) {
	var args []reflect.Value
	if fn.Type().NumIn() > 0 && fn.Type().In(0) == reflect.TypeFor[context.Context]() {
		args = append(args, reflect.ValueOf(ctx)) // a cancel frame stops the work itself
	}
	if len(args)+len(raws) != fn.Type().NumIn() {
		return nil, &protocol.Failure{Code: "invalid_arguments", Message: "incorrect argument count"}
	}
	for _, raw := range raws {
		value := reflect.New(fn.Type().In(len(args)))
		if err := unmarshalArg(raw, value.Interface()); err != nil {
			return nil, err
		}
		args = append(args, value.Elem())
	}
	result := fn.Call(args)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(result) > 0 && result[len(result)-1].Type().Implements(reflect.TypeFor[error]()) {
		last := result[len(result)-1]
		if !last.IsNil() {
			return nil, last.Interface().(error)
		}
		result = result[:len(result)-1]
	}
	if len(result) == 0 {
		return nil, nil
	}
	return result[0].Interface(), nil
}
