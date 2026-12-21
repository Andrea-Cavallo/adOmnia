package agenttask

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/acceptance"
)

func TestSubbATDraftValidationAndTaskValidate(t *testing.T) {
	base := Draft{Root: t.TempDir(), Intent: IntentBugfix, Objective: "fix it", Agent: "fake"}
	task, err := NewTask(base, time.Now())
	if err != nil || task.Status != StatusDraft || task.Limits.TimeoutMinutes != 30 || task.Limits.MaxContextBytes != 128*1024 {
		t.Fatalf("NewTask defaults = %+v %v", task, err)
	}
	bad := []func(*Draft){
		func(d *Draft) { d.Root = "  " },
		func(d *Draft) { d.Objective = "" },
		func(d *Draft) { d.Agent = "" },
		func(d *Draft) { d.Intent = "other" },
		func(d *Draft) { d.Limits.MaxCorrections = -1 },
		func(d *Draft) { d.Limits.MaxCorrections = 11 },
		func(d *Draft) { d.Limits.TimeoutMinutes = -1 },
		func(d *Draft) { d.Limits.TimeoutMinutes = 241 },
		func(d *Draft) { d.Limits.MaxContextBytes = 100 },
		func(d *Draft) { d.Limits.MaxContextBytes = 300 * 1024 },
		func(d *Draft) { d.Criteria = []string{"ok", "  "} },
		func(d *Draft) { d.Criteria = []string{strings.Repeat("x", 33*1024)} },
		func(d *Draft) { d.Paths = []string{"", "a"} },
		func(d *Draft) { d.Paths = []string{strings.Repeat("x", 33*1024)} },
	}
	for index, mutate := range bad {
		draft := base
		mutate(&draft)
		if _, err := NewTask(draft, time.Now()); err == nil {
			t.Errorf("case %d should be rejected", index)
		}
	}
	// Dependencies allow empty entries and deduplicate.
	draft := base
	draft.Dependencies = []string{"", "dep", " dep "}
	normalized, err := normalizeDraft(draft)
	if err != nil || len(normalized.Dependencies) != 1 || normalized.Dependencies[0] != "dep" {
		t.Fatalf("dependency normalization = %v %v", normalized.Dependencies, err)
	}
	clean, err := cleanList([]string{"a", " a ", "b"}, false)
	if err != nil || len(clean) != 2 {
		t.Fatalf("cleanList dedupe = %v %v", clean, err)
	}

	// Validate error branches.
	if err := (Task{ID: ""}).Validate(); err == nil || !strings.Contains(err.Error(), "task ID") {
		t.Fatalf("empty ID validate = %v", err)
	}
	valid := task
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid task rejected: %v", err)
	}
	relativeWorkspace := valid
	relativeWorkspace.Workspace = &Workspace{Path: "relative", State: WorkspaceReady}
	if err := relativeWorkspace.Validate(); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("relative workspace = %v", err)
	}
	badState := valid
	badState.Workspace = &Workspace{Path: t.TempDir(), State: "weird"}
	if err := badState.Validate(); err == nil || !strings.Contains(err.Error(), "unknown workspace state") {
		t.Fatalf("bad workspace state = %v", err)
	}
	dupVerification := valid
	dupVerification.Verifications = []Verification{{ID: "v1", Kind: VerificationTest}, {ID: "v1", Kind: VerificationTest}}
	if err := dupVerification.Validate(); err == nil || !strings.Contains(err.Error(), "unique") {
		t.Fatalf("duplicate verification = %v", err)
	}
	invalidVerification := valid
	invalidVerification.Verifications = []Verification{{ID: "v1", Kind: "bogus"}}
	if err := invalidVerification.Validate(); err == nil || !strings.Contains(err.Error(), "invalid verification") {
		t.Fatalf("invalid verification = %v", err)
	}
	tooManyEvidence := valid
	tooManyEvidence.Evidences = make([]Evidence, maxEvidencePerTask+1)
	if err := tooManyEvidence.Validate(); err == nil || !strings.Contains(err.Error(), "evidences") {
		t.Fatalf("too many evidences = %v", err)
	}
	// newID returns prefixed unique values.
	a, b := newID("x"), newID("x")
	if !strings.HasPrefix(a, "x-") || a == b {
		t.Fatalf("newID = %q %q", a, b)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestSubbATPlanHelpers(t *testing.T) {
	task := Task{Objective: "Do the thing", Criteria: []string{"c1"}, Limits: Limits{MaxContextBytes: 65536}}
	v := Verification{ID: "v1"}
	if _, err := normalizeStepDrafts(task, nil); err == nil {
		t.Fatal("empty plan must fail")
	}
	if _, err := normalizeStepDrafts(task, make([]PlanStepDraft, maxPlanSteps+1)); err == nil {
		t.Fatal("too many steps must fail")
	}
	if _, err := normalizeStepDrafts(task, []PlanStepDraft{{ID: "a", Title: "A"}, {ID: "a", Title: "B"}}); err == nil {
		t.Fatal("duplicate IDs must fail")
	}
	if _, err := normalizeStepDrafts(task, []PlanStepDraft{{Title: "  "}}); err == nil {
		t.Fatal("blank title must fail")
	}
	if _, err := normalizeStepDrafts(task, []PlanStepDraft{{Title: strings.Repeat("x", 201)}}); err == nil {
		t.Fatal("long title must fail")
	}
	if _, err := normalizeStepDrafts(task, []PlanStepDraft{{Title: "A", Goal: strings.Repeat("x", maxStepText+1)}}); err == nil {
		t.Fatal("long goal must fail")
	}
	if _, err := normalizeStepDrafts(task, []PlanStepDraft{{Title: "A", VerificationIDs: []string{"missing"}}}); err == nil {
		t.Fatal("unknown verification must fail")
	}
	if _, err := normalizeStepDrafts(task, []PlanStepDraft{{Title: "A", DependsOn: []string{"missing"}}}); err == nil {
		t.Fatal("unknown dependency must fail")
	}
	// Empty IDs receive generated ones; duplicate verification ids are compacted.
	steps, err := normalizeStepDrafts(Task{Verifications: []Verification{v}}, []PlanStepDraft{
		{Title: "A", VerificationIDs: []string{"v1", "v1"}, ExpectedFiles: []string{"", " a.go "}},
	})
	if err != nil || len(steps) != 1 || steps[0].ID == "" || len(steps[0].VerificationIDs) != 1 || len(steps[0].ExpectedFiles) != 1 {
		t.Fatalf("normalized plan steps = %+v %v", steps, err)
	}

	if stepAt(nil, "a") != nil {
		t.Fatal("stepAt nil must be nil")
	}
	plan := &Plan{Steps: []PlanStep{{ID: "a", Title: "A"}}}
	if stepAt(plan, "missing") != nil || stepAt(plan, "a") == nil {
		t.Fatal("stepAt lookup failed")
	}

	// stepFinished/handles missing step and each outcome.
	startedTask := Task{Plan: &Plan{Steps: []PlanStep{{ID: "a", Status: StepTodo}}}}
	stepStarted(&startedTask, "missing", "att", time.Now())
	stepStarted(&startedTask, "a", "att", time.Now())
	if startedTask.Plan.Steps[0].Status != StepRunning || len(startedTask.Plan.Steps[0].AttemptIDs) != 1 {
		t.Fatalf("stepStarted = %+v", startedTask.Plan.Steps[0])
	}
	for status, want := range map[Status]StepStatus{StatusCompleted: StepToVerify, StatusStopped: StepCancelled, StatusFailed: StepFailed} {
		task := Task{Plan: &Plan{Steps: []PlanStep{{ID: "a", Status: StepRunning}}}}
		stepFinished(&task, "a", status, time.Now())
		if task.Plan.Steps[0].Status != want {
			t.Errorf("stepFinished(%s) = %s want %s", status, task.Plan.Steps[0].Status, want)
		}
	}
	stepFinished(&startedTask, "missing", StatusCompleted, time.Now())

	// latestOutcome / evaluateSteps.
	if _, ok := latestOutcome(nil, "v1", "a"); ok {
		t.Fatal("latestOutcome empty must not find")
	}
	ev := []Evidence{{VerificationID: "v1", AttemptID: "a", Outcome: EvidenceFailed}, {VerificationID: "v1", AttemptID: "a", Outcome: EvidencePassed}}
	if outcome, ok := latestOutcome(ev, "v1", "a"); !ok || outcome != EvidencePassed {
		t.Fatalf("latestOutcome = %s %v", outcome, ok)
	}
	evaluateSteps(&Task{}, time.Now())
	passTask := Task{
		Plan:      &Plan{Steps: []PlanStep{{ID: "a", Status: StepToVerify, VerificationIDs: []string{"v1"}, AttemptIDs: []string{"att"}}, {ID: "b", Status: StepToVerify, VerificationIDs: []string{"v2"}, AttemptIDs: []string{"att"}}}},
		Evidences: []Evidence{{VerificationID: "v1", AttemptID: "att", Outcome: EvidencePassed}, {VerificationID: "v2", AttemptID: "att", Outcome: EvidenceFailed}},
	}
	evaluateSteps(&passTask, time.Now())
	if passTask.Plan.Steps[0].Status != StepCompleted || passTask.Plan.Steps[1].Status != StepFailed {
		t.Fatalf("evaluateSteps = %+v", passTask.Plan.Steps)
	}
	// Incomplete evidence leaves the step waiting.
	pending := Task{Plan: &Plan{Steps: []PlanStep{{ID: "a", Status: StepToVerify, VerificationIDs: []string{"v1"}, AttemptIDs: []string{"att"}}}}}
	evaluateSteps(&pending, time.Now())
	if pending.Plan.Steps[0].Status != StepToVerify {
		t.Fatalf("incomplete step changed: %+v", pending.Plan.Steps[0])
	}

	// stepStartCheck errors and success with rich message.
	unapproved := Task{Plan: &Plan{Revision: 1}}
	if _, _, err := stepStartCheck(unapproved, "a"); err == nil {
		t.Fatal("unapproved plan must fail")
	}
	approved := Task{
		Objective: "Objective", Criteria: []string{"crit"},
		Scenarios: []ScenarioRef{{ID: "s1", Title: "Scenario", Criteria: []string{"c1"}}},
		Limits:    Limits{MaxContextBytes: 65536},
		Plan: &Plan{Revision: 1, ApprovedRevision: 1, Steps: []PlanStep{
			{ID: "a", Title: "Step A", Status: StepCompleted},
			{ID: "b", Title: "Step B", Status: StepTodo, DependsOn: []string{"a"}, VerificationIDs: []string{"v1"}, Goal: "goal text", ExpectedFiles: []string{"f.go"}},
			{ID: "c", Title: "Step C", Status: StepRunning},
			{ID: "d", Title: "Step D", Status: StepCompleted},
		}},
	}
	if _, _, err := stepStartCheck(approved, "missing"); err == nil {
		t.Fatal("missing step must fail")
	}
	if _, _, err := stepStartCheck(approved, "d"); err == nil {
		t.Fatal("completed step must fail")
	}
	if _, _, err := stepStartCheck(approved, "c"); err == nil {
		t.Fatal("running step must fail")
	}
	waitTask := approved
	waitTask.Plan = &Plan{Revision: 1, ApprovedRevision: 1, Steps: []PlanStep{{ID: "x", Title: "X", Status: StepTodo, DependsOn: []string{"a"}}}}
	if _, _, err := stepStartCheck(waitTask, "x"); err == nil {
		t.Fatal("unmet dependency must fail")
	}
	step, prompt, err := stepStartCheck(approved, "b")
	if err != nil || step.ID != "b" || !strings.Contains(prompt, "goal text") || !strings.Contains(prompt, "f.go") || !strings.Contains(prompt, "Scenario") || !strings.Contains(prompt, "- Step A") || !strings.Contains(prompt, "verifications") {
		t.Fatalf("step prompt = %q err=%v", prompt, err)
	}
	// Step without verifications mentions user review.
	approved.Plan.Steps[1].VerificationIDs = nil
	_, prompt, err = stepStartCheck(approved, "b")
	if err != nil || !strings.Contains(prompt, "user will review") {
		t.Fatalf("no-verification prompt = %q err=%v", prompt, err)
	}
}

func TestSubbATServicePlanAndPRDraft(t *testing.T) {
	service, _ := newTestService(t)
	root := t.TempDir()
	task, err := service.Create(testDraft(root))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.StepPrompt("missing", "a"); err == nil {
		t.Fatal("StepPrompt missing task must fail")
	}
	if _, err := service.StepPrompt(task.ID, "a"); err == nil {
		t.Fatal("StepPrompt without plan must fail")
	}
	if _, err := service.ApprovePlan(task.ID); err == nil {
		t.Fatal("ApprovePlan without plan must fail")
	}
	if _, err := service.SetPlan(task.ID, []PlanStepDraft{{ID: "a", Title: "Step A", Goal: "do it"}, {ID: "b", Title: "Step B", DependsOn: []string{"a"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StepPrompt(task.ID, "a"); err == nil {
		t.Fatal("StepPrompt unapproved plan must fail")
	}
	if _, err := service.ApprovePlan(task.ID); err != nil {
		t.Fatal(err)
	}
	prompt, err := service.StepPrompt(task.ID, "a")
	if err != nil || !strings.Contains(prompt, "Step A") {
		t.Fatalf("StepPrompt = %q %v", prompt, err)
	}
	// ConfirmStep error branches: wrong status and verified step.
	if _, err := service.ConfirmStep(task.ID, "missing"); err == nil {
		t.Fatal("ConfirmStep missing step must fail")
	}
	if _, err := service.ConfirmStep(task.ID, "a"); err == nil {
		t.Fatal("ConfirmStep todo step must fail")
	}
	// DraftPullRequest.
	draft, err := service.DraftPullRequest(task.ID)
	if err != nil || !strings.Contains(draft.Body, "## Summary") || !strings.Contains(draft.Body, "- [ ] Step A") || !strings.Contains(draft.Body, "No verification was recorded") {
		t.Fatalf("DraftPullRequest = %+v %v", draft, err)
	}
	if _, err := service.DraftPullRequest("missing"); err == nil {
		t.Fatal("DraftPullRequest missing task must fail")
	}
	service.mu.Lock()
	empty := service.tasks[task.ID]
	empty.Objective = "  "
	service.tasks[task.ID] = empty
	service.mu.Unlock()
	if _, err := service.DraftPullRequest(task.ID); err == nil || !strings.Contains(err.Error(), "no objective") {
		t.Fatalf("empty objective PR = %v", err)
	}
	service.mu.Lock()
	service.tasks[task.ID] = task
	service.mu.Unlock()

	// PR draft rendering: long title, confirmed step, failed step, verifications and workspace.
	long := Task{
		Objective: strings.Repeat("word ", 20) + "\nsecond line",
		Criteria:  []string{"criterion one"},
		Plan: &Plan{Steps: []PlanStep{
			{ID: "a", Title: "Done", Status: StepCompleted, ConfirmedWithoutVerification: true},
			{ID: "b", Title: "Failed", Status: StepFailed},
		}},
		Verifications: []Verification{
			{ID: "v1", Label: "unit tests", ScenarioID: "s1", CriterionID: "c1"},
			{ID: "v2", Label: "bad test"},
			{ID: "v3", Label: "missing"},
		},
		Evidences: []Evidence{
			{VerificationID: "v1", Outcome: EvidencePassed, Command: "go test"},
			{VerificationID: "v2", Outcome: EvidenceError, Command: "make test"},
		},
		Workspace: &Workspace{Branch: "adomnia/task", BaseSHA: "0123456789abcdef"},
	}
	rendered := prDraft(long)
	if !strings.HasSuffix(rendered.Title, "…") || !strings.Contains(rendered.Body, "confirmed by the author") || !strings.Contains(rendered.Body, "— failed") ||
		!strings.Contains(rendered.Body, "scenario s1, criterion c1") || !strings.Contains(rendered.Body, "Not verified") ||
		!strings.Contains(rendered.Body, "adomnia/task") || !strings.Contains(rendered.Body, "01234567") {
		t.Fatalf("prDraft = %+v", rendered)
	}
	if len(shortSHA("short")) != 5 || shortSHA("0123456789") != "01234567" {
		t.Fatal("shortSHA mismatch")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestSubbATCommentsAndScenarios(t *testing.T) {
	task := Task{Evidences: []Evidence{{ID: "ev1"}}}
	if !hasEvidence(task, "ev1") || hasEvidence(task, "missing") {
		t.Fatal("hasEvidence mismatch")
	}
	badDrafts := []ReviewCommentDraft{
		{Path: "a.go", Body: "  ", StartLine: 1, EndLine: 1},
		{Path: "a.go", Body: strings.Repeat("x", maxCommentBody+1), StartLine: 1, EndLine: 1},
		{Path: "", Body: "body"},
		{Path: "/abs.go", Body: "body", StartLine: 1, EndLine: 1},
		{Path: "../escape.go", Body: "body", StartLine: 1, EndLine: 1},
		{Path: "C:/a.go", Body: "body", StartLine: 1, EndLine: 1},
		{Path: "a.go", Body: "body", StartLine: 0, EndLine: 1},
		{Path: "a.go", Body: "body", StartLine: 3, EndLine: 2},
		{EvidenceID: "missing", Body: "body"},
	}
	for index, draft := range badDrafts {
		if _, err := normalizeCommentDraft(task, draft); err == nil {
			t.Errorf("bad comment draft %d accepted", index)
		}
	}
	ok, err := normalizeCommentDraft(task, ReviewCommentDraft{Path: `dir\a.go`, Side: "weird", Body: " body ", StartLine: 1, EndLine: 2, Excerpt: strings.Repeat("e", maxCommentExcerpt+10)})
	if err != nil || ok.Path != "dir/a.go" || ok.Side != "new" || !strings.Contains(ok.Excerpt, "[truncated]") || ok.Body != "body" {
		t.Fatalf("normalized comment = %+v %v", ok, err)
	}
	oldSide, err := normalizeCommentDraft(task, ReviewCommentDraft{Path: "a.go", Side: "old", Body: "b", StartLine: 1, EndLine: 1})
	if err != nil || oldSide.Side != "old" {
		t.Fatalf("old side = %+v %v", oldSide, err)
	}
	evidenceOnly, err := normalizeCommentDraft(task, ReviewCommentDraft{EvidenceID: "ev1", Body: "b"})
	if err != nil || evidenceOnly.Path != "" {
		t.Fatalf("evidence comment = %+v %v", evidenceOnly, err)
	}

	if got := commentTarget(ReviewComment{EvidenceID: "ev1"}); got != "evidence ev1" {
		t.Fatalf("evidence target = %q", got)
	}
	if got := commentTarget(ReviewComment{Path: "a.go", StartLine: 2, EndLine: 2}); got != "a.go:2" {
		t.Fatalf("single line target = %q", got)
	}
	if got := commentTarget(ReviewComment{Path: "a.go", StartLine: 2, EndLine: 4}); got != "a.go:2-4" {
		t.Fatalf("range target = %q", got)
	}
	if commentsMessage(nil) != "" {
		t.Fatal("empty comments message must be empty")
	}
	message := commentsMessage([]ReviewComment{
		{Path: "a.go", Side: "old", StartLine: 1, EndLine: 1, Excerpt: "x := 1", Body: "change this"},
		{EvidenceID: "ev1", Body: "check this"},
	})
	if !strings.Contains(message, "the version before your change") || !strings.Contains(message, "About evidence ev1") || !strings.Contains(message, "x := 1") {
		t.Fatalf("commentsMessage = %q", message)
	}

	service, _ := newTestService(t)
	created, err := service.Create(testDraft(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.AddComment(created.ID, ReviewCommentDraft{Path: "a.go", Body: "first", StartLine: 1, EndLine: 1}); err != nil {
		t.Fatal(err)
	}
	withComment, _ := service.Get(created.ID)
	if len(withComment.Comments) != 1 || withComment.Comments[0].Status != CommentOpen {
		t.Fatalf("added comment = %+v", withComment.Comments)
	}
	commentID := withComment.Comments[0].ID
	if _, err := service.SetCommentStatus(created.ID, "missing", true); err == nil {
		t.Fatal("SetCommentStatus missing must fail")
	}
	if _, err := service.SetCommentStatus(created.ID, commentID, true); err != nil {
		t.Fatal(err)
	}
	resolved, _ := service.Get(created.ID)
	if resolved.Comments[0].Status != CommentResolved {
		t.Fatalf("status = %s", resolved.Comments[0].Status)
	}
	// Sent comments cannot be resolved or removed.
	service.mu.Lock()
	taskCopy := service.tasks[created.ID]
	taskCopy.Comments[0].Status = CommentSent
	service.tasks[created.ID] = taskCopy
	service.mu.Unlock()
	if _, err := service.SetCommentStatus(created.ID, commentID, true); err == nil {
		t.Fatal("sent comment resolve must fail")
	}
	if _, err := service.RemoveComment(created.ID, commentID); err == nil {
		t.Fatal("sent comment remove must fail")
	}
	if _, err := service.RemoveComment(created.ID, "missing"); err == nil {
		t.Fatal("RemoveComment missing must fail")
	}
	if _, err := service.RemoveComment(created.ID, commentID); err == nil {
		t.Fatal("sent comment remove must fail")
	}
	// markCommentsFinished moves only matching sent comments.
	mark := Task{Comments: []ReviewComment{{ID: "c1", SentInAttemptID: "a1", Status: CommentSent}, {ID: "c2", SentInAttemptID: "a2", Status: CommentSent}}}
	markCommentsFinished(&mark, "a1", time.Now())
	if mark.Comments[0].Status != CommentToReview || mark.Comments[1].Status != CommentSent {
		t.Fatalf("markCommentsFinished = %+v", mark.Comments)
	}
	// Full comment list rejects new ones.
	full := service.tasks[created.ID]
	full.Comments = make([]ReviewComment, maxCommentsPerTask)
	service.mu.Lock()
	service.tasks[created.ID] = full
	service.mu.Unlock()
	if _, err := service.AddComment(created.ID, ReviewCommentDraft{Path: "a.go", Body: "b", StartLine: 1, EndLine: 1}); err == nil {
		t.Fatal("comment limit must be enforced")
	}
	if _, err := service.AddComment("missing", ReviewCommentDraft{Path: "a.go", Body: "b", StartLine: 1, EndLine: 1}); err == nil {
		t.Fatal("AddComment missing task must fail")
	}

	// Scenarios.
	scenarioService, _ := newTestService(t)
	st, err := scenarioService.Create(testDraft(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	prose := acceptance.Scenario{ID: "scn-1", Title: "Prose only", Criteria: []acceptance.Criterion{{ID: "c1", Text: "no check"}}}
	if _, err := scenarioService.AddScenario(st.ID, prose); err == nil {
		t.Fatal("scenario without executable criteria must fail")
	}
	scenario := acceptance.Scenario{
		ID: "scn-1", Title: "Active", Criteria: []acceptance.Criterion{
			{ID: "c1", Text: "short criterion", Check: &acceptance.Check{Kind: "test", Headers: map[string]string{"X-B": "2", "X-A": "1"}, TimeoutSeconds: 10}},
		},
	}
	withScenario, err := scenarioService.AddScenario(st.ID, scenario)
	if err != nil || len(withScenario.Scenarios) != 1 || len(withScenario.Verifications) != 1 || !strings.Contains(withScenario.Verifications[0].Label, "scn-1") {
		t.Fatalf("AddScenario = %+v %v", withScenario, err)
	}
	// Default label for a long criterion text is truncated with an ellipsis.
	longDraft := checkDraft(acceptance.Scenario{ID: "scn-2"}, acceptance.Criterion{ID: "c1", Text: strings.Repeat("long text ", 20), Check: &acceptance.Check{Kind: "test"}})
	if !strings.HasSuffix(longDraft.Label, "…") || len(longDraft.Label) > maxVerificationLabel+2 {
		t.Fatalf("long criterion label = %q", longDraft.Label)
	}
	// Same scenario again adds nothing (all criteria present).
	if _, err := scenarioService.AddScenario(st.ID, scenario); err == nil {
		t.Fatal("duplicate scenario must fail when no new criteria")
	}
	// Update existing scenario ref with a new criterion.
	scenario.Criteria = append(scenario.Criteria, acceptance.Criterion{ID: "c2", Text: "second", Check: &acceptance.Check{Kind: "test", Label: "Custom label", Packages: []string{"./..."}}})
	updated, err := scenarioService.AddScenario(st.ID, scenario)
	if err != nil || len(updated.Scenarios) != 1 || len(updated.Scenarios[0].Criteria) != 2 || updated.Scenarios[0].Title != "Active" {
		t.Fatalf("scenario ref update = %+v %v", updated.Scenarios, err)
	}
	if scenariosMessage(nil) != "" || !strings.Contains(scenariosMessage(updated.Scenarios), "scn-1") {
		t.Fatal("scenariosMessage mismatch")
	}
	if _, err := scenarioService.AddScenario("missing", scenario); err == nil {
		t.Fatal("AddScenario missing task must fail")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestSubbATVerificationNormalizationAndWorkspace(t *testing.T) {
	// normalizePageDraft.
	page, err := normalizePageDraft(VerificationDraft{Kind: VerificationPage, URL: "http://127.0.0.1:8080/orders"})
	if err != nil || page.Method != "GET" || page.SettleSeconds != 2 || page.TimeoutSeconds != 60 || page.Label != "Page 127.0.0.1:8080/orders" {
		t.Fatalf("page defaults = %+v %v", page, err)
	}
	for _, bad := range []VerificationDraft{
		{Kind: VerificationPage, URL: "relative/path"},
		{Kind: VerificationPage, URL: "ftp://example.com/x"},
		{Kind: VerificationPage, URL: "http://localhost:3000", SettleSeconds: -1},
		{Kind: VerificationPage, URL: "http://localhost:3000", SettleSeconds: 31},
		{Kind: VerificationPage, URL: "http://example.com", Service: ServiceLaunch{Name: "web", Configuration: `{"cmd":"npm"}`}},
	} {
		if _, err := normalizePageDraft(bad); err == nil {
			t.Errorf("bad page draft accepted: %+v", bad)
		}
	}
	allowed, err := normalizePageDraft(VerificationDraft{Kind: VerificationPage, URL: "http://example.com", AllowRemote: true, Service: ServiceLaunch{Name: "web", Configuration: `{"cmd":"npm"}`}})
	if err != nil || allowed.Service.ReadyTimeoutSeconds != defaultServiceReady || !strings.HasPrefix(allowed.Label, "Page example.com") {
		t.Fatalf("remote page = %+v %v", allowed, err)
	}

	// validateRequestPayload.
	if err := validateRequestPayload(VerificationDraft{Headers: make([]VerificationHeader, maxVerificationHeaders+1)}); err == nil {
		t.Fatal("too many headers must fail")
	}
	for _, name := range []string{"", "   ", "X:Bad", "X\r\nBad"} {
		if err := validateRequestPayload(VerificationDraft{Headers: []VerificationHeader{{Name: name, Value: "v"}}}); err == nil {
			t.Errorf("header %q accepted", name)
		}
	}
	if err := validateRequestPayload(VerificationDraft{Body: strings.Repeat("x", maxVerificationBody+1)}); err == nil {
		t.Fatal("oversized body must fail")
	}

	// normalizeVerificationDraft: label length, timeout ceiling, invalid kind.
	if _, err := normalizeVerificationDraft(VerificationDraft{Kind: VerificationTest, Label: strings.Repeat("x", maxVerificationLabel+1)}); err == nil {
		t.Fatal("long label must fail")
	}
	if _, err := normalizeVerificationDraft(VerificationDraft{Kind: VerificationTest, TimeoutSeconds: maxVerificationTimeout + 1}); err == nil {
		t.Fatal("timeout ceiling must fail")
	}
	if _, err := normalizeVerificationDraft(VerificationDraft{Kind: "other"}); err == nil {
		t.Fatal("unknown kind must fail")
	}
	if test, err := normalizeVerificationDraft(VerificationDraft{Kind: VerificationTest, TimeoutSeconds: -5}); err != nil || test.TimeoutSeconds != 1 || test.Language != "go" || test.Label != "Language tests" {
		t.Fatalf("negative timeout normalized = %+v %v", test, err)
	}

	// normalizeWorkspaceRequest.
	for _, bad := range []WorkspaceRequest{
		{TaskID: "", RepoRoot: t.TempDir()},
		{TaskID: "Bad_ID", RepoRoot: t.TempDir()},
		{TaskID: "task-1", RepoRoot: ""},
		{TaskID: "task-1", RepoRoot: "relative/path"},
		{TaskID: "task-1", RepoRoot: t.TempDir(), BaseRef: "-flag"},
		{TaskID: "task-1", RepoRoot: t.TempDir(), BaseRef: "has space"},
	} {
		if _, err := normalizeWorkspaceRequest(bad); err == nil {
			t.Errorf("bad workspace request accepted: %+v", bad)
		}
	}
	req, err := normalizeWorkspaceRequest(WorkspaceRequest{TaskID: "task-1", RepoRoot: t.TempDir()})
	if err != nil || req.BaseRef != "HEAD" {
		t.Fatalf("workspace defaults = %+v %v", req, err)
	}

	// integrationTarget error paths with a plain provider.
	service, _ := newTestService(t)
	if _, err := service.CompareWorkspace("missing"); err == nil {
		t.Fatal("CompareWorkspace missing must fail")
	}
	task, _ := service.Create(testDraft(t.TempDir()))
	if _, err := service.CompareWorkspace(task.ID); err == nil || !strings.Contains(err.Error(), "no isolated workspace") {
		t.Fatalf("no workspace error = %v", err)
	}
	provider := &fakeProvider{}
	service.SetWorkspaceProvider(provider)
	created, err := service.CreateWorkspace(task.ID, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CompareWorkspace(created.ID); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("non-integrator error = %v", err)
	}
	service.SetWorkspaceProvider(&subbIntegrator{fakeProvider: provider})
	comparison, err := service.CompareWorkspace(created.ID)
	if err != nil || len(comparison.Overlaps) != 1 || comparison.Overlaps[0] != "b.go" || len(comparison.LocalOverlaps) != 1 {
		t.Fatalf("comparison = %+v %v", comparison, err)
	}
	check, err := service.IntegrateWorkspace(created.ID, true)
	if err != nil || !check.Checked || !check.Applied {
		t.Fatalf("integrate check = %+v %v", check, err)
	}
	applied, err := service.IntegrateWorkspace(created.ID, false)
	if err != nil || applied.Checked {
		t.Fatalf("integrate apply = %+v %v", applied, err)
	}
	reloaded, _ := service.Get(created.ID)
	if reloaded.Workspace == nil || !reloaded.Workspace.Integration.Applied {
		t.Fatalf("integration not recorded: %+v", reloaded.Workspace)
	}
	_ = filepath.Clean
	_ = errors.New
}

type subbIntegrator struct {
	*fakeProvider
}

func (s *subbIntegrator) Compare(Workspace) (WorkspaceComparison, error) {
	return WorkspaceComparison{
		ChangedFiles: []string{"a.go", "b.go"}, TargetChanged: []string{"b.go"}, LocalChanges: []string{"b.go"},
	}, nil
}

func (s *subbIntegrator) Integrate(Workspace, bool) (Integration, error) {
	return Integration{Applied: true, Files: []string{"a.go"}, Conflicts: []string{"b.go"}}, nil
}

func TestSubbATIntegrateErrors(t *testing.T) {
	service, _ := newTestService(t)
	if _, err := service.IntegrateWorkspace("missing", true); err == nil {
		t.Fatal("missing task must fail")
	}
	task, _ := service.Create(testDraft(t.TempDir()))
	if _, err := service.IntegrateWorkspace(task.ID, true); err == nil {
		t.Fatal("task without workspace must fail")
	}
}
