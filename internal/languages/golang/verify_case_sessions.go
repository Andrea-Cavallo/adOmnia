package golang

import (
	"context"
	"errors"
	"sync"
)

// Verifications allows one verification per session and stops it on request.
type Verifications struct {
	mu      sync.Mutex
	closed  bool
	running map[string]*runningVerification
}

type runningVerification struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Begin reserves the session. The caller runs the verification with the returned context and then calls end,
// after the temporary files are gone.
func (v *Verifications) Begin(sessionID string) (ctx context.Context, end func(), err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return nil, nil, errors.New("adOmnia is closing")
	}
	if v.running[sessionID] != nil {
		return nil, nil, errors.New("a verification is already running in this project")
	}
	ctx, cancel := context.WithCancel(context.Background())
	current := &runningVerification{cancel: cancel, done: make(chan struct{})}
	if v.running == nil {
		v.running = map[string]*runningVerification{}
	}
	v.running[sessionID] = current
	return ctx, func() {
		cancel()
		v.mu.Lock()
		delete(v.running, sessionID)
		v.mu.Unlock()
		close(current.done)
	}, nil
}

// Stop ends the verification of a session, if any, and waits until its process and files are gone.
func (v *Verifications) Stop(sessionID string) {
	v.mu.Lock()
	current := v.running[sessionID]
	v.mu.Unlock()
	if current != nil {
		current.cancel()
		<-current.done
	}
}

// Shutdown refuses new verifications and stops the running ones.
func (v *Verifications) Shutdown() {
	v.mu.Lock()
	v.closed = true
	running := make([]*runningVerification, 0, len(v.running))
	for _, current := range v.running {
		current.cancel()
		running = append(running, current)
	}
	v.mu.Unlock()
	for _, current := range running {
		<-current.done
	}
}
