package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/requests"
)

// aiStressRun is one tracked stress run: live progress while it executes, the
// final aggregate once it finishes.
type aiStressRun struct {
	mu         sync.Mutex
	cancel     context.CancelFunc
	progress   requests.StressProgress
	result     *requests.StressResult
	finished   bool
	finishedAt time.Time
}

// aiStressRegistry tracks the most recent runs for status polling and
// cancellation. Finished runs age out so a long session cannot grow the map
// without bound.
type aiStressRegistry struct {
	mu    sync.Mutex
	runs  map[string]*aiStressRun
	order []string
}

const (
	aiStressRegistryLimit = 32
	aiStressRunTTL        = 10 * time.Minute
)

func newAIStressRegistry() *aiStressRegistry {
	return &aiStressRegistry{runs: map[string]*aiStressRun{}}
}

func newAIStressRunID() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("stress-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw[:])
}

func (r *aiStressRegistry) add(run *aiStressRun) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := newAIStressRunID()
	r.runs[id] = run
	r.order = append(r.order, id)
	r.pruneLocked(time.Now())
	return id
}

func (r *aiStressRegistry) get(id string) *aiStressRun {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked(time.Now())
	return r.runs[id]
}

// pruneLocked drops finished runs past the registry limit or older than the
// TTL. Running runs are always kept.
func (r *aiStressRegistry) pruneLocked(now time.Time) {
	kept := r.order[:0]
	for _, id := range r.order {
		run := r.runs[id]
		if run == nil {
			continue
		}
		run.mu.Lock()
		finished := run.finished
		finishedAt := run.finishedAt
		run.mu.Unlock()
		if finished && (now.Sub(finishedAt) > aiStressRunTTL || len(kept) >= aiStressRegistryLimit) {
			delete(r.runs, id)
			continue
		}
		kept = append(kept, id)
	}
	r.order = kept
}

// aiStressInput is the Wails input of StartStress: identifiers plus the plan.
// Environment and secret values are resolved server-side like ExecuteRequest.
type aiStressInput struct {
	RequestID     string `json:"requestId"`
	WorkspaceID   string `json:"workspaceId,omitempty"`
	EnvironmentID string `json:"environmentId,omitempty"`
	Runs          int    `json:"runs"`
	Concurrency   int    `json:"concurrency"`
}

// StartStress validates the plan, loads the saved request and starts the
// asynchronous run. The renderer polls GetStress and can stop the run with
// CancelStress; every execution goes through the same runner as a single
// completion, with the same credential and redaction boundary.
func (s *AIRequests) StartStress(inputJSON string) (string, error) {
	if s == nil || s.stress == nil {
		return "", errors.New("AI stress service is not initialized")
	}
	var input aiStressInput
	if err := json.Unmarshal([]byte(inputJSON), &input); err != nil {
		return "", errors.New("invalid AI stress JSON")
	}
	if strings.TrimSpace(input.RequestID) == "" {
		return "", errors.New("enter the saved AI request id")
	}
	cfg := requests.StressConfig{Runs: input.Runs, Concurrency: input.Concurrency}
	if err := cfg.Validate(); err != nil {
		return "", err
	}
	record, err := s.requestStore.Find(input.RequestID)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &aiStressRun{
		cancel: cancel,
		progress: requests.StressProgress{
			State: requests.StressStateRunning,
			Total: cfg.Runs,
		},
	}
	runID := s.stress.add(run)
	go s.executeStress(ctx, run, record, input, cfg)
	return marshalAIResponse(map[string]string{"runId": runID})
}

func (s *AIRequests) executeStress(ctx context.Context, run *aiStressRun, record requests.SavedRequest, input aiStressInput, cfg requests.StressConfig) {
	fail := func(message string) {
		s.finishStress(run, &requests.StressResult{
			State:  requests.StressStateFailed,
			Errors: []requests.StressError{{Message: message, Count: 1}},
		})
	}
	target := requests.ResolutionTarget{WorkspaceID: input.WorkspaceID, EnvironmentID: input.EnvironmentID}
	scope, err := s.resolveExecutionScope(ctx, target)
	if err != nil {
		fail("could not resolve the execution environment")
		return
	}
	result, err := s.runner.Stress(ctx, record, scope, cfg, func(progress requests.StressProgress) {
		run.mu.Lock()
		run.progress = progress
		run.mu.Unlock()
	})
	if err != nil {
		fail("the stress run could not start")
		return
	}
	s.finishStress(run, &result)
}

func (s *AIRequests) finishStress(run *aiStressRun, result *requests.StressResult) {
	run.mu.Lock()
	defer run.mu.Unlock()
	run.result = result
	run.finished = true
	run.finishedAt = time.Now()
	run.progress = requests.StressProgress{
		State:     result.State,
		Completed: result.Runs,
		Total:     run.progress.Total,
		Succeeded: result.Succeeded,
		Failed:    result.Failed,
	}
}

// GetStress returns the live progress of one run, plus the final aggregate
// once it finished.
func (s *AIRequests) GetStress(runID string) (string, error) {
	if s == nil || s.stress == nil {
		return "", errors.New("AI stress service is not initialized")
	}
	run := s.stress.get(runID)
	if run == nil {
		return "", errors.New("this stress run no longer exists")
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	payload := map[string]any{
		"runId":     runID,
		"state":     run.progress.State,
		"completed": run.progress.Completed,
		"total":     run.progress.Total,
		"succeeded": run.progress.Succeeded,
		"failed":    run.progress.Failed,
	}
	if run.finished && run.result != nil {
		payload["result"] = run.result
	}
	return marshalAIResponse(payload)
}

// CancelStress stops one running stress run. Finished or unknown runs report
// false so the renderer can drop its stop button.
func (s *AIRequests) CancelStress(runID string) bool {
	if s == nil || s.stress == nil {
		return false
	}
	run := s.stress.get(runID)
	if run == nil {
		return false
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	if run.finished {
		return false
	}
	run.cancel()
	return true
}
