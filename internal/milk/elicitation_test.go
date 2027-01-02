package milk

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type promptOutcome struct {
	response PromptResponse
	err      error
}

func promptInBackground(manager *Manager, request PromptRequest) <-chan promptOutcome {
	done := make(chan promptOutcome, 1)
	go func() {
		response, err := manager.Prompt(context.Background(), request)
		done <- promptOutcome{response, err}
	}()
	return done
}

func TestElicitationForm(t *testing.T) {
	tests := []struct {
		name, mode, scope, action string
		content                   map[string]any
		want                      string
	}{
		{"accept", "form", "", "accept", map[string]any{"alpha": 3, "zeta": "pg"}, `{"action":"accept","content":{"alpha":3,"zeta":"pg"}}`},
		{"skip", "form", "", "decline", nil, `{"action":"decline"}`},
		{"unknown action cancels", "form", "", "whatever", nil, `{"action":"cancel"}`},
		{"nobody watches a task", "form", "task-1", "", nil, `{"action":"decline"}`},
		{"only forms are supported", "url", "", "", nil, "method not found"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manager, events := newFakeAgentManager(t, "v1")
			if err := manager.Start(); err != nil {
				t.Fatal(err)
			}
			done := promptInBackground(manager, PromptRequest{Token: "q", Root: t.TempDir(), SessionKey: test.scope, Message: "question " + test.mode})
			if test.action != "" {
				waitUntil(t, "the question", func() bool { _, ok := events.find("fixture.elicitation"); return ok })
				payload, _ := events.find("fixture.elicitation")
				event := payload.(ElicitationEvent)
				if event.Message != "Which database?" || strings.Index(string(event.Schema), "zeta") > strings.Index(string(event.Schema), "alpha") {
					t.Fatalf("event = %+v, want the message and the fields in the agent's order", event)
				}
				manager.RespondElicitation("unknown", "accept", nil)
				manager.RespondElicitation(event.RequestID, test.action, test.content)
				manager.RespondElicitation(event.RequestID, "accept", nil) // a second answer changes nothing
			}
			outcome := <-done
			if outcome.err != nil || !strings.Contains(outcome.response.MessageID, test.want) {
				t.Fatalf("agent got %q (%v), want %q", outcome.response.MessageID, outcome.err, test.want)
			}
			if _, shown := events.find("fixture.elicitationResolved"); shown != (test.action != "") {
				t.Fatalf("elicitationResolved published = %v", shown)
			}
		})
	}
}

func TestStoppingTheTurnClosesItsQuestion(t *testing.T) {
	manager, events := newFakeAgentManager(t, "v1")
	if err := manager.Start(); err != nil {
		t.Fatal(err)
	}
	done := promptInBackground(manager, PromptRequest{Token: "q", Root: t.TempDir(), Message: "question form"})
	waitUntil(t, "the question", func() bool { _, ok := events.find("fixture.elicitation"); return ok })
	manager.CancelPrompt("q")
	if outcome := <-done; !strings.Contains(outcome.response.MessageID, `"cancel"`) {
		t.Fatalf("outcome = %+v, want a cancelled question", outcome)
	}
}

func TestSteerJoinsTheRunningTurn(t *testing.T) {
	manager, _ := newFakeAgentManager(t, "v1")
	if err := manager.Start(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := manager.Steer(ctx, "slow-1", "use tabs"); !errors.Is(err, ErrNoRunningTurn) {
		t.Fatalf("no turn: %v", err)
	}
	done := promptInBackground(manager, PromptRequest{Token: "slow-1", Root: t.TempDir(), Message: "slow"})
	waitUntil(t, "the turn", func() bool { id, _ := manager.sessionForToken("slow-1"); return id != "" })
	if err := manager.Steer(ctx, "slow-1", "  "); err == nil {
		t.Fatal("an empty message was sent")
	}
	if err := manager.Steer(ctx, "slow-1", "use tabs"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the steered message", func() bool { return logHas(manager, "use tabs") && logHas(manager, "promptRequired") })
	if err := manager.Steer(ctx, "slow-1", "too late"); !errors.Is(err, ErrNoRunningTurn) {
		t.Fatalf("turn over on the agent side: %v", err)
	}
	manager.CancelPrompt("slow-1")
	<-done
}

func TestSteerNeedsAnAgentThatAnnouncesIt(t *testing.T) {
	manager, _ := newFakeAgentManager(t, "no-steering")
	if err := manager.Start(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Steer(context.Background(), "x", "hi"); err == nil || !strings.Contains(err.Error(), "does not accept messages") {
		t.Fatalf("err = %v", err)
	}
}
