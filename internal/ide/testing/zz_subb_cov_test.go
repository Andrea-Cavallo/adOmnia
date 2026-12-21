package testing

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

type subbBatchParser struct{}

func (subbBatchParser) Parse([]byte) (Event, bool) { return Event{}, false }
func (subbBatchParser) ParseAll([]byte) []Event {
	return []Event{
		{Action: "run", Package: "p", Test: "T1"},
		{Action: "pass", Package: "p", Test: "T1", Output: "secret output"},
	}
}

func TestSubbCloneCoverageIsolation(t *testing.T) {
	if cloneCoverage(nil) != nil {
		t.Fatal("nil coverage clone must be nil")
	}
	original := &CoverageReport{
		Mode: "set", Statements: 2, Covered: 1, Percent: 50,
		Files: []CoverageFile{{Path: "a.go", Statements: 2, Covered: 1, Percent: 50, Blocks: []CoverageBlock{{StartLine: 1, StartColumn: 1, EndLine: 1, EndColumn: 2, Covered: true, Statements: 1}}}},
	}
	clone := cloneCoverage(original)
	if clone == original || len(clone.Files) != 1 || len(clone.Files[0].Blocks) != 1 {
		t.Fatalf("clone = %+v", clone)
	}
	clone.Files[0].Path = "changed.go"
	clone.Files[0].Blocks[0].Covered = false
	if original.Files[0].Path != "a.go" || !original.Files[0].Blocks[0].Covered {
		t.Fatal("clone aliased original coverage")
	}
}

func TestSubbPublishChangesAndResolveResults(t *testing.T) {
	var published []Snapshot
	r := &testRun{
		tree:   NewTree(),
		parser: neutralParser{},
		snapshot: Snapshot{
			RunID: "r1", SessionID: "s1", Status: TestRunning,
		},
		hooks: Hooks{
			Publish: func(s Snapshot) { published = append(published, s) },
			Results: func(results []TestResult) { results[0].Name += "-hooked" },
		},
	}
	// Clean run publishes nothing.
	r.publishChanges()
	if len(published) != 0 {
		t.Fatalf("published on clean run: %+v", published)
	}
	// A line event marks dirty; the next publish sends a partial snapshot with stripped output.
	r.line([]byte("pass"))
	r.publishChanges()
	if len(published) != 1 {
		t.Fatalf("published = %d", len(published))
	}
	snapshot := published[0]
	if !snapshot.Partial || len(snapshot.Results) == 0 || snapshot.Results[0].Output != "" {
		t.Fatalf("partial snapshot = %+v", snapshot)
	}
	if !strings.HasSuffix(snapshot.Results[0].Name, "-hooked") {
		t.Fatalf("results hook not applied: %+v", snapshot.Results)
	}
	// Second publish without changes is silent.
	r.publishChanges()
	if len(published) != 1 {
		t.Fatal("clean republish happened")
	}
	// Finished run ignores pending changes.
	r.mu.Lock()
	r.dirty, r.finished = true, true
	r.mu.Unlock()
	r.publishChanges()
	if len(published) != 1 {
		t.Fatal("finished run republished")
	}

	// resolveResults strips output even without hooks.
	results := []TestResult{{Name: "one", Output: "hidden"}}
	var noHook testRun
	noHook.resolveResults(results)
	if results[0].Output != "" {
		t.Fatalf("output not stripped: %+v", results[0])
	}

	// line applies all batch events and calls the Line hook.
	var lines [][]byte
	batch := &testRun{tree: NewTree(), parser: subbBatchParser{}, hooks: Hooks{Line: func(line []byte) { lines = append(lines, line) }}}
	batch.line([]byte("batch-line"))
	results, summary := batch.tree.Snapshot()
	if len(results) < 2 || summary.Passed != 1 || len(lines) != 1 {
		t.Fatalf("batch line results=%+v summary=%+v lines=%d", results, summary, len(lines))
	}
	// Non-matching single event still calls Line hook but does not mark dirty.
	unknown := &testRun{tree: NewTree(), parser: neutralParser{}, hooks: Hooks{Line: func([]byte) { lines = append(lines, []byte("hook")) }}}
	unknown.line([]byte("noise"))
	if unknown.dirty || len(lines) != 2 {
		t.Fatalf("unknown line dirty=%v lines=%d", unknown.dirty, len(lines))
	}
}

func TestSubbTreeOverflowBranches(t *testing.T) {
	tree := NewTree()
	// Pre-fill the node table to its limit to exercise overflow paths cheaply.
	for i := range maxTestNodes {
		tree.nodes["pre-"+itoaSubbTest(i)] = &TestResult{}
	}
	if got := tree.node("pkg", "new-test"); got != nil || !tree.overflowed {
		t.Fatalf("node over limit = %+v overflowed=%v", got, tree.overflowed)
	}
	if got := tree.ensure("pkg", ""); got != "pkg" {
		t.Fatalf("ensure over limit = %q", got)
	}
	if got := tree.ensure("pkg", "child"); got != "pkg\x00child" {
		t.Fatalf("ensure child over limit = %q", got)
	}
	// Apply/outputEvent/build-fail with an overflowing tree are safe no-ops.
	tree.Apply(Event{Action: "run", Package: "pkg", Test: "new-test"})
	tree.Apply(Event{Action: "build-fail", Package: "pkg"})
	tree.Apply(Event{Action: "build-output", Package: "pkg", Output: "x"})
	tree.Apply(Event{Action: "output", Package: "pkg", Test: "new-test", Output: "x"})
	tree.outputEvent(Event{Package: "pkg"}, "new-test")
	if !tree.Overflowed() {
		t.Fatal("tree must report overflow")
	}
}

func itoaSubbTest(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func TestSubbCloneCoverageWithEmptyFiles(t *testing.T) {
	clone := cloneCoverage(&CoverageReport{Mode: "set"})
	if clone == nil || clone.Files == nil || len(clone.Files) != 0 {
		t.Fatalf("empty files clone = %+v", clone)
	}
	_ = run.RunID("unused")
}
