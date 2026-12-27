package loadtest

import (
	"strings"
	"testing"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

func k6ExportWarningText(result k6.ExportResult) string {
	var out strings.Builder
	for _, warning := range result.Warnings {
		out.WriteString(warning.Message)
		out.WriteByte('\n')
	}
	return out.String()
}

func TestK6ExportKeepsOrdinaryAndLinkedSecretsOutOfFiles(t *testing.T) {
	linkedMarker := secrets.Marker(secrets.Ref{Provider: "ci-env", Path: "ORDERS_TOKEN", Field: "token"})
	scenario := k6AdapterScenario(Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1})
	scenario.Request.URL = "https://api.test/orders/{{token}}"
	scenario.Request.Headers["X-Linked"] = linkedMarker
	scenario.Request.Headers["Authorization"] = "Bearer literal-canary"
	scenario.Request.Body = `{"value":"` + linkedMarker + `"}`
	input := FlowInput{Vars: map[string]string{"token": "ordinary-canary"}}

	plan, err := PlanFromScenario(scenario, input)
	if err != nil {
		t.Fatal(err)
	}
	defaultResult := ExportPlan(plan, k6.Options{SeparateData: true})
	if defaultResult.Error != "" {
		t.Fatal(defaultResult.Error)
	}
	for _, file := range defaultResult.Files {
		for _, canary := range []string{"ordinary-canary", "literal-canary", linkedMarker} {
			if strings.Contains(file.Content, canary) {
				t.Fatalf("default export leaked %q into %s", canary, file.Path)
			}
		}
	}
	if !strings.Contains(defaultResult.Script, "__ENV") {
		t.Fatalf("secret values are not read from the k6 environment:\n%s", defaultResult.Script)
	}
	for _, canary := range []string{"ordinary-canary", "literal-canary", linkedMarker} {
		if strings.Contains(k6ExportWarningText(defaultResult), canary) {
			t.Fatalf("default export warnings leaked %q", canary)
		}
	}

	// A runner may resolve a linked value after adaptation. Linked must still win
	// over the explicit ordinary-secret inline opt-in.
	for index := range plan.Variables {
		if plan.Variables[index].Linked {
			plan.Variables[index].Value = "linked-plain-canary"
		}
	}
	inlineResult := ExportPlan(plan, k6.Options{InlineSecrets: true, SeparateData: true})
	if inlineResult.Error != "" {
		t.Fatal(inlineResult.Error)
	}
	for _, file := range inlineResult.Files {
		if strings.Contains(file.Content, "linked-plain-canary") || strings.Contains(file.Content, linkedMarker) {
			t.Fatalf("linked secret leaked into %s", file.Path)
		}
	}
	if !strings.Contains(inlineResult.Script, "ordinary-canary") {
		t.Fatal("the explicit ordinary-secret opt-in was not honored")
	}
	for _, canary := range []string{"linked-plain-canary", linkedMarker} {
		if strings.Contains(k6ExportWarningText(inlineResult), canary) {
			t.Fatalf("inline export warnings leaked %q", canary)
		}
	}
	for _, variable := range plan.Variables {
		if variable.Linked && variable.Value != "linked-plain-canary" {
			t.Fatal("export mutated the caller's linked runtime value")
		}
	}
}

func TestK6ExportValidatesTargetsWithoutDisclosingThem(t *testing.T) {
	scenario := k6AdapterScenario(Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1})
	scenario.Request.URL = "ftp://secret-target-canary"
	plan, err := PlanFromScenario(scenario)
	if err != nil {
		t.Fatal(err)
	}
	if problems := ValidatePlan(plan); len(problems) == 0 {
		t.Fatal("expected target validation problems")
	}
	if problems := ValidateScenario(scenario, FlowInput{}); len(problems) == 0 {
		t.Fatal("expected native scenario validation problems")
	}
	result := ExportPlan(plan, k6.Options{})
	if result.Error == "" {
		t.Fatal("expected export to reject an invalid target")
	}
	if strings.Contains(result.Error, "secret-target-canary") {
		t.Fatalf("target error disclosed the URL: %s", result.Error)
	}
}

func TestK6ExportAcceptsTemplatesAndThroughputThresholds(t *testing.T) {
	scenario := k6AdapterScenario(Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1})
	scenario.Request.URL = "{{baseUrl}}/orders"
	scenario.Gates = &Gates{MinRPS: 12.5}
	plan, err := PlanFromScenario(scenario, FlowInput{Vars: map[string]string{"baseUrl": "https://api.test"}})
	if err != nil {
		t.Fatal(err)
	}
	if problems := ValidatePlan(plan); len(problems) != 0 {
		t.Fatalf("unexpected validation problems: %v", problems)
	}
	result := ExportPlan(plan, k6.Options{})
	if result.Error != "" {
		t.Fatal(result.Error)
	}
	if !strings.Contains(result.Script, "http_reqs") || !strings.Contains(result.Script, "rate>=12.5") {
		t.Fatalf("throughput threshold missing from script:\n%s", result.Script)
	}
}

func TestK6ExportExternalizesLinkedAuthMarkers(t *testing.T) {
	marker := secrets.Marker(secrets.Ref{Provider: "ci-env", Path: "AUTH_TOKEN"})
	plan := Plan{
		Format: PlanFormat, Version: 1, FlowName: "Linked auth",
		Graph: Graph{Nodes: []Node{{ID: "request", Type: "request", Config: NodeConfig{Request: &requestcontract.Request{
			ID: "request", Method: "GET", URL: "https://api.test", Auth: requestcontract.Auth{Type: "bearer", Token: marker},
		}}}}},
		Config: StressConfig{Mode: "duration", VUs: 1, DurationS: 1},
	}
	result := ExportFlow(plan, FlowInput{}, k6.Options{InlineSecrets: true})
	if result.Error != "" {
		t.Fatal(result.Error)
	}
	if strings.Contains(result.Script, marker) || strings.Contains(k6ExportWarningText(result), marker) {
		t.Fatal("linked auth marker leaked into export")
	}
	if !strings.Contains(result.Script, "__ENV") {
		t.Fatalf("linked auth is not environment-backed:\n%s", result.Script)
	}
}

func TestK6ExportRejectsUnsupportedNativeSemantics(t *testing.T) {
	scenario := k6AdapterScenario(Workload{Executor: ExecutorVUs, VUs: 1, DurationS: 1})
	scenario.Gates = &Gates{MinApdex: 0.8}
	result := ExportScenario(scenario, FlowInput{}, k6.Options{})
	if result.Error == "" || !strings.Contains(result.Error, "APDEX") {
		t.Fatalf("APDEX error = %+v", result)
	}
	if result.Warnings == nil {
		t.Fatal("error results keep a non-nil warnings array for JSON compatibility")
	}
}
