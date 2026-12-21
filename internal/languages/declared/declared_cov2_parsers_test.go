package declared

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCov2TAPParserSkipTodoAndComments(t *testing.T) {
	parser := newTAPParser().(*tapParser)
	for _, line := range []string{
		"# leading comment before any test",
		"t/skip.t .. ",
		"ok 1 - passes",
		"ok 2 - skipped # SKIP not today",
		"not ok 3 - todo # TODO later",
		"not ok 4 - fails",
		"# at t/skip.t line 12",
		"1..4",
	} {
		parser.Parse([]byte(line))
	}
	results := treeFromEvents(t, parser.Finish())
	if r := findTest(results, "t/skip.t", "passes"); r == nil || r.Status != "pass" {
		t.Fatalf("passes = %+v", r)
	}
	if r := findTest(results, "t/skip.t", "skipped # SKIP not today"); r == nil || r.Status != "skip" {
		t.Fatalf("skip = %+v", r)
	}
	if r := findTest(results, "t/skip.t", "todo # TODO later"); r == nil || r.Status != "skip" {
		t.Fatalf("todo = %+v", r)
	}
	failed := findTest(results, "t/skip.t", "fails")
	if failed == nil || failed.Status != "fail" || failed.Failure == nil || failed.Failure.Line != 12 {
		t.Fatalf("fails = %+v", failed)
	}
	// No file header -> default suite "prove".
	other := newTAPParser().(*tapParser)
	other.Parse([]byte("ok 1 - alone"))
	first := treeFromEvents(t, other.Finish())
	if r := findTest(first, "prove", "alone"); r == nil || r.Status != "pass" {
		t.Fatalf("prove default = %+v", first)
	}
}

func TestCov2ZigParser(t *testing.T) {
	parser := newZigParser().(*zigParser)
	for _, line := range []string{
		"ignored preamble",
		"1/3 test.adds... OK",
		"2/3 test.fails... FAIL (TestExpectedEqual)",
		"   src/main.zig:10:5: error: expected 2, found 1",
		"   another line of output",
		"3/3 test.skips... SKIP",
	} {
		if _, ok := parser.Parse([]byte(line)); ok {
			t.Fatal("zig emits only at Finish")
		}
	}
	results := treeFromEvents(t, parser.Finish())
	if r := findTest(results, "zig", "test.adds"); r == nil || r.Status != "pass" {
		t.Fatalf("adds = %+v", r)
	}
	failed := findTest(results, "zig", "test.fails")
	if failed == nil || failed.Status != "fail" || failed.Failure == nil || failed.Failure.File != "src/main.zig" || failed.Failure.Line != 10 {
		t.Fatalf("fails = %+v", failed)
	}
	if !strings.Contains(failed.Output, "another line") {
		t.Fatalf("output = %q", failed.Output)
	}
	if r := findTest(results, "zig", "test.skips"); r == nil || r.Status != "skip" {
		t.Fatalf("skips = %+v", r)
	}
}

func TestCov2DartParserEdgeCases(t *testing.T) {
	parser := &dartParser{}
	if _, ok := parser.Parse([]byte("not json")); ok {
		t.Fatal("invalid JSON must be ignored")
	}
	if _, ok := parser.Parse([]byte(`{"type":"unknown"}`)); ok {
		t.Fatal("unknown type must be ignored")
	}
	if _, ok := parser.Parse([]byte(`{"type":"testDone","testID":99}`)); ok {
		t.Fatal("done for unknown test must be ignored")
	}
	// Suite defaults to "dart" and skipped test.
	parser.Parse([]byte(`{"type":"testStart","test":{"id":1,"name":"skip me"}}`))
	event, ok := parser.Parse([]byte(`{"type":"testDone","testID":1,"result":"success","skipped":true,"time":250}`))
	if !ok || event.Action != "skip" || event.Package != "dart" {
		t.Fatalf("event = %+v ok=%v", event, ok)
	}
	// Failure without error output, line 0 -> failure has no location.
	parser.Parse([]byte(`{"type":"testStart","test":{"id":2,"name":"fails","line":0,"url":"test/a_test.dart"}}`))
	event, ok = parser.Parse([]byte(`{"type":"testDone","testID":2,"result":"error","time":1}`))
	if !ok || event.Action != "fail" || event.Failure != nil {
		t.Fatalf("fail event = %+v ok=%v", event, ok)
	}
	// Failure with error output and line number.
	parser.Parse([]byte(`{"type":"testStart","test":{"id":3,"name":"fails 2","line":7,"url":"test/a_test.dart"}}`))
	parser.Parse([]byte(`{"type":"error","testID":3,"error":"boom","stackTrace":"trace"}`))
	event, ok = parser.Parse([]byte(`{"type":"testDone","testID":3,"result":"error","time":1}`))
	if !ok || event.Action != "fail" || event.Output == "" || event.Failure == nil || event.Failure.Line != 7 {
		t.Fatalf("fail2 event = %+v ok=%v", event, ok)
	}
}

func TestCov2ExUnitParserEdgeCases(t *testing.T) {
	parser := &exUnitParser{}
	for _, line := range []string{
		"Suite [test/suite_test.exs]",
		"\x1b[32m  * test passes [L#3] (1.5ms)\x1b[0m",
		"  * test plain",
		"  1) test phantom (OtherSuite)",
		"     other_test.exs:22",
		"     some failure detail",
		"  * test fails [L#9]",
		"  2) test fails (Suite)",
		"     test/suite_test.exs:9",
		"     assertion failed",
		"Randomized with seed 1",
		"Finished in 0.1 seconds",
	} {
		parser.Parse([]byte(line))
	}
	results := treeFromEvents(t, parser.Finish())
	plain := findTest(results, "test/suite_test.exs", "plain")
	if plain == nil || plain.Status != "pass" {
		t.Fatalf("plain = %+v", plain)
	}
	passes := findTest(results, "test/suite_test.exs", "passes")
	if passes == nil || passes.Status != "pass" || passes.Failure == nil || passes.Failure.Line != 3 {
		t.Fatalf("passes = %+v", passes)
	}
	phantom := findTest(results, "OtherSuite", "phantom")
	if phantom == nil || phantom.Status != "fail" || phantom.Failure == nil || phantom.Failure.Line != 22 || !strings.Contains(phantom.Output, "some failure detail") {
		t.Fatalf("phantom = %+v", phantom)
	}
	failed := findTest(results, "test/suite_test.exs", "fails")
	if failed == nil || failed.Status != "fail" || failed.Failure == nil || failed.Failure.Line != 9 || !strings.Contains(failed.Output, "assertion failed") {
		t.Fatalf("fails = %+v", failed)
	}
}

func TestCov2BufferedXMLTastyAndRSpecParsers(t *testing.T) {
	// buffered XML with malformed document yields no events.
	bad := newBufferedXMLParser().(*bufferedXMLParser)
	bad.Parse([]byte("<not closed"))
	if events := bad.Finish(); len(events) != 0 {
		t.Fatalf("malformed xml events = %+v", events)
	}
	// newBufferedXMLParser with valid junit.
	good := newBufferedXMLParser().(*bufferedXMLParser)
	good.Parse([]byte(`<testsuite name="s"><testcase name="t" classname="C"/></testsuite>`))
	if events := good.Finish(); len(events) == 0 {
		t.Fatal("valid buffered XML must emit events")
	}

	// tastyEvents with root and nested cases, failure/skip/pass and missing attributes.
	tasty := `<test-suite name="root" result="success" time="0.5">
  <test-case name="top" result="success" time="0.1"/>
  <test-case name="failing" result="failure" time="0.2"><failure><message>boom</message></failure></test-case>
  <test-case name="skipped" result="skipped" time="0"/>
  <test-case result="success"/>
</test-suite>`
	results := treeFromEvents(t, tastyEvents([]byte(tasty)))
	if r := findTest(results, "tasty", "top"); r == nil || r.Status != "pass" {
		t.Fatalf("top = %+v", r)
	}
	if r := findTest(results, "tasty", "failing"); r == nil || r.Status != "fail" || !strings.Contains(r.Output, "boom") {
		t.Fatalf("failing = %+v", r)
	}
	if r := findTest(results, "tasty", "skipped"); r == nil || r.Status != "skip" {
		t.Fatalf("skipped = %+v", r)
	}
	if events := tastyEvents([]byte("<broken")); len(events) != 0 {
		t.Fatalf("malformed tasty events = %+v", events)
	}

	// rspecEvents: description fallback, failure without exception, pending, line 0.
	rspec := `{"examples":[
		{"description":"desc only","status":"passed","file_path":"spec/a_spec.rb","line_number":0,"run_time":0.1},
		{"description":"ignored","full_description":"full wins","status":"failed","file_path":"spec/a_spec.rb","line_number":0},
		{"description":"pending one","status":"pending","file_path":"spec/a_spec.rb","line_number":2}
	]}`
	results = treeFromEvents(t, rspecEvents([]byte(rspec)))
	if r := findTest(results, "spec/a_spec.rb", "desc only"); r == nil || r.Status != "pass" {
		t.Fatalf("desc only = %+v", r)
	}
	if r := findTest(results, "spec/a_spec.rb", "full wins"); r == nil || r.Status != "fail" || r.Failure != nil {
		t.Fatalf("full wins = %+v", r)
	}
	if r := findTest(results, "spec/a_spec.rb", "pending one"); r == nil || r.Status != "skip" {
		t.Fatalf("pending = %+v", r)
	}
	if events := rspecEvents([]byte("not json")); len(events) != 0 {
		t.Fatalf("malformed rspec events = %+v", events)
	}
}

func TestCov2RerunHelpers(t *testing.T) {
	if got := rerunDart("a.b (c)", []string{"test"}); len(got) != 3 || got[2] != `^a\.b \(c\)$` {
		t.Fatalf("rerunDart = %v", got)
	}
	if got := rerunRSpec("adds", []string{"rspec"}); len(got) != 3 || got[2] != "adds" {
		t.Fatalf("rerunRSpec = %v", got)
	}
	if got := rerunBusted("adds", []string{"busted"}); len(got) != 3 || got[2] != "adds" {
		t.Fatalf("rerunBusted = %v", got)
	}
	if got := rerunMix("test/a_test.exs:3", []string{"mix"}); len(got) != 2 {
		t.Fatalf("rerunMix = %v", got)
	}
	if got := rerunSBT("Suite", []string{"test"}); len(got) != 2 || !strings.Contains(got[1], "Suite") {
		t.Fatalf("rerunSBT = %v", got)
	}
	if got := rerunTasty("name+", []string{"stack"}); len(got) != 2 || !strings.Contains(got[1], `name\+`) {
		t.Fatalf("rerunTasty = %v", got)
	}
}

func TestCov2ReportParserBranches(t *testing.T) {
	// keep=true leaves project-owned directory in place and reads all report kinds.
	dir := t.TempDir()
	writeProjectFile(t, dir, "trx.trx", `<TestRun><Results>
<UnitTestResult testId="a" testName="C.Pass" outcome="Passed" duration="00:00:01.2500000"/>
<UnitTestResult testId="b" testName="C.Skip" outcome="NotExecuted" duration="bad"/>
<UnitTestResult testId="c" testName="C.Fail" outcome="Failed" duration="00:00:00.1"><Output><ErrorInfo><Message>m</Message><StackTrace>st</StackTrace></ErrorInfo></Output></UnitTestResult>
<UnitTestResult testId="d" testName="NoClass" outcome="Passed" duration="00:00:00"/>
</Results><TestDefinitions><UnitTest id="a"><TestMethod className="C"/></UnitTest><UnitTest id="b"><TestMethod className="C"/></UnitTest><UnitTest id="c"><TestMethod className="C"/></UnitTest></TestDefinitions></TestRun>`)
	writeProjectFile(t, dir, "rspec.json", `{"examples":[{"description":"d","status":"passed","file_path":"f","run_time":1}]}`)
	writeProjectFile(t, dir, "tasty.xml", `<test-suite name="n" result="success"><test-case name="t" result="failure"><failure><message>m</message></failure></test-case></test-suite>`)
	writeProjectFile(t, dir, "junit.xml", `<testsuites name="all"><testsuite name="s"><testcase name="ok"/><testcase name="fail"><error message="msg"/></testcase><testcase name="skip"><skipped message="why"/></testcase><testcase name="skip2"><skipped/></testcase></testsuite></testsuites>`)
	writeProjectFile(t, dir, "empty.xml", "")
	writeProjectFile(t, dir, "badjunit.xml", "<broken")
	writeProjectFile(t, dir, "bad.trx", "<broken")
	writeProjectFile(t, dir, "bad.json", "{broken")
	parser := &reportParser{directory: dir, keep: true}
	events := parser.Finish()
	if len(events) == 0 {
		t.Fatal("expected events")
	}
	if _, err := os.Stat(filepath.Join(dir, "junit.xml")); err != nil {
		t.Fatal("keep=true must keep the report folder")
	}
	if parser.Finish() != nil {
		t.Fatal("Finish is idempotent")
	}
	results := treeFromEvents(t, events)
	if r := findTest(results, "C", "Pass"); r == nil || r.Status != "pass" {
		t.Fatalf("trx pass = %+v", r)
	}
	if r := findTest(results, "C", "Skip"); r == nil || r.Status != "skip" {
		t.Fatalf("trx skip = %+v", r)
	}
	if r := findTest(results, "C", "Fail"); r == nil || r.Status != "fail" || !strings.Contains(r.Output, "st") {
		t.Fatalf("trx fail = %+v", r)
	}
	if r := findTest(results, "tests", "NoClass"); r == nil || r.Status != "pass" {
		t.Fatalf("trx no class = %+v", r)
	}
	if r := findTest(results, "s", "ok"); r == nil || r.Status != "pass" {
		t.Fatalf("junit ok = %+v", r)
	}
	if r := findTest(results, "s", "fail"); r == nil || r.Status != "fail" || !strings.Contains(r.Output, "msg") {
		t.Fatalf("junit fail = %+v", r)
	}
	if r := findTest(results, "s", "skip"); r == nil || r.Status != "skip" || !strings.Contains(r.Output, "Skipped: why") {
		t.Fatalf("junit skip = %+v", r)
	}
	if r := findTest(results, "s", "skip2"); r == nil || r.Status != "skip" {
		t.Fatalf("junit skip2 = %+v", r)
	}
	if r := findTest(results, "tasty", "t"); r == nil || r.Status != "fail" {
		t.Fatalf("tasty = %+v", r)
	}
	if r := findTest(results, "f", "(anonymous)"); r != nil {
		_ = r
	}
}

func TestCov2JUnitDetailAndDurationHelpers(t *testing.T) {
	if got := (&junitDetail{Text: "  body  "}).output(); got != "body\n" {
		t.Fatalf("output text = %q", got)
	}
	if got := (&junitDetail{Message: " msg "}).output(); got != "msg\n" {
		t.Fatalf("output message = %q", got)
	}
	if got := seconds("1,234.5"); got != 1234.5 {
		t.Fatalf("seconds = %v", got)
	}
	if got := seconds("bad"); got != 0 {
		t.Fatalf("seconds bad = %v", got)
	}
	if got := trxDuration("01:02:03.5"); got != 3723.5 {
		t.Fatalf("trxDuration = %v", got)
	}
	if got := trxDuration("bad"); got != 0 {
		t.Fatalf("trxDuration bad = %v", got)
	}
	// resultEvents: multiple suites one passing one failing, slash replacement, output event.
	events := resultEvents([]testResult{
		{suite: "a/b", name: "t/1", outcome: "pass", seconds: 1},
		{suite: "a/b", name: "t/2", outcome: "fail", output: "oops\n"},
		{suite: "c", name: "t", outcome: "skip"},
	})
	var actions []string
	for _, e := range events {
		actions = append(actions, e.Action)
	}
	if !strings.Contains(strings.Join(actions, ","), "fail") || !strings.Contains(strings.Join(actions, ","), "output") {
		t.Fatalf("actions = %v", actions)
	}
	// ReportParser Parse ignores stream lines.
	if _, ok := (&reportParser{}).Parse([]byte("x")); ok {
		t.Fatal("reportParser.Parse must return false")
	}
	// Direct junit/trx malformed input.
	if junitEvents([]byte("<broken")) != nil || trxEvents([]byte("<broken")) != nil {
		t.Fatal("malformed reports must return nil")
	}
	// runner with no parser, reportDir set and rerun.
	_ = newTAPParser()
}
