package agenttask

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

type covATStore struct {
	mu    sync.Mutex
	fail  bool
	saved Snapshot
}

func (store *covATStore) Load() (Snapshot, error) {
	return Snapshot{Version: CurrentVersion, Tasks: []Task{}}, nil
}

func (store *covATStore) Save(snapshot Snapshot) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.fail {
		return errors.New("disk full")
	}
	store.saved = snapshot
	return nil
}

func (store *covATStore) setFail(fail bool) {
	store.mu.Lock()
	store.fail = fail
	store.mu.Unlock()
}

type covATProvider struct {
	fakeProvider
	onCreate func()
	onRemove func()
}

func (provider *covATProvider) Create(request WorkspaceRequest) (Workspace, error) {
	workspace, err := provider.fakeProvider.Create(request)
	if provider.onCreate != nil {
		provider.onCreate()
	}
	return workspace, err
}

func (provider *covATProvider) Remove(workspace Workspace) error {
	err := provider.fakeProvider.Remove(workspace)
	if provider.onRemove != nil {
		provider.onRemove()
	}
	return err
}

func covATNewService(t *testing.T) (*Service, *covATStore) {
	t.Helper()
	store := &covATStore{}
	service, err := NewService(store)
	if err != nil {
		t.Fatal(err)
	}
	return service, store
}

func TestCovATServiceCRUDAndValidation(t *testing.T) {
	service, _ := newTestService(t)
	root := t.TempDir()
	otherRoot := t.TempDir()
	task, err := service.Create(testDraft(root))
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Create(testDraft(otherRoot))
	if err != nil {
		t.Fatal(err)
	}
	if list := service.List(""); len(list) != 2 {
		t.Fatalf("list all = %d", len(list))
	}
	if list := service.List(root); len(list) != 1 || list[0].ID != task.ID {
		t.Fatalf("list root = %+v", list)
	}
	if list := service.List("  " + root + "  "); len(list) != 1 || list[0].ID != task.ID {
		t.Fatalf("list trimmed root = %+v", list)
	}
	if _, err := service.Get("missing"); err == nil {
		t.Fatal("Get missing must fail")
	}

	// Update: changes the draft and bumps UpdatedAt.
	updatedDraft := testDraft(root)
	updatedDraft.Objective = "Updated objective"
	updated, err := service.Update(task.ID, updatedDraft)
	if err != nil || updated.Objective != "Updated objective" {
		t.Fatalf("Update = %+v, %v", updated, err)
	}
	if _, err := service.Update("missing", updatedDraft); err == nil {
		t.Fatal("Update missing must fail")
	}
	badDraft := updatedDraft
	badDraft.Objective = ""
	if _, err := service.Update(second.ID, badDraft); err == nil {
		t.Fatal("Update with invalid draft must fail")
	}
	// Active task cannot be edited.
	service.mu.Lock()
	active := service.tasks[second.ID]
	active.Status = StatusRunning
	service.tasks[second.ID] = active
	service.mu.Unlock()
	if _, err := service.Update(second.ID, updatedDraft); err == nil || !strings.Contains(err.Error(), "stop the task") {
		t.Fatalf("Update active = %v", err)
	}

	// Export for an existing and a missing task.
	data, err := service.Export(task.ID)
	if err != nil || !strings.Contains(data, updated.Objective) {
		t.Fatalf("Export = %q, %v", data, err)
	}
	if _, err := service.Export("missing"); err == nil {
		t.Fatal("Export missing must fail")
	}

	// Update save failure restores the previous draft.
	storePath := &covATStore{}
	failing, _ := NewService(storePath)
	task2, err := failing.Create(testDraft(root))
	if err != nil {
		t.Fatal(err)
	}
	storePath.setFail(true)
	changed := testDraft(root)
	changed.Objective = "will not persist"
	if _, err := failing.Update(task2.ID, changed); err == nil {
		t.Fatal("Update save failure must be returned")
	}
	storePath.setFail(false)
	reloaded, _ := failing.Get(task2.ID)
	if reloaded.Objective == "will not persist" {
		t.Fatalf("failed update was not rolled back: %q", reloaded.Objective)
	}

	// RegisterRuntime with an empty name and nil removes the runtime.
	service.RegisterRuntime(" fake ", nil)
	service.mu.Lock()
	delete(service.runtimes, "fake")
	service.mu.Unlock()
	if _, err := service.Start(task.ID, "context", ContextReceipt{}); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("Start without runtime = %v", err)
	}
}

func TestCovATStartStopAndShutdown(t *testing.T) {
	service, _ := newTestService(t)
	task, _ := service.Create(testDraft(t.TempDir()))
	if _, err := service.Start("missing", "context", ContextReceipt{}); err == nil {
		t.Fatal("Start missing must fail")
	}
	if _, err := service.Start(task.ID, "   ", ContextReceipt{}); err == nil || !strings.Contains(err.Error(), "approved task context is required") {
		t.Fatal("Start with empty message must fail")
	}
	if _, err := service.Start(task.ID, "context", ContextReceipt{Bytes: -1}); err == nil || !strings.Contains(err.Error(), "exceeds the task limit") {
		t.Fatal("Start with negative receipt must fail")
	}
	if _, err := service.Start(task.ID, "context", ContextReceipt{Bytes: task.Limits.MaxContextBytes + 1}); err == nil {
		t.Fatal("Start with oversized receipt must fail")
	}
	if _, err := service.Stop("missing"); err == nil {
		t.Fatal("Stop missing must fail")
	}
	if _, err := service.Stop(task.ID); err == nil || !strings.Contains(err.Error(), "not active") {
		t.Fatal("Stop inactive must fail")
	}

	// Stop an active task: the runtime cancels and finishes as stopped.
	started := make(chan struct{}, 1)
	service.RegisterRuntime("fake", runtimeFunc(func(ctx context.Context, request RunRequest, publish func(Event)) error {
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}))
	if _, err := service.Start(task.ID, "context", ContextReceipt{Bytes: 5}); err != nil {
		t.Fatal(err)
	}
	<-started
	if _, err := service.Stop(task.ID); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, service, task.ID, StatusStopped)

	// finish with an unknown task or stale attempt is a no-op.
	service.finish("missing", "attempt", context.Background(), nil)
	service.finish(task.ID, "stale-attempt", context.Background(), nil)

	// finish with an expired deadline marks the attempt failed with the timeout message.
	timeoutDraft := testDraft(t.TempDir())
	timeoutTask, _ := service.Create(timeoutDraft)
	service.mu.Lock()
	stored := service.tasks[timeoutTask.ID]
	stored.Status = StatusRunning
	stored.ActiveAttemptID = "attempt-timeout"
	stored.Attempts = []Attempt{{ID: "attempt-timeout", Status: StatusRunning}}
	service.tasks[timeoutTask.ID] = stored
	service.mu.Unlock()
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	service.finish(timeoutTask.ID, "attempt-timeout", expired, nil)
	finished, _ := service.Get(timeoutTask.ID)
	if finished.Status != StatusFailed || finished.Attempts[0].Error != "task exceeded its configured timeout" {
		t.Fatalf("timeout finish = %+v", finished)
	}

	// Shutdown cancels running tasks and returns nil with a healthy store.
	if err := service.Shutdown(); err != nil {
		t.Fatal(err)
	}

	// Shutdown reports a save failure when recovery changes the store.
	failing, store := covATNewService(t)
	failTask, err := failing.Create(testDraft(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	failing.mu.Lock()
	entry := failing.tasks[failTask.ID]
	entry.VerifyingIDs = []string{"v1"}
	failing.tasks[failTask.ID] = entry
	failing.mu.Unlock()
	store.setFail(true)
	if err := failing.Shutdown(); err == nil {
		t.Fatal("Shutdown must surface the store save error")
	}
	store.setFail(false)

	// Event append on a missing task is ignored.
	failing.appendEventLocked("missing", "attempt", Event{Kind: "lifecycle"})
}

func TestCovATVerificationCRUDErrors(t *testing.T) {
	service, store := covATNewService(t)
	task, err := service.Create(testDraft(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.AddVerification("missing", VerificationDraft{Kind: VerificationTest}); err == nil {
		t.Fatal("AddVerification missing must fail")
	}
	if _, err := service.AddVerification(task.ID, VerificationDraft{Kind: "bad"}); err == nil {
		t.Fatal("AddVerification invalid draft must fail")
	}
	// Active task rejects changes.
	service.mu.Lock()
	entry := service.tasks[task.ID]
	entry.Status = StatusRunning
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	if _, err := service.AddVerification(task.ID, VerificationDraft{Kind: VerificationTest}); err == nil || !strings.Contains(err.Error(), "stop the task") {
		t.Fatalf("AddVerification active = %v", err)
	}
	if _, err := service.RemoveVerification(task.ID, "v"); err == nil || !strings.Contains(err.Error(), "stop the task") {
		t.Fatalf("RemoveVerification active = %v", err)
	}
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Status = StatusDraft
	entry.Verifications = make([]Verification, maxVerificationsPerTask)
	for index := range entry.Verifications {
		entry.Verifications[index] = Verification{ID: "v" + string(rune('a'+index%26)), Kind: VerificationTest, Label: "tests", Language: "go", TimeoutSeconds: 120}
	}
	// Give every entry a unique ID.
	for index := range entry.Verifications {
		entry.Verifications[index].ID = "verify-" + string(rune('a'+index/26)) + string(rune('a'+index%26))
	}
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	if _, err := service.AddVerification(task.ID, VerificationDraft{Kind: VerificationTest}); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("AddVerification limit = %v", err)
	}
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Verifications = nil
	service.tasks[task.ID] = entry
	service.mu.Unlock()

	// Add a verification, then exercise RemoveVerification errors.
	added, err := service.AddVerification(task.ID, VerificationDraft{Kind: VerificationTest, Label: "tests"})
	if err != nil || len(added.Verifications) != 1 {
		t.Fatalf("AddVerification = %+v, %v", added, err)
	}
	verificationID := added.Verifications[0].ID
	if _, err := service.RemoveVerification("missing", verificationID); err == nil {
		t.Fatal("RemoveVerification missing task must fail")
	}
	if _, err := service.RemoveVerification(task.ID, "missing"); err == nil || !strings.Contains(err.Error(), "verification not found") {
		t.Fatalf("RemoveVerification unknown = %v", err)
	}
	if _, err := service.RemoveVerification(task.ID, ""); err == nil {
		t.Fatal("RemoveVerification empty id must fail")
	}
	// Save failure on AddVerification rolls back.
	store.setFail(true)
	if _, err := service.AddVerification(task.ID, VerificationDraft{Kind: VerificationTest}); err == nil {
		t.Fatal("AddVerification save failure must be returned")
	}
	store.setFail(false)
	current, _ := service.Get(task.ID)
	if len(current.Verifications) != 1 {
		t.Fatalf("failed add was not rolled back: %+v", current.Verifications)
	}
	// Save failure on RemoveVerification rolls back too.
	store.setFail(true)
	if _, err := service.RemoveVerification(task.ID, verificationID); err == nil {
		t.Fatal("RemoveVerification save failure must be returned")
	}
	store.setFail(false)
	current, _ = service.Get(task.ID)
	if len(current.Verifications) != 1 {
		t.Fatalf("failed remove was not rolled back: %+v", current.Verifications)
	}
	// Successful remove keeps existing evidence.
	withEvidence, _ := service.Get(task.ID)
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Evidences = []Evidence{{ID: "ev1", VerificationID: verificationID}}
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	_ = withEvidence
	removed, err := service.RemoveVerification(task.ID, verificationID)
	if err != nil || len(removed.Verifications) != 0 || len(removed.Evidences) != 1 {
		t.Fatalf("RemoveVerification = %+v, %v", removed, err)
	}
}

func TestCovATStartVerificationsErrorsAndSelection(t *testing.T) {
	service, store := covATNewService(t)
	task, _ := service.Create(testDraft(t.TempDir()))
	if _, err := service.StartVerifications("missing", nil); err == nil {
		t.Fatal("StartVerifications missing task must fail")
	}
	if _, err := service.StartVerifications(task.ID, nil); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatal("StartVerifications without verifier must fail")
	}
	service.SetVerifier(&fakeVerifier{outcome: EvidencePassed})
	if _, err := service.StartVerifications(task.ID, nil); err == nil || !strings.Contains(err.Error(), "add a verification") {
		t.Fatal("StartVerifications without verifications must fail")
	}
	added, err := service.AddVerification(task.ID, VerificationDraft{Kind: VerificationTest})
	if err != nil {
		t.Fatal(err)
	}
	vid := added.Verifications[0].ID
	if _, err := service.StartVerifications(task.ID, []string{"unknown"}); err == nil || !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("StartVerifications unknown id = %v", err)
	}
	// Active task rejected.
	service.mu.Lock()
	entry := service.tasks[task.ID]
	entry.Status = StatusRunning
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	if _, err := service.StartVerifications(task.ID, nil); err == nil || !strings.Contains(err.Error(), "stop the running attempt") {
		t.Fatalf("StartVerifications active = %v", err)
	}
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Status = StatusDraft
	service.verifying[task.ID] = true
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	if _, err := service.StartVerifications(task.ID, nil); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("StartVerifications verifying = %v", err)
	}
	service.mu.Lock()
	delete(service.verifying, task.ID)
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	// Save failure rolls back the verifying state.
	store.setFail(true)
	if _, err := service.StartVerifications(task.ID, nil); err == nil {
		t.Fatal("StartVerifications save failure must be returned")
	}
	store.setFail(false)
	current, _ := service.Get(task.ID)
	if len(current.VerifyingIDs) != 0 || service.verifying[task.ID] {
		t.Fatalf("failed start left verifying state: %+v %v", current.VerifyingIDs, service.verifying[task.ID])
	}

	// selectVerifications: empty selects all, duplicates are skipped, unknown fails.
	selTask := Task{Verifications: []Verification{{ID: "a"}, {ID: "b"}}}
	if selected, err := selectVerifications(selTask, nil); err != nil || len(selected) != 2 {
		t.Fatalf("select all = %+v %v", selected, err)
	}
	if selected, err := selectVerifications(selTask, []string{"a", "a", "b"}); err != nil || len(selected) != 2 {
		t.Fatalf("select dedupe = %+v %v", selected, err)
	}
	if _, err := selectVerifications(selTask, []string{"c"}); err == nil {
		t.Fatal("select unknown must fail")
	}

	// A successful start runs the verification in the background.
	if _, err := service.StartVerifications(task.ID, []string{vid}); err != nil {
		t.Fatal(err)
	}
	waitForEvidence(t, service, task.ID, 1)
}

func TestCovATPrepareRecordAndFinishVerification(t *testing.T) {
	service, store := covATNewService(t)
	provider := &fakeProvider{}
	service.SetWorkspaceProvider(provider)
	verifier := &fakeVerifier{outcome: EvidencePassed}
	service.SetVerifier(verifier)
	task, _ := service.Create(testDraft(t.TempDir()))
	if _, err := service.AddVerification(task.ID, VerificationDraft{Kind: VerificationTest}); err != nil {
		t.Fatal(err)
	}
	current, _ := service.Get(task.ID)
	vid := current.Verifications[0].ID

	// Missing task / missing verification / active task / missing verifier return ok=false.
	if _, _, ok := service.prepareVerification("missing", vid, context.Background()); ok {
		t.Fatal("prepare for missing task must fail")
	}
	if _, _, ok := service.prepareVerification(task.ID, "missing", context.Background()); ok {
		t.Fatal("prepare for missing verification must fail")
	}
	service.mu.Lock()
	entry := service.tasks[task.ID]
	entry.Status = StatusRunning
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	if _, _, ok := service.prepareVerification(task.ID, vid, context.Background()); ok {
		t.Fatal("prepare for active task must fail")
	}
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Status = StatusDraft
	entry.Workspace = &Workspace{Repository: task.Root, Path: task.Root, BaseRef: "main", State: WorkspaceReady}
	entry.Attempts = []Attempt{{ID: "attempt-1"}}
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	service.SetVerifier(nil)
	if _, _, ok := service.prepareVerification(task.ID, vid, context.Background()); ok {
		t.Fatal("prepare without verifier must fail")
	}
	service.SetVerifier(verifier)
	_, run, ok := service.prepareVerification(task.ID, vid, context.Background())
	if !ok || run.attemptID != "attempt-1" || run.fingerprint != "fingerprint" || run.changedFiles != 2 || run.workspace == nil || run.workspace.BaseRef != "main" {
		t.Fatalf("prepare = %+v ok=%v", run, ok)
	}
	run.cancel()
	// Fingerprint failure is tolerated (no fingerprint recorded).
	provider.mu.Lock()
	provider.fpErr = errors.New("no git")
	provider.mu.Unlock()
	_, run, ok = service.prepareVerification(task.ID, vid, context.Background())
	if !ok || run.fingerprint != "" {
		t.Fatalf("prepare with fingerprint error = %+v ok=%v", run, ok)
	}
	run.cancel()

	// recordEvidence retains only the most recent maxEvidencePerTask evidences and redacts fields.
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Evidences = make([]Evidence, maxEvidencePerTask)
	for index := range entry.Evidences {
		entry.Evidences[index] = Evidence{ID: "old", Outcome: EvidencePassed}
	}
	entry.VerifyingIDs = []string{vid}
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	evidence := Evidence{
		Outcome:      "bogus",
		Command:      "curl https://user:secret@example.com",
		Environment:  "TOKEN=supersecretvalue",
		Log:          strings.Repeat("x", maxEvidenceLog+10),
		Observations: []Observation{{Name: "status", Value: "token=anothersecretvalue"}},
	}
	run.attemptID = "attempt-1"
	run.workdir = task.Root
	run.startedAt = time.Now().Add(-time.Second)
	service.recordEvidence(task.ID, current.Verifications[0], evidence, run)
	stored, _ := service.Get(task.ID)
	if len(stored.Evidences) != maxEvidencePerTask {
		t.Fatalf("evidences = %d, want %d", len(stored.Evidences), maxEvidencePerTask)
	}
	last := stored.Evidences[len(stored.Evidences)-1]
	if last.ID == "old" || last.Outcome != EvidenceError || !last.Truncated || !strings.HasSuffix(last.Log, "… [truncated]") {
		t.Fatalf("recorded evidence = %+v", last)
	}
	if len(stored.VerifyingIDs) != 0 {
		t.Fatalf("verifying IDs not cleared: %v", stored.VerifyingIDs)
	}
	// Recording for a missing task is a no-op.
	service.recordEvidence("missing", current.Verifications[0], Evidence{}, run)
	// Save failure on recordEvidence is surfaced via the persistence error handler.
	store.setFail(true)
	service.recordEvidence(task.ID, current.Verifications[0], Evidence{Outcome: EvidenceFailed}, run)
	store.setFail(false)
	afterFailure, _ := service.Get(task.ID)
	if afterFailure.Status != StatusNeedsIntervention {
		t.Fatalf("save failure should require intervention, got %s", afterFailure.Status)
	}

	// finishVerifications paths.
	service.finishVerifications("missing")
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.VerifyingIDs = []string{vid}
	entry.Status = StatusDraft
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	store.setFail(true)
	service.finishVerifications(task.ID)
	store.setFail(false)
	if service.verifying[task.ID] {
		t.Fatal("finishVerifications must clear the verifying flag")
	}
	afterFinish, _ := service.Get(task.ID)
	if len(afterFinish.VerifyingIDs) != 0 {
		t.Fatalf("finishVerifications did not clear IDs: %v", afterFinish.VerifyingIDs)
	}
	// No verifying IDs: publishes without saving.
	service.finishVerifications(task.ID)
}

func TestCovATVerifyHelpers(t *testing.T) {
	if got := normalizeTimeout(0); got != 120 {
		t.Fatalf("normalizeTimeout(0) = %d", got)
	}
	if got := normalizeTimeout(-5); got != 120 {
		t.Fatalf("normalizeTimeout(-5) = %d", got)
	}
	if got := normalizeTimeout(30); got != 30 {
		t.Fatalf("normalizeTimeout(30) = %d", got)
	}
	if got := normalizeTimeout(maxVerificationTimeout + 100); got != maxVerificationTimeout {
		t.Fatalf("normalizeTimeout(max) = %d", got)
	}
	for _, outcome := range []EvidenceOutcome{EvidencePassed, EvidenceFailed, EvidenceError, EvidenceNotRun} {
		if normalizeOutcome(outcome) != outcome {
			t.Fatalf("normalizeOutcome(%s) changed", outcome)
		}
	}
	if normalizeOutcome("unknown") != EvidenceError {
		t.Fatal("unknown outcome must normalize to error")
	}
	if got := removeString([]string{"a", "b", "a"}, "a"); len(got) != 1 || got[0] != "b" {
		t.Fatalf("removeString = %v", got)
	}
	if got := removeString(nil, "a"); len(got) != 0 {
		t.Fatalf("removeString(nil) = %v", got)
	}
	if text, truncated := boundText("short", 100); text != "short" || truncated {
		t.Fatalf("boundText short = %q %v", text, truncated)
	}
	// Truncation avoids splitting a multi-byte rune.
	text, truncated := boundText(strings.Repeat("è", 10), 5)
	if !truncated || !utf8.ValidString(text) || !strings.HasSuffix(text, "… [truncated]") {
		t.Fatalf("boundText utf8 = %q %v", text, truncated)
	}
	ids := verificationIDsOf([]Evidence{{}, {VerificationID: "v1"}, {VerificationID: "v1"}, {VerificationID: "v2"}})
	if len(ids) != 2 || ids[0] != "v1" || ids[1] != "v2" {
		t.Fatalf("verificationIDsOf = %v", ids)
	}
	if got := verificationIDsOf(nil); len(got) != 0 {
		t.Fatalf("verificationIDsOf(nil) = %v", got)
	}
	task := Task{Evidences: []Evidence{{ID: "e1", VerificationID: "v1"}, {ID: "e2", VerificationID: "v2"}}}
	if selected, err := selectEvidence(task, []string{"e1", "e1", "e2"}); err != nil || len(selected) != 2 {
		t.Fatalf("selectEvidence = %+v %v", selected, err)
	}
	if _, err := selectEvidence(task, []string{"nope"}); err == nil {
		t.Fatal("selectEvidence unknown must fail")
	}
	if got := consecutiveCorrections(Task{Attempts: []Attempt{{CorrectionOf: "a"}, {CorrectionOf: "b"}}}); got != 2 {
		t.Fatalf("consecutiveCorrections = %d", got)
	}
	if got := consecutiveCorrections(Task{}); got != 0 {
		t.Fatalf("consecutiveCorrections empty = %d", got)
	}
}

func TestCovATStartCorrectionErrorsAndPrompt(t *testing.T) {
	service, store := covATNewService(t)
	messages := make(chan string, 4)
	service.RegisterRuntime("fake", runtimeFunc(func(ctx context.Context, request RunRequest, publish func(Event)) error {
		messages <- request.Message
		return nil
	}))
	task, _ := service.Create(testDraft(t.TempDir()))
	if _, err := service.StartCorrection("missing", nil, nil, ""); err == nil {
		t.Fatal("StartCorrection missing task must fail")
	}
	if _, err := service.StartCorrection(task.ID, nil, nil, ""); err == nil || !strings.Contains(err.Error(), "run the task at least once") {
		t.Fatalf("StartCorrection without attempts = %v", err)
	}
	// Active task.
	service.mu.Lock()
	entry := service.tasks[task.ID]
	entry.Status = StatusRunning
	entry.Attempts = []Attempt{{ID: "a1"}}
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	if _, err := service.StartCorrection(task.ID, nil, nil, ""); err == nil || !strings.Contains(err.Error(), "already active") {
		t.Fatalf("StartCorrection active = %v", err)
	}
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Status = StatusDraft
	entry.Limits.MaxCorrections = 1
	entry.Attempts = []Attempt{{ID: "a1"}, {ID: "a2", CorrectionOf: "a1"}}
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	if _, err := service.StartCorrection(task.ID, []string{"e"}, nil, ""); err == nil || !strings.Contains(err.Error(), "limit of 1") {
		t.Fatalf("StartCorrection limit = %v", err)
	}
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Limits.MaxCorrections = 0
	entry.Attempts = []Attempt{{ID: "a1"}}
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	if _, err := service.StartCorrection(task.ID, nil, nil, ""); err == nil || !strings.Contains(err.Error(), "select at least one") {
		t.Fatalf("StartCorrection empty selection = %v", err)
	}
	if _, err := service.StartCorrection(task.ID, []string{"missing"}, nil, ""); err == nil || !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("StartCorrection unknown evidence = %v", err)
	}
	if _, err := service.StartCorrection(task.ID, nil, []string{"missing"}, ""); err == nil {
		t.Fatal("StartCorrection unknown comment must fail")
	}
	// Repeated regression stops the loop.
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Evidences = []Evidence{
		{ID: "e1", VerificationID: "v1", Label: "health", Outcome: EvidencePassed},
		{ID: "e2", VerificationID: "v1", Label: "health", Outcome: EvidenceFailed},
		{ID: "e3", VerificationID: "v1", Label: "health", Outcome: EvidencePassed},
		{ID: "e4", VerificationID: "v1", Label: "health", Outcome: EvidenceFailed},
	}
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	if _, err := service.StartCorrection(task.ID, []string{"e1"}, nil, ""); err == nil || !strings.Contains(err.Error(), "going in circles") {
		t.Fatalf("StartCorrection repeated regression = %v", err)
	}
	// Save failure during correction start rolls back.
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Evidences = []Evidence{{ID: "e1", VerificationID: "v1", Outcome: EvidenceFailed}}
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	store.setFail(true)
	if _, err := service.StartCorrection(task.ID, []string{"e1"}, nil, "note"); err == nil {
		t.Fatal("StartCorrection save failure must be returned")
	}
	store.setFail(false)
	// Successful correction with a review comment only.
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Comments = []ReviewComment{{ID: "c1", Path: "a.go", StartLine: 1, EndLine: 2, Body: "fix it", Status: CommentOpen}}
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	if _, err := service.StartCorrection(task.ID, nil, []string{"c1"}, "please"); err != nil {
		t.Fatal(err)
	}
	select {
	case message := <-messages:
		if !strings.Contains(message, "Review comments from the user") || !strings.Contains(message, "fix it") || !strings.Contains(message, "please") {
			t.Fatalf("comment correction message = %q", message)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("correction did not start")
	}
	waitForStatus(t, service, task.ID, StatusCompleted)
}

func TestCovATWorkspaceErrors(t *testing.T) {
	service, store := covATNewService(t)
	root := t.TempDir()
	task, _ := service.Create(testDraft(root))
	if _, err := service.CreateWorkspace("missing", "", false); err == nil {
		t.Fatal("CreateWorkspace missing task must fail")
	}
	if _, err := service.CreateWorkspace(task.ID, "", false); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("CreateWorkspace without provider = %v", err)
	}
	provider := &covATProvider{}
	service.SetWorkspaceProvider(provider)
	if _, err := service.CreateWorkspace(task.ID, "-bad", false); err == nil || !strings.Contains(err.Error(), "invalid starting reference") {
		t.Fatalf("CreateWorkspace invalid baseRef = %v", err)
	}
	// Active task is rejected.
	service.mu.Lock()
	entry := service.tasks[task.ID]
	entry.Status = StatusRunning
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	if _, err := service.CreateWorkspace(task.ID, "", false); err == nil || !strings.Contains(err.Error(), "stop the task") {
		t.Fatalf("CreateWorkspace active = %v", err)
	}
	// Task with an existing workspace is rejected.
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Status = StatusDraft
	entry.Workspace = &Workspace{Repository: root, Path: root, BaseRef: "HEAD", State: WorkspaceReady}
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	if _, err := service.CreateWorkspace(task.ID, "", false); err == nil || !strings.Contains(err.Error(), "already has a workspace") {
		t.Fatalf("CreateWorkspace existing = %v", err)
	}
	// Provider create failure is returned.
	service.mu.Lock()
	entry = service.tasks[task.ID]
	entry.Workspace = nil
	service.tasks[task.ID] = entry
	service.mu.Unlock()
	provider.createErr = errors.New("git worktree add failed")
	if _, err := service.CreateWorkspace(task.ID, "", false); err == nil || !strings.Contains(err.Error(), "worktree add failed") {
		t.Fatalf("CreateWorkspace provider error = %v", err)
	}
	provider.createErr = nil

	// Task disappears while the provider creates the workspace.
	changedTask, _ := service.Create(testDraft(root))
	provider.onCreate = func() {
		service.mu.Lock()
		delete(service.tasks, changedTask.ID)
		service.mu.Unlock()
	}
	if _, err := service.CreateWorkspace(changedTask.ID, "", false); err == nil || !strings.Contains(err.Error(), "task changed") {
		t.Fatalf("CreateWorkspace task changed = %v", err)
	}
	if len(provider.removed) == 0 {
		t.Fatal("orphan workspace was not removed")
	}
	// Same race, but removing the orphan fails too.
	changedTask2, _ := service.Create(testDraft(root))
	provider.onCreate = func() {
		service.mu.Lock()
		delete(service.tasks, changedTask2.ID)
		service.mu.Unlock()
	}
	provider.removeErr = errors.New("cannot clean worktree")
	if _, err := service.CreateWorkspace(changedTask2.ID, "", false); err == nil || !strings.Contains(err.Error(), "could not be removed") {
		t.Fatalf("CreateWorkspace removal error = %v", err)
	}
	provider.removeErr = nil
	provider.onCreate = nil

	// Save failure rolls back the workspace assignment.
	saveTask, _ := service.Create(testDraft(root))
	store.setFail(true)
	if _, err := service.CreateWorkspace(saveTask.ID, "", false); err == nil {
		t.Fatal("CreateWorkspace save failure must be returned")
	}
	store.setFail(false)
	afterSave, _ := service.Get(saveTask.ID)
	if afterSave.Workspace != nil {
		t.Fatalf("failed workspace assignment was not rolled back: %+v", afterSave.Workspace)
	}

	// RemoveWorkspace errors.
	if _, err := service.RemoveWorkspace("missing"); err == nil {
		t.Fatal("RemoveWorkspace missing task must fail")
	}
	if _, err := service.RemoveWorkspace(saveTask.ID); err == nil || !strings.Contains(err.Error(), "no workspace") {
		t.Fatalf("RemoveWorkspace without workspace = %v", err)
	}
	service.mu.Lock()
	entry = service.tasks[saveTask.ID]
	entry.Workspace = &Workspace{Repository: root, Path: root, BaseRef: "HEAD", State: WorkspaceReady}
	entry.Status = StatusRunning
	service.tasks[saveTask.ID] = entry
	service.mu.Unlock()
	if _, err := service.RemoveWorkspace(saveTask.ID); err == nil || !strings.Contains(err.Error(), "stop the task") {
		t.Fatalf("RemoveWorkspace active = %v", err)
	}
	service.mu.Lock()
	entry = service.tasks[saveTask.ID]
	entry.Status = StatusDraft
	service.tasks[saveTask.ID] = entry
	service.mu.Unlock()
	provider.removeErr = errors.New("dirty worktree")
	if _, err := service.RemoveWorkspace(saveTask.ID); err == nil || !strings.Contains(err.Error(), "dirty worktree") {
		t.Fatalf("RemoveWorkspace provider error = %v", err)
	}
	provider.removeErr = nil
	// No provider while a workspace exists.
	noProvider, _ := covATNewService(t)
	noProviderTask, _ := noProvider.Create(testDraft(root))
	noProvider.mu.Lock()
	entry = noProvider.tasks[noProviderTask.ID]
	entry.Workspace = &Workspace{Repository: root, Path: root, BaseRef: "HEAD", State: WorkspaceReady}
	noProvider.tasks[noProviderTask.ID] = entry
	noProvider.mu.Unlock()
	if _, err := noProvider.RemoveWorkspace(noProviderTask.ID); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("RemoveWorkspace without provider = %v", err)
	}

	// Task deleted while the provider removes the workspace.
	vanishTask, _ := service.Create(testDraft(root))
	if _, err := service.CreateWorkspace(vanishTask.ID, "", false); err != nil {
		t.Fatal(err)
	}
	provider.onRemove = func() {
		service.mu.Lock()
		delete(service.tasks, vanishTask.ID)
		service.mu.Unlock()
	}
	if _, err := service.RemoveWorkspace(vanishTask.ID); err == nil || !strings.Contains(err.Error(), "agent task not found") {
		t.Fatalf("RemoveWorkspace task vanished = %v", err)
	}
	provider.onRemove = nil

	// Save failure on remove restores the workspace association.
	restoreTask, _ := service.Create(testDraft(root))
	if _, err := service.CreateWorkspace(restoreTask.ID, "", false); err != nil {
		t.Fatal(err)
	}
	store.setFail(true)
	if _, err := service.RemoveWorkspace(restoreTask.ID); err == nil {
		t.Fatal("RemoveWorkspace save failure must be returned")
	}
	store.setFail(false)
	restored, _ := service.Get(restoreTask.ID)
	if restored.Workspace == nil {
		t.Fatal("failed workspace removal was not rolled back")
	}

	// ReconcileWorkspaces paths.
	if got := noProvider.ReconcileWorkspaces(); got != nil {
		t.Fatalf("Reconcile without provider = %+v", got)
	}
	if changed := service.ReconcileWorkspaces(); len(changed) != 0 {
		t.Fatalf("unchanged reconcile = %+v", changed)
	}
	provider.mu.Lock()
	provider.state, provider.notice = WorkspaceMissing, "gone"
	provider.mu.Unlock()
	store.setFail(true)
	changed := service.ReconcileWorkspaces()
	store.setFail(false)
	if len(changed) == 0 || changed[0].Workspace.State != WorkspaceMissing {
		t.Fatalf("reconcile with save failure = %+v", changed)
	}
}

func TestCovATCorrectionMessageBranches(t *testing.T) {
	task := Task{
		Intent: IntentBugfix, Objective: "Fix it",
		Criteria:  []string{"criterion one"},
		Limits:    Limits{MaxContextBytes: 4096},
		Scenarios: []ScenarioRef{{ID: "s1", Title: "login", Criteria: []string{"works"}}},
	}
	// No evidence: comment-only opening.
	message := correctionMessage(task, nil, "  ")
	if !strings.Contains(message, "review of your changes") || strings.Contains(message, "Additional instruction") {
		t.Fatalf("comment-only message = %q", message)
	}
	// Page evidence declares the local screenshot and includes the log.
	page := Evidence{
		Kind: VerificationPage, Label: "page", Outcome: EvidenceFailed,
		Command: "GET /", Workdir: "/w", Environment: "local", DiffFingerprint: "fp", ChangedFiles: 1,
		Log: "page log line",
	}
	message = correctionMessage(task, []Evidence{page}, "do it")
	if !strings.Contains(message, "screenshot: recorded locally and not sent") || !strings.Contains(message, "page log line") || !strings.Contains(message, "Additional instruction from the user") {
		t.Fatalf("page message = %q", message)
	}
	// Huge log is truncated to the remaining budget.
	long := strings.Repeat("l", 10000)
	task.Limits.MaxContextBytes = 2000
	message = correctionMessage(task, []Evidence{{Kind: VerificationTest, Label: "tests", Outcome: EvidenceFailed, Log: long}}, "note")
	if !strings.Contains(message, "… [truncated]") {
		t.Fatalf("long log was not truncated: %q", message)
	}
	if !strings.Contains(message, "more evidence omitted") {
		t.Fatalf("budget exhaustion was not reported: %q", message)
	}
	// Tiny budget: evidence detail omitted and loop breaks.
	task.Limits.MaxContextBytes = 1
	message = correctionMessage(task, []Evidence{{Kind: VerificationTest, Label: "tests", Outcome: EvidenceFailed}}, "")
	if !strings.Contains(message, "more evidence omitted") {
		t.Fatalf("tiny budget message = %q", message)
	}
}
