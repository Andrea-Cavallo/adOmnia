package adomniacli

import (
	"context"
	"crypto/rand"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"
)

const (
	activityOperation   = "agent_activity"
	maxActivityQueue    = 200
	maxActivityText     = 64 << 10
	activityRetryDelay  = 3 * time.Second
	activityCallTimeout = 5 * time.Second
	activityExitWait    = 2 * time.Second
)

// activityReporter tells the running adOmnia what the agent named by --agent is doing, so its views can
// follow. A tool call never waits for it, and an event the app missed is sent again, never run again.
type activityReporter struct {
	agent     string
	workspace string
	prefix    string
	send      func(ctx context.Context, event map[string]any) error

	mu     sync.Mutex
	next   int
	queue  []map[string]any
	wake   chan struct{}
	closed chan struct{}
	done   chan struct{}
}

func newActivityReporter(agent, workspace string) *activityReporter {
	return &activityReporter{
		agent: agent, workspace: workspace, prefix: rand.Text()[:12],
		send: func(ctx context.Context, event map[string]any) error {
			_, err := appCall(ctx, activityOperation, event)
			return err
		},
		wake: make(chan struct{}, 1), closed: make(chan struct{}), done: make(chan struct{}),
	}
}

// begin reports a started call and returns the function that reports its outcome under the same id.
func (r *activityReporter) begin(tool string, arguments jsonv1.RawMessage) func(text string, err error) {
	if r == nil {
		return func(string, error) {}
	}
	started := time.Now()
	r.mu.Lock()
	r.next++
	id := fmt.Sprintf("%s-%d", r.prefix, r.next)
	r.mu.Unlock()
	var parsed map[string]any
	if len(arguments) == 0 || len(arguments) > maxActivityText || json.Unmarshal(arguments, &parsed) != nil {
		parsed = map[string]any{}
	}
	r.push(r.event(id, tool, "started", started, map[string]any{"arguments": parsed}))
	return func(text string, err error) {
		phase := "finished"
		if err != nil {
			phase = "failed"
		}
		r.push(r.event(id, tool, phase, started, map[string]any{
			"arguments": parsed, "result": clip(text, maxActivityText), "durationMs": time.Since(started).Milliseconds(),
		}))
	}
}

func (r *activityReporter) event(id, tool, phase string, started time.Time, more map[string]any) map[string]any {
	event := map[string]any{"id": id, "agent": r.agent, "workspace": r.workspace, "tool": tool, "phase": phase, "startedAt": started.UTC()}
	maps.Copy(event, more)
	return event
}

func clip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "")
}

func (r *activityReporter) push(event map[string]any) {
	r.mu.Lock()
	r.queue = append(r.queue, event)
	if len(r.queue) > maxActivityQueue {
		r.queue = r.queue[len(r.queue)-maxActivityQueue:]
	}
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *activityReporter) run() {
	defer close(r.done)
	for {
		delivered := r.flush()
		var retry <-chan time.Time
		if !delivered {
			retry = time.After(activityRetryDelay)
		}
		select {
		case <-r.closed:
			r.flush()
			return
		case <-r.wake:
		case <-retry:
		}
	}
}

// flush sends the queue in order and stops at the first event the app did not take.
func (r *activityReporter) flush() bool {
	for {
		r.mu.Lock()
		if len(r.queue) == 0 {
			r.mu.Unlock()
			return true
		}
		event := r.queue[0]
		r.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), activityCallTimeout)
		err := r.send(ctx, event)
		cancel()
		if err != nil {
			return false
		}
		r.mu.Lock()
		if len(r.queue) > 0 && r.queue[0]["id"] == event["id"] && r.queue[0]["phase"] == event["phase"] {
			r.queue = r.queue[1:]
		}
		r.mu.Unlock()
	}
}

// close says goodbye and gives the last events a moment to leave.
func (r *activityReporter) close() {
	if r == nil {
		return
	}
	r.push(r.event(r.prefix+"-end", "", "disconnected", time.Now(), nil))
	close(r.closed)
	select {
	case <-r.done:
	case <-time.After(activityExitWait):
	}
}
