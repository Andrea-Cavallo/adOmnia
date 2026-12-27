package agentmode

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

const (
	// ToolListRequests lists request metadata in the thread's collection.
	ToolListRequests = "collection_list_requests"
	// ToolGetRequest returns credential-free details of one saved request.
	ToolGetRequest = "collection_get_request"
	// ToolListEnvironments lists environment and variable names without values.
	ToolListEnvironments = "collection_list_environments"
	// ToolRunRequest executes one saved safe-method request.
	ToolRunRequest = "run_request"
	// ToolSendRequest executes one scoped safe-method ad-hoc request.
	ToolSendRequest = "send_request"
)

var (
	// ErrToolScope reports a snapshot or call outside the owning thread scope.
	ErrToolScope = errors.New("agent tool scope mismatch")
	// ErrDestinationDenied reports a failed workspace or thread destination check.
	ErrDestinationDenied = errors.New("agent tool destination denied")
)

// WorkspaceSnapshot is a process-local, scope-bound collection load result.
// It is never serialized: collection records can contain credentials.
type WorkspaceSnapshot struct {
	Ref            ThreadRef                  `json:"-"`
	CollectionRef  string                     `json:"-"`
	Collection     collectionfs.Collection    `json:"-"`
	Environments   []collectionfs.Environment `json:"-"`
	WorkspaceHosts []string                   `json:"-"`
}

// WorkspaceSource loads the collection selected by already-validated thread
// metadata. Implementations must apply the same workspace scope and must not
// accept a path or collection ID from tool arguments.
type WorkspaceSource interface {
	LoadWorkspace(ctx context.Context, ref ThreadRef, thread Thread) (WorkspaceSnapshot, error)
}

// ToolRequestPreparer builds one safe request and returns any resolved secret
// values for redaction. The default uses requestcontract and rejects secret
// markers. A parent can inject adOmnia's secret-aware pipeline without giving
// the bridge permission to bypass final method and destination checks.
type ToolRequestPreparer interface {
	PrepareToolRequest(ctx context.Context, ref ThreadRef, request requestcontract.Request, variables map[string]string) (httpexec.HTTPExecRequest, []string, error)
}

// ToolBridgeConfig wires scoped workspace and request preparation. Transport is
// optional; the default applies adOmnia proxy, CA and offline policy.
type ToolBridgeConfig struct {
	History   *History
	Workspace WorkspaceSource
	Prepare   ToolRequestPreparer
	Transport http.RoundTripper
}

// ScopedToolBridge exposes collection inspection and safe-method HTTP calls.
// It contains no write, process, git, browser or credential-disclosure operation.
type ScopedToolBridge struct {
	history   *History
	workspace WorkspaceSource
	prepare   ToolRequestPreparer
	http      *httpAdapter
	workers   *workerGroup
}

// NewScopedToolBridge constructs a read-only bridge with fail-closed scope checks.
func NewScopedToolBridge(config ToolBridgeConfig) (*ScopedToolBridge, error) {
	if config.Workspace == nil {
		return nil, errors.New("agent workspace source is required")
	}
	history := config.History
	if history == nil {
		history = &History{}
	}
	prepare := config.Prepare
	if prepare == nil {
		prepare = contractToolPreparer{}
	}
	return &ScopedToolBridge{
		history: history, workspace: config.Workspace, prepare: prepare,
		http: newHTTPAdapter("agent-mode", config.Transport), workers: newWorkerGroup(),
	}, nil
}

// ListTools returns the fixed read-only contract after validating thread scope.
func (b *ScopedToolBridge) ListTools(ctx context.Context, ref ThreadRef) ([]ToolDefinition, error) {
	if b == nil || b.workers == nil {
		return nil, errors.New("agent tool bridge is not configured")
	}
	callCtx, done, err := b.workers.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	if _, err := b.thread(callCtx, ref); err != nil {
		return nil, err
	}
	return scopedToolDefinitions(), nil
}

// CallTool dispatches one call inside the scope loaded from History. Provider
// supplied Ref and TurnID values are never trusted without normalization.
func (b *ScopedToolBridge) CallTool(ctx context.Context, call ToolCall) (result ToolResult, err error) {
	redactor := newAdapterRedactor(nil)
	defer func() {
		if err == nil {
			return
		}
		err = redactedAdapterError(redactor, err)
		result = ToolResult{Text: err.Error(), IsError: true}
	}()
	if b == nil || b.workers == nil {
		return ToolResult{}, errors.New("agent tool bridge is not configured")
	}
	callCtx, done, err := b.workers.begin(ctx)
	if err != nil {
		return ToolResult{}, err
	}
	defer done()
	ref, err := prepareRef(call.Ref)
	if err != nil {
		return ToolResult{}, err
	}
	if strings.TrimSpace(call.TurnID) == "" {
		return ToolResult{}, errors.New("agent tool turn id is required")
	}
	if _, err := normalizeTurnID(call.TurnID); err != nil {
		return ToolResult{}, err
	}
	thread, err := b.thread(callCtx, ref)
	if err != nil {
		return ToolResult{}, err
	}
	view, err := b.loadWorkspace(callCtx, ref, thread)
	if err == nil {
		redactor = view.redactor
	}
	if err != nil {
		return ToolResult{}, err
	}
	switch call.Name {
	case ToolListRequests:
		return view.listRequests(), nil
	case ToolGetRequest:
		return view.getRequest(call.Input)
	case ToolListEnvironments:
		return view.listEnvironments(), nil
	case ToolRunRequest:
		return b.runSavedRequest(callCtx, view, call.Input)
	case ToolSendRequest:
		return b.sendAdHocRequest(callCtx, view, call.Input)
	default:
		return ToolResult{}, fmt.Errorf("unknown read-only tool %q", call.Name)
	}
}

func (b *ScopedToolBridge) thread(ctx context.Context, ref ThreadRef) (Thread, error) {
	normalized, err := prepareRef(ref)
	if err != nil {
		return Thread{}, err
	}
	if err := ctx.Err(); err != nil {
		return Thread{}, err
	}
	thread, err := b.history.Thread(normalized)
	if err != nil {
		return Thread{}, err
	}
	if thread.ArchivedAt != 0 {
		return Thread{}, ErrThreadArchived
	}
	return thread, nil
}

// Close cancels workspace and HTTP work, releases transport resources and waits.
func (b *ScopedToolBridge) Close() error {
	if b == nil || b.workers == nil {
		return nil
	}
	return b.workers.close(b.http.Close)
}

func scopedToolDefinitions() []ToolDefinition {
	empty := `{"type":"object","properties":{},"additionalProperties":false}`
	variables := `"variables":{"type":"object","additionalProperties":{"type":"string"}}`
	return []ToolDefinition{
		{Name: ToolListRequests, Description: "List saved request IDs, names, methods, URLs and folders in this thread's collection.", InputSchema: empty},
		{Name: ToolGetRequest, Description: "Read credential-free metadata for one saved request. Secret values and scripts are never returned.", InputSchema: `{"type":"object","properties":{"requestId":{"type":"string"}},"required":["requestId"],"additionalProperties":false}`},
		{Name: ToolListEnvironments, Description: "List environment names and variable names without returning any variable values.", InputSchema: empty},
		{Name: ToolRunRequest, Description: "Run one saved GET, HEAD or OPTIONS request after workspace and thread host checks. Saved scripts and unsafe methods are refused.", InputSchema: `{"type":"object","properties":{"requestId":{"type":"string"},` + variables + `},"required":["requestId"],"additionalProperties":false}`},
		{Name: ToolSendRequest, Description: "Send one ad-hoc GET, HEAD or OPTIONS request only to a host used by this workspace and allowed by this thread. Credentials, secret overrides and redirects are refused.", InputSchema: `{"type":"object","properties":{"url":{"type":"string"},"method":{"type":"string"},"headers":{"type":"object","additionalProperties":{"type":"string"}},"body":{"type":"string"},` + variables + `},"required":["url"],"additionalProperties":false}`},
	}
}
