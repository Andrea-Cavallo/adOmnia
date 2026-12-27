package agentmode

import (
	"encoding/json/v2"
	"errors"
	"strings"
	"sync"
	"testing"
)

type recordedServiceEvent struct {
	name    string
	payload any
}

type serviceEventRecorder struct {
	mu     sync.Mutex
	events []recordedServiceEvent
}

func (r *serviceEventRecorder) emit(name string, payload any) {
	r.mu.Lock()
	r.events = append(r.events, recordedServiceEvent{name: name, payload: payload})
	r.mu.Unlock()
}

func (r *serviceEventRecorder) named(name string) []any {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []any{}
	for _, event := range r.events {
		if event.name == name {
			out = append(out, event.payload)
		}
	}
	return out
}

type serviceFixtureOptions struct {
	provider Provider
	tools    ReadOnlyToolBridge
	thread   Thread
	secrets  []string
	emit     EventEmitter
}

type serviceFixture struct {
	service  *Service
	history  *History
	thread   Thread
	ref      ThreadRef
	recorder *serviceEventRecorder
}

func newServiceFixture(t *testing.T, options serviceFixtureOptions) serviceFixture {
	t.Helper()
	openTestStorage(t)
	history := &History{}
	recorder := &serviceEventRecorder{}
	emitter := options.emit
	if emitter == nil {
		emitter = recorder.emit
	}
	service := NewService(ServiceConfig{
		Provider: options.provider, History: history, Tools: options.tools,
		Secrets: options.secrets, Emit: emitter,
	})
	t.Cleanup(func() { _ = service.Shutdown() })
	scope := defaultTestScope()
	options.thread.Workspace = scope.Workspace
	options.thread.WorkspaceID = scope.WorkspaceID
	if options.thread.ID == "" {
		options.thread.ID = "thread-service"
	}
	created, err := history.StartThread(options.thread)
	if err != nil {
		t.Fatalf("start service thread: %v", err)
	}
	return serviceFixture{
		service: service, history: history, thread: created,
		ref: refForScope(created.ID, scope), recorder: recorder,
	}
}

func TestServiceStartTurnEmitsAndPersists(t *testing.T) {
	step := textStep("done", TokenUsage{Output: 1})
	step.deltas = []StreamDelta{{Type: "text", Text: "done"}}
	provider := &fakeProvider{responses: []providerStep{step}}
	fixture := newServiceFixture(t, serviceFixtureOptions{provider: provider, thread: Thread{Title: "service", Model: "fake"}})
	handle, err := fixture.service.StartTurn(t.Context(), TurnRequest{
		Ref: fixture.ref, TurnID: "turn-service", Prompt: "hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	if handle.ThreadID != fixture.ref.ThreadID || handle.TurnID != "turn-service" || handle.Status != "running" {
		t.Fatalf("handle = %+v", handle)
	}
	encoded, err := json.Marshal(handle)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"chatId"`) || !strings.Contains(string(encoded), `"turnId"`) {
		t.Fatalf("handle wire shape = %s", encoded)
	}
	waitForAdapterCondition(t, func() bool { return len(fixture.recorder.named(EventTurnFinished)) == 1 })
	deltas := fixture.recorder.named(EventTurnDelta)
	if len(deltas) != 1 {
		t.Fatalf("deltas = %+v", deltas)
	}
	delta := deltas[0].(StreamDelta)
	if delta.ThreadID != fixture.ref.ThreadID || delta.TurnID != "turn-service" || delta.Text != "done" {
		t.Fatalf("delta = %+v", delta)
	}
	finished := fixture.recorder.named(EventTurnFinished)[0].(Turn)
	if finished.Text != "done" || finished.Error != "" {
		t.Fatalf("finished turn = %+v", finished)
	}
	turns, err := fixture.history.Turns(fixture.ref)
	if err != nil || len(turns) != 1 || turns[0].Text != "done" {
		t.Fatalf("history = %+v, %v", turns, err)
	}
}

func TestServiceSerializesOnlyTheSameThread(t *testing.T) {
	release := make(chan struct{})
	provider := &fakeProvider{
		responses: []providerStep{textStep("one", TokenUsage{}), textStep("two", TokenUsage{})},
		release:   release,
	}
	fixture := newServiceFixture(t, serviceFixtureOptions{provider: provider, thread: Thread{Title: "first"}})
	other, err := fixture.service.CreateThread(Thread{
		ID: "thread-other", Workspace: fixture.ref.Workspace, WorkspaceID: fixture.ref.WorkspaceID, Title: "other",
	})
	if err != nil {
		t.Fatal(err)
	}
	otherRef := refForScope(other.ID, defaultTestScope())
	if _, err := fixture.service.StartTurn(t.Context(), TurnRequest{Ref: fixture.ref, TurnID: "turn-first", Prompt: "first"}); err != nil {
		t.Fatal(err)
	}
	waitForAdapterCondition(t, func() bool { return provider.callCount() == 1 })
	if _, err := fixture.service.StartTurn(t.Context(), TurnRequest{Ref: fixture.ref, TurnID: "turn-duplicate", Prompt: "duplicate"}); !errors.Is(err, ErrTurnInProgress) {
		t.Fatalf("duplicate start = %v", err)
	}
	if _, err := fixture.service.StartTurn(t.Context(), TurnRequest{Ref: otherRef, TurnID: "turn-other", Prompt: "other"}); err != nil {
		t.Fatalf("independent thread start: %v", err)
	}
	waitForAdapterCondition(t, func() bool { return provider.callCount() == 2 })
	close(release)
	waitForAdapterCondition(t, func() bool { return len(fixture.recorder.named(EventTurnFinished)) == 2 })
	if provider.peakActive() != 2 {
		t.Fatalf("threads were globally serialized: peak=%d", provider.peakActive())
	}
}

func TestServiceCancelTurnStopsProvider(t *testing.T) {
	started := make(chan struct{})
	provider := &fakeProvider{started: started, waitForCancel: true}
	fixture := newServiceFixture(t, serviceFixtureOptions{provider: provider, thread: Thread{Title: "cancel"}})
	if _, err := fixture.service.StartTurn(t.Context(), TurnRequest{Ref: fixture.ref, TurnID: "turn-cancel", Prompt: "wait"}); err != nil {
		t.Fatal(err)
	}
	<-started
	if !fixture.service.CancelTurn(fixture.ref) {
		t.Fatal("active turn was not cancelled")
	}
	waitForAdapterCondition(t, func() bool { return len(fixture.recorder.named(EventTurnFinished)) == 1 })
	finished := fixture.recorder.named(EventTurnFinished)[0].(Turn)
	if !strings.Contains(finished.Error, "context canceled") {
		t.Fatalf("finished error = %q", finished.Error)
	}
	if fixture.service.CancelTurn(refForScope("missing", defaultTestScope())) {
		t.Fatal("unknown turn reported cancellation")
	}
}

func TestServiceStartRequiresEventEmitter(t *testing.T) {
	provider := &fakeProvider{responses: []providerStep{textStep("done", TokenUsage{})}}
	fixture := newServiceFixture(t, serviceFixtureOptions{provider: provider, thread: Thread{Title: "no events"}})
	fixture.service.SetEventEmitter(nil)
	if _, err := fixture.service.StartTurn(t.Context(), TurnRequest{Ref: fixture.ref, Prompt: "hello"}); err == nil {
		t.Fatal("turn started without an event emitter")
	}
	if provider.callCount() != 0 {
		t.Fatalf("provider ran %d times without events", provider.callCount())
	}
}
