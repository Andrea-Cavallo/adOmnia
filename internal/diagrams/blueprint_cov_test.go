package diagrams

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/flowintel"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/graph"
)

func TestValidateBlueprintCov(t *testing.T) {
	bp := &Blueprint{}
	err := Validate(bp)
	if err == nil || !strings.Contains(err.Error(), "needs nodes or a sequence") {
		t.Fatalf("empty blueprint: %v", err)
	}
	if bp.Format != BlueprintFormat || bp.Name != "Generated diagram" {
		t.Fatalf("defaults not applied: %+v", bp)
	}
	bp = &Blueprint{Nodes: []Node{{Key: ""}}}
	if err := Validate(bp); err == nil || !strings.Contains(err.Error(), "has no key") {
		t.Fatalf("missing key: %v", err)
	}
	bp = &Blueprint{Nodes: []Node{{Key: "a"}, {Key: "a"}}}
	if err := Validate(bp); err == nil || !strings.Contains(err.Error(), "used twice") {
		t.Fatalf("duplicate key: %v", err)
	}
	bp = &Blueprint{Nodes: []Node{{Key: "a", Parent: "missing"}}}
	if err := Validate(bp); err == nil || !strings.Contains(err.Error(), "which is not a node") {
		t.Fatalf("missing parent: %v", err)
	}
	bp = &Blueprint{Nodes: []Node{{Key: "a"}, {Key: "b"}}, Links: []Link{{From: "a", To: "zzz"}}}
	if err := Validate(bp); err == nil || !strings.Contains(err.Error(), "both must be node keys") {
		t.Fatalf("bad link: %v", err)
	}

	valid := &Blueprint{
		Name:     "  My Flow ",
		Nodes:    []Node{{Key: "a"}, {Key: "b", Shape: "rectangle", Parent: "a"}},
		Links:    []Link{{From: "a", To: "b"}},
		Sequence: "",
	}
	if err := Validate(valid); err != nil {
		t.Fatal(err)
	}
	if valid.Name != "  My Flow " || valid.Nodes[0].Shape != "process" || valid.Nodes[1].Shape != "rectangle" {
		t.Fatalf("validated = %+v", valid)
	}
	// Links nil gets initialized on a valid blueprint.
	noLinks := &Blueprint{Nodes: []Node{{Key: "a"}}}
	if err := Validate(noLinks); err != nil || noLinks.Nodes == nil || noLinks.Links == nil {
		t.Fatalf("no-links blueprint = %+v err=%v", noLinks, err)
	}
	// Sequence-only blueprint is accepted without nodes.
	seq := &Blueprint{Sequence: "Client -> API"}
	if err := Validate(seq); err != nil {
		t.Fatalf("sequence-only: %v", err)
	}
	if seq.Nodes == nil || seq.Links == nil {
		t.Fatal("sequence-only nil slices should be initialized")
	}
}

func TestFileNameCov(t *testing.T) {
	if got := FileName("My Diagram"); got != "diagrams/my-diagram.adomnia-diagram.json" {
		t.Fatalf("FileName = %q", got)
	}
	if got := FileName("!!!"); got != "diagrams/diagram.adomnia-diagram.json" {
		t.Fatalf("FileName empty slug = %q", got)
	}
}

func TestWorkspaceHelpersCov(t *testing.T) {
	if !IsFlowKind(graph.EdgeCalls) || !IsFlowKind(graph.EdgeStarts) {
		t.Fatal("known flow edges should be flow kinds")
	}
	if IsFlowKind(graph.EdgeContains) || IsFlowKind("unknown") {
		t.Fatal("non-flow edge reported as flow")
	}
	if got := TrimLabel("short", 10); got != "short" {
		t.Fatalf("TrimLabel short = %q", got)
	}
	if got := TrimLabel("abcdefghij", 0); got != "abcdefghij" {
		t.Fatalf("TrimLabel limit 0 = %q", got)
	}
	if got := TrimLabel("abcdefghij", 6); !strings.HasPrefix(got, "abcde") || len([]rune(got)) != 6 {
		t.Fatalf("TrimLabel long = %q", got)
	}

	// BuildWorkspace with semantic + flow graphs exercises detailOf, normalizeKind, ownership.
	semantic := &graph.Graph{
		Fingerprint: "fp-go",
		Nodes: []graph.Node{
			{ID: "mod:app", Kind: graph.KindModule, Label: "app"},
			{ID: "pkg:api", Kind: graph.KindPackage, Label: "api", Package: "api"},
			{ID: "fn:handler", Kind: graph.KindFunction, Label: "Handle", Package: "api", File: "api/http.go", Line: 10, Attrs: map[string]string{"framework": "chi"}},
			{ID: "ext:db", Kind: graph.KindExternal, Label: "Postgres", Attrs: map[string]string{"library": "pgx"}},
			{ID: "ep:users", Kind: graph.KindEndpoint, Label: "GET /users"},
			{ID: "tbl:users", Kind: graph.KindTable, Label: "users"},
			{ID: "topic:events", Kind: graph.KindTopic, Label: "events"},
			{ID: "entry:main", Kind: graph.KindEntry, Label: "main"},
			{ID: "iface:store", Kind: graph.KindInterface, Label: "Store"},
			{ID: "other", Kind: "custom", Label: "Other"},
		},
		Edges: []graph.Edge{
			{From: "mod:app", To: "pkg:api", Kind: graph.EdgeContains},
			{From: "pkg:api", To: "fn:handler", Kind: graph.EdgeContains},
			{From: "fn:handler", To: "ep:users", Kind: graph.EdgeHandles, Detail: "route", Confidence: graph.ConfidenceDeclared},
			{From: "fn:handler", To: "tbl:users", Kind: graph.EdgeQueries, Confidence: graph.ConfidenceObserved},
			{From: "fn:handler", To: "topic:events", Kind: graph.EdgeProduces, Confidence: "bogus"},
		},
	}
	flows := &flowintel.Discovery{
		Graph: graph.Graph{
			Nodes: []graph.Node{
				{ID: "bundle:a", Kind: graph.KindBundle, Label: "Bundle A"},
				{ID: "flow:a1", Kind: graph.KindFlow, Label: "Flow A", Attrs: map[string]string{"bundle": "a", "broker": "kafka"}},
			},
			Edges: []graph.Edge{{From: "bundle:a", To: "flow:a1", Kind: graph.EdgeContains}},
		},
		Problems: []string{"flow-warning"},
	}
	analysis := BuildWorkspace(WorkspaceInput{Root: "C:/repo", Semantic: semantic, Flows: flows, Problems: []string{"input-warning"}})
	if analysis.Root != "C:/repo" || len(analysis.Problems) != 2 {
		t.Fatalf("analysis problems = %v", analysis.Problems)
	}
	if _, ok := analysis.FindEntity("fn:handler"); !ok {
		t.Fatal("handler entity missing")
	}
	if _, ok := analysis.FindEntity("missing"); ok {
		t.Fatal("missing entity found")
	}
	children := analysis.Children("mod:app")
	if len(children) == 0 {
		t.Fatal("module children missing")
	}
	entities, links := analysis.Neighborhood("fn:handler", []string{graph.EdgeHandles})
	if len(links) != 1 || len(entities) < 2 {
		t.Fatalf("neighborhood = %v %v", len(entities), links)
	}
	entities, links = analysis.Neighborhood("fn:handler", nil)
	if len(links) != 3 {
		t.Fatalf("all links = %v", links)
	}
	_ = entities

	// Assign reached owners covers endpoints/tables reached by handler.
	if entity, _ := analysis.FindEntity("ep:users"); entity.Service != "mod:app" {
		t.Fatalf("endpoint owner = %q", entity.Service)
	}
	// Source stats include both sources.
	if len(analysis.Sources) != 2 {
		t.Fatalf("sources = %+v", analysis.Sources)
	}
}

func TestWorkspaceFallbackOwnersAndEmptyCov(t *testing.T) {
	analysis := BuildWorkspace(WorkspaceInput{})
	if len(analysis.Entities) != 0 || analysis.Truncated {
		t.Fatalf("empty workspace = %+v", analysis)
	}
	// Package not connected by contains edge falls back to module attribute; flow falls back to bundle attr.
	semantic := &graph.Graph{
		Nodes: []graph.Node{
			{ID: "mod:m", Kind: graph.KindModule, Label: "m"},
			{ID: "pkg:orphan", Kind: graph.KindPackage, Label: "orphan", Attrs: map[string]string{"module": "example/m"}},
		},
		Edges: nil,
	}
	flows := &flowintel.Discovery{Graph: graph.Graph{
		Nodes: []graph.Node{
			{ID: "flow:x", Kind: graph.KindFlow, Label: "X", Attrs: map[string]string{"bundle": "com.acme"}},
			{ID: "self", Kind: "custom", Label: "Self"},
		},
	}}
	analysis = BuildWorkspace(WorkspaceInput{Semantic: semantic, Flows: flows})
	if entity, _ := analysis.FindEntity("pkg:orphan"); entity.Service != "mod:example/m" {
		t.Fatalf("fallback module owner = %q", entity.Service)
	}
	if entity, _ := analysis.FindEntity("flow:x"); entity.Service != "bundle:com.acme" {
		t.Fatalf("fallback bundle owner = %q", entity.Service)
	}
}
