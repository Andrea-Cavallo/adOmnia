package agentmode

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type providerStep struct {
	response ProviderResponse
	err      error
	deltas   []StreamDelta
}

type fakeProvider struct {
	mu            sync.Mutex
	requests      []ProviderRequest
	responses     []providerStep
	active        int
	maxActive     int
	started       chan struct{}
	startOnce     sync.Once
	release       chan struct{}
	waitForCancel bool
}

func (p *fakeProvider) Complete(ctx context.Context, request ProviderRequest, emit DeltaCallback) (ProviderResponse, error) {
	p.mu.Lock()
	index := len(p.requests)
	p.requests = append(p.requests, ProviderRequest{
		ThreadID: request.ThreadID, TurnID: request.TurnID, Step: request.Step, Model: request.Model,
		SystemPrompt: request.SystemPrompt, ConnectionID: request.ConnectionID, Messages: cloneMessages(request.Messages), Tools: cloneToolDefinitions(request.Tools),
	})
	p.active++
	if p.active > p.maxActive {
		p.maxActive = p.active
	}
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.active--
		p.mu.Unlock()
	}()
	if p.started != nil {
		p.startOnce.Do(func() { close(p.started) })
	}
	if p.waitForCancel {
		<-ctx.Done()
		return ProviderResponse{}, ctx.Err()
	}
	if p.release != nil {
		select {
		case <-p.release:
		case <-ctx.Done():
			return ProviderResponse{}, ctx.Err()
		}
	}
	if index >= len(p.responses) {
		return ProviderResponse{}, fmt.Errorf("unexpected provider call %d", index)
	}
	step := p.responses[index]
	for _, delta := range step.deltas {
		if err := emit(delta); err != nil {
			return ProviderResponse{}, err
		}
	}
	return step.response, step.err
}

func (p *fakeProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.requests)
}

func (p *fakeProvider) request(index int) ProviderRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.requests[index]
}

func (p *fakeProvider) peakActive() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.maxActive
}

type fakeReadOnlyTools struct {
	mu          sync.Mutex
	definitions []ToolDefinition
	calls       []ToolCall
	result      ToolResult
	resultFor   func(ToolCall) ToolResult
	listErr     error
	callErr     error
	release     chan struct{}
	listRef     ThreadRef
}

func (f *fakeReadOnlyTools) ListTools(ctx context.Context, ref ThreadRef) ([]ToolDefinition, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.listRef = ref
	f.mu.Unlock()
	return cloneToolDefinitions(f.definitions), f.listErr
}

func (f *fakeReadOnlyTools) CallTool(ctx context.Context, call ToolCall) (ToolResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.mu.Unlock()
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			return ToolResult{}, ctx.Err()
		}
	}
	if f.callErr != nil {
		return ToolResult{}, f.callErr
	}
	if f.resultFor != nil {
		return f.resultFor(call), nil
	}
	return f.result, nil
}

func (f *fakeReadOnlyTools) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeReadOnlyTools) call(index int) ToolCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[index]
}

func newTurnRuntimeFixture(t *testing.T, thread Thread, provider Provider, tools ReadOnlyToolBridge, approve ApprovalCallback, secrets ...string) (*TurnRuntime, *History, ThreadRef, string) {
	t.Helper()
	directory := openTestStorage(t)
	history := &History{}
	scope := defaultTestScope()
	thread.Workspace = scope.Workspace
	thread.WorkspaceID = scope.WorkspaceID
	if thread.ID == "" {
		thread.ID = "thread-1"
	}
	created, err := history.StartThread(thread)
	if err != nil {
		t.Fatalf("start thread: %v", err)
	}
	ref := refForScope(created.ID, scope)
	runtime := NewTurnRuntime(TurnRuntimeConfig{
		Provider: provider, History: history, Tools: tools, Approve: approve, Secrets: secrets,
	})
	return runtime, history, ref, directory
}

func textStep(text string, usage TokenUsage) providerStep {
	return providerStep{response: ProviderResponse{
		Blocks: []ContentBlock{{Type: "text", Text: text}}, Usage: usage, HasUsage: true,
	}}
}

func toolStep(name string, usage TokenUsage) providerStep {
	return providerStep{response: ProviderResponse{
		Blocks: []ContentBlock{{Type: "tool_use", ID: "call-1", Name: name, Input: `{"query":"orders"}`}},
		Usage:  usage, HasUsage: true,
	}}
}

func TestTurnRuntimeSuccessStreamsToolsAndPersists(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{
		toolStep("lookup", TokenUsage{Input: 4}),
		{response: ProviderResponse{Blocks: []ContentBlock{{Type: "text", Text: "Done"}}, Usage: TokenUsage{Output: 3}, HasUsage: true}, deltas: []StreamDelta{{Type: "text", Text: "Done"}}},
	}}
	tools := &fakeReadOnlyTools{
		definitions: []ToolDefinition{{Name: "lookup", Description: "Read a record", InputSchema: `{"type":"object"}`}},
		result:      ToolResult{Text: "record-1"},
	}
	approvals := 0
	var approvalRequest ApprovalRequest
	runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "success", Model: "fake", ConnectionID: "connection-1"}, provider, tools,
		func(_ context.Context, request ApprovalRequest) (ApprovalDecision, error) {
			approvals++
			approvalRequest = request
			return ApprovalAllow, nil
		})
	var deltas []StreamDelta
	turn, err := runtime.Run(t.Context(), TurnRequest{
		Ref: ref, TurnID: "turn-1", Prompt: "Find the order", MaxSteps: 4,
		OnDelta: func(delta StreamDelta) error {
			deltas = append(deltas, delta)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("run turn: %v", err)
	}
	if turn.Text != "Done" || turn.Usage.Input != 4 || turn.Usage.Output != 3 || turn.RequestsSent != 3 {
		t.Fatalf("turn = %+v", turn)
	}
	if provider.callCount() != 2 || tools.callCount() != 1 || approvals != 1 {
		t.Fatalf("calls provider=%d tools=%d approvals=%d", provider.callCount(), tools.callCount(), approvals)
	}
	if approvalRequest.Tool != "lookup" || approvalRequest.ThreadID != ref.ThreadID || approvalRequest.TurnID != "turn-1" {
		t.Fatalf("approval request = %+v", approvalRequest)
	}
	if len(deltas) != 1 || deltas[0].ThreadID != ref.ThreadID || deltas[0].TurnID != "turn-1" || deltas[0].Step != 1 {
		t.Fatalf("deltas = %+v", deltas)
	}
	if provider.request(0).ConnectionID != "connection-1" || tools.listRef != ref || tools.call(0).Ref != ref || tools.call(0).TurnID != "turn-1" {
		t.Fatalf("adapter scope was not preserved: connection=%q listRef=%+v call=%+v", provider.request(0).ConnectionID, tools.listRef, tools.call(0))
	}
	secondRequest := provider.request(1)
	if len(secondRequest.Messages) != 3 || secondRequest.Messages[2].Role != "tool" || secondRequest.Messages[2].Blocks[0].Text != "record-1" {
		t.Fatalf("tool result was not fed to the next step: %+v", secondRequest.Messages)
	}
	stored, err := history.Turns(ref)
	if err != nil || len(stored) != 1 || stored[0].Text != "Done" || stored[0].RequestsSent != 3 {
		t.Fatalf("stored turns = %+v, %v", stored, err)
	}
	thread, err := history.Thread(ref)
	if err != nil || thread.Usage.Input != 4 || thread.Usage.Output != 3 || thread.RequestsSent != 3 {
		t.Fatalf("stored thread = %+v, %v", thread, err)
	}
}

func TestTurnRuntimeApprovalDenyDoesNotCallTool(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{toolStep("lookup", TokenUsage{Input: 2})}}
	tools := &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}}, result: ToolResult{Text: "must not run"}}
	runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "deny"}, provider, tools,
		func(context.Context, ApprovalRequest) (ApprovalDecision, error) { return ApprovalDeny, nil })
	turn, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-deny", Prompt: "Look it up"})
	if !errors.Is(err, ErrApprovalDenied) {
		t.Fatalf("approval error = %v", err)
	}
	if tools.callCount() != 0 || provider.callCount() != 1 {
		t.Fatalf("denied call executed: provider=%d tools=%d", provider.callCount(), tools.callCount())
	}
	if turn.Error == "" || turn.RequestsSent != 1 {
		t.Fatalf("denied turn = %+v", turn)
	}
	stored, historyErr := history.Turns(ref)
	if historyErr != nil || len(stored) != 1 || len(stored[0].Messages) != 3 {
		t.Fatalf("denied history = %+v, %v", stored, historyErr)
	}
	toolMessage := stored[0].Messages[2]
	if toolMessage.Role != "tool" || !toolMessage.Blocks[0].IsError || !strings.Contains(toolMessage.Blocks[0].Text, "declined") {
		t.Fatalf("denied tool result = %+v", toolMessage)
	}
}

func TestTurnRuntimeTokenBudgetExhaustionIsPersistedAndStopsNextTurn(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{toolStep("lookup", TokenUsage{Input: 5})}}
	runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "budget", BudgetTokens: 5}, provider, nil, nil)
	turn, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-budget", Prompt: "Spend tokens"})
	if !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("budget error = %v", err)
	}
	if turn.Usage.Input != 5 || !strings.Contains(turn.Error, "budget") {
		t.Fatalf("budget turn = %+v", turn)
	}
	if _, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-after", Prompt: "Again"}); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("next turn budget error = %v", err)
	}
	if provider.callCount() != 1 {
		t.Fatalf("budget allowed another provider call: %d", provider.callCount())
	}
	stored, historyErr := history.Turns(ref)
	if historyErr != nil || len(stored) != 1 || stored[0].Usage.Input != 5 {
		t.Fatalf("budget history = %+v, %v", stored, historyErr)
	}
	last := stored[0].Messages[len(stored[0].Messages)-1]
	if last.Role != "tool" || !last.Blocks[0].IsError || !strings.Contains(last.Blocks[0].Text, "Stopped") {
		t.Fatalf("budget left a dangling tool call: %+v", last)
	}
}

func TestTurnRuntimeRequestBudgetReservesProviderAndToolCalls(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{
		toolStep("lookup", TokenUsage{Input: 1}),
		textStep("should not run", TokenUsage{Output: 1}),
	}}
	tools := &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}}, result: ToolResult{Text: "record"}}
	runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "requests", Mode: modeAuto, BudgetRequests: 2}, provider, tools, nil)
	turn, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-requests", Prompt: "Use two requests", MaxSteps: 4})
	if !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("request budget error = %v", err)
	}
	if provider.callCount() != 1 || tools.callCount() != 1 || turn.RequestsSent != 2 {
		t.Fatalf("request accounting provider=%d tools=%d turn=%+v", provider.callCount(), tools.callCount(), turn)
	}
}

func TestTurnRuntimeCancellationReleasesThreadAndPersistsPartialTurn(t *testing.T) {
	provider := &fakeProvider{waitForCancel: true, started: make(chan struct{})}
	runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "cancel"}, provider, nil, nil)
	type result struct {
		turn Turn
		err  error
	}
	done := make(chan result, 1)
	go func() {
		turn, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-cancel", Prompt: "Wait"})
		done <- result{turn: turn, err: err}
	}()
	select {
	case <-provider.started:
	case <-time.After(2 * time.Second):
		t.Fatal("provider did not start")
	}
	if !runtime.Cancel(ref) {
		t.Fatal("active turn was not cancellable")
	}
	select {
	case result := <-done:
		if !errors.Is(result.err, context.Canceled) {
			t.Fatalf("cancellation error = %v", result.err)
		}
		if result.turn.Error == "" {
			t.Fatalf("cancellation was not recorded in the turn: %+v", result.turn)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled turn did not return")
	}
	if runtime.Cancel(ref) {
		t.Fatal("cancelled turn remained active")
	}
	stored, err := history.Turns(ref)
	if err != nil || len(stored) != 1 || stored[0].Error == "" {
		t.Fatalf("cancelled history = %+v, %v", stored, err)
	}
}

func TestTurnRuntimeRejectsConcurrentTurnForSameThread(t *testing.T) {
	release := make(chan struct{})
	provider := &fakeProvider{
		responses: []providerStep{textStep("first", TokenUsage{Output: 1})},
		started:   make(chan struct{}), release: release,
	}
	runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "single flight"}, provider, nil, nil)
	firstDone := make(chan error, 1)
	go func() {
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-first", Prompt: "First"})
		firstDone <- err
	}()
	select {
	case <-provider.started:
	case <-time.After(2 * time.Second):
		t.Fatal("first provider did not start")
	}
	_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-second", Prompt: "Second"})
	if !errors.Is(err, ErrTurnInProgress) {
		t.Fatalf("concurrent turn error = %v", err)
	}
	close(release)
	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatalf("first turn: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first turn did not finish")
	}
	if provider.peakActive() != 1 || provider.callCount() != 1 {
		t.Fatalf("provider concurrency peak=%d calls=%d", provider.peakActive(), provider.callCount())
	}
	stored, historyErr := history.Turns(ref)
	if historyErr != nil || len(stored) != 1 || stored[0].ID != "turn-first" {
		t.Fatalf("single-flight history = %+v, %v", stored, historyErr)
	}
}

func TestTurnRuntimePersistsConversationAcrossStorageReopen(t *testing.T) {
	firstProvider := &fakeProvider{responses: []providerStep{textStep("remembered", TokenUsage{Input: 2})}}
	runtime, history, ref, directory := newTurnRuntimeFixture(t, Thread{Title: "persistent"}, firstProvider, nil, nil)
	if _, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-before", Prompt: "First prompt"}); err != nil {
		t.Fatal(err)
	}
	reopenTestStorage(t, directory)
	secondProvider := &fakeProvider{responses: []providerStep{textStep("second answer", TokenUsage{Output: 2})}}
	secondRuntime := NewTurnRuntime(TurnRuntimeConfig{Provider: secondProvider, History: history})
	if _, err := secondRuntime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-after", Prompt: "Second prompt"}); err != nil {
		t.Fatal(err)
	}
	request := secondProvider.request(0)
	if len(request.Messages) != 3 || request.Messages[0].Blocks[0].Text != "First prompt" || request.Messages[1].Blocks[0].Text != "remembered" || request.Messages[2].Blocks[0].Text != "Second prompt" {
		t.Fatalf("reopened conversation = %+v", request.Messages)
	}
	stored, err := history.Turns(ref)
	if err != nil || len(stored) != 2 {
		t.Fatalf("reopened turns = %+v, %v", stored, err)
	}
	thread, err := history.Thread(ref)
	if err != nil || thread.Usage.Input != 2 || thread.Usage.Output != 2 {
		t.Fatalf("reopened aggregate = %+v, %v", thread, err)
	}
}

func TestTurnRuntimeNormalizesToolCallDefaults(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{
		{response: ProviderResponse{Blocks: []ContentBlock{{Type: "tool_use", Name: "lookup"}}}},
		textStep("done", TokenUsage{}),
	}}
	tools := &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}}, result: ToolResult{Text: "record"}}
	runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "defaults", Mode: modeAuto}, provider, tools, nil)
	turn, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-defaults", Prompt: "Read", MaxSteps: 3})
	if err != nil {
		t.Fatal(err)
	}
	assistantBlock := turn.Messages[1].Blocks[0]
	toolBlock := turn.Messages[2].Blocks[0]
	if assistantBlock.ID != "call-0-0" || assistantBlock.Input != "{}" || toolBlock.ID != assistantBlock.ID {
		t.Fatalf("normalized tool blocks = %+v, %+v", assistantBlock, toolBlock)
	}
	if tools.call(0).ID != assistantBlock.ID || tools.call(0).Input != "{}" {
		t.Fatalf("bridge received unnormalized call: %+v", tools.call(0))
	}
}

func TestTurnRuntimeDenyClosesRemainingToolCalls(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{{response: ProviderResponse{Blocks: []ContentBlock{
		{Type: "tool_use", ID: "call-1", Name: "lookup", Input: "{}"},
		{Type: "tool_use", ID: "call-2", Name: "lookup", Input: "{}"},
		{Type: "tool_use", ID: "call-3", Name: "lookup", Input: "{}"},
	}}}}}
	tools := &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}}, result: ToolResult{Text: "record"}}
	approvals := 0
	runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "multi deny"}, provider, tools,
		func(_ context.Context, request ApprovalRequest) (ApprovalDecision, error) {
			approvals++
			if request.ToolUseID == "call-1" {
				return ApprovalAllow, nil
			}
			return ApprovalDeny, nil
		})
	turn, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-multi-deny", Prompt: "Read three"})
	if !errors.Is(err, ErrApprovalDenied) {
		t.Fatalf("multi-tool denial error = %v", err)
	}
	if tools.callCount() != 1 || approvals != 2 {
		t.Fatalf("calls after denial ran: tools=%d approvals=%d", tools.callCount(), approvals)
	}
	stored, historyErr := history.Turns(ref)
	if historyErr != nil || len(stored) != 1 {
		t.Fatalf("multi-tool history = %+v, %v", stored, historyErr)
	}
	messages := stored[0].Messages
	toolMessage := messages[len(messages)-1]
	if toolMessage.Role != "tool" || len(toolMessage.Blocks) != 3 {
		t.Fatalf("not all tool calls were closed: %+v", toolMessage)
	}
	for index, block := range toolMessage.Blocks {
		if !block.IsError && index != 0 {
			t.Fatalf("pending call %d has no error result: %+v", index, block)
		}
	}
	if toolMessage.Blocks[2].ID != "call-3" || !strings.Contains(toolMessage.Blocks[2].Text, "Stopped") {
		t.Fatalf("last pending call was not closed: %+v", toolMessage.Blocks[2])
	}
	if turn.RequestsSent != 2 {
		t.Fatalf("denied calls consumed request budget: %+v", turn.RequestsSent)
	}
}
