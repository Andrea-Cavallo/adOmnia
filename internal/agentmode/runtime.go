package agentmode

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

const (
	defaultTurnSteps = 8
	maxTurnSteps     = 50
)

var (
	// ErrTurnInProgress rejects a second active turn for the same scoped thread.
	ErrTurnInProgress = errors.New("agent turn already in progress for this thread")
	// ErrApprovalDenied means the user or approval callback did not allow a tool call.
	ErrApprovalDenied = errors.New("agent tool call approval denied")
	// ErrBudgetExhausted identifies a token or request budget stop.
	ErrBudgetExhausted = errors.New("agent turn budget exhausted")
	// ErrProviderCall identifies a failed provider completion without exposing its raw response.
	ErrProviderCall = errors.New("agent provider call failed")
	// ErrToolCall identifies a failed or rejected read-only bridge call.
	ErrToolCall = errors.New("agent tool call failed")
	// ErrTurnStepLimit stops a provider that keeps requesting tool steps.
	ErrTurnStepLimit = errors.New("agent turn step limit exhausted")
)

// Provider completes one model step. Implementations own any streaming
// goroutines, must honor ctx, and must call emit synchronously before returning.
// The response is the authoritative step content; deltas are observational and
// text deltas are used only when the response has no text block.
type Provider interface {
	Complete(ctx context.Context, request ProviderRequest, emit DeltaCallback) (ProviderResponse, error)
}

// DeltaCallback receives one sanitized provider delta. Returning an error stops
// the turn when the provider propagates it or returns from its completion call.
type DeltaCallback func(delta StreamDelta) error

// ProviderRequest is the provider-neutral input for one completion step.
type ProviderRequest struct {
	ThreadID     string           `json:"chatId"`
	TurnID       string           `json:"turnId"`
	Step         int              `json:"step"`
	Model        string           `json:"model"`
	ConnectionID string           `json:"connectionId,omitempty"`
	SystemPrompt string           `json:"systemPrompt,omitempty"`
	Messages     []Message        `json:"messages"`
	Tools        []ToolDefinition `json:"tools"`
}

// ProviderResponse is untrusted provider output for one completion step.
type ProviderResponse struct {
	Blocks     []ContentBlock `json:"blocks"`
	StopReason string         `json:"stopReason,omitempty"`
	Usage      TokenUsage     `json:"usage"`
	HasUsage   bool           `json:"hasUsage"`
	Warnings   []string       `json:"warnings,omitempty"`
}

// StreamDelta is a provider-neutral streaming fragment. The runtime fills
// ThreadID, TurnID, and Step so one callback can safely serve concurrent threads.
type StreamDelta struct {
	ThreadID  string `json:"chatId"`
	TurnID    string `json:"turnId"`
	Step      int    `json:"step"`
	Index     int    `json:"index,omitempty"`
	Type      string `json:"type"`
	Text      string `json:"text,omitempty"`
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Input     string `json:"input,omitempty"`
	Signature string `json:"signature,omitempty"`
}

// ToolDefinition describes a non-mutating operation exposed by a ReadOnlyToolBridge.
type ToolDefinition struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	InputSchema string `json:"inputSchema,omitempty"`
}

// ToolCall is one provider-requested read-only operation. Ref and TurnID are
// filled by the runtime, never trusted from provider content.
type ToolCall struct {
	Ref    ThreadRef `json:"ref"`
	TurnID string    `json:"turnId"`
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Input  string    `json:"input"`
}

// ToolResult is untrusted output returned by a read-only bridge.
type ToolResult struct {
	Text    string `json:"text"`
	IsError bool   `json:"isError,omitempty"`
}

// ReadOnlyToolBridge exposes only non-mutating operations to the turn runtime.
// Implementations must not use this interface for writes, process launches, or
// credential disclosure. ListTools receives the owning ThreadRef, and CallTool
// receives the same scope in ToolCall.Ref. Both methods must honor ctx and return promptly.
type ReadOnlyToolBridge interface {
	ListTools(ctx context.Context, ref ThreadRef) ([]ToolDefinition, error)
	CallTool(ctx context.Context, call ToolCall) (ToolResult, error)
}

// ApprovalDecision is the wire-compatible decision returned by an ApprovalCallback.
type ApprovalDecision string

const (
	// ApprovalAllow permits one tool call.
	ApprovalAllow ApprovalDecision = "allow"
	// ApprovalDeny rejects one tool call and stops the turn.
	ApprovalDeny ApprovalDecision = "reject"
)

// ApprovalRequest describes a tool call that needs an explicit user decision.
type ApprovalRequest struct {
	ThreadID  string `json:"chatId"`
	TurnID    string `json:"turnId"`
	ToolUseID string `json:"toolUseId,omitempty"`
	Tool      string `json:"tool"`
	Arguments string `json:"arguments"`
	Reason    string `json:"reason"`
}

// ApprovalCallback asks the caller to allow or deny one tool call. Unknown
// decisions and callback errors fail closed. A nil callback denies protected calls.
// Mode auto and Thread.AllowedTools bypass the callback except for operations
// covered by neverAutoOperation; every other tool call requires a decision.
type ApprovalCallback func(ctx context.Context, request ApprovalRequest) (ApprovalDecision, error)

// TurnRequest contains one user prompt and its per-turn streaming callback.
type TurnRequest struct {
	Ref          ThreadRef     `json:"ref"`
	TurnID       string        `json:"turnId,omitempty"`
	Prompt       string        `json:"prompt"`
	SystemPrompt string        `json:"systemPrompt,omitempty"`
	MaxSteps     int           `json:"maxSteps,omitempty"`
	OnDelta      DeltaCallback `json:"-"`
}

// TurnRuntimeConfig wires the runtime to adOmnia history and narrow adapters.
// Secrets are process-local values used only for redaction and are never persisted.
type TurnRuntimeConfig struct {
	Provider Provider           `json:"-"`
	History  *History           `json:"-"`
	Tools    ReadOnlyToolBridge `json:"-"`
	Approve  ApprovalCallback   `json:"-"`
	Secrets  []string           `json:"-"`
}

// TurnRuntime executes serialized turns and owns their per-thread active set.
// It starts no goroutines. Provider and bridge implementations retain ownership
// of their own workers and must terminate them when the supplied context ends.
// Each provider completion and each executed bridge call consumes one request
// from the thread request budget; denied or invalid calls do not consume one.
// Prior RequestsSent values from existing history are included in that check.
type TurnRuntime struct {
	provider Provider
	history  *History
	tools    ReadOnlyToolBridge
	approve  ApprovalCallback
	secrets  []string

	mu     sync.Mutex
	active map[threadKey]activeTurn
}

type threadKey struct {
	workspace   string
	workspaceID string
	threadID    string
}

type activeTurn struct {
	turnID string
	cancel context.CancelFunc
}

// NewTurnRuntime constructs a runtime with independent per-thread active state.
func NewTurnRuntime(config TurnRuntimeConfig) *TurnRuntime {
	history := config.History
	if history == nil {
		history = &History{}
	}
	return &TurnRuntime{
		provider: config.Provider,
		history:  history,
		tools:    config.Tools,
		approve:  config.Approve,
		secrets:  normalizeSecrets(config.Secrets),
		active:   make(map[threadKey]activeTurn),
	}
}

type preparedTurnRequest struct {
	ref          ThreadRef
	request      TurnRequest
	turn         Turn
	systemPrompt string
	maxSteps     int
}

// Run executes and persists one turn. Errors after execution begins are returned
// together with the sanitized turn, and the executed portion is still recorded.
// A preflight budget or duplicate-ID error does not create a history record.
func (r *TurnRuntime) Run(ctx context.Context, request TurnRequest) (Turn, error) {
	if ctx == nil {
		return Turn{}, errors.New("agent turn context is required")
	}
	if r == nil || r.provider == nil {
		return Turn{}, errors.New("agent provider is required")
	}
	prepared, err := prepareTurnRequest(request)
	if err != nil {
		return Turn{}, err
	}
	if err := ctx.Err(); err != nil {
		prepared.turn.Error = r.safeError(err)
		return prepared.turn, err
	}
	key := keyForRef(prepared.ref)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := r.begin(key, prepared.turn.ID, cancel); err != nil {
		prepared.turn.Error = r.safeError(err)
		return prepared.turn, err
	}
	defer r.end(key, prepared.turn.ID, cancel)
	execution, err := r.prepareExecution(&prepared)
	if err != nil {
		prepared.turn.Error = r.safeError(err)
		return prepared.turn, err
	}
	runErr := r.execute(runCtx, execution)
	if closeErr := execution.closePendingToolUses(); closeErr != nil {
		runErr = errors.Join(runErr, closeErr)
	}
	if runErr == nil && runCtx.Err() != nil {
		runErr = runCtx.Err()
	}
	return r.finishTurn(prepared.ref, prepared.turn, runErr)
}

func prepareTurnRequest(request TurnRequest) (preparedTurnRequest, error) {
	ref, err := prepareRef(request.Ref)
	if err != nil {
		return preparedTurnRequest{}, err
	}
	turnID, err := turnIDForRequest(request.TurnID)
	if err != nil {
		return preparedTurnRequest{}, err
	}
	prompt, err := cleanPrompt(request.Prompt)
	if err != nil {
		return preparedTurnRequest{}, err
	}
	systemPrompt, err := cleanSystemPrompt(request.SystemPrompt)
	if err != nil {
		return preparedTurnRequest{}, err
	}
	maxSteps, err := normalizeTurnSteps(request.MaxSteps)
	if err != nil {
		return preparedTurnRequest{}, err
	}
	prepared := preparedTurnRequest{ref: ref, request: request, systemPrompt: systemPrompt, maxSteps: maxSteps}
	prepared.request.Ref = ref
	prepared.request.TurnID = turnID
	prepared.request.Prompt = prompt
	prepared.request.SystemPrompt = systemPrompt
	prepared.request.MaxSteps = maxSteps
	prepared.turn = Turn{
		ID: turnID, ThreadID: ref.ThreadID, Messages: []Message{userMessage(prompt)}, Warnings: []string{},
	}
	return prepared, nil
}

func (r *TurnRuntime) prepareExecution(prepared *preparedTurnRequest) (*turnExecution, error) {
	history := r.historyStore()
	thread, err := history.Thread(prepared.ref)
	if err != nil {
		return nil, err
	}
	if thread.ArchivedAt != 0 {
		return nil, ErrThreadArchived
	}
	if err := threadBudgetExceeded(thread); err != nil {
		return nil, wrapBudgetError(err)
	}
	previous, err := history.Turns(prepared.ref)
	if err != nil {
		return nil, err
	}
	for _, saved := range previous {
		if saved.ID == prepared.turn.ID {
			return nil, ErrTurnExists
		}
	}
	conversation, err := r.conversation(previous, prepared.turn.Messages[0])
	if err != nil {
		return nil, err
	}
	return &turnExecution{
		runtime: r, thread: thread, ref: prepared.ref, request: prepared.request, turn: &prepared.turn,
		conversation: conversation, systemPrompt: prepared.systemPrompt, maxSteps: prepared.maxSteps,
	}, nil
}

// Cancel stops the active turn for ref, if this runtime owns one. It is safe to
// call concurrently with Run and returns false when no matching turn is active.
func (r *TurnRuntime) Cancel(ref ThreadRef) bool {
	if r == nil {
		return false
	}
	normalized, err := prepareRef(ref)
	if err != nil {
		return false
	}
	key := keyForRef(normalized)
	r.mu.Lock()
	active, ok := r.active[key]
	r.mu.Unlock()
	if !ok {
		return false
	}
	active.cancel()
	return true
}

func (r *TurnRuntime) begin(key threadKey, turnID string, cancel context.CancelFunc) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active == nil {
		r.active = make(map[threadKey]activeTurn)
	}
	if _, exists := r.active[key]; exists {
		return ErrTurnInProgress
	}
	r.active[key] = activeTurn{turnID: turnID, cancel: cancel}
	return nil
}

func (r *TurnRuntime) end(key threadKey, turnID string, cancel context.CancelFunc) {
	r.mu.Lock()
	if active, ok := r.active[key]; ok && active.turnID == turnID {
		delete(r.active, key)
	}
	r.mu.Unlock()
	cancel()
}

func (r *TurnRuntime) historyStore() *History {
	if r != nil && r.history != nil {
		return r.history
	}
	return &History{}
}

func keyForRef(ref ThreadRef) threadKey {
	return threadKey{workspace: ref.Workspace, workspaceID: ref.WorkspaceID, threadID: ref.ThreadID}
}

func turnIDForRequest(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return normalizeTurnID(workspace.NewID("turn"))
	}
	return normalizeTurnID(raw)
}

func normalizeTurnSteps(steps int) (int, error) {
	if steps < 0 {
		return 0, errors.New("agent turn max steps must not be negative")
	}
	if steps == 0 {
		return defaultTurnSteps, nil
	}
	if steps > maxTurnSteps {
		return maxTurnSteps, nil
	}
	return steps, nil
}

func userMessage(prompt string) Message {
	return Message{Role: "user", Blocks: []ContentBlock{{Type: "text", Text: prompt}}}
}

func wrapBudgetError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrBudgetExhausted, err)
}

func (r *TurnRuntime) finishTurn(ref ThreadRef, turn Turn, runErr error) (Turn, error) {
	if runErr != nil {
		turn.Error = r.safeError(runErr)
	}
	if turn.Messages == nil {
		turn.Messages = []Message{}
	}
	if turn.Warnings == nil {
		turn.Warnings = []string{}
	}
	_, persistErr := r.historyStore().RecordTurn(ref, turn)
	if persistErr != nil {
		persistErr = fmt.Errorf("persist agent turn: %w", persistErr)
		if runErr != nil {
			return turn, errors.Join(runErr, persistErr)
		}
		turn.Error = r.safeError(persistErr)
		return turn, persistErr
	}
	stored, err := r.historyStore().Turns(ref)
	if err != nil {
		loadErr := fmt.Errorf("load persisted agent turn: %w", err)
		if runErr != nil {
			return turn, errors.Join(runErr, loadErr)
		}
		return turn, loadErr
	}
	for _, candidate := range stored {
		if candidate.ID == turn.ID {
			return candidate, runErr
		}
	}
	missingErr := errors.New("persisted agent turn is missing")
	turn.Error = r.safeError(missingErr)
	return turn, errors.Join(runErr, missingErr)
}
