package agentmode

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestTurnRuntimeRedactsAndBoundsUntrustedOutput(t *testing.T) {
	const secret = "private-token-value"
	huge := strings.Repeat("ä", maxTextBlockBytes)
	first := toolStep("lookup", TokenUsage{Input: 1})
	first.deltas = []StreamDelta{{Type: "text", Text: "partial " + secret}}
	second := textStep("answer "+secret+huge, TokenUsage{Output: 1, Cost: 1, CostCurrency: secret + strings.Repeat("X", 40)})
	second.deltas = []StreamDelta{{Type: "text", Text: secret + huge}}
	provider := &fakeProvider{responses: []providerStep{first, second}}
	tools := &fakeReadOnlyTools{
		definitions: []ToolDefinition{{Name: "lookup"}},
		resultFor: func(ToolCall) ToolResult {
			return ToolResult{Text: "tool " + secret + strings.Repeat("x", maxStoredToolResultBytes*2)}
		},
	}
	runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "hostile output", Mode: modeAuto}, provider, tools, nil, secret)
	var deltaText strings.Builder
	turn, err := runtime.Run(t.Context(), TurnRequest{
		Ref: ref, TurnID: "turn-hostile", Prompt: "Inspect", MaxSteps: 3,
		OnDelta: func(delta StreamDelta) error {
			if strings.Contains(delta.Text, secret) {
				t.Errorf("delta leaked a secret: %q", delta.Text)
			}
			if len(delta.Text) > maxDeltaBytes || !utf8.ValidString(delta.Text) {
				t.Errorf("delta was not bounded UTF-8: bytes=%d valid=%v", len(delta.Text), utf8.ValidString(delta.Text))
			}
			deltaText.WriteString(delta.Text)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("hostile output turn: %v", err)
	}
	if strings.Contains(turn.Text, secret) || strings.Contains(deltaText.String(), secret) {
		t.Fatalf("provider output leaked a secret")
	}
	if len(turn.Text) > maxTextBlockBytes || !utf8.ValidString(turn.Text) {
		t.Fatalf("turn text was not bounded UTF-8: bytes=%d", len(turn.Text))
	}
	stored, err := history.Turns(ref)
	if err != nil || len(stored) != 1 {
		t.Fatalf("hostile history = %+v, %v", stored, err)
	}
	toolText := stored[0].Messages[2].Blocks[0].Text
	if len(toolText) > maxStoredToolResultBytes+200 || !utf8.ValidString(toolText) || strings.Contains(toolText, secret) || !strings.Contains(toolText, "not kept") {
		t.Fatalf("tool result was not bounded and redacted: bytes=%d", len(toolText))
	}
	encoded, err := jsonv1.Marshal(stored[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), secret) {
		t.Fatalf("persisted turn leaked a secret: %s", encoded)
	}
	if len(stored[0].Usage.CostCurrency) > maxCostCurrencyBytes || strings.Contains(stored[0].Usage.CostCurrency, secret) {
		t.Fatalf("usage currency was not bounded and redacted: %q", stored[0].Usage.CostCurrency)
	}
}

func TestTurnRuntimeRedactsProviderErrors(t *testing.T) {
	const secret = "provider-password"
	provider := &fakeProvider{responses: []providerStep{{err: errors.New("upstream rejected " + secret)}}}
	runtime, history, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "provider error"}, provider, nil, nil, secret)
	turn, err := runtime.Run(t.Context(), TurnRequest{Ref: ref, TurnID: "turn-error", Prompt: "Fail safely"})
	if !errors.Is(err, ErrProviderCall) {
		t.Fatalf("provider error = %v", err)
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(turn.Error, secret) {
		t.Fatalf("provider error leaked a secret: %v, %q", err, turn.Error)
	}
	stored, historyErr := history.Turns(ref)
	if historyErr != nil || len(stored) != 1 || strings.Contains(stored[0].Error, secret) {
		t.Fatalf("provider error history = %+v, %v", stored, historyErr)
	}
}

func TestTurnRuntimeRunsDifferentThreadsIndependently(t *testing.T) {
	release := make(chan struct{})
	provider := &fakeProvider{
		responses: []providerStep{textStep("one", TokenUsage{Output: 1}), textStep("two", TokenUsage{Output: 1})},
		release:   release,
	}
	runtime, history, firstRef, _ := newTurnRuntimeFixture(t, Thread{ID: "thread-one", Title: "one"}, provider, nil, nil)
	second, err := history.StartThread(Thread{
		ID: "thread-two", Workspace: firstRef.Workspace, WorkspaceID: firstRef.WorkspaceID, Title: "two",
	})
	if err != nil {
		t.Fatal(err)
	}
	secondRef := refForScope(second.ID, defaultTestScope())
	var wait sync.WaitGroup
	errorsFound := make(chan error, 2)
	for _, item := range []struct {
		ref    ThreadRef
		turnID string
		prompt string
	}{{firstRef, "turn-one", "one"}, {secondRef, "turn-two", "two"}} {
		wait.Go(func() {
			_, err := runtime.Run(t.Context(), TurnRequest{Ref: item.ref, TurnID: item.turnID, Prompt: item.prompt})
			if err != nil {
				errorsFound <- err
			}
		})
	}
	deadline := time.Now().Add(2 * time.Second)
	for provider.callCount() != 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if provider.callCount() != 2 {
		t.Fatal("different threads did not enter the provider independently")
	}
	close(release)
	wait.Wait()
	close(errorsFound)
	for err := range errorsFound {
		t.Error(err)
	}
	if provider.peakActive() != 2 {
		t.Fatalf("different threads were serialized globally: peak=%d", provider.peakActive())
	}
	for _, ref := range []ThreadRef{firstRef, secondRef} {
		stored, err := history.Turns(ref)
		if err != nil || len(stored) != 1 {
			t.Fatalf("thread %s turns = %+v, %v", ref.ThreadID, stored, err)
		}
	}
}

func TestTurnRuntimeDeltaCallbackErrorStopsProvider(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{{
		response: ProviderResponse{Blocks: []ContentBlock{{Type: "text", Text: "answer"}}},
		deltas:   []StreamDelta{{Type: "text", Text: "answer"}},
	}}}
	runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "callback"}, provider, nil, nil)
	callbackErr := errors.New("stop rendering")
	_, err := runtime.Run(t.Context(), TurnRequest{
		Ref: ref, TurnID: "turn-callback", Prompt: "Stream",
		OnDelta: func(StreamDelta) error { return callbackErr },
	})
	if !errors.Is(err, ErrProviderCall) || !strings.Contains(err.Error(), "stop rendering") {
		t.Fatalf("delta callback error = %v", err)
	}
	if provider.callCount() != 1 {
		t.Fatalf("callback error allowed another provider call: %d", provider.callCount())
	}
}

func TestTurnRuntimeContextCancellationReachesBridge(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{toolStep("lookup", TokenUsage{Input: 1})}}
	tools := &fakeReadOnlyTools{definitions: []ToolDefinition{{Name: "lookup"}}, release: make(chan struct{})}
	runtime, _, ref, _ := newTurnRuntimeFixture(t, Thread{Title: "bridge cancel", Mode: modeAuto}, provider, tools, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := runtime.Run(ctx, TurnRequest{Ref: ref, TurnID: "turn-bridge-cancel", Prompt: "Cancel bridge"})
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for tools.callCount() != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if tools.callCount() != 1 {
		t.Fatal("bridge did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("bridge cancellation = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("bridge cancellation did not return")
	}
}
