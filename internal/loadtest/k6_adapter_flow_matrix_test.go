package loadtest

import (
	"strings"
	"testing"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

// k6MatrixFlow returns a minimal linear flow that passes Flow.validate: the
// mapFlow rejections below must come from the k6 adapter, not from validation.
func k6MatrixFlow() *Flow {
	return &Flow{Graph: Graph{
		Nodes: []Node{
			{ID: "start", Type: "start"},
			{ID: "req", Type: "request", Config: NodeConfig{Request: &requestcontract.Request{ID: "r1", Method: "GET", URL: "https://api.test/x"}}},
			{ID: "end", Type: "end"},
		},
		Edges: []Edge{
			{Source: "start", Target: "req", Branch: "next"},
			{Source: "req", Target: "end", Branch: "next"},
		},
	}}
}

func TestK6FlowRejectionMatrix(t *testing.T) {
	t.Run("nil flow", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		if _, err := builder.mapFlow(nil); err == nil || !strings.Contains(err.Error(), "flow target is nil") {
			t.Fatalf("error = %v", err)
		}
	})
	for _, test := range []struct {
		name    string
		mutate  func(*Flow)
		wantErr string
	}{
		{name: "cycle", mutate: func(f *Flow) {
			f.Graph.Edges = []Edge{{Source: "start", Target: "req", Branch: "next"}, {Source: "req", Target: "start", Branch: "next"}}
		}, wantErr: "flow cycles are not supported"},
		{name: "max steps", mutate: func(f *Flow) {
			f.Graph.Settings.MaxSteps = 1
		}, wantErr: "exceeds its maximum step count"},
		{name: "branching", mutate: func(f *Flow) {
			f.Graph.Edges = append(f.Graph.Edges, Edge{Source: "start", Target: "end", Branch: "next"})
		}, wantErr: "branching flows are not supported"},
		{name: "conditional edge", mutate: func(f *Flow) {
			f.Graph.Edges[0].Branch = "success"
		}, wantErr: "conditional flow edges are not supported"},
		{name: "request node without request", mutate: func(f *Flow) {
			f.Graph.Nodes[1].Config.Request = nil
		}, wantErr: `request node "req" has no request`},
		{name: "request with retries", mutate: func(f *Flow) {
			f.Graph.Nodes[1].Config.RetryCount = 2
		}, wantErr: "request retries, delays and conditions are not supported"},
		{name: "request with delay", mutate: func(f *Flow) {
			f.Graph.Nodes[1].Config.DelayMs = 50
		}, wantErr: "request retries, delays and conditions are not supported"},
		{name: "request with condition", mutate: func(f *Flow) {
			f.Graph.Nodes[1].Config.Condition = &Condition{Source: "status", Operator: "eq", Value: "200"}
		}, wantErr: "request retries, delays and conditions are not supported"},
		{name: "request mapping failure is wrapped with the node id", mutate: func(f *Flow) {
			f.Graph.Nodes[1].Config.Request.URL = ""
		}, wantErr: `request node "req": URL is empty`},
		{name: "extract before any request", mutate: func(f *Flow) {
			f.Graph.Nodes = []Node{
				{ID: "start", Type: "start"},
				{ID: "ext", Type: "extract"},
				{ID: "req", Type: "request", Config: NodeConfig{Request: &requestcontract.Request{ID: "r1", Method: "GET", URL: "https://api.test/x"}}},
				{ID: "end", Type: "end"},
			}
			f.Graph.Edges = []Edge{
				{Source: "start", Target: "ext", Branch: "next"},
				{Source: "ext", Target: "req", Branch: "next"},
				{Source: "req", Target: "end", Branch: "next"},
			}
		}, wantErr: "an extract node must follow a request"},
		{name: "failed end state", mutate: func(f *Flow) {
			f.Graph.Nodes[2].Config.EndState = "failed"
		}, wantErr: "failed end states are not supported"},
		{name: "condition node", mutate: func(f *Flow) {
			f.Graph.Nodes = []Node{
				{ID: "start", Type: "start"},
				{ID: "cond", Type: "condition"},
				{ID: "req", Type: "request", Config: NodeConfig{Request: &requestcontract.Request{ID: "r1", Method: "GET", URL: "https://api.test/x"}}},
				{ID: "end", Type: "end"},
			}
			f.Graph.Edges = []Edge{
				{Source: "start", Target: "cond", Branch: "next"},
				{Source: "cond", Target: "req", Branch: "next"},
				{Source: "req", Target: "end", Branch: "next"},
			}
		}, wantErr: "condition nodes are not supported"},
		{name: "unreachable request node", mutate: func(f *Flow) {
			f.Graph.Nodes = append(f.Graph.Nodes, Node{ID: "req2", Type: "request", Config: NodeConfig{Request: &requestcontract.Request{ID: "r2", Method: "GET", URL: "https://api.test/y"}}})
		}, wantErr: "unreachable or branching request nodes are not supported"},
	} {
		t.Run(test.name, func(t *testing.T) {
			flow := k6MatrixFlow()
			test.mutate(flow)
			builder := newMapperTestAdapter(t, FlowInput{})
			_, err := builder.mapFlow(flow)
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %v, want %q", err, test.wantErr)
			}
		})
	}
}

func TestK6FlowLinearMappingVariants(t *testing.T) {
	t.Run("base linear flow maps one step", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		steps, err := builder.mapFlow(k6MatrixFlow())
		if err != nil {
			t.Fatal(err)
		}
		if len(steps) != 1 || steps[0].ID != "req" || steps[0].RequestID != "r1" {
			t.Fatalf("steps = %+v", steps)
		}
		if _, ok := builder.plan.Requests["r1"]; !ok {
			t.Fatalf("plan requests = %+v", builder.plan.Requests)
		}
	})
	t.Run("else and empty branches and a passed end state are accepted", func(t *testing.T) {
		flow := k6MatrixFlow()
		flow.Graph.Edges[0].Branch = "else"
		flow.Graph.Edges[1].Branch = ""
		flow.Graph.Nodes[2].Config.EndState = "passed"
		builder := newMapperTestAdapter(t, FlowInput{})
		if _, err := builder.mapFlow(flow); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("an extract node appends to the previous request step", func(t *testing.T) {
		flow := k6MatrixFlow()
		flow.Graph.Nodes[1].Config.Extractions = []Mapping{{Name: "a", Source: "body", Path: "id"}}
		flow.Graph.Nodes = []Node{
			flow.Graph.Nodes[0],
			flow.Graph.Nodes[1],
			{ID: "ext", Type: "extract", Config: NodeConfig{Extractions: []Mapping{{Name: "b", Source: "header", Path: "X-Request-Id"}}}},
			flow.Graph.Nodes[2],
		}
		flow.Graph.Edges = []Edge{
			{Source: "start", Target: "req", Branch: "next"},
			{Source: "req", Target: "ext", Branch: "next"},
			{Source: "ext", Target: "end", Branch: "next"},
		}
		builder := newMapperTestAdapter(t, FlowInput{})
		steps, err := builder.mapFlow(flow)
		if err != nil {
			t.Fatal(err)
		}
		want := []k6.LoadExtract{{Var: "a", From: "json", Path: "$.id"}, {Var: "b", From: "header", Path: "X-Request-Id"}}
		if len(steps) != 1 || len(steps[0].Extract) != 2 || steps[0].Extract[0] != want[0] || steps[0].Extract[1] != want[1] {
			t.Fatalf("steps = %+v", steps)
		}
	})
	t.Run("duplicate request ids are aliased per node", func(t *testing.T) {
		flow := k6MatrixFlow()
		flow.Graph.Nodes = []Node{
			{ID: "start", Type: "start"},
			{ID: "reqA", Type: "request", Config: NodeConfig{Request: &requestcontract.Request{ID: "shared", Method: "GET", URL: "https://api.test/a"}}},
			{ID: "reqB", Type: "request", Config: NodeConfig{Request: &requestcontract.Request{ID: "shared", Method: "GET", URL: "https://api.test/b"}}},
			{ID: "end", Type: "end"},
		}
		flow.Graph.Edges = []Edge{
			{Source: "start", Target: "reqA", Branch: "next"},
			{Source: "reqA", Target: "reqB", Branch: "next"},
			{Source: "reqB", Target: "end", Branch: "next"},
		}
		builder := newMapperTestAdapter(t, FlowInput{})
		steps, err := builder.mapFlow(flow)
		if err != nil {
			t.Fatal(err)
		}
		if len(steps) != 2 || steps[0].RequestID != "shared" || steps[1].RequestID != "reqB" {
			t.Fatalf("steps = %+v", steps)
		}
	})
}

func TestK6FlowRequestIDAlias(t *testing.T) {
	builder := newMapperTestAdapter(t, FlowInput{})
	node := Node{ID: "n1", Config: NodeConfig{Request: &requestcontract.Request{ID: "shared"}}}
	if got := builder.nextK6RequestID(node); got != "shared" {
		t.Fatalf("free request id = %q", got)
	}
	builder.plan.Requests["shared"] = k6.Request{}
	if got := builder.nextK6RequestID(node); got != "n1" {
		t.Fatalf("taken request id falls back to the node id = %q", got)
	}
	builder.plan.Requests["n1"] = k6.Request{}
	if got := builder.nextK6RequestID(node); got != "n1_2" {
		t.Fatalf("second conflict = %q", got)
	}
	builder.plan.Requests["n1_2"] = k6.Request{}
	if got := builder.nextK6RequestID(node); got != "n1_3" {
		t.Fatalf("third conflict = %q", got)
	}
	emptyIDNode := Node{ID: "n2", Config: NodeConfig{Request: &requestcontract.Request{}}}
	if got := builder.nextK6RequestID(emptyIDNode); got != "n2" {
		t.Fatalf("empty request id = %q", got)
	}
}

func TestK6FlowExtractionMapping(t *testing.T) {
	for _, test := range []struct {
		name     string
		mappings []Mapping
		want     []k6.LoadExtract
		wantErr  string
	}{
		{name: "nil", mappings: nil, want: []k6.LoadExtract{}},
		{name: "empty name is skipped", mappings: []Mapping{{Name: "", Source: "body", Path: "id"}, {Name: "  ", Source: "body", Path: "id"}}, want: []k6.LoadExtract{}},
		{name: "template name", mappings: []Mapping{{Name: "{{x}}", Source: "body", Path: "id"}}, wantErr: "must be literal"},
		{name: "template path", mappings: []Mapping{{Name: "a", Source: "body", Path: "{{x}}"}}, wantErr: "must be literal"},
		{name: "fallback", mappings: []Mapping{{Name: "a", Source: "body", Path: "id", Fallback: "f"}}, wantErr: "fallbacks are not represented"},
		{name: "body source normalizes the path", mappings: []Mapping{{Name: "a", Source: "body", Path: "id"}}, want: []k6.LoadExtract{{Var: "a", From: "json", Path: "$.id"}}},
		{name: "expression source", mappings: []Mapping{{Name: "a", Source: "expression", Path: ".id"}}, want: []k6.LoadExtract{{Var: "a", From: "json", Path: "$.id"}}},
		{name: "header source keeps the path verbatim", mappings: []Mapping{{Name: "a", Source: "header", Path: "X-Request-Id"}}, want: []k6.LoadExtract{{Var: "a", From: "header", Path: "X-Request-Id"}}},
		{name: "status source", mappings: []Mapping{{Name: "a", Source: "status"}}, wantErr: `extraction source "status" is not supported`},
		{name: "empty source", mappings: []Mapping{{Name: "a", Path: "id"}}, wantErr: `extraction source "" is not supported`},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := mapK6Extractions(test.mappings)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("error = %v, want %q", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(test.want) {
				t.Fatalf("got %+v, want %+v", got, test.want)
			}
			for i := range got {
				if got[i] != test.want[i] {
					t.Fatalf("got[%d] = %+v, want %+v", i, got[i], test.want[i])
				}
			}
		})
	}
}

func TestK6FlowJSONPathNormalization(t *testing.T) {
	for _, test := range []struct{ path, want string }{
		{"", "$"},
		{"   ", "$"},
		{"$.a", "$.a"},
		{".a", "$.a"},
		{"a", "$.a"},
		{" a.b ", "$.a.b"},
	} {
		if got := normalizeK6JSONPath(test.path); got != test.want {
			t.Errorf("normalizeK6JSONPath(%q) = %q, want %q", test.path, got, test.want)
		}
	}
}

func TestK6FlowCheckMapping(t *testing.T) {
	for _, test := range []struct {
		name       string
		expected   string
		assertions []requestcontract.Assertion
		want       []k6.LoadCheck
		wantErr    string
	}{
		{name: "no expectation", want: []k6.LoadCheck{}},
		{name: "2xx class needs no check", expected: "2xx", want: []k6.LoadCheck{}},
		{name: "2xx class is case insensitive", expected: "2XX", want: []k6.LoadCheck{}},
		{name: "exact status", expected: " 201 ", want: []k6.LoadCheck{{Type: "status", Value: "201"}}},
		{name: "non numeric status", expected: "abc", wantErr: "only exact expected HTTP status codes"},
		{name: "status below range", expected: "99", wantErr: "only exact expected HTTP status codes"},
		{name: "status above range", expected: "600", wantErr: "only exact expected HTTP status codes"},
		{name: "disabled assertion is skipped", assertions: []requestcontract.Assertion{{Enabled: false, Target: "statusCode", Expected: "200"}}, want: []k6.LoadCheck{}},
		{name: "status assertion without operator", assertions: []requestcontract.Assertion{{Enabled: true, Target: "statusCode", Expected: "200"}}, want: []k6.LoadCheck{{Type: "status", Value: "200"}}},
		{name: "status assertion with eq", assertions: []requestcontract.Assertion{{Enabled: true, Target: "statusCode", Operator: "eq", Expected: "201"}}, want: []k6.LoadCheck{{Type: "status", Value: "201"}}},
		{name: "status assertion with another operator", assertions: []requestcontract.Assertion{{Enabled: true, Target: "statusCode", Operator: "neq", Expected: "200"}}, wantErr: "only equality status assertions"},
		{name: "status assertion not numeric", assertions: []requestcontract.Assertion{{Enabled: true, Target: "statusCode", Expected: "abc"}}, wantErr: "status assertion must be between 100 and 599"},
		{name: "status assertion out of range", assertions: []requestcontract.Assertion{{Enabled: true, Target: "statusCode", Expected: "999"}}, wantErr: "status assertion must be between 100 and 599"},
		{name: "body contains", assertions: []requestcontract.Assertion{{Enabled: true, Target: "bodyText", Operator: "contains", Expected: "hello"}}, want: []k6.LoadCheck{{Type: "bodyContains", Value: "hello"}}},
		{name: "body with another operator", assertions: []requestcontract.Assertion{{Enabled: true, Target: "bodyText", Operator: "eq", Expected: "hello"}}, wantErr: "only body-contains assertions"},
		{name: "body contains sensitive text", assertions: []requestcontract.Assertion{{Enabled: true, Target: "bodyText", Operator: "contains", Expected: "password=1"}}, want: []k6.LoadCheck{{Type: "bodyContains", Value: "{{ADOMNIA_LITERAL_1}}"}}},
		{name: "unsupported target", assertions: []requestcontract.Assertion{{Enabled: true, Target: "header", Operator: "eq", Expected: "x"}}, wantErr: `assertion target "header" is not supported`},
		{name: "expectation and assertions combine in order", expected: "201", assertions: []requestcontract.Assertion{{Enabled: true, Target: "statusCode", Expected: "200"}}, want: []k6.LoadCheck{{Type: "status", Value: "201"}, {Type: "status", Value: "200"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			builder := newMapperTestAdapter(t, FlowInput{})
			got, err := builder.mapK6Checks(test.expected, test.assertions)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("error = %v, want %q", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(test.want) {
				t.Fatalf("got %+v, want %+v", got, test.want)
			}
			for i := range got {
				if got[i] != test.want[i] {
					t.Fatalf("got[%d] = %+v, want %+v", i, got[i], test.want[i])
				}
			}
		})
	}
}
