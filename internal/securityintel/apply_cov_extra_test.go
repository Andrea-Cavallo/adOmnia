package securityintel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type covNoEditAdapter struct {
	ecosystem Ecosystem
	name      string
}

func (f *covNoEditAdapter) Ecosystem() Ecosystem { return f.ecosystem }
func (f *covNoEditAdapter) Discover(_ context.Context, root string) ([]Target, error) {
	return []Target{{Ecosystem: f.ecosystem, Root: root, Manifest: filepath.Join(root, "lib.manifest"), Name: f.name}}, nil
}
func (f *covNoEditAdapter) Resolve(context.Context, Target, ResolveOptions) (Resolution, error) {
	return Resolution{}, nil
}
func (f *covNoEditAdapter) VerifySteps(Target, Component, string, ResolveOptions) []VerifyStep {
	return nil
}

type covEmptyResolveAdapter struct{ fakeAdapter }

func (f *covEmptyResolveAdapter) Resolve(context.Context, Target, ResolveOptions) (Resolution, error) {
	return Resolution{}, nil
}

type covResolveErrAdapter struct {
	fakeAdapter
	err error
}

func (f *covResolveErrAdapter) Resolve(_ context.Context, target Target, _ ResolveOptions) (Resolution, error) {
	return Resolution{}, f.err
}

func TestApplyCovExtraPlanValidationErrors(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "lib.manifest")
	if err := os.WriteFile(manifest, []byte("name example.com/lib\nversion 1.2.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/lib", Version: "1.2.3", Manifest: manifest}
	engine := New([]EcosystemAdapter{&fakeAdapter{ecosystem: EcosystemGo, name: component.Name, editable: true}}, []Source{&fakeSource{}}, nil, nil)
	store := NewPlanStore()
	ctx := context.Background()

	if _, err := store.Plan(ctx, engine, UpgradeRequest{Component: Component{Ecosystem: EcosystemGo, Name: "x"}, TargetVersion: "1.0.0"}); err == nil || !strings.Contains(err.Error(), "no manifest") {
		t.Fatalf("missing manifest err = %v", err)
	}
	if _, err := store.Plan(ctx, engine, UpgradeRequest{Component: component}); err == nil || !strings.Contains(err.Error(), "no target version") {
		t.Fatalf("missing target err = %v", err)
	}
	if _, err := store.Plan(ctx, engine, UpgradeRequest{Component: component, TargetVersion: "1.2.3"}); err == nil || !strings.Contains(err.Error(), "already at version") {
		t.Fatalf("same version err = %v", err)
	}
	badEco := component
	badEco.Ecosystem = Ecosystem("fortran")
	if _, err := store.Plan(ctx, engine, UpgradeRequest{Component: badEco, TargetVersion: "1.2.4"}); err == nil || !strings.Contains(err.Error(), "no adapter") {
		t.Fatalf("no adapter err = %v", err)
	}

	noEditEngine := New([]EcosystemAdapter{&covNoEditAdapter{ecosystem: EcosystemGo, name: component.Name}}, []Source{&fakeSource{}}, nil, nil)
	if _, err := store.Plan(ctx, noEditEngine, UpgradeRequest{Component: component, TargetVersion: "1.2.4"}); err == nil || !strings.Contains(err.Error(), "not available for ecosystem") {
		t.Fatalf("non-editor err = %v", err)
	}

	missing := component
	missing.Manifest = filepath.Join(root, "missing.manifest")
	if _, err := store.Plan(ctx, engine, UpgradeRequest{Component: missing, TargetVersion: "1.2.4"}); err == nil || !strings.Contains(err.Error(), "read ") {
		t.Fatalf("missing file err = %v", err)
	}

	wrongVersion := component
	wrongVersion.Version = "9.9.9"
	if _, err := store.Plan(ctx, engine, UpgradeRequest{Component: wrongVersion, TargetVersion: "1.2.4"}); err == nil || !strings.Contains(err.Error(), "is not declared") {
		t.Fatalf("unchanged manifest err = %v", err)
	}

	notEditable := New([]EcosystemAdapter{&fakeAdapter{ecosystem: EcosystemGo, name: component.Name, editable: false}}, []Source{&fakeSource{}}, nil, nil)
	if _, err := store.Plan(ctx, notEditable, UpgradeRequest{Component: component, TargetVersion: "1.2.4"}); err == nil {
		t.Fatal("adapter refusing edit must return error")
	}

	// Preview failure is turned into an advice instead of failing the plan.
	brokenEngine := New([]EcosystemAdapter{&fakeAdapter{ecosystem: EcosystemGo, name: component.Name, editable: true}}, []Source{&fakeSource{err: errors.New("sources down")}}, nil, nil)
	plan, err := store.Plan(ctx, brokenEngine, UpgradeRequest{Component: component, TargetVersion: "1.2.4"})
	if err != nil {
		t.Fatalf("plan with broken source: %v", err)
	}
	if !strings.Contains(plan.Preview.Advice, "could not be previewed") {
		t.Fatalf("expected preview advice, got %q", plan.Preview.Advice)
	}

	// Open plan prevents another plan for the same manifest.
	if _, err := store.Plan(ctx, engine, UpgradeRequest{Component: component, TargetVersion: "1.2.5"}); err == nil || !strings.Contains(err.Error(), "already open") {
		t.Fatalf("overlap err = %v", err)
	}
}

func TestApplyCovExtraRunStepAndFinishEdges(t *testing.T) {
	store, engine, plan, manifest := setupPlan(t, []VerifyStep{{
		ID: "inspect", Label: "Inspect build", RequiresProcess: false,
	}})
	ctx := context.Background()

	if _, err := store.RunStep(ctx, engine, "missing", StepWrite, ResolveOptions{}); err == nil || !strings.Contains(err.Error(), "unknown remediation plan") {
		t.Fatalf("unknown plan err = %v", err)
	}
	if _, err := store.RunStep(ctx, engine, plan.ID, "nope", ResolveOptions{}); err == nil || !strings.Contains(err.Error(), "unknown verification step") {
		t.Fatalf("unknown step err = %v", err)
	}
	// Rescan before write fails without running anything.
	before, err := store.RunStep(ctx, engine, plan.ID, StepRescan, ResolveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if statusOf(before, StepRescan) != StepFailed || !strings.Contains(outputOf(before, StepRescan), "not written yet") {
		t.Fatalf("rescan before write: %q %q", statusOf(before, StepRescan), outputOf(before, StepRescan))
	}

	// Non-process step completes with no action.
	inspected, err := store.RunStep(ctx, engine, plan.ID, "inspect", ResolveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if statusOf(inspected, "inspect") != StepOK || !strings.Contains(outputOf(inspected, "inspect"), "no action required") {
		t.Fatalf("inspect: %q %q", statusOf(inspected, "inspect"), outputOf(inspected, "inspect"))
	}
	// Re-running an OK step returns the copy unchanged.
	again, err := store.RunStep(ctx, engine, plan.ID, "inspect", ResolveOptions{})
	if err != nil || statusOf(again, "inspect") != StepOK {
		t.Fatalf("re-run OK step: %v %q", err, statusOf(again, "inspect"))
	}

	// Write twice: the step stays OK and the stored state already has the change applied.
	first, err := store.RunStep(ctx, engine, plan.ID, StepWrite, ResolveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if statusOf(first, StepWrite) != StepOK {
		t.Fatalf("first write: %q", statusOf(first, StepWrite))
	}
	written, err := store.RunStep(ctx, engine, plan.ID, StepWrite, ResolveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if statusOf(written, StepWrite) != StepOK {
		t.Fatalf("second write: %q", statusOf(written, StepWrite))
	}
	// Direct call to runUpgradeStep on an applied-but-not-OK state covers the already-written branch.
	appliedState := &upgradePlanState{applied: true, plan: UpgradePlan{Manifest: manifest}}
	writeStep := &UpgradeStep{ID: StepWrite}
	if out, st := runUpgradeStep(ctx, engine, appliedState, writeStep, ResolveOptions{}); st != StepOK || !strings.Contains(out, "already written") {
		t.Fatalf("already written branch: %q %q", st, out)
	}

	// Backup path collision creates a timestamped backup.
	backup, err := writeManifestBackup(manifest, "first")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(backup, ".adomnia-restore-") {
		t.Fatalf("expected timestamped backup, got %s", backup)
	}
	_ = os.Remove(backup)
	_ = os.Remove(manifest + ".adomnia-restore")

	// Unknown plan and double-finish errors.
	if _, err := store.Finish("missing", false); err == nil || !strings.Contains(err.Error(), "unknown remediation plan") {
		t.Fatalf("finish unknown err = %v", err)
	}
	if _, err := store.Finish(plan.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Finish(plan.ID, false); err == nil || !strings.Contains(err.Error(), "already reverted") {
		t.Fatalf("double finish err = %v", err)
	}
	if _, err := store.RunStep(ctx, engine, plan.ID, StepWrite, ResolveOptions{}); err == nil || !strings.Contains(err.Error(), "already reverted") {
		t.Fatalf("run step on reverted err = %v", err)
	}
	if _, ok := store.Get("missing"); ok {
		t.Fatal("Get missing should be false")
	}
}

func TestApplyCovExtraResolveAndProcessSteps(t *testing.T) {
	ctx := context.Background()

	// Resolve error: skipped when processes not authorized, failed when authorized.
	failResolve := &covResolveErrAdapter{ecosystem: EcosystemGo, name: "example.com/lib", editable: true, err: errors.New("go missing\nsecond line")}
	engine := New([]EcosystemAdapter{failResolve}, []Source{&fakeSource{}}, nil, nil)
	store := NewPlanStore()
	root := t.TempDir()
	manifest := filepath.Join(root, "lib.manifest")
	_ = os.WriteFile(manifest, []byte("name example.com/lib\nversion 1.2.3\n"), 0o644)
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/lib", Version: "1.2.3", Manifest: manifest}
	plan, err := store.Plan(ctx, engine, UpgradeRequest{Component: component, TargetVersion: "1.2.4"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := store.RunStep(ctx, engine, plan.ID, StepResolve, ResolveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if statusOf(res, StepResolve) != StepSkipped {
		t.Fatalf("resolve skipped: %q", statusOf(res, StepResolve))
	}
	res, err = store.RunStep(ctx, engine, plan.ID, StepResolve, ResolveOptions{AllowProcesses: true})
	if err != nil {
		t.Fatal(err)
	}
	if statusOf(res, StepResolve) != StepFailed || outputOf(res, StepResolve) != "go missing" {
		t.Fatalf("resolve failed: %q %q", statusOf(res, StepResolve), outputOf(res, StepResolve))
	}

	// Resolved graph keeps an older version -> failed.
	adapter := &fakeAdapter{ecosystem: EcosystemGo, name: "example.com/lib", editable: true}
	engine2 := New([]EcosystemAdapter{adapter}, []Source{&fakeSource{}}, nil, nil)
	store2 := NewPlanStore()
	manifest2 := filepath.Join(t.TempDir(), "lib.manifest")
	_ = os.WriteFile(manifest2, []byte("name example.com/lib\nversion 1.2.3\n"), 0o644)
	component2 := Component{Ecosystem: EcosystemGo, Name: "example.com/lib", Version: "1.2.3", Manifest: manifest2}
	plan2, err := store2.Plan(ctx, engine2, UpgradeRequest{Component: component2, TargetVersion: "1.2.4"})
	if err != nil {
		t.Fatal(err)
	}
	// Write step modifies manifest to 1.2.4; force resolution to report an older version by
	// setting the manifest back to 1.2.3 before resolving.
	if _, err := store2.RunStep(ctx, engine2, plan2.ID, StepWrite, ResolveOptions{}); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(manifest2, []byte("name example.com/lib\nversion 1.2.3\n"), 0o644)
	res2, err := store2.RunStep(ctx, engine2, plan2.ID, StepResolve, ResolveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if statusOf(res2, StepResolve) != StepFailed || !strings.Contains(outputOf(res2, StepResolve), "still selects") {
		t.Fatalf("resolve older: %q %q", statusOf(res2, StepResolve), outputOf(res2, StepResolve))
	}
	// Missing component from resolved graph -> failed.
	emptyEngine := New([]EcosystemAdapter{&covEmptyResolveAdapter{fakeAdapter{ecosystem: EcosystemGo, name: component2.Name, editable: true}}}, []Source{&fakeSource{}}, nil, nil)
	store3 := NewPlanStore()
	manifest3 := filepath.Join(t.TempDir(), "lib.manifest")
	_ = os.WriteFile(manifest3, []byte("name example.com/lib\nversion 1.2.3\n"), 0o644)
	component3 := Component{Ecosystem: EcosystemGo, Name: "example.com/lib", Version: "1.2.3", Manifest: manifest3}
	plan3, err := store3.Plan(ctx, emptyEngine, UpgradeRequest{Component: component3, TargetVersion: "1.2.4"})
	if err != nil {
		t.Fatal(err)
	}
	res3, err := store3.RunStep(ctx, emptyEngine, plan3.ID, StepResolve, ResolveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if statusOf(res3, StepResolve) != StepFailed || !strings.Contains(outputOf(res3, StepResolve), "no longer in the resolved graph") {
		t.Fatalf("resolve missing: %q %q", statusOf(res3, StepResolve), outputOf(res3, StepResolve))
	}

	// runProcessStep without process authorization and missing program errors.
	state := &upgradePlanState{plan: UpgradePlan{Component: component2}}
	step := &UpgradeStep{ID: "x", Label: "Build", RequiresProcess: true, Program: "definitely-not-a-real-program-xyz"}
	out, status := runProcessStep(ctx, state, step, ResolveOptions{})
	if status != StepSkipped || !strings.Contains(out, "not authorized") {
		t.Fatalf("not authorized: %q %q", status, out)
	}
	out, status = runProcessStep(ctx, state, step, ResolveOptions{AllowProcesses: true})
	if status != StepFailed {
		t.Fatalf("missing program: %q %q", status, out)
	}

	// A real process: run the test binary's List mode? Use a child invoking the OS shell is
	// avoided; instead run the current test binary filtered to a non-matching test name, which
	// exits 0, exercising the success path with output capture.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	okStep := &UpgradeStep{
		ID: "self", Label: "Self run", RequiresProcess: true, Program: self,
		Args: []string{"-test.run", "^TestApplyCovExtraNoSuchTest$", "-test.count=1"},
		Dir:  t.TempDir(), Env: []string{"ADOMNIA_COV_EXTRA=1"},
	}
	out, status = runProcessStep(ctx, state, okStep, ResolveOptions{AllowProcesses: true})
	if status != StepOK || out == "" {
		t.Fatalf("self run: %q %q", status, out)
	}
	// Failing process with output.
	badStep := &UpgradeStep{
		ID: "selffail", Label: "Self fail", RequiresProcess: true, Program: self,
		Args: []string{"-test.run", "^TestApplyCovExtraNoSuchTest$", "-test.count=bad"},
	}
	out, status = runProcessStep(ctx, state, badStep, ResolveOptions{AllowProcesses: true})
	if status != StepFailed || out == "" {
		t.Fatalf("self fail: %q %q", status, out)
	}
}

func TestApplyCovExtraRescanBranchesAndHelpers(t *testing.T) {
	ctx := context.Background()
	// Rescan with remaining and introduces preview entries: one still present, one disappeared, one unconfirmed.
	advisory1 := testAdvisoryFrom("GO-2024-0001", "one", "1.0.0", 8)
	advisory2 := testAdvisoryFrom("GO-2024-0002", "two", "1.0.0", 7)
	advisory3 := testAdvisoryFrom("GO-2024-0003", "three", "1.0.0", 6)
	source := &fakeSource{byKey: map[string][]Advisory{
		"Go:example.com/lib@1.2.4": {advisory1, advisory2, advisory3},
	}}
	state := &upgradePlanState{
		applied: true,
		plan: UpgradePlan{
			Component:     Component{Ecosystem: EcosystemGo, Name: "example.com/lib", Version: "1.2.3"},
			TargetVersion: "1.2.4",
			Preview: UpgradePreview{
				Resolves:   []AdvisoryImpact{{ID: "GO-2024-0001"}},
				Remaining:  []AdvisoryImpact{{ID: "GO-2024-0002"}, {ID: "GO-2024-0004"}},
				Introduces: []AdvisoryImpact{{ID: "GO-2024-0003"}, {ID: "GO-2024-0005"}},
			},
		},
	}
	engine := New(nil, []Source{source}, nil, nil)
	out, status := rescanUpgrade(ctx, engine, state)
	if status != StepFailed || !strings.Contains(out, "still reported") {
		t.Fatalf("rescan contradiction: %q %q", status, out)
	}
	for _, want := range []string{"remains at", "no longer reported at", "introduced by", "was not confirmed"} {
		if !strings.Contains(out, want) {
			t.Fatalf("rescan output missing %q:\n%s", want, out)
		}
	}

	// No preview data at all -> OK with explanation.
	empty := &upgradePlanState{applied: true, plan: UpgradePlan{Component: Component{Ecosystem: EcosystemGo, Name: "n", Version: "1"}, TargetVersion: "2"}}
	out, status = rescanUpgrade(ctx, engine, empty)
	if status != StepOK || !strings.Contains(out, "no advisory data") {
		t.Fatalf("rescan empty: %q %q", status, out)
	}

	// Write step failure when manifest cannot be read/backed up: replace manifest with a directory.
	root := t.TempDir()
	dirManifest := filepath.Join(root, "dir.manifest")
	if err := os.MkdirAll(filepath.Join(dirManifest, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeState := &upgradePlanState{plan: UpgradePlan{Manifest: dirManifest}, original: "a", patched: "b"}
	step := &UpgradeStep{ID: StepWrite}
	out, status = runUpgradeStep(context.Background(), engine, writeState, step, ResolveOptions{})
	if status != StepFailed {
		t.Fatalf("write over directory should fail: %q %q", status, out)
	}

	// Finish apply refused when plan not applied; applied restore failure when manifest is a directory.
	store := NewPlanStore()
	store.plans["p1"] = &upgradePlanState{plan: UpgradePlan{State: PlanProposed}, applied: false}
	if _, err := store.Finish("p1", true); err == nil || !strings.Contains(err.Error(), "not written yet") {
		t.Fatalf("finish not applied err = %v", err)
	}
	store.plans["p2"] = &upgradePlanState{plan: UpgradePlan{State: PlanApplied, Manifest: dirManifest}, applied: true, original: "old"}
	if _, err := store.Finish("p2", false); err == nil {
		t.Fatal("restore over directory should fail")
	}

	// Helper functions.
	if got := trimOutput("short"); got != "short" {
		t.Fatalf("trimOutput short = %q", got)
	}
	long := strings.Repeat("x", 5000)
	trimmed := trimOutput(long)
	if !strings.Contains(trimmed, "output truncated") || len(trimmed) > 5000 {
		t.Fatalf("trimOutput long len=%d", len(trimmed))
	}
	if got := firstMessage("one\ntwo"); got != "one" {
		t.Fatalf("firstMessage = %q", got)
	}
	if got := firstMessage("one\r\ntwo"); got != "one" {
		t.Fatalf("firstMessage crlf = %q", got)
	}
	if got := firstMessage("only"); got != "only" {
		t.Fatalf("firstMessage single = %q", got)
	}
	if got := splitDiffLines(""); got != nil {
		t.Fatalf("splitDiffLines empty = %v", got)
	}
	if got := splitDiffLines("a\r\nb\r\n"); len(got) != 2 || got[0] != "a" {
		t.Fatalf("splitDiffLines crlf = %v", got)
	}
	// diffLines large-product fallback.
	left := make([]string, 2001)
	right := make([]string, 2001)
	for i := range left {
		left[i] = "L" + string(rune('a'+i%26))
		right[i] = "R" + string(rune('a'+i%26))
	}
	ops := diffLines(left, right)
	if len(ops) != 4002 || ops[0].kind != '-' || ops[2000].kind != '-' || ops[2001].kind != '+' {
		t.Fatalf("large diff fallback ops=%d", len(ops))
	}
	// Multiple hunks with distant changes.
	before := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\n16\n17\n18\n19\n20\n"
	after := "one\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\n16\n17\n18\n19\ntwenty\n"
	diff := unifiedDiff("f", before, after)
	if strings.Count(diff, "@@ -") != 2 {
		t.Fatalf("expected two hunks:\n%s", diff)
	}
	if maxInt(1, 2) != 2 || maxInt(3, 2) != 3 || minInt(1, 2) != 1 || minInt(3, 2) != 2 {
		t.Fatal("maxInt/minInt mismatch")
	}
	if got := verificationSummary([]UpgradeStep{{Status: StepOK}, {Status: StepSkipped}, {Status: StepFailed}}); !strings.Contains(got, "1 skipped") || !strings.Contains(got, "1 failed") {
		t.Fatalf("verificationSummary = %q", got)
	}
	// planCopy detaches slices.
	original := UpgradePlan{Steps: []UpgradeStep{{ID: "a"}}}
	cp := planCopy(original)
	cp.Steps[0].ID = "b"
	if original.Steps[0].ID != "a" {
		t.Fatal("planCopy shares steps slice")
	}
	// writeManifest preserves mode.
	file := filepath.Join(t.TempDir(), "m.txt")
	_ = os.WriteFile(file, []byte("x"), 0o600)
	beforeInfo, _ := os.Stat(file)
	if err := writeManifest(file, "y"); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != beforeInfo.Mode().Perm() {
		t.Fatalf("mode not preserved: %v vs %v", info.Mode(), beforeInfo.Mode())
	}
	// writeManifest failure path: target in missing directory.
	if err := writeManifest(filepath.Join(t.TempDir(), "missing", "m"), "y"); err == nil {
		t.Fatal("expected write failure")
	}
}
