package agentmode

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const defaultApprovalTimeout = 5 * time.Minute

// Event names emitted by Service. Payloads retain the existing delta, turn and
// approval JSON field names, including chatId and turnId.
const (
	EventTurnDelta        = "agent-mode:delta"
	EventTurnFinished     = "agent-mode:turn-finished"
	EventApprovalPending  = "agent-mode:approval-pending"
	EventApprovalResolved = "agent-mode:approval-resolved"
)

// ErrApprovalNotFound reports an unknown, already settled or out-of-scope approval.
var ErrApprovalNotFound = errors.New("agent approval is no longer pending")

// PendingApproval is the event and polling view of one scoped approval.
type PendingApproval struct {
	Ref ThreadRef `json:"ref"`
	ApprovalRequest
	Decision ApprovalDecision `json:"decision,omitempty"`
	Error    string           `json:"error,omitempty"`
}

type approvalKey struct {
	thread    threadKey
	turnID    string
	toolUseID string
}

type pendingApprovalCall struct {
	approval PendingApproval
	decision chan ApprovalDecision
}

type approvalBroker struct {
	ctx     context.Context
	history *History
	emit    func(string, any) bool
	timeout time.Duration

	mu      sync.Mutex
	pending map[approvalKey]*pendingApprovalCall
}

type turnScopeContextKey struct{}

func newApprovalBroker(ctx context.Context, history *History, emit func(string, any) bool) *approvalBroker {
	return &approvalBroker{
		ctx: ctx, history: history, emit: emit, timeout: defaultApprovalTimeout,
		pending: map[approvalKey]*pendingApprovalCall{},
	}
}

func withTurnScope(ctx context.Context, ref ThreadRef) context.Context {
	return context.WithValue(ctx, turnScopeContextKey{}, ref)
}

func turnScopeFromContext(ctx context.Context) ThreadRef {
	if ctx == nil {
		return ThreadRef{}
	}
	ref, _ := ctx.Value(turnScopeContextKey{}).(ThreadRef)
	return ref
}

func (b *approvalBroker) request(ctx context.Context, request ApprovalRequest) (ApprovalDecision, error) {
	if ctx == nil {
		return "", fmt.Errorf("%w: approval context is required", ErrApprovalDenied)
	}
	ref := turnScopeFromContext(ctx)
	if ref.ThreadID == "" {
		return "", fmt.Errorf("%w: turn scope is missing", ErrApprovalDenied)
	}
	key, pending, err := b.prepare(ref, request)
	if err != nil {
		return "", err
	}
	call := &pendingApprovalCall{approval: pending, decision: make(chan ApprovalDecision, 1)}
	b.mu.Lock()
	if _, exists := b.pending[key]; exists {
		b.mu.Unlock()
		return "", fmt.Errorf("%w: duplicate tool call", ErrApprovalDenied)
	}
	b.pending[key] = call
	b.mu.Unlock()
	if !b.emit(EventApprovalPending, pending) {
		b.remove(key, call)
		return "", fmt.Errorf("%w: no event emitter is available", ErrApprovalDenied)
	}

	timer := time.NewTimer(b.timeout)
	defer timer.Stop()
	select {
	case decision := <-call.decision:
		if decision != ApprovalAllow && decision != ApprovalDeny {
			return "", fmt.Errorf("%w: unknown decision", ErrApprovalDenied)
		}
		return decision, nil
	case <-ctx.Done():
		b.settleLocal(key, call, ctx.Err())
		return "", ctx.Err()
	case <-b.ctx.Done():
		b.settleLocal(key, call, ErrAdapterClosed)
		return "", fmt.Errorf("%w: service is shutting down", ErrApprovalDenied)
	case <-timer.C:
		b.settleLocal(key, call, errors.New("approval timed out"))
		return "", fmt.Errorf("%w: approval timed out", ErrApprovalDenied)
	}
}

func (b *approvalBroker) prepare(ref ThreadRef, request ApprovalRequest) (approvalKey, PendingApproval, error) {
	normalized, err := prepareRef(ref)
	if err != nil {
		return approvalKey{}, PendingApproval{}, fmt.Errorf("%w: invalid scope", ErrApprovalDenied)
	}
	thread, err := b.history.Thread(normalized)
	if err != nil || thread.ArchivedAt != 0 || thread.ID != request.ThreadID {
		return approvalKey{}, PendingApproval{}, fmt.Errorf("%w: thread scope cannot be verified", ErrApprovalDenied)
	}
	turnID, err := normalizeTurnID(request.TurnID)
	if err != nil || turnID != request.TurnID {
		return approvalKey{}, PendingApproval{}, fmt.Errorf("%w: invalid turn id", ErrApprovalDenied)
	}
	toolUseID := strings.TrimSpace(request.ToolUseID)
	if toolUseID == "" || len(toolUseID) > maxBlockIDBytes || !utf8.ValidString(toolUseID) {
		return approvalKey{}, PendingApproval{}, fmt.Errorf("%w: invalid tool use id", ErrApprovalDenied)
	}
	request.ThreadID = normalized.ThreadID
	request.TurnID = turnID
	request.ToolUseID = toolUseID
	key := approvalKey{thread: keyForRef(normalized), turnID: turnID, toolUseID: toolUseID}
	return key, PendingApproval{Ref: normalized, ApprovalRequest: request}, nil
}

func (b *approvalBroker) resolve(ref ThreadRef, turnID, toolUseID string, decision ApprovalDecision) error {
	key, err := makeApprovalKey(ref, turnID, toolUseID)
	if err != nil {
		return err
	}
	b.mu.Lock()
	call := b.pending[key]
	if call == nil {
		b.mu.Unlock()
		return ErrApprovalNotFound
	}
	resolutionErr := error(nil)
	if decision != ApprovalAllow && decision != ApprovalDeny {
		resolutionErr = fmt.Errorf("%w: unknown approval decision", ErrApprovalDenied)
		decision = ApprovalDeny
	}
	call.approval.Decision = decision
	delete(b.pending, key)
	b.mu.Unlock()

	call.decision <- decision
	b.emit(EventApprovalResolved, call.approval)
	return resolutionErr
}

func makeApprovalKey(ref ThreadRef, turnID, toolUseID string) (approvalKey, error) {
	normalized, err := prepareRef(ref)
	if err != nil {
		return approvalKey{}, err
	}
	turnID, err = normalizeTurnID(turnID)
	if err != nil {
		return approvalKey{}, err
	}
	toolUseID = strings.TrimSpace(toolUseID)
	if toolUseID == "" || len(toolUseID) > maxBlockIDBytes || !utf8.ValidString(toolUseID) {
		return approvalKey{}, errors.New("invalid approval tool use id")
	}
	return approvalKey{thread: keyForRef(normalized), turnID: turnID, toolUseID: toolUseID}, nil
}

func (b *approvalBroker) settleLocal(key approvalKey, call *pendingApprovalCall, cause error) {
	if !b.remove(key, call) {
		return
	}
	call.approval.Decision = ApprovalDeny
	if cause != nil {
		call.approval.Error = cause.Error()
	}
	b.emit(EventApprovalResolved, call.approval)
}

func (b *approvalBroker) remove(key approvalKey, call *pendingApprovalCall) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pending[key] != call {
		return false
	}
	delete(b.pending, key)
	return true
}

func (b *approvalBroker) list(scope ThreadScope) ([]PendingApproval, error) {
	scope, err := prepareScope(scope)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	out := make([]PendingApproval, 0, len(b.pending))
	for _, call := range b.pending {
		approval := call.approval
		if approval.Ref.Workspace != scope.Workspace || approval.Ref.WorkspaceID != scope.WorkspaceID {
			continue
		}
		out = append(out, approval)
	}
	b.mu.Unlock()
	sort.Slice(out, func(left, right int) bool {
		if out[left].ThreadID != out[right].ThreadID {
			return out[left].ThreadID < out[right].ThreadID
		}
		if out[left].TurnID != out[right].TurnID {
			return out[left].TurnID < out[right].TurnID
		}
		return out[left].ToolUseID < out[right].ToolUseID
	})
	return out, nil
}
