package flowintel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/graph"
)

func TestExtraDiscoverErrorsAndProblemPaths(t *testing.T) {
	if _, err := Discover(filepath.Join(t.TempDir(), "missing")); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Fatalf("missing root err = %v", err)
	}
	file := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Discover(file); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Fatalf("file root err = %v", err)
	}

	root := t.TempDir()
	// Invalid flows.json -> problem
	writeFlowFile(t, root, ConfigFile, `{bad json`)
	// Malformed XML that looks like a flow
	writeFlowFile(t, root, "flows/bad.xml", `<flow id="x"><bad`)
	// XML with "subflow" word but no flow/subflow element (only in attribute/text)
	writeFlowFile(t, root, "flows/noflow.xml", `<root><item name="subflow"/></root>`)
	// XML that's just noise (looksLikeFlowXML false)
	writeFlowFile(t, root, "flows/plugin.xml", `<plugin><extension point="x"/></plugin>`)
	// Java with invalid parse? readJavaFile rarely errors besides read; test valid rich java
	writeFlowFile(t, root, "src/com/acme/Rich.java", `package com.acme;
import javax.jws.WebService;
import java.sql.Connection;
import javax.jms.Message;
// line comment with class Fake {
/* block comment
   spanning lines */
@WebService
public class Rich {
    private String field = "text with { braces } and \" quotes";
    public Rich() { }
    @Flow
    public void run(String arg) {
        char c = 'x';
        String s = "not a call()";
        helper(arg);
        this.doWork();
        Other.callSomething();
        new Maker().make();
        if (arg != null) { }
        Object x = new Object() { public void inner() { helper(arg); } };
    }
    public void helper(String a) {
        run(a);
    }
    public void doWork() {
    }
}
`)
	// Large java file > maxFlowFileLen is skipped
	writeFlowFile(t, root, "src/com/acme/Big.java", strings.Repeat(" ", maxFlowFileLen+10)+"class Big {}")
	// Ignored dir
	writeFlowFile(t, root, "node_modules/x/Ignored.java", "class Ignored {}")

	discovery, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(discovery.Problems) == 0 {
		t.Fatalf("expected problems, got %v", discovery.Problems)
	}
	foundFlowsJSON := false
	for _, p := range discovery.Problems {
		if strings.Contains(p, "flows.json") {
			foundFlowsJSON = true
		}
	}
	if !foundFlowsJSON {
		t.Fatalf("expected flows.json problem: %v", discovery.Problems)
	}
	// external types detected (soap, database, async) from Rich.java
	counts := discovery.Counts
	if counts[graph.KindExternal] == 0 {
		t.Fatalf("expected external nodes: %v", counts)
	}
	if counts[graph.KindFlow] == 0 {
		t.Fatalf("expected flow annotations: %v", counts)
	}
}

func TestExtraDeclaredFlowResolutionBranches(t *testing.T) {
	root := t.TempDir()
	writeFlowFile(t, root, "src/A.java", `package p;
public class A {
    public void byName() {}
    public void viaDot() {}
    public void viaHash() {}
    public void viaCallClass() {}
}
`)
	writeFlowFile(t, root, ConfigFile, `{"version":1,"flows":[
		{"id":"main","kind":"flow","name":"Main","method":"p.A#byHash","subflows":["sub1"],"flowsTo":["next"],
		 "calls":[
			{"method":"p.A.byName"},
			{"method":"byName","name":"detail-name"},
			{"method":"","class":"p.A","name":"viaCallClass"},
			{"method":"missing","name":"nope"},
			{"method":"p.A#nope"}
		 ],
		 "external":[{"kind":"soap","name":"Ext","detail":"d"}]},
		{"id":"sub1","kind":"subflow","method":"viaDot"},
		{"id":"badRef","method":"missingRef"},
		{"id":"bareMissing","calls":[{"method":"ghost"}]}
	]}`)
	discovery, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	problems := strings.Join(discovery.Problems, "\n")
	if !strings.Contains(problems, "method missingRef not found") || !strings.Contains(problems, `call "ghost" not found`) || !strings.Contains(problems, `call "missing" not found`) {
		t.Fatalf("problems = %s", problems)
	}
	index := NewIndex(discovery)
	if node, err := index.Resolve("sub1"); err != nil || node.Kind != graph.KindSubflow {
		t.Fatalf("sub1 = %+v err=%v", node, err)
	}
	if node, err := index.Resolve("p.A.byName"); err != nil || node.Kind != graph.KindMethod {
		t.Fatalf("method by name = %+v err=%v", node, err)
	}
}

func TestExtraXMLAndMethodResolution(t *testing.T) {
	byName := map[string][]string{"foo": {"method:p.A.foo"}, "bar": {"method:p.A.bar"}}
	if resolveXMLMethod("  ", byName) != "" {
		t.Fatal("empty reference should not resolve")
	}
	if got := resolveXMLMethod("p.A#bar", byName); got != "" {
		t.Fatalf("a # separator should not resolve, got %q", got)
	}
	if resolveXMLMethod("p.A.bar", byName) != "method:p.A.bar" {
		t.Fatal("qualified method should resolve by suffix")
	}
	if resolveXMLMethod("foo", byName) != "method:p.A.foo" {
		t.Fatal("bare name should resolve")
	}
	if resolveXMLMethod("missing", byName) != "" {
		t.Fatal("missing should not resolve")
	}
	if firstAttr(map[string]string{"id": "  ", "name": " n "}, "id", "name") != "n" {
		t.Fatal("firstAttr should skip blank")
	}
	if firstAttr(map[string]string{}, "id") != "" {
		t.Fatal("firstAttr empty")
	}
	builder := graph.NewBuilder()
	discovery := &Discovery{}
	xml := `<root>
  <flow id="parent" method="p.A.foo">
    <subflow id="child" flow="other" method="p.A.bar">
      <flow name="grandchild" ref="parent"/>
    </subflow>
  </flow>
  <flow ref="refOnly"/>
</root>`
	applyFlowXML(builder, "f.xml", []byte(xml), byName, discovery)
	if len(discovery.Problems) != 0 {
		t.Fatalf("unexpected problems: %v", discovery.Problems)
	}
	result := builder.Graph()
	found := map[string]bool{}
	for _, n := range result.Nodes {
		found[n.ID] = true
	}
	for _, id := range []string{"flow:parent", "flow:child", "flow:grandchild", "flow:refOnly", "flow:other"} {
		if !found[id] {
			t.Fatalf("missing node %s in %+v", id, found)
		}
	}
	// XML with flow element only at top-level root gets no id from stack len>=2, producing no flow problem
	b2 := graph.NewBuilder()
	d2 := &Discovery{}
	applyFlowXML(b2, "top.xml", []byte(`<flow id="solo"/>`), byName, d2)
	if len(d2.Problems) != 1 || !strings.Contains(d2.Problems[0], "no flow/subflow element found") {
		t.Fatalf("top-level problem = %v", d2.Problems)
	}
	// looksLikeFlowXML checks
	if !looksLikeFlowXML([]byte(`<x><Flow id="1"/>`)) || !looksLikeFlowXML([]byte(`<subFlow/>`)) || looksLikeFlowXML([]byte(`<x/>`)) {
		t.Fatal("looksLikeFlowXML mismatch")
	}
	if !flowRelevantFile("A.java") || !flowRelevantFile("b.XML") || !flowRelevantFile(".adomnia/flows.json") || flowRelevantFile("a.txt") {
		t.Fatal("flowRelevantFile mismatch")
	}
	// flowKindOfAnnotation
	if flowKindOfAnnotation("SubFlow") != graph.KindSubflow || flowKindOfAnnotation("Flow") != graph.KindFlow || flowKindOfAnnotation("Service") != "" {
		t.Fatal("flowKindOfAnnotation mismatch")
	}
	// helpers
	if simpleName("a.b.C") != "C" || simpleName("C") != "C" {
		t.Fatal("simpleName mismatch")
	}
	if packageOf("a.b.C") != "a.b" || packageOf("C") != "" {
		t.Fatal("packageOf mismatch")
	}
	if relativeTo("C:/root", "C:/elsewhere/x") == "" {
		t.Fatal("relativeTo error fallback should return path")
	}
	if got := dedupeStrings([]string{"b", "", "a", "b"}); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("dedupeStrings = %v", got)
	}
	if got := filterZeroNodes([]graph.Node{{ID: "a", Kind: "k"}, {ID: "", Kind: "k"}, {ID: "b", Kind: ""}}); len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("filterZeroNodes = %v", got)
	}

	extraXMLAndMethodResolutionPart2(t)
}

// extraXMLAndMethodResolutionPart2 continues TestExtraXMLAndMethodResolution with the same fixtures.
func extraXMLAndMethodResolutionPart2(t *testing.T) {
	t.Helper()
	// resolveJavaCall receiver branches
	methods := map[string]javaMethod{
		"method:p.A.target": {ID: "method:p.A.target"},
		"method:p.B.other":  {ID: "method:p.B.other"},
	}
	typesBySimple := map[string][]javaType{
		"B": {{FQN: "p.B"}},
		"C": {{FQN: "p.C1"}, {FQN: "p.C2"}},
	}
	byMethodName := map[string][]string{
		"target": {"method:p.A.target"},
		"other":  {"method:p.B.other"},
	}
	caller := javaMethod{ID: "method:p.A.caller", Class: "p.A"}
	callerX := javaMethod{ID: "method:p.X.caller", Class: "p.X"}
	if target, conf := resolveJavaCall(callerX, javaCall{Receiver: "B", Name: "other"}, methods, typesBySimple, byMethodName); target != "method:p.B.other" || conf != graph.ConfidenceDerived {
		t.Fatalf("receiver call = %q %q", target, conf)
	}
	if target, conf := resolveJavaCall(callerX, javaCall{Receiver: "C", Name: "unknown"}, methods, typesBySimple, byMethodName); target != "" || conf != "" {
		t.Fatalf("ambiguous receiver unknown = %q %q", target, conf)
	}
	if target, conf := resolveJavaCall(callerX, javaCall{Receiver: "this", Name: "target"}, methods, typesBySimple, byMethodName); target != "method:p.A.target" || conf != graph.ConfidenceInferred {
		t.Fatalf("this call = %q %q", target, conf)
	}
	if target, conf := resolveJavaCall(caller, javaCall{Name: "target"}, methods, typesBySimple, byMethodName); target != "method:p.A.target" || conf != graph.ConfidenceDerived {
		t.Fatalf("same class call = %q %q", target, conf)
	}
	if target, conf := resolveJavaCall(callerX, javaCall{Receiver: "B", Name: "target"}, methods, typesBySimple, byMethodName); target != "method:p.A.target" || conf != graph.ConfidenceInferred {
		// p.B has no target method, falls back to by-name
		t.Fatalf("fallback call = %q %q", target, conf)
	}
}

func TestExtraJavaParsingAndStripJava(t *testing.T) {
	// stripJava direct edge cases: unclosed comments/strings/chars, escapes, CR-less newlines.
	cases := []string{
		`// comment` + "\n" + `class A {}`,
		`/* block * / still */ class B {}`,
		`/* unterminated`,
		`String s = "a\"b\nc"; class C {}`,
		`String s = "unterminated`,
		`char c = '\''; class D {}`,
		`char c = '\n'; class E {}`,
		`char c = 'unterminated`,
		`char c = '\\'; class F {}`,
		`/`,
		`/*/`,
		`"abc\`,
		`'x\`,
	}
	for _, src := range cases {
		got := stripJava(src)
		if len(got) != len(src) {
			t.Fatalf("stripJava changed length for %q: %q", src, got)
		}
		// newlines preserved
		if strings.Count(got, "\n") != strings.Count(src, "\n") {
			t.Fatalf("stripJava changed newlines for %q: %q", src, got)
		}
	}
	// matchingBrace no match and nested
	if matchingBrace("no braces", 0) != 0 {
		// start at 0 char 'n', depth 0, never returns until -1? Actually no '{' so depth stays 0, returns -1.
		if matchingBrace("no braces", 0) != -1 {
			t.Fatal("matchingBrace without brace should return -1")
		}
	}
	if matchingBrace("{}", 0) != 1 || matchingBrace("{a{b}c}", 0) != 6 {
		t.Fatal("matchingBrace nested mismatch")
	}
	// lineAt boundary
	starts := []int{0, 5, 10}
	if lineAt(starts, 0) != 1 || lineAt(starts, 5) != 2 || lineAt(starts, 20) != 3 {
		t.Fatal("lineAt mismatch")
	}
	// readJavaFile missing
	if _, err := readJavaFile(filepath.Join(t.TempDir(), "missing.java"), "missing.java"); err == nil {
		t.Fatal("expected read error")
	}
	// file with no type declaration returns empty
	noType := filepath.Join(t.TempDir(), "NoType.java")
	if err := os.WriteFile(noType, []byte("// just a comment\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	parsed, err := readJavaFile(noType, "NoType.java")
	if err != nil || len(parsed.Types) != 0 || len(parsed.Methods) != 0 {
		t.Fatalf("no type file = %+v err=%v", parsed, err)
	}
	// rich Java with comments/strings/annotations/imports and methods outside tracked location
	rich := filepath.Join(t.TempDir(), "Rich.java")
	src := `package p;
import static java.util.List.of;
import javax.ws.rs.Path;
// a comment with /* nested-looking */
@Path("/x")
public class Rich {
    // string with fake method call: fakeCall();
    public String run(String s) {
        /* realCall(); */
        String t = "fakeCall()";
        char q = '(';
        int n = 0;
        return t;
    }
    public void second() {
        run("x");
    }
    public interface Inner { void doIt(); }
}
`
	if err := os.WriteFile(rich, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	parsed, err = readJavaFile(rich, "p/Rich.java")
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Types) < 2 || len(parsed.Methods) < 2 {
		t.Fatalf("rich parse = %+v", parsed)
	}
	if len(parsed.Imports) != 2 {
		t.Fatalf("imports = %v", parsed.Imports)
	}
	foundREST := false
	for _, m := range parsed.Methods {
		for _, ext := range m.Externals {
			if ext.Kind == "rest" {
				foundREST = true
			}
		}
		for _, call := range m.Calls {
			if call.Name == "fakeCall" {
				t.Fatalf("fake call from comment/string leaked: %+v", call)
			}
		}
	}
	if !foundREST {
		t.Fatalf("expected rest external on annotated class methods: %+v", parsed.Methods)
	}
	// externalsFor dedupe and all external kinds
	exts := externalsFor("f", []string{"java.sql", "javax.jms"}, nil)
	if len(exts) != 2 {
		t.Fatalf("externalsFor db/async = %+v", exts)
	}
	exts = externalsFor("f", []string{"a", "b", "javax.jws", "java.sql", "javax.jms"}, nil)
	if len(exts) != 3 {
		t.Fatalf("externalsFor combined = %+v", exts)
	}
	// annotationsBefore at offset 0
	if len(annotationsBefore("", 0, nil)) != 0 {
		t.Fatal("annotationsBefore empty")
	}
}

func TestExtraQueriesOverviewAndSearchFlows(t *testing.T) {
	discovery := &Discovery{
		Root: "/r", Fingerprint: "fp", Adapters: []string{"declared"},
		Counts: map[string]int{"flow": 2}, Problems: []string{"p1"},
		Graph: graph.Graph{Nodes: []graph.Node{
			{ID: "flow:b", Kind: graph.KindFlow, Label: "Zeta", Attrs: map[string]string{"bundle": "b2", "method": "method:m1"}},
			{ID: "method:m1", Kind: graph.KindMethod, Label: "M1", Attrs: map[string]string{"bundle": "b2"}},
			{ID: "flow:a", Kind: graph.KindFlow, Label: "Alpha", File: "a.java", Line: 1, Attrs: map[string]string{"bundle": "b1", "method": "method:m2"}},
			{ID: "flow:c", Kind: graph.KindSubflow, Label: "Beta", Attrs: map[string]string{"bundle": "b1"}},
			{ID: "method:m2", Kind: graph.KindMethod, Label: "Alpha", File: "a.java", Line: 2},
			{ID: "bundle:b", Kind: graph.KindBundle, Label: "b2"},
			{ID: "bundle:a", Kind: graph.KindBundle, Label: "b1"},
			{ID: "type:t", Kind: graph.KindType, Label: "AlphaType", File: "T.java", Line: 1},
			{ID: "external:e", Kind: graph.KindExternal, Label: "Ext"},
			{ID: "service:s", Kind: graph.KindService, Label: "Svc"},
		}, Edges: []graph.Edge{
			{From: "flow:a", To: "method:m2", Kind: graph.EdgeInvokes, Confidence: graph.ConfidenceDeclared, Detail: "declared"},
			{From: "flow:b", To: "method:m1", Kind: graph.EdgeInvokes, Confidence: graph.ConfidenceInferred},
			{From: "method:m1", To: "external:e", Kind: graph.EdgeCallsExt},
			{From: "bundle:a", To: "flow:a", Kind: graph.EdgeContains, Confidence: graph.ConfidenceObserved},
		}},
	}
	index := NewIndex(discovery)
	if n, ok := index.Node("flow:a"); !ok || n.Label != "Alpha" {
		t.Fatalf("Node = %+v %v", n, ok)
	}
	if _, ok := index.Node("missing"); ok {
		t.Fatal("missing node should be false")
	}
	// Overview ordering: bundle then label
	ov := index.Overview()
	if len(ov.Flows) != 3 || len(ov.Bundles) != 2 || len(ov.Problems) != 1 || ov.Nodes != len(discovery.Graph.Nodes) {
		t.Fatalf("overview = %+v", ov)
	}
	if ov.Flows[0].ID != "flow:a" || ov.Flows[1].ID != "flow:c" || ov.Flows[2].ID != "flow:b" {
		t.Fatalf("flows order = %+v", ov.Flows)
	}
	if ov.Bundles[0] != "b1" || ov.Bundles[1] != "b2" {
		t.Fatalf("bundles = %v", ov.Bundles)
	}
	// SearchFlows filters/default limits
	if got := index.SearchFlows("", "", 0); len(got) != 3 {
		t.Fatalf("all flows = %+v", got)
	}
	if got := index.SearchFlows("beta", "", 10); len(got) != 1 || got[0].ID != "flow:c" {
		t.Fatalf("query label = %+v", got)
	}
	if got := index.SearchFlows("flow:b", "", 10); len(got) != 1 || got[0].ID != "flow:b" {
		t.Fatalf("query id = %+v", got)
	}
	if got := index.SearchFlows("b1", "", 10); len(got) != 2 {
		t.Fatalf("query bundle = %+v", got)
	}
	if got := index.SearchFlows("", "b2", 10); len(got) != 1 || got[0].ID != "flow:b" {
		t.Fatalf("bundle filter = %+v", got)
	}
	if got := index.SearchFlows("", "", 1); len(got) != 1 {
		t.Fatalf("limit = %+v", got)
	}

	// Search edge cases
	if index.Search("", 5) != nil || index.Search("a", 0) != nil {
		t.Fatal("empty query/limit should be nil")
	}
	hits := index.Search("alpha", 5)
	if len(hits) == 0 || hits[0].ID != "flow:a" {
		t.Fatalf("Search rank order = %+v", hits)
	}
	// Resolve: exact id, prefix, flow label equality, method label prefer flow, method id prefer flow
	if n, err := index.Resolve("  flow:a  "); err != nil || n.ID != "flow:a" {
		t.Fatalf("resolve exact = %+v err=%v", n, err)
	}
	if n, err := index.Resolve("a"); err != nil || n.ID != "flow:a" {
		t.Fatalf("resolve prefix = %+v err=%v", n, err)
	}
	if n, err := index.Resolve("M1"); err != nil || n.ID != "flow:b" {
		t.Fatalf("resolve method label prefers flow = %+v err=%v", n, err)
	}
	if n, err := index.Resolve("AlphaType"); err != nil || n.ID != "type:t" {
		t.Fatalf("resolve non-method label = %+v err=%v", n, err)
	}
	if n, err := index.Resolve("m2"); err != nil || n.ID != "flow:a" {
		t.Fatalf("resolve method prefers flow = %+v err=%v", n, err)
	}
	if n, err := index.Resolve("t"); err != nil || n.ID != "type:t" {
		t.Fatalf("resolve fuzzy type = %+v err=%v", n, err)
	}

	extraQueriesOverviewAndSearchFlowsPart2(t, index, discovery)
}

// extraQueriesOverviewAndSearchFlowsPart2 continues TestExtraQueriesOverviewAndSearchFlows with the same fixtures.
func extraQueriesOverviewAndSearchFlowsPart2(t *testing.T, index *Index, discovery *Discovery) {
	t.Helper()
	if _, err := index.Resolve("no-such-thing"); err == nil {
		t.Fatal("expected resolve error")
	}
	// Explain isolated node (no edges) + missing source file
	exp, err := index.Explain("type:t")
	if err != nil {
		t.Fatal(err)
	}
	if exp.Source != nil || len(exp.Notes) == 0 {
		t.Fatalf("isolated explain = %+v", exp)
	}
	// source snippet existing file
	root := t.TempDir()
	writeFlowFile(t, root, "a.java", "line1\nline2\nline3\nline4\nline5\nline6\nline7\nline8\nline9\n")
	discovery.Root = root
	index = NewIndex(discovery)
	exp, err = index.Explain("flow:a")
	if err != nil || exp.Source == nil || len(exp.Source.Lines) != 6 {
		t.Fatalf("snippet = %+v err=%v", exp, err)
	}
	// sourceSnippet near EOF clamped
	if snip := sourceSnippet(root, "a.java", 9); snip == nil || len(snip.Lines) != 4 {
		t.Fatalf("eof snippet = %+v", snip)
	}
	if sourceSnippet(root, "missing.java", 1) != nil {
		t.Fatal("missing source should return nil")
	}
	// whyEdge defaults
	why := whyEdge(graph.Edge{Kind: "k"}, graph.Node{Label: "other"}, graph.Node{Label: "node"})
	if !strings.Contains(why, "no extra detail") || !strings.Contains(why, graph.ConfidenceDerived) {
		t.Fatalf("whyEdge defaults = %q", why)
	}
}

func TestExtraTraceImpactPathsConfidence(t *testing.T) {
	// weakerConfidence all ranks
	if weakerConfidence(graph.ConfidenceObserved, "") != graph.ConfidenceDerived {
		t.Fatal("empty candidate should rank derived")
	}
	if weakerConfidence(graph.ConfidenceObserved, graph.ConfidenceInferred) != graph.ConfidenceInferred {
		t.Fatal("inferred should weaken")
	}
	if weakerConfidence(graph.ConfidenceDerived, graph.ConfidenceDeclared) != graph.ConfidenceDerived {
		t.Fatal("declared should not weaken derived")
	}
	if got := weakerConfidence("unknown", graph.ConfidenceObserved); got != "unknown" {
		t.Fatalf("unknown current = %q", got)
	}

	discovery := &Discovery{
		Root: "/nonexistent",
		Graph: graph.Graph{
			Nodes: []graph.Node{
				{ID: "a", Kind: graph.KindFlow, Label: "A", Attrs: map[string]string{"method": "other"}},
				{ID: "m", Kind: graph.KindMethod, Label: "M"},
				{ID: "b", Kind: graph.KindMethod, Label: "B"},
				{ID: "c", Kind: graph.KindBundle, Label: "Bnd"},
				{ID: "s", Kind: graph.KindService, Label: "Svc"},
				{ID: "e", Kind: graph.KindExternal, Label: "Ext"},
				{ID: "d", Kind: graph.KindSubflow, Label: "D"},
			},
			Edges: []graph.Edge{
				{From: "a", To: "m", Kind: graph.EdgeInvokes, Confidence: graph.ConfidenceDeclared},
				{From: "b", To: "m", Kind: graph.EdgeCalls, Confidence: graph.ConfidenceInferred},
				{From: "c", To: "b", Kind: graph.EdgeContains, Confidence: graph.ConfidenceDerived},
				{From: "s", To: "c", Kind: graph.EdgeProvides, Confidence: graph.ConfidenceObserved},
				{From: "e", To: "s", Kind: graph.EdgeCallsExt, Confidence: graph.ConfidenceDeclared},
				{From: "d", To: "e", Kind: graph.EdgeCalls, Confidence: graph.ConfidenceInferred},
				{From: "a", To: "d", Kind: graph.EdgeFlowsTo, Confidence: graph.ConfidenceDeclared},
				{From: "dangling", To: "s", Kind: graph.EdgeCalls},
			},
		},
	}
	index := NewIndex(discovery)
	// Trace upstream/both, depth clamping > 12
	trace, err := index.Trace("m", "upstream", 50)
	if err != nil || trace.Direction != "upstream" || trace.MaxDepth != 12 || len(trace.Steps) < 2 {
		t.Fatalf("upstream trace = %+v err=%v", trace, err)
	}
	trace, err = index.Trace("m", "both", 0)
	if err != nil || trace.MaxDepth != 4 || len(trace.Nodes) < 3 {
		t.Fatalf("both trace = %+v err=%v", trace, err)
	}
	if _, err = index.Trace("unknown", "downstream", 2); err == nil {
		t.Fatal("expected trace error for unknown node")
	}
	// Trace default downstream direction
	trace, err = index.Trace("a", "weird", 2)
	if err != nil || trace.Direction != "downstream" {
		t.Fatalf("default direction = %+v err=%v", trace, err)
	}
	// Impact bundles/services/externals/transitive
	impact, err := index.Impact("m", 10)
	if err != nil || len(impact.Direct) == 0 || len(impact.Transitive) == 0 {
		t.Fatalf("impact = %+v err=%v", impact, err)
	}
	if len(impact.Bundles) != 1 || impact.Bundles[0] != "Bnd" || len(impact.Services) != 1 || len(impact.Externals) != 1 || len(impact.Flows) < 1 {
		t.Fatalf("impact categories = %+v", impact)
	}
	// Impact default depth
	if _, err := index.Impact("m", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := index.Impact("unknown", 2); err == nil {
		t.Fatal("impact unknown should error")
	}
	// FindPaths same node, path limiting, max depth zero clamp, no path
	paths, err := index.FindPaths("m", "m", 0, 0)
	if err != nil || len(paths) != 1 || paths[0].Confidence != graph.ConfidenceDerived {
		t.Fatalf("same node path = %+v err=%v", paths, err)
	}
	if _, err := index.FindPaths("a", "unknown", 0, 0); err == nil {
		t.Fatal("unknown target should error")
	}
	if _, err := index.FindPaths("m", "a", 0, 0); err == nil || !strings.Contains(err.Error(), "no path") {
		t.Fatalf("no path err = %v", err)
	}
	// path a -> d -> e -> s -> c -> b -> m
	paths, err = index.FindPaths("a", "m", 0, 0)
	if err != nil || len(paths) == 0 || paths[0].Confidence != graph.ConfidenceDeclared {
		t.Fatalf("path a->m = %+v err=%v", paths, err)
	}
	// weakens through declared
	paths, err = index.FindPaths("a", "d", 0, 0)
	if err != nil || paths[0].Confidence != graph.ConfidenceDeclared {
		t.Fatalf("path a->d = %+v err=%v", paths, err)
	}
	// buildPath with missing parent edge branch (edge.From doesn't trace back to start loop breaks)
	bp := buildPath(index, map[string]graph.Edge{}, graph.Node{ID: "start"}, graph.Node{ID: "end"})
	if len(bp.Edges) != 0 || bp.Confidence != graph.ConfidenceDerived {
		t.Fatalf("buildPath empty parents = %+v", bp)
	}
}

func TestExtraTraceAndImpactTruncation(t *testing.T) {
	// Build a chain wider than maxTraceNodes
	nodes := make([]graph.Node, 0, maxTraceNodes+5)
	edges := make([]graph.Edge, 0, maxTraceNodes+5)
	nodes = append(nodes, graph.Node{ID: "root", Kind: graph.KindFlow, Label: "root"})
	for i := 1; i <= maxTraceNodes+2; i++ {
		id := "n" + strings.Repeat("x", 0) + itoa(i)
		nodes = append(nodes, graph.Node{ID: id, Kind: graph.KindMethod, Label: id})
		edges = append(edges, graph.Edge{From: "root", To: id, Kind: graph.EdgeCalls})
	}
	discovery := &Discovery{Graph: graph.Graph{Nodes: nodes, Edges: edges}}
	index := NewIndex(discovery)
	trace, err := index.Trace("root", "downstream", 1)
	if err != nil || !trace.Truncated || len(trace.Nodes) > maxTraceNodes {
		t.Fatalf("trace truncation = truncated:%v nodes:%d err:%v", trace.Truncated, len(trace.Nodes), err)
	}
	impact, err := index.Impact("root", 10)
	if err != nil || impact.Truncated {
		// Impact walks incoming edges; root has no incoming, so no truncation expected
		t.Fatalf("impact no incoming = %+v err=%v", impact, err)
	}
	// reverse graph: edges from each n to root so impact from root walks all incoming
	revEdges := make([]graph.Edge, 0, len(edges))
	for _, e := range edges {
		revEdges = append(revEdges, graph.Edge{From: e.To, To: "root", Kind: graph.EdgeCalls})
	}
	index2 := NewIndex(&Discovery{Graph: graph.Graph{Nodes: nodes, Edges: revEdges}})
	impact2, err := index2.Impact("root", 1)
	if err != nil || !impact2.Truncated {
		t.Fatalf("impact truncation = truncated:%v err=%v", impact2.Truncated, err)
	}
	_ = discovery
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestExtraConfigAndCacheErrors(t *testing.T) {
	// LoadConfig missing -> false nil
	cfg, ok, err := LoadConfig(t.TempDir())
	if err != nil || ok || len(cfg.Flows) != 0 {
		t.Fatalf("missing config = %+v %v %v", cfg, ok, err)
	}
	// directory path -> read error
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ConfigFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadConfig(root); err == nil {
		t.Fatal("expected config read error for directory")
	}
	// invalid JSON -> error
	root2 := t.TempDir()
	writeFlowFile(t, root2, ConfigFile, `{bad`)
	if _, ok, err := LoadConfig(root2); err == nil || !ok {
		t.Fatalf("invalid config = ok:%v err:%v", ok, err)
	}
	// unknown field fallback via v1 decode failure then v2 success, defaults kind/name
	root3 := t.TempDir()
	writeFlowFile(t, root3, ConfigFile, `{"version":1,"unknownField":true,"flows":[{"id":" f1 ","method":"m"}]}`)
	cfg, ok, err = LoadConfig(root3)
	if err != nil || !ok || len(cfg.Flows) != 1 || cfg.Flows[0].ID != "f1" || cfg.Flows[0].Kind != "flow" || cfg.Flows[0].Name != "f1" {
		t.Fatalf("unknown field config = %+v %v %v", cfg, ok, err)
	}
	// missing id error
	root4 := t.TempDir()
	writeFlowFile(t, root4, ConfigFile, `{"version":1,"flows":[{"name":"x"}]}`)
	if _, ok, err := LoadConfig(root4); err == nil || !ok || !strings.Contains(err.Error(), "no id") {
		t.Fatalf("missing id config = ok:%v err:%v", ok, err)
	}
	// invalid kind error
	root5 := t.TempDir()
	writeFlowFile(t, root5, ConfigFile, `{"version":1,"flows":[{"id":"x","kind":"weird"}]}`)
	if _, ok, err := LoadConfig(root5); err == nil || !strings.Contains(err.Error(), "use flow or subflow") {
		t.Fatalf("invalid kind config = ok:%v err:%v", ok, err)
	}
	// subflow kind lowercase normalized
	root6 := t.TempDir()
	writeFlowFile(t, root6, ConfigFile, `{"version":1,"flows":[{"id":"s","kind":"SUBFLOW","name":"S"}]}`)
	if cfg, _, err := LoadConfig(root6); err != nil || cfg.Flows[0].Kind != "subflow" {
		t.Fatalf("subflow kind = %+v err=%v", cfg, err)
	}

	// Cache errors
	if err := SaveCached("", nil); err == nil {
		t.Fatal("SaveCached empty dir should error")
	}
	if err := SaveCached(t.TempDir(), nil); err == nil {
		t.Fatal("SaveCached nil discovery should error")
	}
	if err := SaveCached(t.TempDir(), &Discovery{Root: "r"}); err == nil || !strings.Contains(err.Error(), "nothing to cache") {
		t.Fatalf("SaveCached no fingerprint err = %v", err)
	}
	// mkdir error: dir path is a file
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveCached(blocker, &Discovery{Root: "r", Fingerprint: "fp"}); err == nil {
		t.Fatal("SaveCached mkdir error expected")
	}
	// LoadCached empty dir, invalid cache JSON/version/nil discovery, mismatched root/fingerprint
	if _, ok := LoadCached("", "r"); ok {
		t.Fatal("LoadCached empty dir should miss")
	}
	dir := t.TempDir()
	root7 := t.TempDir()
	writeFlowFile(t, root7, "A.java", "class A {}\n")
	discovery, err := Discover(root7)
	if err != nil {
		t.Fatal(err)
	}
	cachePath := flowCachePath(dir, root7)
	if err := os.WriteFile(cachePath, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadCached(dir, root7); ok {
		t.Fatal("invalid cache should miss")
	}
	if CachedFingerprint(dir, root7) != "" {
		t.Fatal("invalid cache fingerprint should be empty")
	}
	if err := os.WriteFile(cachePath, []byte(`{"version":99,"discovery":null}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadCached(dir, root7); ok {
		t.Fatal("wrong version cache should miss")
	}
	// nil discovery in otherwise valid JSON
	if err := os.WriteFile(cachePath, []byte(`{"version":1,"discovery":null}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadCached(dir, root7); ok {
		t.Fatal("nil discovery cache should miss")
	}
	if CachedFingerprint(dir, root7) != "" {
		t.Fatal("nil discovery fingerprint should be empty")
	}
	// wrong root stored
	badRoot := &Discovery{Root: "/other", Fingerprint: discovery.Fingerprint}
	if err := os.WriteFile(cachePath, []byte(`{"version":1,"discovery":{"root":"/other","fingerprint":"fp","counts":null}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadCached(dir, root7); ok {
		t.Fatal("wrong root cache should miss")
	}
	_ = badRoot
}
