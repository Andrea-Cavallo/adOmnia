package graph

import (
	"fmt"
	"testing"
)

func covGraphIndex(build func(*Builder)) *Index {
	b := NewBuilder()
	build(b)
	g := b.Graph()
	return NewIndex(&g)
}

func TestCovImpactFullSurface(t *testing.T) {
	index := covGraphIndex(func(b *Builder) {
		moduleA := Node{ID: "modA", Kind: KindModule, Label: "example.com/a", Package: "example.com/a"}
		moduleB := Node{ID: "modB", Kind: KindModule, Label: "example.com/b", Package: "example.com/b"}
		pkgA := Node{ID: "pkgA", Kind: KindPackage, Label: "example.com/a/api", Package: "example.com/a/api", Attrs: map[string]string{"module": "example.com/a"}}
		pkgAApi := Node{ID: "pkgAApi", Kind: KindPackage, Label: "example.com/a/api", Package: "example.com/a/api", Attrs: map[string]string{"module": "example.com/a"}}
		pkgB := Node{ID: "pkgB", Kind: KindPackage, Label: "example.com/b/use", Package: "example.com/b/use", Attrs: map[string]string{"module": "example.com/b"}}
		fileA := Node{ID: "fileA", Kind: KindFile, Label: "api.go", File: "api/api.go"}
		fileB := Node{ID: "fileB", Kind: KindFile, Label: "use.go", File: "use/use.go"}
		fnF := Node{ID: "fnF", Kind: KindFunction, Label: "F", Package: "example.com/a/api", File: "api/api.go", Line: 10, Attrs: map[string]string{"module": "example.com/a"}}
		methodM := Node{ID: "methodM", Kind: KindMethod, Label: "M", Package: "example.com/a/api", File: "api/api.go", Line: 30, Attrs: map[string]string{"module": "example.com/a"}}
		abstract := Node{ID: "abstract", Kind: KindMethod, Label: "Abs", Package: "example.com/a/api", Attrs: map[string]string{"module": "example.com/a", "abstract": "true"}}
		iface := Node{ID: "iface", Kind: KindInterface, Label: "I", Package: "example.com/a/api"}
		callerB := Node{ID: "callerB", Kind: KindFunction, Label: "H", Package: "example.com/b/use", File: "use/use.go", Line: 12, Attrs: map[string]string{"module": "example.com/b"}}
		testA := Node{ID: "testA", Kind: KindTest, Label: "TestF", Package: "example.com/a/api", File: "api/api_test.go", Line: 8, Attrs: map[string]string{"module": "example.com/a"}}
		endpoint := Node{ID: "endpoint", Kind: KindEndpoint, Label: "GET /f"}
		rpc := Node{ID: "rpc", Kind: KindRPC, Label: "FService.F"}
		topic := Node{ID: "topic", Kind: KindTopic, Label: "events"}
		table := Node{ID: "table", Kind: KindTable, Label: "items"}
		env := Node{ID: "env", Kind: KindEnvVar, Label: "APP_ENV"}
		entry := Node{ID: "entry", Kind: KindEntry, Label: "main"}
		svc := Node{ID: "svc", Kind: "service", Label: "compose"}
		for _, n := range []Node{moduleA, moduleB, pkgA, pkgAApi, pkgB, fileA, fileB, fnF, methodM, abstract, iface, callerB, testA, endpoint, rpc, topic, table, env, entry, svc} {
			b.Node(n)
		}
		b.Edge("methodM", "fnF", EdgeCalls, "call M")
		b.Edge("abstract", "fnF", EdgeCalls, "")
		b.Edge("iface", "fnF", EdgeDispatches, "")
		b.Edge("callerB", "fnF", EdgeCalls, "")
		b.Edge("testA", "fnF", EdgeCalls, "")
		b.Edge("methodM", "endpoint", EdgeHandles, "")
		b.Edge("methodM", "rpc", EdgeHandles, "")
		b.Edge("methodM", "topic", EdgeConsumes, "")
		b.Edge("fnF", "topic", EdgeProduces, "event emitted")
		b.Edge("fnF", "table", EdgeQueries, "SELECT")
		b.Edge("fnF", "env", EdgeReads, "os.Getenv")
		b.Edge("entry", "fnF", EdgeStarts, "")
		b.Edge("svc", "entry", EdgeRuns, "")
		b.Edge("pkgA", "fileA", EdgeContains, "")
		b.Edge("fileA", "fnF", EdgeContains, "")
		b.Edge("fileA", "testA", EdgeContains, "")
		b.EdgeWithConfidence("fnF", "methodM", EdgeCalls, "detail", ConfidenceDerived)
	})

	// Out/In with and without kind filter.
	if out := index.Out("fnF", ""); len(out) == 0 {
		t.Fatal("Out without kind must return all edges")
	}
	if out := index.Out("fnF", EdgeCalls); len(out) != 1 || out[0].To != "methodM" {
		t.Fatalf("Out filtered = %+v", out)
	}
	if in := index.In("fnF", EdgeDispatches); len(in) != 1 || in[0].From != "iface" {
		t.Fatalf("In filtered = %+v", in)
	}
	if in := index.In("fnF", ""); len(in) < 5 {
		t.Fatalf("In all = %+v", in)
	}

	impact, ok := index.Impact("fnF")
	if !ok {
		t.Fatal("Impact(fnF) not found")
	}
	if len(impact.Callers) < 2 || len(impact.Tests) != 1 || len(impact.Tests[0].Node.ID) == 0 {
		t.Fatalf("callers=%+v tests=%+v", impact.Callers, impact.Tests)
	}
	if len(impact.Endpoints) != 1 || len(impact.RPCs) != 1 || len(impact.Consumers) != 1 {
		t.Fatalf("endpoints=%+v rpcs=%+v consumers=%+v", impact.Endpoints, impact.RPCs, impact.Consumers)
	}
	if len(impact.Produces) != 1 || impact.Produces[0].Via == nil || len(impact.Queries) != 1 || len(impact.Reads) != 1 || len(impact.Callees) != 1 {
		t.Fatalf("produces=%+v queries=%+v reads=%+v callees=%+v", impact.Produces, impact.Queries, impact.Reads, impact.Callees)
	}
	if len(impact.Entries) != 1 || len(impact.Services) != 1 || impact.Services[0].Node.ID != "svc" {
		t.Fatalf("entries=%+v services=%+v", impact.Entries, impact.Services)
	}
	if len(impact.Contracts) == 0 {
		t.Fatalf("cross-module callers must be contracts: %+v", impact.Callers)
	}
	if len(impact.Interfaces) != 1 || impact.Interfaces[0].Node.ID != "abstract" {
		t.Fatalf("interfaces = %+v", impact.Interfaces)
	}
	if impact.Risk != "high" || len(impact.RiskReasons) == 0 {
		t.Fatalf("risk = %s %v", impact.Risk, impact.RiskReasons)
	}
	if len(impact.Packages) == 0 || len(impact.Modules) == 0 {
		t.Fatalf("packages=%v modules=%v", impact.Packages, impact.Modules)
	}

	// Impact on an environment variable: the reader is the direct caller.
	envImpact, ok := index.Impact("env")
	if !ok || len(envImpact.Callers) == 0 || envImpact.Callers[0].Node.ID != "fnF" {
		t.Fatalf("env impact = %+v ok=%v", envImpact, ok)
	}

	// Impact on a test prepends the target itself to Tests.
	testImpact, ok := index.Impact("testA")
	if !ok || len(testImpact.Tests) == 0 || testImpact.Tests[0].Node.ID != "testA" {
		t.Fatalf("test impact = %+v", testImpact.Tests)
	}

	// Missing id.
	if _, ok := index.Impact("nope"); ok {
		t.Fatal("unknown id must not have impact")
	}

	covImpactFullSurfacePart2(t)
}

// covImpactFullSurfacePart2 continues TestCovImpactFullSurface with the same fixtures.
func covImpactFullSurfacePart2(t *testing.T) {
	t.Helper()

	// Type impact: endpoint users, container types and code behind the handler.
	typeIndex := covGraphIndex(func(b *Builder) {
		dto := Node{ID: "dto", Kind: KindType, Label: "DTO", Package: "example.com/a/api", File: "api/api.go", Line: 50, Attrs: map[string]string{"module": "example.com/a"}}
		box := Node{ID: "box", Kind: KindType, Label: "Box", Package: "example.com/a/api", Attrs: map[string]string{"module": "example.com/a"}}
		endpoint := Node{ID: "endpoint", Kind: KindEndpoint, Label: "POST /dto"}
		rpc := Node{ID: "rpc", Kind: KindRPC, Label: "Svc.Do"}
		handler := Node{ID: "handler", Kind: KindFunction, Label: "Handle", Package: "example.com/a/api", Attrs: map[string]string{"module": "example.com/a"}}
		caller := Node{ID: "caller", Kind: KindFunction, Label: "Call", Package: "example.com/a/api", Attrs: map[string]string{"module": "example.com/a"}}
		test := Node{ID: "test", Kind: KindTest, Label: "TestHandle", Package: "example.com/a/api", Attrs: map[string]string{"module": "example.com/a"}}
		entry := Node{ID: "entry", Kind: KindEntry, Label: "main"}
		svc := Node{ID: "svc", Kind: "service", Label: "compose"}
		for _, n := range []Node{dto, box, endpoint, rpc, handler, caller, test, entry, svc} {
			b.Node(n)
		}
		b.Edge("endpoint", "dto", EdgeUses, "request body")
		b.Edge("rpc", "dto", EdgeUses, "")
		b.Edge("box", "dto", EdgeUses, "field")
		b.Edge("handler", "endpoint", EdgeHandles, "")
		b.Edge("handler", "rpc", EdgeHandles, "")
		b.Edge("caller", "handler", EdgeCalls, "")
		b.Edge("test", "handler", EdgeCalls, "")
		b.Edge("entry", "handler", EdgeStarts, "")
		b.Edge("svc", "entry", EdgeRuns, "")
	})
	typeImpact, ok := typeIndex.Impact("dto")
	if !ok {
		t.Fatal("type impact missing")
	}
	if len(typeImpact.Endpoints) != 2 || len(typeImpact.Containers) != 1 || typeImpact.Containers[0].Node.ID != "box" {
		t.Fatalf("type impact endpoints=%+v containers=%+v", typeImpact.Endpoints, typeImpact.Containers)
	}
	if len(typeImpact.Callers) == 0 || len(typeImpact.Tests) == 0 || len(typeImpact.Entries) == 0 || len(typeImpact.Services) == 0 {
		t.Fatalf("type impact callers=%+v tests=%+v entries=%+v services=%+v", typeImpact.Callers, typeImpact.Tests, typeImpact.Entries, typeImpact.Services)
	}

	// Dependency impact and module impact.
	depIndex := covGraphIndex(func(b *Builder) {
		dep := Node{ID: "dep", Kind: KindDependency, Label: "github.com/x/y"}
		mod := Node{ID: "mod", Kind: KindModule, Label: "example.com/app"}
		pkg := Node{ID: "pkg", Kind: KindPackage, Label: "example.com/app/api", Attrs: map[string]string{"module": "example.com/app"}}
		file := Node{ID: "file", Kind: KindFile, Label: "api.go"}
		fn := Node{ID: "fn", Kind: KindFunction, Label: "Handler", Package: "example.com/app/api"}
		test := Node{ID: "test", Kind: KindTest, Label: "TestHandler", Package: "example.com/app/api"}
		otherMod := Node{ID: "otherMod", Kind: KindModule, Label: "example.com/other"}
		otherPkg := Node{ID: "otherPkg", Kind: KindPackage, Label: "example.com/other/use", Attrs: map[string]string{"module": "example.com/other"}}
		otherFile := Node{ID: "otherFile", Kind: KindFile, Label: "use.go"}
		otherFn := Node{ID: "otherFn", Kind: KindFunction, Label: "Use", Package: "example.com/other/use"}
		otherTest := Node{ID: "otherTest", Kind: KindTest, Label: "TestUse", Package: "example.com/other/use"}
		depPkg := Node{ID: "depPkg", Kind: KindPackage, Label: "example.com/target/pkg", Attrs: map[string]string{"module": "example.com/target"}}
		depFile := Node{ID: "depFile", Kind: KindFile, Label: "pkg.go"}
		depFn := Node{ID: "depFn", Kind: KindFunction, Label: "Target", Package: "example.com/target/pkg"}
		depMod := Node{ID: "depMod", Kind: KindModule, Label: "example.com/target"}
		for _, n := range []Node{dep, mod, pkg, file, fn, test, otherMod, otherPkg, otherFile, otherFn, otherTest, depPkg, depFile, depFn, depMod} {
			b.Node(n)
		}
		b.Edge("otherPkg", "otherFile", EdgeContains, "")
		b.Edge("otherFile", "otherFn", EdgeContains, "")
		b.Edge("otherFile", "otherTest", EdgeContains, "")
		b.Edge("mod", "dep", EdgeRequires, "")
		b.Edge("pkg", "dep", EdgeImports, "")
		b.Edge("pkg", "file", EdgeContains, "")
		b.Edge("file", "fn", EdgeContains, "")
		b.Edge("file", "test", EdgeContains, "")
		b.Edge("otherMod", "depMod", EdgeRequires, "")
		b.Edge("depMod", "depPkg", EdgeContains, "")
		b.Edge("otherPkg", "depPkg", EdgeImports, "")
		b.Edge("depPkg", "depFile", EdgeContains, "")
		b.Edge("depFile", "depFn", EdgeContains, "")
	})
	depImpact, ok := depIndex.Impact("dep")
	if !ok || depImpact.Target.Kind != KindDependency {
		t.Fatalf("dependency impact = %+v ok=%v", depImpact, ok)
	}
	if len(depImpact.Packages) != 1 || len(depImpact.Callers) != 1 || len(depImpact.Tests) != 1 || len(depImpact.Modules) != 1 {
		t.Fatalf("dependency impact = packages %v callers %+v tests %+v modules %v", depImpact.Packages, depImpact.Callers, depImpact.Tests, depImpact.Modules)
	}
	modImpact, ok := depIndex.ModuleImpact("depMod")
	if !ok || len(modImpact.Packages) != 1 || modImpact.Packages[0] != "example.com/other/use" || len(modImpact.Callers) != 1 || len(modImpact.Modules) != 1 {
		t.Fatalf("module impact = %+v ok=%v", modImpact, ok)
	}
	if _, ok := depIndex.ModuleImpact("dep"); ok {
		t.Fatal("ModuleImpact on non-module must fail")
	}
	if _, ok := depIndex.ModuleImpact("missing"); ok {
		t.Fatal("ModuleImpact on unknown id must fail")
	}
}

func TestCovImpactSearchAndPositionQueries(t *testing.T) {
	index := covGraphIndex(func(b *Builder) {
		b.Node(Node{ID: "fn1", Kind: KindFunction, Label: "Parse", File: "a.go", Line: 5})
		b.Node(Node{ID: "fn2", Kind: KindFunction, Label: "Parser.Parse", File: "a.go", Line: 20})
		b.Node(Node{ID: "fn3", Kind: KindFunction, Label: "ParseConfig", File: "a.go", Line: 40})
		b.Node(Node{ID: "type1", Kind: KindType, Label: "Config", File: "a.go", Line: 60})
		b.Node(Node{ID: "type2", Kind: KindType, Label: "Other", File: "a.go", Line: 80})
		b.Node(Node{ID: "test1", Kind: KindTest, Label: "TestParse", File: "a_test.go", Line: 3})
	})
	if got := index.Search("", nil, 0); got != nil {
		t.Fatalf("empty query = %+v", got)
	}
	hits := index.Search("parse", nil, 0)
	if len(hits) != 4 {
		t.Fatalf("parse hits = %+v", hits)
	}
	if hits[0].ID != "fn1" || hits[1].ID != "fn2" {
		t.Fatalf("exact matches must come first: %+v", hits)
	}
	if only := index.Search("parse", []string{KindTest}, 0); len(only) != 1 || only[0].ID != "test1" {
		t.Fatalf("kind filtered hits = %+v", only)
	}
	if limited := index.Search("parse", nil, 1); len(limited) != 1 {
		t.Fatalf("limited hits = %+v", limited)
	}

	// FunctionAt picks the closest function above the line.
	if node, ok := index.FunctionAt("a.go", 25); !ok || node.ID != "fn2" {
		t.Fatalf("FunctionAt(25) = %+v, %v", node, ok)
	}
	if node, ok := index.FunctionAt("a.go", 15); !ok || node.ID != "fn1" {
		t.Fatalf("FunctionAt(15) = %+v, %v", node, ok)
	}
	if _, ok := index.FunctionAt("a.go", 1); ok {
		t.Fatal("FunctionAt before any function must fail")
	}
	if _, ok := index.FunctionAt("missing.go", 50); ok {
		t.Fatal("FunctionAt in unknown file must fail")
	}

	// TypeAt returns the type only when it is the closest declaration.
	if node, ok := index.TypeAt("a.go", 70); !ok || node.ID != "type1" {
		t.Fatalf("TypeAt(70) = %+v, %v", node, ok)
	}
	if _, ok := index.TypeAt("a.go", 30); ok {
		t.Fatal("TypeAt inside a function must not report a type")
	}
	if _, ok := index.TypeAt("a.go", 0); ok {
		t.Fatal("TypeAt before declarations must fail")
	}
}

func TestCovImpactRiskHeuristicsAndTruncation(t *testing.T) {
	// Low risk: covered by tests and no public surface.
	lowImpact := Impact{Tests: []Ref{{}}, Target: Node{ID: "x"}}
	if level, reasons := risk(lowImpact); level != "low" || len(reasons) != 1 {
		t.Fatalf("low risk = %s %v", level, reasons)
	}
	// Medium: five callers and an interface.
	medium := Impact{Tests: []Ref{{}}, Callers: make([]Ref, 5), Interfaces: []Ref{{}}}
	if level, reasons := risk(medium); level != "medium" || len(reasons) != 2 {
		t.Fatalf("medium risk = %s %v", level, reasons)
	}
	// High: many callers, consumers, produces, contracts, cross-module.
	high := Impact{
		Tests:     []Ref{{}},
		Callers:   make([]Ref, 20),
		Consumers: []Ref{{}, {}},
		Produces:  []Ref{{}},
		Queries:   []Ref{{}},
		Contracts: []Ref{{}, {}},
		Modules:   []string{"a", "b"},
	}
	if level, reasons := risk(high); level != "high" || len(reasons) < 4 {
		t.Fatalf("high risk = %s %v", level, reasons)
	}
	if got := plural(1, "caller", "callers"); got != "1 caller" {
		t.Fatalf("plural(1) = %q", got)
	}
	if got := plural(3, "caller", "callers"); got != "3 callers" {
		t.Fatalf("plural(3) = %q", got)
	}
	if level, reasons := risk(Impact{Tests: []Ref{{}}, Modules: []string{"a", "b"}}); level != "low" && level != "medium" {
		t.Fatalf("cross-module risk = %s %v", level, reasons)
	}

	// A chain deeper than maxImpactDepth marks the result as truncated.
	index := covGraphIndex(func(b *Builder) {
		for i := 0; i <= maxImpactDepth+2; i++ {
			b.Node(Node{ID: fmt.Sprintf("n%d", i), Kind: KindFunction, Label: fmt.Sprintf("N%d", i)})
		}
		for i := 0; i <= maxImpactDepth+1; i++ {
			b.Edge(fmt.Sprintf("n%d", i+1), fmt.Sprintf("n%d", i), EdgeCalls, "")
		}
	})
	deep, ok := index.Impact("n0")
	if !ok || !deep.Truncated {
		t.Fatalf("deep impact truncated = %v", deep.Truncated)
	}

	// dedupeRefs keeps the shortest depth and orders by depth then label.
	refs := []Ref{
		{Node: Node{ID: "b", Label: "B"}, Depth: 2},
		{Node: Node{ID: "a", Label: "A"}, Depth: 2},
		{Node: Node{ID: "b", Label: "B"}, Depth: 1},
	}
	deduped := dedupeRefs(refs)
	if len(deduped) != 2 || deduped[0].Node.ID != "b" || deduped[0].Depth != 1 || deduped[1].Node.ID != "a" {
		t.Fatalf("dedupe = %+v", deduped)
	}
}

func TestCovRiskMapSkipsAbstractAndOrders(t *testing.T) {
	index := covGraphIndex(func(b *Builder) {
		add := func(id, kind, pkg, module string, attrs map[string]string) {
			b.Node(Node{ID: id, Kind: kind, Label: id, Package: pkg, Attrs: attrs})
		}
		add("a.high", KindFunction, "pkg.a", "m", map[string]string{"module": "m"})
		add("a.medium", KindMethod, "pkg.a", "m", map[string]string{"module": "m"})
		add("b.low", KindFunction, "pkg.b", "m", nil)
		add("a.abstract", KindFunction, "pkg.a", "m", map[string]string{"abstract": "true"})
		add("a.nopkg", KindFunction, "", "m", nil)
		add("a.test", KindTest, "pkg.a", "m", nil)
		add("a.endpoint", KindEndpoint, "pkg.a", "m", nil)
		add("b.test", KindTest, "pkg.b", "m", nil)
		b.Edge("a.high", "a.endpoint", EdgeHandles, "")
		b.Edge("b.low", "a.medium", EdgeCalls, "")
		b.Edge("b.test", "b.low", EdgeCalls, "")
	})
	risks, truncated := index.RiskMap()
	if truncated {
		t.Fatal("small graph must not be truncated")
	}
	if len(risks) != 2 {
		t.Fatalf("risk map = %+v", risks)
	}
	if risks[0].Package != "pkg.a" || risks[0].High != 1 || risks[0].Medium != 0 || risks[0].Low != 1 {
		t.Fatalf("pkg.a risk = %+v", risks[0])
	}
	if len(risks[0].Riskiest) != 1 || risks[0].Riskiest[0].ID != "a.high" {
		t.Fatalf("riskiest = %+v", risks[0].Riskiest)
	}
	if risks[1].Package != "pkg.b" || risks[1].Low != 1 {
		t.Fatalf("pkg.b risk = %+v", risks[1])
	}
}
