package k6

import (
	"strings"
	"testing"
)

func targetPlan(target string) Plan {
	return Plan{
		Test: LoadTest{Scenarios: []LoadScenario{{Steps: []LoadStep{{RequestID: "r"}}}}},
		Requests: map[string]Request{
			"r": {URL: target},
		},
	}
}

func TestValidateTargetsRejectsInvalidURLs(t *testing.T) {
	for _, target := range []string{"", "стресс", "%D0%B0%D0%B2%D0%B0", "/work", "localhost:18080/work", "ftp://localhost/work", "http://"} {
		if err := ValidateTargets(targetPlan(target)); err == nil || !strings.Contains(err.Error(), "Step 1") {
			t.Errorf("target %q: %v", target, err)
		}
	}
}

func TestValidateTargetsAcceptsHTTPAndUnresolvedTemplates(t *testing.T) {
	for _, target := range []string{"http://127.0.0.1:18080/work", "https://example.test/work", "{{baseUrl}}/work", "https://{{host}}/work"} {
		if err := ValidateTargets(targetPlan(target)); err != nil {
			t.Errorf("target %q: %v", target, err)
		}
	}
}

func TestValidateTargetsDoesNotLeakResolvedSecrets(t *testing.T) {
	plan := targetPlan("{{baseUrl}}/work")
	plan.Variables = []Variable{{Name: "baseUrl", Value: "invalid-secret", Secret: true}}
	if err := ValidateTargets(plan); err == nil || strings.Contains(err.Error(), "invalid-secret") {
		t.Fatalf("invalid secret URL error leaked its target: %v", err)
	}
	plan.Variables[0].Value = "http://127.0.0.1:18080"
	if err := ValidateTargets(plan); err != nil {
		t.Fatal(err)
	}
}

func TestValidateTargetsSkipsMissingRequests(t *testing.T) {
	plan := targetPlan("not a URL")
	plan.Requests = nil
	if err := ValidateTargets(plan); err != nil {
		t.Fatalf("missing requests are reported by Validate, not target validation: %v", err)
	}
}
