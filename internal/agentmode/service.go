package agentmode

import (
	"context"
	"errors"
	"io"
	"sync"
)

// EventEmitter publishes agent events. Implementations must be safe for
// concurrent threads and must not call Service.Shutdown from inside Emit.
type EventEmitter func(event string, payload any)

// TurnHandle acknowledges asynchronous work with the existing wire identifiers.
type TurnHandle struct {
	ThreadID    string `json:"chatId"`
	TurnID      string `json:"turnId"`
	Workspace   string `json:"workspace"`
	WorkspaceID string `json:"workspaceId"`
	Status      string `json:"status"`
}

// ServiceConfig wires one runtime and its adapters. Provider and Tools are
// closed automatically when they implement io.Closer.
type ServiceConfig struct {
	Provider Provider
	History  *History
	Tools    ReadOnlyToolBridge
	Secrets  []string
	Emit     EventEmitter
}

type serviceTurn struct {
	turnID string
	cancel context.CancelFunc
}

// Service owns asynchronous turns, scoped approvals and adapter shutdown.
// TurnRuntime remains responsible for execution, budgets and history writes.
type Service struct {
	runtime   *TurnRuntime
	history   *History
	approvals *approvalBroker

	ctx    context.Context
	cancel context.CancelFunc

	mu        sync.Mutex
	emitter   EventEmitter
	active    map[threadKey]serviceTurn
	closed    bool
	workers   sync.WaitGroup
	closeOnce sync.Once
	closeErr  error
}

// NewService constructs an owned runtime surface. StartTurn requires an event
// emitter so work and approvals never become invisible to the caller.
func NewService(config ServiceConfig) *Service {
	history := config.History
	if history == nil {
		history = &History{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	service := &Service{
		history: history, ctx: ctx, cancel: cancel,
		emitter: config.Emit, active: map[threadKey]serviceTurn{},
	}
	service.approvals = newApprovalBroker(ctx, history, service.emitEvent)
	service.runtime = NewTurnRuntime(TurnRuntimeConfig{
		Provider: config.Provider, History: history, Tools: config.Tools,
		Approve: service.approvals.request, Secrets: config.Secrets,
	})
	return service
}

// SetEventEmitter replaces the event adapter. Removing it cancels active turns
// rather than allowing unobserved tool calls or approvals to continue.
func (s *Service) SetEventEmitter(emitter EventEmitter) {
	s.mu.Lock()
	s.emitter = emitter
	var cancellations []context.CancelFunc
	if emitter == nil {
		for _, active := range s.active {
			cancellations = append(cancellations, active.cancel)
		}
	}
	s.mu.Unlock()
	for _, cancel := range cancellations {
		cancel()
	}
}

func (s *Service) emitEvent(event string, payload any) bool {
	s.mu.Lock()
	emitter := s.emitter
	s.mu.Unlock()
	if emitter == nil {
		return false
	}
	emitter(event, payload)
	return true
}

// StartTurn validates the request and starts one owned worker. A second active
// turn for the same scoped thread is rejected before a goroutine is created.
// OnDelta is replaced by the service event stream so every caller sees the same wire events.
func (s *Service) StartTurn(ctx context.Context, request TurnRequest) (TurnHandle, error) {
	if ctx == nil {
		return TurnHandle{}, errors.New("agent turn context is required")
	}
	prepared, err := prepareTurnRequest(request)
	if err != nil {
		return TurnHandle{}, err
	}
	if s == nil || s.runtime == nil || s.runtime.provider == nil {
		return TurnHandle{}, errors.New("agent provider is required")
	}
	key := keyForRef(prepared.ref)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return TurnHandle{}, ErrAdapterClosed
	}
	if s.emitter == nil {
		s.mu.Unlock()
		return TurnHandle{}, errors.New("agent event emitter is required before starting a turn")
	}
	if _, exists := s.active[key]; exists {
		s.mu.Unlock()
		return TurnHandle{}, ErrTurnInProgress
	}
	runCtx, cancel := context.WithCancel(ctx)
	runCtx = withTurnScope(runCtx, prepared.ref)
	stopShutdown := context.AfterFunc(s.ctx, cancel)
	prepared.request.OnDelta = func(delta StreamDelta) error {
		if !s.emitEvent(EventTurnDelta, delta) {
			return errors.New("agent event emitter is unavailable")
		}
		return nil
	}
	s.workers.Add(1)
	s.active[key] = serviceTurn{turnID: prepared.turn.ID, cancel: cancel}
	s.mu.Unlock()

	go s.runTurn(runCtx, prepared, key, stopShutdown, cancel)
	return TurnHandle{
		ThreadID: prepared.ref.ThreadID, TurnID: prepared.turn.ID,
		Workspace: prepared.ref.Workspace, WorkspaceID: prepared.ref.WorkspaceID, Status: "running",
	}, nil
}

func (s *Service) runTurn(ctx context.Context, prepared preparedTurnRequest, key threadKey, stopShutdown func() bool, cancel context.CancelFunc) {
	defer s.workers.Done()
	defer s.finishActive(key, prepared.turn.ID)
	defer stopShutdown()
	defer cancel()
	turn, _ := s.runtime.Run(ctx, prepared.request)
	s.emitEvent(EventTurnFinished, turn)
}

func (s *Service) finishActive(key threadKey, turnID string) {
	s.mu.Lock()
	if active, ok := s.active[key]; ok && active.turnID == turnID {
		delete(s.active, key)
	}
	s.mu.Unlock()
}

// CancelTurn cancels the active scoped thread, if any.
func (s *Service) CancelTurn(ref ThreadRef) bool {
	if s == nil {
		return false
	}
	normalized, err := prepareRef(ref)
	if err != nil {
		return false
	}
	s.mu.Lock()
	active, ok := s.active[keyForRef(normalized)]
	s.mu.Unlock()
	if !ok {
		return false
	}
	active.cancel()
	return true
}

// ResolveApproval settles one pending call only inside its exact thread scope.
func (s *Service) ResolveApproval(ref ThreadRef, turnID, toolUseID string, decision ApprovalDecision) error {
	if s == nil || s.approvals == nil {
		return ErrApprovalNotFound
	}
	return s.approvals.resolve(ref, turnID, toolUseID, decision)
}

// PendingApprovals lists pending decisions in one workspace scope.
func (s *Service) PendingApprovals(scope ThreadScope) ([]PendingApproval, error) {
	if s == nil || s.approvals == nil {
		return []PendingApproval{}, nil
	}
	return s.approvals.list(scope)
}

// CreateThread starts a local history thread.
func (s *Service) CreateThread(thread Thread) (Thread, error) {
	return s.history.StartThread(thread)
}

// Threads lists thread summaries in one workspace scope.
func (s *Service) Threads(scope ThreadScope) ([]ThreadSummary, error) {
	return s.history.Threads(scope)
}

// Thread loads one scope-checked thread.
func (s *Service) Thread(ref ThreadRef) (Thread, error) {
	return s.history.Thread(ref)
}

// Turns loads one scope-checked thread's history.
func (s *Service) Turns(ref ThreadRef) ([]Turn, error) {
	return s.history.Turns(ref)
}

// RenameThread changes a thread title without touching its turns.
func (s *Service) RenameThread(ref ThreadRef, title string) (Thread, error) {
	return s.history.RenameThread(ref, title)
}

// RemoveThread refuses to delete a thread while its turn is active.
func (s *Service) RemoveThread(ref ThreadRef) error {
	normalized, err := prepareRef(ref)
	if err != nil {
		return err
	}
	s.mu.Lock()
	_, active := s.active[keyForRef(normalized)]
	s.mu.Unlock()
	if active {
		return ErrTurnInProgress
	}
	return s.history.RemoveThread(normalized)
}

// Shutdown cancels turns and approvals, closes adapters and waits for workers.
// It is idempotent and safe to call concurrently with StartTurn and CancelTurn.
func (s *Service) Shutdown() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		s.cancel()
		var closeErrors []error
		if closer, ok := s.runtime.provider.(io.Closer); ok {
			closeErrors = append(closeErrors, closer.Close())
		}
		if closer, ok := s.runtime.tools.(io.Closer); ok {
			closeErrors = append(closeErrors, closer.Close())
		}
		s.workers.Wait()
		s.closeErr = errors.Join(closeErrors...)
	})
	return s.closeErr
}
