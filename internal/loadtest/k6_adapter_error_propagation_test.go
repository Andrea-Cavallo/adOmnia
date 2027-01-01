package loadtest

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

// invalidK6Marker is a linked-secret marker that fails validation: the
// adomniaRef name is empty, so the marker pattern cannot match it. Every
// mapper must reject it instead of writing it into a generated plan.
const invalidK6Marker = "{{adomniaRef:}}"

func TestK6MapperRejectsInvalidLinkedMarkers(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func(builder *k6Adapter) error
	}{
		{name: "exec request URL", run: func(b *k6Adapter) error {
			_, err := b.mapExecRequest(httpexec.HTTPExecRequest{Method: "GET", URL: invalidK6Marker}, "r")
			return err
		}},
		{name: "exec request header value", run: func(b *k6Adapter) error {
			_, err := b.mapExecRequest(httpexec.HTTPExecRequest{Method: "GET", URL: "https://api.test/x", Headers: map[string]string{"X-Key": invalidK6Marker}}, "r")
			return err
		}},
		{name: "exec request header name", run: func(b *k6Adapter) error {
			_, err := b.mapExecRequest(httpexec.HTTPExecRequest{Method: "GET", URL: "https://api.test/x", Headers: map[string]string{invalidK6Marker: "v"}}, "r")
			return err
		}},
		{name: "exec request body", run: func(b *k6Adapter) error {
			_, err := b.mapExecRequest(httpexec.HTTPExecRequest{Method: "GET", URL: "https://api.test/x", Body: invalidK6Marker}, "r")
			return err
		}},
		{name: "contract request URL", run: func(b *k6Adapter) error {
			_, err := b.mapContractRequest(requestcontract.Request{Method: "GET", URL: invalidK6Marker}, "r")
			return err
		}},
		{name: "contract request query row", run: func(b *k6Adapter) error {
			_, err := b.mapContractRequest(requestcontract.Request{Method: "GET", URL: "https://api.test/x",
				Params: []requestcontract.KVRow{{Key: "q", Value: invalidK6Marker, Enabled: true}}}, "r")
			return err
		}},
		{name: "contract request row key", run: func(b *k6Adapter) error {
			_, err := b.mapContractRequest(requestcontract.Request{Method: "GET", URL: "https://api.test/x",
				Headers: []requestcontract.KVRow{{Key: invalidK6Marker, Value: "v", Enabled: true}}}, "r")
			return err
		}},
		{name: "contract request form value", run: func(b *k6Adapter) error {
			_, err := b.mapContractRequest(requestcontract.Request{Method: "GET", URL: "https://api.test/x",
				Bodies: []requestcontract.Body{{Type: "urlencoded", Form: []requestcontract.KVRow{{Key: "f", Value: invalidK6Marker, Enabled: true}}}}}, "r")
			return err
		}},
		{name: "contract request form key", run: func(b *k6Adapter) error {
			_, err := b.mapContractRequest(requestcontract.Request{Method: "GET", URL: "https://api.test/x",
				Bodies: []requestcontract.Body{{Type: "formdata", Form: []requestcontract.KVRow{{Key: invalidK6Marker, Value: "v", Enabled: true}}}}}, "r")
			return err
		}},
		{name: "contract request graphql body", run: func(b *k6Adapter) error {
			_, err := b.mapContractRequest(requestcontract.Request{Method: "GET", URL: "https://api.test/x",
				Bodies: []requestcontract.Body{{Type: "graphql", Raw: invalidK6Marker}}}, "r")
			return err
		}},
		{name: "basic auth username", run: func(b *k6Adapter) error {
			_, err := b.mapK6Auth(requestcontract.Auth{Type: "basic", Username: invalidK6Marker})
			return err
		}},
		{name: "basic auth password", run: func(b *k6Adapter) error {
			_, err := b.mapK6Auth(requestcontract.Auth{Type: "basic", Password: invalidK6Marker})
			return err
		}},
		{name: "oauth2 field", run: func(b *k6Adapter) error {
			_, err := b.mapK6Auth(requestcontract.Auth{Type: "oauth2", OAuth2ClientID: invalidK6Marker})
			return err
		}},
		{name: "body check value", run: func(b *k6Adapter) error {
			_, err := b.mapK6Checks("", []requestcontract.Assertion{{Enabled: true, Target: "bodyText", Operator: "contains", Expected: invalidK6Marker}})
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			builder := newMapperTestAdapter(t, FlowInput{})
			err := test.run(builder)
			if err == nil || !strings.Contains(err.Error(), "invalid linked secret marker") {
				t.Fatalf("error = %v, want invalid linked secret marker", err)
			}
		})
	}
}

func TestK6FlowPropagatesSubMapperErrors(t *testing.T) {
	t.Run("flow validation error", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		if _, err := builder.mapFlow(&Flow{}); err == nil || !strings.Contains(err.Error(), "the flow has no nodes") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("request node extraction error", func(t *testing.T) {
		flow := k6MatrixFlow()
		flow.Graph.Nodes[1].Config.Extractions = []Mapping{{Name: "a", Source: "body", Path: "id", Fallback: "f"}}
		builder := newMapperTestAdapter(t, FlowInput{})
		if _, err := builder.mapFlow(flow); err == nil || !strings.Contains(err.Error(), "fallbacks are not represented") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("request node check error", func(t *testing.T) {
		flow := k6MatrixFlow()
		flow.Graph.Nodes[1].Config.ExpectedStatus = "abc"
		builder := newMapperTestAdapter(t, FlowInput{})
		if _, err := builder.mapFlow(flow); err == nil || !strings.Contains(err.Error(), "only exact expected HTTP status codes") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("extract node error", func(t *testing.T) {
		flow := k6MatrixFlow()
		flow.Graph.Nodes = []Node{
			flow.Graph.Nodes[0],
			flow.Graph.Nodes[1],
			{ID: "ext", Type: "extract", Config: NodeConfig{Extractions: []Mapping{{Name: "a", Source: "body", Path: "id", Fallback: "f"}}}},
			flow.Graph.Nodes[2],
		}
		flow.Graph.Edges = []Edge{
			{Source: "start", Target: "req", Branch: "next"},
			{Source: "req", Target: "ext", Branch: "next"},
			{Source: "ext", Target: "end", Branch: "next"},
		}
		builder := newMapperTestAdapter(t, FlowInput{})
		if _, err := builder.mapFlow(flow); err == nil || !strings.Contains(err.Error(), "fallbacks are not represented") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestK6PlanFromScenarioFlowInputPaths(t *testing.T) {
	workload := Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1}
	t.Run("a flow input overrides the flow variables", func(t *testing.T) {
		scenario := Scenario{Flow: k6MatrixFlow(), Workload: workload}
		plan, err := PlanFromScenario(scenario, FlowInput{Vars: map[string]string{"a": "1"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Variables) != 1 || plan.Variables[0].Name != "a" || !plan.Variables[0].Secret {
			t.Fatalf("variables = %+v", plan.Variables)
		}
	})
	t.Run("adapter construction errors propagate for flows", func(t *testing.T) {
		flow := k6MatrixFlow()
		flow.DatasetMode = "bogus"
		flow.Dataset = []map[string]string{{"a": "1"}}
		scenario := Scenario{Flow: flow, Workload: workload}
		if _, err := PlanFromScenario(scenario); err == nil || !strings.Contains(err.Error(), `unknown dataset mode "bogus"`) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("arrival stage duration above the cap", func(t *testing.T) {
		_, err := k6Executor(Workload{Executor: ExecutorArrivalRate, MaxVUs: 2,
			Stages: []Stage{{DurationS: MaxDurationS + 1, TargetRPS: 1}}})
		if err == nil || !strings.Contains(err.Error(), "stage 1: duration must be positive") {
			t.Fatalf("error = %v", err)
		}
	})
}
