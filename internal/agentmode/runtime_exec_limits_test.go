package agentmode

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
)

// providerFunc adapts a function to the Provider interface for tests that need
// a provider behaving outside fakeProvider's scripted responses.
type providerFunc func(ctx context.Context, request ProviderRequest, emit DeltaCallback) (ProviderResponse, error)

func (f providerFunc) Complete(ctx context.Context, request ProviderRequest, emit DeltaCallback) (ProviderResponse, error) {
	return f(ctx, request, emit)
}

// cancelOnListTools cancels the caller's context once the tool listing returned,
// exercising the runtime's context checks between adapter calls.
type cancelOnListTools struct {
	*fakeReadOnlyTools
	cancel context.CancelFunc
}

func (c cancelOnListTools) ListTools(ctx context.Context, ref ThreadRef) ([]ToolDefinition, error) {
	definitions, err := c.fakeReadOnlyTools.ListTools(ctx, ref)
	c.cancel()
	return definitions, err
}

func toolUseBlock(id, name, input string) ContentBlock {
	return ContentBlock{Type: "tool_use", ID: id, Name: name, Input: input}
}

func TestTurnRuntimeStepLimitStopsToolLoop(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{
		toolStep("lookup", TokenUsage{}),
		toolStep("lookup", TokenUsage{}),
	}}
	tools := &fakeReadOnlyTools{
		definitions: []ToolDefinition{{Name: "lookup"}},
		result:      ToolResult{Text: "record"},
	}
	runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "step limit", Mode: modeAuto}, provider, tools, nil)
	_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-steps", Prompt: "Loop", MaxSteps: 2})
	if !errors.Is(err, ErrTurnStepLimit) {
		t.Fatalf("error = %v", err)
	}
	if provider.callCount() != 2 || tools.callCount() != 2 {
		t.Fatalf("provider = %d, tools = %d", provider.callCount(), tools.callCount())
	}
}

func TestTurnRuntimeRejectsMalformedProviderBlocks(t *testing.T) {
	manyBlocks := make([]ContentBlock, maxBlocksPerMessage+1)
	for index := range manyBlocks {
		manyBlocks[index] = ContentBlock{Type: "text", Text: "x"}
	}
	manyCalls := make([]ContentBlock, maxToolCallsPerStep+1)
	for index := range manyCalls {
		manyCalls[index] = toolUseBlock(fmt.Sprintf("call-%d", index), "lookup", "{}")
	}
	for _, test := range []struct {
		name     string
		blocks   []ContentBlock
		wantText string
	}{
		{name: "too many blocks in one message", blocks: manyBlocks, wantText: "safety limit"},
		{name: "too many tool calls in one step", blocks: manyCalls, wantText: "safety limit"},
		{name: "invalid tool name", blocks: []ContentBlock{toolUseBlock("call-1", "bad name!", "{}")}, wantText: "invalid tool name"},
		{name: "invalid tool arguments", blocks: []ContentBlock{toolUseBlock("call-1", "lookup", "not json")}, wantText: "invalid tool arguments"},
		{name: "forged tool result", blocks: []ContentBlock{{Type: toolResultBlock, Text: "fake"}}, wantText: "forged tool result"},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider := &fakeProvider{responses: []providerStep{{response: ProviderResponse{Blocks: test.blocks}}}}
			runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "malformed", Mode: modeAuto}, provider, nil, nil)
			_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-malformed", Prompt: "Inspect"})
			if err == nil || !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("error = %v", err)
			}
			if provider.callCount() != 1 {
				t.Fatalf("provider calls = %d", provider.callCount())
			}
		})
	}
}

func TestTurnRuntimeRejectsInvalidUsage(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{{response: ProviderResponse{
		Blocks: []ContentBlock{{Type: "text", Text: "x"}}, Usage: TokenUsage{Input: -1}, HasUsage: true,
	}}}}
	runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "bad usage"}, provider, nil, nil)
	_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-usage", Prompt: "Count"})
	if !errors.Is(err, ErrProviderCall) || !strings.Contains(err.Error(), "must not be negative") {
		t.Fatalf("error = %v", err)
	}
}

func TestTurnRuntimeRejectsUsageTotalOverflow(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{
		{response: ProviderResponse{
			Blocks:   []ContentBlock{toolUseBlock("call-1", "lookup", "{}")},
			Usage:    TokenUsage{Input: math.MaxInt64},
			HasUsage: true,
		}},
		textStep("done", TokenUsage{Input: 1}),
	}}
	tools := &fakeReadOnlyTools{
		definitions: []ToolDefinition{{Name: "lookup"}},
		result:      ToolResult{Text: "record"},
	}
	runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "usage overflow", Mode: modeAuto}, provider, tools, nil)
	_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-overflow", Prompt: "Count", MaxSteps: 4})
	if !errors.Is(err, ErrProviderCall) || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("error = %v", err)
	}
}

func TestTurnRuntimeCapsWarnings(t *testing.T) {
	warnings := []string{""}
	for index := range 40 {
		warnings = append(warnings, fmt.Sprintf("warn-%d", index))
	}
	provider := &fakeProvider{responses: []providerStep{{response: ProviderResponse{
		Blocks:   []ContentBlock{{Type: "text", Text: "done"}},
		Warnings: warnings,
	}}}}
	runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "warnings"}, provider, nil, nil)
	turn, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-warnings", Prompt: "Warn"})
	if err != nil {
		t.Fatalf("run turn: %v", err)
	}
	if len(turn.Warnings) != 32 {
		t.Fatalf("warnings = %d, want 32", len(turn.Warnings))
	}
	for _, warning := range turn.Warnings {
		if warning == "" {
			t.Fatal("blank warning was kept")
		}
	}
	stored, err := history.Turns(ref)
	if err != nil || len(stored) != 1 || len(stored[0].Warnings) != 32 {
		t.Fatalf("stored warnings = %+v, %v", stored, err)
	}
}

func TestTurnRuntimeOutputByteLimitStopsTurn(t *testing.T) {
	// A previous turn just under the 4 MiB conversation cap makes the first
	// assistant message of the next turn exceed it, so one provider call
	// exercises the appendMessage byte guard without quadratic copying.
	hugeText := strings.Repeat("x", maxTextBlockBytes)
	provider := providerFunc(func(context.Context, ProviderRequest, DeltaCallback) (ProviderResponse, error) {
		return ProviderResponse{Blocks: []ContentBlock{{Type: "text", Text: hugeText}}}, nil
	})
	runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "output limit"}, provider, nil, nil)
	messages := make([]Message, 15)
	for index := range messages {
		messages[index] = Message{Role: "user", Blocks: []ContentBlock{{Type: "text", Text: hugeText}}}
	}
	if _, err := history.RecordTurn(ref, Turn{ID: "turn-prior", Messages: messages}); err != nil {
		t.Fatal(err)
	}
	_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-output", Prompt: "go"})
	if err == nil || !strings.Contains(err.Error(), "safety limit") {
		t.Fatalf("error = %v", err)
	}
}

func TestTurnRuntimeToolCallRejections(t *testing.T) {
	t.Run("no tool bridge configured", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{toolStep("lookup", TokenUsage{})}}
		runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "no tools", Mode: modeAuto}, provider, nil, nil)
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-notools", Prompt: "Read"})
		if !errors.Is(err, ErrToolCall) {
			t.Fatalf("error = %v", err)
		}
		stored, historyErr := history.Turns(ref)
		if historyErr != nil || len(stored) != 1 {
			t.Fatalf("stored = %+v, %v", stored, historyErr)
		}
		last := stored[0].Messages[len(stored[0].Messages)-1]
		if last.Role != "tool" || !strings.Contains(last.Blocks[0].Text, "No read-only tool bridge") {
			t.Fatalf("tool result = %+v", last)
		}
	})

	t.Run("unknown tool name", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{toolStep("missing", TokenUsage{})}}
		tools := &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}}, result: ToolResult{Text: "ok"}}
		runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "unknown tool", Mode: modeAuto}, provider, tools, nil)
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-unknown", Prompt: "Read"})
		if !errors.Is(err, ErrToolCall) {
			t.Fatalf("error = %v", err)
		}
		if tools.callCount() != 0 {
			t.Fatalf("bridge was called %d times", tools.callCount())
		}
		stored, historyErr := history.Turns(ref)
		if historyErr != nil || len(stored) != 1 {
			t.Fatalf("stored = %+v, %v", stored, historyErr)
		}
		last := stored[0].Messages[len(stored[0].Messages)-1]
		if !strings.Contains(last.Blocks[0].Text, "not available") {
			t.Fatalf("tool result = %+v", last)
		}
	})

	t.Run("bridge call failure", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{toolStep("lookup", TokenUsage{})}}
		tools := &fakeReadOnlyTools{
			definitions: []ToolDefinition{{Name: "lookup"}},
			callErr:     errors.New("bridge exploded"),
		}
		runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "bridge failure", Mode: modeAuto}, provider, tools, nil)
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-bridgefail", Prompt: "Read"})
		if !errors.Is(err, ErrToolCall) || !strings.Contains(err.Error(), "bridge exploded") {
			t.Fatalf("error = %v", err)
		}
		stored, historyErr := history.Turns(ref)
		if historyErr != nil || len(stored) != 1 {
			t.Fatalf("stored = %+v, %v", stored, historyErr)
		}
		last := stored[0].Messages[len(stored[0].Messages)-1]
		if !last.Blocks[0].IsError || !strings.Contains(last.Blocks[0].Text, "bridge exploded") {
			t.Fatalf("tool result = %+v", last)
		}
	})

	t.Run("bridge result marked as error", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{toolStep("lookup", TokenUsage{})}}
		tools := &fakeReadOnlyTools{
			definitions: []ToolDefinition{{Name: "lookup"}},
			result:      ToolResult{Text: "tool failed", IsError: true},
		}
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "tool error", Mode: modeAuto}, provider, tools, nil)
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-toolerror", Prompt: "Read"})
		if !errors.Is(err, ErrToolCall) || !strings.Contains(err.Error(), "tool failed") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestTurnRuntimeToolCallBudgetExhaustion(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{{response: ProviderResponse{Blocks: []ContentBlock{
		toolUseBlock("call-1", "lookup", "{}"),
		toolUseBlock("call-2", "lookup", "{}"),
	}}}}}
	tools := &fakeReadOnlyTools{
		definitions: []ToolDefinition{{Name: "lookup"}},
		result:      ToolResult{Text: "ok"},
	}
	runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "call budget", Mode: modeAuto, BudgetRequests: 2}, provider, tools, nil)
	_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-callbudget", Prompt: "Read twice"})
	if !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("error = %v", err)
	}
	if tools.callCount() != 1 {
		t.Fatalf("bridge calls = %d", tools.callCount())
	}
	stored, historyErr := history.Turns(ref)
	if historyErr != nil || len(stored) != 1 {
		t.Fatalf("stored = %+v, %v", stored, historyErr)
	}
	last := stored[0].Messages[len(stored[0].Messages)-1]
	if last.Role != "tool" || len(last.Blocks) != 2 || !strings.Contains(last.Blocks[1].Text, "budget") {
		t.Fatalf("tool results = %+v", last)
	}
}

func TestTurnRuntimeToolCallCancellationAfterResult(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	provider := &fakeProvider{responses: []providerStep{toolStep("lookup", TokenUsage{})}}
	tools := &fakeReadOnlyTools{
		definitions: []ToolDefinition{{Name: "lookup"}},
		resultFor: func(ToolCall) ToolResult {
			cancel()
			return ToolResult{Text: "ok"}
		},
	}
	runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "late cancel", Mode: modeAuto}, provider, tools, nil)
	_, err := runtime.Run(ctx, TurnRequest{Ref: ref, TurnID: "turn-latecancel", Prompt: "Read"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
}

func TestTurnRuntimeApprovalMatrix(t *testing.T) {
	t.Run("missing approval callback fails closed", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{toolStep("lookup", TokenUsage{})}}
		tools := &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}}, result: ToolResult{Text: "ok"}}
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "no callback"}, provider, tools, nil)
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-nocallback", Prompt: "Read"})
		if !errors.Is(err, ErrApprovalDenied) || !strings.Contains(err.Error(), "no approval callback") {
			t.Fatalf("error = %v", err)
		}
		if tools.callCount() != 0 {
			t.Fatalf("bridge was called %d times", tools.callCount())
		}
	})

	t.Run("approval callback error fails closed", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{toolStep("lookup", TokenUsage{})}}
		tools := &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}}, result: ToolResult{Text: "ok"}}
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "callback error"}, provider, tools,
			func(context.Context, ApprovalRequest) (ApprovalDecision, error) { return "", errors.New("boom") })
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-callbackerr", Prompt: "Read"})
		if !strings.Contains(err.Error(), "agent approval callback") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("cancelled context during approval stops the call", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		provider := &fakeProvider{responses: []providerStep{toolStep("lookup", TokenUsage{})}}
		tools := &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}}, result: ToolResult{Text: "ok"}}
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "approval cancel"}, provider, tools,
			func(context.Context, ApprovalRequest) (ApprovalDecision, error) {
				cancel()
				return ApprovalAllow, nil
			})
		_, err := runtime.Run(ctx, TurnRequest{Ref: ref, TurnID: "turn-approvalcancel", Prompt: "Read"})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
		if tools.callCount() != 0 {
			t.Fatalf("bridge was called %d times", tools.callCount())
		}
	})

	t.Run("unknown approval decision fails closed", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{toolStep("lookup", TokenUsage{})}}
		tools := &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}}, result: ToolResult{Text: "ok"}}
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "unknown decision"}, provider, tools,
			func(context.Context, ApprovalRequest) (ApprovalDecision, error) {
				return ApprovalDecision("maybe"), nil
			})
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-unknowndecision", Prompt: "Read"})
		if !errors.Is(err, ErrApprovalDenied) || !strings.Contains(err.Error(), "unknown approval decision") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("never-auto operation requires approval even in auto mode", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{toolStep("git_push", TokenUsage{})}}
		tools := &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "git_push"}}, result: ToolResult{Text: "ok"}}
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "never auto", Mode: modeAuto, AllowedTools: []string{"git_push"}}, provider, tools,
			func(context.Context, ApprovalRequest) (ApprovalDecision, error) { return ApprovalDeny, nil })
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-neverauto", Prompt: "Push"})
		if !errors.Is(err, ErrApprovalDenied) {
			t.Fatalf("error = %v", err)
		}
		if tools.callCount() != 0 {
			t.Fatalf("bridge was called %d times", tools.callCount())
		}
	})

	t.Run("allowed tools bypass approval in ask mode", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{
			toolStep("lookup", TokenUsage{}),
			textStep("done", TokenUsage{}),
		}}
		tools := &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}}, result: ToolResult{Text: "ok"}}
		// A nil callback would fail the turn if approval were requested.
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "allowed tools", AllowedTools: []string{"lookup"}}, provider, tools, nil)
		turn, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-allowedtools", Prompt: "Read", MaxSteps: 4})
		if err != nil {
			t.Fatalf("run turn: %v", err)
		}
		if tools.callCount() != 1 || turn.Text != "done" {
			t.Fatalf("tools = %d, turn = %+v", tools.callCount(), turn)
		}
	})
}

func TestTurnRuntimeProviderFailureMapping(t *testing.T) {
	t.Run("deadline error passes through unwrapped", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{{err: context.DeadlineExceeded}}}
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "deadline"}, provider, nil, nil)
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-deadline", Prompt: "Wait"})
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrProviderCall) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("empty provider error gets a fallback message", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{{err: errors.New("")}}}
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "empty error"}, provider, nil, nil)
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-emptyerror", Prompt: "Fail"})
		if !errors.Is(err, ErrProviderCall) || !strings.Contains(err.Error(), "unspecified error") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestTurnRuntimeEmitterLimits(t *testing.T) {
	t.Run("delta count cap stops the step", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{{
			response: ProviderResponse{Blocks: []ContentBlock{{Type: "text", Text: "x"}}},
			deltas:   make([]StreamDelta, maxDeltasPerStep+1),
		}}}
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "delta cap"}, provider, nil, nil)
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-deltacap", Prompt: "Stream"})
		if err == nil || !strings.Contains(err.Error(), "safety limit") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("accumulated text cap stops the step", func(t *testing.T) {
		deltas := make([]StreamDelta, 5)
		for index := range deltas {
			deltas[index] = StreamDelta{Type: "text", Text: strings.Repeat("x", maxDeltaBytes)}
		}
		provider := &fakeProvider{responses: []providerStep{{
			response: ProviderResponse{Blocks: []ContentBlock{{Type: "text", Text: "x"}}},
			deltas:   deltas,
		}}}
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "text cap"}, provider, nil, nil)
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-textcap", Prompt: "Stream"})
		if err == nil || !strings.Contains(err.Error(), "safety limit") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("cancelled context inside a delta stops the turn", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		provider := &fakeProvider{responses: []providerStep{{
			response: ProviderResponse{Blocks: []ContentBlock{{Type: "text", Text: "x"}}},
			deltas:   []StreamDelta{{Type: "text", Text: "a"}, {Type: "text", Text: "b"}},
		}}}
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "delta cancel"}, provider, nil, nil)
		_, err := runtime.Run(ctx, TurnRequest{
			Ref: ref, TurnID: "turn-deltacancel", Prompt: "Stream",
			OnDelta: func(StreamDelta) error {
				cancel()
				return nil
			},
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("provider ignoring emit errors surfaces the sticky failure", func(t *testing.T) {
		callbackErr := errors.New("stop rendering")
		provider := providerFunc(func(_ context.Context, _ ProviderRequest, emit DeltaCallback) (ProviderResponse, error) {
			_ = emit(StreamDelta{Type: "text", Text: "a"})
			_ = emit(StreamDelta{Type: "text", Text: "b"})
			return ProviderResponse{Blocks: []ContentBlock{{Type: "text", Text: "answer"}}}, nil
		})
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "sticky emitter"}, provider, nil, nil)
		_, err := runtime.Run(t.Context(), TurnRequest{
			Ref: ref, TurnID: "turn-sticky", Prompt: "Stream",
			OnDelta: func(StreamDelta) error { return callbackErr },
		})
		if !errors.Is(err, ErrProviderCall) || !strings.Contains(err.Error(), "stop rendering") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("provider cancelling the context is observed after completion", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		provider := providerFunc(func(context.Context, ProviderRequest, DeltaCallback) (ProviderResponse, error) {
			cancel()
			return ProviderResponse{Blocks: []ContentBlock{{Type: "text", Text: "hi"}}}, nil
		})
		runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "provider cancel"}, provider, nil, nil)
		_, err := runtime.Run(ctx, TurnRequest{Ref: ref, TurnID: "turn-providercancel", Prompt: "Hi"})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestTurnRuntimeToolDefinitionRejections(t *testing.T) {
	manyDefinitions := make([]ToolDefinition, maxToolDefinitions+1)
	for index := range manyDefinitions {
		manyDefinitions[index] = ToolDefinition{Name: fmt.Sprintf("tool-%d", index)}
	}
	for _, test := range []struct {
		name        string
		tools       *fakeReadOnlyTools
		wantText    string
		wantToolErr bool
	}{
		{name: "listing failure", tools: &fakeReadOnlyTools{listErr: errors.New("list failed")}, wantText: "list failed", wantToolErr: true},
		{name: "too many definitions", tools: &fakeReadOnlyTools{definitions: manyDefinitions}, wantText: "safety limit"},
		{name: "invalid tool name", tools: &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "bad name!"}}}, wantText: "tool name is invalid"},
		{name: "duplicate tool names", tools: &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}, {Name: "lookup"}}}, wantText: "must be unique"},
		{name: "invalid input schema", tools: &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup", InputSchema: "not json"}}}, wantText: "must be valid JSON"},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider := &fakeProvider{responses: []providerStep{textStep("done", TokenUsage{})}}
			runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "definitions"}, provider, test.tools, nil)
			_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-definitions", Prompt: "List"})
			if err == nil || !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("error = %v", err)
			}
			if test.wantToolErr && !errors.Is(err, ErrToolCall) {
				t.Fatalf("error = %v, want ErrToolCall", err)
			}
			if provider.callCount() != 0 {
				t.Fatalf("provider was called %d times", provider.callCount())
			}
		})
	}
}

func TestTurnRuntimeListToolsCancellationStopsBeforeFirstStep(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	provider := &fakeProvider{responses: []providerStep{textStep("done", TokenUsage{})}}
	tools := cancelOnListTools{
		fakeReadOnlyTools: &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}}},
		cancel:            cancel,
	}
	runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "list cancel"}, provider, tools, nil)
	_, err := runtime.Run(ctx, TurnRequest{Ref: ref, TurnID: "turn-listcancel", Prompt: "List"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
	if provider.callCount() != 0 {
		t.Fatalf("provider was called %d times", provider.callCount())
	}
}

func TestTurnRuntimeConversationLimits(t *testing.T) {
	t.Run("message count cap rejects the next turn", func(t *testing.T) {
		provider := &fakeProvider{responses: []providerStep{textStep("done", TokenUsage{})}}
		runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "conversation messages"}, provider, nil, nil)
		messages := make([]Message, maxConversationMessages)
		for index := range messages {
			messages[index] = Message{Role: "user", Blocks: []ContentBlock{{Type: "text", Text: "x"}}}
		}
		if _, err := history.RecordTurn(ref, Turn{ID: "turn-big", Messages: messages}); err != nil {
			t.Fatal(err)
		}
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-after-big", Prompt: "hi"})
		if err == nil || !strings.Contains(err.Error(), "message limit") {
			t.Fatalf("error = %v", err)
		}
		if provider.callCount() != 0 {
			t.Fatalf("provider was called %d times", provider.callCount())
		}
	})

	t.Run("conversation byte cap rejects the next turn", func(t *testing.T) {
		// The cap is 4 MiB and blocks sanitize to at most 256 KiB each, so the
		// test necessarily moves ~4 MiB through storage and sanitization.
		provider := &fakeProvider{responses: []providerStep{textStep("done", TokenUsage{})}}
		runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "conversation bytes"}, provider, nil, nil)
		huge := strings.Repeat("x", maxTextBlockBytes)
		messages := make([]Message, 16)
		for index := range messages {
			messages[index] = Message{Role: "user", Blocks: []ContentBlock{{Type: "text", Text: huge}}}
		}
		if _, err := history.RecordTurn(ref, Turn{ID: "turn-huge", Messages: messages}); err != nil {
			t.Fatal(err)
		}
		_, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-after-huge", Prompt: "hi"})
		if err == nil || !strings.Contains(err.Error(), "byte limit") {
			t.Fatalf("error = %v", err)
		}
		if provider.callCount() != 0 {
			t.Fatalf("provider was called %d times", provider.callCount())
		}
	})
}
