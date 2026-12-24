// Package remotessh hosts the headless Code Studio RPC boundary.
package remotessh

import (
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
// Each name is the same method on codestudio.Service.
var SessionMethods = []string{
	"ListDirectory", "OpenDocument", "SaveDocument", "CheckDocument", "CloseDocument", "CloseSession",
	"GetSessionView", "SaveSessionView", "ListRecoveredBuffers", "ListRuns", "HasActiveRuns", "ListRunConfigurations", "WatcherStatus",
	// Explorer (P2.1): the root is enforced on the server by codestudio's os.Root-backed file ops.
	"CreateFiles", "CreateDirectory", "MovePath", "DuplicatePath", "DeletePath", "ReadFileDataURL",
	// Find in Files (P2.3): the job runs on the server and streams search.* events.
	"StartProjectSearch", "CancelProjectSearch", "SearchProject",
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
	// Breakpoints (P2.8): kept per session on the server; the debugger that uses them comes with P4.1.
	"ListBreakpoints", "SetBreakpoints",
	// Git (P2.7): runs on the server with its credentials, only in a trusted folder. RepoGit carries the
	// repository operations of the Git panel (RepoGitMethods).
	"VCSStatus", "VCSSelectRepository", "VCSFileAtRevision", "VCSWorkingDiff", "VCSFileHistory", "VCSLineHistory",
	"VCSBlame", "VCSChangedSymbols", "VCSPatchLines", "VCSCommitFiles", "VCSCheckout", "VCSStage", "VCSRevert",
	"VCSPull", "VCSPush", "RepoGit",
}

// helperMethods are called by the desktop itself, outside a session.
var helperMethods = []string{"GetCapabilities", "ListSessions", "OpenProject", "RestoreRunConfigurations"}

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
	value := reflect.ValueOf(service)
	for _, name := range append(slices.Clone(SessionMethods), helperMethods...) {
		if methods[name].IsValid() {
			continue // not a Service method
		}
		method := value.MethodByName(name)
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
	result, err := callMethod(ctx, fn, call.Args)
	if err != nil {
		return nil, err
	}
	// JSON v2 encodes nil slices as [], including nested result fields.
	// Linux file names and program output need not be UTF-8: invalid bytes become U+FFFD.
	return json.Marshal(result, jsontext.AllowInvalidUTF8(true))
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
