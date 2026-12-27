package agentmode

import (
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"time"
)

func approvalToolFixture(t *testing.T, responses []providerStep) serviceFixture {
	t.Helper()
	tools := &fakeReadOnlyTools{
		definitions: []ToolDefinition{{Name: "lookup", InputSchema: `{"type":"object"}`}},
		result:      ToolResult{Text: "record-1"},
	}
	fixture := newServiceFixture(t, serviceFixtureOptions{
		provider: &fakeProvider{responses: responses}, tools: tools,
		thread: Thread{Title: "approval", Mode: modeAsk, Model: "fake"},
	})
	return fixture
}

func TestServiceApprovalAllowIsScopedAndRunsTool(t *testing.T) {
	fixture := approvalToolFixture(t, []providerStep{
		toolStep("lookup", TokenUsage{Input: 1}),
		textStep("done", TokenUsage{Output: 1}),
	})
	tools := fixture.service.runtime.tools.(*fakeReadOnlyTools)
	if _, err := fixture.service.StartTurn(t.Context(), TurnRequest{Ref: fixture.ref, TurnID: "turn-allow", Prompt: "lookup"}); err != nil {
		t.Fatal(err)
	}
	waitForAdapterCondition(t, func() bool { return len(fixture.recorder.named(EventApprovalPending)) == 1 })
	pendingEvents := fixture.recorder.named(EventApprovalPending)
	pending := pendingEvents[0].(PendingApproval)
	if pending.Ref != fixture.ref || pending.ThreadID != fixture.ref.ThreadID || pending.TurnID != "turn-allow" || pending.ToolUseID != "call-1" {
		t.Fatalf("pending approval = %+v", pending)
	}
	encoded, err := json.Marshal(pending)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"chatId"`) || !strings.Contains(string(encoded), `"turnId"`) || !strings.Contains(string(encoded), `"ref"`) {
		t.Fatalf("approval wire shape = %s", encoded)
	}
	otherRef := fixture.ref
	otherRef.WorkspaceID = "other"
	if err := fixture.service.ResolveApproval(otherRef, "turn-allow", "call-1", ApprovalAllow); !errors.Is(err, ErrApprovalNotFound) {
		t.Fatalf("cross-scope resolution = %v", err)
	}
	pendingList, err := fixture.service.PendingApprovals(defaultTestScope())
	if err != nil || len(pendingList) != 1 {
		t.Fatalf("pending list = %+v, %v", pendingList, err)
	}
	if err := fixture.service.ResolveApproval(fixture.ref, "turn-allow", "call-1", ApprovalAllow); err != nil {
		t.Fatal(err)
	}
	waitForAdapterCondition(t, func() bool { return len(fixture.recorder.named(EventTurnFinished)) == 1 })
	if tools.callCount() != 1 {
		t.Fatalf("allowed tool ran %d times", tools.callCount())
	}
	finished := fixture.recorder.named(EventTurnFinished)[0].(Turn)
	if finished.Error != "" || finished.Text != "done" {
		t.Fatalf("allowed turn = %+v", finished)
	}
}

func TestServiceApprovalDenyAndUnknownDecisionFailClosed(t *testing.T) {
	for _, test := range []struct {
		name        string
		decision    ApprovalDecision
		wantResolve error
	}{
		{name: "deny", decision: ApprovalDeny},
		{name: "unknown", decision: ApprovalDecision("perhaps"), wantResolve: ErrApprovalDenied},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := approvalToolFixture(t, []providerStep{toolStep("lookup", TokenUsage{Input: 1})})
			tools := fixture.service.runtime.tools.(*fakeReadOnlyTools)
			if _, err := fixture.service.StartTurn(t.Context(), TurnRequest{Ref: fixture.ref, TurnID: "turn-deny", Prompt: "lookup"}); err != nil {
				t.Fatal(err)
			}
			waitForAdapterCondition(t, func() bool { return len(fixture.recorder.named(EventApprovalPending)) == 1 })
			err := fixture.service.ResolveApproval(fixture.ref, "turn-deny", "call-1", test.decision)
			if test.wantResolve == nil && err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if test.wantResolve != nil && !errors.Is(err, test.wantResolve) {
				t.Fatalf("resolve error = %v", err)
			}
			waitForAdapterCondition(t, func() bool { return len(fixture.recorder.named(EventTurnFinished)) == 1 })
			if tools.callCount() != 0 {
				t.Fatalf("denied tool ran %d times", tools.callCount())
			}
			finished := fixture.recorder.named(EventTurnFinished)[0].(Turn)
			if finished.Error == "" {
				t.Fatalf("denied turn had no error: %+v", finished)
			}
		})
	}
}

func TestServiceApprovalTimeoutFailsClosed(t *testing.T) {
	fixture := approvalToolFixture(t, []providerStep{toolStep("lookup", TokenUsage{Input: 1})})
	tools := fixture.service.runtime.tools.(*fakeReadOnlyTools)
	fixture.service.approvals.timeout = 20 * time.Millisecond
	if _, err := fixture.service.StartTurn(t.Context(), TurnRequest{Ref: fixture.ref, TurnID: "turn-timeout", Prompt: "lookup"}); err != nil {
		t.Fatal(err)
	}
	waitForAdapterCondition(t, func() bool { return len(fixture.recorder.named(EventTurnFinished)) == 1 })
	if tools.callCount() != 0 {
		t.Fatalf("timed-out tool ran %d times", tools.callCount())
	}
	finished := fixture.recorder.named(EventTurnFinished)[0].(Turn)
	if !strings.Contains(finished.Error, "approval timed out") {
		t.Fatalf("timeout error = %q", finished.Error)
	}
	resolved := fixture.recorder.named(EventApprovalResolved)
	if len(resolved) != 1 {
		t.Fatalf("resolved events = %+v", resolved)
	}
	approval := resolved[0].(PendingApproval)
	if approval.Decision != ApprovalDeny || !strings.Contains(approval.Error, "timed out") {
		t.Fatalf("timeout resolution = %+v", approval)
	}
}

func TestServiceRemovingEmitterCancelsPendingApproval(t *testing.T) {
	fixture := approvalToolFixture(t, []providerStep{toolStep("lookup", TokenUsage{Input: 1})})
	tools := fixture.service.runtime.tools.(*fakeReadOnlyTools)
	if _, err := fixture.service.StartTurn(t.Context(), TurnRequest{Ref: fixture.ref, TurnID: "turn-no-emitter", Prompt: "lookup"}); err != nil {
		t.Fatal(err)
	}
	waitForAdapterCondition(t, func() bool { return len(fixture.recorder.named(EventApprovalPending)) == 1 })
	fixture.service.SetEventEmitter(nil)
	waitForAdapterCondition(t, func() bool {
		turns, err := fixture.history.Turns(fixture.ref)
		return err == nil && len(turns) == 1
	})
	if tools.callCount() != 0 {
		t.Fatalf("tool ran after emitter removal: %d", tools.callCount())
	}
	turns, err := fixture.history.Turns(fixture.ref)
	if err != nil || !strings.Contains(turns[0].Error, "context canceled") {
		t.Fatalf("emitter removal turn = %+v, %v", turns, err)
	}
}
