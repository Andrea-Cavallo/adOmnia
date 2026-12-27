package agentmode

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type closableServiceProvider struct {
	*fakeProvider
	closed atomic.Bool
}

func (p *closableServiceProvider) Close() error {
	p.closed.Store(true)
	return nil
}

type closableServiceTools struct {
	*fakeReadOnlyTools
	closed atomic.Bool
}

func (t *closableServiceTools) Close() error {
	t.closed.Store(true)
	return nil
}

func TestServiceShutdownCancelsWorkAndClosesAdapters(t *testing.T) {
	started := make(chan struct{})
	provider := &closableServiceProvider{fakeProvider: &fakeProvider{started: started, waitForCancel: true}}
	tools := &closableServiceTools{fakeReadOnlyTools: &fakeReadOnlyTools{}}
	fixture := newServiceFixture(t, serviceFixtureOptions{provider: provider, tools: tools, thread: Thread{Title: "shutdown"}})
	if _, err := fixture.service.StartTurn(t.Context(), TurnRequest{Ref: fixture.ref, TurnID: "turn-shutdown", Prompt: "wait"}); err != nil {
		t.Fatal(err)
	}
	<-started
	shutdownDone := make(chan error, 1)
	go func() { shutdownDone <- fixture.service.Shutdown() }()
	select {
	case err := <-shutdownDone:
		if err != nil {
			t.Fatalf("shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("service shutdown did not finish")
	}
	if !provider.closed.Load() || !tools.closed.Load() {
		t.Fatalf("adapter close flags: provider=%v tools=%v", provider.closed.Load(), tools.closed.Load())
	}
	finishedEvents := fixture.recorder.named(EventTurnFinished)
	if len(finishedEvents) != 1 || !strings.Contains(finishedEvents[0].(Turn).Error, "context canceled") {
		t.Fatalf("shutdown events = %+v", finishedEvents)
	}
	if _, err := fixture.service.StartTurn(t.Context(), TurnRequest{Ref: fixture.ref, Prompt: "after"}); !errors.Is(err, ErrAdapterClosed) {
		t.Fatalf("start after shutdown = %v", err)
	}
	if err := fixture.service.Shutdown(); err != nil {
		t.Fatalf("second shutdown: %v", err)
	}
}

func TestServiceConcurrentStartCancelAndShutdown(t *testing.T) {
	responses := make([]providerStep, 512)
	provider := &fakeProvider{responses: responses}
	fixture := newServiceFixture(t, serviceFixtureOptions{provider: provider, thread: Thread{Title: "race"}})
	const (
		workerCount = 6
		iterations  = 15
	)
	var workers sync.WaitGroup
	errorsFound := make(chan error, workerCount*iterations)
	for worker := range workerCount {
		workers.Go(func() {
			for iteration := range iterations {
				turnID := fmt.Sprintf("turn-%d-%d", worker, iteration)
				_, err := fixture.service.StartTurn(t.Context(), TurnRequest{Ref: fixture.ref, TurnID: turnID, Prompt: "race"})
				if err != nil && !errors.Is(err, ErrTurnInProgress) && !errors.Is(err, ErrAdapterClosed) {
					errorsFound <- fmt.Errorf("start %s: %w", turnID, err)
				}
				if iteration%3 == 0 {
					fixture.service.CancelTurn(fixture.ref)
				}
				if _, err := fixture.service.PendingApprovals(defaultTestScope()); err != nil {
					errorsFound <- fmt.Errorf("pending approvals: %w", err)
				}
			}
		})
	}
	shutdownDone := make(chan error, 1)
	go func() {
		time.Sleep(5 * time.Millisecond)
		shutdownDone <- fixture.service.Shutdown()
	}()
	workers.Wait()
	if err := <-shutdownDone; err != nil {
		t.Errorf("concurrent shutdown: %v", err)
	}
	close(errorsFound)
	for err := range errorsFound {
		t.Error(err)
	}
	if err := fixture.service.Shutdown(); err != nil {
		t.Fatalf("final shutdown: %v", err)
	}
}
