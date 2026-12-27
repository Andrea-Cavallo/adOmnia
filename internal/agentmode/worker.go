package agentmode

import (
	"context"
	"errors"
	"sync"
)

// ErrAdapterClosed reports work submitted after an adapter began shutting down.
var ErrAdapterClosed = errors.New("agent adapter is closed")

// workerGroup gives an adapter one cancellation root and one wait group. The
// mutex keeps Add from racing with Wait when Close and begin are concurrent.
type workerGroup struct {
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	closed  bool
	workers sync.WaitGroup

	closeOnce sync.Once
	closeErr  error
}

func newWorkerGroup() *workerGroup {
	ctx, cancel := context.WithCancel(context.Background())
	return &workerGroup{ctx: ctx, cancel: cancel}
}

// begin joins the caller and adapter lifetimes. The returned done function must
// be called exactly once by the owner of the work.
func (g *workerGroup) begin(parent context.Context) (context.Context, func(), error) {
	if parent == nil {
		return nil, nil, errors.New("agent adapter context is required")
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return nil, nil, ErrAdapterClosed
	}
	g.workers.Add(1)
	g.mu.Unlock()

	ctx, cancel := context.WithCancel(parent)
	stopShutdown := context.AfterFunc(g.ctx, cancel)
	done := func() {
		stopShutdown()
		cancel()
		g.workers.Done()
	}
	return ctx, done, nil
}

// close prevents new work, cancels active work, releases adapter resources and
// waits for every accepted call. Resource cleanup runs before Wait so a transport
// close can unblock a worker that is slow to observe cancellation.
func (g *workerGroup) close(release func() error) error {
	g.closeOnce.Do(func() {
		g.mu.Lock()
		g.closed = true
		g.mu.Unlock()
		g.cancel()
		if release != nil {
			g.closeErr = release()
		}
		g.workers.Wait()
	})
	return g.closeErr
}
