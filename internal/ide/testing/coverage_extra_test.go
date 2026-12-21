package testing

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

func TestCovTestingTreeFinishPackageAndOutput(t *testing.T) {
	// A failed package marks still-running tests failed (crash/timeout).
	tree := NewTree()
	tree.Apply(Event{Action: "run", Package: "p", Test: "TestOpen"})
	tree.Apply(Event{Action: "run", Package: "p", Test: "TestDone"})
	tree.Apply(Event{Action: "pass", Package: "p", Test: "TestDone"})
	tree.Apply(Event{Action: "fail", Package: "p"})
	results, summary := tree.Snapshot()
	statuses := map[string]string{}
	for _, result := range results {
		if result.Name != "" {
			statuses[result.Name] = result.Status
		}
	}
	if statuses["TestOpen"] != TestFailed || statuses["TestDone"] != TestPassed {
		t.Fatalf("statuses = %v", statuses)
	}
	if summary.Failed != 1 || summary.Passed != 1 {
		t.Fatalf("summary = %+v", summary)
	}

	// A timed-out package marks open tests as timed out.
	timed := NewTree()
	timed.Apply(Event{Action: "run", Package: "p", Test: "TestStuck"})
	timed.Apply(Event{Action: "output", Package: "p", TimedOut: true, Output: "panic"})
	timed.Apply(Event{Action: "fail", Package: "p"})
	all, summary := timed.Snapshot()
	if len(all) != 2 || all[1].Status != TestTimedOut || !all[0].TimedOut || summary.Failed != 1 {
		t.Fatalf("timed out snapshot = %+v %+v", all, summary)
	}

	// A passing package closes open tests as passed.
	passing := NewTree()
	passing.Apply(Event{Action: "run", Package: "p", Test: "TestA"})
	passing.Apply(Event{Action: "pass", Package: "p"})
	all, _ = passing.Snapshot()
	if all[1].Status != TestPassed {
		t.Fatalf("open test after package pass = %+v", all[1])
	}

	// build-output and build-fail mark the package node.
	build := NewTree()
	build.Apply(Event{Action: "build-fail", Package: "broken"})
	build.Apply(Event{Action: "build-output", Package: "broken", Output: "compile error\n", Failure: &TestLocation{File: "main.go", Line: 3}})
	node, ok := build.Node("broken")
	if !ok || !node.BuildFailed || node.Output != "compile error\n" || node.Failure == nil || node.Failure.Line != 3 {
		t.Fatalf("build node = %+v ok=%v", node, ok)
	}

	// Output is truncated at maxTestOutputBytes and marked truncated.
	big := NewTree()
	big.Apply(Event{Action: "output", Package: "p", Output: strings.Repeat("a", maxTestOutputBytes+100)})
	big.Apply(Event{Action: "output", Package: "p", Output: "after"})
	all, _ = big.Snapshot()
	if len(all) != 1 || !all[0].Truncated || len(all[0].Output) != maxTestOutputBytes {
		t.Fatalf("truncated output = len %d truncated %v", len(all[0].Output), all[0].Truncated)
	}

	// Shuffle seed, benchmark samples and failure locations are recorded on output events.
	bench := NewTree()
	for range maxBenchmarkSamples + 5 {
		bench.Apply(Event{Action: "output", Package: "p", Test: "BenchmarkX", Benchmark: "100 10 ns/op"})
	}
	bench.Apply(Event{Action: "output", Package: "p", Test: "TestFlaky", ShuffleSeed: "seed-1", Failure: &TestLocation{File: "x_test.go", Line: 9}})
	all, _ = bench.Snapshot()
	var benchNode, flaky *TestResult
	for index := range all {
		switch all[index].Name {
		case "BenchmarkX":
			benchNode = &all[index]
		case "TestFlaky":
			flaky = &all[index]
		}
	}
	if benchNode == nil || len(benchNode.BenchmarkSamples) != maxBenchmarkSamples {
		t.Fatalf("benchmark samples = %d", len(benchNode.BenchmarkSamples))
	}
	if flaky == nil || flaky.ShuffleSeed != "seed-1" || flaky.Failure == nil || flaky.Failure.Line != 9 {
		t.Fatalf("flaky node = %+v", flaky)
	}
	// cloneResult copies the failure location.
	cloned := cloneResult(*flaky)
	cloned.Failure.Line = 99
	if flaky.Failure.Line == 99 {
		t.Fatal("cloneResult aliased Failure")
	}

	// Repetitions retain a failure even when the last attempt passes.
	repeat := NewTree()
	repeat.Apply(Event{Action: "fail", Package: "p", Test: "TestR", Elapsed: 0.5})
	repeat.Apply(Event{Action: "pass", Package: "p", Test: "TestR", Elapsed: 0.1})
	all, _ = repeat.Snapshot()
	if all[1].Status != TestFailed || all[1].Runs != 2 || all[1].Failures != 1 || all[1].Outcomes != "FP" || all[1].MinMillis != 100 || all[1].MaxMillis != 500 || all[1].TotalMillis != 600 {
		t.Fatalf("repetitions = %+v", all[1])
	}
	// pause is accepted without changing the state.
	repeat.Apply(Event{Action: "pause", Package: "p", Test: "TestR"})
	// Unknown package-less events and non-matching actions are ignored.
	repeat.Apply(Event{Action: "run"})
	repeat.Apply(Event{Action: "mystery", Package: "p", Test: "TestR"})
	// Changes clears the dirty set after each call.
	if changed, _ := repeat.Changes(); len(changed) == 0 {
		t.Fatal("expected changes")
	}
	if changed, _ := repeat.Changes(); len(changed) != 0 {
		t.Fatalf("unexpected changes: %+v", changed)
	}
}

func TestCovTestingManagerOutput(t *testing.T) {
	manager := NewManager()
	if _, err := manager.Output("missing", "node"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing run error = %v", err)
	}
	tree := NewTree()
	tree.Apply(Event{Action: "output", Package: "p", Test: "TestOne", Output: "hello output\n"})
	manager.runs[run.RunID("r1")] = &testRun{tree: tree}
	output, err := manager.Output("r1", "p\x00TestOne")
	if err != nil || output != "hello output\n" {
		t.Fatalf("Output = %q %v", output, err)
	}
	if _, err := manager.Output("r1", "missing-node"); err == nil || !strings.Contains(err.Error(), "test not found") {
		t.Fatalf("missing node error = %v", err)
	}
	// List filters by session.
	if list := manager.List("s1"); len(list) != 0 {
		t.Fatalf("list = %+v", list)
	}
}
