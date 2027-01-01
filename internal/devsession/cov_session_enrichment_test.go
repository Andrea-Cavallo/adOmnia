package devsession

import (
	"testing"
)

func TestCovSessionRuntimeEnrichmentSkipsUnattributedTelemetry(t *testing.T) {
	runs := []RequestRun{{
		ID: "r1", Method: "get", URL: "http://localhost:8080/users?active=1", DurationMs: 10,
		Hits: []Hit{{Frame: Frame{File: "/absolute/users.go"}}, {Frame: Frame{}}},
	}}
	queries := []Query{
		{RequestRunID: "r1"},
		{RequestRunID: "missing", Datasource: "postgres"},
		{RequestRunID: "r1", Datasource: "db"},
	}
	messages := []Message{
		{RequestRunID: "missing", Broker: "kafka", Topic: "orphan"},
		{RequestRunID: "r1", Broker: "kafka", Topic: "known"},
	}
	enrichment := buildRuntimeEnrichment("go-1", "api", runs, queries, messages)
	if enrichment.TotalRequests != 1 || enrichment.TotalErrors != 0 {
		t.Fatalf("totals = %+v", enrichment)
	}
	components := map[string]bool{}
	for _, component := range enrichment.Components {
		components[component.Kind+"\x00"+component.Key] = true
	}
	for _, key := range []string{
		"route\x00GET /users",
		"file\x00/absolute/users.go",
		"datasource\x00postgres",
		"datasource\x00db",
		"topic\x00kafka/orphan",
		"topic\x00kafka/known",
	} {
		if !components[key] {
			t.Errorf("component %q missing from %+v", key, enrichment.Components)
		}
	}
	if components["datasource\x00"] || components["file\x00"] {
		t.Fatalf("empty telemetry produced a component: %+v", enrichment.Components)
	}
	if len(enrichment.Edges) != 3 {
		t.Fatalf("edges = %+v, want only attributed hit/query/message edges", enrichment.Edges)
	}
	for _, edge := range enrichment.Edges {
		if edge.To == "postgres" || edge.To == "kafka/orphan" {
			t.Fatalf("unattributed telemetry produced edge: %+v", edge)
		}
	}
}

func TestCovSessionRuntimeEnrichmentSortsUnknownKindsAndEdgeTies(t *testing.T) {
	components := []RuntimeComponent{
		{Key: "z", Kind: "unknown"},
		{Key: "b", Kind: "file"},
		{Key: "a", Kind: "file"},
		{Key: "r", Kind: "route"},
		{Key: "t", Kind: "topic"},
		{Key: "d", Kind: "datasource"},
	}
	sortComponents(components)
	wantComponents := []RuntimeComponent{
		{Key: "r", Kind: "route"},
		{Key: "a", Kind: "file"},
		{Key: "b", Kind: "file"},
		{Key: "d", Kind: "datasource"},
		{Key: "t", Kind: "topic"},
		{Key: "z", Kind: "unknown"},
	}
	for i := range wantComponents {
		if components[i] != wantComponents[i] {
			t.Fatalf("component order at %d = %+v, want %+v", i, components[i], wantComponents[i])
		}
	}
	if got := kindOrder("unknown"); got != 4 {
		t.Fatalf("kindOrder(unknown) = %d", got)
	}

	edges := []RuntimeEdge{
		{From: "b", To: "z", Kind: "hit"},
		{From: "a", To: "z", Kind: "message"},
		{From: "a", To: "z", Kind: "hit"},
		{From: "a", To: "a", Kind: "query"},
	}
	sortEdges(edges)
	wantEdges := []RuntimeEdge{
		{From: "a", To: "a", Kind: "query"},
		{From: "a", To: "z", Kind: "hit"},
		{From: "a", To: "z", Kind: "message"},
		{From: "b", To: "z", Kind: "hit"},
	}
	for i := range wantEdges {
		if edges[i] != wantEdges[i] {
			t.Fatalf("edge order at %d = %+v, want %+v", i, edges[i], wantEdges[i])
		}
	}
}

func TestCovSessionManagerRuntimeEnrichmentScopesAllTelemetry(t *testing.T) {
	manager, _ := covSessionManager(Hooks{})
	manager.RunStarted("go-1", "r1", "run", "go run .", 0)
	manager.RunStarted("go-2", "r2", "run", "go run .", 0)
	first, err := manager.Begin(BeginRequest{SessionID: "run:r1", Method: "GET", URL: "http://localhost:1/first"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.Begin(BeginRequest{SessionID: "run:r2", Method: "GET", URL: "http://localhost:2/second"})
	if err != nil {
		t.Fatal(err)
	}
	manager.RecordStatement("run:r1", "postgres-one", Statement{SQL: "SELECT 1", Completed: true})
	manager.RecordStatement("run:r2", "postgres-two", Statement{SQL: "SELECT 2", Completed: true})
	manager.RecordMessage(Message{SessionID: "run:r1", RequestRunID: first.ID, Broker: "kafka", Topic: "one"})
	manager.RecordMessage(Message{SessionID: "run:r2", RequestRunID: second.ID, Broker: "kafka", Topic: "two"})

	enrichment := manager.RuntimeEnrichment("go-1")
	if enrichment.TotalRequests != 1 {
		t.Fatalf("scoped requests = %d", enrichment.TotalRequests)
	}
	for _, component := range enrichment.Components {
		if component.Key == "postgres-two" || component.Key == "kafka/two" || component.Key == "GET /second" {
			t.Fatalf("other project telemetry leaked: %+v", component)
		}
	}
	empty := manager.RuntimeEnrichment("missing")
	if empty.TotalRequests != 0 || empty.Service != "" || empty.Components == nil || empty.Edges == nil || empty.UsedFunctions == nil || len(empty.Components) != 0 {
		t.Fatalf("empty enrichment = %+v", empty)
	}
}
